package modules

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func sorted[T any](m map[string]T) []string { return slices.Sorted(maps.Keys(m)) }

// draft is an option being declared or changed.
type draft struct {
	name, text, about *ui.Input
	typ               string
	required          bool // each machine sets it: no default
	editing           bool
}

// defaultOf is an option's default; logic.Undefined without one, which null is not.
func defaultOf(o core.ModuleOption) any {
	if o.Default != nil {
		return o.Default
	}
	b, _ := json.Marshal(o)
	var keys map[string]any
	json.Unmarshal(b, &keys)
	if _, null := keys["default"]; null {
		return nil
	}
	return logic.Undefined
}

// declare is an option with a default, null too, or without one (logic.Undefined).
func declare(typ, about string, def any) (*core.ModuleOption, error) {
	keys := map[string]any{"type": typ, "description": about}
	if def != logic.Undefined {
		keys["default"] = def
	}
	b, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	o := &core.ModuleOption{}
	return o, json.Unmarshal(b, o)
}

func newDraft(name string, o core.ModuleOption) *draft {
	def := defaultOf(o)
	return &draft{
		name: ui.NewInput(name), text: ui.NewInput(logic.ValueText(o.Type, def)), about: ui.NewInput(o.Description),
		typ: o.Type, required: def == logic.Undefined, editing: name != "",
	}
}

func (t *draft) problem(taken map[string]core.ModuleOption) string {
	name := t.name.Text()
	if !logic.OptionNameOk(name) {
		return "A name: letters, digits, _ and -, starting with a letter or _ (not enable)"
	}
	if _, there := taken[name]; there && !t.editing {
		return "There is already an option " + name
	}
	if t.required {
		return ""
	}
	if _, p := logic.ParseValue(t.typ, t.text.Text()); p != "" {
		return "The default must be " + p
	}
	return ""
}

func (v *page) options(d *ui.Doc, m *core.ManagedView) {
	var add *ui.Ctl
	if v.draft == nil {
		add = ui.Button("Add option", func() {
			v.draft = newDraft("", core.ModuleOption{Type: "str", Default: ""})
		})
	}
	d.Section("Options", add)
	d.Text(ui.Muted("Each is "), ui.Code("fleet.modules."+v.name+".<option>"), ui.Muted(", which a machine sets on its Modules tab. In a setting below, "), ui.Code(logic.OptionRef("port")),
		ui.Muted(" stands for the option "), ui.Code("port"), ui.Muted("'s value on each machine, alone or inside a text."))
	d.Gap()
	names := sorted(m.Options)
	w, wt := len("Option"), len("Type")
	for _, o := range names {
		w, wt = max(w, ui.Width(o)), max(wt, ui.Width(m.Options[o].Type))
	}
	w = min(w, 30)
	line := func(name, typ, def ui.Line) ui.Line {
		return append(append(name.Pad(w+2), typ.Pad(wt+2)...), def...)
	}
	if len(names) > 0 {
		d.Line(line(ui.L(ui.Muted("Option")), ui.L(ui.Muted("Type")), ui.L(ui.Muted("Default"))))
		d.Rule()
	}
	settings := logic.ManagedOptions(m.Settings)
	for _, o := range names {
		x := m.Options[o]
		def := ui.L(ui.Muted("Each machine sets it"))
		if v := defaultOf(x); v != logic.Undefined {
			def = ui.L(ui.Code(logic.ShowValue(v)))
		}
		var used []string
		for _, s := range settings {
			if strings.Contains(logic.JSON(s.Value), logic.OptionRef(o)) {
				used = append(used, s.Name)
			}
		}
		d.Row(ui.Row{Key: "o:" + o, Text: line(ui.L(ui.Code(o)), ui.L(x.Type), def), Items: []any{
			ui.Button("Edit", func() { v.draft = newDraft(o, x) }).Name("edit").Hint("Change " + o),
			ui.Button("Remove", func() {
				v.run("o:"+o, func() {
					v.EditModule(v.name, core.ModuleEdit{Options: map[string]*core.ModuleOption{o: nil}}, "Removed the option "+o+" of "+v.name+", and what machines set for it")
				})
			}).Name("remove").Hint("Remove it, and the values machines set for it").Off(len(used) > 0),
		}})
		if x.Description != "" {
			under(d, ui.L(x.Description))
		}
		if len(used) > 0 {
			under(d, ui.L(ui.Muted("Used by "+strings.Join(used, ", "))))
		}
	}
	if len(names) == 0 && v.draft == nil {
		d.Text(ui.Muted("No options: the module is the same on every machine that has it on."))
	}
	if v.draft != nil {
		d.Gap()
		d.In("option", func() { v.optionForm(d, v.draft, m.Options) })
	}
}

