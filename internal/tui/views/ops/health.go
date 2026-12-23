// Package ops has the views of a running fleet: Health, Deployments,
// Dependencies and Inputs.
package ops

import (
	"fmt"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type health struct{ *app.App }

// Health is the findings about every machine, with their fixes.
func Health(a *app.App) app.View { return &health{a} }

func (v *health) Draw(d *ui.Doc) {
	n, on := len(v.Insights), map[string]bool{}
	for _, i := range v.Insights {
		for _, h := range i.Hosts {
			on[h] = true
		}
	}
	sub := "Security and upkeep checks of every machine"
	switch {
	case v.InsightsReady && n > 0 && len(on) > 0:
		sub = logic.Plural(n, "finding") + " on " + logic.Plural(len(on), "machine") + ", from the last evaluation"
	case v.InsightsReady && n > 0:
		sub = logic.Plural(n, "finding") + ", from the last evaluation"
	case v.InsightsReady:
		sub = "From the last evaluation"
	}
	var busy any
	if v.Judging || v.Computing {
		busy = ui.L(d.Spin(), " Evaluating…")
	}
	d.Title("Health", sub, ui.Button("Check again", v.again).Hint("Ask for the findings again"), busy)
	if v.Server != nil {
		text, low := logic.ServerUse(*v.Server)
		if low {
			d.Note(ui.Warn, "This server: "+text)
		} else {
			d.Text(ui.Muted("This server: " + text))
		}
		d.Gap()
	}
	switch {
	case !v.InsightsReady && v.InsightsError != "":
		d.Frame(ui.Frame{Tone: ui.Err, Title: "Cannot check the fleet"}, func(d *ui.Doc) {
			d.Pre(v.InsightsError, ui.Fg)
			d.Flow(ui.ButtonAs(ui.Primary, "Try again", v.LoadInsights))
		})
	case !v.InsightsReady:
		d.Busy("Checking the fleet…")
	case n == 0:
		d.Frame(ui.Frame{Tone: ui.OK, Title: "✓ Nothing to fix"}, func(d *ui.Doc) {
			d.Text("Every machine evaluates, keeps its firewall on, accepts SSH keys only, collects garbage, and the flake inputs are recent.")
		})
	}
	for _, g := range logic.BySeverity(v.Insights) {
		d.Section(logic.SeverityLabel[g.Severity], ui.Muted(fmt.Sprint(len(g.Items))))
		for _, i := range g.Items {
			d.In(i.ID, func() { v.finding(d, i) })
		}
	}
}

func (v *health) again() {
	if !v.Judging {
		v.LoadInsights()
	}
}

func (v *health) finding(d *ui.Doc, i core.Insight) {
	tone := app.ToneOf(i.Severity)
	d.Frame(ui.Frame{Tone: tone, Title: tone.Glyph() + " " + logic.InsightTitle(i)}, func(d *ui.Doc) {
		d.Text(logic.InsightDetail(i))
		var chips []any
		for _, name := range i.Hosts {
			tone, note, hint := ui.OK, "", name+" · Editable here"
			switch h := v.Host(name); {
			case h == nil:
				hint = "Open " + name
			case h.Error != "":
				tone, hint = ui.Err, name+" does not evaluate"
			case h.ManagedFile == nil:
				note, hint = " Code only", name+" · Code only"
			}
			chips = append(chips, ui.LinkOn(ui.L(tone.Mark(), " "+name, ui.Muted(note), " "), func() { v.Open(app.MachineLink(name)) }).Name(name).Hint(hint))
		}
		if len(i.Hosts) == 0 && i.Fix != nil && i.Fix.UpdateInput != "" {
			chips = append(chips, ui.Link(i.Fix.UpdateInput, func() { v.Open("inputs") }).Hint("A flake input every machine is built from"), ui.Muted("every machine"))
		}
		d.Flow(chips...)
		if i.Fix != nil && len(i.Fix.Settings) > 0 {
			v.byHand(d, i)
		}
		d.Gap()
		v.fix(d, i)
	})
}

// byHand says how to fix the machines that only change in code.
func (v *health) byHand(d *ui.Doc, i core.Insight) {
	only := logic.FixPlan(i, v.Hosts()).CodeOnly
	if len(only) == 0 {
		return
	}
	are, them, where := "are", "them", "each machine’s configuration"
	if len(only) == 1 {
		are, them, where = "is", "it", "hosts/"+only[0]+"/default.nix"
	}
	key := "by-hand:" + i.ID
	folded := v.Folded(key, true)
	d.Flow(ui.LinkOn(ui.L(app.Chevron(folded), " "+strings.Join(only, ", ")+" "+are+" Code only: how to fix "+them+" in code"), func() { v.Fold(key, !folded) }).Name("by-hand"))
	if folded {
		return
	}
	d.Indent(2, func(d *ui.Doc) {
		d.Text(ui.Muted("Turn on editing on the machine page so fixes apply here, or add this to " + where + ":"))
		d.Pre(logic.NixLines(i), ui.FgStrong)
		d.Flow(ui.Button("Copy", func() { v.Copy(logic.NixLines(i), "the Nix lines") }))
	})
}

func (v *health) fix(d *ui.Doc, i core.Insight) {
	look := ui.Primary
	if i.Severity == "info" {
		look = ui.Normal
	}
	st := v.Fixing[i.ID]
	switch {
	case i.Fix != nil && len(i.Fix.Settings) > 0:
		v.settingsFix(d, i, st, look)
	case i.Fix != nil && i.Fix.UpdateInput != "":
		name := i.Fix.UpdateInput
		v.jobFix(d, i, st, look, jobFix{
			kind: "update", busy: "Updating " + name + "…", run: v.UpdateInputFix,
			done: ui.L(ui.Paint(ui.Green, "✓ "), name+" updated"), more: ui.Link("See what changed", func() { v.Open("inputs") }),
		})
	case i.Fix != nil && i.Fix.Check != "":
		var last *ui.Ctl
		if i.Link != "" {
			last = ui.Link("Show the last check's log", func() { v.Open(i.Link) })
		}
		v.jobFix(d, i, st, look, jobFix{kind: "check", busy: "Checking " + logic.Short(i.Fix.Check) + "…", run: v.CheckCommitFix, before: last})
	case strings.HasPrefix(i.Link, "#/changes"):
		d.Flow(ui.Button("Show the log", func() { v.Open(i.Link) }))
	case logic.MissingPackage(i) != "":
		pkg, name := logic.MissingPackage(i), i.Hosts[0]
		if h := v.Host(name); h != nil && h.ManagedFile != nil {
			d.Flow(ui.Button("Add "+pkg+" to "+name+"…", func() { v.SearchPackages(pkg, []string{name}) }))
		} else {
			d.Text(ui.Muted(name + " is Code only: add " + pkg + " in its configuration."))
		}
	case i.ID == "managed-old":
		d.Flow(ui.ButtonAs(ui.Primary, "Update managed.nix", func() { v.UpdateManagedModule(false) }))
	case i.ID == "report-module-old" || i.ID == "report-module-missing" || i.ID == "report-no-url":
		d.Flow(ui.ButtonAs(ui.Primary, "Update the report module", func() { v.UpdateReportModule() }))
	case i.ID == "eval-error" && len(i.Hosts) == 1:
		d.Flow(ui.Button("Open "+i.Hosts[0], func() { v.Open(app.MachineLink(i.Hosts[0])) }))
	case i.Link == "#/deployments":
		d.Flow(ui.Button("Open Deployments", func() { v.Open("deployments") }))
	}
}

// settingsFix writes settings on each machine that is Editable here.
func (v *health) settingsFix(d *ui.Doc, i core.Insight, st *app.Fix, look ui.Look) {
	plan := logic.FixPlan(i, v.Hosts())
	changes := func(label string) *ui.Ctl { return ui.Link(label, func() { v.Open("changes") }) }
	switch {
	case st != nil && !st.Finished:
		d.Flow(d.Meter(float64(st.Done)/float64(st.Total), 18, true, ui.Accent), fmt.Sprintf("Writing %d of %d · %s", st.Done+1, st.Total, st.Host))
	case st != nil && st.Err != "":
		d.Note(ui.Err, st.Err)
		d.Flow(ui.Button("Try again", func() { delete(v.Fixing, i.ID); v.ApplyFix(i) }))
	case st != nil && st.Checked:
		d.Note(ui.Warn, "Written on "+strings.Join(plan.Editable, ", ")+", but the new evaluation still reports it: a definition in code may force the old value (mkForce).")
		d.Flow(changes("Review in Changes"))
	case st != nil:
		on := strings.Join(plan.Editable, ", ")
		if on == "" {
			on = "the machines"
		}
		d.Flow(ui.Paint(ui.Green, "✓ Applied on "+on), changes("Review and commit in Changes"))
	default:
		if len(plan.Steps) > 0 {
			label := i.Fix.Label
			if len(plan.CodeOnly) > 0 || len(plan.NoKey) > 0 {
				label += " on " + strings.Join(plan.Editable, ", ")
			}
			d.Flow(ui.ButtonAs(look, label, func() { v.ApplyFix(i) }))
		} else if n := len(plan.CodeOnly); n > 0 {
			are := " are Code only"
			if n == 1 {
				are = " is Code only"
			}
			d.Text(ui.Muted(i.Fix.Label + ": change it in code, " + strings.Join(plan.CodeOnly, ", ") + are))
		}
		for _, h := range plan.NoKey {
			d.Note(ui.Warn, "Not on "+h+": no user there has an SSH key, so this would lock everyone out.")
			d.Flow(ui.Link("Add a key in Users first", func() { v.Open(app.MachineLink(h, "users")) }).Name("key:" + h))
		}
	}
}

// jobFix is a fix that a job on the server makes.
type jobFix struct {
	kind, busy   string
	run          func(core.Insight)
	done         ui.Line // what to say once it passed; without it the button comes back
	more, before *ui.Ctl
}

func (v *health) jobFix(d *ui.Doc, i core.Insight, st *app.Fix, look ui.Look, f jobFix) {
	log := func() *ui.Ctl { return ui.Link("Show the log", func() { v.ShowJob(st.Job, f.kind) }) }
	switch {
	case st != nil && !st.Finished:
		d.Flow(d.Spin(), f.busy, log())
	case st != nil && st.Err != "":
		d.Note(ui.Err, st.Err)
		d.Flow(ui.ButtonAs(look, i.Fix.Label, func() { f.run(i) }), log())
	case st != nil && f.done != nil:
		d.Flow(f.done, f.more)
	default:
		d.Flow(ui.ButtonAs(look, i.Fix.Label, func() { f.run(i) }), f.before)
	}
}
