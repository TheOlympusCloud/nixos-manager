// Package app is the console in the terminal apart from its views: what it
// knows of the fleet, what it does to it through the server's API, and the
// frame around the views.
package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// View is one of the console's views. Draw lays it out from the state; what it
// needs from the server it asks for through a Res.
type View interface{ Draw(d *ui.Doc) }

// Route is where the console is, as the web page's address says it:
// machines/pi/packages?q=git.
type Route struct {
	View  string
	Parts []string
	Query url.Values
}

// Part is the nth part after the view, or "".
func (r Route) Part(n int) string {
	if n < len(r.Parts) {
		return r.Parts[n]
	}
	return ""
}

// ParseRoute reads a route, with or without the web page's #/ in front.
func ParseRoute(s string) Route {
	path, q, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(s, "#"), "/"), "?")
	r := Route{}
	r.Query, _ = url.ParseQuery(q)
	for i, p := range strings.Split(path, "/") {
		if u, err := url.PathUnescape(p); err == nil {
			p = u
		}
		if i == 0 {
			r.View = p
		} else if p != "" {
			r.Parts = append(r.Parts, p)
		}
	}
	return r
}

// Link writes a route: Link("machines", "pi", "packages").
func Link(parts ...string) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = url.PathEscape(p)
	}
	return strings.Join(out, "/")
}

func (r Route) String() string {
	s := Link(append([]string{r.View}, r.Parts...)...)
	if len(r.Query) > 0 {
		s += "?" + r.Query.Encode()
	}
	return s
}

// key tells apart the screens that keep their own state: every view, and every machine.
func (r Route) key() string {
	if r.View == "machines" || r.View == "modules" {
		return Link(r.View, r.Part(0))
	}
	return r.View
}

// App is the running console. Its state belongs to one action at a time: an
// action started by Go has it to itself, except while it waits for the server
// or for an answer, when the screen and other actions go on.
type App struct {
	Store
	API   *api.Client
	Route Route
	// Views makes the views, by the first part of their route.
	Views map[string]func(*App) View
	// SearchPackages opens the package search, with these machines picked.
	SearchPackages func(query string, hosts []string)
	// Version is this program's, compared with the server's.
	Version string

	mu      sync.Mutex
	leaving bool // asking whether to quit
	ctx     context.Context
	stop    context.CancelFunc
	Saving  sync.WaitGroup // files being written on this computer; each ends soon after ctx does
	send    func(tea.Msg)
	dirty   atomic.Bool // a redraw is on its way
	busy    atomic.Int64
	crash   string // an action panicked: said after the terminal is given back
	exec    func(*exec.Cmd) error
	state   string // the folder of what is remembered
	prefs   map[string]json.RawMessage
	theme   ui.Theme
	size    [2]int
	focus   bool      // the terminal has the focus
	lines   []ui.Line // the screen as last painted
	frame   int       // counts the draws

	folds            map[string]bool
	logs             map[string]*jobLog
	laid, laidBefore map[string]laidDiff // the diffs of this drawing, and of the one before

	layer   *ui.Layer // the frame and the view in it
	pen     ui.Pen
	view    View
	viewKey string
	kept    map[string]View   // Fleet and Code keep their state when you leave them
	focused map[string]string // where the focus was, by screen
	into    bool              // the next draw puts the focus into the view
	arrived int               // the clock when the view was opened, for its entrance
	back    []string
	effects []func()
	ticking bool
	pendG   time.Time // g was pressed: the next letter names a view
	dialogs []*Dialog
	toasts  toasts
	login   login
	railOff bool
}

type (
	redrawMsg struct{}
	tickMsg   struct{}
	quitMsg   struct{}
	clipMsg   string
	execMsg   struct {
		cmd  *exec.Cmd
		done chan error
	}
)

