package ops

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// scheduled is the update of every input on a branch of its own: its schedule,
// and the latest one, to merge or discard.
type scheduled struct {
	*app.App
	view  app.View // it is asked about while this is on screen
	st    *core.UpdateStatus
	err   string // why the last action failed
	lost  string // why st cannot be read
	busy  string // schedule, run, merge or discard
	log   bool
	begun bool
	loads int

	of        string // the commit diff is about
	diff      app.Res[*logic.ModelDiff]
	computing bool
}

// load reads the update, again and again while it is being made or checked.
func (s *scheduled) load() {
	s.loads++
	for mine := s.loads; ; {
		st, err := s.API.Updates()
		if mine != s.loads {
			return
		}
		if err != nil {
			s.lost = err.Error()
		} else {
			s.st, s.lost = &st, ""
			s.RefreshJobs()
		}
		if s.st == nil || !logic.UpdateBusy(s.st.Update) || !s.Sleep(4*time.Second) || mine != s.loads || s.Current() != s.view {
			return
		}
	}
}

// act has the server do something, unless it does something already.
func (s *scheduled) act(what string, fn func() (core.UpdateStatus, error)) {
	if s.busy != "" {
		return
	}
	s.busy = what
	st, err := fn()
	s.busy = ""
	if err != nil {
		s.err = err.Error()
		return
	}
	s.st, s.err = &st, ""
}

func (s *scheduled) schedule(change func(*core.UpdateSchedule)) {
	to := s.st.Schedule
	change(&to)
	s.act("schedule", func() (core.UpdateStatus, error) { return s.API.SetUpdateSchedule(to) })
}

func (s *scheduled) run() {
	s.act("run", s.API.RunUpdate)
	s.Go(s.load)
}

func (s *scheduled) merge(up core.Update) {
	what := "no machine's system changes."
	if n := len(up.Changed); n > 0 {
		what = logic.Plural(n, "machine") + " change (" + strings.Join(up.Changed, ", ") + ")."
	}
	if !s.Confirm(app.Spec{
		Title: "Merge the update into " + up.Branch + "?", OK: "Merge and deploy",
		Message: "It is pushed to " + up.Branch + " on the remote, so comin deploys it: " + what,
	}) {
		return
	}
	s.act("merge", func() (core.UpdateStatus, error) {
		msg, err := s.API.MergeUpdate(up.Commit)
		if err == nil {
			s.Toast(app.Toast{Kind: app.ToastOK, Text: msg})
		}
		return *s.st, err
	})
	s.Go(s.load)
	s.RefreshStatus()
}

func (s *scheduled) discard() { s.act("discard", s.API.DiscardUpdate) }

func (s *scheduled) Draw(d *ui.Doc) {
	if !s.begun {
		s.begun = true
		s.Later(s.load)
	}
	d.In("scheduled", func() {
		d.Frame(ui.Frame{Title: "Scheduled update"}, func(d *ui.Doc) {
			d.Text(ui.Muted("Every input, updated on the flake-update branch and checked. Nothing reaches the machines until you merge it."))
			var up *core.Update
			if s.st != nil {
				up = s.st.Update
			}
			label, under := "Update now", logic.UpdateBusy(up)
			switch {
			case s.busy == "run":
				label = "Starting…"
			case under:
				label = "Updating…"
			}
			d.Flow(ui.Button(label, func() {
				if !under {
					s.run()
				}
			}).Name("run").Off(s.st == nil || s.busy != "" && s.busy != "run").
				Hint("Update every input now, on top of what the machines deploy, push it to flake-update and check it"))
			if s.st != nil {
				d.Gap()
				s.when(d)
				d.Gap()
				if up != nil {
					s.latest(d, *up)
				} else {
					d.Text(ui.Muted("No update has run yet."))
				}
			}
			if why := cmp.Or(s.err, s.lost); why != "" {
				d.Gap()
				d.Note(ui.Err, why)
			}
		})
	})
	d.Gap()
}

