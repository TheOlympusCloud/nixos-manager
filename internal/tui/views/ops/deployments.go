package ops

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type deployments struct {
	*app.App
	look       app.Res[struct{}]
	refreshing bool
	setup      setup
}

// Deployments is what comin deployed on each machine, as the machines report it.
func Deployments(a *app.App) app.View { return &deployments{App: a, setup: setup{App: a}} }

func (v *deployments) Draw(d *ui.Doc) {
	// A push (or a pull) moves the branch: look again now rather than at the next poll.
	ahead := 0
	if v.Status != nil {
		ahead = v.Status.Ahead
	}
	v.look.Load(v.App, strconv.Itoa(ahead), func() (struct{}, error) {
		v.LoadDeployments()
		return struct{}{}, nil
	})

	ov := v.Overview
	live := logic.RollingOut(ov, v.Now())
	var busy any
	switch {
	case v.refreshing:
		busy = ui.L(d.Spin(), " Reading the reports…")
	case live:
		busy = ui.L(d.Spin(), " Rolling out", ui.Muted(" · checking every few seconds"))
	}
	d.Title("Deployments", "What comin deployed on each machine, as the machines report it", ui.Button("Refresh", v.refresh).Hint("Ask for the reports again"), busy)
	switch {
	case ov == nil && v.DeployErr != "":
		d.Frame(ui.Frame{Tone: ui.Err, Title: "Cannot load the deployments"}, func(d *ui.Doc) {
			d.Pre(v.DeployErr, ui.Fg)
			d.Flow(ui.ButtonAs(ui.Primary, "Try again", v.refresh))
		})
	case ov == nil:
		d.Busy("Reading the reports…")
	case !ov.Reporting:
		d.Frame(ui.Frame{Title: "No machine has reported a deployment yet"}, func(d *ui.Doc) {
			d.Text(ui.Muted("Every machine runs comin, which pulls " + ov.Branch + " from Forgejo and switches to it, so a push is a deploy. With reporting on, each machine tells this console which commit it switched to, and why a switch or build failed. Then you can watch a push roll out here, and Health warns about machines that fail or fall behind."))
			d.Gap()
			v.setup.Draw(d)
		})
	default:
		v.slide(d, ov)
		v.tiles(d, ov, live)
		d.Gap()
		v.rollout(d, ov)
		v.machines(d, ov)
		v.setupFold(d)
	}
}

func (v *deployments) refresh() {
	if v.refreshing {
		return
	}
	v.refreshing = true
	v.LoadDeployments()
	v.refreshing = false
}

// tiles count the machines by how they are.
func (v *deployments) tiles(d *ui.Doc, ov *core.DeployOverview, live bool) {
	behind := "an older commit"
	if live {
		behind = "catching up now"
	}
	tiles := []struct {
		id, label, note string
		tone            ui.Tone
	}{
		{"current", "Up to date", "on the last commit of their branch", ui.OK},
		{"behind", "Behind", behind, ui.Warn},
		{"failed", "Failed", "the last deployment failed", ui.Err},
		{"silent", "Silent or unknown", "no recent report, or none", ui.Off},
	}
	n := map[string]int{}
	for _, m := range ov.Machines {
		n[logic.TileOf(m)]++
	}
	count := func(i int) (string, ui.Color) {
		t := tiles[i]
		if n[t.id] == 0 {
			return "0", ui.FgFaint
		}
		return strconv.Itoa(n[t.id]), t.tone.Color()
	}
	if d.W < 94 || d.Rows < 34 { // no room for four frames in a row: one line each
		var rows []ui.Cells
		for i, t := range tiles {
			text, c := count(i)
			rows = append(rows, ui.Cells{Row: ui.Row{Key: t.id}, Cells: []ui.Line{ui.L(ui.Paint(c, t.tone.Glyph()+" "+text)), ui.L(t.label), ui.L(ui.Muted(t.note))}})
		}
		d.Table([]ui.Head{{}, {}, {Grow: true}}, rows)
		return
	}
	d.Grid(22, len(tiles), func(i int, d *ui.Doc) {
		d.Frame(ui.Frame{Title: tiles[i].label, H: 7}, func(d *ui.Doc) {
			text, c := count(i)
			for _, row := range ui.Pixels(text) {
				d.Line(ui.Paint(c, row))
			}
			d.Text(ui.Muted(tiles[i].note))
		})
	})
}

// mark is something to know about a machine: a word or two, and a sentence on it.
type mark struct {
	tone         ui.Tone
	text, detail string
}

// marks are a machine's state and, after it, all that is out of the ordinary.
func marks(m core.MachineDeployment, now time.Time) []mark {
	out := []mark{{app.ToneOf(logic.StateTone[m.State]), logic.StateLabel(m), logic.StateDetail(m)}}
	if m.Silent {
		out = append(out, mark{ui.Warn, "Silent", logic.SilenceDetail(m, now)})
	}
	if m.Drift != "" {
		t := ui.Warn
		if m.Drift == "restart" {
			t = ui.Off
		}
		out = append(out, mark{t, logic.DriftLabel[m.Drift], logic.DriftDetail(m)})
	}
	if m.System != nil && m.System.Reboot {
		out = append(out, mark{ui.Off, "Reboot pending", "A deployment changed the kernel, its modules or the initrd: a reboot loads them."})
	}
	return out
}

