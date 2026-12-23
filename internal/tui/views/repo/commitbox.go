package repo

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func (v *changes) staged() []core.FileStatus {
	return slices.DeleteFunc(slices.Clone(v.Status.Files), func(f core.FileStatus) bool { return f.Staged == "" })
}

// stagedJob is the newest check of what is staged now, or nil.
func (v *changes) stagedJob() *core.JobInfo {
	for i, j := range v.Jobs {
		if j.Kind == "check" && j.Tree != "" && j.Tree == v.Status.StagedTree {
			return &v.Jobs[i]
		}
	}
	return nil
}

func checking(j *core.JobInfo) bool { return j != nil && (j.State == "queued" || j.State == "running") }

// need says what the next commit still needs, "" when it can be made. Light
// mode needs no check here, only Nix files that parse; the machines validate it.
func need(staged int, checked, light, message bool) string {
	switch {
	case staged == 0:
		return "Tick the files to commit."
	case !checked && !light:
		return "The staged files need a passing check."
	case !message:
		return "Write a commit message."
	}
	return ""
}

func (v *changes) commitBox(d *ui.Doc) {
	if v.Draft.Message != v.drafted { // a merge or a revert wrote one
		v.drafted = v.Draft.Message
		v.message.Set(v.drafted)
	}
	st, staged, job := v.Status, len(v.staged()), v.stagedJob()
	checked, written := st.StagedChecked, v.message.Trim() != ""
	why := need(staged, checked, v.Light(), written)

	field := ui.Field{
		In: v.message, Name: "message", W: d.W, Rows: 3, Hint: "What changes, and why", Explain: "The commit message; Ctrl+S commits",
		Change: func() { v.drafted = v.message.Text(); v.Draft.Message = v.drafted },
	}
	if why == "" && !v.committing {
		commit := func() { v.commit(false) }
		d.Bind("ctrl+s", "commit", commit)
		field.Keys = map[string]func(){"ctrl+enter": commit} // where the terminal tells it from Enter
	}
	d.Ask("Commit message", field.Ctl())
	d.Gap()

	log := func(label string) *ui.Ctl { return ui.Link(label, func() { v.Shown = job.ID }) }
	switch {
	case staged == 0:
		d.Text(ui.Muted("Nothing staged yet."))
	case checked:
		how := "."
		if st.StagedCheck != nil {
			how = ": " + logic.BuiltText(*st.StagedCheck) + "."
		}
		d.Hang(ui.Paint(ui.Green, "✓"), ui.Paint(ui.Green, "Checks passed"+how))
	case checking(job):
		d.Flow(d.Spin(), "Checking the staged files…", log("Log"))
	case job != nil && job.State == "failed":
		d.Flow(ui.Err.Mark(), ui.Paint(ui.Red, "The checks failed."), log("Show the log"))
	case v.Light():
		d.Text(ui.Muted("Light mode: not checked here. Each machine builds it before it switches; Deployments shows how it went."))
	default:
		d.Note(ui.Warn, ui.Paint(ui.Yellow, "Not checked yet: run the checks before committing."))
	}

	more := ""
	if n := len(v.Selected); n > 0 {
		more = ", plus " + logic.Plural(n, "dry build")
	}
	label := "Commit"
	if v.committing {
		label = "Committing…"
	} else if staged > 0 {
		label += " " + logic.Plural(staged, "file")
	}
	d.Flow(
		ui.Button("Run checks", func() { v.CheckStaged() }).Off(staged == 0 || checking(job)).
			Hint("Runs flake check and a build of every machine they change"+more+" on the staged files; pick dry builds in Checks"),
		ui.ButtonAs(ui.Primary, label, func() { v.commit(false) }).Name("commit").Off(why != "" || v.committing))
	if why != "" && len(st.Files) > 0 {
		d.Text(ui.Muted(why))
	}
	if v.commitErr != "" {
		for i, l := range strings.Split(strings.TrimSpace(v.commitErr), "\n") {
			mark := ui.Err.Mark()
			if i > 0 {
				mark.Text = " "
			}
			d.Hang(mark, ui.Paint(ui.Red, l))
		}
	}
	if staged > 0 && written && !checked && !checking(job) && !v.committing && (!v.Light() || v.commitErr != "") {
		d.Flow(ui.Link("Commit without checks…", func() { v.commit(true) }))
	}
	if checked && !v.committing {
		v.try(d, staged, written)
	}
	d.Gap()
	v.fileList(d, staged)
}

// try offers one machine to try the change on first: one the check built, from
// the branch its comin follows.
func (v *changes) try(d *ui.Doc, staged int, written bool) {
	st := v.Status
	if staged == 0 && st.Ahead == 0 || st.StagedCheck == nil {
		return
	}
	on := logic.TryTargets(v.Overview, st.Branch, append(slices.Clone(st.StagedCheck.Built), st.StagedCheck.EvaluatedOnly...))
	if len(on) == 0 {
		return
	}
	at := max(0, slices.IndexFunc(on, func(m core.MachineDeployment) bool { return m.Host == v.tryHost }))
	label, what := "Try on "+on[at].Host, "the commits not pushed yet"
	var which *ui.Ctl
	if len(on) > 1 {
		label = "Try on it"
		which = ui.Choice("try-host", on[at].Host, func() {
			names := make([]string, len(on))
			for i, m := range on {
				names[i] = m.Host
			}
			if i := v.Pick("Machine to try on", names, at); i >= 0 {
				v.tryHost = names[i]
			}
		}).Hint("Machine to try on")
	}
	if v.Busy == "try" {
		label = "Pushing…"
	}
	if staged > 0 {
		what = "this, as a commit,"
	}
	d.Gap()
	d.Flow(ui.Muted("Or first"), which, ui.Button(label, func() { v.TryOnMachine(on[at]) }).Name("try").Off(v.Busy != "" || staged > 0 && !written).
		Hint("Push "+what+" to "+on[at].Testing+": comin deploys it on "+on[at].Host+" only, until you promote it or end the trial"))
}

