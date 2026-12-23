package fleet

import (
	"cmp"
	"math"
	"slices"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
)

// The graph is laid out in layers, machines first and what they are made of
// after them, along one direction: to the right, or down. "along" is that
// direction and "across" the other one, so both work the same way.

// box is a node's place on the sheet, in cells.
type box struct{ x, y, w, h int }

type point struct{ x, y int }

// picture is a laid out graph. A wire's points turn only at right angles.
type picture struct {
	boxes []box     // by node
	wires [][]point // by edge
	w, h  int
}

// slot is a node's place in its layer, or that of a wire on its way past it (node -1).
type slot struct {
	node          int
	layer         int
	long, wide    int // its size along and across
	at            int // where it starts across
	from, to      []int
	port          int // where its wires leave across
	track, column int
}

func (s *slot) centre() int { return s.at + s.wide/2 }

// arrange lays out nodes of the sizes given (w, h; x and y are not read).
func arrange(nodes []logic.GNode, edges []logic.GEdge, sizes []box, down bool) picture {
	id := map[string]int{}
	slots := make([]*slot, len(nodes))
	for i, n := range nodes {
		id[n.ID] = i
		slots[i] = &slot{node: i, long: sizes[i].w, wide: sizes[i].h}
		if down {
			slots[i].long, slots[i].wide = sizes[i].h, sizes[i].w
		}
	}
	last := 0
	for changed := true; changed; { // the longest way from a machine or input; the graph has no cycles
		changed = false
		for _, e := range edges {
			if a, b := slots[id[e.Source]], slots[id[e.Target]]; b.layer <= a.layer {
				b.layer, changed = a.layer+1, true
				last = max(last, b.layer)
			}
		}
	}
	for i, n := range nodes {
		if n.Kind == "home" { // no machine has it: it ends the drawing
			slots[i].layer = max(1, last)
			last = max(1, last)
		}
	}

	// A wire that passes a layer gets a slot of its own there, shared by all of its source's.
	paths := make([][]int, len(edges))
	pass := map[[2]int]int{}
	link := func(a, b int) {
		if !slices.Contains(slots[a].to, b) {
			slots[a].to, slots[b].from = append(slots[a].to, b), append(slots[b].from, a)
		}
	}
	for i, e := range edges {
		a, b := id[e.Source], id[e.Target]
		path := []int{a}
		for l := slots[a].layer + 1; l < slots[b].layer; l++ {
			k, ok := pass[[2]int{a, l}]
			if !ok {
				k = len(slots)
				slots = append(slots, &slot{node: -1, layer: l, wide: 1})
				pass[[2]int{a, l}] = k
			}
			link(path[len(path)-1], k)
			path = append(path, k)
		}
		link(path[len(path)-1], b)
		paths[i] = append(path, b)
	}

	layers := make([][]*slot, last+1)
	for _, s := range slots {
		layers[s.layer] = append(layers[s.layer], s)
	}
	order(layers, slots)
	gap := 1
	if down {
		gap = 2
	}
	place(layers, slots, gap)

	// Every source has its own track between two layers, where its wires turn.
	step := 2
	if down {
		step = 1
	}
	starts := make([]int, len(layers))
	along := 0
	for l, layer := range layers {
		starts[l] = along
		size := 0
		for _, s := range layer {
			size = max(size, s.long)
		}
		along += size
		if n := tracks(layer, slots); n > 0 {
			for _, s := range layer {
				s.column = along + 1 + s.track*step
			}
			along += (n-1)*step + 3
		}
	}

	pic := picture{boxes: make([]box, len(nodes)), wires: make([][]point, len(edges)), w: along}
	for _, s := range slots {
		pic.h = max(pic.h, s.at+s.wide)
	}
	turn := func(along, across int) point {
		if down {
			return point{across, along}
		}
		return point{along, across}
	}
	for i := range nodes {
		s := slots[i]
		p := turn(starts[s.layer], s.at)
		pic.boxes[i] = box{p.x, p.y, sizes[i].w, sizes[i].h}
	}
	for i, path := range paths {
		s := slots[path[0]]
		wire := []point{turn(starts[s.layer]+s.long, s.port)}
		for _, k := range path[1:] {
			t := slots[k]
			wire = append(wire, turn(s.column, s.port), turn(s.column, t.centre()))
			s = t
		}
		pic.wires[i] = append(wire, turn(starts[s.layer]-1, s.centre()))
	}
	if down {
		pic.w, pic.h = pic.h, pic.w
	}
	return pic
}

