package machine

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// offer is a value that can be picked instead of typed.
type offer struct{ text, note string }

// question asks for one value.
type question struct {
	title, label string
	value, hint  string
	unit         string // written after the field
	ok, busy     string // the button, and the button while it saves
	offers       []offer
	need         bool // an empty value is no answer
	problem      func(text string) string
	save         func(text string) bool // false: it failed, so the question stays
}

// matching are the offers for what is typed: all until something is, none
// once it is one of them.
func (q question) matching(text string) []offer {
	if text == q.value {
		return q.offers
	}
	var out []offer
	for _, o := range q.offers {
		if o.text == text {
			return nil
		}
		if strings.Contains(strings.ToLower(o.text), strings.ToLower(text)) {
			out = append(out, o)
		}
	}
	return out
}

func (v *page) ask(q question) {
	in := ui.NewInput(q.value)
	saving := false
	dlg := &app.Dialog{Title: q.title}
	problem := func() string {
		if q.need && in.Trim() == "" {
			return ""
		}
		return q.problem(in.Trim())
	}
	no := func() bool { return saving || q.need && in.Trim() == "" || problem() != "" }
	save := func() {
		if no() {
			return
		}
		saving = true
		ok := q.save(in.Trim())
		if saving = false; ok {
			dlg.Close()
		}
	}
	dlg.Draw = func(d *ui.Doc) {
		w := 44
		if q.unit != "" {
			w = 8
		}
		d.Text(ui.Muted(q.label))
		d.Flow(ui.Paint(ui.Accent, "λ ›"),
			ui.Field{In: in, Name: "value", W: min(w, d.W-4), Hint: q.hint, Enter: save, Explain: "Enter saves; Ctrl+U empties the field"}.Ctl().Auto(), ui.Muted(q.unit))
		if p := problem(); p != "" {
			d.Note(ui.Err, ui.Paint(ui.Red, p))
		}
		if list := q.matching(in.Trim()); len(list) > 0 {
			d.Gap()
			d.Scroll("offers", min(8, len(list)), false, func(d *ui.Doc) {
				for _, o := range list {
					d.Row(ui.Row{Key: o.text, Text: ui.L(o.text, "  ", ui.Muted(o.note)), Do: func() {
						in.Set(o.text)
						dlg.Focus("save")
					}})
				}
			})
		}
		d.Gap()
		label := q.ok
		if saving {
			label = q.busy
		}
		d.Flow(ui.ButtonAs(ui.Primary, label, save).Name("save").Off(no()), ui.Button("Cancel", dlg.Close))
	}
	v.Show(dlg)
}
