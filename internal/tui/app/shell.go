package app

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func itoa(n int) string { return strconv.Itoa(n) }

// views are the entries of the navigation, in order: g and the key goes there.
var views = []struct{ view, label, icon, key, words string }{
	{"fleet", "Fleet", "◈", "f", "graph map overview"},
	{"machines", "Machines", "▣", "m", "hosts computers"},
	{"packages", "Packages", "◫", "p", "software matrix"},
	{"services", "Services", "≋", "s", "programs features matrix"},
	{"modules", "Modules", "□", "u", "fleet modules bundles roles enable per machine options"},
	{"options", "Options", "≔", "o", "settings nixos configure"},
	{"health", "Health", "♥", "a", "insights findings fix security problems"},
	{"deployments", "Deployments", "⇉", "d", "comin rollout deployed commit machines behind failed report token"},
	{"dependencies", "Dependencies", "▦", "n", "installed closure store paths libraries versions nix-tree why depends"},
	{"inputs", "Inputs", "↧", "i", "flake lock nixpkgs update"},
	{"changes", "Changes", "±", "c", "commit stage diff working copy"},
	{"history", "History", "↺", "h", "log commits revert"},
	{"code", "Code", "λ", "e", "editor files"},
	{"settings", "Settings", "⚙", ",", "tokens mcp remote shortcuts"},
}

var goKeys = func() map[string]string {
	out := map[string]string{}
	for _, v := range views {
		out[v.key] = v.view
	}
	return out
}()

func title(view string) string {
	for _, v := range views {
		if v.view == view {
			return v.label
		}
	}
	return ""
}

func (a *App) windowTitle() string {
	if a.NeedLogin || a.Info == nil {
		return "nixos-manager"
	}
	return ui.Clean("nixos-manager · " + a.where())
}

// where is the title of what is on screen: Machines › workstation.
func (a *App) where() string {
	t := title(a.Route.View)
	if p := a.Route.Part(0); p != "" && (a.Route.View == "machines" || a.Route.View == "options" || a.Route.View == "modules") {
		t += " › " + TargetName(p)
	}
	return t
}

// draw lays out the whole screen: w by h cells.
func (a *App) draw(w, h int) []ui.Line {
	a.frame++
	if w < 40 || h < 12 {
		return []ui.Line{ui.L("nixos-manager needs a terminal of"), ui.L("at least 40 by 12 cells.")}
	}
	var lines []ui.Line
	switch {
	case a.Info == nil && !a.NeedLogin:
		return a.boot(w, h)
	case a.Info == nil:
		lines = a.sky(w, h)
	default:
		lines = a.shell(w, h)
	}
	dialogs := func(aboveLogin bool) {
		for _, d := range a.dialogs {
			if (d.above && a.NeedLogin) == aboveLogin {
				ui.Dim(lines)
				d.draw(a, lines, w, h)
			}
		}
	}
	dialogs(false)
	if a.NeedLogin {
		if a.Info != nil {
			ui.Dim(lines)
		}
		a.login.draw(a, lines, w, h)
	}
	dialogs(true)
	a.toasts.draw(a, lines, w, h)
	a.closeLogs()
	return lines
}

func (a *App) shell(w, h int) []ui.Line {
	collapsed := a.railOff || w < 100
	rail := 26
	if collapsed {
		rail = 7
	}
	body := h - 1 // the mode line
	name := "view:" + a.Route.key()
	if a.into {
		a.into = false
		a.layer.Enter("/"+name+"/", a.focused[a.Route.key()])
	}
	top := 0
	lines := a.layer.Draw(w+2, h, false, &a.pen, func(d *ui.Doc) {
		d.Rows = body
		d.Columns(0,
			ui.Col{W: rail, Draw: func(d *ui.Doc) { d.In("rail", func() { a.rail(d, collapsed) }) }},
			ui.Col{Share: 1, Draw: func(d *ui.Doc) {
				d.In("top", func() { a.topBar(d) })
				top = d.Len()
				d.Scroll(name, body-d.Len(), false, a.Current().Draw)
			}})
		d.Line(a.modeLine(w))
	})
	if step := a.pen.Tick - a.arrived; !a.pen.Still && step < h/9+2 { // the view appears from the top down
		a.pen.Moves = true
		in := make([]ui.Line, 0, body)
		for _, l := range lines[top:body] {
			in = append(in, l.Skip(rail+2))
		}
		ui.Realise(in, step)
		ui.Over(lines, in, rail+2, top, w-rail-2)
	}
	return lines
}

