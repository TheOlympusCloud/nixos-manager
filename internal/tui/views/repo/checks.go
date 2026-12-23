package repo

import (
	"fmt"
	"slices"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func (v *changes) selectTargets(attrs []string) {
	v.Selected = attrs
	v.SetPref("targets", attrs)
}

func (v *changes) loadTargets() ([]core.Target, error) {
	ts, err := v.API.Targets()
	if err == nil { // forget the choice of what no longer exists
		v.selectTargets(slices.DeleteFunc(slices.Clone(v.Selected), func(a string) bool {
			return !slices.ContainsFunc(ts, func(t core.Target) bool { return t.Attr == a })
		}))
	}
	return ts, err
}

func (v *changes) checks(d *ui.Doc) {
	st := v.Status
	tree := st.StagedTree[:min(8, len(st.StagedTree))]
	switch {
	case len(v.staged()) == 0:
		d.Text(ui.Muted("Nothing staged. Checks run on the staged changes."))
	case st.StagedChecked:
		how := "the machines it changes built"
		if st.StagedCheck != nil {
			how = logic.BuiltText(*st.StagedCheck)
		}
		d.Note(ui.OK, ui.Paint(ui.Green, "Staged tree "), ui.Code(tree), ui.Paint(ui.Green, " passed: flake check, and "+how+"."))
	default:
		d.Note(ui.Warn, ui.Paint(ui.Yellow, "Staged tree "), ui.Code(tree), ui.Paint(ui.Yellow, " is "), ui.Strong("not checked"), ui.Paint(ui.Yellow, "."))
	}
	d.Gap()
	v.targets(d)
	d.Gap()

	more := ""
	if n := len(v.Selected); n > 0 {
		more = fmt.Sprintf(", and dry-builds %d more configuration(s), which only evaluates them", n)
	}
	d.Flow(ui.ButtonAs(ui.Primary, "Check staged changes", func() { v.CheckStaged() }))
	d.Gap()
	d.Text(ui.Muted("Runs "), ui.Code("nix flake check"), ui.Muted(" on a snapshot of the staged changes, then evaluates and dry-builds every machine whose system they change compared with the newest pushed commit that passed a check (every machine while none has)"+more+
		". Each machine builds itself when comin deploys. When the server sets "), ui.Code("checks.build = true"), ui.Muted(", it builds those machines here instead."))
	d.Flow(ui.Link("Lock and update flake inputs in Inputs ›", func() { v.Open("inputs") }).Name("inputs"))
	d.Gap()

	d.Flow(ui.Strong("Recent jobs"), ui.Link("Refresh", v.RefreshJobs).Name("refresh-jobs").Hint("Refresh jobs"))
	none := true
	for _, j := range v.Jobs { // evaluations and search indexes report in their own views
		if j.Kind == "check" || j.Kind == "lock" || j.Kind == "update" {
			none = false
			v.jobRow(d, j)
		}
	}
	if none {
		d.Text(ui.Muted("No jobs yet."))
	}
}

func (v *changes) targets(d *ui.Doc) {
	ts := &v.Targets
	ts.Load(v.App, "targets", v.loadTargets)
	d.Flow(ui.Strong("Also dry-build"), ui.Link("Reload", ts.Reset).Name("reload-targets").Off(ts.Loading).Hint("Reload targets"))
	switch {
	case ts.Loading:
		d.Busy("Evaluating flake outputs…")
	case ts.Err != nil:
		d.Note(ui.Err, ts.Err.Error())
		d.Flow(ui.Button("Retry", ts.Reset))
	case len(ts.Val) == 0:
		d.Text(ui.Muted("The flake has no NixOS, home-manager or darwin configurations."))
	default:
		for _, t := range ts.Val {
			at := slices.Index(v.Selected, t.Attr)
			tone := map[string]ui.Color{"nixos": ui.Accent, "home": ui.Purple}[t.Kind]
			if tone == ui.Inherit {
				tone = ui.FgMuted
			}
			d.Flow(ui.LinkOn(ui.L(box(at >= 0, false), " ", ui.L(ui.Paint(tone, t.Kind)).Pad(7), t.Name).Cut(d.W), func() {
				if at < 0 {
					v.selectTargets(append(slices.Clone(v.Selected), t.Attr))
				} else {
					v.selectTargets(slices.Delete(slices.Clone(v.Selected), at, at+1))
				}
			}).Name(t.Attr).Hint(t.Attr))
		}
		d.Flow(ui.Button("All", func() {
			var all []string
			for _, t := range ts.Val {
				all = append(all, t.Attr)
			}
			v.selectTargets(all)
		}), ui.Button("None", func() { v.selectTargets(nil) }))
	}
}

func (v *changes) jobRow(d *ui.Doc, j core.JobInfo) {
	mark, tone := ui.Off.Mark(), ui.FgMuted
	switch j.State {
	case "running":
		mark, tone = d.Spin(), ui.Accent
	case "passed":
		mark, tone = ui.OK.Mark(), ui.Green
	case "failed":
		mark, tone = ui.Err.Mark(), ui.Red
	}
	when := logic.Ago(j.Started, v.Now())
	if j.Tree != "" {
		when = j.Tree[:min(8, len(j.Tree))] + " " + when
	}
	hint := "Show its log"
	if j.Commit != "" {
		hint = "Check of commit " + j.Commit
	}
	d.Row(ui.Row{
		Key: j.ID, Text: ui.L(mark, " ", ui.L(ui.Paint(tone, j.State)).Pad(10), logic.JobTitle(j)), Items: []any{ui.Muted(when)}, Selected: v.Shown == j.ID, Hint: hint,
		Do: func() {
			if j.Kind == "check" {
				v.Shown = j.ID
			} else {
				v.ShowJob(j.ID, j.Kind)
			}
		},
	})
}
