// Package machine is the page of one machine, with its tabs.
package machine

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/home"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/packages"
)

type page struct {
	*app.App
	name string
	read bool                // its managed file was asked for
	tabs map[string]app.View // those opened so far
}

// Page is machines/<name>/<tab>.
func Page(a *app.App) app.View {
	return &page{App: a, name: a.Route.Part(0), tabs: map[string]app.View{}}
}

var sections = []struct {
	id, label string
	count     func(h *core.Host) int
	open      func(v *page) app.View
}{
	{"overview", "Overview", nil, func(v *page) app.View { return &overview{page: v} }},
	{"essentials", "Essentials", nil, func(v *page) app.View { return &essentials{page: v} }},
	{"packages", "Packages", func(h *core.Host) int { return len(h.Packages) }, func(v *page) app.View { return packages.PackagesTab(v.App, v.name) }},
	{"dependencies", "Dependencies", nil, func(v *page) app.View { return newDependencies(v) }},
	{"services", "Services & programs", func(h *core.Host) int { return len(h.Features) }, func(v *page) app.View { return packages.ServicesTab(v.App, v.name) }},
	{"modules", "Modules", modulesOn, func(v *page) app.View { return newModules(v) }},
	{"users", "Users", func(h *core.Host) int { return len(h.Users) }, func(v *page) app.View { return &users{page: v} }},
	{"home", "Home", func(h *core.Host) int { return len(logic.HomeUsers(*h)) }, func(v *page) app.View { return home.Tab(v.App, v.name) }},
	{"network", "Network & storage", nil, func(v *page) app.View { return &network{page: v} }},
}

func (v *page) Draw(d *ui.Doc) {
	v.Gate(d, func() {
		h := v.Host(v.name)
		made, created := v.Created[v.name]
		switch {
		case h != nil:
			v.machine(d, h)
		case created:
			v.created(d, made)
		default:
			v.unknown(d)
		}
	})
}

func (v *page) machine(d *ui.Doc, h *core.Host) {
	if !v.read { // someone else may have edited it since it was last read
		v.read = true
		v.Later(func() { v.LoadManaged(h.Name) })
	}
	if v.head(d, h); h.Error != "" {
		v.broken(d, h)
		return
	}
	at := 0
	tabs := make([]ui.Tab, len(sections))
	for i, s := range sections {
		tabs[i] = ui.Tab{ID: s.id, Label: s.label}
		if s.count != nil {
			tabs[i].Count = s.count(h)
		}
		if s.id == v.Route.Part(1) {
			at = i
		}
	}
	if at == 0 || d.Rows > 34 { // a short screen has them on Overview only
		facts(d, h)
	}
	d.Tabs(tabs, sections[at].id, func(id string) { v.Open(app.MachineLink(h.Name, id)) })
	d.Gap()
	id := sections[at].id
	if v.tabs[id] == nil {
		v.tabs[id] = sections[at].open(v)
	}
	d.In(id, func() { v.tabs[id].Draw(d) })
}

func (v *page) head(d *ui.Doc, h *core.Host) {
	var state []any
	if h.System != "" {
		state = append(state, ui.L(ui.Strong(logic.Arch(h.System)), " "))
	}
	switch {
	case h.Error != "":
		state = append(state, app.Badge(ui.Err, "Does not evaluate"))
	case v.IsPending(h.Name) && v.Computing:
		state = append(state, ui.L(d.Spin(), " ", ui.Paint(ui.Accent, "Re-evaluating")))
	case h.ManagedFile != nil:
		state = append(state, ui.LinkOn(ui.L(ui.Paint(ui.Green, "✎ Editable here")), func() { v.Open(app.CodeLink(*h.ManagedFile)) }).
			Hint("Packages and options can be changed here; they are kept in "+*h.ManagedFile))
	default:
		state = append(state, ui.Muted("λ Code only"), v.turnOn("Turn on editing", h))
	}
	state = append(state, " ")
	if m := v.Deployment(h.Name); m != nil && m.State != "never" {
		state = append(state, v.DeployBadges(*m)...)
	}
	if h.Error == "" {
		state = append(state, ui.Button("Options", func() { v.Open(app.Link("options", h.Name)) }))
	}
	d.Title(h.Name, nil, state...)
}

func facts(d *ui.Doc, h *core.Host) {
	var facts []any
	fact := func(name string, value *string) {
		if value != nil && *value != "" {
			facts = append(facts, ui.L(ui.Muted(name+" "), ui.Strong(*value), "  "))
		}
	}
	fact("Host name", &h.HostName)
	fact("System", &h.System)
	fact("NixOS", &h.Release)
	fact("State version", &h.StateVersion)
	fact("Kernel", h.Kernel)
	fact("Time zone", h.TimeZone)
	d.Flow(facts...)
	d.Gap()
}

// turnOn is the link that makes a Code only machine editable here.
func (v *page) turnOn(label string, h *core.Host) *ui.Ctl {
	return ui.Link(label, func() { home.TurnOnEditing(v.App, h.Name, false) }).Name("turn-on").
		Hint(h.Name + " does not load a managed.json, so it is changed in its Nix files")
}

