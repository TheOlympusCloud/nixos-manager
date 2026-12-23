package ops

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

const depPage = 300 // rows drawn at first, and with every "Show more"

type dependencies struct {
	*app.App
	data   app.Res[core.FleetDeps]
	filter ui.Input
	asked  string // the route's q the filter has taken over
	differ bool   // only rows whose machines run different versions
	limit  int
	from   int // the first machine shown, when not all of them fit
}

// Dependencies is what each machine has installed, from the closures they
// report: the versions of every package, side by side.
func Dependencies(a *app.App) app.View { return &dependencies{App: a, limit: depPage} }

func (v *dependencies) Draw(d *ui.Doc) {
	if q := v.Route.Query.Get("q"); q != v.asked {
		v.asked = q
		v.filter.Set(q)
	}
	if !v.NeedLogin && !v.data.Loading && api.Is(v.data.Err, http.StatusUnauthorized) { // refused before this login
		v.data.Again()
	}
	v.data.Load(v.App, "", v.API.FleetDependencies)

	hosts := v.data.Val.Hosts
	var missing []core.FleetDepsHost
	for _, h := range hosts {
		if h.State != "ready" {
			missing = append(missing, h)
		}
	}
	reporting := len(hosts) - len(missing)
	rows := logic.FilterRows(v.data.Val.Rows, v.filter.Text(), v.differ)
	sub := logic.Plural(len(rows), "dependency", "dependencies") + " across " + logic.Plural(reporting, "machine")
	if len(missing) > 0 {
		sub += " · no tree from " + names(missing)
	}
	var busy any
	if v.data.Loading && v.data.Ready {
		busy = d.Spin()
	}
	d.Title("Dependencies", sub,
		ui.Paint(ui.Accent, "λ ›"), ui.Field{In: &v.filter, Name: "filter", W: min(30, d.W-4), Search: true, Hint: "Filter dependencies"}.Ctl(),
		ui.Check("Versions differ", v.differ, func() { v.differ = !v.differ }),
		ui.Button("Refresh", v.data.Again), busy)
	d.Text(ui.Muted("What each machine has installed, as it reported it: every package and library of the system it runs, with its versions. A row is marked when the machines that have it run different versions."))
	d.Gap()
	switch {
	case v.data.Err != nil:
		d.Frame(ui.Frame{Tone: ui.Err, Title: "Cannot load the fleet's dependencies"}, func(d *ui.Doc) {
			d.Pre(v.data.Err.Error(), ui.Fg)
			d.Flow(ui.ButtonAs(ui.Primary, "Try again", v.data.Again))
		})
	case !v.data.Ready:
		d.Busy("Loading…")
	case reporting == 0:
		d.Frame(ui.Frame{Kind: ui.Dash, Title: "No machine has sent what it has installed yet"}, func(d *ui.Doc) {
			v.why(d, missing)
			if len(missing) == 0 {
				d.Text("Machines send it with their reports: set up reporting first.")
			}
			d.Gap()
			d.Flow(ui.Button("Deployments", func() { v.Open("deployments") }))
		})
	default:
		trees := []any{ui.Muted("Trees:")}
		for _, h := range hosts {
			face := ui.L(ui.OK.Mark(), " "+h.Host+" ")
			if h.State != "ready" {
				face = ui.L(ui.Off.Mark(), " "+h.Host, ui.Muted(" no tree "))
			}
			trees = append(trees, ui.LinkOn(face, func() { v.Open(app.MachineLink(h.Host, "dependencies")) }).Name("tree:"+h.Host).Hint("What "+h.Host+" has installed"))
		}
		d.Flow(trees...)
		d.Gap()
		v.table(d, hosts, rows, reporting)
		if len(missing) > 0 {
			d.Gap()
			key := "deps-missing"
			folded := v.Folded(key, true)
			d.Flow(ui.LinkOn(ui.L(app.Chevron(folded), " Why there is no tree from "+names(missing)), func() { v.Fold(key, !folded) }).Name("why"))
			if !folded {
				d.Indent(2, func(d *ui.Doc) { v.why(d, missing) })
			}
		}
	}
}

func names(hosts []core.FleetDepsHost) string {
	out := make([]string, len(hosts))
	for i, h := range hosts {
		out[i] = h.Host
	}
	return strings.Join(out, ", ")
}

// why says of each machine without a tree what is missing, and what to do.
func (v *dependencies) why(d *ui.Doc, missing []core.FleetDepsHost) {
	for _, h := range missing {
		d.Flow(ui.Off.Mark(), ui.Link(h.Host, func() { v.Open(app.MachineLink(h.Host, "dependencies")) }))
		d.Indent(2, func(d *ui.Doc) { d.Text(ui.Muted(logic.StateMessage(h.State, h.Message, h.Host))) })
	}
}

