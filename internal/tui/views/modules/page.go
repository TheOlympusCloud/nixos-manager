package modules

import (
	"slices"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/packages"
)

// page is one module: the machines it is on, and what it is made of.
type page struct {
	*app.App
	name, target string // target: where its managed.json is edited, module:<name>
	asked        bool   // for its files, once
	gone         bool   // it could not be read
	busy         string // the edit under way
	about        *ui.Input

	draft    *draft
	secrets  secrets
	settings settings
}

func newPage(a *app.App, name string) *page {
	return &page{App: a, name: name, target: logic.Module + name, secrets: secrets{name: &ui.Input{}, value: &ui.Input{Secret: true}}, settings: settings{name: &ui.Input{}, value: &ui.Input{}}}
}

// run makes one edit; pressing its button again meanwhile does nothing.
func (v *page) run(key string, fn func()) {
	if v.busy == key {
		return
	}
	v.busy = key
	fn()
	v.busy = ""
}

func (v *page) Draw(d *ui.Doc) {
	if !v.asked {
		v.asked = true
		v.Later(v.LoadModules)
		v.Later(func() {
			v.LoadManaged(v.target)
			v.gone = v.Managed[v.target] == nil
		})
	}
	v.Gate(d, func() {
		d.Flow(ui.Link("‹ Modules", func() { v.Open("modules") }))
		file := logic.ModuleFile(v.name)
		m := v.Managed[v.target]
		switch {
		case m == nil && v.gone:
			d.Frame(ui.Frame{Kind: ui.Dash, Title: "No module called “" + v.name + "”"}, func(d *ui.Doc) {
				d.Text("There is no ", ui.Code(file), ", or it cannot be read.")
				d.Flow(ui.Button("All modules", func() { v.Open("modules") }), ui.Button("Open in Code", func() { v.Open(app.CodeLink(file)) }))
			})
		case m == nil:
			d.Busy(ui.Muted("Reading " + file + "…"))
		default:
			v.draw(d, m)
		}
	})
}

func (v *page) draw(d *ui.Doc, m *core.ManagedView) {
	v.head(d, m)
	v.machines(d)
	v.options(d, m)
	v.drawSecrets(d)
	v.packages(d, m)
	v.drawSettings(d, m)
}

func (v *page) head(d *ui.Doc, m *core.ManagedView) {
	nix, file := logic.ModuleNixFile(v.name), logic.ModuleFile(v.name)
	about := m.Description
	if about == "" {
		about = "No description."
	}
	if v.about != nil {
		about = ""
	}
	d.Title(v.name, about)
	custom := "Add Nix"
	if slices.ContainsFunc(v.Modules, func(x core.FleetModule) bool { return x.Name == v.name && x.Custom }) {
		custom = "Its Nix"
	}
	if v.about != nil {
		save := func() {
			v.run("description", func() {
				text := v.about.Text()
				if v.EditModule(v.name, core.ModuleEdit{Description: &text}, "Changed the description of "+v.name) {
					v.about = nil
				}
			})
		}
		d.Flow(ui.Field{In: v.about, Name: "description", W: min(d.W-20, 72), Hint: "What the module is for", Enter: save}.Ctl(), ui.ButtonAs(ui.Primary, "Save", save), ui.Button("Cancel", func() { v.about = nil }))
		d.Gap()
	}
	items := []any{}
	if v.about == nil {
		items = append(items, ui.Button("Edit description", func() { v.about = ui.NewInput(m.Description) }))
	}
	d.Flow(append(items,
		ui.Button(custom, func() { v.OpenOrCreate(nix, logic.ModuleNixTemplate(v.name)) }).Name("nix").Hint(nix+": NixOS settings the module adds that its managed.json cannot hold"),
		ui.Button("managed.json", func() { v.Open(app.CodeLink(file)) }).Hint("Open "+file+" in Code"),
		ui.ButtonAs(ui.Danger, "Delete", func() {
			if v.DeleteModule(v.name) {
				v.Open("modules")
			}
		}))...)
	d.Gap()
}

// under draws what does not fit in a row on rows of its own below it.
func under(d *ui.Doc, l ui.Line) {
	if len(l) > 0 {
		d.Indent(4, func(d *ui.Doc) { d.Text(l) })
	}
}

// ---- machines ----

// setIn says where a module's switch or option on a machine is set; "" at its default.
func (v *page) setIn(files []string, managedFile *string) string {
	switch s := logic.ModuleSource(files, v.name, managedFile); s.Kind {
	case "here":
		return "Set here"
	case "shared":
		return "Every machine"
	case "code":
		return s.File
	}
	return ""
}

