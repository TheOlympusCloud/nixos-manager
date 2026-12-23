// Package packages has what is installed: the matrices of packages and
// services, their tabs on a machine's page, and the package search.
package packages

import (
	"fmt"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// source is where something is set, by its glyph and colour.
type source struct {
	glyph, label string
	color        ui.Color
}

var (
	setHere  = source{"✎", "Set here", ui.Green}
	setAll   = source{"⇉", "Every machine", ui.Accent}
	inCode   = source{"λ", "In code", ui.FgMuted}
	standard = source{"·", "Default", ui.FgFaint}
)

func (s source) line(text string) ui.Line { return ui.L(ui.Paint(s.color, s.glyph+" "+text)) }

// chip is text with some room after it, for one of several in a row.
func chip(parts ...any) ui.Line { return append(ui.L(parts...), ui.Span{Text: " "}) }

// words are a sentence that wraps around the controls in it.
func words(text string) []any {
	var out []any
	for w := range strings.FieldsSeq(text) {
		out = append(out, ui.Muted(w))
	}
	return out
}

// repoFiles are the files that are not NixOS's own.
func repoFiles(files []string) []string {
	return slices.DeleteFunc(slices.Clone(files), func(f string) bool { return !logic.IsRepoFile(f) })
}

const page = 300 // rows drawn at first, and more on demand

func showMore(d *ui.Doc, rows int, limit *int) {
	if rows > *limit {
		d.Flow(ui.Button(fmt.Sprintf("Show %d more", min(page, rows-*limit)), func() { *limit += page }).Name("more"),
			ui.Muted(fmt.Sprintf("%d of %d shown", *limit, rows)))
	}
}

func managedFile(h core.Host) string {
	if h.ManagedFile == nil {
		return ""
	}
	return *h.ManagedFile
}