// machines is what each machine runs, those that need a look first.
func (v *deployments) machines(d *ui.Doc, ov *core.DeployOverview) {
	now := v.Now()
	ms := slices.Clone(ov.Machines)
	slices.SortStableFunc(ms, func(a, b core.MachineDeployment) int {
		return cmp.Or(logic.SortRank(a)-logic.SortRank(b), strings.Compare(a.Host, b.Host))
	})
	var rows []ui.Cells
	for _, m := range ms {
		var state []ui.Line
		for _, k := range marks(m, now) {
			state = append(state, app.Badge(k.tone, k.text))
		}
		runs, deployed, seen := ui.L(), ui.L(), ui.L(ui.Muted("never"))
		var items []any
		if m.Commit != "" {
			runs = ui.L(logic.Short(m.Commit)+" ", ui.Muted(cmp.Or(m.Subject, "not in this working copy")))
			items = append(items, ui.Link("Commit", func() { v.Open("history?rev=" + m.Commit) }).Hint("Open "+logic.Short(m.Commit)+" in History"))
		}
		if !m.DeployedAt.IsZero() {
			deployed = ui.L(logic.Ago(m.DeployedAt, now))
		}
		if !m.LastSeen.IsZero() {
			seen = ui.L(ui.Muted(logic.Ago(m.LastSeen, now)))
		}
		if len(m.Reports) > 0 || !m.LastSeen.IsZero() {
			items = append(items, ui.Button("Forget", func() { v.forget(m) }).Hint("Delete its deployment reports, e.g. once it left the fleet"))
		}
		rows = append(rows, ui.Cells{
			Row:   ui.Row{Key: m.Host, Items: items, Do: func() { v.Open(app.MachineLink(m.Host)) }, Hint: m.Host + ": " + logic.StateDetail(m)},
			Cells: []ui.Line{ui.L(ui.Strong(m.Host)), ui.Join("  ", state...), runs, deployed, ui.L(ui.Muted(m.Branch)), seen},
		})
	}
	d.Section("Machines")
	d.In("machines", func() {
		table(d, 106, 1, []ui.Head{{Text: "Machine", Max: 24}, {Text: "State", Max: 36}, {Text: "Runs", Grow: true}, {Text: "Deployed"}, {Text: "Branch", Max: 20}, {Text: "Last report"}}, rows)
	})
	d.Gap()
	for _, m := range ms {
		d.In("about:"+m.Host, func() { v.about(d, m) })
	}
}

// about says what the table has no room for: why a deployment failed, and what is wrong with a machine besides.
func (v *deployments) about(d *ui.Doc, m core.MachineDeployment) {
	for i, k := range marks(m, v.Now()) {
		if k.tone == ui.Warn && (i > 0 || m.State == "stalled") {
			d.Note(k.tone, ui.Strong(m.Host), " · "+k.text+": ", ui.Muted(k.detail))
		}
	}
	if m.Failure == nil {
		return
	}
	d.Frame(ui.Frame{Tone: ui.Err, Title: ui.Err.Glyph() + " " + m.Host + ": " + failureTitle(m, v.Now())}, func(d *ui.Doc) {
		excerpt(d, cmp.Or(logic.Excerpt(m.Failure.Error, 12, 1500), "comin gave no error message"), 12)
		failureActions(v.App, d, m)
	})
}

func (v *deployments) forget(m core.MachineDeployment) {
	if !v.Confirm(app.Spec{Title: "Forget machine", Message: logic.ForgetQuestion(m), OK: "Forget", Danger: true}) {
		return
	}
	v.Report(v.API.ForgetMachine(m.Host), "Cannot forget "+m.Host)
	v.LoadDeployments()
}

func (v *deployments) setupFold(d *ui.Doc) {
	const key = "deploy-setup"
	folded := v.Folded(key, true)
	d.Gap()
	d.Flow(ui.LinkOn(ui.L(app.Chevron(folded), " Setup: the address, the report token and how to install it"), func() {
		v.Fold(key, !folded)
		v.setup.forget()
	}).Name("setup"))
	if !folded {
		d.Gap()
		v.setup.Draw(d)
	}
}

// table draws rows under columns. In a page narrower than low each row has its
// first cell, and the one numbered beside, with the others under it.
func table(d *ui.Doc, low, beside int, heads []ui.Head, rows []ui.Cells) {
	if d.W >= low {
		for _, r := range rows {
			for i, c := range r.Cells {
				if len(c) == 0 {
					r.Cells[i] = ui.L(ui.Faint("—"))
				}
			}
		}
		d.Table(heads, rows)
		return
	}
	for _, r := range rows {
		r.Text = r.Cells[0]
		var parts []ui.Line
		for i, c := range r.Cells {
			switch {
			case i == 0 || len(c) == 0:
			case i == beside:
				r.Text = ui.L(r.Text, "  ", c)
			default:
				parts = append(parts, ui.L(ui.Muted(strings.ToLower(heads[i].Text)+" "), c))
			}
		}
		d.Row(r.Row)
		d.Indent(2, func(d *ui.Doc) { d.Text(ui.Join(" · ", parts...)) })
	}
}

// excerpt shows text in at most h rows; what is longer scrolls.
func excerpt(d *ui.Doc, text string, h int) {
	var rows []ui.Line
	for line := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		rows = append(rows, ui.L(line).Wrap(d.W-2, "")...)
	}
	d.Scroll("text", min(h, len(rows)), false, func(d *ui.Doc) { d.Lines(rows) })
}
