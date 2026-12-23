package ui

import "strings"

// Ctl is a control on a row: a button, a link, a switch, a field.
type Ctl struct {
	name  string
	face  func(focus bool) Line
	hit   Hit
	off   bool
	lines func(focus bool) []Line // a field of several rows
}

// Name tells the control apart from others with the same label.
func (c *Ctl) Name(s string) *Ctl { c.name = s; return c }

// Hint is what the bottom line says while it has the focus.
func (c *Ctl) Hint(s string) *Ctl { c.hit.Hint = s; return c }

// Auto gives it the focus when a dialog opens.
func (c *Ctl) Auto() *Ctl { c.hit.Auto = true; return c }

// Off disables it: it is drawn, but cannot be used.
func (c *Ctl) Off(off bool) *Ctl { c.off = off; return c }

// Look is a button's rank.
type Look uint8

const (
	Normal Look = iota
	Primary
	Danger
)

// Button is [ label ].
func Button(label string, do func()) *Ctl { return ButtonAs(Normal, label, do) }

// ButtonAs is a button of a rank: the one thing a page is for, or one that destroys something.
func ButtonAs(look Look, label string, do func()) *Ctl {
	c := &Ctl{name: label, hit: Hit{Do: do}}
	c.face = func(focus bool) Line {
		on := Accent
		if look == Danger {
			on = Red
		}
		switch {
		case c.off:
			return L(Faint("┆ " + label + " ┆"))
		case focus:
			return L("▸ " + label + " ◂").Reverse(on)
		case look == Primary:
			return L("▐ " + label + " ▌").Reverse(AccentFill)
		case look == Danger:
			return L(Paint(Red, "[! "+label+" ]"))
		}
		return L(Paint(LineStrong, "["), " "+label+" ", Paint(LineStrong, "]"))
	}
	return c
}

// Link is text that goes somewhere.
func Link(label string, do func()) *Ctl {
	return LinkOn(L(Paint(Accent, label)), do).Name(label)
}

// LinkOn makes a line of text a link, in its own colours until it has the focus.
func LinkOn(l Line, do func()) *Ctl {
	c := &Ctl{name: l.String(), hit: Hit{Do: do}}
	c.face = func(focus bool) Line {
		if focus {
			return l.Reverse(Accent)
		}
		if c.off {
			return L(Faint(l.String()))
		}
		return l
	}
	return c
}

// Switch is ○── or ──●.
func Switch(name string, on bool, do func()) *Ctl {
	c := &Ctl{name: name, hit: Hit{Do: do}}
	c.face = func(focus bool) Line {
		l := L(Paint(FgFaint, "○──"))
		if on {
			l = L(Paint(Green, "──●"))
		}
		if c.off {
			l = L(Faint(l.String()))
		}
		if focus {
			l = l.Reverse(Accent)
		}
		return l
	}
	return c
}

// Check is [x] label, Radio (•) label.
func Check(label string, on bool, do func()) *Ctl { return ticked("[ ]", "[x]", label, on, do) }
func Radio(label string, on bool, do func()) *Ctl { return ticked("( )", "(•)", label, on, do) }

func ticked(no, yes, label string, on bool, do func()) *Ctl {
	c := &Ctl{name: label, hit: Hit{Do: do}}
	c.face = func(focus bool) Line {
		box := L(Muted(no))
		if on {
			box = L(Paint(Accent, yes))
		}
		if label != "" {
			box = append(box, L(" "+label)...)
		}
		if c.off {
			box = L(Faint(box.String()))
		}
		if focus {
			box = box.Reverse(Accent)
		}
		return box
	}
	return c
}

// Choice is a value picked from a list: value ▾.
func Choice(name, value string, do func()) *Ctl {
	c := &Ctl{name: name, hit: Hit{Do: do}}
	c.face = func(focus bool) Line {
		l := L(Span{" " + value + " ", Style{FG: FgStrong, BG: BgInput}}, Span{"▾ ", Style{FG: Accent, BG: BgInput}})
		if c.off {
			l = L(Faint(" " + value + " ▾ "))
		}
		if focus {
			l = l.Reverse(Accent)
		}
		return l
	}
	return c
}

// Field is a text field w cells wide.
type Field struct {
	In      *Input
	Name    string
	W       int
	Rows    int    // more than one for a long text
	Hint    string // shown while it is empty
	Search  bool   // "/" goes here
	Enter   func()
	Change  func()
	Keys    map[string]func()
	Off     bool
	Explain string // the bottom line while it has the focus
}