// New is a console of the server c talks to; state is the folder where this
// user's choices are kept.
func New(c *api.Client, state string) *App {
	ctx, stop := context.WithCancel(context.Background())
	a := &App{
		API: c, ctx: ctx, stop: stop, state: state, Views: map[string]func(*App) View{},
		send: func(tea.Msg) {}, prefs: map[string]json.RawMessage{}, kept: map[string]View{}, focused: map[string]string{},
		folds: map[string]bool{}, logs: map[string]*jobLog{},
		layer: &ui.Layer{}, size: [2]int{120, 40}, focus: true,
	}
	a.Store.init()
	a.toasts.layer = &ui.Layer{}
	a.exec = func(cmd *exec.Cmd) error {
		done := make(chan error, 1)
		a.send(execMsg{cmd, done})
		return <-done
	}
	c.Wait = a.Wait
	c.LoggedOut = func() { a.NeedLogin = true }
	if b, err := os.ReadFile(filepath.Join(state, "state.json")); err == nil {
		json.Unmarshal(b, &a.prefs) // unreadable: the defaults
	}
	theme := ""
	a.Pref("theme", &theme)
	a.theme = ui.ThemeNamed(theme)
	a.Pref("rail", &a.railOff)
	a.Pref("targets", &a.Selected)
	a.Open("fleet")
	return a
}

// Still turns every animation off.
func (a *App) Still() { a.pen.Still = true }

// Run shows the console until the user leaves it.
func (a *App) Run() error {
	p := tea.NewProgram(a, tea.WithContext(a.ctx))
	a.send = p.Send
	_, err := p.Run()
	a.Close()
	if a.crash != "" {
		return fmt.Errorf("nixos-manager-tui stopped: %s", a.crash)
	}
	return err
}

// Close ends what the console still does, such as a download, which takes the
// half of a file with it.
func (a *App) Close() {
	a.stop()
	a.Saving.Wait()
}

// Context ends when the console closes.
func (a *App) Context() context.Context { return a.ctx }

// Now is the time the views show ages against.
func (a *App) Now() time.Time { return time.Now() }

// leave quits, once it is sure about edits the server does not have.
func (a *App) leave() {
	a.leaving = true
	defer func() { a.leaving = false }()
	if dirty := a.DirtyFiles(); len(dirty) == 0 || a.Confirm(Spec{
		Title: "Quit", Message: "Discard unsaved changes in " + strings.Join(dirty, ", ") + "?", OK: "Discard and quit", Danger: true,
	}) {
		a.Quit()
	}
}

// Quit leaves the console.
func (a *App) Quit() { go a.send(quitMsg{}) } // Send waits for the screen, which waits for this action

// ---- actions ----

// Go starts an action. It is called with the state held, by a control or by
// another action, and returns when fn has ended or waits for something.
func (a *App) Go(fn func()) {
	a.busy.Add(1)
	started := make(chan struct{})
	go func() {
		a.mu.Lock()
		close(started)
		defer func() {
			if r := recover(); r != nil {
				a.crash = fmt.Sprintf("%v\n\n%s", r, debug.Stack())
				a.Quit()
			}
			a.mu.Unlock()
			a.Redraw()
			a.busy.Add(-1)
		}()
		fn()
	}()
	a.mu.Unlock()
	<-started
	a.mu.Lock()
}

// Wait lets everything else go on while fn blocks. fn must not touch the state.
func (a *App) Wait(fn func()) {
	a.Redraw()
	a.mu.Unlock()
	defer a.mu.Lock()
	fn()
}

// Sleep waits; false when the console is closing.
func (a *App) Sleep(d time.Duration) bool {
	a.busy.Add(-1)
	a.Wait(func() {
		defer a.busy.Add(1)
		select {
		case <-time.After(d):
		case <-a.ctx.Done():
		}
	})
	return a.ctx.Err() == nil
}

// All runs actions side by side and waits for all of them.
func (a *App) All(fns ...func()) {
	var wg sync.WaitGroup
	for _, fn := range fns {
		if fn != nil {
			wg.Add(1)
			a.Go(func() { defer wg.Done(); fn() })
		}
	}
	a.Wait(wg.Wait)
}

// Later runs fn as an action once the screen being drawn is done.
func (a *App) Later(fn func()) { a.effects = append(a.effects, fn) }

// Redraw shows the state again, soon.
func (a *App) Redraw() {
	if !a.dirty.Swap(true) {
		go a.send(redrawMsg{}) // Send blocks while the screen is being drawn
	}
}

// Res is something a view shows and the server knows. It is asked for again
// when what it is about changes; meanwhile Val is what it was, unless Fresh.
type Res[T any] struct {
	Val     T
	Err     error
	Ready   bool // Val was read at least once
	Loading bool

	key string
	gen int
}

