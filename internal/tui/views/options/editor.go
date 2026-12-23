package options

import (
	"fmt"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// editor is the option's control with Save, Reset and Undo edits.
func (f *form) editor(d *ui.Doc) {
	d.Gap()
	d.Line(ui.Muted("Value"))
	f.widget(d)
	problem := f.problem()
	if f.touched && problem != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, problem))
	}
	d.Gap()
	label := "Save"
	if f.busy {
		label = "Saving…"
	}
	items := []any{ui.ButtonAs(ui.Primary, label, f.save).Name("save").Off(!f.busy && !f.savable())}
	if f.touched {
		items = append(items, ui.Button("Undo edits", f.undo))
	}
	if _, set := f.current(); set { // apart, or it would get the focus once Save has nothing to save
		d.Columns(0, ui.Col{Share: 1, Draw: func(d *ui.Doc) { d.Flow(items...) }}, ui.Col{W: len("[ Reset ]"), Draw: func(d *ui.Doc) {
			d.Flow(ui.Button("Reset", f.reset).Hint("Remove it from " + f.Managed[f.host].Path + "; the default or the hand-written value applies again"))
		}})
	} else {
		d.Flow(items...)
	}
	if f.waiting() {
		what := "Reading the value that applies now"
		if f.now() != nil {
			what = "Reset here: wait for " + app.TargetName(f.host) + "'s next evaluation"
		}
		d.Text(ui.Muted(what + "; this value is saved whole, starting from it."))
	}
}

func (f *form) widget(d *ui.Doc) {
	c := f.control
	if f.json() {
		f.jsonText(d)
		return
	}
	switch c.Kind {
	case "switch":
		on := f.draft == true
		text := "Disabled"
		if on {
			text = "Enabled"
		}
		d.Flow(ui.Switch("value", on, func() { f.edit(!on) }).Hint("Turn "+f.option.Name+" on or off"), text)
	case "tristate":
		f.tristate(d)
	case "number":
		items := []any{ui.Field{In: f.text, Name: "value", W: 22, Enter: f.save, Change: func() { f.edit(whole(f.text.Text())) }, Explain: "Value of " + f.option.Name}.Ctl()}
		if c.Min != nil || c.Max != nil {
			items = append(items, ui.Muted(limit(c.Min)+" to "+limit(c.Max)))
		}
		d.Flow(items...)
	case "text":
		items := []any{ui.Field{In: f.text, Name: "value", W: min(d.W, 72), Enter: f.save, Change: func() { f.secret = ""; f.edit(f.text.Text()) }, Explain: "Value of " + f.option.Name}.Ctl()}
		if len(f.secrets()) > 0 {
			items = append(items, ui.Choice("secret", "Use a secret…", f.pickSecret).Hint("Fill in the path of one of this machine's secrets"))
		}
		d.Flow(items...)
	case "select":
		now := asText(f.draft)
		if now == "" {
			now = "Choose…"
		}
		d.Flow(ui.Choice("value", now, func() {
			if v, ok := f.pickOne(f.option.Name, c.Choices, f.draft); ok {
				f.edit(v)
			}
		}).Hint("Value of " + f.option.Name))
	case "list":
		f.list(d, *c.Item)
	case "tree":
		f.tree.bad = false
		f.tree.draw(d, "", f.nested(), f.edit)
		d.Flow(ui.Link("Edit as JSON", f.toggleJSON))
	}
}

func limit(n *float64) string {
	if n == nil {
		return "…"
	}
	return logic.JSON(*n)
}

func (f *form) pickOne(title string, choices []any, now any) (any, bool) {
	names := make([]string, len(choices))
	at := -1
	for i, x := range choices {
		if names[i] = asText(x); now != logic.Undefined && names[i] == asText(now) {
			at = i
		}
	}
	i := f.Pick(title, names, at)
	if i < 0 {
		return nil, false
	}
	return choices[i], true
}

