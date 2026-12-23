package packages

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// matrix is packages by machine, or services and programs by machine.
type matrix struct {
	*app.App
	services bool
	filter   *ui.Input
	hide     bool // NixOS's own packages
	differ   bool // only rows some machine lacks
	limit    int
	from     int // the first machine shown, when not all fit
	route    string
	pending  map[string]string // cells edited since the evaluation: on or off

	// What the rows were made from, and the rows.
	model *core.Model
	hosts []core.Host
	rows  []row
}

// row is a package or a feature, with a cell for every machine.
type row struct {
	key, name, group, about string
	find                    string // what the filter looks in
	nixos                   bool
	cells                   []*cell
	count                   int
}

type cell struct {
	version         string
	files           []string
	managed, shared bool
}

// Packages is the matrix of packages by machine.
func Packages(a *app.App) app.View { return newMatrix(a, false) }

// Services is the matrix of services and programs by machine.
func Services(a *app.App) app.View { return newMatrix(a, true) }

func newMatrix(a *app.App, services bool) *matrix {
	return &matrix{App: a, services: services, filter: &ui.Input{}, hide: !services, limit: page, pending: map[string]string{}}
}

// read makes the rows of a new evaluation, which also knows the cells edited before it.
func (v *matrix) read() {
	if v.model == v.Model {
		return
	}
	v.model, v.hosts, v.rows = v.Model, v.Healthy(), nil
	if !v.Computing {
		clear(v.pending)
	}
	if v.services {
		for _, f := range logic.FeatureMatrix(v.hosts) {
			r := row{key: f.Key, name: f.Name, group: f.Group, about: f.Description, find: strings.ToLower(f.Key + " " + f.Description), count: f.Count}
			for _, c := range f.Cells {
				if c == nil {
					r.cells = append(r.cells, nil)
				} else {
					r.cells = append(r.cells, &cell{files: c.Files, managed: c.Managed})
				}
			}
			v.rows = append(v.rows, r)
		}
		return
	}
	for _, p := range logic.PackageMatrix(v.hosts) {
		r := row{key: p.Name, name: p.Name, find: strings.ToLower(p.Name), nixos: p.NixOS, count: p.Count}
		for _, c := range p.Cells {
			if c == nil {
				r.cells = append(r.cells, nil)
			} else {
				r.cells = append(r.cells, &cell{c.Version, c.Files, c.Managed, c.Shared})
			}
		}
		v.rows = append(v.rows, r)
	}
}

func (v *matrix) shown() []row {
	q := strings.ToLower(v.filter.Trim())
	var out []row
	for _, r := range v.rows {
		if !(v.hide && r.nixos) && !(v.differ && r.count == len(v.hosts)) && strings.Contains(r.find, q) {
			out = append(out, r)
		}
	}
	return out
}

func (v *matrix) Draw(d *ui.Doc) {
	if r := v.Route.String(); r != v.route { // the palette and other views come here with ?q=<name>
		if v.route = r; v.Route.Query.Has("q") {
			v.filter.Set(v.Route.Query.Get("q"))
		}
	}
	v.Gate(d, func() { v.page(d) })
}

func (v *matrix) page(d *ui.Doc) {
	v.read()
	for _, h := range v.hosts {
		if h.ManagedFile != nil {
			v.ManagedOf(h.Name)
		}
	}
	rows := v.shown()
	title, sub, hint := "Packages", logic.Plural(len(rows), "package"), "Filter packages"
	if v.services {
		title, sub, hint = "Services", logic.Plural(len(rows), "feature"), "Filter services and programs"
	}
	about := ui.L(sub + " across " + logic.Plural(len(v.hosts), "machine"))
	var broken []string
	for _, h := range v.Hosts() {
		if h.Error != "" {
			broken = append(broken, h.Name)
		}
	}
	if len(broken) > 0 {
		about = append(about, ui.L(" · ", ui.Paint(ui.Red, "✖ "+strings.Join(broken, ", ")+" not evaluated"))...)
	}
	tools := []any{ui.Paint(ui.Accent, "λ ›"), ui.Field{In: v.filter, Name: "filter", W: 32, Search: true, Hint: hint}.Ctl()}
	legend := []any{chip(setHere.line(setHere.label))}
	if !v.services {
		tools = append(tools, ui.Check("Hide defaults", v.hide, func() { v.hide = !v.hide }))
		legend = append(legend, chip(setAll.line(setAll.label)))
	}
	tools = append(tools, ui.Check("Only where machines differ", v.differ, func() { v.differ = !v.differ }))
	if !v.services {
		tools = append(tools, ui.ButtonAs(ui.Primary, "Add packages", func() { v.SearchPackages("", nil) }))
	}
	d.Title(title, about, tools...)
	d.Flow(append(legend, chip(inCode.line(inCode.label)), standard.line(standard.label))...)
	d.Gap()
	v.table(d, rows)
}