var snowflake = []string{"  ╲  λ  ╱  ", "   ╲ │ ╱   ", "λ ───❄─── λ", "   ╱ │ ╲   ", "  ╱  λ  ╲  "}

func (a *App) rail(d *ui.Doc, collapsed bool) {
	brand := "❄ nixos-manager"
	if collapsed {
		brand = "❄"
	}
	changes, failed, deploying, checking := 0, 0, false, false
	if a.Status != nil {
		changes = len(a.Status.Files)
	}
	if a.Overview != nil {
		for _, m := range a.Overview.Machines {
			deploying = deploying || m.Progress != nil
			if m.State == "failed" {
				failed++
			}
		}
	}
	for _, j := range a.Jobs {
		checking = checking || active(j.State) && (j.Kind == "check" || j.Kind == "lock" || j.Kind == "update")
	}
	findings, worst := logic.Serious(a.Insights), ui.Yellow
	for _, i := range findings {
		if i.Severity == "error" {
			worst = ui.Red
		}
	}
	item := func(d *ui.Doc, view, label, icon, key string) {
		badge := ui.L(ui.Faint("g" + key))
		count := func(n int, c ui.Color) {
			if n > 0 {
				badge = ui.L(ui.Paint(c, itoa(n)))
			}
		}
		switch view {
		case "changes":
			count(changes, ui.Accent)
			if checking {
				badge = append(ui.L(d.Spin(), " "), badge...)
			}
		case "deployments":
			count(failed, ui.Red)
			if deploying {
				badge = append(ui.L(d.Spin(), " "), badge...)
			}
		case "health":
			count(len(findings), worst)
		}
		here := a.Route.View == view
		face := ui.L(ui.Paint(ui.Accent, icon), " ", label)
		if collapsed {
			face = ui.L(ui.Paint(ui.Accent, icon))
			if text := badge.String(); strings.HasPrefix(text, "g") {
				badge = nil
			} else if badge.Width() > 1 { // no room for two digits, or for the number of what turns
				badge = ui.L(ui.Span{Text: string([]rune(text)[:1]), Style: badge[0].Style})
				if text[0] >= '0' && text[0] <= '9' {
					badge[0].Text = "+"
				}
			}
		}
		line := append(face.Pad(d.W-badge.Width()), badge...)
		if here {
			line = ui.L(line.String()).Reverse(ui.AccentFill)
		}
		d.Flow(ui.LinkOn(line, func() { a.Open(view) }).Name(view).Hint("Go to " + label + " (g " + key + ")"))
	}
	d.Frame(ui.Frame{Title: brand, H: d.Rows}, func(d *ui.Doc) {
		find := ui.L(ui.Muted("⌕ Search…")).Pad(d.W - 2)
		if collapsed {
			find = ui.L(ui.Muted("⌕"))
		} else {
			find = append(find, ui.Faint("^K"))
		}
		d.Flow(ui.LinkOn(find, a.OpenPalette).Name("palette").Hint("Search and run commands (Ctrl+K)"))
		d.Rule()
		for _, v := range views[:len(views)-1] {
			item(d, v.view, v.label, v.icon, v.key)
		}
		rest := d.Rows - d.Len() - 2
		if art := len(snowflake) + 1; !collapsed && rest >= art+1 {
			for range rest - art {
				d.Line("")
			}
			for _, l := range a.flake(d) {
				d.Line(strings.Repeat(" ", (d.W-11)/2), l)
			}
			d.Line("")
		} else {
			for range max(0, rest) {
				d.Line("")
			}
		}
		last := views[len(views)-1]
		item(d, last.view, last.label, last.icon, last.key)
		label := "◧ Collapse"
		if collapsed {
			label = "◨"
		}
		d.Flow(ui.LinkOn(ui.L(ui.Muted(label)), func() { a.railOff = !a.railOff; a.SetPref("rail", a.railOff) }).Name("collapse").Hint("Collapse or expand the navigation (Ctrl+B)"))
	})
}

// flake is the snowflake, its six λ arms lit in turn.
func (a *App) flake(d *ui.Doc) []ui.Line {
	arms := [][2]int{{0, 5}, {0, 8}, {2, 10}, {4, 8}, {4, 5}, {2, 0}}
	at := arms[d.Tick()/4%6]
	var out []ui.Line
	for y, row := range snowflake {
		rs := []rune(row)
		for x, r := range rs {
			if r == 'λ' && !(y == at[0] && max(x-at[1], at[1]-x) < 3) {
				rs[x] = '·'
			}
		}
		out = append(out, ui.L(ui.Paint(ui.Accent, string(rs))))
	}
	return out
}