func (f *form) tristate(d *ui.Doc) {
	shown, _ := f.current()
	if f.touched {
		shown = f.draft
	}
	at := 0
	switch shown {
	case true:
		at = 1
	case false:
		at = 2
	}
	d.Flow(ui.Segments([]string{"Default", "Yes", "No"}, at, func(i int) {
		_, set := f.current()
		switch {
		case i > 0:
			f.edit(i == 1)
		case set:
			f.reset()
		default:
			f.undo()
		}
	})...)
}

func (f *form) list(d *ui.Doc, s logic.Scalar) {
	items, _ := f.draft.([]any)
	var chips []any
	for i, x := range items {
		face := append(ui.L(ui.Code(asText(x))).Cut(d.W-4), ui.Muted(" ×"), ui.Span{Text: " "})
		chips = append(chips, ui.LinkOn(face, func() { f.edit(slices.Delete(slices.Clone(items), i, i+1)) }).Name(fmt.Sprint("item:", i)).Hint("Remove "+asText(x)))
	}
	if len(items) == 0 {
		chips = append(chips, ui.Muted("Empty list"))
	}
	d.Flow(chips...)
	if s.Kind == "select" {
		d.Flow(ui.Choice("add", "Add an item", func() {
			if v, ok := f.pickOne("Add an item", s.Choices, logic.Undefined); ok {
				f.addItem(v)
			}
		}))
		return
	}
	add := func() {
		t := f.item.Trim()
		switch {
		case t == "":
		case s.Kind == "number":
			f.addItem(whole(t))
		default:
			f.addItem(t)
		}
	}
	d.Flow(ui.Field{In: f.item, Name: "add", W: min(d.W-8, 40), Hint: "Add an item", Enter: add, Explain: "Item to add (Enter)"}.Ctl(), ui.Button("Add", add).Off(f.item.Trim() == ""))
}

func (f *form) jsonText(d *ui.Doc) {
	rows := min(16, max(6, strings.Count(f.text.Text(), "\n")+1))
	d.Flow(ui.Field{In: f.text, Name: "json", W: d.W, Rows: rows, Change: func() { f.touched = true }, Explain: "Value as JSON"}.Ctl())
	if f.control.Kind == "tree" {
		d.Flow(ui.Link("Edit as a form", f.toggleJSON))
	} else {
		d.Text(ui.Muted("This type has no dedicated control; write the value as JSON (it becomes the same Nix value)."))
	}
}

// ---- the value on every machine ----

// copying is one machine's value on its way to others, each written whole to its managed.json.
type copying struct {
	from  string
	value any
	to    map[string]bool
	busy  bool
}

type row struct {
	core.Host
	now *logic.EffectiveValue
}

// accepts says whether the machine can get a value copied from another.
func (r row) accepts(from string) bool {
	return r.ManagedFile != nil && r.Name != from && (r.now == nil || r.now.State != "missing")
}

func (r row) has(v any) bool {
	return r.now != nil && r.now.State == "value" && logic.SameValue(r.now.Value, v)
}

func (f *form) rows() []row {
	var out []row
	for _, h := range f.Healthy() {
		out = append(out, row{h, f.effective(h.Name, h.ManagedFile)})
	}
	return out
}

