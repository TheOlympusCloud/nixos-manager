package ui

import (
	"strings"
)

// Doc is a page, or a part of one, being laid out from the top down.
type Doc struct {
	W    int // cells across
	Rows int // rows of screen it has; what is longer scrolls

	lines []Line
	hits  []*Hit
	areas []*Area
	binds []Bind
	pen   *Pen
	area  *Area
	scope string
}

// Len is how many rows are laid out so far.
func (d *Doc) Len() int { return len(d.lines) }

// Left is how many rows of the screen are still free, at least low.
func (d *Doc) Left(low int) int { return max(low, d.Rows-len(d.lines)) }

// Tick is the clock; asking for it keeps the screen moving.
func (d *Doc) Tick() int {
	if d.pen.Still {
		return 0
	}
	d.pen.Moves = true
	return d.pen.Tick
}

// In names what fn draws, so that its controls keep the focus when the rest of
// the page changes.
func (d *Doc) In(key string, fn func()) {
	was := d.scope
	d.scope += "/" + key
	fn()
	d.scope = was
}

// Bind gives the screen a key of its own.
func (d *Doc) Bind(key, label string, do func()) { d.binds = append(d.binds, Bind{key, label, do}) }

// id is the next control's id: its name on the page, numbered when it is not the first.
func (d *Doc) id(name string) string {
	id := d.scope + "/" + name
	if n := d.pen.ids[id]; n > 0 {
		id += "#" + itoa(n)
	}
	return id
}

func (d *Doc) hit(h Hit, name string) {
	h.ID = d.id(name)
	d.pen.ids[d.scope+"/"+name]++
	h.area = d.area
	h.H = max(1, h.H)
	d.hits = append(d.hits, &h)
}

func (d *Doc) focused(name string) bool { return d.pen.layer.Focus == d.id(name) }

// Focused says whether a control of this part of the page, by its name, has the
// focus; it is asked before the control is drawn.
func (d *Doc) Focused(name string) bool { return d.pen.layer.Focus == d.scope+"/"+name }

// Place puts a control made of whole rows, w cells wide, at col, row of what is
// laid out so far; h says what it does.
func (d *Doc) Place(name string, col, row, w int, rows []Line, h Hit) {
	Over(d.lines, rows, col, row, w)
	h.Col, h.Row, h.W, h.H = col, row, w, len(rows)
	d.hit(h, name)
}

// Line adds one row; what does not fit is cut.
func (d *Doc) Line(parts ...any) { d.lines = append(d.lines, L(parts...).Cut(d.W)) }

// Lines adds rows that are laid out already.
func (d *Doc) Lines(ls []Line) { d.lines = append(d.lines, ls...) }

// Text adds a paragraph, wrapped.
func (d *Doc) Text(parts ...any) { d.lines = append(d.lines, L(parts...).Wrap(d.W, "")...) }

// Hang adds a paragraph whose later rows line up after its mark: "▲ text".
func (d *Doc) Hang(mark any, parts ...any) {
	m := L(mark, " ")
	d.lines = append(d.lines, append(m, L(parts...)...).Wrap(d.W, strings.Repeat(" ", m.Width()))...)
}

// Note is a paragraph with a tone's glyph in front.
func (d *Doc) Note(t Tone, parts ...any) { d.Hang(t.Mark(), parts...) }

// Problem says what is wrong with a field, unless nothing is.
func (d *Doc) Problem(text string) {
	if text != "" {
		d.Note(Err, Paint(Red, text))
	}
}

// Gap adds an empty row, unless there is one already.
func (d *Doc) Gap() {
	if n := len(d.lines); n > 0 && len(d.lines[n-1]) > 0 {
		d.lines = append(d.lines, nil)
	}
}

// Rule separates.
func (d *Doc) Rule() { d.Line(Paint(Border, strings.Repeat("─", d.W))) }

// Pre shows text as it is, each of its lines wrapped only when too long.
func (d *Doc) Pre(text string, c Color) {
	for l := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		d.lines = append(d.lines, L(Paint(c, l)).Wrap(d.W, "")...)
	}
}

// sub is an empty part of the page w cells wide.
func (d *Doc) sub(w int) *Doc {
	return &Doc{W: max(1, w), Rows: max(1, d.Rows-len(d.lines)), pen: d.pen, area: d.area, scope: d.scope}
}

// take moves what was laid out in s to col, row of d.
func (d *Doc) take(s *Doc, col, row int) {
	for _, h := range s.hits {
		if h.area == d.area {
			h.Col += col
			h.Row += row
		}
	}
	for _, a := range s.areas {
		if a.parent == d.area {
			a.Col += col
			a.Row += row
		}
	}
	d.hits = append(d.hits, s.hits...)
	d.areas = append(d.areas, s.areas...)
	d.binds = append(d.binds, s.binds...)
}