func (a *App) topBar(d *ui.Doc) {
	bar := func(d *ui.Doc) {
		line := ui.L(ui.Paint(ui.Accent, "λ "), ui.Strong(a.where()))
		tone, text, hint, route := a.modelState()
		mark := tone.Mark()
		if tone == ui.Info {
			mark = d.Spin()
		}
		sep := ui.Paint(ui.Border, "│")
		items := []any{ui.LinkOn(ui.L(mark, " "+text), func() { a.Open(route) }).Name("model").Hint(hint), sep}
		busy := a.Busy != ""
		branch := a.Branch()
		if branch == "" {
			branch = "…"
		}
		items = append(items, ui.LinkOn(ui.L(ui.Paint(ui.Accent, "⎇ "), branch, ui.Paint(ui.Accent, " ▾")), a.BranchMenu).Name("branch").Hint("Switch, create or merge branches").Off(busy))
		missing := a.NoRemote()
		if st := a.Status; st != nil {
			switch {
			case st.Upstream != "":
				if st.Behind > 0 {
					items = append(items, ui.LinkOn(ui.L(ui.Paint(ui.Yellow, "↓"+itoa(st.Behind)+" new on Forgejo")), func() { a.PullOrPush("pull") }).Name("incoming").
						Hint("Forgejo has "+logic.Plural(st.Behind, "commit")+" this console does not have yet: pull").Off(busy))
				}
				items = append(items, ui.Muted("↑"+itoa(st.Ahead)+" ↓"+itoa(st.Behind)))
			case missing == "":
				items = append(items, ui.Muted("Not pushed yet"))
			}
		}
		sync := func(kind, idle, now, hint string) *ui.Ctl {
			if a.Busy == kind {
				idle = now
			}
			if missing != "" {
				hint = missing
			}
			return ui.Button(idle, func() { a.PullOrPush(kind) }).Name(kind).Hint(hint).Off(busy)
		}
		items = append(items, sync("pull", "Pull", "Pulling…", "Pull from the remote"), sync("push", "Push", "Pushing…", "Push to the remote; the machines deploy what is pushed"),
			sep, ui.LinkOn(ui.L(ui.Strong(initials(a.Info.Author)), ui.Paint(ui.Accent, " ▾")), a.accountMenu).Name("account").Hint("Account menu"))
		d.Row(ui.Row{Key: "bar", Text: line, Items: items})
	}
	if d.Rows > 34 {
		d.Frame(ui.Frame{}, bar)
	} else {
		bar(d)
		d.Rule()
	}
	a.banner(d)
}

// modelState is what the top bar says of the evaluation, and where a click goes.
func (a *App) modelState() (tone ui.Tone, text, hint, route string) {
	m := a.Model
	switch {
	case a.Offline != "":
		return ui.Err, "Server unreachable", a.Offline, a.Route.String()
	case m == nil && a.LoadError != "":
		return ui.Err, "Model unavailable", a.LoadError, "fleet"
	case m == nil:
		return ui.Info, "Evaluating…", "Nix is evaluating every machine of the flake", "fleet"
	case m.Error != "" && noNix.MatchString(m.Error):
		return ui.Err, "Nix not installed", logic.FirstLine(m.Error), "fleet"
	case m.Error != "":
		return ui.Err, "Flake does not evaluate", logic.FirstLine(m.Error), "fleet"
	}
	n := len(m.Hosts)
	var broken []string
	for _, h := range m.Hosts {
		if h.Error != "" {
			broken = append(broken, h.Name)
		}
	}
	busy := ""
	if a.Computing {
		busy = " · re-evaluating"
	}
	text = itoa(n-len(broken)) + "/" + itoa(n) + " OK" + busy
	switch {
	case len(broken) == 1:
		return ui.Warn, text, broken[0] + " does not evaluate. Open " + broken[0] + ".", MachineLink(broken[0])
	case len(broken) > 1:
		return ui.Warn, text, strings.Join(broken, ", ") + " do not evaluate. Open Health.", "health"
	case a.Computing:
		return ui.Info, text, "Every machine evaluates. Open Health.", "health"
	}
	return ui.OK, text, "Every machine evaluates. Open Health.", "health"
}

