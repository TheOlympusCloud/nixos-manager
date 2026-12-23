package machines

import (
	"fmt"
	"strings"
	"sync"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// memory is what outlives the pages of this package while the console runs:
// they go when their route is left, a download and a fetched key do not.
type memory struct {
	keys      map[string]*keyStep  // by machine
	downloads map[string]*download // by ISO
}

var memories sync.Map // by *app.App

func memoryOf(a *app.App) *memory {
	m, _ := memories.LoadOrStore(a, &memory{map[string]*keyStep{}, map[string]*download{}})
	return m.(*memory)
}

// step is a numbered step of a list.
func step(d *ui.Doc, n int, draw func(*ui.Doc)) {
	d.Gap()
	d.Columns(0,
		ui.Col{W: 2, Draw: func(d *ui.Doc) {
			d.Line(ui.Span{Text: fmt.Sprintf("%d.", n), Style: ui.Style{FG: ui.Accent, Bold: true}})
		}},
		ui.Col{Share: 1, Draw: draw})
}

// command is something to run elsewhere, with its Copy button and why that is off.
func command(d *ui.Doc, text string, copy *ui.Ctl, why string) {
	code := ui.L(ui.Span{Text: text, Style: ui.Style{FG: ui.FgStrong, BG: ui.BgInput}})
	if code.Width()+12 <= d.W {
		d.Flow(code, copy, ui.Muted(why))
		return
	}
	d.Text(code)
	d.Flow(copy, ui.Muted(why))
}

func copyButton(a *app.App, text, what string) *ui.Ctl {
	return ui.Button("Copy", func() { a.Copy(text, what) }).Name("copy:" + what).Hint("Copy " + what)
}

// prose is a paragraph with links among its words; a link's label has the
// punctuation that follows it.
func prose(d *ui.Doc, parts ...any) {
	var words []any
	for _, p := range parts {
		s, ok := p.(ui.Span)
		if !ok {
			words = append(words, p)
			continue
		}
		for _, w := range strings.Fields(s.Text) {
			words = append(words, ui.Span{Text: w, Style: s.Style})
		}
	}
	d.Flow(words...)
}

// problem says what is wrong with a field.
func problem(d *ui.Doc, text string) { d.Note(ui.Err, ui.Paint(ui.Red, text)) }

// warn is a remark that does not stop anything.
func warn(d *ui.Doc, text string) { d.Note(ui.Warn, ui.Paint(ui.Yellow, text)) }
