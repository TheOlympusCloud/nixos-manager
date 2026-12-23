package ui

import (
	"slices"
	"strings"
)

// Layer is a screen, or a dialog over it, between two draws: which control has
// the focus, how far each area is scrolled, and what the last draw put where.
type Layer struct {
	Focus string
	Off   map[string]int // rows scrolled away, by area

	hits   []*Hit
	areas  []*Area
	binds  []Bind
	totals map[string]int // rows of each area in the last draw
	at     Hit            // where the focused control was, for when it is gone
	reveal bool           // the focus moved: scroll it into view
	enter  string         // a part of the screen the focus goes into once it has controls
	want   string         // the control in it that had the focus before
	lost   string         // the control that went away with the focus: it takes it back, unless a key or a click comes first
	next   string         // the control that gets the focus as soon as there is one of that name
}

// Enter puts the focus on the first control whose id starts with prefix, or on
// want if it is there, as soon as there is one.
func (l *Layer) Enter(prefix, want string) { l.Focus, l.lost, l.enter, l.want = "", "", prefix, want }

// Top scrolls an area back to its start.
func (l *Layer) Top(id string) { delete(l.Off, id) }

// Hit is something on the screen that takes the focus.
type Hit struct {
	ID       string
	Col, Row int // in its area
	W, H     int
	Do       func() // Enter, Space or a click
	Input    *Input // typing goes here
	Enter    func() // Enter in the input
	Change   func() // after the input's text changed
	Keys     map[string]func()
	Hint     string // what it does, for the bottom line
	Search   bool   // "/" goes here
	Auto     bool   // has the focus when a dialog opens
	Open     bool   // the tab that is shown: a page that opens on it starts there
	area     *Area
	own      *Area // set for an area without controls, such as a log: the arrows scroll it
}

// Area is a part of the screen that scrolls; the page itself is one.
type Area struct {
	ID       string
	Col, Row int // in the parent
	W, H     int
	Total    int
	Wide     int // cells across what it shows, when that scrolls sideways too
	parent   *Area
}

// Bind is a key of the whole screen, shown in the bottom line.
type Bind struct {
	Key, Label string
	Do         func()
}

// Pen is what every part of one draw shares.
type Pen struct {
	layer *Layer
	ids   map[string]int
	Tick  int  // the clock, 80 ms a step
	Still bool // no motion: everything shows its last frame
	Moves bool // something drawn moves: draw again on the next step
}

func (l *Layer) off(id string) int { return l.Off[id] }

func (l *Layer) setOff(id string, n int) {
	if l.Off == nil {
		l.Off = map[string]int{}
	}
	l.Off[id] = max(0, n)
}

const sideways = "→" // ends the key of an area's cells scrolled away to the left

func (l *Layer) offX(a *Area) int { return l.off(a.ID + sideways) }

// Draw lays fn out on w cells and returns the h rows on screen. With fit, it
// returns fewer when there is less to show.
func (l *Layer) Draw(w, h int, fit bool, pen *Pen, fn func(*Doc)) []Line {
	for try := 0; ; try++ {
		pen.layer, pen.ids = l, map[string]int{}
		root := &Area{ID: "page", W: w, H: h}
		d := &Doc{W: w - 2, Rows: h, pen: pen, area: root}
		fn(d)
		l.hits, l.areas, l.binds = d.hits, append(d.areas, root), d.binds
		lines := d.window(root, h, false)
		if l.totals == nil {
			l.totals = map[string]int{}
		}
		for _, a := range l.areas {
			l.totals[a.ID] = a.Total
		}
		if !l.settle() || try > 2 {
			if fit && root.Total < h {
				lines = lines[:root.Total]
			}
			return lines
		}
	}
}