// fit is where the columns that start at from end: before the first one that has
// no room left. One is always shown.
func fit(widths []int, from, room int) (to int) {
	for to = from; to < len(widths) && (to == from || widths[to]+2 <= room); to++ {
		room -= widths[to] + 2
	}
	return to
}

// table has a column for every machine, or for as many as fit.
func (v *dependencies) table(d *ui.Doc, hosts []core.FleetDepsHost, rows []core.DepRow, reporting int) {
	shown := rows[:min(v.limit, len(rows))]
	widths := make([]int, len(hosts))
	for i, h := range hosts {
		widths[i] = ui.Width(h.Host)
	}
	longest := len("Dependency")
	for _, r := range shown {
		longest = max(longest, ui.Width(r.Name)+2)
		for i, vs := range r.Versions {
			widths[i] = max(widths[i], ui.Width(strings.Join(vs, ", ")))
		}
	}
	for i := range widths {
		widths[i] = min(widths[i], 28)
	}
	name := min(longest, 40, max(20, d.W/3))
	room := d.W - name - 14 // the last column, and the space before it
	v.from = min(v.from, len(hosts)-1)
	to := fit(widths, v.from, room)
	if v.from > 0 || to < len(hosts) {
		// They go round: a button that goes off at the end loses the focus.
		d.Flow(ui.Button("‹", func() {
			end := v.from
			if end == 0 {
				end = len(hosts)
			}
			for v.from = end - 1; v.from > 0 && fit(widths, v.from-1, room) >= end; {
				v.from--
			}
		}).Name("before").Hint("The machines before these"),
			ui.Muted(fmt.Sprintf("machines %d to %d of %d", v.from+1, to, len(hosts))),
			ui.Button("›", func() { v.from = to % len(hosts) }).Name("after").Hint("The machines after these"))
	}
	cols, left := []ui.Head{{Text: "Dependency"}}, room
	for i := v.from; i < to; i++ {
		cols = append(cols, ui.Head{Text: hosts[i].Host, Max: widths[i]})
		left -= widths[i] + 2
	}
	cols[0].Max = min(longest, name+max(left, 0))
	cols = append(cols, ui.Head{Text: "Machines"})
	cells := make([]ui.Cells, 0, len(shown))
	for _, r := range shown {
		n, c, title := 0, ui.Fg, ui.L("  ", ui.Strong(r.Name))
		if r.Differs {
			c, title = ui.Yellow, ui.L(ui.Paint(ui.Yellow, "≠ "), ui.Strong(r.Name))
		}
		line := []ui.Line{title}
		for i, vs := range r.Versions {
			if len(vs) > 0 {
				n++
			}
			if i >= v.from && i < to {
				line = append(line, ui.L(ui.Paint(c, strings.Join(vs, ", "))))
			}
		}
		line = append(line, append(ui.L(ui.Muted(fmt.Sprintf("%d/%d ", n, reporting))), d.Meter(float64(n)/float64(reporting), 4, false, ui.FgMuted)...))
		cells = append(cells, ui.Cells{Row: ui.Row{Key: r.Name, Do: func() { v.open(hosts, r) }, Hint: "See why a machine has " + r.Name}, Cells: line})
	}
	d.In("rows", func() { d.Table(cols, cells) })
	switch q := v.filter.Text(); {
	case len(rows) == 0 && q != "":
		d.Text(ui.Muted("Nothing matches “" + q + "”."))
	case len(rows) == 0:
		d.Text(ui.Muted("Nothing to show with these filters."))
	case len(rows) > v.limit:
		d.Gap() // named after the limit: the focus goes on to the first new row
		d.Flow(ui.Button(fmt.Sprintf("Show %d more", min(depPage, len(rows)-v.limit)), func() { v.limit += depPage }).Name(fmt.Sprint("more:", v.limit)), ui.Muted(fmt.Sprintf("%d of %d shown", v.limit, len(rows))))
	}
}

// open goes to a dependency in a machine's own tree; it asks which when several have it.
func (v *dependencies) open(hosts []core.FleetDepsHost, r core.DepRow) {
	var on, options []string
	for i, vs := range r.Versions {
		if len(vs) > 0 {
			on = append(on, hosts[i].Host)
			options = append(options, hosts[i].Host+"  "+strings.Join(vs, ", "))
		}
	}
	i := 0
	if len(on) > 1 {
		i = v.Pick(r.Name+" on…", options, -1)
	}
	if i >= 0 && i < len(on) {
		v.Open(app.MachineLink(on[i], "dependencies") + "?q=" + url.QueryEscape(r.Name))
	}
}
