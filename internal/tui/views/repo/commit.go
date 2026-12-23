package repo

import (
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// commitPane is one commit: what it did to the machines, then its files.
type commitPane struct {
	*app.App
	rev      string // as asked for: perhaps only the start of its hash
	info     app.Res[commitInfo]
	impact   comparison
	settings app.Res[map[string][]logic.SettingChange]
}

type commitInfo struct {
	core.CommitInfo
	files []app.DiffFile
}

func (p *commitPane) load(v *history) {
	p.info.Load(p.App, "commit", func() (commitInfo, error) {
		c, err := p.API.CommitDetail(p.rev)
		return commitInfo{c, app.DiffFiles(c.Diff, "")}, err
	})
	p.impact.load(p.App, "impact", p.rev, func() bool { return p.Current() == v && v.commit == p })
	if p.info.Ready {
		p.settings.Load(p.App, "settings", func() (map[string][]logic.SettingChange, error) {
			var paths, added, deleted []string
			for _, f := range p.info.Val.files {
				paths = append(paths, f.Path)
				switch f.Status {
				case "added":
					added = append(added, f.Path)
				case "deleted":
					deleted = append(deleted, f.Path)
				}
			}
			sha := p.info.Val.SHA
			return settings(p.App, sha+"^", sha, paths, added, deleted), nil
		})
	}
}

func (p *commitPane) draw(d *ui.Doc, v *history) {
	p.load(v)
	c, ready := p.info.Val, p.info.Ready
	sha := p.rev
	if ready {
		sha = c.SHA
	}
	subject, body, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
	title := subject
	if title == "" {
		title = "Commit " + logic.Short(sha)
	}
	d.Big(logic.Short(sha))
	d.Text(ui.Strong(title))
	if ready {
		d.Flow(ui.Link(logic.Short(sha)+" ❐", func() { p.Copy(sha, "the full hash") }).Name("copy").Hint("Copy the full hash"),
			ui.Muted(c.Author+" · "+logic.AgoISO(c.Date, p.Now())+" · "+localTime(c.Date)))
		label := "Revert this commit"
		if p.Busy == "revert" {
			label = "Reverting…"
		}
		d.Flow(ui.ButtonAs(ui.Danger, label, func() { p.RevertCommit(sha, subject) }).Name("revert").Off(p.Busy != "").
			Hint("Stage the opposite of this commit, to review and commit"))
	}
	d.Gap()
	if p.info.Err != nil {
		d.Note(ui.Err, p.info.Err.Error())
		return
	}
	if body = strings.TrimSpace(body); body != "" {
		d.Pre(body, ui.Fg)
	}

	d.Section("On the machines")
	if p.impact.Err != nil {
		d.Note(ui.Err, p.impact.Err.Error())
	} else {
		p.Impact(d, app.Impact{Key: "commit:" + p.rev, Diff: p.impact.Val, Computing: p.impact.computing, Commit: true, Settings: p.settings.Val})
	}

	if !ready {
		d.Section("Files")
		d.Busy("Reading the changes…")
		return
	}
	d.Section("Files", ui.Muted(strconv.Itoa(len(c.files))))
	if len(c.files) == 0 {
		d.Text(ui.Muted("This commit changes no file."))
		return
	}
	p.Diff(d, "commit:"+sha, c.files)
}
