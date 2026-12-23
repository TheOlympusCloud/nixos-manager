// Package ui draws the console in a terminal the way the web page draws it:
// text on one grid of cells, framed, coloured and laid out by the rules of
// design/ascii/README.md. A page is a Doc, built again from the state every
// time something changes; its controls carry what they do.
package ui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// Color names a colour of the theme; the names are the tokens of web/src/app.css.
type Color uint8

const (
	Inherit Color = iota // the screen's own text colour or background
	Bg
	BgRaised
	BgHover
	BgActive
	BgInput
	Border
	LineC
	LineStrong
	Shade
	Fg
	FgStrong
	FgMuted
	FgFaint
	Accent
	AccentStrong
	AccentFill
	OnAccent
	Green
	Red
	Yellow
	Purple
	Cyan
	GServices
	GPrograms
	GVirtualisation
	GHardware
	colorCount
)

// Theme is a set of colours.
type Theme struct {
	Name string
	hex  [colorCount]string
}

// Night is the default; Print is the same console on paper, for daylight.
var (
	Night = Theme{"night", [colorCount]string{
		Bg: "0a0d15", BgRaised: "10141f", BgHover: "171d2c", BgActive: "1f273b", BgInput: "131826",
		Border: "333b54", LineC: "3d4763", LineStrong: "6b78a0", Shade: "222838",
		Fg: "d3cfc3", FgStrong: "f6f2e6", FgMuted: "a6abbb", FgFaint: "8f95ab",
		Accent: "7ebae4", AccentStrong: "a5d2f2", AccentFill: "5277c3", OnAccent: "06080d",
		Green: "8dd28a", Red: "ff7468", Yellow: "f0b950", Purple: "b9a0f5", Cyan: "6fd2c6",
		GServices: "6fd2c6", GPrograms: "b9a0f5", GVirtualisation: "f08fb6", GHardware: "f09a5e",
	}}
	Print = Theme{"print", [colorCount]string{
		Bg: "f3f1e7", BgRaised: "faf8f0", BgHover: "e4e7d6", BgActive: "d3dcc6", BgInput: "fdfcf7",
		Border: "c9c6b6", LineC: "a3a696", LineStrong: "666c62", Shade: "cfd0c0",
		Fg: "23272e", FgStrong: "0e1114", FgMuted: "4a4f55", FgFaint: "5a5f63",
		Accent: "264f9c", AccentStrong: "1c3d7c", AccentFill: "264f9c", OnAccent: "faf8f0",
		Green: "1f6338", Red: "a32a22", Yellow: "6e4f00", Purple: "5f3fa0", Cyan: "0d5c64",
		GServices: "0d5c64", GPrograms: "5f3fa0", GVirtualisation: "91305f", GHardware: "84400f",
	}}
)

// ThemeNamed is Print for "print", else Night.
func ThemeNamed(name string) Theme {
	if name == Print.Name {
		return Print
	}
	return Night
}

// Hex is the colour as #rrggbb.
func (t Theme) Hex(c Color) string { return "#" + t.hex[c] }

func (t Theme) sgr(c Color) string {
	n, _ := strconv.ParseUint(t.hex[c], 16, 32)
	return fmt.Sprintf("2;%d;%d;%d", n>>16, n>>8&0xff, n&0xff)
}

// Style is how a piece of text looks.
type Style struct {
	FG, BG    Color
	Bold      bool
	Underline bool
	Strike    bool
}

// Span is text in one style, Line the spans of one row.
type (
	Span struct {
		Text string
		Style
	}
	Line []Span
)

// The voices of the console.
func Strong(s string) Span         { return Span{s, Style{FG: FgStrong, Bold: true}} }
func Muted(s string) Span          { return Span{s, Style{FG: FgMuted}} }
func Faint(s string) Span          { return Span{s, Style{FG: FgFaint}} }
func Code(s string) Span           { return Span{s, Style{FG: FgStrong}} } // a path, an attribute, a hash
func Paint(c Color, s string) Span { return Span{s, Style{FG: c}} }