// order sorts every layer by where the wires into it come from; what has none
// stays at the end, in the order of the model.
func order(layers [][]*slot, slots []*slot) {
	rank := map[*slot]float64{}
	for l, layer := range layers {
		if l > 0 {
			key := map[*slot]float64{}
			for _, s := range layer {
				key[s] = float64(len(slots))
				if n := len(s.from); n > 0 {
					sum := 0.0
					for _, f := range s.from {
						sum += rank[slots[f]]
					}
					key[s] = sum / float64(n)
				}
			}
			slices.SortStableFunc(layer, func(a, b *slot) int { return cmp.Compare(key[a], key[b]) })
		}
		for i, s := range layer {
			rank[s] = float64(i)
		}
	}
}

// place moves everything as close as it can get to the middle of what it is
// joined to, in its order and without overlaps.
func place(layers [][]*slot, slots []*slot, gap int) {
	for _, layer := range layers {
		at := 0
		for _, s := range layer {
			s.at = at
			at += s.wide + gap
		}
	}
	settle := func(layer []*slot, joined func(*slot) []int) {
		// Neighbours that would overlap form a block, which goes where they want to be on average.
		type block struct {
			sum  float64 // of where each wants the block to start
			n    int
			long int
			of   []*slot
		}
		var blocks []block
		at := func(b block) float64 { return b.sum / float64(b.n) }
		for _, s := range layer {
			want := float64(s.at)
			if js := joined(s); len(js) > 0 {
				want = 0
				for _, j := range js {
					want += float64(slots[j].centre())
				}
				want = want/float64(len(js)) - float64(s.wide/2)
			}
			b := block{want, 1, s.wide + gap, []*slot{s}}
			for len(blocks) > 0 {
				p := blocks[len(blocks)-1]
				if at(p)+float64(p.long) <= at(b) {
					break
				}
				b = block{p.sum + b.sum - float64(b.n*p.long), p.n + b.n, p.long + b.long, append(p.of, b.of...)}
				blocks = blocks[:len(blocks)-1]
			}
			blocks = append(blocks, b)
		}
		end := -1 << 30
		for _, b := range blocks {
			x := max(end, int(math.Floor(at(b))))
			for _, s := range b.of {
				s.at = x
				x += s.wide + gap
			}
			end = x
		}
	}
	from, to := func(s *slot) []int { return s.from }, func(s *slot) []int { return s.to }
	for range 3 {
		for l := 1; l < len(layers); l++ {
			settle(layers[l], from)
		}
		for l := len(layers) - 2; l >= 0; l-- {
			settle(layers[l], to)
		}
	}
	top := 1 << 30
	for _, s := range slots {
		top = min(top, s.at)
	}
	for _, s := range slots {
		s.at -= top
	}
}

// tracks picks where the wires of a layer leave their nodes and in which track
// each turns, and returns how many tracks there are.
func tracks(layer []*slot, slots []*slot) int {
	var out []*slot
	fed := map[int]bool{} // rows across with a wire into a node of the next layer
	for _, s := range layer {
		if len(s.to) > 0 {
			out = append(out, s)
		}
		for _, t := range s.to {
			fed[slots[t].centre()] = true
		}
	}
	for _, s := range out {
		s.port = s.centre()
		mine := map[int]bool{}
		for _, t := range s.to {
			mine[slots[t].centre()] = true
		}
		// Straight into one of its own, or else where no other wire runs: two in one row would read as joined.
		best := 1 << 30
		for p := s.at + min(1, s.wide-1); p < s.at+max(1, s.wide-1); p++ {
			off := max(p-s.centre(), s.centre()-p)
			if !mine[p] {
				off += 100
				if fed[p] {
					off += 1000
				}
			}
			if off < best {
				best, s.port = off, p
			}
		}
	}
	number := func(s []*slot) int {
		for i := range s {
			s[i].track = i
		}
		return crossings(s, slots)
	}
	up := number(out)
	slices.Reverse(out)
	if number(out) >= up {
		slices.Reverse(out)
		number(out)
	}
	return len(out)
}

// crossings counts the wires that cross between a layer and the next.
func crossings(out []*slot, slots []*slot) int {
	n := 0
	for _, s := range out {
		low, high := s.port, s.port
		for _, t := range s.to {
			low, high = min(low, slots[t].centre()), max(high, slots[t].centre())
		}
		done := map[int]bool{}
		for _, o := range out {
			if o == s {
				continue
			}
			if o.track > s.track && o.port > low && o.port < high {
				n++
			}
			for _, t := range o.to {
				if c := slots[t].centre(); o.track < s.track && c > low && c < high && !done[t] && !slices.Contains(s.to, t) {
					done[t] = true
					n++
				}
			}
		}
	}
	return n
}
