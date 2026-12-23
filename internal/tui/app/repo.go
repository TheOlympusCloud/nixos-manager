package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// NoRemote says why pull and push cannot work, "" when they can.
func (a *App) NoRemote() string {
	if a.Info != nil && a.Info.Remote == "" {
		return "No remote is configured: connect the Forgejo repository in Settings."
	}
	return ""
}

// Light says whether the server is in light mode: it checks nothing before a commit or a push.
func (a *App) Light() bool { return a.Info != nil && a.Info.Light }

// Branch is the branch the working copy is on.
func (a *App) Branch() string {
	if a.Status != nil && a.Status.Branch != "" {
		return a.Status.Branch
	}
	if a.Info != nil {
		return a.Info.Branch
	}
	return ""
}

// sentence is s as a sentence: a capital first, a full stop last.
func sentence(s string) string {
	s = capital(s)
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".?!") {
		s += "."
	}
	return s
}

func capital(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// FetchDiff waits for the comparison of two evaluations: the working copy with
// the last commit; with rev, that commit with its parent; with pushed, the last
// commit with what is pushed. computing is called when it takes an evaluation.
func (a *App) FetchDiff(rev string, pushed bool, computing func(), alive func() bool) (*logic.ModelDiff, error) {
	for try := 0; try < 6 && alive(); try++ {
		r, err := a.API.ModelDiff(rev, pushed)
		if err != nil {
			return nil, err
		}
		if r.State == "ready" {
			return &r, nil
		}
		computing()
		lost := false
		for _, job := range r.Jobs {
			lost = a.WaitJob(job) == "" || lost
		}
		if lost && !a.Sleep(1500*time.Millisecond) { // a stream broke: do not spin
			break
		}
	}
	return nil, nil
}

// pushDialog asks before a push: it deploys, so it shows what changes on each machine.
func (a *App) pushDialog(branch string) (ok, full bool) {
	var diff Res[*logic.ModelDiff]
	computing := false
	impact := func(d *ui.Doc) {
		diff.Load(a, "pushed", func() (*logic.ModelDiff, error) {
			r, err := a.FetchDiff("", true, func() { computing = true }, func() bool { return len(a.dialogs) > 0 })
			computing = false
			return r, err
		})
		if diff.Err != nil {
			d.Note(ui.Err, diff.Err.Error())
			return
		}
		a.Impact(d, Impact{Key: "push", Diff: diff.Val, Computing: computing, Push: true})
	}
	s := Spec{
		Title: "Push " + branch + "?", OK: "Push", Wide: true, Body: impact,
		Message: "The machines deploy what is pushed. Each one gets this, compared with what is pushed now.",
	}
	if a.Light() { // it takes evaluating the fleet here: only when this push is checked here
		s.Message = "Light mode: this server does not check it. Each machine evaluates and builds what it pulls before it switches, keeps the system it runs when that fails, and reports how it went in Deployments."
		s.Body = func(d *ui.Doc) {
			d.Flow(ui.Check("Check this push here first, as in full mode", full, func() { full = !full }))
			d.Indent(4, func(d *ui.Doc) {
				d.Text(ui.Muted("Refused unless the commit passed a check of every machine it changes."))
			})
			if full {
				d.Gap()
				impact(d)
			}
		}
	}
	ok = a.Confirm(s)
	return ok, full
}

// PullOrPush syncs with the remote; a push deploys.
func (a *App) PullOrPush(kind string) {
	if a.Busy != "" {
		return
	}
	push := kind == "push"
	if why := a.NoRemote(); why != "" {
		a.Toast(Toast{Title: "Cannot " + kind, Text: why, Actions: []Do{{"Open Settings", func() { a.Open("settings/forgejo") }}}})
		return
	}
	full := false // light mode, but this push is checked here
	if st := a.Status; push && !(st != nil && st.Upstream != "" && st.Ahead == 0) {
		branch := "this branch"
		if st != nil && st.Branch != "" {
			branch = st.Branch
		}
		ok, checked := a.pushDialog(branch)
		if !ok || a.Busy != "" {
			return
		}
		full = checked
	}
	a.Busy = kind
	defer func() {
		a.Busy = ""
		a.Refresh()
		a.LogVersion++
	}()
	var out string
	var err error
	if push {
		// 412: the commit was never checked as a whole, or not against what is pushed now; the server says which.
		if out, err = a.API.Push(false, full); api.Is(err, http.StatusPreconditionFailed) {
			if out, err = a.pushUnchecked(capital(err.Error()), full); out == "" && err == nil {
				return
			}
		}
	} else {
		out, err = a.API.Pull()
	}
	if err != nil {
		if !isLoggedOut(err) {
			a.Alert(Spec{Title: capital(kind) + " failed", Pre: err.Error(), Wide: true})
		}
		return
	}
	t := Toast{Kind: ToastOK, Title: "Pulled", Text: lastLines(out, 2)}
	if t.Text == "" {
		t.Text = "Already up to date."
	}
	if push {
		t.Title, t.Actions = "Pushed", []Do{{"Watch in Deployments", func() { a.Open("deployments") }}}
		if lastLines(out, 2) == "" {
			t.Text = "Pushed."
		}
	}
	a.Toast(t)
}

// pushUnchecked is what follows a push the server refused for want of a check:
// "", nil when nothing was pushed.
func (a *App) pushUnchecked(why string, full bool) (string, error) {
	if full { // this push was to be checked here: offer the check, not an unchecked push
		clean := a.Status == nil || len(a.Status.Files) == 0 // then the check is of the commit to push
		s := Spec{Title: "Check this push first", OK: "Open Changes", Message: why + ". The check runs on what is staged, and the working copy has changes: commit or discard them in Changes first."}
		if clean {
			s.OK, s.Message = "Run the checks", why+". Run the checks on it now; once they pass, push again with “Check this push here first”."
		}
		if a.Confirm(s) {
			a.Open("changes")
			if clean {
				a.Go(func() { a.CheckStaged() })
			}
		}
		return "", nil
	}
	if !a.Confirm(Spec{
		Title: "Push an unchecked commit?", OK: "Push unchecked", Danger: true,
		Message: why + ". Pushed anyway, it deploys unchecked: a machine it changes may fail to build it.",
	}) {
		return "", nil
	}
	out, err := a.API.Push(true, false)
	if out == "" && err == nil {
		out = "Pushed."
	}
	return out, err
}

func lastLines(s string, n int) string {
	lines := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' })
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

// unsaved refuses to go on while a file open in Code has unsaved edits.
func (a *App) unsaved(before string) bool {
	if len(a.DirtyFiles()) == 0 {
		return false
	}
	a.Toast(Toast{Kind: ToastError, Text: "Save or close the files with unsaved edits before " + before + "."})
	return true
}

// repoAction runs fn as the repository action under way, then reads everything it may have changed.
func (a *App) repoAction(kind string, fn func()) {
	a.Busy = kind
	fn()
	a.Busy = ""
	a.All(a.Refresh, a.LoadDeployments)
	a.LogVersion++
}

// conflict shows a refusal (409) with what to do about it.
func (a *App) conflict(title, reason, what string) {
	if a.Status != nil && len(a.Status.Files) > 0 {
		n, them := len(a.Status.Files), "them"
		if n == 1 {
			them = "it"
		}
		a.Alert(Spec{Title: title, Message: "The working copy has " + logic.Plural(n, "changed file") + ". Commit or discard " + them + " in Changes first, then " + what + " again."})
		return
	}
	first, rest, _ := strings.Cut(reason, "\n")
	a.Alert(Spec{Title: title, Message: first + " Make the change by hand in Code instead.", Pre: strings.TrimSpace(rest)})
}

// RevertCommit stages the inverse of a commit and goes to Changes with a message ready.
func (a *App) RevertCommit(sha, subject string) {
	short := logic.Short(sha)
	if !a.Confirm(Spec{
		Title: "Revert this commit?", OK: "Stage the revert",
		Message: "This stages the opposite of " + short + " “" + subject + "” in the working copy. Nothing is committed: review it in Changes, run the checks, then commit.",
	}) {
		return
	}
	a.repoAction("revert", func() {
		err := a.API.Revert(sha, "")
		switch {
		case err == nil:
			a.Draft.Message = "Revert \"" + subject + "\"\n\nThis reverts commit " + sha + "."
			a.Toast(Toast{Kind: ToastOK, Title: "Revert staged", Text: "The revert of " + short + " is staged. Check and commit it here."})
			a.Open("changes")
		case api.Is(err, http.StatusConflict):
			a.conflict("Cannot revert", err.Error(), "revert")
		default:
			a.Report(err, "Revert failed")
		}
	})
}

// MergeBranch stages everything a branch changes on the current one as one
// change, with the suggested message in the commit box.
func (a *App) MergeBranch(branch, into string) {
	if a.unsaved("merging") {
		return
	}
	if a.Confirm(Spec{
		Title: "Merge " + branch + " into " + into + "?", OK: "Stage the merge",
		Message: "Everything " + branch + " changes is staged on " + into + " as one change. Nothing is committed: review it in Changes, run the checks, then commit.",
	}) {
		a.stageMerge(branch, into, false)
	}
}

// PromoteTrial stages a machine's testing branch on its main branch, to check, commit and push.
func (a *App) PromoteTrial(m core.MachineDeployment) {
	if m.Testing == "" || a.unsaved("promoting") {
		return
	}
	if a.Confirm(Spec{
		Title: "Promote the trial on " + m.Host + " to " + m.Main + "?", OK: "Switch and stage",
		Message: "This switches to " + m.Main + " and stages everything " + m.Testing + " changes as one change. Nothing is committed: run the checks, commit, then push, and every machine the change touches gets it.",
	}) {
		a.stageMerge(m.Testing, m.Main, true)
	}
}

func (a *App) stageMerge(branch, into string, switchFirst bool) {
	a.repoAction("merge", func() {
		var msg string
		var err error
		if switchFirst {
			err = a.API.SwitchBranch(into)
		}
		if err == nil {
			msg, err = a.API.Merge(branch)
		}
		switch {
		case err == nil:
			a.Draft.Message = msg
			a.Toast(Toast{Kind: ToastOK, Title: "Merge staged", Text: branch + " is staged on " + into + ". Check and commit it here."})
			a.Open("changes")
		case api.Is(err, http.StatusConflict):
			a.conflict("Cannot merge", err.Error(), "merge")
		case api.Is(err, http.StatusBadRequest) && strings.Contains(err.Error(), "nothing"):
			a.Toast(Toast{Title: "Nothing to merge", Text: into + " already has everything from " + branch + "."})
		case api.Is(err, http.StatusNotFound):
			a.Toast(Toast{Kind: ToastError, Title: "Merge failed", Text: "There is no branch named " + branch + " any more."})
		default:
			a.Report(err, "Merge failed")
		}
	})
}

// TryOnMachine tries what is staged, or the unpushed commits, on one machine:
// the server commits it on the machine's testing branch and pushes that.
func (a *App) TryOnMachine(m core.MachineDeployment) {
	if a.Busy != "" || m.Testing == "" || a.unsaved("trying them") {
		return
	}
	what := "the commits not pushed yet"
	if a.Status != nil {
		for _, f := range a.Status.Files {
			if f.Staged != "" {
				what = "the staged changes"
			}
		}
	}
	if !a.Confirm(Spec{
		Title: "Try on " + m.Host + "?", OK: "Try on " + m.Host,
		Message: fmt.Sprintf("This commits %s on %s, on top of %s, and pushes it: comin deploys it on %s only, with switch-to-configuration test, so a reboot brings back what %s gave it. This console then works on %s, where you try more, promote it to %s or end the trial.", what, m.Testing, m.Main, m.Host, m.Main, m.Testing, m.Main),
	}) || a.Busy != "" {
		return
	}
	a.repoAction("try", func() {
		msg := strings.TrimSpace(a.Draft.Message)
		t, err := a.API.TryOn(m.Host, msg, false)
		if api.Is(err, http.StatusConflict) && strings.HasSuffix(err.Error(), "replace it?") {
			if !a.Confirm(Spec{
				Title: "Replace the trial on " + m.Host + "?", OK: "Replace it", Danger: true,
				Message: sentence(strings.TrimSuffix(err.Error(), ": replace it?")) + " Replacing it drops those changes from " + m.Testing + ".",
			}) {
				return
			}
			t, err = a.API.TryOn(m.Host, msg, true)
		}
		if err != nil {
			if !isLoggedOut(err) {
				a.Alert(Spec{Title: "Cannot try on " + m.Host, Message: sentence(err.Error())})
			}
			return
		}
		a.Draft.Message = ""
		a.Toast(Toast{Kind: ToastOK, Title: "Trying on " + m.Host, Text: logic.Short(t.Commit) + " is on " + t.Branch + ": comin deploys it on " + m.Host + " within a few minutes."})
		a.Open("changes")
	})
}

// EndTrial points a machine's testing branch back at its main branch, which
// comin deploys; this console goes back too when it is on it.
func (a *App) EndTrial(m core.MachineDeployment) {
	if a.Busy != "" || m.Testing == "" {
		return
	}
	here, back := a.Status != nil && a.Status.Branch == m.Testing, ""
	if here {
		back = " This console goes back to " + m.Main + "; the trial's commits stay on its " + m.Testing + " branch."
	}
	if !a.Confirm(Spec{
		Title: "End the trial on " + m.Host + "?", OK: "End the trial", Danger: true,
		Message: m.Testing + " is pointed back at the last commit of " + m.Main + " on the remote, so comin switches " + m.Host + " back to what " + m.Main + " gives it." + back,
	}) || a.Busy != "" {
		return
	}
	a.repoAction("end", func() {
		msg, err := a.API.EndTrial(m.Host)
		if err != nil {
			a.Report(err, "Cannot end the trial on "+m.Host)
			return
		}
		a.Toast(Toast{Kind: ToastOK, Title: "Trial ended", Text: msg})
		if here {
			a.Report(a.API.SwitchBranch(m.Main), "Still on "+m.Testing+": commit or discard its changes, then switch to "+m.Main)
		}
	})
}

// RollBack brings a machine whose deployment failed back: it reverts the
// commits since the one it runs and starts the checks, to commit and push.
func (a *App) RollBack(m core.MachineDeployment) {
	light := a.Light() // the machines validate the revert: no check here
	r := logic.RollbackOf(m, light)
	if r == nil || a.Busy != "" {
		return
	}
	if a.Status == nil || a.Status.Branch != m.Main {
		a.Alert(Spec{Title: "Cannot revert here", Message: "Switch to " + m.Main + " first: the revert goes on the branch comin deploys to " + m.Host + "."})
		return
	}
	s := Spec{Title: r.Label + "?", Message: r.Question, Pre: r.List, OK: "Revert and check", Wide: r.List != ""}
	if light {
		s.OK = "Revert"
	}
	if !a.Confirm(s) || a.Busy != "" {
		return
	}
	a.repoAction("revert", func() {
		err := a.API.Revert(r.Rev, r.Since)
		switch {
		case err == nil:
			a.Draft.Message = r.Message
			a.Refresh()
			if a.Status != nil {
				a.Draft.PushTree = a.Status.StagedTree
			}
			a.Open("changes")
			if !light {
				a.Go(func() { a.CheckStaged() })
			}
		case api.Is(err, http.StatusConflict) && !strings.Contains(err.Error(), "pull first"):
			a.conflict("Cannot revert", err.Error(), "revert")
		case api.Is(err, http.StatusConflict):
			a.Alert(Spec{Title: "Cannot revert", Message: sentence(err.Error())})
		default:
			a.Report(err, "Revert failed")
		}
	})
}

// ---- branches ----

// SwitchTo switches the working copy to a branch.
func (a *App) SwitchTo(branch string) {
	if dirty := a.DirtyFiles(); len(dirty) > 0 {
		a.Toast(Toast{Kind: ToastError, Text: "Save or close unsaved files before switching branch (" + strings.Join(dirty, ", ") + ")."})
		return
	}
	a.repoAction("switch", func() {
		if err := a.API.SwitchBranch(branch); err != nil {
			a.Report(err, "Cannot switch to "+branch)
			return
		}
		a.Toast(Toast{Kind: ToastOK, Text: "Switched to " + branch})
	})
}

// CreateBranch creates a branch from HEAD and switches to it.
func (a *App) CreateBranch(name string) bool {
	ok := false
	a.repoAction("branch", func() {
		err := a.API.CreateBranch(name)
		if ok = err == nil; !ok {
			a.Report(err, "Cannot create "+name)
			return
		}
		a.Toast(Toast{Kind: ToastOK, Text: "Created and switched to " + name})
	})
	return ok
}

// DeleteBranch deletes a branch, once confirmed; twice when that drops commits.
func (a *App) DeleteBranch(name string) {
	remote := false
	if !a.Confirm(Spec{
		Title: "Delete " + name, Message: "The branch " + name + " goes from this console.", OK: "Delete", Danger: true,
		Body: func(d *ui.Doc) {
			d.Flow(ui.Check("Also delete it on the remote, if it is there", remote, func() { remote = !remote }))
		},
	}) {
		return
	}
	a.repoAction("branch", func() {
		del, err := a.API.DeleteBranch(name, remote, false)
		if e, ok := err.(*api.Error); ok && e.Status == http.StatusConflict {
			var refused core.BranchDeleted
			if json.Unmarshal(e.Body, &refused) == nil && len(refused.Dropped) > 0 {
				var lines []string
				for _, c := range refused.Dropped {
					lines = append(lines, c.Short+" "+c.Subject)
				}
				if refused.More > 0 {
					lines = append(lines, fmt.Sprintf("and %d more", refused.More))
				}
				if !a.Confirm(Spec{
					Title: "Drop the commits of " + name + "?", OK: "Delete it with them", Danger: true, Pre: strings.Join(lines, "\n"),
					Message: name + " has commits that no branch the machines deploy has. Deleting it drops them:",
				}) {
					return
				}
				del, err = a.API.DeleteBranch(name, remote, true)
			}
		}
		if err != nil {
			a.Report(err, "Cannot delete "+name)
			return
		}
		t := Toast{Kind: ToastOK, Text: "Deleted " + name}
		if del.Remote {
			t.Text += ", here and on the remote"
		}
		a.Toast(t)
	})
}

// BranchMenu switches, creates, merges and deletes branches.
func (a *App) BranchMenu() {
	var branches []string
	loading := true
	name := &ui.Input{}
	dlg := &Dialog{Title: "Local branches", Kind: ui.Square, W: 76}
	then := func(fn func()) func() { return func() { dlg.Close(); fn() } }
	create := func() {
		if n := name.Trim(); n != "" {
			dlg.Close()
			a.CreateBranch(n)
		}
	}
	dlg.Draw = func(d *ui.Doc) {
		if loading {
			d.Busy("Reading the branches…")
		}
		current := a.Branch()
		for _, b := range branches {
			if b == current {
				d.Line(ui.Paint(ui.Accent, "✓ "), ui.Strong(b))
				continue
			}
			d.Row(ui.Row{
				Key: b, Text: ui.L("  ", b), Hint: "Switch to " + b, Do: then(func() { a.SwitchTo(b) }),
				Items: []any{
					ui.Button("Merge into "+current, then(func() { a.MergeBranch(b, current) })).Hint("Stage everything " + b + " changes on " + current + ", as one change to review and commit"),
					ui.Button("Delete", then(func() { a.DeleteBranch(b) })),
				},
			})
		}
		if len(branches) > 1 {
			d.Gap()
			d.Text(ui.Muted("Merging stages the branch as one change on " + current + "; you review, check and commit it in Changes."))
		}
		d.Rule()
		d.Ask("New branch from HEAD", ui.Field{In: name, Name: "new", W: min(40, d.W-12), Hint: "branch-name", Enter: create}.Ctl(), ui.Button("Create", create).Off(name.Trim() == ""))
	}
	a.Go(func() {
		r, err := a.API.Branches()
		loading, branches = false, r.Branches
		if err != nil {
			dlg.Close()
			a.Report(err, "")
		}
	})
	a.Show(dlg)
}
