package fleet

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// sample is machines, files some share, features behind files or not, inputs and a home.
func sample(machines, features int) (nodes []logic.GNode, edges []logic.GEdge, sizes []box) {
	add := func(id, kind string, w, h int) {
		nodes = append(nodes, logic.GNode{ID: id, Kind: kind})
		sizes = append(sizes, box{w: w, h: h})
	}
	join := func(a, b string) { edges = append(edges, logic.GEdge{ID: a + "->" + b, Source: a, Target: b}) }
	for m := range machines {
		add(fmt.Sprint("m", m), "machine", 40, 7+m%3)
	}
	add("file", "file", 20, 3)
	for f := range features {
		add(fmt.Sprint("f", f), "feature", 12+f%7, 1+2*(f%2))
		if f%5 == 0 {
			join("file", fmt.Sprint("f", f))
		}
	}
	add("home", "home", 20, 3)
	add("nixpkgs", "input", 20, 4)
	for m := range machines {
		join("nixpkgs", fmt.Sprint("m", m))
		join(fmt.Sprint("m", m), "file")
		for f := range features {
			if (f*7+m*3)%4 < 2 && f%5 != 0 || f%5 == 0 && m == 0 { // one machine has them by itself too
				join(fmt.Sprint("m", m), fmt.Sprint("f", f))
			}
		}
	}
	return nodes, edges, sizes
}

func TestArrange(t *testing.T) {
	for _, down := range []bool{false, true} {
		nodes, edges, sizes := sample(5, 30)
		pic := arrange(nodes, edges, sizes, down)
		at := map[string]box{}
		inside := func(p point) string {
			for id, b := range at {
				if p.x >= b.x && p.x < b.x+b.w && p.y >= b.y && p.y < b.y+b.h {
					return id
				}
			}
			return ""
		}
		for i, b := range pic.boxes {
			if b.x < 0 || b.y < 0 || b.x+b.w > pic.w || b.y+b.h > pic.h {
				t.Errorf("down %v: %s is off the sheet: %+v", down, nodes[i].ID, b)
			}
			for id, o := range at {
				if b.x < o.x+o.w && o.x < b.x+b.w && b.y < o.y+o.h && o.y < b.y+b.h {
					t.Errorf("down %v: %s and %s overlap", down, nodes[i].ID, id)
				}
			}
			at[nodes[i].ID] = b
		}
		for i, e := range edges {
			points := pic.wires[i]
			for j := 1; j < len(points); j++ {
				a, b := points[j-1], points[j]
				if a.x != b.x && a.y != b.y {
					t.Fatalf("down %v: %s is not straight between %v and %v", down, e.ID, a, b)
				}
				for p := a; p != b; p = (point{p.x + sign(b.x-p.x), p.y + sign(b.y-p.y)}) {
					if id := inside(p); id != "" {
						t.Fatalf("down %v: %s runs through %s", down, e.ID, id)
					}
				}
			}
			first, last := points[0], points[len(points)-1]
			if down {
				first.y--
				last.y++
			} else {
				first.x--
				last.x++
			}
			if inside(first) != e.Source || inside(last) != e.Target {
				t.Errorf("down %v: %s goes from %q to %q", down, e.ID, inside(first), inside(last))
			}
		}
	}
}

func TestWires(t *testing.T) {
	picture := func(wires ...wire) string {
		var rows []string
		for _, l := range draw(wires, 9, 5, false, 5) {
			rows = append(rows, strings.TrimRight(l.String(), " "))
		}
		return strings.Join(rows, "\n")
	}
	down := wire{points: []point{{4, 0}, {4, 4}}}
	over := wire{points: []point{{0, 2}, {8, 2}}}
	// Wires that only cross do not look joined.
	if got, want := picture(down, over), "    │\n    │\n────│────\n    │\n    │"; got != want {
		t.Errorf("crossing:\n%s", got)
	}
	a := wire{points: []point{{0, 2}, {4, 2}, {4, 0}, {8, 0}}}
	b := wire{points: []point{{0, 2}, {4, 2}, {4, 4}, {8, 4}}}
	c := wire{points: []point{{0, 2}, {4, 2}, {4, 2}, {8, 2}}}
	if got, want := picture(a, b), "    ╭────\n    │\n────┤\n    │\n    ╰────"; got != want {
		t.Errorf("a fork:\n%s", got)
	}
	if got, want := picture(a, b, c), "    ╭────\n    │\n────┼────\n    │\n    ╰────"; got != want {
		t.Errorf("three ways:\n%s", got)
	}
	// A lit wire is drawn over the others, with its packet.
	a.lit = true
	line := draw([]wire{b, a}, 9, 5, true, 5)[2]
	if got := line.String(); !strings.HasPrefix(got, "──") || line[0].FG != ui.Accent && line[0].FG != ui.AccentStrong {
		t.Errorf("lit: %q %+v", got, line)
	}
}

func BenchmarkGraph(b *testing.B) {
	nodes, edges, sizes := sample(8, 400)
	for range b.N {
		pic := arrange(nodes, edges, sizes, false)
		wires := make([]wire, len(edges))
		for i := range edges {
			wires[i].points = pic.wires[i]
		}
		draw(wires, pic.w, pic.h, false, 0)
	}
}
