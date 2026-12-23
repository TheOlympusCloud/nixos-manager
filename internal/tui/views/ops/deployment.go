package ops

import (
	"cmp"
	"fmt"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// DeploymentCard draws what comin last did on one machine, for its Overview tab.
func DeploymentCard(a *app.App, d *ui.Doc, host string) {
	all := func(label string) *ui.Ctl { return ui.Link(label, func() { a.Open("deployments") }) }
	d.Frame(ui.Frame{Title: "Deployment"}, func(d *ui.Doc) {
		m, now := a.Deployment(host), a.Now()
		switch {
		case a.Overview == nil && a.DeployErr != "":
			d.Note(ui.Err, a.DeployErr)
			d.Flow(all("All deployments ›"))
			return
		case a.Overview == nil:
			d.Busy("Reading the reports…")
			return
		case m == nil || m.State == "never" && m.LastSeen.IsZero():
			d.Text(ui.Muted(host + " has not reported a deployment yet, so what it runs is unknown here. Turn on reporting to see the commit comin deployed and why a deployment failed."))
			d.Flow(all("Turn on reporting"), all("All deployments ›"))
			return
		}
		d.Flow(append(a.DeployBadges(*m), all("All deployments ›"))...)
		d.Gap()
		runs := ui.P("Runs", ui.Muted("nothing deployed successfully yet"))
		if m.Commit != "" {
			runs = ui.P("Runs", ui.Link(logic.Short(m.Commit), func() { a.Open("history?rev=" + m.Commit) }).Hint("Open it in History"), cmp.Or(m.Subject, "a commit this working copy does not have"))
		}
		deployed := ui.Pair{}
		if !m.DeployedAt.IsZero() {
			deployed = ui.P("Deployed", logic.Ago(m.DeployedAt, now), ui.Muted("· "+m.DeployedAt.Local().Format("2 Jan 2006, 15:04")))
		}
		behind := ""
		if m.Behind > 0 && m.State != "failed" {
			behind = fmt.Sprintf(" · %d behind", m.Behind)
		}
		d.Pairs(runs, deployed, ui.P("Follows", ui.L("⎇ "+m.Branch, ui.Muted(behind))))
		d.Gap()
		switch {
		case m.Progress != nil:
			p := *m.Progress
			d.Flow(d.Meter(float64(p.Percent)/100, 30, true, ui.Accent), fmt.Sprintf("%d%%, %d%% left", p.Percent, 100-p.Percent))
			d.Text(ui.Muted(logic.ProgressText(p, now)))
		case m.Failure == nil:
			d.Text(ui.Muted(logic.StateDetail(*m)))
		}
		if m.Silent {
			d.Note(ui.Warn, logic.SilenceDetail(*m, now))
		}
		switch m.Drift {
		case "":
		case "restart":
			d.Text(ui.Muted(logic.DriftDetail(*m)))
		default:
			d.Note(ui.Warn, logic.DriftDetail(*m))
		}
		if m.System != nil && m.System.Reboot {
			d.Text(ui.Muted("A reboot is pending: a deployment changed the kernel, its modules or the initrd, which only a reboot loads."))
		}
		if m.Failure != nil {
			d.Frame(ui.Frame{Kind: ui.Square, Tone: ui.Err, Title: failureTitle(*m, now)}, func(d *ui.Doc) {
				if text := logic.Excerpt(m.Failure.Error, 60, 8000); text != "" {
					excerpt(d, text, 10)
				}
				d.Text(ui.Muted("The whole log is on the machine: "), ui.Code("journalctl -u comin"))
				failureActions(a, d, *m)
			})
		}
		if len(m.Reports) > 1 {
			d.Gap()
			var rows []ui.Cells
			for i, r := range m.Reports[:min(5, len(m.Reports))] {
				tone := ui.OK
				switch r.Status {
				case "failed":
					tone = ui.Err
				case "superseded":
					tone = ui.Off
				}
				rows = append(rows, ui.Cells{Row: ui.Row{Key: fmt.Sprint(i)}, Cells: []ui.Line{ui.L(tone.Mark(), " "+logic.Short(r.Commit)), ui.L(ui.Muted(logic.ReportText(r))), ui.L(ui.Muted(logic.Ago(r.At, now)))}})
			}
			d.Table([]ui.Head{{}, {Grow: true}, {Right: true}}, rows)
		}
	})
}

// failureTitle is "Build of 1234567 failed 3 min ago".
func failureTitle(m core.MachineDeployment, now time.Time) string {
	return logic.FailedStep(m.Failure.Phase) + " of " + logic.Short(m.Failure.Commit) + " failed " + logic.Ago(m.Failure.At, now)
}

// failureActions is what to do about a failed deployment: end the trial that
// failed, or revert what broke the machine on its main branch.
func failureActions(a *app.App, d *ui.Doc, m core.MachineDeployment) {
	var fix *ui.Ctl
	if r := logic.RollbackOf(m); m.Testing != "" && m.Branch == m.Testing {
		fix = ui.Button("End the trial", func() { a.EndTrial(m) }).Hint("Point " + m.Testing + " back at " + m.Main + ", so comin switches " + m.Host + " back to it")
	} else if r != nil {
		fix = ui.ButtonAs(ui.Danger, r.Label, func() { a.RollBack(m) }).Hint("Stage the revert and run the checks; then commit and push it")
	} else {
		return
	}
	d.Gap()
	d.Flow(fix.Off(a.Busy != ""))
}