func (s *scheduled) when(d *ui.Doc) {
	now := s.st.Schedule
	other := s.busy != "" && s.busy != "schedule"
	days, hours := make([]string, len(logic.ScheduleDays)), make([]string, 24)
	day := 0
	for i, x := range logic.ScheduleDays {
		if days[i] = x.Label; x.Value == now.Day {
			day = i
		}
	}
	for h := range hours {
		hours[h] = logic.HourText(h)
	}
	zone := s.st.Zone + ", the server's clock"
	if !s.st.Next.IsZero() {
		zone += "; next " + s.st.Next.Local().Format("Mon 2 Jan, 15:04")
	}
	d.Flow(
		ui.Switch("enabled", now.Enabled, func() { s.schedule(func(u *core.UpdateSchedule) { u.Enabled = !now.Enabled }) }).Off(other).Hint("Update the inputs on a schedule"),
		"Update the inputs on a schedule")
	d.Flow(
		ui.Choice("day", days[day], func() {
			if i := s.Pick("Day", days, day); i >= 0 {
				s.schedule(func(u *core.UpdateSchedule) { u.Day = logic.ScheduleDays[i].Value })
			}
		}).Off(!now.Enabled || other),
		ui.Muted("at"),
		ui.Choice("hour", logic.HourText(now.Hour), func() {
			if i := s.Pick("Hour", hours, now.Hour); i >= 0 {
				s.schedule(func(u *core.UpdateSchedule) { u.Hour = i })
			}
		}).Off(!now.Enabled || other),
		ui.Muted(zone))
}

// latest is the last update: how it went, and what can be done with it.
func (s *scheduled) latest(d *ui.Doc, up core.Update) {
	line := logic.UpdateLine(up, s.st.Outdated)
	tone := map[string]ui.Tone{"ok": ui.OK, "bad": ui.Err, "muted": ui.Off, "busy": ui.Info}[line.Tone]
	mark := tone.Mark()
	if tone == ui.Info {
		mark = d.Spin()
	}
	by := "Started by hand "
	if up.Scheduled {
		by = "Scheduled "
	}
	by += logic.Ago(up.Started, s.Now())
	if up.Commit != "" {
		by += " · " + logic.Short(up.Commit) + " on flake-update"
	}
	d.Text(mark, " ", ui.Strong(line.Title), "  ", ui.Muted(by))
	if up.State == "error" && line.Detail != "" {
		excerpt(d, line.Detail, 9)
	} else if line.Detail != "" {
		d.Text(line.Detail)
	}

	var items []any
	made := up.State == "ready" || up.State == "failed"
	if up.State == "ready" && !s.st.Outdated {
		label := "Merge into " + up.Branch
		if s.busy == "merge" {
			label = "Merging…"
		}
		items = append(items, ui.ButtonAs(ui.Primary, label, func() { s.merge(up) }).Name("merge").Off(s.busy != "" && s.busy != "merge"))
	}
	if made || up.State == "error" {
		items = append(items, ui.Button("Discard", s.discard).Off(s.busy != "" && s.busy != "discard"))
	}
	job := s.logJob(up)
	if job != "" {
		label := "Show the log"
		if s.log {
			label = "Hide the log"
		}
		items = append(items, ui.Link(label, func() { s.log = !s.log }).Name("log"))
	}
	if len(items) > 0 {
		d.Gap()
		d.Flow(items...)
	}
	if s.log && job != "" {
		s.JobLog(d, job, 10, true)
	}
	if made && up.Commit != "" {
		d.Gap()
		s.impact(d, up.Commit)
	}
}

// logJob is the check's log, else that of nix flake update, while the server still has the job.
func (s *scheduled) logJob(up core.Update) string {
	for _, id := range []string{up.Check, up.Job} {
		if id != "" && slices.ContainsFunc(s.Jobs, func(j core.JobInfo) bool { return j.ID == id }) {
			return id
		}
	}
	return ""
}

// impact is what the update changes: its commit against the one it was made on top of.
func (s *scheduled) impact(d *ui.Doc, commit string) {
	if s.of != commit {
		s.of, s.computing = commit, false
		s.diff.Reset()
	}
	s.diff.Load(s.App, commit, func() (*logic.ModelDiff, error) {
		diff, err := s.FetchDiff(commit, false, func() { s.computing = true }, func() bool { return s.Current() == s.view && s.of == commit })
		if s.of == commit {
			s.computing = false
		}
		return diff, err
	})
	if s.diff.Err != nil {
		d.Note(ui.Err, fmt.Sprintf("Cannot compare the machines: %v", s.diff.Err))
		return
	}
	s.Impact(d, app.Impact{Key: "scheduled", Diff: s.diff.Val, Computing: s.computing, Commit: true, Quiet: "The update changes nothing any machine runs."})
}