func (v *page) machines(d *ui.Doc) {
	d.Section("Machines")
	const every = "Every machine"
	hosts, w := v.Healthy(), len(every)
	for _, h := range hosts {
		w = max(w, ui.Width(h.Name))
	}
	w = min(w, 30)
	enable := logic.ModulePath(v.name, "enable")
	toggle := func(key string, on, ready bool, do func()) []any {
		if v.busy == "m:"+key {
			return []any{d.Spin(), ui.Switch("on", on, func() {})}
		}
		return []any{ui.Switch("on", on, func() { v.run("m:"+key, do) }).Off(!ready).Hint("Turn " + v.name + " on or off")}
	}

	shared := v.ManagedOf(logic.Shared)
	value, _ := v.ManagedValue(logic.Shared, enable)
	on := value == true
	d.Row(ui.Row{Key: "m:*", Text: append(ui.L(every).Pad(w), ui.Muted("  "+logic.SharedFile)), Items: toggle("*", on, shared != nil, func() {
		if on {
			v.UnsetOption(logic.Shared, enable, v.name+" is no longer on for every machine")
		} else {
			v.SetOption(logic.Shared, enable, true, "Turned "+v.name+" on for every machine")
		}
	})})
	under(d, ui.L(ui.Muted("A machine can still turn it off")))

	for _, h := range hosts {
		i := slices.IndexFunc(h.Modules, func(m core.HostModule) bool { return m.Name == v.name })
		var hm *core.HostModule
		if i >= 0 {
			hm = &h.Modules[i]
		}
		ready := h.ManagedFile != nil && v.ManagedOf(h.Name) != nil
		here, set := v.ManagedValue(h.Name, enable)
		on := logic.ModuleOn(hm, here, v.name, h.ManagedFile)
		where := ""
		if set {
			where = "Set here"
		} else if hm != nil {
			where = v.setIn(hm.Files, h.ManagedFile)
		}
		var items []any
		why := ""
		switch {
		case logic.UsesModules(h):
			items = toggle(h.Name, on, ready, func() { v.toggle(h, hm, !on) })
		case h.ManagedFile != nil:
			items, why = []any{ui.Muted("Older managed.nix")}, "Its managed.nix is older: update it on the Modules page"
		default:
			items, why = []any{ui.Muted("Code only")}, "It does not load a managed.json"
		}
		d.Row(ui.Row{Key: "m:" + h.Name, Text: append(ui.L(ui.Paint(ui.Accent, h.Name)).Pad(w), ui.Muted("  "+where)), Items: items, Do: func() { v.Open(app.MachineLink(h.Name, "modules")) }, Hint: "Open the modules of " + h.Name})
		if why != "" {
			under(d, ui.L(ui.Muted(why)))
		}
		if hm != nil {
			under(d, v.optionsOn(*hm, h.ManagedFile))
		}
	}
}

func (v *page) optionsOn(hm core.HostModule, managedFile *string) ui.Line {
	var out []ui.Line
	for _, o := range sorted(hm.Options) {
		x := hm.Options[o]
		text := o + " = " + logic.ShowValue(x.Value)
		if where := v.setIn(x.Files, managedFile); where != "" {
			out = append(out, ui.L(ui.Code(text), ui.Muted(" ("+where+")")))
		} else {
			out = append(out, ui.L(ui.Faint(text)))
		}
	}
	return ui.Join("  ", out...)
}

func (v *page) toggle(h core.Host, hm *core.HostModule, on bool) {
	enable := logic.ModulePath(v.name, "enable")
	off := "Turned " + v.name + " off for " + h.Name
	switch {
	case on:
		v.SetOption(h.Name, enable, true, "Turned "+v.name+" on for "+h.Name)
	case logic.OffValue(hm, v.name, h.ManagedFile) == false:
		v.SetOption(h.Name, enable, false, off)
	default:
		v.UnsetOption(h.Name, enable, off)
	}
}

// ---- packages ----

func (v *page) packages(d *ui.Doc, m *core.ManagedView) {
	d.Section("Packages", ui.Button("Add package", func() {
		pick := packages.NewPicker(v.App, "Add to "+v.name, "", func(hit core.PackageResult) { v.AddPackages(v.target, "", []string{hit.Attr}) })
		v.Show(&app.Dialog{Title: "Add a package to " + v.name, Kind: ui.Heavy, W: 90, Draw: pick.Draw})
	}))
	if len(m.Packages) == 0 {
		d.Text(ui.Muted("No packages."))
		return
	}
	var chips []any
	for _, p := range m.Packages {
		chips = append(chips, ui.LinkOn(ui.L(ui.Code(p), ui.Muted(" × ")), func() {
			v.run("p:"+p, func() { v.RemovePackages(v.target, "", []string{p}) })
		}).Name("package:"+p).Hint("Remove "+p+" from "+v.name))
	}
	d.Flow(chips...)
}