func (v *changes) commit(force bool) {
	if v.committing {
		return
	}
	if force && !v.Confirm(app.Spec{
		Title: "Commit without checks?", OK: "Commit without checks", Danger: true,
		Message: "The staged files have no passing check, so the machines could get a configuration that does not build. Commit them anyway?",
	}) {
		return
	}
	v.committing, v.commitErr = true, ""
	msg := v.message.Trim()
	// A rollback, committed as it was staged, goes on to the push.
	rollback := v.Draft.PushTree != "" && v.Draft.PushTree == v.Status.StagedTree
	sha, err := v.API.Commit(msg, force)
	switch {
	case err == nil:
		v.Draft = app.Draft{}
		subject, _, _ := strings.Cut(msg, "\n")
		v.Toast(app.Toast{Kind: app.ToastOK, Title: "Committed", Text: logic.Short(sha) + " · " + subject, Actions: []app.Do{{Label: "View in History", Run: func() { v.Open(commitLink(sha)) }}}})
		v.LogVersion++
	case !api.Is(err, http.StatusUnauthorized):
		v.commitErr = err.Error()
		// Said in the box: no check, no message, a Nix file that does not parse.
		if !api.Is(err, http.StatusPreconditionFailed) && !api.Is(err, http.StatusBadRequest) && !api.Is(err, http.StatusUnprocessableEntity) {
			v.Report(err, "Commit failed")
		}
	}
	v.committing = false
	v.RefreshStatus()
	if err == nil && rollback {
		v.PullOrPush("push")
	}
}

// words name git's status letters, each in its colour.
var words = map[string]struct {
	word string
	tone ui.Color
}{"?": {"New", ui.Green}, "A": {"New", ui.Green}, "M": {"Edited", ui.Yellow}, "D": {"Deleted", ui.Red}, "R": {"Renamed", ui.Accent}}

// box is the mark of what is staged all, partly or not at all.
func box(all, some bool) ui.Span {
	switch {
	case all:
		return ui.Paint(ui.Accent, "[x]")
	case some:
		return ui.Paint(ui.Accent, "[-]")
	}
	return ui.Muted("[ ]")
}

func (v *changes) fileList(d *ui.Doc, staged int) {
	files := v.Status.Files
	all := len(files) > 0
	var unstaged []string
	for _, f := range files {
		all = all && f.Staged != "" && f.Unstaged == ""
		if f.Unstaged != "" {
			unstaged = append(unstaged, f.Path)
		}
	}
	stage := func(all bool, paths ...string) func() {
		return func() {
			v.Act(func() error {
				if all {
					return v.API.Unstage(paths)
				}
				return v.API.Stage(paths)
			})
		}
	}
	hint := "Stage everything"
	if all {
		hint = "Unstage everything"
	}
	d.Flow(ui.LinkOn(ui.L(box(all, staged > 0), " ", ui.Strong("Files")), stage(all, []string{}...)).Name("all").Off(len(files) == 0).Hint(hint),
		ui.Muted(fmt.Sprint(len(files))), ui.Muted(fmt.Sprintf("· %d staged", staged)))
	d.Flow(ui.Button("Discard all…", func() { v.discard(unstaged) }).Off(len(unstaged) == 0).Hint("Discard every unstaged change"),
		ui.Button("Refresh", v.RefreshStatus).Hint("Refresh the file list"))
	if len(files) == 0 {
		d.Text(ui.Muted("Nothing to commit: the working copy matches the last commit."))
	}
	for _, f := range files {
		d.In(f.Path, func() {
			full := f.Staged != "" && f.Unstaged == ""
			kind, ok := words[f.Unstaged]
			if f.Unstaged == "" {
				kind, ok = words[f.Staged]
			}
			if !ok {
				kind.word, kind.tone = "Changed", ui.Yellow
			}
			hint, from := "Stage "+f.Path, f.Path
			if full {
				hint = "Unstage " + f.Path
			}
			if f.From != "" {
				from = f.From + " → " + f.Path
			}
			undo := any("  ")
			if f.Unstaged != "" {
				undo = ui.LinkOn(ui.L(ui.Paint(ui.Accent, "↶ ")), func() { v.discard([]string{f.Path}) }).Name("discard").Hint("Discard the unstaged changes in " + f.Path)
			}
			p := strings.TrimSuffix(f.Path, "/")
			d.Flow(ui.LinkOn(ui.L(box(full, f.Staged != "")), stage(full, f.Path)).Name("stage").Hint(hint),
				ui.LinkOn(ui.L(ui.Code(logic.Base(p)), " ", ui.Muted(logic.Dir(p))).Pad(d.W-15), func() { v.show(f.Path) }).Name("show").Hint("Show the changes of "+from),
				ui.L(ui.Paint(kind.tone, kind.word)).Pad(7), undo)
		})
	}
}

func (v *changes) discard(paths []string) {
	what := fmt.Sprintf("all %d files with unstaged changes", len(paths))
	if len(paths) == 1 {
		what = paths[0]
	}
	if v.Confirm(app.Spec{
		Title: "Discard changes", OK: "Discard", Danger: true,
		Message: "Discard the unstaged changes in " + what + "? New files are deleted. This cannot be undone.",
	}) {
		v.Act(func() error { return v.API.Discard(paths) })
	}
}