func (v *page) optionForm(d *ui.Doc, t *draft, taken map[string]core.ModuleOption) {
	title, label := "New option", "Add option"
	if t.editing {
		title, label = "Option "+t.name.Text(), "Save option"
	}
	problem := t.problem(taken)
	save := func() { v.saveOption(t, taken) }
	d.Frame(ui.Frame{Kind: ui.Dash, Title: title}, func(d *ui.Doc) {
		wide := min(d.W, 72)
		d.Ask("Name", ui.Field{In: t.name, Name: "name", W: min(d.W, 40), Hint: "port", Off: t.editing, Enter: save}.Ctl())
		d.Ask("Type", ui.Choice("type", t.typ, func() {
			if i := v.Pick("Type", logic.ModuleTypes, slices.Index(logic.ModuleTypes, t.typ)); i >= 0 {
				t.typ = logic.ModuleTypes[i]
				t.text.Set("")
				if t.typ == "bool" {
					t.text.Set("false")
				}
			}
		}))
		d.Flow(ui.Check("No default: each machine that turns it on sets it", t.required, func() { t.required = !t.required }).Name("required"))
		if !t.required {
			field := ui.Field{In: t.text, Name: "default", W: wide, Enter: save}
			t.text.Multi = false
			switch t.typ {
			case "bool":
				at := 0
				if t.text.Text() == "true" {
					at = 1
				}
				both := []string{"false", "true"}
				d.Ask("Default", ui.Segments(both, at, func(i int) { t.text.Set(both[i]) })...)
			case "listOf str":
				field.Rows, field.Hint, t.text.Multi = 3, "One per line", true
			case "anything":
				field.Rows, field.Hint, t.text.Multi = 3, `JSON: { "a": 1 }`, true
			}
			if t.typ != "bool" {
				d.Ask("Default", field.Ctl())
			}
		}
		d.Ask("Description", ui.Field{In: t.about, Name: "about", W: wide, Hint: "What a machine sets it to", Enter: save}.Ctl())
		if problem != "" {
			d.Note(ui.Err, ui.Paint(ui.Red, problem))
		}
		d.Gap()
		d.Flow(ui.ButtonAs(ui.Primary, label, save).Name("save").Off(problem != ""), ui.Button("Cancel", func() { v.draft = nil }))
	})
}

func (v *page) saveOption(t *draft, taken map[string]core.ModuleOption) {
	if t.problem(taken) != "" {
		return
	}
	def := logic.Undefined
	if !t.required {
		def, _ = logic.ParseValue(t.typ, t.text.Text())
	}
	o, err := declare(t.typ, t.about.Trim(), def)
	if err != nil {
		v.Report(err, "")
		return
	}
	name, done := t.name.Text(), "Added"
	if t.editing {
		done = "Changed"
	}
	v.run("option", func() {
		if v.EditModule(v.name, core.ModuleEdit{Options: map[string]*core.ModuleOption{name: o}}, done+" the option "+name+" of "+v.name) && v.draft == t {
			v.draft = nil
		}
	})
}
