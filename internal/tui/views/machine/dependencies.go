package machine

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// dependencies is what the machine has installed, as it reported it: a tree from its system, nix-tree style.
type dependencies struct {
	*page
	deps     app.Res[core.MachineDeps]
	usedBy   [][]int
	uses     map[int][]int // by entry, sorted: worked out once
	filter   *ui.Input
	query    string // the route's ?q= last followed
	selected int
	// open are the open branches, by the chain of entries from the system that reaches
	// them: an entry used in many places opens in each on its own.
	open   map[string]bool
	reveal string // the branch to scroll to
}

func newDependencies(v *page) *dependencies {
	return &dependencies{page: v, filter: &ui.Input{}, selected: -1}
}

func (v *dependencies) load() (core.MachineDeps, error) {
	d, err := v.API.MachineDependencies(v.name)
	if err != nil || d.State != "ready" {
		return d, err
	}
	v.usedBy, v.uses = logic.UsedBy(d), map[int][]int{}
	v.open = map[string]bool{strconv.Itoa(d.Root): true}
	if v.selected < 0 || v.selected >= len(d.Nodes) {
		v.selected = d.Root
	}
	if first := logic.FindNodes(d, v.query, 1); len(first) > 0 {
		v.selected = first[0]
	}
	v.pick(d, v.selected)
	return d, nil
}

// pick selects an entry and opens the tree along a shortest chain from the system to it.
func (v *dependencies) pick(d core.MachineDeps, i int) {
	v.selected = i
	key := ""
	for _, n := range logic.Why(d, i) {
		if key != "" {
			v.open[key] = true
			key += "/"
		}
		key += strconv.Itoa(n)
	}
	v.reveal = key
}

func (v *dependencies) children(d core.MachineDeps, i int) []int {
	c, ok := v.uses[i]
	if !ok {
		c = logic.Children(d, i)
		v.uses[i] = c
	}
	return c
}

func (v *dependencies) Draw(d *ui.Doc) {
	h := v.host()
	r := &v.deps
	if q := v.Route.Query.Get("q"); q != v.query { // the fleet's table comes here with the name of a package
		if v.query = q; q != "" {
			v.filter.Set(q)
			if first := logic.FindNodes(r.Val, q, 1); len(first) > 0 {
				v.pick(r.Val, first[0])
			}
		}
	}
	if api.Is(r.Err, http.StatusUnauthorized) && !v.NeedLogin && !r.Loading { // logged in again
		r.Again()
	}
	r.Load(v.App, "deps", v.load)
	again := func(label string) *ui.Ctl { return ui.Button(label, r.Again).Name("again").Off(r.Loading) }
	switch {
	case r.Err != nil:
		d.Note(ui.Err, "Cannot load what "+h.Name+" has installed: "+r.Err.Error())
		d.Flow(again("Try again"))
	case !r.Ready:
		d.Busy(ui.Muted("Loading what " + h.Name + " has installed…"))
	case r.Val.State != "ready":
		d.Frame(ui.Frame{}, func(d *ui.Doc) {
			d.Text(ui.Strong("No dependency tree for " + h.Name))
			d.Text(logic.StateMessage(r.Val.State, r.Val.Message, h.Name))
			if r.Val.State == "error" && r.Val.Message != "" {
				d.Gap()
				d.Pre(r.Val.Message, ui.Fg)
			}
			d.Gap()
			var setup *ui.Ctl
			if r.Val.State == "none" || r.Val.State == "shared" {
				setup = ui.Button("Deployments", func() { v.Open("deployments") })
			}
			d.Flow(setup, again("Check again"))
		})
	default:
		v.closure(d, r.Val, again("Refresh"))
	}
}

func (v *dependencies) closure(d *ui.Doc, m core.MachineDeps, refresh *ui.Ctl) {
	about := " · " + logic.Plural(len(m.Nodes), "store path") + " · " + logic.Bytes(m.Size)
	if !m.At.IsZero() {
		about += " · reported " + logic.Ago(m.At, v.Now())
	}
	d.Text(ui.Code(logic.Label(m.Nodes[m.Root])), ui.Muted(about))
	d.Flow(ui.Paint(ui.Accent, "λ ›"), ui.Field{In: v.filter, Name: "find", W: min(40, d.W-4), Search: true, Hint: "Find a package", Explain: "Find a package on " + v.name}.Ctl(), refresh)
	if m.Current != "" && m.Current != m.System {
		d.Note(ui.Info, v.name+" now runs another system; its tree arrives with its next report.")
	}
	d.Gap()
	if want := v.filter.Trim(); want != "" {
		hits := logic.FindNodes(m, want)
		if len(hits) == 0 {
			d.Text(ui.Muted("Nothing on " + v.name + " is called “" + want + "”."))
		} else {
			v.entries(d, m, "hits", 8, hits)
		}
		d.Gap()
	}
	const beside = 82 // the tree and what is picked in it, side by side
	rows := max(10, d.Left(1)-1)
	if d.W < beside {
		rows = max(8, rows/2)
	}
	d.Columns(beside,
		ui.Col{Share: 1, Draw: func(d *ui.Doc) {
			n := v.count(m, strconv.Itoa(m.Root), m.Root, rows)
			d.Scroll("tree", n, false, func(d *ui.Doc) { v.branch(d, m, strconv.Itoa(m.Root), m.Root, 0) })
		}},
		ui.Col{Share: 1, Draw: func(d *ui.Doc) {
			if v.selected >= 0 && v.selected < len(m.Nodes) {
				d.In("detail", func() { v.detail(d, m, v.selected) })
			}
		}})
}