// Tone colours a state. A state always carries a glyph or a word too, never colour alone.
type Tone uint8

const (
	Plain Tone = iota
	OK
	Warn
	Err
	Info
	Off
)

// Color is the text colour of a tone.
func (t Tone) Color() Color {
	return [...]Color{Fg, Green, Yellow, Red, Accent, FgFaint}[t]
}

// Glyph is the sign of a tone: ● ok, ▲ warning, ✖ failed, ◆ suggestion, ○ silent.
func (t Tone) Glyph() string {
	return [...]string{"·", "●", "▲", "✖", "◆", "○"}[t]
}

// Mark is the tone's glyph in its colour.
func (t Tone) Mark() Span { return Paint(t.Color(), t.Glyph()) }

// L makes a line of strings, spans and lines.
func L(parts ...any) Line {
	var out Line
	for _, p := range parts {
		switch v := p.(type) {
		case nil:
		case string:
			if v != "" {
				out = append(out, Span{Text: v})
			}
		case Span:
			if v.Text != "" {
				out = append(out, v)
			}
		case Line:
			out = append(out, v...)
		default:
			out = append(out, Span{Text: fmt.Sprint(v)})
		}
	}
	return out
}

// Join puts sep between the lines that are not empty.
func Join(sep string, lines ...Line) Line {
	var out Line
	for _, l := range lines {
		if len(l) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, Faint(sep))
		}
		out = append(out, l...)
	}
	return out
}

// String is the text without its styles.
func (l Line) String() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text)
	}
	return b.String()
}

// Width is how many cells the text takes.
func Width(s string) int {
	n := 0
	for _, r := range s { // most of a screen is plain text and frames: one cell each
		if (r < ' ' || r >= 0x7f) && (r < '─' || r > '▟') {
			return ansi.StringWidth(Clean(s))
		}
		n++
	}
	return n
}

// Width is how many cells the line takes.
func (l Line) Width() int {
	n := 0
	for _, s := range l {
		n += Width(s.Text)
	}
	return n
}

// Clean leaves nothing in s that a terminal would act on: logs, commit messages
// and error texts come from elsewhere, and an escape sequence in one must not
// reach the terminal. A tab becomes spaces, every other control or formatting
// character goes.
func Clean(s string) string {
	bad := func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != '\u200d' || r == unicode.ReplacementChar
	}
	if strings.IndexFunc(s, bad) < 0 {
		return s
	}
	s = ansi.Strip(s)
	return strings.Map(func(r rune) rune {
		if r == ' ' || !bad(r) {
			return r
		}
		return -1
	}, strings.ReplaceAll(s, "\t", "  "))
}

// Cut is the line in at most w cells, ending in … when something had to go.
func (l Line) Cut(w int) Line {
	if l.Width() <= w {
		return l
	}
	if w <= 0 {
		return nil
	}
	var out Line
	room := w - 1
	for _, s := range l {
		n := Width(s.Text)
		if n <= room {
			out = append(out, s)
			room -= n
			continue
		}
		s.Text = ansi.Truncate(Clean(s.Text), room, "") + "…"
		return append(out, s)
	}
	return out
}

// Skip is the line without its first n cells. A wide character cut in half leaves a space.
func (l Line) Skip(n int) Line {
	for i, s := range l {
		w := Width(s.Text)
		if n < w {
			text := Clean(s.Text)
			rest := ansi.TruncateLeft(text, n, "")
			if Width(rest) > w-n {
				rest = ansi.TruncateLeft(text, n+1, "")
			}
			s.Text = strings.Repeat(" ", max(0, w-n-Width(rest))) + rest
			return append(Line{s}, l[i+1:]...)
		}
		n -= w
	}
	return nil
}

// take is exactly the first w cells of the line, filled up with spaces.
func (l Line) take(w int, fill Style) Line {
	var out Line
	room := w
	for _, s := range l {
		n := Width(s.Text)
		if n > room {
			s.Text = ansi.Truncate(Clean(s.Text), room, "")
			n = Width(s.Text)
			out = append(out, s)
			room -= n
			break
		}
		out = append(out, s)
		room -= n
	}
	if room > 0 {
		out = append(out, Span{strings.Repeat(" ", room), fill})
	}
	return out
}

