package repo

import (
	"net/http"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// version is a file as it was in a commit, alone or compared with what it is now.
type version struct {
	*app.App
	path, rev, short string
	compare          bool
	text             app.Res[string]
	diff             app.Res[[]app.DiffFile]
	view             listing
}

// current is the file as it is now: with the unsaved edits when it is open in
// Code, and empty when it is gone.
func (o *version) current() (string, error) {
	if f := o.OpenedFile(o.path); f != nil {
		return f.Text, nil
	}
	in, err := o.API.File(o.path)
	if api.Is(err, http.StatusNotFound) {
		err = nil
	}
	return in.Content, err
}

func (o *version) draw(d *ui.Doc) {
	o.text.Load(o.App, "text", func() (string, error) { return o.API.FileAt(o.rev, o.path) })
	what := "at " + o.short
	if o.compare {
		what = o.short + " (−) ↔ current (+)"
	}
	d.Flow(ui.Strong(o.path), ui.Muted(what))
	var compare *ui.Ctl
	if !o.compare {
		compare = ui.Button("Compare with current", func() { o.compare = true })
	}
	d.Flow(compare, ui.ButtonAs(ui.Danger, "Restore this version", func() { o.RestoreVersion(o.path, o.rev, o.short) }))
	d.Gap()
	err := o.text.Err
	if o.compare && o.text.Ready {
		o.diff.Load(o.App, "diff", func() ([]app.DiffFile, error) {
			now, err := o.current()
			if err != nil {
				return nil, err
			}
			return []app.DiffFile{{PatchFile: compareTexts(o.path, o.text.Val, now)}}, nil
		})
		err = o.diff.Err
	}
	switch {
	case err != nil:
		d.Note(ui.Err, err.Error())
	case !o.text.Ready || o.compare && !o.diff.Ready:
		d.Busy("Loading…")
	case !o.compare:
		d.Frame(ui.Frame{Kind: ui.Square}, func(d *ui.Doc) { o.view.draw(d, "version:"+o.rev, d.Left(12)-1, o.text.Val) })
	case len(o.diff.Val[0].Hunks) == 0:
		d.Text(ui.Muted("No differences."))
	default:
		d.Scroll("compare:"+o.rev, d.Left(12), false, func(d *ui.Doc) { o.Diff(d, "compare:"+o.rev, o.diff.Val) })
	}
}

// listing is a text with its line numbers, laid out once for a width.
type listing struct {
	text string
	w    int
	rows []ui.Line
}

func (l *listing) draw(d *ui.Doc, name string, h int, text string) {
	if text == "" {
		d.Line(ui.Muted("Empty file."))
		return
	}
	d.Scroll(name, h, false, func(d *ui.Doc) {
		if l.w != d.W || l.text != text {
			l.text, l.w, l.rows = text, d.W, number(text, d.W)
		}
		d.Lines(l.rows)
	})
}