// Ctl makes the field a control.
func (f Field) Ctl() *Ctl {
	h := max(1, f.Rows)
	c := &Ctl{name: f.Name, off: f.Off, hit: Hit{Input: f.In, Enter: f.Enter, Change: f.Change, Keys: f.Keys, Search: f.Search, H: h, Hint: f.Explain}}
	c.lines = func(focus bool) []Line {
		if c.off {
			return []Line{L(Faint(f.In.Text())).take(f.W, Style{})}
		}
		return f.In.draw(f.W, h, f.Hint, focus)
	}
	c.face = func(focus bool) Line { return c.lines(focus)[0] }
	return c
}

// put draws a control at col of the row being built and returns its width.
func (d *Doc) put(c *Ctl, col, row int) Line {
	focus := !c.off && d.focused(c.name)
	l := c.face(focus)
	if !c.off {
		h := c.hit
		h.Col, h.Row, h.W = col, row, l.Width()
		d.hit(h, c.name)
	}
	return l
}

// Flow lays text and controls out in a row, going on in the next one when it is full.
func (d *Doc) Flow(items ...any) {
	var row Line
	used := 0
	add := func(w int, draw func(col, row int) Line) {
		if used > 0 && used+1+w > d.W {
			d.lines = append(d.lines, row)
			row, used = nil, 0
		}
		if used > 0 {
			row = append(row, Span{Text: " "})
			used++
		}
		row = append(row, draw(used, len(d.lines))...)
		used += w
	}
	for _, it := range items {
		switch v := it.(type) {
		case nil:
		case *Ctl:
			if v == nil {
				continue
			}
			if v.lines != nil && v.hit.H > 1 { // a tall field stands on its own rows
				if used > 0 {
					d.lines = append(d.lines, row)
					row, used = nil, 0
				}
				focus := !v.off && d.focused(v.name)
				ls := v.lines(focus)
				if !v.off {
					h := v.hit
					h.Row, h.W = len(d.lines), ls[0].Width()
					d.hit(h, v.name)
				}
				d.lines = append(d.lines, ls...)
				continue
			}
			w := v.face(false).Width()
			add(w, func(col, y int) Line { return d.put(v, col, y) })
		default:
			l := L(v)
			if w := l.Width(); w > 0 {
				l = l.Cut(d.W)
				add(l.Width(), func(int, int) Line { return l })
			}
		}
	}
	if used > 0 {
		d.lines = append(d.lines, row)
	}
}

// Row is one row of a list. Do makes the whole row a control; Items are
// controls at its right end.
type Row struct {
	Key      string
	Text     Line
	Do       func()
	Items    []any
	Selected bool
	Hint     string
	Keys     map[string]func()
}

// Row draws a row of a list.
func (d *Doc) Row(r Row) {
	y := len(d.lines)
	focus := r.Do != nil && d.focused(r.Key)
	if r.Do != nil {
		d.hit(Hit{Row: y, W: d.W, Do: r.Do, Hint: r.Hint, Keys: r.Keys}, r.Key)
	}
	was := d.scope
	d.scope += "/" + r.Key
	width := 0
	for _, it := range r.Items {
		switch v := it.(type) {
		case *Ctl:
			if v != nil {
				width += v.face(false).Width() + 1
			}
		case nil:
		default:
			if n := L(v).Width(); n > 0 {
				width += n + 1
			}
		}
	}
	room := max(0, d.W-width)
	line := r.Text.Pad(room)
	first := len(d.hits)
	for _, it := range r.Items {
		switch v := it.(type) {
		case *Ctl:
			if v != nil {
				line = append(line, Span{Text: " "})
				line = append(line, d.put(v, line.Width(), y)...)
			}
		case nil:
		default:
			if l := L(v); l.Width() > 0 {
				line = append(append(line, Span{Text: " "}), l...)
			}
		}
	}
	d.scope = was
	inner := false
	for _, h := range d.hits[first:] {
		inner = inner || h.ID == d.pen.layer.Focus
	}
	switch {
	case focus:
		line = line.Reverse(Accent)
	case inner:
		line = line.On(BgHover)
	case r.Selected:
		line = line.On(BgActive)
	}
	d.lines = append(d.lines, line)
}

// Head is a column of a table.
type Head struct {
	Text  string
	Max   int  // at most this wide; 0: as wide as its widest cell
	Right bool // numbers
	Grow  bool // takes the room that is left
}

// Cells is a row of a table.
type Cells struct {
	Row
	Cells []Line
}