// Load asks fn for the value once for every key. It is called while drawing.
func (r *Res[T]) Load(a *App, key string, fn func() (T, error)) {
	if r.gen > 0 && key == r.key {
		return
	}
	r.key = key
	r.gen++
	r.Loading = true
	gen := r.gen
	a.Later(func() {
		v, err := fn()
		if gen != r.gen { // asked again meanwhile
			return
		}
		if r.Err, r.Loading = err, false; err == nil {
			r.Val, r.Ready = v, true
		}
	})
}

// Again asks again at the next draw; Val stays until the answer comes.
func (r *Res[T]) Again() { r.key += "\x00" }

// Set replaces the value, with what an edit returned.
func (r *Res[T]) Set(v T) {
	r.gen++
	r.Val, r.Ready, r.Err, r.Loading = v, true, nil, false
}

// Reset forgets the value.
func (r *Res[T]) Reset() { *r = Res[T]{gen: r.gen + 1, key: "\x00"} }

// ---- what is remembered on this machine ----

// Pref reads a choice kept from an earlier time into v.
func (a *App) Pref(name string, v any) {
	if b, ok := a.prefs[name]; ok {
		json.Unmarshal(b, v)
	}
}

// SetPref keeps a choice for the next time.
func (a *App) SetPref(name string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	a.prefs[name] = b
	a.savePrefs()
}

// forget drops the choices that name machines or files; how it looks stays.
func (a *App) forget() {
	a.Selected = nil
	maps.DeleteFunc(a.prefs, func(name string, _ json.RawMessage) bool {
		return !slices.Contains([]string{"theme", "rail", "graph", "repoOnly"}, name)
	})
	a.savePrefs()
}

func (a *App) savePrefs() {
	if all, err := json.MarshalIndent(a.prefs, "", "  "); err == nil {
		if err := api.WriteFile(filepath.Join(a.state, "state.json"), all); err != nil {
			a.Note("This choice cannot be kept for the next time: " + err.Error())
		}
	}
}

// Theme is the name of the theme; SetTheme picks another.
func (a *App) Theme() string { return a.theme.Name }
func (a *App) SetTheme(name string) {
	a.theme = ui.ThemeNamed(name)
	a.SetPref("theme", a.theme.Name)
}

// ---- where the console is ----

// Open goes to a route: "deployments", "machines/pi/packages".
func (a *App) Open(route string) {
	r := ParseRoute(route)
	if was := a.Route.String(); a.Route.View != "" && was != r.String() {
		if a.back = append(a.back, was); len(a.back) > 50 {
			a.back = a.back[1:]
		}
	}
	if !slices.Equal(r.Parts, a.Route.Parts) || r.View != a.Route.View {
		a.layer.Top("/view:" + r.key()) // Back goes to where it was scrolled
	}
	a.goTo(r)
}

// Replace changes the route of the view on screen without a step back to it.
func (a *App) Replace(route string) { a.Route = ParseRoute(route) }

// Back goes where the console was before.
func (a *App) Back() {
	if n := len(a.back); n > 0 {
		r := ParseRoute(a.back[n-1])
		a.back = a.back[:n-1]
		a.goTo(r)
	}
}

func (a *App) goTo(r Route) {
	if r.key() != a.Route.key() {
		if strings.HasPrefix(a.layer.Focus, "/view:") {
			a.focused[a.Route.key()] = a.layer.Focus
		}
		a.into = true
	}
	if r.key() != a.Route.key() || !slices.Equal(r.Parts, a.Route.Parts) {
		a.arrived = a.pen.Tick
	}
	a.Route = r
}

// Current is the view on screen.
func (a *App) Current() View {
	key := a.Route.key()
	if a.view != nil && key == a.viewKey {
		return a.view
	}
	a.viewKey = key
	if a.view = a.kept[key]; a.view != nil {
		return a.view
	}
	make := a.Views[a.Route.View]
	if make == nil {
		make = func(*App) View { return notFound{} }
	}
	a.view = make(a)
	if key == "fleet" || key == "code" {
		a.kept[key] = a.view
	}
	return a.view
}

type notFound struct{}

func (notFound) Draw(d *ui.Doc) { d.Note(ui.Warn, "There is no such view.") }

// ---- the terminal ----