// initials of a commit author, "Ada Lovelace <ada@example.org>": AL.
func initials(author string) string {
	name, _, _ := strings.Cut(author, "<")
	out := ""
	for _, w := range strings.Fields(name) {
		if len(out) < 2 {
			out += strings.ToUpper(string([]rune(w)[:1]))
		}
	}
	if out == "" {
		return "U"
	}
	return out
}

func (a *App) accountMenu() {
	dlg := &Dialog{Title: "Account", Kind: ui.Square, W: 50}
	dlg.Draw = func(d *ui.Doc) {
		if a.Info != nil && a.Info.Author != "" {
			d.Text(ui.Muted("Commits are made as " + a.Info.Author))
			d.Rule()
		}
		d.Row(ui.Row{Key: "tokens", Text: ui.L("Tokens and MCP"), Do: func() { dlg.Close(); a.Open("settings/tokens") }})
		d.Row(ui.Row{Key: "logout", Text: ui.L("Log out"), Do: func() { dlg.Close(); a.LogOut() }})
	}
	a.Show(dlg)
}

// updateGuide says how to have the host install updates.
const updateGuide = "https://github.com/TheOlympusCloud/nixos-manager#update-from-the-web-interface"

// banner says above every view that nixos-manager has a new version, is being
// updated, or failed to.
func (a *App) banner(d *ui.Doc) {
	st := a.Updating.Status
	if st == nil {
		return
	}
	n := logic.NoticeOf(st)
	if n == nil {
		return
	}
	var items []any
	say := func(mark any) { // word by word, so that a long one goes on in the next row
		items = append(items, mark)
		for _, word := range strings.Fields(n.Text) {
			items = append(items, word)
		}
	}
	switch n.Tone {
	case "busy":
		say(d.Spin())
		items = append(items, ui.Link("Log", func() { a.Open("settings") }))
	case "err":
		say(ui.Err.Mark())
		items = append(items, ui.Link("See why", func() { a.Open("settings") }))
	default:
		say(ui.Info.Mark())
		if st.URL != "" {
			items = append(items, ui.Link("What’s new ↗", func() { a.OpenURL(st.URL) }))
		}
	}
	switch n.Action {
	case "update":
		label := "Update now"
		if n.Tone == "err" {
			label = "Try again"
		}
		items = append(items, ui.ButtonAs(ui.Primary, label, a.StartSelfUpdate).Off(a.Updating.Starting))
	case "howto":
		items = append(items, ui.Link("How to update ↗", func() { a.OpenURL(updateGuide) }))
	}
	d.Flow(items...)
}

// modeLine is the bottom row: where you are, the findings, what the focused
// control does or what the server last did, the keys, and the time.
func (a *App) modeLine(w int) ui.Line {
	left := ui.L(ui.Span{Text: " λ " + a.repoName() + " ", Style: ui.Style{FG: ui.OnAccent, BG: ui.Accent, Bold: true}})
	if b := a.Branch(); b != "" {
		left = append(left, ui.L(" ", ui.Paint(ui.Accent, "⎇ "), b)...)
	}
	if a.InsightsReady {
		n := map[string]int{}
		for _, i := range a.Insights {
			n[i.Severity]++
		}
		left = append(left, ui.L("  ", ui.Err.Mark(), " "+itoa(n["error"])+" ", ui.Warn.Mark(), " "+itoa(n["warning"])+" ", ui.Info.Mark(), " "+itoa(n["info"]))...)
	}
	var warn ui.Line
	if st := a.Updating.Status; st != nil && a.Version != "" && st.Version != "" && st.Version != a.Version {
		warn = ui.L(ui.Paint(ui.Yellow, "▲ this program is "+a.Version+", the server "+st.Version+"  "))
	}
	var keys []ui.Line
	key := func(k, label string) {
		keys = append(keys, ui.L(ui.Span{Text: k, Style: ui.Style{FG: ui.FgStrong, BG: ui.BgActive}}, ui.Muted(" "+label+"  ")))
	}
	for _, b := range a.layer.Binds() {
		key(b.Key, b.Label)
	}
	if len(a.toasts.list) > 0 {
		key("^T", "messages")
	}
	key("^K", "palette")
	key("?", "keys")
	clock := ui.Strong(time.Now().Format("15:04 "))
	middle := ui.L()
	switch {
	case a.Offline != "":
		middle = ui.L(ui.Err.Mark(), " ", ui.Paint(ui.Red, a.Offline+" Trying again…"))
	case a.layer.Hint() != "" && !a.noted:
		middle = ui.L(ui.Paint(ui.Accent, "› "), a.layer.Hint())
	case a.ticker != "":
		middle = ui.L(ui.Paint(ui.Accent, "› "), ui.Muted(logic.FirstLine(a.ticker)))
	}
	right := ui.L(warn, ui.Join("", keys...), clock)
	need := max(24, min(middle.Width(), 60))
	for len(keys) > 0 && w-left.Width()-right.Width()-2 < need { // the keys give way to what is said
		keys = keys[:len(keys)-1]
		right = ui.L(warn, ui.Join("", keys...), clock)
	}
	room := w - left.Width() - right.Width() - 2
	return append(append(append(left, ui.L("  ")...), middle.Cut(max(0, room-1)).Pad(max(0, room))...), right...).On(ui.BgRaised)
}

