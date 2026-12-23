// Package fleet is the graph of the machines and what they are made of.
package fleet

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// choices are kept from one time to the next.
type choices struct {
	Layers logic.Layers `json:"layers"`
	Down   bool         `json:"down"`
}

type fleet struct {
	*app.App
	choices
	zoom     int // -1: one row for each node, 1: framed, 0: whichever fits
	selected string
	expanded []string // machines whose packages are nodes of their own
	find     ui.Input
	busy     string // what the inspector is changing

	// The last layout, which holds as long as nothing it is made from changes.
	model *core.Model
	key   string
	graph logic.Graph
	sizes []box
	pic   picture
}

// Fleet is the page.
func Fleet(a *app.App) app.View {
	v := &fleet{App: a, choices: choices{Layers: logic.DefaultLayers}}
	a.Pref("graph", &v.choices)
	a.Later(func() { v.Focus("graph", "") })
	return v
}

func (v *fleet) keep() { v.SetPref("graph", v.choices) }

func (v *fleet) Draw(d *ui.Doc) {
	v.Gate(d, func() {
		if v.lookup(v.selected) == nil { // its layer was turned off, or the machine is gone
			v.selected = ""
		}
		wide := d.W >= 104
		if v.selected != "" && !wide {
			v.inspector(d)
			return
		}
		v.tools(d)
		if v.find.Trim() != "" {
			v.results(d)
			return
		}
		if v.selected == "" {
			v.canvas(d)
			return
		}
		d.Columns(0, ui.Col{Share: 1, Draw: v.canvas}, ui.Col{W: 51, Draw: v.inspector})
	})
}

// ---- the tools above the graph ----

type layer struct {
	label, hint string
	on          *bool
}

func (v *fleet) layerList() []layer {
	l := &v.Layers
	return []layer{
		{"Services & programs", "Services, programs, virtualisation and hardware. Shared ones are nodes; the rest sit in their machine", &l.Features},
		{"Files", "Repository files shared by several machines", &l.Files},
		{"Packages", "Installed packages, grouped per machine", &l.Packages},
		{"Users", "Users and their home-manager configuration", &l.Users},
		{"Inputs", "Flake inputs feeding every machine", &l.Inputs},
	}
}

func (v *fleet) tools(d *ui.Doc) {
	first := func() {
		if hits := logic.SearchModel(v.Model, v.find.Text()); len(hits) > 0 {
			v.jump(hits[0])
		}
	}
	wide := d.W >= 104
	items := []any{ui.Paint(ui.Accent, "λ ›"), ui.Field{In: &v.find, Name: "find", W: 24, Hint: "Search the fleet…", Search: true, Enter: first, Explain: "Find anything in the fleet",
		Keys: map[string]func(){"esc": func() { v.find.Set(""); v.Focus("graph", v.selected) }}}.Ctl()}
	for _, l := range v.layerList() {
		if !wide {
			l.label, _, _ = strings.Cut(l.label, " & ")
		}
		items = append(items, ui.Check(l.label, *l.on, func() { *l.on = !*l.on; v.keep() }).Hint(l.hint))
	}
	d.Flow(items...)

	turn, to := "Top to bottom", "Lay out top to bottom"
	if v.Down {
		turn, to = "Left to right", "Lay out left to right"
	}
	framed := v.framed()
	tools := []any{
		ui.Button(turn, func() { v.Down = !v.Down; v.keep() }).Name("turn").Hint(to),
		ui.Button("+", func() { v.zoom = 1 }).Off(framed).Hint("Zoom in: a frame around every node"),
		ui.Button("−", func() { v.zoom = -1 }).Off(!framed).Hint("Zoom out: one row for each node"),
		ui.Button("Fit", func() { v.zoom = 0; v.Focus("graph", "") }).Hint("Fit the fleet in view"),
		v.health(),
	}
	if !wide {
		d.Flow(tools...)
		d.Gap()
		return
	}
	if v.Layers.Features {
		var legend ui.Line
		for _, g := range logic.GroupOrder {
			legend = append(legend, ui.L(ui.Paint(app.GroupColor(g), "● "), ui.Muted(logic.GroupLabel[g]+"  "))...)
		}
		tools = append(tools, legend)
	}
	d.Flow(append(tools, ui.Muted(stats(v.Model)))...)
	d.Gap()
}

