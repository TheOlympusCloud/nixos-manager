package app

import (
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// Dialog is a window over the console that has the keyboard until it closes.
type Dialog struct {
	Title string
	Tag   string
	Foot  string
	Tone  ui.Tone
	Kind  ui.Kind // Double when left out; Square for a menu, Heavy for a drawer
	W     int     // cells across, 72 when left out; never more than fit
	Draw  func(d *ui.Doc)
	// Leave is asked before Esc closes it; false keeps it open.
	Leave func() bool

	above  bool // the login too, which covers every other dialog
	layer  ui.Layer
	x, y   int
	closed chan struct{}
	app    *App
}

// Show opens a dialog and waits until it closes.
func (a *App) Show(d *Dialog) {
	d.app = a
	d.closed = make(chan struct{})
	a.dialogs = append(a.dialogs, d)
	a.busy.Add(-1) // a person may never answer; Close makes it busy again
	a.Wait(func() {
		select {
		case <-d.closed:
		case <-a.ctx.Done():
			a.busy.Add(1)
		}
	})
}

// dialog is the one that can be used now, if any.
func (a *App) dialog() *Dialog {
	for _, d := range slices.Backward(a.dialogs) {
		if d.above || !a.NeedLogin {
			return d
		}
	}
	return nil
}

// Close closes the dialog, and those opened over it.
func (d *Dialog) Close() {
	i := slices.Index(d.app.dialogs, d)
	if i < 0 {
		return
	}
	for _, x := range d.app.dialogs[i:] {
		d.app.busy.Add(1)
		close(x.closed)
	}
	d.app.dialogs = d.app.dialogs[:i]
}

// Focus moves to the control of this name.
func (d *Dialog) Focus(name string) { d.layer.Focus = "/" + name }

func (d *Dialog) dismiss() {
	if d.Leave == nil {
		d.Close()
		return
	}
	d.app.Go(func() {
		if d.Leave() {
			d.Close()
		}
	})
}

// Spec is a question or a message.
type Spec struct {
	Title   string
	Message string
	Pre     string // shown as it is: git's output, a list
	OK      string // the button, "OK" when left out
	Danger  bool
	Wide    bool
	Body    func(d *ui.Doc) // under the message
	above   bool            // the login too
}

func (a *App) ask(s Spec, cancel string, field *ui.Input, label string) bool {
	yes := false
	dlg := &Dialog{Title: s.Title, above: s.above}
	if s.Danger {
		dlg.Tone = ui.Err
	}
	if s.Wide {
		dlg.W = 110
	}
	accept := func() {
		if field != nil && field.Trim() == "" {
			return
		}
		yes = true
		dlg.Close()
	}
	dlg.Draw = func(d *ui.Doc) {
		if s.Message != "" {
			d.Text(s.Message)
			d.Gap()
		}
		if s.Pre != "" {
			d.Pre(s.Pre, ui.FgMuted)
			d.Gap()
		}
		if s.Body != nil {
			s.Body(d)
			d.Gap()
		}
		if field != nil {
			d.Ask(label, ui.Paint(ui.Accent, "λ ›"), ui.Field{In: field, Name: "value", W: d.W - 4, Enter: accept}.Ctl().Auto())
			d.Gap()
		}
		look, ok := ui.Primary, s.OK
		if s.Danger {
			look = ui.Danger
		}
		if ok == "" {
			ok = "OK"
		}
		yesButton := ui.ButtonAs(look, ok, accept)
		if cancel == "" {
			d.Flow(yesButton.Auto())
			return
		}
		noButton := ui.Button(cancel, dlg.Close)
		if field == nil { // Enter does the harmless thing first in a dangerous question
			if s.Danger {
				noButton.Auto()
			} else {
				yesButton.Auto()
			}
		}
		d.Flow(yesButton, noButton)
	}
	a.Show(dlg)
	return yes
}

// Confirm asks before something is done.
func (a *App) Confirm(s Spec) bool { return a.ask(s, "Cancel", nil, "") }

// Prompt asks for a value; "" when cancelled.
func (a *App) Prompt(s Spec, label, value string) string {
	in := ui.NewInput(value)
	if !a.ask(s, "Cancel", in, label) {
		return ""
	}
	return in.Text()
}

// Alert says something that has to be read.
func (a *App) Alert(s Spec) {
	if s.OK == "" {
		s.OK = "Close"
	}
	a.ask(s, "", nil, "")
}

// Pick offers a list and returns the index of what was picked, -1 for nothing.
func (a *App) Pick(title string, options []string, current int) int {
	picked := -1
	find := &ui.Input{}
	dlg := &Dialog{Title: title, Kind: ui.Square, W: 24}
	for _, o := range options {
		dlg.W = max(dlg.W, ui.Width(o)+10)
	}
	dlg.W = min(dlg.W, 90)
	dlg.Focus(options[max(0, current)])
	dlg.Draw = func(d *ui.Doc) {
		if len(options) > 12 {
			d.Flow(ui.Paint(ui.Accent, "λ ›"), ui.Field{In: find, Name: "find", W: d.W - 4, Search: true, Hint: "find"}.Ctl().Auto())
		}
		for i, o := range options {
			if q := strings.ToLower(find.Trim()); q != "" && !strings.Contains(strings.ToLower(o), q) {
				continue
			}
			mark := "  "
			if i == current {
				mark = "✓ "
			}
			d.Row(ui.Row{Key: o, Text: ui.L(ui.Paint(ui.Accent, mark), o), Do: func() {
				picked = i
				dlg.Close()
			}})
		}
	}
	a.Show(dlg)
	return picked
}

// ---- toasts ----

// ToastKind says how a toast looks and how long it stays: an error until it is
// dismissed, Busy until another one with its Key replaces it.
type ToastKind uint8

const (
	ToastInfo ToastKind = iota
	ToastOK
	ToastError
	ToastBusy
)

// Do is something a toast offers.
type Do struct {
	Label string
	Run   func()
}

// Toast is a message in the corner.
type Toast struct {
	Kind    ToastKind
	Title   string
	Text    string
	Actions []Do
	Key     string // replaces the toast on screen with the same one

	id int
}

type toasts struct {
	list   []Toast
	next   int
	quiet  int
	active bool // the keyboard is in them
	layer  *ui.Layer
	x, y   int
	stay   bool // they do not go by themselves: a slow test still finds them
}

// Toast shows a message. While a batch runs Quietly only errors show.
func (a *App) Toast(t Toast) {
	if a.toasts.quiet > 0 && t.Kind != ToastError {
		return
	}
	a.toasts.next++
	t.id = a.toasts.next
	if i := slices.IndexFunc(a.toasts.list, func(o Toast) bool { return t.Key != "" && o.Key == t.Key }); i >= 0 {
		a.toasts.list[i] = t
	} else {
		if len(a.toasts.list) == 4 {
			i := max(0, slices.IndexFunc(a.toasts.list, func(o Toast) bool { return o.Kind != ToastBusy }))
			a.toasts.list = slices.Delete(a.toasts.list, i, i+1)
		}
		a.toasts.list = append(a.toasts.list, t)
	}
	a.ticker = t.Text
	if t.Title != "" {
		a.ticker = t.Title + ": " + t.Text
	}
	if t.Kind == ToastError || t.Kind == ToastBusy || a.toasts.stay {
		return
	}
	life := 5 * time.Second
	if len(t.Actions) > 0 {
		life = 8 * time.Second
	}
	a.Go(func() {
		for a.Sleep(life) {
			if !a.toasts.active { // someone is reading them
				a.dismiss(t.id)
				return
			}
		}
	})
}

func (a *App) dismiss(id int) {
	a.toasts.list = slices.DeleteFunc(a.toasts.list, func(t Toast) bool { return t.id == id })
	if len(a.toasts.list) == 0 {
		a.toasts.active = false
	}
}

// Quietly runs a batch of edits without a toast for each; errors still show.
func (a *App) Quietly(fn func()) {
	a.toasts.quiet++
	defer func() { a.toasts.quiet-- }()
	fn()
}

// Report shows an error, with what failed in front.
func (a *App) Report(err error, title string) {
	if err == nil || isLoggedOut(err) { // the login screen says that
		return
	}
	t := Toast{Kind: ToastError, Title: title, Text: err.Error()}
	if unreachable(err) { // one message for all that fails with it
		a.Offline = err.Error()
		t.Key = "offline"
	}
	a.Toast(t)
}

// Note says something in the bottom line.
func (a *App) Note(text string) { a.ticker, a.noted = text, true }

// dropToast takes the toast with this key off the screen.
func (a *App) dropToast(key string) {
	a.toasts.list = slices.DeleteFunc(a.toasts.list, func(t Toast) bool { return t.Key == key })
}

func (t *toasts) click(x, y int) func() {
	if len(t.list) == 0 {
		return nil
	}
	return t.layer.Click(x-t.x, y-t.y)
}

// ViewChanges is the action most toasts offer after an edit.
func (a *App) ViewChanges() []Do {
	return []Do{{"View changes", func() {
		if len(a.dialogs) > 0 { // a drawer that stays open after an edit
			a.dialogs[0].Close()
		}
		a.Open("changes")
	}}}
}