func (a *App) repoName() string {
	if a.Info == nil {
		return "nixos-manager"
	}
	remote := strings.TrimRight(strings.TrimSuffix(a.Info.Remote, ".git"), "/")
	parts := strings.FieldsFunc(remote, func(r rune) bool { return r == '/' || r == ':' })
	if n := len(parts); n > 0 {
		return strings.Join(parts[max(0, n-2):], "/")
	}
	if name := logic.Base(strings.TrimRight(a.Info.Root, "/")); name != "" {
		return name
	}
	return "nixos-manager"
}

// ---- windows over the console ----

func (dlg *Dialog) draw(a *App, base []ui.Line, w, h int) {
	width := dlg.W
	if width == 0 {
		width = 72
	}
	width = min(width, w-4)
	kind := dlg.Kind
	if kind == ui.Round {
		kind = ui.Double
	}
	rows := dlg.layer.Draw(width-4, h-4, true, &a.pen, dlg.Draw)
	tag := dlg.Tag
	if tag == "" {
		tag = "Esc"
	}
	foot := dlg.Foot
	if hint := dlg.layer.Hint(); hint != "" { // the bottom line speaks for the screen underneath
		foot = ui.L(hint).Cut(width - 8).String()
	}
	box := ui.Box(ui.Frame{Kind: kind, Title: dlg.Title, Tag: tag, Foot: foot, Tone: dlg.Tone}, width, rows)
	x, y := (w-width)/2, max(0, (h-len(box))/3)
	dlg.x, dlg.y = x+2, y+1
	ui.Over(base, box, x, y, width)
}

func (t *toasts) draw(a *App, base []ui.Line, w, h int) {
	if len(t.list) == 0 {
		return
	}
	width := min(58, w-2)
	rows := t.layer.Draw(width+2, h-2, true, &a.pen, func(d *ui.Doc) {
		for _, x := range t.list {
			tone := [...]ui.Tone{ui.Info, ui.OK, ui.Err, ui.Info}[x.Kind]
			tag := ""
			if t.active {
				tag = "Esc"
			}
			d.In(itoa(x.id), func() {
				d.Frame(ui.Frame{Tone: tone, Title: x.Title, Tag: tag}, func(d *ui.Doc) {
					mark := tone.Mark()
					if x.Kind == ToastBusy {
						mark = d.Spin()
					}
					text := x.Text
					if n := []rune(text); len(n) > 600 {
						text = string(n[:600]) + "…"
					}
					for i, l := range strings.Split(text, "\n") {
						if i == 0 {
							d.Hang(mark, l)
						} else {
							d.Hang(" ", l)
						}
					}
					items := []any{}
					for _, do := range x.Actions {
						items = append(items, ui.Button(do.Label, func() { a.dismiss(x.id); do.Run() }))
					}
					d.Flow(append(items, ui.Link("Dismiss", func() { a.dismiss(x.id) }))...)
				})
			})
		}
	})
	t.x, t.y = w-width, max(0, h-1-len(rows))
	ui.Over(base, rows, t.x, t.y, width)
}

// ---- before the console: connecting, and the login ----

// sky is a field of stars, a few of them twinkling.
func (a *App) sky(w, h int) []ui.Line {
	tick := 0
	if !a.pen.Still {
		a.pen.Moves = true
		tick = a.pen.Tick / 6
	}
	out := make([]ui.Line, h)
	for y := range out {
		row := []rune(strings.Repeat(" ", w))
		for x := range row {
			switch n := uint32(x*7919+y*104729) * 2654435761 >> 16; {
			case n%97 == 0:
				row[x] = []rune("·∙•∙")[(tick+int(n>>7))%4]
			case n%61 == 0:
				row[x] = '·'
			}
		}
		out[y] = ui.L(ui.Paint(ui.Border, string(row)))
	}
	return out
}

