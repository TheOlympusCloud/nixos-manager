package repo

import (
	"fmt"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type changes struct {
	*app.App
	side   string // commit or checks
	shown  string // the job the side was last turned to
	linked string // the commit whose check a link asked for

	// What is compared follows the working copy and the history: at counts their states.
	status   *core.Status
	log, at  int
	impact   comparison
	files    app.Res[[]app.DiffFile]
	settings app.Res[map[string][]logic.SettingChange]
	last     app.Res[*core.Commit]

	message    *ui.Input
	drafted    string // the draft the field was last filled from, or wrote
	committing bool
	commitErr  string
	tryHost    string
}

func (v *changes) Draw(d *ui.Doc) {
	if v.Status == nil {
		d.Busy("Reading the working copy…")
		return
	}
	v.follow()
	wide := split(d)
	side := func(d *ui.Doc) {
		title := "Commit"
		if v.side == "checks" {
			title = "Checks"
		}
		d.Frame(ui.Frame{Title: title, H: height(d, wide)}, func(d *ui.Doc) {
			d.Tabs([]ui.Tab{{ID: "commit", Label: "Commit", Count: len(v.Status.Files)}, {ID: "checks", Label: "Checks"}}, v.side, func(id string) { v.side = id })
			if v.side == "checks" {
				part(d, wide, "checks", v.checks)
			} else {
				part(d, wide, "commit", v.commitBox)
			}
		})
	}
	page := func(d *ui.Doc) {
		if job := v.job(); job != "" {
			d.Flow(ui.Button("‹ Back to the changes", func() { v.Shown = "" }))
			d.Gap()
			v.JobLog(d, job, d.Left(18)-10, false)
			return
		}
		part(d, wide, "page", v.page)
	}
	if !wide {
		if v.job() == "" { // a log has the screen for itself
			side(d)
			d.Gap()
		}
		page(d)
		return
	}
	d.Columns(0, ui.Col{W: 46, Draw: side}, ui.Col{Share: 1, Draw: page})
}

// job is the check whose log replaces the changes until it is closed, or "".
func (v *changes) job() string {
	for _, j := range v.Jobs {
		if j.ID == v.Shown && j.Kind != "check" { // another view's
			return ""
		}
	}
	return v.Shown
}

// follow turns to what a link or an action asks for, and asks again for what
// is shown when the working copy or the history changed.
func (v *changes) follow() {
	if job := v.job(); job != v.shown {
		if v.shown = job; job != "" {
			v.side = "checks"
		}
	}
	// changes?check=<commit>, from Health and from Forgejo's commit statuses: that commit's newest check.
	if sha := v.Route.Query.Get("check"); sha != "" {
		if v.linked != sha {
			v.linked, v.side = sha, "checks"
		}
		if j := logic.CheckOf(v.Jobs, sha); j != nil { // else Checks lists the recent ones
			id := j.ID
			v.Later(func() {
				v.Shown = id
				v.Replace("changes")
			})
		}
	}
	if v.Status != v.status || v.LogVersion != v.log {
		v.status, v.log = v.Status, v.LogVersion
		v.at++
	}
	files, key := v.Status.Files, fmt.Sprint(v.at)
	v.impact.load(v.App, key, "", func() bool { return v.Current() == v })
	v.files.Load(v.App, key, v.loadFiles)
	v.settings.Load(v.App, key, func() (map[string][]logic.SettingChange, error) {
		var paths, added, deleted []string
		for _, f := range files {
			paths = append(paths, f.Path)
			if f.Staged == "A" || f.Staged == "?" || f.Staged == "" && f.Unstaged == "?" {
				added = append(added, f.Path)
			}
			if f.Unstaged == "D" || f.Unstaged == "" && f.Staged == "D" {
				deleted = append(deleted, f.Path)
			}
		}
		return settings(v.App, "HEAD", "", paths, added, deleted), nil
	})
	if len(files) == 0 {
		v.last.Load(v.App, key, func() (*core.Commit, error) {
			cs, err := v.API.Log("", 1, "")
			if err != nil || len(cs) == 0 {
				return nil, err
			}
			return &cs[0], nil
		})
	}
}

// loadFiles reads the staged and the unstaged changes into one list; a file
// with both has two parts.
func (v *changes) loadFiles() ([]app.DiffFile, error) {
	var texts [2]string
	var errs [2]error
	v.All(func() { texts[0], errs[0] = v.API.Diff(true, "") }, func() { texts[1], errs[1] = v.API.Diff(false, "") })
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return bothParts(texts[0], texts[1]), nil
}

func bothParts(staged, unstaged string) []app.DiffFile {
	a, b := app.DiffFiles(staged, ""), app.DiffFiles(unstaged, "")
	for i := range a {
		if j := slices.IndexFunc(b, func(f app.DiffFile) bool { return f.Path == a[i].Path }); j >= 0 {
			a[i].Tag, b[j].Tag = "Staged part", "Unstaged part"
		}
	}
	out := append(a, b...)
	slices.SortStableFunc(out, func(x, y app.DiffFile) int { return strings.Compare(x.Path, y.Path) })
	return out
}

// show goes to a file's changes on the page.
func (v *changes) show(path string) {
	v.Shown = ""
	for _, f := range v.files.Val {
		if f.Path == path {
			v.GoTo("file:" + f.Path + f.Tag)
			return
		}
	}
}

func (v *changes) page(d *ui.Doc) {
	files := v.Status.Files
	sub := ui.L("The working copy matches the last commit.")
	if n := len(files); n > 0 {
		sub = ui.L(fmt.Sprintf("%s, %d staged", logic.Plural(n, "changed file"), len(v.staged())))
		if v.files.Ready {
			adds, dels := 0, 0
			for _, f := range v.files.Val {
				adds, dels = adds+f.Adds, dels+f.Dels
			}
			sub = append(sub, ui.L(" · ", ui.Paint(ui.Green, fmt.Sprintf("+%d", adds)), " ", ui.Paint(ui.Red, fmt.Sprintf("−%d", dels)), " lines")...)
		}
	}
	d.Title("Changes", sub)
	if m := logic.TrialOf(v.Overview, v.Status.Branch); m != nil {
		v.trial(d, *m)
	}

	d.Section("On the machines")
	switch {
	case len(files) == 0:
		d.Hang(ui.Paint(ui.Green, "✓"), "No machine changes.")
	case v.impact.Err != nil && v.impact.Val == nil:
		d.Note(ui.Err, v.impact.Err.Error())
	default:
		v.Impact(d, app.Impact{Key: "working", Diff: v.impact.Val, Computing: v.impact.computing, Settings: v.settings.Val, Quiet: "The changed files do not change what any machine runs."})
	}

	d.Section("Files")
	switch {
	case v.files.Err != nil:
		d.Note(ui.Err, v.files.Err.Error())
	case !v.files.Ready:
		d.Busy("Reading the changes…")
	case len(v.files.Val) > 0:
		v.Diff(d, "working", v.files.Val)
	default:
		d.Frame(ui.Frame{}, func(d *ui.Doc) {
			d.Text("No file differs from the last commit.")
			if c := v.last.Val; c != nil && len(files) == 0 {
				d.Flow(ui.Muted("Last commit:"), ui.Link(c.Subject, func() { v.Open(commitLink(c.SHA)) }).Name("last"), ui.Muted("· "+c.Short+" · "+logic.AgoISO(c.Date, v.Now())))
			}
		})
	}
}

// trial is, on a machine's testing branch, what that machine does with it, and the way out.
func (v *changes) trial(d *ui.Doc, m core.MachineDeployment) {
	why := ""
	if len(v.Status.Files) > 0 {
		why = "Commit or discard the changes first."
	} else if v.Status.Upstream != "" && v.Status.Ahead > 0 {
		why = "Push first: " + m.Host + " has not tried " + logic.Plural(v.Status.Ahead, "commit") + " yet."
	}
	state := logic.StateDetail(m)
	if m.Branch != m.Testing {
		state = fmt.Sprintf("comin ignores %s now: it is not on top of %s on the remote, so %s follows %s. Promote it, or try again from %s.", m.Testing, m.Main, m.Host, m.Main, m.Main)
	}
	d.Section("Trying on " + m.Host)
	d.Frame(ui.Frame{}, func(d *ui.Doc) {
		d.Text(ui.Muted("What is pushed to "), ui.Code(m.Testing), ui.Muted(" deploys on "+m.Host+" only, with switch-to-configuration test: a reboot brings back what "), ui.Code(m.Main), ui.Muted(" gave it."))
		d.Gap()
		d.Flow(append(v.DeployBadges(m), ui.Link(m.Host, func() { v.Open(app.MachineLink(m.Host)) }))...)
		d.Text(state)
		if m.Failure != nil && m.Failure.Error != "" {
			d.Pre(logic.Excerpt(m.Failure.Error), ui.Red)
		}
		d.Gap()
		d.Flow(
			ui.ButtonAs(ui.Primary, "Promote to "+m.Main, func() { v.PromoteTrial(m) }).Name("promote").Off(why != "" || v.Busy != "").
				Hint("Switch to "+m.Main+" and stage "+m.Testing+" as one change, to check, commit and push"),
			ui.Button("End the trial", func() { v.EndTrial(m) }).Off(v.Busy != "").
				Hint("Point "+m.Testing+" back at "+m.Main+", so comin switches "+m.Host+" back to it"))
		if why != "" {
			d.Text(ui.Muted(why))
		}
	})
}
