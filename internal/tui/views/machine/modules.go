package machine

import (
	"bytes"
	"maps"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// modules turns the fleet modules on and off here, and sets their options.
type modules struct {
	*page
	read   bool                 // the list was asked for
	busy   string               // the module, or its option, being written
	fields map[string]*ui.Input // by module and option
	edited map[string]bool      // the fields with text that is not saved
}

func newModules(v *page) *modules {
	return &modules{page: v, fields: map[string]*ui.Input{}, edited: map[string]bool{}}
}

func modulesOn(h *core.Host) int {
	n := 0
	for _, m := range h.Modules {
		if m.Enable {
			n++
		}
	}
	return n
}

func (v *modules) Draw(d *ui.Doc) {
	h := v.host()
	if !v.read {
		v.read = true
		v.Later(v.LoadModules)
	}
	v.ManagedNotice(d, *h)
	file := "managed.json"
	if h.ManagedFile != nil {
		file = *h.ManagedFile
	}
	d.Text(ui.Muted("Modules bundle packages and settings; turn one on here and set its options for "+h.Name+". They are kept in "), ui.Code(file), ui.Muted(" as "), ui.Code("fleet.modules.<module>"),
		ui.Muted(". A module's settings merge with "+h.Name+"'s hand-written ones, but a value set in this console wins whole: a list such as "), ui.Code("networking.firewall.allowedTCPPorts"),
		ui.Muted(" set here replaces the module's, so its ports are not added."))
	if h.ManagedFile == nil {
		d.Text(ui.Muted(h.Name+" is Code only: turn on editing to turn modules on here, or set "), ui.Code("fleet.modules.<module>.enable"), ui.Muted(" in its Nix."))
		d.Flow(ui.Button("All modules", func() { v.Open("modules") }), v.turnOn("Turn on editing", h))
	} else {
		d.Flow(ui.Button("All modules", func() { v.Open("modules") }))
	}
	d.Gap()
	list := slices.DeleteFunc(slices.Clone(v.Modules), func(m core.FleetModule) bool { return m.Error != "" })
	switch {
	case v.Modules == nil:
		d.Busy(ui.Muted("Reading the modules…"))
	case len(list) == 0:
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Line(ui.Strong("There are no modules yet."))
			d.Text(ui.Muted("Create one to give machines a set of packages and settings with one switch."))
			d.Flow(ui.Link("Create one", func() { v.Open("modules") }))
		})
	}
	for _, m := range list {
		d.In("module:"+m.Name, func() { v.module(d, h, m) })
		d.Gap()
	}
}

func sourceLabel(h *core.Host, module string, files []string) string {
	switch s := logic.ModuleSource(files, module, h.ManagedFile); s.Kind {
	case "here":
		return "✎ Set here"
	case "shared":
		return "⇉ Every machine"
	case "code":
		return "λ " + s.File
	}
	return "· Default"
}

func hostModule(h *core.Host, name string) *core.HostModule {
	if i := slices.IndexFunc(h.Modules, func(m core.HostModule) bool { return m.Name == name }); i >= 0 {
		return &h.Modules[i]
	}
	return nil
}

func (v *modules) module(d *ui.Doc, h *core.Host, m core.FleetModule) {
	hm := hostModule(h, m.Name)
	here, isHere := v.ManagedValue(h.Name, logic.ModulePath(m.Name, "enable"))
	on := logic.ModuleOn(hm, here, m.Name, h.ManagedFile)
	enabled := hm != nil && hm.Enable
	f := ui.Frame{Title: m.Name}
	if on != enabled {
		f.Kind = ui.Dash
	}
	can := logic.UsesModules(*h) && v.editable(h)
	d.Frame(f, func(d *ui.Doc) {
		about := ui.L(m.Description)
		if m.Description == "" {
			about = ui.L("No description.")
		}
		if !on {
			about = ui.L(ui.Muted(about.String()))
		}
		d.Text(about)
		var line []any
		if logic.UsesModules(*h) {
			line = append(line, ui.Switch("switch", on, func() { v.toggle(h, m.Name, !on) }).Off(!can || v.busy == m.Name).Hint(m.Name+" on "+h.Name))
		}
		if on != enabled {
			what := "Turning off"
			if on {
				what = "Turning on"
			}
			if v.Computing {
				what += "…"
			}
			line = append(line, ui.L(ui.Paint(ui.Accent, "◐ "+what)))
		}
		switch {
		case isHere:
			line = append(line, ui.Muted("✎ Set here"))
		case enabled:
			line = append(line, ui.Muted(sourceLabel(h, m.Name, hm.Files)))
		}
		if len(line) > 0 {
			line = append(line, ui.Faint("·"))
		}
		line = append(line, ui.Link("Module", func() { v.Open(app.Link("modules", m.Name)) }).Hint("What "+m.Name+" is, for every machine"))
		if m.Custom {
			line = append(line, ui.Link("custom.nix", func() { v.Open(app.CodeLink(logic.ModuleNixFile(m.Name))) }))
		}
		d.Flow(line...)
		if len(m.Packages) > 0 {
			d.Text(ui.Muted(strings.Join(m.Packages, ", ")))
		}
		if !on {
			return
		}
		names := slices.Sorted(maps.Keys(m.Options))
		w := 16
		for _, o := range names {
			w = min(28, max(w, ui.Width(o)))
		}
		for _, o := range names {
			d.Gap()
			d.In("option:"+o, func() {
				d.Columns(0, ui.Col{W: w, Draw: func(d *ui.Doc) { d.Line(ui.Code(o)) }},
					ui.Col{Share: 1, Draw: func(d *ui.Doc) { v.option(d, h, m.Name, o, m.Options[o], can) }})
			})
		}
	})
}

