package app

import (
	"context"
	"regexp"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// Folded says whether a part of a page is folded, which starts as fold; the
// user's choice, by Fold, is kept under key while the console runs.
func (a *App) Folded(key string, fold bool) bool {
	if v, ok := a.folds[key]; ok {
		return v
	}
	return fold
}

// Fold folds or unfolds a part.
func (a *App) Fold(key string, fold bool) { a.folds[key] = fold }

// Chevron is ▸ for a folded part, ▾ for an open one.
func Chevron(folded bool) ui.Span {
	if folded {
		return ui.Paint(ui.Accent, "▸")
	}
	return ui.Paint(ui.Accent, "▾")
}

// ---- what a change does to each machine ----

// Impact is a comparison of two evaluations. It is of a commit with its parent
// (Commit), of the last commit with what is pushed (Push), or else of the
// working copy with the last commit.
type Impact struct {
	Key       string // tells its folds from another's
	Diff      *logic.ModelDiff
	Computing bool
	Commit    bool
	Push      bool
	Quiet     string // said when nothing changes
	Settings  map[string][]logic.SettingChange
}

// Impact draws it.
func (a *App) Impact(d *ui.Doc, in Impact) {
	said := struct{ headBroken, broken, base, calm string }{"The last commit does not evaluate", "The working copy does not evaluate", "the last commit", "Nothing any machine runs changes."}
	switch {
	case in.Push:
		said.headBroken, said.broken, said.base, said.calm = "What is pushed does not evaluate", "The commit to push does not evaluate", "what is pushed", "Pushing changes nothing any machine runs."
	case in.Commit:
		said.headBroken, said.broken, said.base, said.calm = "The commit before this one does not evaluate", "This commit does not evaluate", "the commit before it", "This commit changes nothing any machine runs."
	}
	diff := in.Diff
	if diff == nil {
		if in.Computing {
			d.Busy("Evaluating both versions…")
		} else {
			d.Busy("Comparing…")
		}
		return
	}
	defer func() {
		if in.Computing {
			d.Busy(ui.Muted("Evaluating again; this shows the previous comparison."))
		}
	}()
	if diff.HeadError != "" {
		d.Note(ui.Err, ui.Strong(said.headBroken), ", so every machine is compared with nothing.")
		d.Indent(2, func(d *ui.Doc) { d.Text(ui.Paint(ui.Red, logic.FirstLine(diff.HeadError))) })
	}
	if diff.Error != "" {
		d.Note(ui.Err, ui.Strong(said.broken), ", so it cannot be compared with "+said.base+".")
		d.Indent(2, func(d *ui.Doc) {
			d.Text(ui.Paint(ui.Red, logic.FirstLine(diff.Error)))
			if file := ErrorFile(diff.Error); file != "" && !in.Commit && !in.Push {
				d.Flow(ui.Link("Open "+file, func() { a.Open(CodeLink(file)) }))
			}
		})
		return
	}
	for _, c := range diff.Inputs {
		what := ui.L("Removed")
		switch c.Status {
		case "updated":
			what = ui.L(ui.Code(logic.ShortRev(c.FromRev)), ui.Paint(ui.Accent, " → "), ui.Strong(logic.ShortRev(c.ToRev)))
			if far := logic.RevDistance(c); far != "" {
				what = append(what, ui.Muted(" · "+far))
			}
		case "added":
			what = ui.L("Added at ", ui.Code(logic.ShortRev(c.ToRev)))
		}
		var open *ui.Ctl
		if c.CompareURL != "" {
			open = ui.Link("Commits ↗", func() { a.OpenURL(c.CompareURL) }).Name("commits:" + c.Name)
		}
		d.Flow(ui.Paint(ui.Cyan, "⇥"), ui.Strong(c.Name), what, open)
	}
	split := logic.SplitImpact(logic.WithSettings(diff.Hosts, in.Settings))
	for _, m := range split.Changed {
		a.machineImpact(d, in, m, len(split.Changed) > 2)
	}
	if len(split.Changed) == 0 && len(diff.Inputs) == 0 {
		calm := in.Quiet
		if calm == "" {
			calm = said.calm
		}
		d.Hang(ui.Paint(ui.Green, "✓"), calm)
	}
	if n := len(split.Broken); n > 0 {
		items := []any{}
		for _, m := range split.Broken {
			items = append(items, ui.Link(m.Host, func() { a.Open(MachineLink(m.Host)) }))
		}
		if n == 1 {
			items = append(items, ui.Muted("does not evaluate, so it is not compared."))
		} else {
			items = append(items, ui.Muted("do not evaluate, so they are not compared."))
		}
		d.Flow(items...)
	}
	if len(split.Unchanged) > 0 && len(split.Changed) > 0 {
		names := make([]string, len(split.Unchanged))
		for i, m := range split.Unchanged {
			names[i] = m.Host
		}
		d.Text(ui.Muted("Unchanged: " + strings.Join(names, ", ") + "."))
	}
}

const groupShown = 40 // a nixpkgs update moves hundreds of dependencies: long groups show their start until asked

func (a *App) machineImpact(d *ui.Doc, in Impact, m logic.Impact, fold bool) {
	key := "impact:" + in.Key + ":" + m.Host
	groups := logic.ImpactGroups(m)
	mark := map[string]ui.Span{"added": ui.Paint(ui.Green, "+"), "removed": ui.Paint(ui.Red, "−")}[m.Status]
	if mark.Text == "" {
		mark = ui.Paint(ui.Yellow, "~")
	}
	folded := a.Folded(key, fold)
	line := ui.L(mark, " ", ui.Strong(m.Host), "  ", logic.ImpactLine(m))
	if len(groups) == 0 {
		d.Hang("  ", line)
		return
	}
	d.Row(ui.Row{Key: "impact:" + m.Host, Text: append(ui.L(Chevron(folded), " "), line...), Do: func() { a.Fold(key, !folded) }, Hint: "Show or hide what changes on " + m.Host})
	if folded {
		return
	}
	d.Indent(4, func(d *ui.Doc) {
		if line.Width()+2 > d.W+4 { // the row cut it
			d.Text(ui.Muted(logic.ImpactLine(m)))
		}
		for _, g := range groups {
			all := key + ":" + g.Label
			n := len(g.Items)
			if n > groupShown && !a.Folded(all, false) {
				n = groupShown
			}
			items := []any{ui.Muted(g.Label + ":")}
			for _, it := range g.Items[:n] {
				c := map[string]ui.Color{"add": ui.Green, "del": ui.Red}[it.Kind]
				if c == ui.Inherit {
					c = ui.Fg
				}
				sign := map[string]string{"add": "+", "del": "−"}[it.Kind]
				l := ui.L(ui.Paint(c, sign+it.Text))
				if g.Label == "Settings" && it.Title != "" {
					l = append(l, ui.Faint(" ("+strings.ToLower(it.Title[:1])+it.Title[1:]+")"))
				}
				items = append(items, append(l, ui.Faint(" ·")))
			}
			if n < len(g.Items) {
				items = append(items, ui.Link(logic.Plural(len(g.Items)-n, "more", "more"), func() { a.Fold(all, true) }).Name("more:"+g.Label))
			}
			d.Flow(items...)
			if g.Label == "Not restarted" {
				d.Text(ui.Faint(g.Items[0].Title))
			}
		}
		if m.Status == "changed" && m.Closure == nil {
			d.Text(ui.Faint("Size and dependency versions show once this server has built both systems, which checks do only when the server sets checks.build = true."))
		}
		if !in.Push {
			d.Flow(ui.Link("Open "+m.Host, func() { a.Open(MachineLink(m.Host)) }))
		}
	})
}

// ---- a job's log ----

type jobLog struct {
	job    core.JobInfo
	state  string
	lines  []string
	part   string // the last line, not ended yet
	rows   []ui.Line
	w      int
	seen   int
	cancel context.CancelFunc
}

func (l *jobLog) add(s string) {
	l.part += s
	i := strings.LastIndexByte(l.part, '\n')
	if i < 0 {
		return
	}
	for _, line := range strings.Split(l.part[:i], "\n") {
		l.lines = append(l.lines, ui.Clean(line))
		l.rows = append(l.rows, ui.L(ui.Muted(l.lines[len(l.lines)-1])).Wrap(max(1, l.w), "")...)
	}
	l.part = l.part[i+1:]
}

func (a *App) readJob(l *jobLog, id string) {
	j, err := a.API.Job(id)
	if err != nil {
		a.Report(err, "")
		return
	}
	l.job, l.state = j, j.State
}

func (a *App) followJob(l *jobLog, id string) {
	ctx, cancel := context.WithCancel(a.ctx)
	l.cancel = cancel
	defer cancel()
	a.readJob(l, id)
	state := ""
	a.Wait(func() {
		state = a.API.Follow(ctx, id, func() {
			a.mu.Lock()
			l.lines, l.rows, l.part = nil, nil, ""
			a.mu.Unlock()
		}, func(s string) {
			a.mu.Lock()
			l.add(s)
			a.mu.Unlock()
			a.Redraw()
		})
	})
	if ctx.Err() != nil {
		return
	}
	a.readJob(l, id) // a check's summary comes with the end
	if state == "" && l.job.Output != "" {
		l.lines, l.rows, l.part = nil, nil, ""
		l.add(l.job.Output + "\n")
	}
	a.RefreshJobs()
}

var jobNames = map[string]string{
	"check": "Check", "lock": "Flake lock", "update": "Input update", "update-branch": "Scheduled update", "model": "Evaluation",
	"options": "Option index", "packages": "Package index", "system": "Deployed systems",
}

// JobLog draws a job's output as it comes, in h rows. compact leaves its title out.
func (a *App) JobLog(d *ui.Doc, id string, h int, compact bool) {
	l := a.logs[id]
	if l == nil {
		l = &jobLog{cancel: func() {}}
		a.logs[id] = l
		a.Later(func() { a.followJob(l, id) })
	}
	l.seen = a.frame
	running := l.state == "" || active(l.state)
	var cancel *ui.Ctl
	if running { // evaluations and search indexes are asked for again by the views that wait on them
		switch l.job.Kind {
		case "check", "lock", "update", "iso":
			cancel = ui.Button("Cancel", func() { a.Report(a.API.CancelJob(id), "Cannot cancel the job") }).Name("cancel:" + id).Hint("Stop it: its Nix processes are killed")
		}
	}
	if !compact {
		title := jobNames[l.job.Kind]
		if title == "" {
			title = "Job"
		}
		if title += " " + id; l.job.Commit != "" {
			title = logic.JobTitle(l.job) + " · " + id
		}
		state := []any{ui.Strong(title)}
		switch {
		case l.state == "":
			state = append(state, d.Spin(), "connecting…")
		case running:
			state = append(state, d.Spin(), l.state+"…")
		case l.state == "passed":
			state = append(state, ui.OK.Mark(), ui.Paint(ui.Green, l.state))
		case l.state == "failed":
			state = append(state, ui.Err.Mark(), ui.Paint(ui.Red, l.state))
		default:
			state = append(state, ui.Off.Mark(), l.state)
		}
		d.Flow(append(state, cancel)...)
		if len(l.job.Targets) > 0 {
			d.Text(ui.Muted("also dry-built: " + strings.Join(l.job.Targets, ", ")))
		}
		if l.job.Commit != "" {
			d.Text(ui.Muted("commit " + l.job.Commit[:min(12, len(l.job.Commit))] + ", compared with the last checked commit before it"))
		}
		if l.job.Tree != "" {
			d.Text(ui.Muted("tree " + l.job.Tree[:min(12, len(l.job.Tree))]))
		}
	} else if cancel != nil {
		d.Flow(cancel)
	}
	if l.job.Summary != nil {
		for _, line := range logic.SummaryLines(*l.job.Summary, l.job.Commit != "") {
			d.Hang(ui.Paint(ui.Accent, "·"), line)
		}
	}
	d.Frame(ui.Frame{Kind: ui.Square, Title: "output"}, func(d *ui.Doc) {
		if w := d.W - 2; l.w != w {
			l.w, l.rows = w, nil
			for _, line := range l.lines {
				l.rows = append(l.rows, ui.L(ui.Muted(line)).Wrap(max(1, w), "")...)
			}
		}
		rows := l.rows
		if l.part != "" {
			rows = append(rows[:len(rows):len(rows)], ui.L(ui.Muted(l.part)).Wrap(max(1, l.w), "")...)
		}
		if len(rows) == 0 {
			if running {
				d.Line(ui.Faint("Waiting for output…"))
			} else {
				d.Line(ui.Faint("(no output)"))
			}
			return
		}
		d.Scroll("log:"+id, max(3, min(h, len(rows))), true, func(d *ui.Doc) { d.Lines(rows) })
	})
}

// closeLogs stops following the logs that are not on the screen any more.
func (a *App) closeLogs() {
	for id, l := range a.logs {
		if l.seen != a.frame {
			l.cancel()
			delete(a.logs, id)
		}
	}
}

// ---- diffs ----

// DiffFile is a file of a diff; Tag says more about it ("Staged").
type DiffFile struct {
	logic.PatchFile
	Tag string
}

// DiffFiles reads a git diff.
func DiffFiles(text, tag string) []DiffFile {
	var out []DiffFile
	for _, f := range logic.ParsePatch(text) {
		out = append(out, DiffFile{f, tag})
	}
	return out
}

const bigDiff = 300 // a file with more changed lines (flake.lock after an update) starts folded

// Diff draws files' changes. key tells its folds from another diff's.
func (a *App) Diff(d *ui.Doc, key string, files []DiffFile) {
	if len(files) == 0 {
		d.Text(ui.Muted("No differences."))
		return
	}
	for _, f := range files {
		id := "diff:" + key + ":" + f.Path + ":" + f.Tag
		n := logic.PatchLines(f.PatchFile)
		folded := a.Folded(id, n > bigDiff)
		title := ui.L(Chevron(folded), " ", ui.Muted(inFolder(logic.Dir(f.Path))), ui.Strong(logic.Base(f.Path)))
		if f.From != "" {
			title = append(title, ui.Muted(" from "+f.From))
		}
		word := logic.StatusWord[f.Status]
		tone := map[logic.FileStatus]ui.Color{"added": ui.Green, "deleted": ui.Red}[f.Status]
		if tone == ui.Inherit {
			tone = ui.Yellow
		}
		items := []any{ui.Muted(f.Tag), ui.Paint(tone, word)}
		if !f.Binary {
			items = append(items, ui.L(ui.Paint(ui.Green, "+"+itoa(f.Adds)), " ", ui.Paint(ui.Red, "−"+itoa(f.Dels))))
		}
		if f.Status != "deleted" {
			items = append(items, ui.Link("Open", func() { a.Open(CodeLink(f.Path)) }).Hint("Open "+f.Path+" in Code"))
		}
		d.Row(ui.Row{Key: "file:" + f.Path + f.Tag, Text: title, Items: items, Do: func() { a.Fold(id, !folded) }, Hint: "Fold or unfold " + f.Path})
		switch {
		case f.Binary:
			d.Line(ui.Muted("  Binary file; not shown."))
		case len(f.Hunks) == 0 && f.Status == "renamed":
			d.Line(ui.Muted("  Renamed without changes."))
		case len(f.Hunks) == 0:
			d.Line(ui.Muted("  Empty file."))
		case folded:
			d.Line(ui.Faint("  " + logic.Plural(n, "line") + " folded"))
		default:
			d.Lines(a.hunkRows(id, d.W, f.Hunks))
		}
		d.Gap()
	}
}

// laidDiff is a file's changes as rows. Those on the screen are kept for the
// next drawing: a big commit has thousands.
type laidDiff struct {
	of   *logic.Hunk
	w    int
	rows []ui.Line
}

func (a *App) hunkRows(id string, w int, hs []logic.Hunk) []ui.Line {
	l := a.laidBefore[id]
	if l.of != &hs[0] || l.w != w {
		l = laidDiff{&hs[0], w, ui.Box(ui.Frame{Kind: ui.Square}, w, hunks(w-4, hs))}
	}
	a.laid[id] = l
	return l.rows
}

func hunks(width int, hs []logic.Hunk) []ui.Line {
	w := 1
	for _, h := range hs {
		for _, l := range h.Lines {
			w = max(w, len(itoa(max(l.Old, l.New))))
		}
	}
	no := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", w)
		}
		s := itoa(n)
		return strings.Repeat(" ", w-len(s)) + s
	}
	var rows []ui.Line
	for _, h := range hs {
		rows = append(rows, ui.L(ui.Paint(ui.Accent, "Line "+itoa(h.Start)), " ", ui.Muted(h.Context)).Cut(width))
		for _, l := range h.Lines {
			sign, c := " ", ui.FgMuted
			switch l.Kind {
			case "add":
				sign, c = "+", ui.Green
			case "del":
				sign, c = "−", ui.Red
			}
			text := strings.ReplaceAll(l.Text, "\t", "  ")
			rows = append(rows, ui.L(ui.Faint(no(l.Old)+" "+no(l.New)+" "), ui.Paint(c, sign+" "+text)).Wrap(width, strings.Repeat(" ", 2*w+4))...)
		}
	}
	return rows
}

