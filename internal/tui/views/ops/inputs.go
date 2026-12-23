package ops

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type inputs struct {
	*app.App
	started string // the control that started the job under way: "lock", "all" or an input
	hideLog bool
	status  *core.Status // the working copy diff is about
	diff    app.Res[*logic.ModelDiff]
	// computing: the comparison takes an evaluation.
	computing bool
	scheduled scheduled
}

// Inputs is the flake's inputs and their updates.
func Inputs(a *app.App) app.View {
	v := &inputs{App: a}
	v.scheduled = scheduled{App: a, view: v}
	return v
}

func (v *inputs) Draw(d *ui.Doc) { v.Gate(d, func() { v.page(d) }) }

func (v *inputs) page(d *ui.Doc) {
	in := v.Model.Inputs
	job := v.job()
	running := job != nil && active(job.State)
	d.Title("Inputs", logic.Plural(len(in), "flake input")+" every machine is built from, as locked in flake.lock",
		v.starter("lock", "Lock", "Locking…", ui.Normal, running, core.JobRequest{Kind: "lock"}).Hint("nix flake lock: add inputs declared in flake.nix to flake.lock, without updating the others"),
		v.starter("all", "Update all", "Updating…", ui.Primary, running || len(in) == 0, core.JobRequest{Kind: "update"}).Hint("nix flake update: move every input to its newest revision"))
	if len(in) > 0 {
		v.table(d, in, running)
	} else {
		d.Frame(ui.Frame{Kind: ui.Dash, Title: "No inputs locked"}, func(d *ui.Doc) {
			d.Text("The flake has no ", ui.Code("flake.lock"), " yet, or no inputs. Declare inputs in ", ui.Code("flake.nix"), ", then lock them.")
			d.Flow(v.starter("first", "Lock the flake", "Locking…", ui.Primary, running, core.JobRequest{Kind: "lock"}))
		})
	}
	d.Gap()
	var cols []ui.Col
	if job != nil {
		cols = append(cols, ui.Col{Share: 1, Draw: func(d *ui.Doc) { v.jobCard(d, *job, running) }})
	}
	if len(in) > 0 {
		cols = append(cols, ui.Col{Share: 1, Draw: v.scheduled.Draw})
	}
	if len(cols) > 0 {
		d.Columns(122, cols...)
	}
	v.changes(d)
}

func active(state string) bool { return state == "queued" || state == "running" }

// job is the input job on screen: the one asked to be shown, else the latest lock or update.
func (v *inputs) job() *core.JobInfo {
	of := func(j core.JobInfo) bool { return j.Kind == "update" || j.Kind == "lock" }
	i := slices.IndexFunc(v.Jobs, func(j core.JobInfo) bool { return j.ID == v.Shown && of(j) })
	if i < 0 {
		i = slices.IndexFunc(v.Jobs, of)
	}
	if i < 0 {
		return nil
	}
	return &v.Jobs[i]
}

// starter is a button that starts a job. The one that did stays in place, and
// keeps the focus, while the job runs; the others are off.
func (v *inputs) starter(name, label, busy string, look ui.Look, off bool, req core.JobRequest) *ui.Ctl {
	mine := off && v.started == name
	if mine {
		label = busy
	}
	return ui.ButtonAs(look, label, func() {
		if mine {
			return
		}
		v.started, v.hideLog = name, false
		if id := v.StartJob(req); id != "" {
			v.WaitJob(id)
			v.RefreshJobs()
		}
		v.started = ""
	}).Name(name).Off(off && !mine)
}

var githubURL = regexp.MustCompile(`^github:([^/]+)/([^/]+)(?:/(.+))?$`)

// github is an input's repository there, and the page of its branch; "" for any other source.
func github(i core.Input) (repo, page string) {
	m := githubURL.FindStringSubmatch(i.URL)
	if m == nil {
		return "", ""
	}
	repo = "https://github.com/" + m[1] + "/" + m[2]
	if m[3] == "" {
		return repo, repo
	}
	return repo, repo + "/tree/" + m[3]
}

// staleness is how an input's age reads: over 30 days a warning, over 60 outdated.
func staleness(i core.Input, now time.Time) ui.Tone {
	switch days := logic.Days(i.LastModified, now); {
	case i.LastModified == 0 || i.Pinned != "" || days <= 30:
		return ui.Off
	case days <= 60:
		return ui.Warn
	}
	return ui.Err
}