// Copy puts text on the clipboard of the terminal, also over SSH.
func (a *App) Copy(text, what string) {
	a.Go(func() { a.Wait(func() { a.send(clipMsg(text)) }) })
	a.Note("Copied " + what)
}

// OpenURL opens a page in the browser, or shows its address on a machine without one.
func (a *App) OpenURL(address string) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" { // it comes from the repository's remote or a flake input
		a.Toast(Toast{Kind: ToastError, Text: "Not a web address: " + address})
		return
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" {
		if bin, err := exec.LookPath("xdg-open"); err == nil {
			cmd := exec.Command(bin, u.String())
			if cmd.Start() == nil {
				go cmd.Wait()
				a.Note("Opened " + address + " in the browser")
				return
			}
		}
	}
	a.Alert(Spec{Title: "Open it in a browser", Pre: u.String()})
}

// Edit opens text in the user's own editor and returns it as saved, also what
// was saved before the editor failed. name is the file's path in the
// repository, for the editor's title and highlighting.
func (a *App) Edit(name, text string) (string, error) {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		for _, e := range []string{"nano", "vim", "vi"} {
			if _, err := exec.LookPath(e); err == nil {
				editor = e
				break
			}
		}
	}
	if editor == "" {
		return text, fmt.Errorf("there is no editor here: set EDITOR to the one you use")
	}
	dir, err := os.MkdirTemp("", "nixos-manager-") // 0700: only this user
	if err != nil {
		return text, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, filepath.Base(filepath.Clean("/"+name)))
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		return text, err
	}
	// EDITOR may hold arguments ("code --wait"): the shell splits it, as git does.
	cmd := exec.Command("sh", "-c", editor+` "$@"`, editor, file)
	a.Wait(func() { err = a.exec(cmd) })
	if err != nil {
		err = fmt.Errorf("the editor failed (%s): %w", editor, err)
	}
	b, readErr := os.ReadFile(file)
	if readErr != nil {
		return text, cmp.Or(err, readErr)
	}
	return string(b), err
}

// ---- tea.Model ----

// Init asks for what every view needs.
func (a *App) Init() tea.Cmd {
	return func() tea.Msg {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.Go(a.Start)
		return redrawMsg{}
	}
}

// Update takes what the terminal says.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch m := msg.(type) {
	case quitMsg:
		return a, tea.Quit
	case execMsg:
		return a, tea.ExecProcess(m.cmd, func(err error) tea.Msg { m.done <- err; return redrawMsg{} })
	case clipMsg:
		return a, tea.SetClipboard(string(m))
	case redrawMsg:
	case tickMsg:
		a.ticking = false
		a.pen.Tick++
	case tea.WindowSizeMsg:
		a.size = [2]int{m.Width, m.Height}
	case tea.FocusMsg:
		if !a.focus && a.Info != nil && !a.NeedLogin { // files may have changed elsewhere
			a.Go(a.Refresh)
		}
		a.focus = true
	case tea.BlurMsg:
		a.focus = false
	case tea.KeyPressMsg:
		if a.key(m.String(), m.Text) {
			return a, tea.Quit
		}
	case tea.PasteMsg:
		if do := a.top().Paste(m.Content); do != nil {
			a.Go(do)
		}
	case tea.MouseClickMsg:
		if m.Button == tea.MouseLeft {
			a.noted = false
			a.click(m.X, m.Y)
		}
	case tea.MouseWheelMsg:
		by, across := 3, 0
		switch m.Button {
		case tea.MouseWheelUp:
			by = -3
		case tea.MouseWheelLeft:
			across = -6
		case tea.MouseWheelRight:
			across = 6
		}
		if m.Mod.Contains(tea.ModShift) {
			across = 2 * by
		}
		a.wheel(m.X, m.Y, by, across)
	default:
		return a, nil
	}
	a.paint()
	if a.pen.Moves && !a.ticking {
		a.ticking = true
		return a, tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
	}
	return a, nil
}

// View is the screen as last painted.
func (a *App) View() tea.View {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := tea.NewView(ui.Screen(a.lines, a.size[0], a.theme))
	v.AltScreen, v.ReportFocus, v.MouseMode, v.WindowTitle = true, true, tea.MouseModeCellMotion, a.windowTitle()
	return v
}