func (a *App) boot(w, h int) []ui.Line {
	lines := a.sky(w, h)
	var l ui.Layer
	width := min(72, w-4)
	rows := l.Draw(width+2, h, true, &a.pen, func(d *ui.Doc) {
		mid := func(l ui.Line) { d.Line(strings.Repeat(" ", max(0, (d.W-l.Width())/2)), l) }
		for _, l := range a.flake(d) {
			mid(l)
		}
		d.Gap()
		if a.Offline == "" {
			mid(ui.L("Loading nixos-manager…"))
			mid(ui.L(ui.Muted(a.API.Base)))
			return
		}
		d.Note(ui.Err, a.Offline)
		d.Gap()
		mid(ui.L(ui.Muted("Trying again…  ^R now · q quit")))
	})
	ui.Over(lines, rows, (w-width)/2, max(0, (h-len(rows))/3), width)
	return lines
}

type login struct {
	layer    ui.Layer
	password ui.Input
	err      string
	busy     bool
	x, y     int
}

func (l *login) draw(a *App, base []ui.Line, w, h int) {
	l.password.Secret = true
	submit := func() {
		if l.busy || l.password.Text() == "" {
			return
		}
		l.busy, l.err = true, ""
		err := a.LogIn(l.password.Text())
		l.busy = false
		if err == nil {
			l.password.Set("")
		} else if l.err = err.Error(); isLoggedOut(err) {
			l.err = "Wrong password."
		}
	}
	width := min(60, w-4)
	rows := l.layer.Draw(width-4, h-2, true, &a.pen, func(d *ui.Doc) {
		for _, row := range a.flake(d) {
			d.Line(strings.Repeat(" ", max(0, (d.W-11)/2)), row)
		}
		d.Gap()
		d.Text("Your fleet's NixOS configuration, in one place.")
		d.Text(ui.Muted(a.API.Base))
		d.Gap()
		d.Flow(ui.Paint(ui.Accent, "Password ›"), ui.Field{In: &l.password, Name: "password", W: d.W - 12, Enter: submit}.Ctl().Auto())
		if l.err != "" {
			d.Note(ui.Err, ui.Paint(ui.Red, l.err))
		}
		if dirty := a.DirtyFiles(); len(dirty) > 0 {
			d.Gap()
			d.Note(ui.Warn, "Not saved yet: "+logic.List(dirty)+". Log in to save.")
		}
		d.Gap()
		label := "Log in"
		if l.busy {
			label = "Logging in…"
		}
		d.Flow(ui.ButtonAs(ui.Primary, label, submit).Off(l.busy || l.password.Text() == ""), ui.Button("Quit", a.leave))
	})
	box := ui.Box(ui.Frame{Kind: ui.Double, Title: "❄ nixos-manager"}, width, rows)
	x, y := (w-width)/2, max(0, (h-len(box))/3)
	l.x, l.y = x+2, y+1
	ui.Over(base, box, x, y, width)
}

// ---- keys ----

// Keys lists the keys that work everywhere.
func Keys(d *ui.Doc) {
	d.Pairs(
		ui.P("↑ ↓ ← →", "Move to the next control that way; the page scrolls with it"),
		ui.P("Tab, Shift+Tab", "The next or previous control"),
		ui.P("Enter, Space", "Use the control"),
		ui.P("PgUp, PgDn, Home, End", "Scroll"),
		ui.P("Esc", "Leave a field, close a window, dismiss a message"),
		ui.P("Ctrl+K", "Search and run commands"),
		ui.P("/", "Search in this view"),
		ui.P("Alt+←, Backspace", "Back to where you were"),
		ui.P("Ctrl+T", "Into the messages in the corner, and back"),
		ui.P("Ctrl+B", "Collapse or expand the navigation"),
		ui.P("Ctrl+R", "Read everything from the server again"),
		ui.P("q, Ctrl+C", "Quit"),
	)
	d.Section("Go to: g, then")
	var items []any
	for _, v := range views {
		items = append(items, ui.L(ui.Code(v.key), " ", v.label, "  "))
	}
	d.Flow(items...)
	d.Gap()
	d.Text(ui.Muted("The mouse works too: click what you see, scroll with the wheel. Hold Shift to select text."))
}