func (v *inputs) table(d *ui.Doc, in []core.Input, running bool) {
	now := v.Now()
	var rows []ui.Cells
	held := false
	for _, i := range in {
		repo, page := github(i)
		row := ui.Row{Key: i.Name}
		if page != "" {
			row.Do, row.Hint = func() { v.OpenURL(page) }, "Open "+i.URL+" on GitHub"
		}
		source := i.URL
		if source == "" {
			source = i.Type
		}
		rev, updated := ui.L(ui.Muted("not locked")), ui.L()
		if i.Rev != "" {
			rev = ui.L(logic.Short(i.Rev))
			if repo != "" {
				row.Items = append(row.Items, ui.Link("Commit ↗", func() { v.OpenURL(repo + "/commit/" + i.Rev) }).Hint("This revision on GitHub"))
			}
			row.Items = append(row.Items, ui.Link("Copy", func() { v.Copy(i.Rev, "the full revision of "+i.Name) }).Hint("Copy the full revision of "+i.Name))
		}
		if at := time.Unix(i.LastModified, 0); i.LastModified != 0 {
			tone := staleness(i, now)
			updated = append(app.Badge(tone, logic.Ago(at, now)), ui.Muted(" · "+at.Format("2 Jan 2006")))
			if tone == ui.Err {
				updated = append(updated, ui.Paint(ui.Red, " · Outdated"))
			}
		}
		if i.Pinned != "" {
			held = true
			row.Items = append(row.Items, ui.Muted("held at "+i.Pinned))
		} else {
			row.Items = append(row.Items, v.starter("update:"+i.Name, "Update", "Updating…", ui.Normal, running, core.JobRequest{Kind: "update", Inputs: []string{i.Name}}).Hint("nix flake update "+i.Name))
		}
		rows = append(rows, ui.Cells{Row: row, Cells: []ui.Line{ui.L(ui.Strong(i.Name)), ui.L(ui.Muted(source)), rev, updated}})
	}
	d.In("inputs", func() {
		table(d, 126, 0, []ui.Head{{Text: "Input", Max: 24}, {Text: "Source", Grow: true}, {Text: "Revision"}, {Text: "Updated"}}, rows)
	})
	d.Gap()
	d.Text(ui.Muted("Inputs older than 30 days show in amber, older than 60 days in red: updating brings security fixes and new versions."))
	if held {
		d.Text(ui.Muted("Of an input held at a release an update changes nothing: name another release in flake.nix."))
	}
}

func (v *inputs) jobCard(d *ui.Doc, job core.JobInfo, running bool) {
	f, doing := ui.Frame{Title: "Update"}, "Updating…"
	if job.Kind == "lock" {
		f.Title, doing = "Lock", "Locking…"
	}
	state := app.Badge(ui.Off, job.State)
	switch {
	case running:
		f.Tone, state = ui.Info, ui.L(d.Spin(), " "+doing)
	case job.State == "passed":
		state = app.Badge(ui.OK, job.State)
	case job.State == "failed":
		f.Tone, state = ui.Err, app.Badge(ui.Err, job.State)
	}
	started, log := "", "Hide the log"
	if !job.Started.IsZero() {
		started = job.Started.Local().Format("15:04:05")
	}
	if v.hideLog {
		log = "Show the log"
	}
	d.Frame(f, func(d *ui.Doc) {
		d.Flow(state, ui.Muted(started), ui.Link(log, func() { v.hideLog = !v.hideLog }).Name("log"))
		if !v.hideLog {
			v.JobLog(d, job.ID, 10, true)
		}
	})
	d.Gap()
}

// changes is what a flake.lock that is not committed yet does to the machines.
func (v *inputs) changes(d *ui.Doc) {
	if v.Status != v.status {
		v.status = v.Status
		v.diff.Again()
	}
	v.diff.Load(v.App, "", v.compare)
	others, lock := 0, false
	if v.Status != nil {
		for _, f := range v.Status.Files {
			if f.Path == "flake.lock" {
				lock = true
			} else {
				others++
			}
		}
	}
	var moved []core.InputChange
	if v.diff.Val != nil {
		moved = v.diff.Val.Inputs
	}
	if !lock && len(moved) == 0 {
		return
	}
	d.Section("What the update changes")
	note := "flake.lock is not committed yet"
	if others > 0 {
		note += "; " + logic.Plural(others, "other uncommitted file") + " may add to this (see Changes)"
	}
	d.Text(ui.Muted(note + "."))
	d.Gap()
	if v.diff.Err != nil {
		d.Note(ui.Err, "Cannot compare the machines: "+v.diff.Err.Error())
	} else {
		v.Impact(d, app.Impact{Key: "inputs", Diff: v.diff.Val, Computing: v.computing, Quiet: "The new revisions change nothing any machine runs."})
	}
	d.Gap()
	d.Flow(ui.ButtonAs(ui.Primary, "Review and commit", func() { v.review(moved) }), ui.ButtonAs(ui.Danger, "Discard the update", v.discard))
}

// compare asks what the working copy changes; once it moved on, the answer is dropped.
func (v *inputs) compare() (*logic.ModelDiff, error) {
	st := v.Status
	diff, err := v.FetchDiff("", false, func() { v.computing = true }, func() bool { return v.Current() == v && v.Status == st })
	if v.Status == st {
		v.computing = false
	}
	if diff == nil {
		diff = v.diff.Val
	}
	return diff, err
}

func (v *inputs) review(moved []core.InputChange) {
	if strings.TrimSpace(v.Draft.Message) == "" {
		names := make([]string, len(moved))
		for i, c := range moved {
			names[i] = c.Name
		}
		v.Draft.Message = strings.TrimSpace("flake.lock: update " + strings.Join(names, ", "))
	}
	v.Open("changes")
}

func (v *inputs) discard() {
	if v.Confirm(app.Spec{Title: "Discard the update?", OK: "Discard", Danger: true, Message: "flake.lock goes back to the last commit; every input returns to the revision it had."}) {
		v.Act(func() error { return v.API.Discard([]string{"flake.lock"}) })
	}
}
