package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Input is a text field. The view keeps it between draws.
type Input struct {
	Secret bool // shown as dots
	Multi  bool // more than one line: Enter starts a new one

	text []rune
	cur  int
}

// NewInput is a field holding text.
func NewInput(text string) *Input {
	in := &Input{}
	in.Set(text)
	return in
}

// Text is what the field holds.
func (in *Input) Text() string { return string(in.text) }

// Trim is what the field holds without the spaces around it.
func (in *Input) Trim() string { return strings.TrimSpace(string(in.text)) }

// Set replaces the text and puts the cursor at its end.
func (in *Input) Set(text string) {
	in.text = []rune(text)
	in.cur = len(in.text)
}

func (in *Input) insert(s string) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if !in.Multi {
		s = strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", " ")
	}
	rs := []rune(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, s))
	in.text = append(in.text[:in.cur:in.cur], append(rs, in.text[in.cur:]...)...)
	in.cur += len(rs)
}

func (in *Input) erase(from, to int) {
	from, to = max(0, from), min(len(in.text), to)
	in.text = append(in.text[:from:from], in.text[to:]...)
	in.cur = from
}

// key edits the text; false when the key is not one of a field, which then
// moves the focus. w is the field's width, for the rows of a long text.
func (in *Input) key(key, text string, w int) bool {
	word := func() int { // where the word before the cursor starts
		i := in.cur
		for i > 0 && in.text[i-1] == ' ' {
			i--
		}
		for i > 0 && in.text[i-1] != ' ' && in.text[i-1] != '\n' {
			i--
		}
		return i
	}
	switch key {
	case "left":
		if in.cur == 0 {
			return false
		}
		in.cur--
	case "right":
		if in.cur == len(in.text) {
			return false
		}
		in.cur++
	case "home", "ctrl+a":
		for in.cur > 0 && in.text[in.cur-1] != '\n' {
			in.cur--
		}
	case "end", "ctrl+e":
		for in.cur < len(in.text) && in.text[in.cur] != '\n' {
			in.cur++
		}
	case "backspace":
		if in.cur > 0 {
			in.erase(in.cur-1, in.cur)
		}
	case "delete":
		if in.cur < len(in.text) {
			in.erase(in.cur, in.cur+1)
		}
	case "ctrl+w", "alt+backspace":
		in.erase(word(), in.cur)
	case "ctrl+u":
		in.erase(0, in.cur)
	case "enter":
		in.insert("\n")
	case "up", "down":
		if !in.Multi {
			return false
		}
		return in.vertical(key == "up", w)
	default:
		if text == "" {
			return false
		}
		in.insert(text)
	}
	return true
}

// rows are the starts of the field's rows, wrapped at w cells.
func (in *Input) rows(w int) []int {
	starts := []int{0}
	used := 0
	for i, r := range in.text {
		n := ansi.StringWidth(string(r))
		if r == '\n' {
			starts, used = append(starts, i+1), 0
			continue
		}
		if used+n > w {
			starts, used = append(starts, i), 0
		}
		used += n
	}
	return starts
}

func (in *Input) at(starts []int) int {
	row := 0
	for i, s := range starts {
		if s <= in.cur {
			row = i
		}
	}
	return row
}

func (in *Input) vertical(up bool, w int) bool {
	starts := in.rows(w - 1)
	row := in.at(starts)
	col := in.cur - starts[row]
	if up {
		row--
	} else {
		row++
	}
	if row < 0 || row >= len(starts) {
		return false
	}
	end := len(in.text)
	if row+1 < len(starts) {
		if end = starts[row+1]; in.text[end-1] == '\n' {
			end--
		}
	}
	in.cur = min(starts[row]+col, end)
	return true
}

// draw is the field w cells wide and h rows tall, with a block for the cursor.
func (in *Input) draw(w, h int, hint string, focus bool) []Line {
	bg := BgInput
	if focus {
		bg = BgActive
	}
	st := Style{FG: FgStrong, BG: bg}
	caret := Style{FG: OnAccent, BG: Accent}
	if len(in.text) == 0 {
		l := Line{}
		if focus {
			l = append(l, Span{" ", caret})
		}
		rows := []Line{append(l, Span{hint, Style{FG: FgFaint, BG: bg}}).Cut(w).take(w, st)}
		for len(rows) < h {
			rows = append(rows, Line{}.take(w, st))
		}
		return rows
	}
	show := func(from, to int) Line {
		var l Line
		text := func(a, b int) string {
			if in.Secret {
				return strings.Repeat("•", max(0, b-a))
			}
			return string(in.text[a:max(a, b)])
		}
		if !focus || in.cur < from || in.cur > to {
			return L(Span{text(from, to), st})
		}
		l = append(l, L(Span{text(from, in.cur), st})...)
		if in.cur < to {
			return append(append(l, Span{text(in.cur, in.cur+1), caret}), L(Span{text(in.cur+1, to), st})...)
		}
		return append(l, Span{" ", caret})
	}
	if !in.Multi {
		from := 0
		for focus && ansi.StringWidth(string(in.text[from:in.cur])) > w-1 {
			from++
		}
		return []Line{show(from, len(in.text)).take(w, st)}
	}
	starts := in.rows(w - 1)
	top := 0
	if row := in.at(starts); focus && row >= h {
		top = row - h + 1
	}
	var out []Line
	for i := top; i < top+h; i++ {
		if i >= len(starts) {
			out = append(out, Line{}.take(w, st))
			continue
		}
		end := len(in.text)
		if i+1 < len(starts) {
			if end = starts[i+1]; in.text[end-1] == '\n' {
				end--
			} else if in.cur == end { // the cursor stands at the start of the next row
				l := L(Span{string(in.text[starts[i]:end]), st})
				out = append(out, l.take(w, st))
				continue
			}
		}
		out = append(out, show(starts[i], end).take(w, st))
	}
	return out
}