func (v *modules) toggle(h *core.Host, name string, on bool) {
	v.busy = name
	defer func() { v.busy = "" }()
	path := logic.ModulePath(name, "enable")
	switch {
	case on:
		v.SetOption(h.Name, path, true, "Turned "+name+" on for "+h.Name)
	case logic.OffValue(hostModule(h, name), name, h.ManagedFile) == false:
		v.SetOption(h.Name, path, false, "Turned "+name+" off for "+h.Name)
	default:
		v.UnsetOption(h.Name, path, "Turned "+name+" off for "+h.Name)
	}
}

// setting is the value of a module's option on the machine and where it is set.
type setting struct {
	value any // logic.Undefined: nothing sets it, and it has to be
	label string
	here  bool
}

// current is the value that applies: set here (at once), else the last evaluation's, else the default.
func (v *modules) current(h *core.Host, module, option string, o core.ModuleOption) setting {
	if value, ok := v.ManagedValue(h.Name, logic.ModulePath(module, option)); ok {
		return setting{value, "✎ Set here", true}
	}
	value := defaultOf(o)
	if hm := hostModule(h, module); hm != nil {
		// Without a value it is null there, which is not a value to show.
		if now, ok := hm.Options[option]; ok && (now.Value != nil || value != logic.Undefined) && logic.ModuleSource(now.Files, module, h.ManagedFile).Kind != "here" {
			return setting{now.Value, sourceLabel(h, module, now.Files), false}
		}
	}
	if value == logic.Undefined {
		return setting{value, "Not set: needed", false}
	}
	return setting{value, "· Default", false}
}

// defaultOf tells an option without a default from one whose default is null.
func defaultOf(o core.ModuleOption) any {
	if o.Default == nil {
		if b, err := o.MarshalJSON(); err != nil || !bytes.Contains(b, []byte(`"default":null`)) {
			return logic.Undefined
		}
	}
	return o.Default
}

func (v *modules) option(d *ui.Doc, h *core.Host, module, name string, o core.ModuleOption, can bool) {
	now := v.current(h, module, name, o)
	label := ui.Muted(now.label)
	if now.value == logic.Undefined {
		label = ui.Paint(ui.Red, "▲ "+now.label)
	}
	if !can {
		text := ""
		if now.value != logic.Undefined {
			text = logic.ShowValue(now.value)
		}
		d.Text(ui.Code(text), "  ", label)
	} else {
		v.field(d, h, module, name, o.Type, now, label)
	}
	if o.Description != "" {
		d.Text(ui.Muted(o.Description))
	}
}

func (v *modules) field(d *ui.Doc, h *core.Host, module, name, typ string, now setting, label ui.Span) {
	key := module + "." + name
	in := v.fields[key]
	if in == nil {
		in = &ui.Input{Multi: typ == "listOf str" || typ == "anything"}
		v.fields[key] = in
	}
	if text := logic.ValueText(typ, now.value); !v.edited[key] && in.Text() != text {
		in.Set(text)
	}
	value, problem := logic.ParseValue(typ, in.Text())
	path, busy := logic.ModulePath(module, name), v.busy == key
	write := func(fn func() bool) {
		v.busy = key
		defer func() { v.busy = "" }()
		if fn() {
			delete(v.edited, key)
		}
	}
	save := func() {
		if v.edited[key] && problem == "" && !busy {
			write(func() bool { return v.SetOption(h.Name, path, value, "Set "+module+"'s "+name+" on "+h.Name) })
		}
	}
	edit := func() { v.edited[key] = true }
	var items []any
	hint := "JSON"
	if typ == "listOf str" {
		hint = "One per line"
	}
	switch {
	case typ == "bool":
		options := []string{"false", "true"}
		items = ui.Segments(options, slices.Index(options, in.Text()), func(i int) { in.Set(options[i]); edit() })
		items = append(items, label)
	case in.Multi:
		items = append(items, label, ui.Field{In: in, Name: "value", W: min(48, d.W), Rows: 2, Hint: hint, Change: edit, Explain: hint}.Ctl())
	default:
		items = append(items, ui.Field{In: in, Name: "value", W: min(32, d.W), Change: edit, Enter: save}.Ctl(), label)
	}
	if v.edited[key] {
		items = append(items, ui.ButtonAs(ui.Primary, "Save", save).Off(problem != "" || busy), ui.Button("Undo", func() { delete(v.edited, key) }))
	} else if now.here {
		items = append(items, ui.Button("Reset", func() {
			write(func() bool {
				return v.UnsetOption(h.Name, path, module+"'s "+name+" on "+h.Name+" is back to what the module or the fleet says")
			})
		}).Off(busy).Hint("Remove the value set here"))
	}
	d.Flow(items...)
	if v.edited[key] && problem != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, "Must be "+problem))
	}
}