// health is the findings in a few words; it opens Health.
func (v *fleet) health() any {
	if !v.InsightsReady {
		return nil
	}
	var parts []ui.Line
	for _, s := range []struct {
		severity, word string
		tone           ui.Tone
	}{{"error", "error", ui.Err}, {"warning", "warning", ui.Warn}, {"info", "suggestion", ui.Info}} {
		n := 0
		for _, i := range v.Insights {
			if i.Severity == s.severity {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, app.Badge(s.tone, logic.Plural(n, s.word)))
		}
	}
	if len(parts) == 0 {
		parts = append(parts, app.Badge(ui.OK, "Healthy"))
	}
	return ui.LinkOn(ui.Join(" · ", parts...), func() { v.Open("health") }).Name("health").Hint("Open Health: findings and one-click fixes")
}

func stats(m *core.Model) string {
	editable, features, packages := 0, map[string]bool{}, map[string]bool{}
	for _, h := range m.Hosts {
		if h.Error != "" {
			continue
		}
		if h.ManagedFile != nil {
			editable++
		}
		for _, f := range h.Features {
			features[logic.FeatureKey(f.Group, f.Name)] = true
		}
		for _, p := range h.Packages {
			packages[p.Name] = true
		}
	}
	return fmt.Sprintf("%s · %d editable here · %s · %s", logic.Plural(len(m.Hosts), "machine"), editable, logic.Plural(len(features), "feature"), logic.Plural(len(packages), "package"))
}

func (v *fleet) results(d *ui.Doc) {
	hits := logic.SearchModel(v.Model, v.find.Text())
	d.Frame(ui.Frame{Kind: ui.Square}, func(d *ui.Doc) {
		for _, h := range hits {
			d.Row(ui.Row{Key: h.Kind + ":" + h.Select + ":" + h.Label, Text: ui.L(ui.Strong(h.Label), "  ", ui.Muted(h.Sub)), Items: []any{ui.Faint(h.Kind)}, Do: func() { v.jump(h) }})
		}
		if len(hits) == 0 {
			d.Text(ui.Muted("Nothing in the fleet matches."))
		}
	})
}

// jump shows a search result, drawing the layer it is in first.
func (v *fleet) jump(h logic.Hit) {
	v.find.Set("")
	for _, l := range []struct {
		name string
		on   *bool
	}{{"features", &v.Layers.Features}, {"files", &v.Layers.Files}, {"packages", &v.Layers.Packages}, {"users", &v.Layers.Users}, {"inputs", &v.Layers.Inputs}} {
		if l.name == h.Layer && !*l.on {
			*l.on = true
			v.keep()
		}
	}
	if len(h.Expand) > 0 && !slices.ContainsFunc(h.Expand, func(host string) bool { return slices.Contains(v.expanded, host) }) {
		v.expand(h.Expand[0])
	}
	v.selected = h.Select
	v.Focus("graph", h.At)
}

func (v *fleet) expand(host string) {
	if i := slices.Index(v.expanded, host); i >= 0 {
		v.expanded = slices.Delete(v.expanded, i, i+1)
	} else {
		v.expanded = append(v.expanded, host)
	}
}

// ---- the graph ----

// lookup is a drawn node, or a feature shown as a chip in its machine.
func (v *fleet) lookup(id string) *logic.GNode {
	if id == "" {
		return nil
	}
	v.build()
	for i := range v.graph.Nodes {
		if v.graph.Nodes[i].ID == id {
			return &v.graph.Nodes[i]
		}
	}
	if n, ok := v.graph.Solo[id]; ok {
		return &n
	}
	return nil
}

func (v *fleet) build() {
	key := fmt.Sprint(v.Layers, v.expanded)
	if v.model == v.Model && v.key == key {
		return
	}
	v.model, v.key = v.Model, key
	v.graph = logic.BuildGraph(v.Model, v.Layers, v.expanded...)
	v.sizes = nil
}

// framed says whether nodes have frames: as asked for, or else when the graph
// is not much taller than a screen with them.
func (v *fleet) framed() bool {
	if v.zoom != 0 {
		return v.zoom > 0
	}
	v.build()
	most := 0
	count := map[string]int{}
	for _, n := range v.graph.Nodes {
		count[n.Kind]++
		most = max(most, count[n.Kind])
	}
	return most <= 12
}