// Indent draws fn n cells further in.
func (d *Doc) Indent(n int, fn func(*Doc)) {
	s := d.sub(d.W - n)
	fn(s)
	d.take(s, n, len(d.lines))
	pad := strings.Repeat(" ", n)
	for _, l := range s.lines {
		d.lines = append(d.lines, append(L(pad), l...))
	}
}

// Kind is the weight of a frame, which is its rank.
type Kind uint8

const (
	Round  Kind = iota // a card or panel
	Square             // data: diffs, logs, menus
	Double             // a dialog
	Heavy              // selected, or a drawer
	Dash               // not there yet: an add form, an empty slot
)

var frames = [...]string{Round: "╭─╮│╰╯", Square: "┌─┐│└┘", Double: "╔═╗║╚╝", Heavy: "┏━┓┃┗┛", Dash: "┌┄┐┆└┘"}

// Frame is a frame's look; Title, Tag and Foot sit on its lines.
type Frame struct {
	Kind             Kind
	Title, Tag, Foot string
	Tone             Tone // Plain is the frame's usual colour
	Lift             bool // heavy while something in it has the focus
	H                int  // at least this many rows, frame included
}

// Frame draws fn inside a frame.
func (d *Doc) Frame(f Frame, fn func(*Doc)) {
	s := d.sub(d.W - 4)
	s.Rows = max(1, s.Rows-2)
	fn(s)
	c := LineC
	if f.Tone != Plain {
		c = f.Tone.Color()
	}
	kind := f.Kind
	if f.Lift {
		for _, h := range s.hits {
			if h.ID == d.pen.layer.Focus {
				kind, c = Heavy, Accent
			}
		}
	}
	d.take(s, 2, len(d.lines)+1)
	for len(s.lines) < f.H-2 {
		s.lines = append(s.lines, nil)
	}
	d.lines = append(d.lines, frameLines(kind, c, f, d.W, s.lines)...)
}

// Box puts a frame w cells wide around rows.
func Box(f Frame, w int, rows []Line) []Line {
	c := LineC
	if f.Tone != Plain {
		c = f.Tone.Color()
	}
	return frameLines(f.Kind, c, f, w, rows)
}

func frameLines(kind Kind, c Color, f Frame, w int, in []Line) []Line {
	g := []rune(frames[kind])
	edge := func(left, right rune, title, tag string) Line {
		t := L(Paint(c, string(left)+string(g[1])))
		room := w - 4
		if title != "" {
			label := L(" ", Strong(title), " ").Cut(room)
			t = append(t, label...)
			room -= label.Width()
		}
		end := L()
		if tag != "" && Width(tag)+3 <= room {
			end = L(" ", Muted(tag), " ")
			room -= end.Width()
		}
		t = append(t, Paint(c, strings.Repeat(string(g[1]), max(0, room))))
		return append(append(t, end...), Paint(c, string(g[1])+string(right)))
	}
	out := []Line{edge(g[0], g[2], f.Title, f.Tag)}
	for _, l := range in {
		row := append(L(Paint(c, string(g[3])), " "), l.Pad(w-4)...)
		out = append(out, append(row, L(" ", Paint(c, string(g[3])))...))
	}
	return append(out, edge(g[4], g[5], "", f.Foot))
}

// Col is a part of a row of columns: W cells wide, or a share of what is left.
type Col struct {
	W     int
	Share int
	Draw  func(*Doc)
}

// Columns draws parts side by side with two cells between them, or under each
// other when the page is narrower than low.
func (d *Doc) Columns(low int, cols ...Col) {
	if d.W < low {
		for i, c := range cols {
			if i > 0 {
				d.Gap()
			}
			s := d.sub(d.W)
			c.Draw(s)
			d.take(s, 0, len(d.lines))
			d.lines = append(d.lines, s.lines...)
		}
		return
	}
	room, shares := d.W-2*(len(cols)-1), 0
	for _, c := range cols {
		room -= c.W
		shares += c.Share
	}
	x, height := 0, 0
	docs, widths := make([]*Doc, len(cols)), make([]int, len(cols))
	for i, c := range cols {
		w := c.W
		if c.Share > 0 {
			w = room * c.Share / shares
			room -= w
			shares -= c.Share
		}
		s := d.sub(w)
		c.Draw(s)
		d.take(s, x, len(d.lines))
		docs[i], widths[i] = s, w
		x += w + 2
		height = max(height, len(s.lines))
	}
	for y := range height {
		var row Line
		for i, s := range docs {
			var l Line
			if y < len(s.lines) {
				l = s.lines[y]
			}
			if row = append(row, l.Pad(widths[i])...); i < len(docs)-1 {
				row = append(row, Span{Text: "  "})
			}
		}
		d.lines = append(d.lines, row)
	}
}

