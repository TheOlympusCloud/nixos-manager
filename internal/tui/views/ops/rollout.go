package ops

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// slide is how far each machine of the rollout under way is; nothing when none deploys.
func (v *deployments) slide(d *ui.Doc, ov *core.DeployOverview) {
	rows := logic.DeploySlide(ov, v.Now())
	if len(rows) == 0 {
		return
	}
	done, w := 0, 8
	for _, r := range rows {
		w = max(w, ui.Width(r.M.Host))
		if r.State == "done" {
			done++
		}
	}
	w = min(w, 16)
	d.Frame(ui.Frame{Tone: ui.Info, Title: "Deploying now", Tag: fmt.Sprintf("%d of %s done", done, logic.Plural(len(rows), "machine"))}, func(d *ui.Doc) {
		for i, r := range rows {
			if i > 0 {
				d.Gap()
			}
			tone, percent := ui.Off, ""
			switch r.State {
			case "running":
				tone, percent = ui.Info, fmt.Sprintf("%d%%", r.Percent)
			case "failed":
				tone = ui.Err
			case "done":
				tone, percent = ui.OK, "100%"
			}
			d.In("slide:"+r.M.Host, func() {
				d.Flow(
					ui.LinkOn(ui.L(ui.Strong(r.M.Host)).Pad(w), func() { v.Open(app.MachineLink(r.M.Host)) }).Name("host").Hint("Open "+r.M.Host),
					d.Meter(float64(r.Percent)/100, min(48, max(8, d.W-w-28)), r.State == "running", tone.Color()), // 28: the percentage and the longest label
					ui.L(ui.Strong(percent)).Right(4), app.Badge(tone, r.Label))
			})
			d.Indent(2, func(d *ui.Doc) { d.Text(ui.Muted(r.Detail)) })
		}
	})
	d.Gap()
}

// rollout is the newest commits of the branch comin follows, down a rail, each
// machine parked on the commit it runs.
func (v *deployments) rollout(d *ui.Doc, ov *core.DeployOverview) {
	r, p := logic.Rollout(*ov), logic.Progress(*ov)
	// Down to the oldest commit a machine still runs, and at least three.
	last := 2
	for i, row := range r.Rows {
		if len(row.Machines) > 0 {
			last = max(last, i)
		}
	}
	shown := r.Rows[:min(last+1, len(r.Rows))]
	hidden := len(r.Rows) - len(shown)
	f := ui.Frame{Title: "Rollout on " + ov.Branch}
	if p.Tip != nil && p.Total > 0 {
		f.Tag = fmt.Sprintf("%d of %s on %s", p.Done, logic.Plural(p.Total, "machine"), p.Tip.Short)
	}
	rail := func(s string) ui.Span { return ui.Paint(ui.LineStrong, s) }
	d.Frame(f, func(d *ui.Doc) {
		if f.Tag != "" {
			d.Line(d.Meter(float64(p.Done)/float64(p.Total), min(60, d.W), false, ui.Accent))
			d.Gap()
		}
		for i, row := range shown {
			more := i < len(shown)-1
			d.In(row.Commit.SHA, func() { v.commit(d, row, i == 0, more || hidden > 0, p.Total > 0) })
			if more && slices.ContainsFunc(shown[i+1].Machines, func(m core.MachineDeployment) bool { return m.State == "behind" }) {
				// A machine catching up climbs the rail toward the commit above it.
				d.Line(rail("│ "), ui.Paint(ui.Yellow, []string{"⇡", "↑", "⇡", " "}[d.Tick()/4%4]))
			}
		}
		if hidden > 0 {
			d.Line(rail("┆   "), ui.Muted(logic.Plural(hidden, "older commit")+" without machines not shown"))
		}
		if len(shown) == 0 {
			d.Text(ui.Muted("The branch " + ov.Branch + " has no commits in this working copy yet. Push, or pull what Forgejo has."))
		}
		if len(r.Testing)+len(r.Older)+len(r.Waiting) > 0 {
			d.Line(rail("┆"))
		}
		for _, m := range r.Testing {
			var sha *ui.Ctl
			if m.Commit != "" {
				sha = v.sha("trial:"+m.Host, m.Commit)
			}
			d.Flow(rail("├─"), ui.Paint(ui.Accent, "⎇ "+m.Branch), rail("── ◉"), sha, ui.L(m.Subject).Cut(40), v.chip(m, label(m)))
		}
		var lanes []ui.Pair
		if len(r.Older) > 0 {
			lanes = append(lanes, ui.P("○ Older or unknown", v.chips(r.Older, func(m core.MachineDeployment) string {
				if m.Commit == "" {
					return logic.StateLabel(m)
				}
				return logic.StateLabel(m) + " · " + logic.Short(m.Commit)
			})...))
		}
		if len(r.Waiting) > 0 {
			lanes = append(lanes, ui.P("○ Not reporting", v.chips(r.Waiting, func(core.MachineDeployment) string { return "" })...))
		}
		d.Pairs(lanes...)
	})
}