func (v *fleet) canvas(d *ui.Doc) {
	v.build()
	framed := v.framed()
	rows := make([][]ui.Line, len(v.graph.Nodes))
	sizes := make([]box, len(rows))
	widest := map[string]int{}
	for i, n := range v.graph.Nodes {
		rows[i] = v.inside(n)
		for _, l := range rows[i] {
			sizes[i].w = max(sizes[i].w, l.Width())
		}
		if n.Kind == "machine" {
			sizes[i].w = 36
		}
		widest[n.Kind] = max(widest[n.Kind], sizes[i].w)
	}
	for i, n := range v.graph.Nodes {
		if !v.Down { // one under the other: all as wide as the widest
			sizes[i].w = widest[n.Kind]
		}
		sizes[i].h = len(rows[i])
		if n.Kind == "machine" || framed {
			sizes[i].w += 4
			sizes[i].h += 2
		} else {
			sizes[i].w += 2
		}
	}
	if !slices.Equal(sizes, v.sizes) || v.pic.boxes == nil {
		v.sizes, v.pic = sizes, arrange(v.graph.Nodes, v.graph.Edges, sizes, v.Down)
	}

	h := d.Left(12)
	x0, y0 := max(0, (d.W-2-v.pic.w)/2), max(0, (h-v.pic.h)/2) // a small graph sits in the middle
	d.Pan("graph", h, x0+v.pic.w, func(d *ui.Doc) {
		nodes, edges := v.lit(d)
		wires := make([]wire, len(v.graph.Edges))
		for i, e := range v.graph.Edges {
			w := wire{points: make([]point, len(v.pic.wires[i])), lit: edges[e.ID]}
			for j, p := range v.pic.wires[i] {
				w.points[j] = point{p.x + x0, p.y + y0}
			}
			if e.Group != "" {
				w.color = app.GroupColor(e.Group)
			}
			wires[i] = w
		}
		tick := 0
		if len(edges) > 0 {
			tick = d.Tick()
		}
		d.Lines(draw(wires, x0+v.pic.w, y0+v.pic.h, nodes != nil, tick))
		for i, n := range v.graph.Nodes {
			b := v.pic.boxes[i]
			look := d.Focused(n.ID)
			d.Place(n.ID, x0+b.x, y0+b.y, b.w, v.box(n, rows[i], b.w, framed, look, nodes != nil && !nodes[n.ID]), v.does(n))
		}
	})
}

// lit is what the focused node, or else the selected one, is joined to; nil
// when there is none.
func (v *fleet) lit(d *ui.Doc) (nodes, edges map[string]bool) {
	id := v.selected
	for _, n := range v.graph.Nodes {
		if d.Focused(n.ID) {
			id = n.ID
		}
	}
	if id == "" {
		return nil, nil
	}
	if chip, ok := v.graph.Solo[id]; ok { // it lights its machine
		id = "m:" + chip.Hosts[0].Host
	}
	return logic.Related(v.graph.Edges, id)
}

func (v *fleet) does(n logic.GNode) ui.Hit {
	h := ui.Hit{Hint: "Enter shows its details", Do: func() { v.choose(n.ID) }}
	switch n.Kind {
	case "machine":
		if v.selected == n.ID {
			h.Hint = "Enter opens the machine page"
			h.Do = func() { v.Open(app.MachineLink(n.Label)) }
		}
	case "pkgs":
		h.Hint = "Enter shows its details, Space each package"
		h.Keys = map[string]func(){"space": func() { v.expand(n.Of) }}
	}
	return h
}

// choose opens the details of a node and goes into them.
func (v *fleet) choose(id string) {
	v.selected = id
	v.Focus("inspector", "")
}

var featureIcon = map[string]string{"services": "≋", "programs": "›_", "virtualisation": "□", "hardware": "▦"}

// inside is what a node says, without its frame.
func (v *fleet) inside(n logic.GNode) []ui.Line {
	icon := map[string]string{"file": "▤", "package": "◫", "pkgs": "◫", "user": "♟", "home": "♟", "input": "↧"}[n.Kind]
	color := ui.FgMuted
	sub, count := "", len(n.Hosts)
	switch n.Kind {
	case "machine":
		return v.machine(n)
	case "feature":
		icon, color = featureIcon[n.Group], app.GroupColor(n.Group)
	case "pkgs":
		sub = n.Preview
	case "user":
		sub, count = logic.Plural(len(n.Hosts), "machine"), 0
		for _, h := range n.Hosts {
			if hm := h.User.Home; hm != nil {
				sub = "home-manager · " + logic.Plural(len(hm.Programs), "program")
				break
			}
		}
	case "home":
		sub = "home config · " + logic.Plural(len(n.Home.Packages), "package")
		if n.Home.Error != "" {
			sub, color = "does not evaluate", ui.Red
		}
	case "input":
		sub = logic.ShortRev(n.Input.Rev) + " · " + logic.Ago(time.Unix(n.Input.LastModified, 0), v.Now())
	}
	line := ui.L(ui.Paint(color, icon+" "), ui.Strong(n.Label))
	if count > 1 {
		line = append(line, ui.Muted(fmt.Sprint("  ", count)))
	}
	if sub == "" {
		return []ui.Line{line}
	}
	if v.framed() {
		return []ui.Line{line, ui.L(ui.Muted("  " + sub))}
	}
	return []ui.Line{append(line, ui.Muted("  "+sub))}
}