// Pad is the line filled up with spaces, or cut, to w cells.
func (l Line) Pad(w int) Line { return l.Cut(w).take(w, Style{}) }

// Right is the line pushed to the right edge of w cells.
func (l Line) Right(w int) Line {
	l = l.Cut(w)
	return append(L(strings.Repeat(" ", w-l.Width())), l...)
}

// On gives every span without a background this one.
func (l Line) On(bg Color) Line {
	out := make(Line, len(l))
	for i, s := range l {
		if s.BG == Inherit {
			s.BG = bg
		}
		out[i] = s
	}
	return out
}

// Reverse is the look of the focused control: text in the colour of the
// background, on the accent, whatever colours it had.
func (l Line) Reverse(on Color) Line {
	out := make(Line, len(l))
	for i, s := range l {
		s.FG, s.BG = OnAccent, on
		out[i] = s
	}
	return out
}

// Wrap breaks the line at spaces into rows of at most w cells; a word longer
// than a row breaks where the row ends. indent is what every row after the
// first starts with.
func (l Line) Wrap(w int, indent string) []Line {
	w = max(1, w)
	type word struct {
		line Line
		w    int
		gap  Line // the spaces before it
	}
	var words []word
	cur := word{}
	flush := func() {
		if cur.w > 0 {
			words = append(words, cur)
			cur = word{}
		}
	}
	for _, s := range l {
		text := Clean(s.Text)
		for text != "" {
			i := strings.IndexByte(text, ' ')
			if i == 0 {
				flush()
				n := len(text) - len(strings.TrimLeft(text, " "))
				cur.gap = append(cur.gap, Span{text[:n], s.Style})
				text = text[n:]
				continue
			}
			if i < 0 {
				i = len(text)
			}
			cur.line = append(cur.line, Span{text[:i], s.Style})
			cur.w += Width(text[:i])
			text = text[i:]
		}
	}
	flush()
	var rows []Line
	var row Line
	used, head := 0, 0
	next := func() {
		rows = append(rows, row)
		row, used, head = nil, 0, 0
		if indent != "" && Width(indent) < w {
			row, used, head = L(indent), Width(indent), Width(indent)
		}
	}
	for _, wd := range words {
		gap := wd.gap.Width()
		if used > head && used+gap+wd.w > w {
			next()
			gap = 0
		} else if len(rows) > 0 && used == head {
			gap = 0
		}
		if gap > 0 && used+gap < w {
			row = append(row, wd.gap...)
			used += gap
		}
		for wd.w > w-used { // longer than a whole row
			room := w - used
			row = append(row, wd.line.take(room, Style{})...)
			wd.line = wd.line.Skip(room)
			wd.w -= room
			next()
		}
		row = append(row, wd.line...)
		used += wd.w
	}
	return append(rows, row)
}

// write appends the line as escape codes. Every span names its colours, so the
// screen looks the same whatever the terminal's own colours are.
func (l Line) write(b *strings.Builder, t Theme) {
	last := Style{}
	first := true
	for _, s := range l {
		st := s.Style
		if st.FG == Inherit {
			st.FG = Fg
		}
		if st.BG == Inherit {
			st.BG = Bg
		}
		if first || st != last {
			b.WriteString("\x1b[0;38;" + t.sgr(st.FG) + ";48;" + t.sgr(st.BG))
			if st.Bold {
				b.WriteString(";1")
			}
			if st.Underline {
				b.WriteString(";4")
			}
			if st.Strike {
				b.WriteString(";9")
			}
			b.WriteByte('m')
			first, last = false, st
		}
		b.WriteString(Clean(s.Text))
	}
}

// Screen is lines as the terminal gets them.
func Screen(lines []Line, w int, t Theme) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		l.take(w, Style{}).write(&b, t)
	}
	b.WriteString("\x1b[0m")
	return b.String()
}
