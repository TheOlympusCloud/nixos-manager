package ui

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
)

func itoa(n int) string { return strconv.Itoa(n) }

// font is the pixel face: five pixel rows a glyph, printed as three rows of half blocks.
var font = map[rune]string{
	'A': "010 101 111 101 101", 'B': "110 101 110 101 110", 'C': "011 100 100 100 011", 'D': "110 101 101 101 110",
	'E': "111 100 110 100 111", 'F': "111 100 110 100 100", 'G': "011 100 101 101 011", 'H': "101 101 111 101 101",
	'I': "111 010 010 010 111", 'J': "001 001 001 101 010", 'K': "101 101 110 101 101", 'L': "100 100 100 100 111",
	'M': "10001 11011 10101 10001 10001", 'N': "1001 1101 1011 1001 1001", 'O': "010 101 101 101 010",
	'P': "110 101 110 100 100", 'Q': "010 101 101 111 011", 'R': "110 101 110 101 101", 'S': "011 100 010 001 110",
	'T': "111 010 010 010 010", 'U': "101 101 101 101 111", 'V': "101 101 101 101 010",
	'W': "10001 10001 10101 11011 10001", 'X': "101 101 010 101 101", 'Y': "101 101 010 010 010",
	'Z': "111 001 010 100 111", '0': "111 101 101 101 111", '1': "010 110 010 010 111", '2': "110 001 010 100 111",
	'3': "110 001 010 001 110", '4': "101 101 111 001 001", '5': "111 100 110 001 110", '6': "011 100 111 101 111",
	'7': "111 001 010 010 010", '8': "111 101 111 101 111", '9': "111 101 111 001 110", ' ': "00 00 00 00 00",
	'.': "0 0 0 0 1", ',': "00 00 00 01 10", '-': "000 000 111 000 000", '/': "001 001 010 100 100",
	':': "0 1 0 1 0", '!': "1 1 1 0 1", '?': "110 001 010 000 010", '+': "000 010 111 010 000", '_': "000 000 000 000 111",
	'&': "010 101 010 101 011", '\'': "1 1 0 0 0", '>': "100 010 001 010 100", '%': "101 001 010 100 101",
	'@': "111 101 101 100 011",
}

// Pixels is text in the pixel face: three rows of ▀▄█.
func Pixels(text string) []string {
	var rows [6]string
	for _, r := range strings.ToUpper(text) {
		g, ok := font[r]
		if !ok {
			g = font['?']
		}
		for y, bits := range strings.Fields(g) {
			rows[y] += bits + "0"
		}
	}
	rows[5] = strings.Repeat("0", len(rows[0]))
	out := make([]string, 3)
	for i := range out {
		var b strings.Builder
		for x := range rows[0] {
			b.WriteString([]string{" ", "▄", "▀", "█"}[int(rows[2*i][x]-'0')*2+int(rows[2*i+1][x]-'0')])
		}
		out[i] = b.String()
	}
	return out
}

// Big draws text in the pixel face, or in bold where there is no room for it.
func (d *Doc) Big(text string) {
	rows := Pixels(text)
	if len([]rune(rows[0])) > d.W || d.Rows < 24 {
		d.Line(Strong(text))
		return
	}
	for _, r := range rows {
		d.Line(Paint(FgStrong, r))
	}
}

// Title opens a page: its name, one line about it, and its tools.
func (d *Doc) Title(title string, sub any, tools ...any) {
	d.Big(title)
	if l := L(sub); len(l) > 0 {
		for i := range l {
			if l[i].FG == Inherit {
				l[i].FG = FgMuted
			}
		}
		d.Text(l)
	}
	if len(tools) > 0 {
		d.Flow(tools...)
	}
	d.Gap()
}

// Section starts a part of a page: ▌ NAME, with what can be done to it.
func (d *Doc) Section(title string, tools ...any) {
	d.Gap()
	d.Flow(append([]any{L(Paint(Accent, "▌ "), Strong(strings.ToUpper(title)))}, tools...)...)
}

// Meter is a bar w cells wide, filled to v (0 to 1); live runs an edge through
// the filled part while work goes on.
func (d *Doc) Meter(v float64, w int, live bool, c Color) Line {
	v = math.Max(0, math.Min(1, v))
	cells := v * float64(w)
	full := int(cells)
	part := strings.TrimSpace([]string{" ", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}[int((cells-float64(full))*8)])
	fill := []rune(strings.Repeat("█", full))
	if live && full > 3 && !d.pen.Still {
		at := d.Tick() % (full + 6)
		for i, r := range []rune("░▒▓") {
			if at-i >= 0 && at-i < full {
				fill[at-i] = r
			}
		}
	}
	return L(Paint(c, string(fill)+part), Paint(Border, strings.Repeat("░", max(0, w-full-Width(part)))))
}

// Spin is a turning dot, for work under way.
func (d *Doc) Spin() Span {
	return Paint(Accent, string([]rune("◐◓◑◒")[d.Tick()/2%4]))
}

// Busy is a spinner and what it waits for.
func (d *Doc) Busy(parts ...any) { d.Hang(d.Spin(), parts...) }

const base32 = "0123456789abcdfghijklmnpqrsvwxyz" // Nix's alphabet

// Realise shows lines being resolved from top to bottom, step rows behind the
// clock, the way Nix makes a store path out of a hash.
func Realise(lines []Line, step int) {
	for y, l := range lines {
		age := step - y/9
		if age >= 2 {
			continue
		}
		out := make(Line, len(l))
		for i, s := range l {
			s.Text = strings.Map(func(r rune) rune {
				switch {
				case r == ' ' || r >= 0x2500 && r < 0x25a0: // frames and blocks stay
					return r
				case age < 1:
					return '·'
				}
				return rune(base32[rand.IntN(32)])
			}, s.Text)
			out[i] = s
		}
		lines[y] = out
	}
}