func (v *fleet) machine(n logic.GNode) []ui.Line {
	h := *n.Host
	const w = 36
	if h.Error != "" {
		return []ui.Line{ui.L(ui.Paint(ui.Red, logic.FirstLine(h.Error))).Cut(w), app.Badge(ui.Err, "Does not evaluate")}
	}
	pending := v.IsPending(h.Name) && v.Computing
	dot := ui.OK.Mark()
	state := ui.L(ui.Paint(ui.Green, "✎ Editable here"))
	switch {
	case pending:
		dot, state = ui.Paint(ui.Accent, "◐"), ui.L(ui.Paint(ui.Accent, "◐ Re-evaluating"))
	case h.ManagedFile == nil:
		state = ui.L(ui.Paint(ui.Purple, "λ Code only"))
	}
	name := "NixOS " + h.Release
	if h.HostName != "" && h.HostName != h.Name {
		name += " · " + h.HostName
	}
	if m := v.Deployment(h.Name); m != nil {
		tone, text := app.ToneOf(logic.StateTone[m.State]), strings.ToLower(logic.StateLabel(*m))
		switch {
		case m.Silent && m.State != "failed":
			tone, text = ui.Off, "silent"
		case m.State == "current":
			text = "deployed"
		}
		if m.Silent || m.State == "current" || m.State == "behind" || m.State == "failed" {
			state = ui.L(state, "  ", app.Badge(tone, text))
		}
	}
	rows := []ui.Line{
		ui.L(dot, " ", name).Cut(w),
		ui.L(ui.Muted(fmt.Sprintf("◫ %d   ≋ %d   ♟ %d", len(h.Packages), len(h.Features), len(h.Users)))),
		state.Cut(w),
	}
	if len(n.Chips) == 0 {
		return rows
	}
	// What only this machine runs, in two rows: shared features are nodes of their own.
	rows = append(rows, ui.L(ui.Paint(ui.Border, strings.Repeat("┄", w))))
	var line ui.Line
	for i, f := range n.Chips {
		more := fmt.Sprintf("+%d", len(n.Chips)-i)
		room := w - line.Width() - 2
		if len(rows) == 5 && i < len(n.Chips)-1 {
			room -= len(more) + 2 // for how many are left
		}
		if len(line) > 0 && ui.Width(f.Name) > room {
			if len(rows) == 5 {
				line = append(line, ui.Muted("  "+more))
				break
			}
			rows, line = append(rows, line), nil
		}
		if len(line) > 0 {
			line = append(line, ui.Span{Text: "  "})
		}
		style := ui.Paint(app.GroupColor(f.Group), f.Name)
		style.Underline = v.selected == "f:"+logic.FeatureKey(f.Group, f.Name)
		line = append(line, style)
	}
	return append(rows, line.Cut(w))
}

// box is a node as it is drawn: in a frame, or one row without.
func (v *fleet) box(n logic.GNode, rows []ui.Line, w int, framed, focus, dim bool) []ui.Line {
	f := ui.Frame{Kind: ui.Square}
	if n.Kind == "machine" {
		framed = true
		f = ui.Frame{Title: n.Label}
		if n.Host.System != "" {
			f.Tag = logic.Arch(n.Host.System)
		}
	}
	if n.Kind == "machine" && n.Host.Error != "" || n.Kind == "home" && n.Home.Error != "" {
		f.Tone = ui.Err
	}
	var out []ui.Line
	switch {
	case framed:
		if focus || v.selected == n.ID {
			f.Kind = ui.Heavy
		}
		if focus {
			f.Tone = ui.Info
		}
		out = ui.Box(f, w, rows)
	case focus:
		out = []ui.Line{append(ui.L(" "), rows[0]...).Pad(w).Reverse(ui.Accent)}
	case v.selected == n.ID:
		out = []ui.Line{append(ui.L(" "), rows[0]...).Pad(w).On(ui.BgActive)}
	default:
		out = []ui.Line{append(ui.L(" "), rows[0]...).Pad(w)}
	}
	if !dim {
		return out
	}
	for i, l := range out {
		faded := make(ui.Line, len(l))
		for j, s := range l {
			faded[j] = ui.Span{Text: s.Text, Style: ui.Style{FG: ui.LineC}}
		}
		out[i] = faded
	}
	return out
}
