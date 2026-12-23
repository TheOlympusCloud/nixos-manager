package packages

import (
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// finder searches the pinned nixpkgs as its field is typed in.
type finder struct {
	*app.App
	in    *ui.Input
	limit int

	hits    []core.PackageResult
	found   bool   // hits are what a search found
	job     string // builds the index
	err     string
	loading bool

	seq, typed int
}

func (f *finder) field(w int, explain string) *ui.Ctl {
	return ui.Field{In: f.in, Name: "search", W: w, Search: true, Hint: "Search packages by name or description", Enter: f.find, Change: func() {
		f.typed++
		if mine := f.typed; f.Sleep(220*time.Millisecond) && mine == f.typed {
			f.find()
		}
	}, Explain: explain}.Ctl().Auto()
}

func (f *finder) find() {
	f.typed++
	f.seq++
	text, mine := f.in.Trim(), f.seq
	if f.err != "" {
		f.err, f.job = "", ""
	}
	if text == "" {
		f.hits, f.found, f.loading = nil, false, false
		return
	}
	f.loading = true
	hits, found, err := app.Search(f.App, func() (api.Found[core.PackageResult], error) { return f.API.SearchPackages(text, f.limit) },
		func(job string) {
			if mine == f.seq {
				f.job = job
			}
		}, func() bool { return mine == f.seq })
	if mine != f.seq {
		return
	}
	f.loading = false
	switch {
	case err != nil: // the log of an index that failed stays: it says why
		f.err = err.Error()
	case found:
		f.hits, f.found, f.job = hits, true, ""
	}
}

// waiting draws what there is instead of results; false when there are some.
func (f *finder) waiting(d *ui.Doc) bool {
	if f.job != "" {
		if f.err == "" {
			d.Busy(ui.Strong("Indexing nixpkgs…"), " The first search downloads the package list of the pinned nixpkgs's NixOS release, in seconds.")
			d.Gap()
		}
		f.JobLog(d, f.job, 8, true)
	}
	switch {
	case f.err != "":
		d.Note(ui.Err, ui.Paint(ui.Red, f.err))
	case f.job != "":
	case f.loading && !f.found:
		d.Busy(ui.Muted("Searching…"))
	case f.found && len(f.hits) == 0:
		d.Text(ui.Muted("No package matches “" + f.in.Text() + "”."))
	default:
		return false
	}
	return true
}

// attrWidth is the column of the attributes found.
func (f *finder) attrWidth(w int) int {
	n := 16
	for _, r := range f.hits {
		n = max(n, ui.Width(r.Attr))
	}
	return min(n, max(16, w/3))
}

func hitLine(r core.PackageResult, attr ui.Span, w int) ui.Line {
	line := append(ui.L(attr).Pad(w), ui.L("  ", ui.Muted(r.Version)).Pad(14)...)
	return append(line, ui.L("  ", ui.Muted(r.Description))...)
}

// Picker searches nixpkgs for one package. Keep it between draws.
type Picker struct {
	*app.App
	Label string // what picking does: "Add"
	Query *ui.Input
	Pick  func(hit core.PackageResult)

	finder finder
	begun  bool
	busy   string // the attribute being picked
}

// NewPicker is a picker that opens with a search.
func NewPicker(a *app.App, label, query string, pick func(hit core.PackageResult)) *Picker {
	in := ui.NewInput(query)
	return &Picker{App: a, Label: label, Query: in, Pick: pick, finder: finder{App: a, in: in, limit: 20}}
}

// Draw lays the picker out.
func (p *Picker) Draw(d *ui.Doc) {
	if !p.begun {
		p.begun = true
		if p.Query.Trim() != "" {
			p.Later(p.finder.find)
		}
	}
	d.Flow(ui.Paint(ui.Accent, "λ ›"), p.finder.field(d.W-4, "Enter searches now"))
	d.Gap()
	// As many rows for one hit as for all: the field stays where it is while it is typed in.
	d.Scroll("hits", min(20, d.Left(6)), false, func(d *ui.Doc) {
		if p.finder.waiting(d) {
			return
		}
		w := p.finder.attrWidth(d.W)
		for _, r := range p.finder.hits {
			label := p.Label
			if p.busy == r.Attr {
				label = "Working…"
			}
			d.Row(ui.Row{Key: r.Attr, Text: hitLine(r, ui.Strong(r.Attr), w), Items: []any{
				ui.Button(label, func() { p.pick(r) }).Name("pick").Off(p.busy != "" && p.busy != r.Attr).Hint(r.Description),
			}})
		}
	})
}

func (p *Picker) pick(r core.PackageResult) {
	if p.busy != "" {
		return
	}
	p.busy = r.Attr
	defer func() { p.busy = "" }()
	p.Pick(r)
}