// ---- settings ----

type settings struct {
	name, value *ui.Input
	problem     string // of the value
	typed       string // the name suggestions were asked for
	names       []string
}

// path is the option to set, nil while the name is not one.
func (s *settings) path() []string {
	var out []string
	for _, seg := range logic.OptionSegments(s.name.Trim()) {
		if seg.Kind != "attr" || seg.Text == "" {
			return nil
		}
		out = append(out, seg.Text)
	}
	return out
}

func (v *page) drawSettings(d *ui.Doc, m *core.ManagedView) {
	s := &v.settings
	d.Section("Settings")
	d.Text(ui.Muted("NixOS options the module sets where it is on. They apply as hand-written Nix does: lists and sets merge with the machine's hand-written ones. A value set on a machine's page wins whole, a list included: it replaces the module's."))
	d.Gap()
	set := logic.ManagedOptions(m.Settings)
	for _, o := range set {
		value := ui.L(ui.Code(logic.ShowValue(o.Value)))
		text := ui.L(ui.Paint(ui.Accent, o.Name))
		fits := text.Width()+value.Width()+14 < d.W
		if fits {
			text = append(append(text, ui.Muted(" = ")), value...)
		}
		d.Row(ui.Row{Key: "s:" + o.Name, Text: text, Items: []any{ui.Button("Remove", func() {
			v.run("s:"+o.Name, func() { v.UnsetOption(v.target, o.Path, v.name+" no longer sets "+o.Name) })
		}).Name("remove").Hint("Stop setting " + o.Name)}})
		if !fits {
			under(d, value)
		}
	}
	if len(set) > 0 {
		d.Gap()
	}
	hint := `true, 8080, "text", [ … ]`
	if names := sorted(m.Options); len(names) > 0 {
		hint = `true, 8080, "text", [ "` + logic.OptionRef(names[0]) + `" ]`
	}
	half := min(48, (d.W-12)/2)
	path := s.path()
	d.In("set", func() {
		d.Flow(
			ui.Field{In: s.name, Name: "name", W: half, Hint: "services.jellyfin.enable", Enter: v.addSetting, Change: v.suggest, Explain: "Option to set"}.Ctl(), "=",
			ui.Field{In: s.value, Name: "value", W: half, Hint: hint, Enter: v.addSetting, Change: func() { s.problem = "" }, Explain: "Its value"}.Ctl(),
			ui.ButtonAs(ui.Primary, "Set", v.addSetting).Off(path == nil))
	})
	switch {
	case s.name.Trim() != "" && path == nil:
		d.Note(ui.Err, ui.Paint(ui.Red, "An option name such as services.jellyfin.enable"))
	case s.problem != "":
		d.Note(ui.Err, ui.Paint(ui.Red, s.problem))
	}
	for i, name := range s.names {
		if i < 8 && name != s.name.Trim() {
			d.Row(ui.Row{Key: "suggest:" + name, Text: ui.L("  ", ui.Paint(ui.Accent, name)), Hint: "Set " + name, Do: func() { s.name.Set(name); s.names = nil }})
		}
	}
}

func (v *page) addSetting() {
	s := &v.settings
	path := s.path()
	if path == nil {
		return
	}
	value, problem := logic.SettingValue(s.value.Text())
	if s.problem = problem; problem != "" {
		return
	}
	v.run("setting", func() {
		if v.SetOption(v.target, path, value, v.name+" now sets "+logic.PathName(path)) {
			s.name.Set("")
			s.value.Set("")
			s.names = nil
		}
	})
}

// suggest finds option names on a machine that applies modules, once the typing rests.
func (v *page) suggest() {
	s := &v.settings
	q := s.name.Trim()
	s.typed = q
	hosts := v.Healthy()
	if len(q) < 3 || len(hosts) == 0 {
		s.names = nil
		return
	}
	host := hosts[max(0, slices.IndexFunc(hosts, logic.UsesModules))].Name
	v.Wait(func() { time.Sleep(250 * time.Millisecond) }) // until the typing rests
	if s.typed != q {
		return
	}
	r, err := v.API.SearchOptions(host, q, 30, false)
	if err != nil || r.State != "ready" || s.typed != q || s.name.Trim() != q {
		return
	}
	s.names = nil
	for _, o := range r.Results {
		if !o.ReadOnly {
			s.names = append(s.names, o.Name)
		}
	}
}
