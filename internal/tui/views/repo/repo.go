// Package repo has the repository: Changes, History and Code.
package repo

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// Changes is the working copy, up to the commit and the push.
func Changes(a *app.App) app.View {
	return &changes{App: a, side: "commit", message: &ui.Input{Multi: true}}
}

// History is the commits, of everything or of one file: history/<path>.
func History(a *app.App) app.View { return &history{App: a, pick: &ui.Input{}} }

// Code is the files.
func Code(a *app.App) app.View { return &code{App: a, open: map[string]bool{}} }

// split says whether there is room for a side panel next to the page, where
// each scrolls on its own; else they stand under each other.
func split(d *ui.Doc) bool { return d.W >= 100 }

// part is something that scrolls on its own when the page is split.
func part(d *ui.Doc, split bool, name string, fn func(*ui.Doc)) {
	if split {
		d.Scroll(name, d.Left(3), false, fn)
		return
	}
	d.In(name, func() { fn(d) })
}

// height is how tall a frame that fills a split page is.
func height(d *ui.Doc, split bool) int {
	if split {
		return d.Rows
	}
	return 0
}

// comparison is one of two evaluations, asked for while drawing.
type comparison struct {
	app.Res[*logic.ModelDiff]
	computing bool
	key       string
}

// load compares rev with its parent, or the working copy with the last commit
// when it is "", for as long as shown says so.
func (c *comparison) load(a *app.App, key, rev string, shown func() bool) {
	c.key = key
	mine := func() bool { return c.key == key && shown() }
	c.Load(a, key, func() (*logic.ModelDiff, error) {
		diff, err := a.FetchDiff(rev, false, func() { c.computing = c.computing || mine() }, mine)
		if c.key == key {
			c.computing = false
		}
		if diff == nil { // no answer: what was shown stays
			diff = c.Val
		}
		return diff, err
	})
}

// settings are the options that changed managed.json files set differently.
// after is "" for the working copy.
func settings(a *app.App, before, after string, paths, added, deleted []string) map[string][]logic.SettingChange {
	return logic.ManagedSettings(a.API, paths, before, after, logic.Absent{Before: added, After: deleted})
}

func routePath(r app.Route) string { return strings.Join(r.Parts, "/") }

// historyOf is the route of a file's history.
func historyOf(path string) string {
	return app.Link(append([]string{"history"}, strings.Split(path, "/")...)...)
}

func commitLink(rev string) string { return "history?rev=" + rev }