// grid is where the columns are: the name, as many machines as fit, and the count.
type grid struct{ name, cell, tail, fit int }

func (v *matrix) grid(w int, rows []row) grid {
	g := grid{name: 16, tail: max(8, 2*len(fmt.Sprint(len(v.hosts)))+6)}
	if v.services { // and the link to the options
		g.tail += 3
	}
	for _, r := range rows[:min(len(rows), v.limit)] {
		g.name = max(g.name, ui.Width(r.name))
	}
	g.name = min(g.name, 38, max(16, w/3))
	room, low := max(0, w-g.name-g.tail-1), 11
	if v.services {
		low = 9
	}
	g.fit = max(1, min(len(v.hosts), room/low))
	g.cell = max(1, min(20, room/g.fit-1))
	return g
}

// line draws a row of the table. What is left of the page stays empty at its end.
func (g grid) line(d *ui.Doc, key string, name ui.Line, items []any) {
	if rest := d.W - g.name - g.fit*(g.cell+1) - g.tail - 1; rest > 1 {
		items = append(items, strings.Repeat(" ", rest-1))
	}
	d.Row(ui.Row{Key: key, Text: name, Items: items})
}

func (v *matrix) table(d *ui.Doc, rows []row) {
	g := v.grid(d.W-2, rows) // the rows have a scroll bar beside them
	n := len(v.hosts)
	v.from = max(0, min(v.from, n-g.fit))
	hosts := v.hosts[v.from:min(n, v.from+g.fit)]
	if g.fit < n {
		before, after := func() { v.from -= g.fit }, func() { v.from += g.fit }
		d.Flow(ui.Button("‹", before).Off(v.from == 0).Name("before").Hint("The machines before"),
			ui.Muted(fmt.Sprintf("Machines %d to %d of %d", v.from+1, v.from+len(hosts), n)),
			ui.Button("›", after).Off(v.from+g.fit >= n).Name("after").Hint("The machines after"))
		if v.from > 0 {
			d.Bind("<", "machines before", before)
		}
		if v.from+g.fit < n {
			d.Bind(">", "machines after", after)
		}
	}
	what, tab, codeOnly := "Package", "packages", false
	if v.services {
		what, tab = "Feature", "services"
	}
	var heads, notes []any
	for _, h := range hosts {
		hint, note := h.Name+" · Editable here", ""
		if h.ManagedFile == nil {
			hint, note, codeOnly = h.Name+" · Code only: change it in code", "Code only", true
		}
		heads = append(heads, ui.LinkOn(ui.L(ui.Strong(h.Name)).Pad(g.cell), func() { v.Open(app.MachineLink(h.Name, tab)) }).Name(h.Name).Hint(hint))
		notes = append(notes, ui.L(ui.Faint(note)).Pad(g.cell))
	}
	d.Columns(0, ui.Col{W: d.W - 2, Draw: func(d *ui.Doc) {
		g.line(d, "head", ui.L(ui.Muted(what)), append(heads, ui.L(ui.Muted("Machines")).Pad(g.tail)))
		if codeOnly {
			g.line(d, "notes", nil, append(notes, strings.Repeat(" ", g.tail)))
		}
	}})
	d.Rule()
	if len(rows) == 0 {
		none := "Nothing to show with these filters."
		if v.filter.Text() != "" {
			none = "Nothing matches “" + v.filter.Text() + "”."
		}
		d.Text(ui.Muted(none))
		return
	}
	shown := rows[:min(len(rows), v.limit)]
	tall, more := len(shown), 0
	if len(rows) > len(shown) {
		more = 1
	}
	if v.services {
		for i, r := range shown {
			if i == 0 {
				tall++
			} else if r.group != shown[i-1].group {
				tall += 2
			}
		}
	}
	d.Scroll("rows", min(tall, d.Left(8+more)-more), false, func(d *ui.Doc) {
		for i, r := range shown {
			if v.services && (i == 0 || r.group != shown[i-1].group) {
				d.Gap()
				d.Line(groupTitle(r.group))
			}
			v.row(d, g, r)
		}
	})
	showMore(d, len(rows), &v.limit)
}