// count is how many rows of the tree are open, most at most.
func (v *dependencies) count(m core.MachineDeps, key string, i, most int) int {
	n := 1
	if v.open[key] {
		for _, c := range v.children(m, i) {
			if n >= most {
				return most
			}
			n += v.count(m, key+"/"+strconv.Itoa(c), c, most-n)
		}
	}
	return n
}

func (v *dependencies) branch(d *ui.Doc, m core.MachineDeps, key string, i, depth int) {
	n := m.Nodes[i]
	open := v.open[key]
	twist := ui.Faint("·")
	if len(n.Refs) > 0 {
		twist = app.Chevron(!open)
	}
	text := ui.L(strings.Repeat("  ", min(depth, 12)), twist, " ", ui.Code(n.Name))
	if n.Version != "" {
		text = append(text, ui.Muted(" "+n.Version))
	}
	if n.Output != "" {
		text = append(text, ui.Faint(" "+n.Output))
	}
	if v.reveal == key {
		d.Reveal()
		v.reveal = ""
	}
	fold := func() { v.open[key] = !open }
	row := ui.Row{Key: key, Text: text, Selected: i == v.selected, Items: []any{ui.Muted(logic.Bytes(n.NarSize))}, Hint: "Enter shows why it is here"}
	row.Do = func() {
		if i == v.selected && len(n.Refs) > 0 {
			fold()
		}
		v.selected = i
	}
	if len(n.Refs) > 0 {
		row.Hint += ", and again opens or closes it; so do ← and →"
		if open {
			row.Keys = map[string]func(){"left": fold}
		} else {
			row.Keys = map[string]func(){"right": fold}
		}
	}
	d.Row(row)
	if open {
		for _, c := range v.children(m, i) {
			v.branch(d, m, key+"/"+strconv.Itoa(c), c, depth+1)
		}
	}
}

const neighbours = 200 // glibc is used by most of a system: a long list shows its start

// entries is a list of entries, each a link to itself.
func (v *dependencies) entries(d *ui.Doc, m core.MachineDeps, name string, rows int, list []int) {
	if len(list) == 0 {
		d.Text(ui.Muted("nothing"))
		return
	}
	d.Scroll(name, min(rows, len(list)), false, func(d *ui.Doc) {
		for _, c := range list[:min(neighbours, len(list))] {
			d.Row(ui.Row{Key: strconv.Itoa(c), Text: ui.L(ui.Paint(ui.Accent, logic.Label(m.Nodes[c]))), Selected: c == v.selected, Do: func() { v.pick(m, c) }})
		}
		if more := len(list) - neighbours; more > 0 {
			d.Line(ui.Muted("and " + strconv.Itoa(more) + " more"))
		}
	})
}

func (v *dependencies) detail(d *ui.Doc, m core.MachineDeps, i int) {
	n := m.Nodes[i]
	d.Frame(ui.Frame{Title: n.Name}, func(d *ui.Doc) {
		version := n.Version
		if version == "" {
			version = "none"
		}
		if n.Output != "" {
			version += " · " + n.Output
		}
		labelled(d, "Version", 10, func(d *ui.Doc) { d.Text(version) })
		labelled(d, "Size", 10, func(d *ui.Doc) { d.Text(logic.Bytes(n.NarSize)) })
		labelled(d, "Store path", 10, func(d *ui.Doc) { d.Text(n.Path) })
		d.Gap()
		d.Line(ui.Strong("Why it is here"))
		var chain []any
		for k, c := range logic.Why(m, i) {
			if k > 0 {
				chain = append(chain, ui.Muted("›"))
			}
			chain = append(chain, ui.Link(logic.Label(m.Nodes[c]), func() { v.pick(m, c) }).Name("why:"+strconv.Itoa(c)))
		}
		d.Flow(chain...)
		uses, usedBy := v.children(m, i), v.usedBy[i]
		d.Gap()
		d.Line(ui.Strong("Uses "), ui.Muted(strconv.Itoa(len(n.Refs))))
		v.entries(d, m, "uses", 10, uses)
		d.Gap()
		d.Line(ui.Strong("Used by "), ui.Muted(strconv.Itoa(len(usedBy))))
		v.entries(d, m, "used-by", 10, usedBy)
	})
}