func (f *form) compare(d *ui.Doc) {
	vals, rows := f.vals, f.rows()
	different, name := map[string]bool{}, 0
	for _, r := range rows {
		if r.now != nil && r.now.State == "value" {
			different[logic.JSON(r.now.Value)] = true
		}
		n := ui.Width(r.Name)
		if r.ManagedFile == nil {
			n += len(" Code only")
		}
		name = max(name, n)
	}
	note := ""
	if vals.List != nil {
		if note = "The same everywhere it is set"; len(different) > 1 {
			note = logic.Plural(len(different), "different value")
		}
	}
	d.Section("On every machine", ui.Muted(note))
	wide := d.W >= name+80
	for _, r := range rows {
		value, tag := ui.L(), (*ui.Ctl)(nil)
		switch e := r.now; {
		case vals.Err != "":
			value = ui.L(ui.Muted("—"))
		case e == nil:
			value = ui.L(d.Spin())
		case e.State == "missing" && len(f.names) > 0:
			value = ui.L(ui.Muted("Not set"))
		case e.State == "missing":
			value = ui.L(ui.Muted("No such option"))
		case e.State == "error":
			value = ui.L(ui.Err.Mark(), " ", ui.Paint(ui.Red, "Does not evaluate"))
		default:
			value = ui.L(ui.Code(logic.ShowValue(e.Value)))
			tag = f.SourceTag(e.Source, e.Pending)
		}
		who := ui.L(ui.Paint(ui.Accent, r.Name))
		if r.ManagedFile == nil {
			who = append(who, ui.Muted(" Code only"))
		}
		hint := "Open " + r.Name + ": " + value.String()
		if r.ManagedFile == nil {
			hint = "Not editable here: " + r.Name + " does not load a managed.json"
		}
		var items []any
		if wide {
			items = append(items, tag)
		}
		if v := r.now; v != nil && v.State == "value" && !v.Pending && logic.Copyable(v.Value) && slices.ContainsFunc(rows, func(x row) bool { return x.accepts(r.Name) }) {
			items = append(items, ui.Button("Copy to…", func() { f.startCopy(r.Name, v.Value) }).Name("copy").Hint("Set this value on other machines"))
		}
		d.Row(ui.Row{Key: "on:" + r.Name, Text: append(append(who.Pad(name), ui.Span{Text: "  "}), value...), Items: items, Hint: hint, Selected: r.Name == f.host, Do: func() { f.Open(app.MachineLink(r.Name)) }})
		if !wide && tag != nil {
			d.In("on:"+r.Name, func() { d.Indent(name+2, func(d *ui.Doc) { d.Flow(tag) }) })
		}
		if f.copying != nil && f.copying.from == r.Name {
			d.In("copy", func() { f.copyTo(d, rows) })
		}
	}
}

func (f *form) startCopy(from string, value any) {
	if f.copying != nil && f.copying.from == from {
		f.copying = nil
		return
	}
	c := &copying{from: from, value: value, to: map[string]bool{}}
	for _, r := range f.rows() {
		c.to[r.Name] = r.accepts(from) && !r.has(value)
	}
	f.copying = c
}

func (f *form) copyTo(d *ui.Doc, rows []row) {
	c := f.copying
	d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
		f.long(d, "copy", ui.Span{Text: "Set"}, logic.ShowValue(c.value))
		d.Text("from " + c.from + " on:")
		var to []string
		for _, r := range rows {
			if !r.accepts(c.from) {
				continue
			}
			if c.to[r.Name] {
				to = append(to, r.Name)
			}
			already := ""
			if r.has(c.value) {
				already = "already"
			}
			d.Flow(ui.Check(r.Name, c.to[r.Name], func() { c.to[r.Name] = !c.to[r.Name] }), ui.Muted(already))
		}
		d.Text(ui.Muted("Each machine gets it in its managed.json, where it wins over hand-written Nix."))
		label := "Pick machines"
		switch {
		case c.busy:
			label = "Copying…"
		case len(to) > 0:
			label = "Copy to " + logic.Plural(len(to), "machine")
		}
		d.Flow(ui.ButtonAs(ui.Primary, label, func() { f.copy(c, to) }).Name("copy").Off(len(to) == 0), ui.Button("Cancel", func() { f.copying = nil }))
	})
}

func (f *form) copy(c *copying, to []string) {
	if c.busy {
		return
	}
	c.busy = true
	path := f.path()
	var done []string
	f.Quietly(func() { // one toast for all of them
		for _, host := range to {
			if !f.SetOption(host, path, c.value, "") {
				break
			}
			done = append(done, host)
		}
	})
	if len(done) > 0 {
		f.Toast(app.Toast{Kind: app.ToastOK, Text: "Set " + logic.PathName(path) + " to " + logic.ShowValue(c.value) + " on " + strings.Join(done, ", "), Actions: f.ViewChanges()})
	}
	if f.copying == c {
		f.copying = nil
	}
}