func (a *App) help() {
	dlg := &Dialog{Title: "Keys", W: 84}
	dlg.Draw = func(d *ui.Doc) {
		Keys(d)
		if binds := a.layer.Binds(); len(binds) > 0 {
			d.Section("In this view")
			for _, b := range binds {
				d.Pairs(ui.P(b.Key, b.Label))
			}
		}
		d.Gap()
		d.Flow(ui.ButtonAs(ui.Primary, "Close", dlg.Close).Auto())
	}
	a.Show(dlg)
}

// ---- the palette ----

type command struct {
	logic.Candidate
	detail string
	run    func()
}

// OpenPalette searches machines, packages, options, files and actions.
func (a *App) OpenPalette() {
	query := &ui.Input{}
	var options []core.OptionDoc
	note, seq := "", 0
	host := ""
	if hs := a.Healthy(); len(hs) > 0 {
		host = hs[0].Name
	}
	var recent []string
	a.Pref("recent", &recent)
	all := a.commands()
	foot := "↑↓ move · Enter open · Esc close"
	if host != "" {
		foot += " · Options from " + host
	}
	dlg := &Dialog{Title: "Search and run", W: 96, Foot: foot}
	pick := func(c command) {
		ids := append([]string{c.ID}, recent...)
		for i := 1; i < len(ids); i++ {
			if ids[i] == c.ID {
				ids = append(ids[:i], ids[i+1:]...)
				break
			}
		}
		a.SetPref("recent", ids[:min(6, len(ids))])
		dlg.Close()
		c.run()
	}
	type shown struct {
		command
		hits []int
	}
	results := func() []shown {
		q := query.Trim()
		byID := map[string]command{}
		cands := []logic.Candidate{}
		add := func(c command) {
			byID[c.ID] = c
			cands = append(cands, c.Candidate)
		}
		for _, c := range all {
			add(c)
		}
		var out []shown
		if q == "" {
			seen := map[string]bool{}
			for _, id := range recent {
				if c, ok := byID[id]; ok {
					c.Group, seen[id] = "Recent", true
					out = append(out, shown{c, nil})
				}
			}
			for _, c := range all {
				if (c.Group == "Actions" || c.Group == "Views") && !seen[c.ID] {
					out = append(out, shown{c, nil})
				}
			}
			return out
		}
		for _, o := range options {
			first := ""
			if o.Description != nil {
				first, _, _ = strings.Cut(*o.Description, ". ")
			}
			if rs := []rune(first); len(rs) > 90 {
				first = string(rs[:90])
			}
			add(command{logic.Candidate{ID: "o:" + o.Name, Group: "Options", Label: o.Name}, first, func() {
				name := url.QueryEscape(o.Name)
				a.Open(Link("options", host) + "?o=" + name + "&q=" + name)
			}})
		}
		order := []string{"Recent", "Actions", "Views", "Machines", "Packages", "Services and programs", "Options", "Files"}
		limits := map[string]int{"Machines": 6, "Packages": 6, "Services and programs": 6, "Options": 8, "Files": 8}
		for _, r := range logic.Rank(cands, q, order, limits) {
			out = append(out, shown{byID[r.ID], r.Match.Hits})
		}
		return out
	}
	search := func() {
		q := query.Trim()
		seq++
		mine := seq
		options, note = nil, ""
		if len(q) < 3 || host == "" || strings.ContainsAny(q, " \t") {
			return
		}
		note = "Searching options…"
		if !a.Sleep(160*time.Millisecond) || mine != seq {
			return
		}
		r, err := a.API.SearchOptions(host, q, 8, false)
		if mine != seq {
			return
		}
		note = ""
		if err == nil && r.State == "ready" {
			options = r.Results
		} else if err == nil {
			note = "The option index is being built; try again in a minute."
		}
	}
	found := results()
	dlg.Draw = func(d *ui.Doc) {
		found = results()
		first := func() {
			if len(found) > 0 {
				pick(found[0].command)
			}
		}
		d.Flow(ui.Paint(ui.Accent, "λ ›"), ui.Field{
			In: query, Name: "query", W: d.W - 4, Hint: "Search machines, packages, options, files, actions…", Enter: first, Change: search,
		}.Ctl().Auto())
		d.Rule()
		d.Scroll("results", max(6, min(24, d.Rows-3)), false, func(d *ui.Doc) {
			group := ""
			for _, r := range found {
				if r.Group != group {
					group = r.Group
					d.Line(ui.Span{Text: group, Style: ui.Style{FG: ui.FgMuted, Bold: true}})
				}
				line := ui.L("  ")
				for _, part := range logic.Highlight(r.Label, r.hits) {
					if part.Hit {
						line = append(line, ui.Span{Text: part.Text, Style: ui.Style{FG: ui.AccentStrong, Bold: true, Underline: true}})
					} else {
						line = append(line, ui.L(part.Text)...)
					}
				}
				if r.detail != "" {
					line = append(line, ui.Muted("  "+r.detail))
				}
				d.Row(ui.Row{Key: r.Group + r.ID, Text: line, Do: func() { pick(r.command) }})
			}
			if len(found) == 0 {
				d.Text(ui.Muted("Nothing matches “" + query.Trim() + "”."))
			}
			if note != "" {
				d.Text(ui.Muted(note))
			}
		})
	}
	a.Show(dlg)
	seq++ // no search goes on after it
}