// commit is one stop of the rail, with the machines that run it.
func (v *deployments) commit(d *ui.Doc, row logic.RolloutRow, tip, more, reporting bool) {
	node := ui.Paint(ui.LineStrong, "○")
	switch {
	case tip:
		node = ui.Paint(ui.Accent, "◉")
	case len(row.Machines) > 0:
		node = ui.Paint(ui.Yellow, "◉")
	}
	c := row.Commit
	var rail *ui.Doc
	d.Columns(0,
		ui.Col{W: 2, Draw: func(d *ui.Doc) { rail = d; d.Line(node) }},
		ui.Col{Share: 1, Draw: func(d *ui.Doc) {
			when := ui.Muted(c.Author + " · " + logic.AgoISO(c.Date, v.Now()))
			var side any = when
			if d.W < 60 {
				side = nil
			}
			d.Row(ui.Row{
				Key: "commit", Text: ui.L(ui.Paint(ui.Accent, c.Short+" "), ui.Strong(c.Subject)), Items: []any{side},
				Do: func() { v.Open("history?rev=" + c.SHA) }, Hint: "Open " + c.Short + " in History",
			})
			if side == nil {
				d.Text(when)
			}
			switch {
			case len(row.Machines) > 0:
				d.Flow(v.chips(row.Machines, label)...)
			case tip && reporting:
				d.Text(ui.Muted("no machine yet"))
			}
			for range d.Len() - 1 {
				if more { // the rail is as long as what hangs on it
					rail.Line(ui.Paint(ui.LineStrong, "│"))
				}
			}
		}})
}

func (v *deployments) sha(name, sha string) *ui.Ctl {
	return ui.Link(cmp.Or(logic.Short(sha), "—"), func() { v.Open("history?rev=" + sha) }).Name(name).Hint("Open " + logic.Short(sha) + " in History")
}

// label is what a machine's place on the rail does not say already.
func label(m core.MachineDeployment) string {
	if m.State == "current" {
		return ""
	}
	return logic.StateLabel(m)
}

func (v *deployments) chips(ms []core.MachineDeployment, label func(core.MachineDeployment) string) []any {
	var out []any
	for _, m := range ms {
		out = append(out, v.chip(m, label(m)))
	}
	return out
}

func (v *deployments) chip(m core.MachineDeployment, label string) *ui.Ctl {
	tone := app.ToneOf(logic.StateTone[m.State])
	l := ui.L(tone.Mark(), " "+m.Host)
	if label != "" {
		l = append(l, ui.Paint(tone.Color(), " "+label))
	}
	return ui.LinkOn(append(l, ui.L(" ")...), func() { v.Open(app.MachineLink(m.Host)) }).Name("on:" + m.Host).Hint(m.Host + ": " + logic.StateDetail(m))
}
