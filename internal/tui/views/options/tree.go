package options

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// tree is a JSON value as a nested form: an attribute set's keys and a list's
// items each get the control their value needs, and can be added and removed.
type tree struct {
	*app.App
	fields map[string]*ui.Input // by their place in the value
	kinds  map[string]int       // of the next attribute or item of a set or list
	bad    bool                 // a number field holds something else
}

var (
	kinds  = []string{"Text", "Number", "Yes/no", "Attribute set", "List"}
	blanks = []func() any{
		func() any { return "" }, func() any { return json.Number("0") }, func() any { return false },
		func() any { return map[string]any{} }, func() any { return []any{} },
	}
)

func (t *tree) reset() { t.fields = nil }

func (t *tree) field(at, text string) *ui.Input {
	if t.fields == nil {
		t.fields = map[string]*ui.Input{}
	}
	if t.fields[at] == nil {
		t.fields[at] = ui.NewInput(text)
	}
	return t.fields[at]
}

func sortedKeys(m map[string]any) []string { return slices.Sorted(maps.Keys(m)) }

// draw lays out the value at a place; set takes the whole new value of it.
func (t *tree) draw(d *ui.Doc, at string, v any, set func(any)) {
	switch x := v.(type) {
	case map[string]any:
		keys := sortedKeys(x)
		if len(keys) == 0 {
			d.Line(ui.Muted("No attributes"))
		}
		for _, k := range keys {
			t.entry(d, at+"\x00"+k, ui.Code(k), width(x), k, x[k], func(v any) {
				next := maps.Clone(x)
				next[k] = v
				set(next)
			}, func() {
				next := maps.Clone(x)
				delete(next, k)
				set(next)
			})
		}
		name := t.field(at+"\x00\x00new", "")
		_, taken := x[name.Trim()]
		add := func() {
			if k := name.Trim(); k != "" && !taken {
				next := maps.Clone(x)
				next[k] = blanks[t.kinds[at]]()
				name.Set("")
				set(next)
			}
		}
		note := ""
		if taken {
			note = "It is there already"
		}
		d.Flow(ui.Field{In: name, Name: "new", W: 22, Hint: "New attribute", Enter: add}.Ctl(), t.kind(at), ui.Button("Add", add).Off(name.Trim() == "" || taken), ui.Muted(note))
	case []any:
		if len(x) == 0 {
			d.Line(ui.Muted("Empty list"))
		}
		for i, item := range x {
			no := fmt.Sprint(i + 1)
			t.entry(d, at+"\x00"+no, ui.Muted(no), len(fmt.Sprint(len(x))), "item "+no, item, func(v any) {
				next := slices.Clone(x)
				next[i] = v
				set(next)
			}, func() { set(slices.Delete(slices.Clone(x), i, i+1)) })
		}
		d.Flow(t.kind(at), ui.Button("Add an item", func() { set(append(slices.Clip(x), blanks[t.kinds[at]]())) }))
	default:
		d.Flow(t.leaf(d.W, at, v, set)...)
	}
}

// width is how much room the names of an attribute set's plain values take.
func width(m map[string]any) int {
	w := 0
	for k, v := range m {
		if !nested(v) {
			w = max(w, ui.Width(k))
		}
	}
	return min(w, 24)
}

func nested(v any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return true
	}
	return false
}

// entry is one attribute or item: its name, its control and a way to remove it.
func (t *tree) entry(d *ui.Doc, at string, name ui.Span, w int, what string, v any, set func(any), drop func()) {
	remove := ui.LinkOn(ui.L(ui.Muted(" × ")), func() { t.reset(); drop() }).Name("remove").Hint("Remove " + what)
	d.In(name.Text, func() {
		if nested(v) {
			d.Flow(name, remove)
			d.Indent(2, func(d *ui.Doc) { t.draw(d, at, v, set) })
			return
		}
		w = max(w, min(24, ui.Width(name.Text)))
		d.Flow(append(append([]any{ui.L(name).Pad(w)}, t.leaf(d.W-w-5, at, v, set)...), remove)...)
	})
}

// leaf is the control of a plain value in w cells.
func (t *tree) leaf(w int, at string, v any, set func(any)) []any {
	switch x := v.(type) {
	case bool:
		text := "No"
		if x {
			text = "Yes"
		}
		return []any{ui.Switch("value", x, func() { set(!x) }), text}
	case json.Number:
		in := t.field(at, x.String())
		n, ok := number(in.Text())
		if !ok {
			t.bad = true
		} else if n != x {
			in.Set(x.String())
		}
		return []any{ui.Field{In: in, Name: "value", W: min(w, 22), Change: func() {
			if n, ok := number(in.Text()); ok {
				set(n)
			} else {
				set(x) // it counts as an edit, for the problem to show
			}
		}}.Ctl()}
	}
	text := asText(v)
	in := t.field(at, text)
	if in.Text() != text {
		in.Set(text)
	}
	return []any{ui.Field{In: in, Name: "value", W: max(8, min(w, 60)), Change: func() { set(in.Text()) }}.Ctl()}
}

func number(text string) (json.Number, bool) {
	text = strings.TrimSpace(text)
	if text == "" || !strings.ContainsRune("-0123456789", rune(text[0])) || !json.Valid([]byte(text)) {
		return "", false
	}
	return json.Number(text), true
}

func (t *tree) kind(at string) *ui.Ctl {
	return ui.Choice("type", kinds[t.kinds[at]], func() {
		if i := t.Pick("Its type", kinds, t.kinds[at]); i >= 0 {
			if t.kinds == nil {
				t.kinds = map[string]int{}
			}
			t.kinds[at] = i
		}
	}).Hint("The type of the next one")
}