// settle gives the focus to a control that exists and scrolls it into view; it
// says whether that changed what is on screen.
func (l *Layer) settle() bool {
	changed := l.next != "" && l.Go(l.next)
	if changed {
		l.next = ""
	}
	f := l.focused()
	if back := l.hit(l.lost); back != nil { // such as a button that was off while it worked
		f, l.Focus, l.lost, l.reveal, changed = back, back.ID, "", true, true
	}
	if f == nil {
		if l.enter != "" {
			for _, h := range l.hits {
				if h.ID == l.want {
					f = h
					break
				}
				if h.Input == nil && strings.HasPrefix(h.ID, l.enter) && (f == nil || h.Open && !f.Open) { // a field would take the keys that go elsewhere
					f = h
				}
			}
			l.reveal = f != nil && f.ID == l.want
		} else if l.Focus != "" { // it is gone: the nearest one takes over
			f = l.nearest()
			l.reveal = f != nil
			if l.lost == "" {
				l.lost = l.Focus
			}
		} else if i := slices.IndexFunc(l.hits, func(h *Hit) bool { return h.Auto }); i >= 0 {
			f = l.hits[i]
			l.reveal = true
		}
		id := ""
		if f != nil {
			id = f.ID
		}
		changed = id != l.Focus
		l.Focus = id
	}
	if f == nil {
		return changed
	}
	x, y := f.pos(l)
	l.at = Hit{Col: x, Row: y, W: f.W, H: f.H}
	if !l.reveal {
		return changed
	}
	l.reveal = false
	row, h := f.Row, f.H
	for a := f.area; a != nil; a = a.parent {
		if a == f.area && a.Wide > 0 {
			off := l.offX(a)
			if to := min(f.Col, max(off, f.Col+f.W-a.W)); to != off {
				l.setOff(a.ID+sideways, to)
				changed = true
			}
		}
		off := l.off(a.ID)
		to := off
		if row+h > off+a.H {
			to = row + h - a.H
		}
		if row < to {
			to = row
		}
		if row <= 3 && a.parent == nil && row+h <= a.H { // the page's title stays with its first controls
			to = 0
		}
		if to != off {
			l.setOff(a.ID, to)
			changed = true
		}
		row = a.Row + row - l.off(a.ID)
	}
	return changed
}

func (l *Layer) focused() *Hit { return l.hit(l.Focus) }

func (l *Layer) hit(id string) *Hit {
	for _, h := range l.hits {
		if h.ID == id {
			return h
		}
	}
	return nil
}

// Hint is what the focused control does.
func (l *Layer) Hint() string {
	if f := l.focused(); f != nil {
		return f.Hint
	}
	return ""
}

// Typing says whether the focus is in a field, which gets every printable key.
func (l *Layer) Typing() bool {
	f := l.focused()
	return f != nil && f.Input != nil
}

// Escape is what Esc does here: in the focused control, or on the whole screen.
func (l *Layer) Escape() (do func()) {
	if f := l.focused(); f != nil && f.Keys["esc"] != nil {
		return f.Keys["esc"]
	}
	for _, b := range l.binds {
		if b.Key == "esc" {
			do = b.Do
		}
	}
	return do
}

// Binds are the screen's own keys.
func (l *Layer) Binds() []Bind { return l.binds }

// pos is where the control is on the layer; outside of it when scrolled away.
func (h *Hit) pos(l *Layer) (x, y int) {
	x, y = h.Col, h.Row
	for a := h.area; a != nil; a = a.parent {
		x += a.Col - l.offX(a)
		y += a.Row - l.off(a.ID)
	}
	return x, y
}

// part is the first name in a control's id: the view it is in, the navigation.
func part(id string) string {
	p, _, _ := strings.Cut(strings.TrimPrefix(id, "/"), "/")
	return p
}

func (l *Layer) nearest() *Hit {
	var best *Hit
	score := 0
	for _, h := range l.hits {
		x, y := h.pos(l)
		s := 4*gap(y, h.H, l.at.Row, l.at.H) + gap(x, h.W, l.at.Col, l.at.W)
		if part(h.ID) != part(l.Focus) { // beside a page is the navigation, which is no neighbour
			s += 1000
		}
		if best == nil || s < score {
			best, score = h, s
		}
	}
	return best
}

// gap is the distance between two stretches, 0 when they overlap.
func gap(a, an, b, bn int) int { return max(0, a-(b+bn-1), b-(a+an-1)) }

// focus gives h the focus.
func (l *Layer) focus(h *Hit) {
	l.Focus = h.ID
	l.reveal = true
}

// Next gives the focus to the first control whose id ends in name, once it is drawn.
func (l *Layer) Next(name string) { l.next, l.lost = name, "" }

// Go gives the focus to the first control whose id ends in name, and scrolls
// it to the top of its area.
func (l *Layer) Go(name string) bool {
	for _, h := range l.hits {
		if strings.HasSuffix(h.ID, "/"+name) {
			l.focus(h)
			if h.area != nil && h.area.parent != nil {
				l.setOff(h.area.ID, h.Row)
			}
			return true
		}
	}
	return false
}

// Search moves to the screen's search field, if it has one.
func (l *Layer) Search() bool {
	for _, h := range l.hits {
		if h.Search {
			l.focus(h)
			return true
		}
	}
	return false
}