// Grid draws n cells side by side, as many to a row as fit at low cells each.
func (d *Doc) Grid(low, n int, draw func(i int, d *Doc)) {
	per := max(1, min(n, (d.W+2)/(low+2)))
	for i := 0; i < n; i += per {
		var cols []Col
		for j := i; j < i+per; j++ {
			cols = append(cols, Col{Share: 1, Draw: func(s *Doc) {
				if j < n {
					draw(j, s)
				}
			}})
		}
		d.Columns(0, cols...)
	}
}

// Scroll draws fn in h rows that scroll on their own. With end it opens at the
// end and stays there as more is added, until someone scrolls up.
func (d *Doc) Scroll(name string, h int, end bool, fn func(*Doc)) {
	id := d.scope + "/" + name
	l := d.pen.layer
	a := &Area{ID: id, Row: len(d.lines), W: d.W, H: max(1, h), parent: d.area}
	s := &Doc{W: max(1, d.W-2), Rows: h, pen: d.pen, area: a, scope: d.scope + "/" + name}
	fn(s)
	was, seen := l.totals[id]
	stick := end && (!seen || l.off(id) >= was-a.H)
	if len(s.hits) == 0 && len(s.lines) > h {
		d.hit(Hit{Row: a.Row, W: d.W, H: h, own: a, Hint: "↑↓ scroll"}, name)
	}
	d.lines = append(d.lines, s.window(a, a.H, stick)...)
	d.hits = append(d.hits, s.hits...)
	d.areas = append(append(d.areas, s.areas...), a)
	d.binds = append(d.binds, s.binds...)
}

// Pan draws fn on a sheet wide cells across, and shows h rows of it that scroll
// in both directions.
func (d *Doc) Pan(name string, h, wide int, fn func(*Doc)) {
	l := d.pen.layer
	id := d.scope + "/" + name
	a := &Area{ID: id, Row: len(d.lines), W: max(1, d.W-2), H: max(1, h), Wide: max(1, wide), parent: d.area}
	if wide > a.W {
		a.H = max(1, a.H-1) // the last row is a scroll bar
	}
	s := &Doc{W: a.Wide, Rows: a.H, pen: d.pen, area: a, scope: id}
	fn(s)
	l.pan(a, 0)
	d.lines = append(d.lines, s.window(a, a.H, false)...)
	if wide > a.W {
		size := max(1, a.W*a.W/wide)
		at := (a.W - size) * l.offX(a) / (wide - a.W)
		d.Line(Paint(Border, strings.Repeat("─", at)), Paint(LineStrong, strings.Repeat("━", size)), Paint(Border, strings.Repeat("─", a.W-size-at)))
	}
	d.hits = append(d.hits, s.hits...)
	d.areas = append(append(d.areas, s.areas...), a)
	d.binds = append(d.binds, s.binds...)
}

// Reveal scrolls the area being drawn so that its next row shows. It is for
// the area's own rows, not those of a frame or a column in it.
func (d *Doc) Reveal() {
	a, l, row := d.area, d.pen.layer, len(d.lines)
	l.setOff(a.ID, max(min(l.off(a.ID), row), row-a.H+1))
}

// window is the h rows of the doc the area shows, with a scroll bar when there are more.
func (d *Doc) window(a *Area, h int, end bool) []Line {
	l := d.pen.layer
	a.Total = len(d.lines)
	most := max(0, a.Total-h)
	off := min(l.off(a.ID), most)
	if end {
		off = most
	}
	if off != l.off(a.ID) {
		l.setOff(a.ID, off)
	}
	size := max(1, h*h/max(1, a.Total))
	top := 0
	if most > 0 {
		top = (h - size) * off / most
	}
	out := make([]Line, h)
	for y := range h {
		if i := off + y; i < a.Total {
			out[y] = d.lines[i]
		}
		w := d.W
		if a.Wide > 0 {
			w = a.W
			out[y] = out[y].Skip(l.offX(a)).take(w, Style{}) // it goes on: no …
		}
		if most == 0 {
			continue
		}
		bar := Paint(Border, " │")
		if y >= top && y < top+size {
			bar.Text = " ┃"
			if bar.FG = LineStrong; l.Focus == a.ID {
				bar.FG = Accent
			}
		}
		out[y] = append(out[y].Pad(w), bar)
	}
	return out
}

// Over puts the rows of top on base at x, y.
func Over(base, top []Line, x, y, w int) {
	for i, l := range top {
		if y+i < 0 || y+i >= len(base) {
			continue
		}
		b := base[y+i]
		row := append(b.take(x, Style{}), l.take(w, Style{})...)
		base[y+i] = append(row, b.Skip(x+w)...)
	}
}

// Dim is what a dialog leaves of the screen under it.
func Dim(lines []Line) {
	for i, l := range lines {
		out := make(Line, len(l))
		for j, s := range l {
			out[j] = Span{s.Text, Style{FG: Border}}
		}
		lines[i] = out
	}
}