// Table draws rows under aligned columns. A column that does not fit is cut.
func (d *Doc) Table(heads []Head, rows []Cells) {
	w := make([]int, len(heads))
	for i, h := range heads {
		w[i] = Width(h.Text)
		for _, r := range rows {
			if i < len(r.Cells) {
				w[i] = max(w[i], r.Cells[i].Width())
			}
		}
		if h.Max > 0 {
			w[i] = min(w[i], h.Max)
		}
	}
	items := 0
	for _, r := range rows {
		n := 0
		for _, it := range r.Items {
			if c, ok := it.(*Ctl); ok {
				if c != nil {
					n += c.face(false).Width() + 1
				}
			} else if k := L(it).Width(); k > 0 {
				n += k + 1
			}
		}
		items = max(items, n)
	}
	total := 2*(len(heads)-1) + items
	for _, n := range w {
		total += n
	}
	for i, h := range heads {
		if h.Grow {
			w[i] = max(min(w[i], 12), w[i]+d.W-total)
		}
	}
	line := func(cell func(i int) Line) Line {
		var out Line
		for i, h := range heads {
			if i > 0 {
				out = append(out, Span{Text: "  "})
			}
			if h.Right {
				out = append(out, cell(i).Right(w[i])...)
			} else {
				out = append(out, cell(i).Pad(w[i])...)
			}
		}
		return out
	}
	named := false
	for _, h := range heads {
		named = named || h.Text != ""
	}
	if named {
		d.Line(line(func(i int) Line { return L(Span{heads[i].Text, Style{FG: FgMuted, Bold: true}}) }))
		d.Rule()
	}
	for _, r := range rows {
		r.Text = line(func(i int) Line {
			if i < len(r.Cells) {
				return r.Cells[i]
			}
			return nil
		})
		d.Row(r.Row)
	}
}

// Pairs is a list of names and what they are, the names in one column.
func (d *Doc) Pairs(pairs ...Pair) {
	w := 0
	for _, p := range pairs {
		w = max(w, Width(p.Name))
	}
	w = min(w, d.W/2)
	for _, p := range pairs {
		if p.Name == "" && p.Value == nil {
			continue
		}
		top := len(d.lines)
		s := d.sub(d.W - w - 2)
		s.scope += "/" + p.Name
		s.Flow(p.Value...)
		d.take(s, w+2, top)
		if len(s.lines) == 0 {
			s.lines = append(s.lines, nil)
		}
		for i, l := range s.lines {
			name := L(Muted(p.Name))
			if i > 0 {
				name = nil
			}
			d.lines = append(d.lines, append(append(name.Pad(w), Span{Text: "  "}), l...))
		}
	}
}

// Pair is a name and its value: text, controls or both.
type Pair struct {
	Name  string
	Value []any
}

// P makes a pair.
func P(name string, value ...any) Pair { return Pair{name, value} }

// Ask is a labelled control of a form, the label above it.
func (d *Doc) Ask(label string, items ...any) {
	d.Line(Muted(label))
	d.Flow(items...)
}

// Tab is a page of a tabbed view.
type Tab struct {
	ID, Label string
	Count     int // shown after the label when above 0
}

// Tabs draws a row of tabs over a rule, heavy under the active one.
func (d *Doc) Tabs(tabs []Tab, active string, pick func(id string)) {
	var row, rule Line
	flush := func() {
		d.lines = append(d.lines, row, append(rule, Paint(Border, strings.Repeat("─", max(0, d.W-rule.Width())))))
		row, rule = nil, nil
	}
	for _, t := range tabs {
		label := L(Muted(t.Label))
		if t.ID == active {
			label = L(Strong(t.Label))
		}
		if t.Count > 0 {
			label = append(label, L(" ", Faint(itoa(t.Count)))...)
		}
		n := label.Width() + 2
		if row.Width()+n > d.W && len(row) > 0 {
			flush()
		}
		c := LinkOn(append(append(L(" "), label...), Span{Text: " "}), func() { pick(t.ID) }).Name("tab:" + t.ID)
		c.hit.Open = t.ID == active
		row = append(row, d.put(c, row.Width(), len(d.lines))...)
		if t.ID == active {
			rule = append(rule, Paint(Accent, strings.Repeat("━", n)))
		} else {
			rule = append(rule, Paint(Border, strings.Repeat("─", n)))
		}
	}
	flush()
}

// Segments is ‹ a │ b ›: one of a few choices.
func Segments(options []string, active int, pick func(i int)) []any {
	out := []any{}
	for i, o := range options {
		face := L(" " + o + " ")
		if i == active {
			face = L(Span{" " + o + " ", Style{FG: FgStrong, BG: BgActive, Bold: true}})
		}
		out = append(out, LinkOn(face, func() { pick(i) }).Name("pick:"+o))
	}
	return out
}