// commands is what the palette offers besides the options, which it searches on the server.
func (a *App) commands() []command {
	staged := false
	if a.Status != nil {
		for _, f := range a.Status.Files {
			staged = staged || f.Staged != ""
		}
	}
	var out []command
	add := func(group, id, label, detail, words string, run func()) {
		out = append(out, command{logic.Candidate{ID: id, Group: group, Label: label, Keywords: words}, detail, run})
	}
	action := func(id, label, detail, words string, run func()) { add("Actions", "a:"+id, label, detail, words, run) }
	remote := func(there string) string {
		if a.NoRemote() != "" {
			return "No remote configured"
		}
		return there
	}
	action("new-machine", "New machine…", "", "add host create", func() { a.Open("machines?new=1") })
	check := "Stage changes first"
	if staged {
		check = "On the staged changes"
	}
	action("check", "Run checks", check, "flake check build test", func() {
		if staged {
			a.CheckStaged()
		} else {
			a.Open("changes")
		}
	})
	action("add-packages", "Add packages…", "", "install software", func() { a.SearchPackages("", nil) })
	action("update", "Update all flake inputs", "", "nix flake update nixpkgs upgrade", func() {
		a.Open("inputs")
		a.StartJob(core.JobRequest{Kind: "update"})
	})
	action("pull", "Pull", remote("From the remote"), "git fetch sync", func() { a.PullOrPush("pull") })
	action("push", "Push", remote("The machines deploy what is pushed"), "git deploy sync", func() { a.PullOrPush("push") })
	action("health", "Open health", "Findings and one-click fixes", "insights problems fix", func() { a.Open("health") })
	action("commit", "Commit…", "", "save changes", func() { a.Open("changes") })
	action("logout", "Log out", "", "sign out", a.LogOut)
	for _, v := range views {
		add("Views", "view:"+v.view, v.label, "", v.words, func() { a.Open(v.view) })
	}
	packages, order := map[string][]string{}, []string{}
	type feature struct {
		group, words string
		hosts        []string
	}
	features, names := map[string]*feature{}, []string{}
	for _, h := range a.Hosts() {
		detail := "NixOS " + h.Release + " · " + h.System
		if h.Error != "" {
			detail = "Does not evaluate"
		}
		add("Machines", "m:"+h.Name, h.Name, detail, h.HostName, func() { a.Open(MachineLink(h.Name)) })
		if h.Error != "" {
			continue
		}
		for _, p := range h.Packages {
			if packages[p.Name] == nil {
				order = append(order, p.Name)
			}
			packages[p.Name] = append(packages[p.Name], h.Name)
		}
		for _, f := range h.Features {
			if features[f.Name] == nil {
				features[f.Name] = &feature{group: f.Group, words: f.Description}
				names = append(names, f.Name)
			}
			features[f.Name].hosts = append(features[f.Name].hosts, h.Name)
		}
	}
	for _, name := range order {
		add("Packages", "p:"+name, name, "on "+strings.Join(packages[name], ", "), "", func() { a.Open("packages?q=" + url.QueryEscape(name)) })
	}
	for _, name := range names {
		f := features[name]
		add("Services and programs", "f:"+name, name, f.group+" · on "+strings.Join(f.hosts, ", "), f.words, func() { a.Open("services?q=" + url.QueryEscape(name)) })
	}
	for _, e := range a.Entries {
		if !e.Dir {
			add("Files", "file:"+e.Path, e.Path, "", "", func() { a.Open(CodeLink(e.Path)) })
		}
	}
	return out
}