// move gives the focus to the next control in a direction.
func (l *Layer) move(dx, dy int) bool {
	if len(l.hits) == 0 {
		return false
	}
	f := l.focused()
	if f == nil {
		f = l.hits[0]
		for _, h := range l.hits { // the first one on screen, not one scrolled away
			if _, y := h.pos(l); y >= 0 {
				f = h
				break
			}
		}
		l.focus(f)
		return true
	}
	fx, fy := f.pos(l)
	var best *Hit
	score := 0
	for _, h := range l.hits {
		if h == f {
			continue
		}
		x, y := h.pos(l)
		var s int
		if dy != 0 {
			ahead := y - (fy + f.H - 1)
			if dy < 0 {
				ahead = fy - (y + h.H - 1)
			}
			if ahead <= 0 {
				continue
			}
			s = 100*ahead + 300*gap(x, h.W, fx, f.W) + abs(x-fx)
			if h.area != f.area {
				s += 200
			}
		} else {
			ahead := x - (fx + f.W - 1)
			if dx < 0 {
				ahead = fx - (x + h.W - 1)
			}
			inside := dx > 0 && y == fy && x > fx && x+h.W <= fx+f.W // a row's own buttons
			if ahead <= 0 && !inside && !(dx < 0 && y == fy && x <= fx && x+h.W >= fx+f.W) {
				continue
			}
			s = 100*gap(y, h.H, fy, f.H) + max(0, ahead)
			if inside {
				s = x - fx
			}
		}
		if best == nil || s < score {
			best, score = h, s
		}
	}
	if best == nil {
		return false
	}
	if dy != 0 && l.beyond(f.area, best) > nudge && l.scroll(f.area, nudge*dy) {
		return true // what is between two controls gets read, not jumped over
	}
	l.focus(best)
	return true
}

const nudge = 3 // rows an arrow key scrolls when the next control is further away

// beyond is how many rows a must scroll to show h; a lot when h is not in it.
func (l *Layer) beyond(a *Area, h *Hit) int {
	row := h.Row
	for in := h.area; in != a; in = in.parent {
		if in == nil {
			return 1 << 20
		}
		row += in.Row - l.off(in.ID)
	}
	off := l.off(a.ID)
	return max(0, off-row, row+h.H-off-a.H)
}

func abs(n int) int { return max(n, -n) }

// step gives the focus to the next or previous control in reading order.
func (l *Layer) step(by int) bool {
	if len(l.hits) == 0 {
		return false
	}
	i := slices.IndexFunc(l.hits, func(h *Hit) bool { return h.ID == l.Focus })
	switch {
	case i < 0 && by < 0:
		i = len(l.hits) - 1
	case i < 0:
		i = 0
	default:
		i = (i + by + len(l.hits)) % len(l.hits)
	}
	l.focus(l.hits[i])
	return true
}

// scroll moves an area by rows, or else the one around it; it says whether one moved.
func (l *Layer) scroll(a *Area, by int) bool {
	for ; a != nil; a = a.parent {
		off := l.off(a.ID)
		if to := min(max(0, off+by), max(0, a.Total-a.H)); to != off {
			l.setOff(a.ID, to)
			return true
		}
	}
	return false
}

// pan scrolls an area sideways; it says whether it moved.
func (l *Layer) pan(a *Area, by int) bool {
	off := l.offX(a)
	to := min(max(0, off+by), max(0, a.Wide-a.W))
	l.setOff(a.ID+sideways, to)
	return to != off
}

func (l *Layer) page() *Area {
	if len(l.areas) == 0 {
		return nil
	}
	return l.areas[len(l.areas)-1]
}

