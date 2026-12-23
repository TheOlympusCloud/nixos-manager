package repo

import (
	"fmt"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type history struct {
	*app.App
	path    string // the file whose history is listed too: history/<path>
	pick    *ui.Input
	log     app.Res[[]core.Commit]
	fileLog app.Res[[]core.Commit]
	// One of them is on the page: a commit, or an old version of a file.
	commit *commitPane
	old    *version
}

func (v *history) Draw(d *ui.Doc) {
	v.follow()
	wide := split(d)
	side := func(d *ui.Doc) {
		d.Frame(ui.Frame{Title: "History", H: height(d, wide)}, func(d *ui.Doc) {
			v.picker(d)
			d.Gap()
			h := d.Left(3)
			if !wide { // the commit picked shows under the list
				h = min(max(6, d.Rows/3), 3+2*len(v.log.Val)+3*len(v.fileLog.Val))
			}
			d.Scroll("log", h, false, v.lists)
		})
	}
	if !wide {
		side(d)
		d.Gap()
		v.page(d, wide)
		return
	}
	d.Columns(0, ui.Col{W: 46, Draw: side}, ui.Col{Share: 1, Draw: func(d *ui.Doc) { v.page(d, wide) }})
}

// follow opens what the route names, else the latest commit.
func (v *history) follow() {
	key := fmt.Sprint(v.LogVersion)
	v.log.Load(v.App, key, func() ([]core.Commit, error) { return v.API.Log("", 0, "") })
	if path := routePath(v.Route); path != v.path {
		v.path = path
		v.pick.Set(path)
		v.fileLog.Reset()
		if v.old != nil && v.old.path != path {
			v.old = nil
		}
	}
	if path := v.path; path != "" {
		v.fileLog.Load(v.App, path+"\n"+key, func() ([]core.Commit, error) { return v.API.Log(path, 0, "") })
	}
	switch rev := v.Route.Query.Get("rev"); {
	case rev != "" && (v.commit == nil || !strings.HasPrefix(v.commit.rev, rev)):
		v.commit, v.old = &commitPane{App: v.App, rev: rev}, nil
	case rev == "" && v.path == "" && v.commit == nil && v.old == nil && len(v.log.Val) > 0:
		v.Later(func() { v.showCommit(v.log.Val[0].SHA) })
	}
}

func (v *history) route(rev string) string {
	r := app.Route{View: "history", Parts: v.Route.Parts}
	if rev != "" {
		r.Query = map[string][]string{"rev": {rev}}
	}
	return r.String()
}

// showCommit opens a commit, afresh when it is open already.
func (v *history) showCommit(sha string) {
	v.commit, v.old = &commitPane{App: v.App, rev: sha}, nil
	v.Replace(v.route(sha)) // so View in History and Back land on it
}

func (v *history) showVersion(c core.Commit, compare bool) {
	v.commit, v.old = nil, &version{App: v.App, path: v.path, rev: c.SHA, short: c.Short, compare: compare}
	v.Replace(v.route(""))
}

const suggested = 8 // files offered while a path is typed

func (v *history) picker(d *ui.Doc) {
	choose := func(path string) { v.Replace(historyOf(path)) }
	typed := v.pick.Trim()
	d.Ask("File history",
		ui.Field{In: v.pick, Name: "file", W: d.W - 9, Hint: "Any file, e.g. flake.nix", Search: true, Enter: func() { choose(typed) }}.Ctl(),
		ui.Button("Show", func() { choose(typed) }))
	if typed != "" && typed != v.path {
		n := 0
		for _, e := range v.Entries {
			if n < suggested && !e.Dir && e.Path != typed && strings.Contains(strings.ToLower(e.Path), strings.ToLower(typed)) {
				n++
				d.Row(ui.Row{Key: "suggest:" + e.Path, Text: ui.L(ui.Muted("  " + e.Path)), Do: func() { choose(e.Path) }, Hint: "Show the history of " + e.Path})
			}
		}
	}
	if v.path != "" {
		d.Flow(ui.Link("Only the repository history", func() { choose("") }))
	}
}

func (v *history) lists(d *ui.Doc) {
	refresh := ui.Link("Refresh", func() { v.LogVersion++ }).Hint("Refresh history")
	list := func(key, title string, last *ui.Ctl, log *app.Res[[]core.Commit], none string, row func(d *ui.Doc, i int, c core.Commit)) {
		folded := v.Folded("history:"+key, false)
		d.Flow(ui.LinkOn(ui.L(app.Chevron(folded), " ", title, " "), func() { v.Fold("history:"+key, !folded) }).Name(key).Hint("Fold or unfold"), last)
		switch {
		case folded:
		case log.Err != nil:
			d.Note(ui.Err, log.Err.Error())
		case !log.Ready:
			d.Busy("Loading…")
		case len(log.Val) == 0:
			d.Text(ui.Muted(none))
		default:
			for i, c := range log.Val {
				d.In(key+":"+c.SHA, func() { row(d, i, c) })
			}
		}
	}
	if v.path != "" {
		list("versions", "File "+logic.Base(v.path), nil, &v.fileLog, "No commits touch this file yet.", v.versionRow)
		d.Gap()
	}
	list("commits", "Repository", refresh, &v.log, "No commits yet. Commit from Changes and they appear here.", v.commitRow)
}

// entry draws a commit on the rail of a list: ◉ is the one open, │ joins them.
func (v *history) entry(d *ui.Doc, c core.Commit, open, last bool, hint string, do func(), items ...any) (rail string) {
	mark := ui.Paint(ui.LineStrong, "○ ")
	if open {
		mark = ui.Paint(ui.Accent, "◉ ")
	}
	author := c.Author
	if v.Info != nil && strings.HasPrefix(v.Info.Author, c.Author) {
		author = "you"
	}
	d.Row(ui.Row{Key: "open", Text: ui.L(mark, ui.Strong(c.Subject)), Items: items, Selected: open, Hint: hint + " · " + localTime(c.Date), Do: do})
	if rail = "│ "; last {
		rail = "  "
	}
	d.Line(ui.Paint(ui.LineStrong, rail), ui.Code(c.Short), ui.Muted(" · "+author+" · "+logic.AgoISO(c.Date, v.Now())))
	return rail
}

func (v *history) commitRow(d *ui.Doc, i int, c core.Commit) {
	var web any
	if st := v.Status; st != nil && v.Info.Web != "" && logic.OnRemote(i, st.Upstream, st.Ahead) {
		web = ui.Link("↗", func() { v.OpenURL(logic.CommitURL(v.Info.Web, c.SHA)) }).Hint("Open " + c.Short + " in Forgejo")
	}
	open := v.old == nil && v.commit != nil && strings.HasPrefix(c.SHA, v.commit.rev)
	v.entry(d, c, open, i == len(v.log.Val)-1, "Open "+c.Short, func() { v.showCommit(c.SHA) }, web)
}

func (v *history) versionRow(d *ui.Doc, i int, c core.Commit) {
	open := v.old != nil && v.old.rev == c.SHA
	rail := v.entry(d, c, open, i == len(v.fileLog.Val)-1, "View "+v.path+" at "+c.Short, func() { v.showVersion(c, false) })
	d.Flow(ui.Paint(ui.LineStrong, strings.TrimSuffix(rail, " ")),
		ui.Link("Compare", func() { v.showVersion(c, true) }).Hint("Compare "+v.path+" at "+c.Short+" with the current file"),
		ui.Link("Restore", func() { v.RestoreVersion(v.path, c.SHA, c.Short) }).Hint("Put this version back in the working copy"))
}

func (v *history) page(d *ui.Doc, wide bool) {
	switch {
	case v.old != nil:
		v.old.draw(d)
	case v.commit != nil:
		part(d, wide, "commit:"+v.commit.rev, func(d *ui.Doc) { v.commit.draw(d, v) })
	case v.log.Ready && len(v.log.Val) == 0:
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Line(ui.Paint(ui.Accent, "↺ "), ui.Strong("No commits yet."))
			d.Text(ui.Muted("Every commit you make in Changes shows here, with what it did to each machine. You can revert any of them."))
			d.Flow(ui.Button("Go to Changes", func() { v.Open("changes") }))
		})
	case v.log.Ready:
		more := "."
		if v.path != "" {
			more = ", or a version of " + v.path + " to view, compare or restore it."
		}
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Hang(ui.Paint(ui.Accent, "↺"), ui.Muted("Pick a commit to see what it did to the machines"+more))
		})
	}
}

// localTime is a commit's date on this machine's clock.
func localTime(date string) string {
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return date
	}
	return t.Local().Format("2006-01-02 15:04:05")
}
