package options

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

var noteTone = map[string]ui.Tone{"Warning": ui.Warn, "Caution": ui.Warn, "Important": ui.Warn, "Danger": ui.Err}

// drawDocs draws an option's description; its web addresses follow as links.
func drawDocs(d *ui.Doc, blocks []logic.DocBlock, open func(address string)) {
	var links []any
	seen := map[string]bool{}
	for i, b := range blocks {
		for _, s := range b.Text {
			if s.Kind == "link" && !seen[s.URL] {
				seen[s.URL] = true
				links = append(links, ui.Link(s.Text+" ↗", func() { open(s.URL) }).Name(s.URL).Hint(s.URL))
			}
		}
		if i > 0 && !(b.Kind == "item" && blocks[i-1].Kind == "item") && blocks[i-1].Kind != "note" {
			d.Gap()
		}
		d.Indent(2*b.Depth, func(d *ui.Doc) {
			switch b.Kind {
			case "item":
				d.Hang(ui.Muted(b.Mark), voices(b.Text))
			case "note":
				tone, ok := noteTone[b.Text[0].Text]
				if !ok {
					tone = ui.Info
				}
				d.Note(tone, voices(b.Text))
			case "code":
				for line := range strings.SplitSeq(b.Code, "\n") {
					for _, row := range ui.L(ui.Code(line)).Wrap(d.W-2, "") {
						d.Line(append(ui.L(" "), row...).Pad(d.W).On(ui.BgInput))
					}
				}
			default:
				d.Text(voices(b.Text))
			}
		})
	}
	if len(links) > 0 {
		d.Gap()
		d.Flow(links...)
	}
}

func voices(spans []logic.DocSpan) ui.Line {
	var out ui.Line
	for _, s := range spans {
		switch s.Kind {
		case "code":
			out = append(out, ui.Span{Text: s.Text, Style: ui.Style{FG: ui.FgStrong, BG: ui.BgHover}})
		case "strong":
			out = append(out, ui.Strong(s.Text))
		case "em":
			out = append(out, ui.Code(s.Text))
		case "link":
			out = append(out, ui.Span{Text: s.Text, Style: ui.Style{FG: ui.Accent, Underline: true}})
		default:
			out = append(out, ui.Span{Text: s.Text})
		}
	}
	return out
}