// Key handles a key press; text is what it types. It returns what to do, if
// the key does something beyond moving around, and whether it was used.
func (l *Layer) Key(key, text string) (do func(), used bool) {
	l.enter, l.next, l.lost = "", "", ""
	f := l.focused()
	if f != nil {
		if fn := f.Keys[key]; fn != nil {
			return fn, true
		}
		if f.Input != nil {
			if key == "enter" && !f.Input.Multi {
				return f.Enter, true
			}
			before := f.Input.Text()
			if f.Input.key(key, text, f.W) {
				if f.Input.Text() != before {
					return f.Change, true
				}
				return nil, true
			}
		}
	}
	for _, b := range l.binds {
		if b.Key == key && (f == nil || f.Input == nil || len(key) > 1) {
			return b.Do, true
		}
	}
	switch key {
	case "enter", "space":
		if f != nil && f.Do != nil {
			return f.Do, true
		}
	case "tab":
		return nil, l.step(1)
	case "shift+tab":
		return nil, l.step(-1)
	case "up", "down":
		by := 1
		if key == "up" {
			by = -1
		}
		if f != nil && f.own != nil && l.scrollOnly(f.own, by) {
			return nil, true
		}
		if l.move(0, by) {
			return nil, true
		}
		a := l.page()
		if f != nil {
			a = f.area
		}
		return nil, l.scroll(a, nudge*by)
	case "left":
		return nil, l.move(-1, 0) || f != nil && l.pan(f.area, -4)
	case "right":
		return nil, l.move(1, 0) || f != nil && l.pan(f.area, 4)
	case "pgup", "pgdown", "home", "end":
		a := l.page()
		if f != nil {
			if a = f.area; f.own != nil {
				a = f.own
			}
		}
		if a == nil {
			return nil, false
		}
		by := map[string]int{"pgup": 2 - a.H, "pgdown": a.H - 2, "home": -1 << 20, "end": 1 << 20}[key]
		if !l.scroll(a, by) {
			return nil, true
		}
		l.follow(by)
		return nil, true
	}
	if text != "" { // typing on a dialog's list goes on in its field
		for _, h := range l.hits {
			if h.Auto && h.Input != nil {
				l.focus(h)
				h.Input.insert(text)
				return h.Change, true
			}
		}
	}
	return nil, false
}

func (l *Layer) scrollOnly(a *Area, by int) bool {
	off := l.off(a.ID)
	to := min(max(0, off+by), max(0, a.Total-a.H))
	l.setOff(a.ID, to)
	return to != off
}

// follow keeps the focus on screen after a jump: the first control still
// visible takes it.
func (l *Layer) follow(by int) {
	f := l.focused()
	if f == nil || f.own != nil {
		return
	}
	visible := func(h *Hit) bool {
		x, y := h.Col, h.Row
		for a := h.area; a != nil; a = a.parent {
			if y -= l.off(a.ID); y < 0 || y >= a.H {
				return false
			}
			x += a.Col
			y += a.Row
		}
		return true
	}
	if visible(f) {
		return
	}
	hits := l.hits
	if by < 0 {
		hits = slices.Clone(hits)
		slices.Reverse(hits)
	}
	for _, h := range hits {
		if h.area == f.area && visible(h) {
			l.Focus = h.ID
			return
		}
	}
}

// Paste types text into the focused field.
func (l *Layer) Paste(text string) (do func()) {
	l.lost = ""
	f := l.focused()
	if f == nil || f.Input == nil {
		return nil
	}
	f.Input.insert(text)
	return f.Change
}

// Click focuses what is at x, y and returns what it does.
func (l *Layer) Click(x, y int) func() {
	l.enter, l.lost = "", ""
	var hit *Hit
	for _, h := range l.hits { // the last one drawn there is the innermost
		hx, hy := h.pos(l)
		if x >= hx && x < hx+h.W && y >= hy && y < hy+h.H && l.shows(h, x, y) && (hit == nil || h.W <= hit.W) {
			hit = h
		}
	}
	if hit == nil {
		return nil
	}
	l.Focus = hit.ID
	hx, hy := hit.pos(l)
	l.at = Hit{Col: hx, Row: hy, W: hit.W, H: hit.H} // what it does may take it away before the next draw
	return hit.Do
}

// shows says whether x, y of the layer is inside every area around h.
func (l *Layer) shows(h *Hit, x, y int) bool {
	for a := h.area; a != nil; a = a.parent {
		if left, top := l.corner(a); y < top || y >= top+a.H || a.Wide > 0 && (x < left || x >= left+a.W) {
			return false
		}
	}
	return true
}

// corner is where an area is on the layer.
func (l *Layer) corner(a *Area) (left, top int) {
	left, top = a.Col, a.Row
	for p := a.parent; p != nil; p = p.parent {
		left += p.Col - l.offX(p)
		top += p.Row - l.off(p.ID)
	}
	return left, top
}

// Wheel scrolls what is under x, y by rows, or by cells sideways.
func (l *Layer) Wheel(x, y, by, across int) {
	in := l.page()
	if in == nil {
		return
	}
	for _, a := range l.areas {
		left, top := l.corner(a)
		if a.parent != nil && x >= left && x < left+a.W && y >= top && y < top+a.H && (in.parent == nil || a.W <= in.W) {
			in = a
		}
	}
	if across != 0 {
		l.pan(in, across)
		return
	}
	l.scroll(in, by)
}