func groupTitle(group string) ui.Line {
	label := logic.GroupLabel[group]
	if label == "" {
		label = group
	}
	return ui.L(ui.Paint(app.GroupColor(group), "▪ "), ui.Muted(strings.ToUpper(label)))
}

func (v *matrix) row(d *ui.Doc, g grid, r row) {
	var items []any
	for i := v.from; i < min(len(v.hosts), v.from+g.fit); i++ {
		items = append(items, v.cell(d, r, i, g.cell))
	}
	n := len(v.hosts)
	count := append(ui.L(ui.Muted(fmt.Sprintf("%d/%d ", r.count, n))), d.Meter(float64(r.count)/float64(n), 4, false, ui.Accent)...)
	if !v.services {
		items = append(items, count.Pad(g.tail))
	} else {
		on := slices.IndexFunc(r.cells, func(c *cell) bool { return c != nil })
		items = append(items, count.Pad(g.tail-3), ui.LinkOn(chip(ui.Paint(ui.Accent, "≔")), func() {
			v.Open(app.Link("options", v.hosts[max(0, on)].Name) + "?q=" + url.QueryEscape(r.key+"."))
		}).Name("options").Hint("Configure "+r.name+" · "+r.about))
	}
	g.line(d, r.key, ui.L(ui.Strong(r.name)), items)
}

// cell draws what a machine has of a row, w cells wide: every one takes the
// focus and says in its hint what it is and what Enter does.
func (v *matrix) cell(d *ui.Doc, r row, i, w int) *ui.Ctl {
	h, c, id := v.hosts[i], r.cells[i], r.key+" "+v.hosts[i].Name
	put := func(l ui.Line, hint string, do func()) *ui.Ctl {
		return ui.LinkOn(l.Pad(w), do).Name(h.Name).Hint(r.name + " on " + h.Name + ": " + hint)
	}
	to := v.pending[id]
	switch {
	case to != "" && v.services:
		return put(ui.L(d.Spin(), ui.Faint(" "+to)), "turning "+to+"; the machine is evaluated again", nil)
	case to != "" && c != nil:
		return put(ui.L(d.Spin(), " ", ui.Faint(c.version)), "being removed; the machine is evaluated again", nil)
	case c == nil && h.ManagedFile == nil:
		return put(ui.L(ui.Paint(ui.Border, "–")), "not there; Code only: change it in code", nil)
	case c == nil && v.services:
		return put(ui.L(ui.Faint("+")), "off; Enter turns it on", func() {
			v.edit(id, "on", func() bool { return v.ToggleFeature(h.Name, r.group, r.name, true) })
		})
	case c == nil:
		return put(ui.L(ui.Faint("+")), "not there; Enter adds it…", func() { v.SearchPackages(r.name, []string{h.Name}) })
	}
	from, said := v.source(c)
	code := slices.DeleteFunc(repoFiles(c.files), func(f string) bool { return f == managedFile(h) })
	face := ui.L("✓ ", ui.Paint(from.color, from.glyph))
	if !v.services {
		face = from.line(c.version)
	}
	switch {
	case v.services && c.managed && h.ManagedFile != nil && len(code) == 0:
		return put(face, "on, set here; Enter turns it off", func() {
			v.edit(id, "off", func() bool { return v.ToggleFeature(h.Name, r.group, r.name, false) })
		})
	case !v.services && c.managed:
		return put(append(face.Cut(w-2), ui.Faint(" ×")), said+"; Enter removes it", func() {
			v.edit(id, "off", func() bool { return v.RemovePackageByName(h.Name, r.name) })
		})
	case len(code) > 0:
		return put(face, said+"; Enter opens it", func() { v.Open(app.CodeLink(code[0])) })
	}
	return put(face, said, nil)
}

func (v *matrix) source(c *cell) (from source, said string) {
	code := repoFiles(c.files)
	switch {
	case c.managed:
		return setHere, "set here (managed.json)"
	case c.shared:
		return setAll, "set for every machine (" + logic.SharedFile + ")"
	case len(code) > 0:
		return inCode, "in code · " + strings.Join(code, ", ")
	}
	return standard, "default (NixOS or a flake input)"
}

func (v *matrix) edit(id, to string, do func() bool) {
	v.pending[id] = to
	if !do() {
		delete(v.pending, id)
	}
}