func (v *page) broken(d *ui.Doc, h *core.Host) {
	d.Frame(ui.Frame{Tone: ui.Err, Title: "Evaluation failed"}, func(d *ui.Doc) {
		d.Text(ui.Muted("Nix could not evaluate this machine, so its packages and services are unknown. The other machines are not affected."))
		d.Gap()
		d.Pre(h.Error, ui.Fg)
		d.Gap()
		var open *ui.Ctl
		if file := app.ErrorFile(h.Error); file != "" {
			open = ui.ButtonAs(ui.Primary, "Open "+file, func() { v.Open(app.CodeLink(file)) })
		}
		d.Flow(open, ui.Button("Run checks", func() { v.Open("changes") }), ui.Button("Evaluate again", v.EvaluateAgain).Off(v.Computing))
	})
}

// created is a machine made here that the evaluation does not list, or not yet.
func (v *page) created(d *ui.Doc, m core.MachineCreated) {
	d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
		d.Line(ui.Strong(m.Name + " was created"))
		switch {
		case v.Computing:
			d.Busy("Evaluating the fleet with " + m.Name + " in it…")
		case !m.Registered:
			d.Text("This flake lists its machines by hand, so add "+m.Name+" to ", ui.Code("nixosConfigurations"), " in ", ui.Code("flake.nix"), ":")
		default:
			d.Text("The flake picks up ", ui.Code("hosts/"+m.Name+"/"), " by itself, but the last evaluation does not list it. Check that it evaluates in Changes, or open its files.")
		}
		if m.Snippet != "" && !m.Registered {
			d.Gap()
			d.Pre(m.Snippet, ui.FgStrong)
			d.Flow(ui.Button("Copy", func() { v.Copy(m.Snippet, "the line for flake.nix") }))
		}
		d.Gap()
		for _, f := range m.Files {
			d.Flow(ui.Link(f, func() { v.Open(app.CodeLink(f)) }))
		}
		d.Gap()
		var flake *ui.Ctl
		if !m.Registered {
			flake = ui.ButtonAs(ui.Primary, "Open flake.nix", func() { v.Open(app.CodeLink("flake.nix")) })
		}
		d.Flow(flake, ui.Button("Review in Changes", func() { v.Open("changes") }))
	})
}

const nobody = "╭───╮\n│ ? │\n╰───╯"

func (v *page) unknown(d *ui.Doc) {
	d.Frame(ui.Frame{}, func(d *ui.Doc) {
		d.Pre(nobody, ui.Accent)
		d.Text(ui.Strong("No machine called “" + v.name + "”"))
		d.Text("It is not in ", ui.Code("nixosConfigurations"), " of the working copy. It may have been renamed or removed.")
		d.Gap()
		d.Flow(ui.Button("All machines", func() { v.Open("machines") }), ui.Button("New machine", func() { v.Open("machines?new=1") }))
	})
}

// ---- what the tabs share ----

// host is the machine as last evaluated, or nil; the tabs are drawn only while there is one.
func (v *page) host() *core.Host { return v.Host(v.name) }

// editable says whether settings can be changed: its managed file is known.
func (v *page) editable(h *core.Host) bool {
	return h.ManagedFile != nil && v.Managed[h.Name] != nil
}

// answers are what the options of one question are on the machine: from the
// last evaluation, until the new one's are there.
type answers struct {
	asked string
	last  *app.Values // nil until there are any
	err   string
}

// ask asks for the values of options, 40 at most as the server takes them. It is called while drawing.
func (q *answers) ask(v *page, names []string) {
	names = names[:min(40, len(names))]
	if asked := strings.Join(names, "\x00"); asked != q.asked { // other options: old answers would mislead
		q.asked, q.last = asked, nil
	}
	now := v.ValuesOf(names, v.name)
	if q.err = now.Err; !now.Loading && now.Err == "" {
		q.last = now
	}
}

// effective is what an option is on the machine and where that is set; nil while it is not known.
func (v *page) effective(q *answers, path []string) *logic.EffectiveValue {
	h := v.host()
	if h == nil { // gone while a dialog was open
		return nil
	}
	var managed *any
	if x, ok := v.ManagedValue(v.name, path); ok {
		managed = &x
	}
	return logic.Effective(q.last.Of(logic.PathName(path), v.name), managed, h.ManagedFile, v.Managed[v.name] != nil)
}

// words are short names in a row, for a paragraph.
func words(c ui.Color, names []string) ui.Line {
	if len(names) == 0 {
		return ui.L(ui.Muted("none"))
	}
	var out ui.Line
	for i, n := range names {
		if i > 0 {
			out = append(out, ui.Faint("  "))
		}
		out = append(out, ui.Paint(c, n))
	}
	return out
}

// labelled draws a part of a card next to its name.
func labelled(d *ui.Doc, label string, w int, draw func(d *ui.Doc)) {
	d.Columns(0, ui.Col{W: w, Draw: func(d *ui.Doc) { d.Line(ui.Muted(label)) }}, ui.Col{Share: 1, Draw: draw})
}