// paint draws the state, and starts what the views asked for while drawing.
func (a *App) paint() {
	for range 5 {
		a.dirty.Store(false)
		a.effects, a.pen.Moves = nil, false
		a.laid, a.laidBefore = map[string]laidDiff{}, a.laid
		lines := a.draw(a.size[0], a.size[1])
		if len(a.effects) == 0 {
			a.lines = lines
			return
		}
		for _, fn := range a.effects {
			a.Go(fn)
		}
	}
	a.Redraw() // still asking: show what there is, soon
}

// key handles a key press; true leaves the console.
func (a *App) key(key, text string) bool {
	a.noted = false
	if key == "ctrl+c" {
		if len(a.DirtyFiles()) == 0 || a.leaving {
			return true
		}
		a.Go(a.leave)
		return false
	}
	if a.Info == nil && !a.NeedLogin { // still starting
		if key == "ctrl+r" {
			a.Go(a.Start)
		}
		return key == "q"
	}
	l := a.top()
	if key == "ctrl+t" && len(a.toasts.list) > 0 {
		a.toasts.active = !a.toasts.active
		return false
	}
	if key == "esc" {
		a.escape()
		return false
	}
	if !a.NeedLogin && len(a.dialogs) == 0 {
		switch key {
		case "ctrl+k":
			a.Go(a.OpenPalette)
			return false
		case "ctrl+r":
			a.Go(a.Start)
			return false
		case "ctrl+b":
			a.railOff = !a.railOff
			a.SetPref("rail", a.railOff)
			return false
		case "alt+left":
			a.Back()
			return false
		}
		if !l.Typing() {
			if v := goKeys[key]; v != "" && time.Since(a.pendG) < 1200*time.Millisecond {
				a.pendG = time.Time{}
				a.Open(v)
				return false
			}
			switch key {
			case "g":
				a.pendG = time.Now()
				return false
			case "/":
				l.Search()
				return false
			case "?":
				a.Go(a.help)
				return false
			case "backspace":
				a.Back()
				return false
			case "q":
				a.Go(a.leave)
				return false
			}
		}
	}
	if do, _ := l.Key(key, text); do != nil {
		a.Go(do)
	}
	return false
}

func (a *App) escape() {
	switch {
	case a.toasts.active:
		a.toasts.active = false
	case a.NeedLogin: // what is under the login stays as it is
	case len(a.dialogs) > 0:
		d := a.dialogs[len(a.dialogs)-1]
		d.dismiss()
	case a.layer.Escape() != nil: // a view closes something of its own
		a.Go(a.layer.Escape())
	case a.layer.Typing():
		a.layer.Focus = ""
		a.into = true
	case len(a.toasts.list) > 0:
		a.dismiss(a.toasts.list[len(a.toasts.list)-1].id)
	}
}

// Focus moves to a control of the view, as soon as it is drawn: the first one
// in the part ("secrets/new"), or the one in it named want.
func (a *App) Focus(part, want string) {
	in := "/view:" + a.Route.key() + "/" + part + "/"
	a.layer.Enter(in, in+want)
}

// GoTo moves to a control of the view, by its name, as soon as it is drawn, and
// scrolls it to the top.
func (a *App) GoTo(name string) { a.layer.Next(name) }

// top is the layer that has the keyboard.
func (a *App) top() *ui.Layer {
	switch {
	case a.NeedLogin:
		return &a.login.layer
	case a.toasts.active && len(a.toasts.list) > 0:
		return a.toasts.layer
	case len(a.dialogs) > 0:
		return &a.dialogs[len(a.dialogs)-1].layer
	}
	return a.layer
}

func (a *App) click(x, y int) {
	if do := a.toasts.click(x, y); do != nil {
		a.Go(do)
		return
	}
	l := a.top()
	if len(a.dialogs) > 0 && !a.NeedLogin {
		d := a.dialogs[len(a.dialogs)-1]
		x, y = x-d.x, y-d.y
	} else if a.NeedLogin {
		x, y = x-a.login.x, y-a.login.y
	}
	if do := l.Click(x, y); do != nil {
		a.Go(do)
	}
}

func (a *App) wheel(x, y, by, across int) {
	if len(a.dialogs) > 0 {
		d := a.dialogs[len(a.dialogs)-1]
		d.layer.Wheel(x-d.x, y-d.y, by, across)
		return
	}
	a.layer.Wheel(x, y, by, across)
}
