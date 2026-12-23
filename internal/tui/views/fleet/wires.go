package fleet

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// The four ways out of a cell; joints has the sign for every set of them.
const (
	up = 1 << iota
	right
	down
	left
)

var joints = []rune(" │─╰││╭├─╯─┴╮┤┬┼")

// cell is what the wires do in one cell of the sheet.
type cell struct {
	turn            int  // the ways out of the wires that turn here
	across, upwards bool // one passes without turning
	color           ui.Color
	lit             bool
	far             int // cells from where the wire starts
}

func (c cell) sign() rune {
	switch {
	case c.turn == 0 && c.upwards: // over the one that crosses it, which goes on behind
		return '│'
	case c.turn == 0 && c.across:
		return '─'
	}
	ways := c.turn
	if c.upwards {
		ways |= up | down
	}
	if c.across {
		ways |= left | right
	}
	return joints[ways]
}

// wire is an edge to draw: what it leads to colours its last stretch.
type wire struct {
	points []point
	color  ui.Color
	lit    bool
}

// draw is the wires on a sheet of w by h cells; dim is how those that are not
// lit look, tick moves a packet along those that are.
func draw(wires []wire, w, h int, dim bool, tick int) []ui.Line {
	sheet := make([]cell, w*h)
	for _, lit := range []bool{false, true} { // the lit ones over the others
		for _, wr := range wires {
			if wr.lit == lit {
				lay(sheet, w, h, wr)
			}
		}
	}
	lines := make([]ui.Line, h)
	var text strings.Builder
	for y := range h {
		var line ui.Line
		look := ui.Style{}
		flush := func() {
			if text.Len() > 0 {
				line = append(line, ui.Span{Text: text.String(), Style: look})
				text.Reset()
			}
		}
		for _, c := range sheet[y*w : (y+1)*w] {
			sign, now := c.sign(), ui.Style{FG: c.color}
			switch {
			case c.lit:
				now.FG = ui.Accent
				if at := (c.far - tick) & 15; at < 4 && c.turn == 0 { // a packet and its train
					sign, now = []rune("∙∙∙•")[at], ui.Style{FG: ui.AccentStrong, Bold: true}
				}
			case dim:
				now.FG = ui.Shade
			}
			if sign == ' ' {
				now = look
			}
			if now != look {
				flush()
				look = now
			}
			text.WriteRune(sign)
		}
		flush()
		lines[y] = line
	}
	return lines
}

func lay(sheet []cell, w, h int, wr wire) {
	at := func(p point) *cell {
		if p.x < 0 || p.y < 0 || p.x >= w || p.y >= h {
			return &cell{}
		}
		c := &sheet[p.y*w+p.x]
		if wr.lit && !c.lit {
			*c = cell{lit: true, far: 1 << 30}
		}
		return c
	}
	points := straight(wr.points)
	far := 0
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		dx, dy := sign(b.x-a.x), sign(b.y-a.y)
		color := ui.LineC
		if i == len(points)-1 && wr.color != ui.Inherit {
			color = wr.color
		}
		for p := a; ; p = (point{p.x + dx, p.y + dy}) {
			c := at(p)
			corner := p == a && i > 1 || p == b && i < len(points)-1
			switch {
			case corner && p == a:
				c.turn |= way(dx, dy)
			case corner:
				c.turn |= way(-dx, -dy)
			case dx != 0:
				c.across = true
			default:
				c.upwards = true
			}
			if !corner || c.color == ui.Inherit {
				if c.color == ui.Inherit || !c.upwards || dx == 0 {
					c.color = color
				}
			}
			c.far = min(c.far, far)
			if p == b {
				break
			}
			far++
		}
	}
}

// straight leaves out the points where a wire does not turn.
func straight(points []point) []point {
	out := points[:1:1]
	for i := 1; i < len(points); i++ {
		p := points[i]
		if p == out[len(out)-1] {
			continue
		}
		if n := len(out); n > 1 && (out[n-2].x == out[n-1].x && out[n-1].x == p.x || out[n-2].y == out[n-1].y && out[n-1].y == p.y) {
			out[n-1] = p
			continue
		}
		out = append(out, p)
	}
	return out
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}

func way(dx, dy int) int {
	switch {
	case dx > 0:
		return right
	case dx < 0:
		return left
	case dy > 0:
		return down
	}
	return up
}