// ---- where a setting comes from ----

var noNix = regexp.MustCompile(`(?i)is Nix installed|cannot run nix`)

const brokenArt = "╭──────────╮\n│ ✖  ✖     │\n│   ━━━    │\n╰──────────╯"

// Gate draws the page once the fleet has machines; until then, that it is
// being evaluated, or why it cannot be. It says whether draw was called.
func (a *App) Gate(d *ui.Doc, draw func()) bool {
	m := a.Model
	switch {
	case m != nil && m.Error == "" && len(m.Hosts) > 0:
		draw()
		return true
	case m == nil && a.LoadError != "":
		d.Frame(ui.Frame{Tone: ui.Err}, func(d *ui.Doc) {
			d.Pre(brokenArt, ui.Red)
			d.Line(ui.Strong("Cannot load the fleet"))
			d.Pre(a.LoadError, ui.Fg)
			d.Flow(ui.ButtonAs(ui.Primary, "Try again", a.LoadModel))
		})
	case m == nil:
		d.Frame(ui.Frame{}, func(d *ui.Doc) {
			d.Busy(ui.Strong("Evaluating the flake…"))
			d.Text(ui.Muted("Nix is evaluating every machine in the working copy. The first evaluation takes a while; later ones reuse what has not changed."))
			if a.ModelJob != "" {
				a.JobLog(d, a.ModelJob, max(4, d.Rows-8), true)
			}
		})
	case m.Error != "":
		d.Frame(ui.Frame{Tone: ui.Err}, func(d *ui.Doc) {
			d.Pre(brokenArt, ui.Red)
			without := noNix.MatchString(m.Error)
			again := ui.Button("Evaluate again", a.EvaluateAgain).Off(a.Computing)
			if without {
				d.Line(ui.Strong("Nix is not installed on the server"))
				d.Text("nixos-manager evaluates the flake with Nix to show what each machine runs. Install Nix where the server runs (or use the container image, which includes it), then restart nixos-manager.")
				d.Pre(m.Error, ui.Red)
				d.Flow(again)
			} else {
				file := ErrorFile(m.Error)
				if file == "" {
					file = "flake.nix"
				}
				d.Line(ui.Strong("The flake does not evaluate"))
				d.Text("Nix could not list the machines of the working copy. Fix the error below in Code, then run the checks.")
				d.Pre(m.Error, ui.Red)
				d.Flow(ui.ButtonAs(ui.Primary, "Open "+file+" in Code", func() { a.Open(CodeLink(file)) }), ui.Button("Changes and checks", func() { a.Open("changes") }), again)
				d.Text(ui.Muted("The machines are evaluated again as soon as the working copy changes."))
			}
			if a.Computing {
				d.Busy("Re-evaluating…")
			}
		})
	default:
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Line(ui.Strong("No machines yet"))
			d.Text("The flake has no ", ui.Code("nixosConfigurations"), ". The starter flake shows the layout: one folder per machine under ", ui.Code("hosts/"), ", listed in ", ui.Code("flake.nix"), ". Copy ", ui.Code("hosts/example"), ", give it the machine's name and hardware configuration, and add it to ", ui.Code("flake.nix"), ".")
			d.Flow(ui.ButtonAs(ui.Primary, "Open flake.nix", func() { a.Open(CodeLink("flake.nix")) }), ui.Button("Browse the repository", func() { a.Open("code") }))
		})
	}
	return false
}
