package machines

import (
	"regexp"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// Card is a machine in three rows, on the list and in the fleet graph. The
// frame around it has its name and its system.
func Card(a *app.App, d *ui.Doc, h core.Host) {
	if h.Error != "" {
		rows := ui.L(ui.Paint(ui.Red, logic.FirstLine(h.Error))).Wrap(d.W, "")
		if len(rows) > 2 {
			rows = []ui.Line{rows[0], append(rows[1].Cut(d.W-1), ui.Paint(ui.Red, "…"))}
		}
		d.Lines(rows)
		d.Line(app.Badge(ui.Err, "Does not evaluate"))
		return
	}
	pending := a.IsPending(h.Name) && a.Computing
	mark := ui.OK.Mark()
	if pending {
		mark = d.Spin()
	}
	release := ui.L(mark, " NixOS "+h.Release)
	if h.HostName != "" && h.HostName != h.Name {
		release = append(release, ui.L(ui.Muted(" · "), h.HostName)...)
	}
	d.Line(release)
	counts := ui.L(ui.Paint(ui.Accent, "◫"), " ", len(h.Packages), "  ", ui.Paint(ui.GServices, "≋"), " ", len(h.Features), "  "+logic.Plural(len(h.Users), "user"))
	for _, u := range logic.HomeUsers(h) {
		counts = append(counts, ui.Span{Text: " "}, ui.Span{Text: " " + initial(u.Name) + " ", Style: ui.Style{FG: ui.OnAccent, BG: ui.Accent, Bold: true}})
	}
	d.Line(counts)
	switch {
	case pending:
		d.Line(d.Spin(), ui.Paint(ui.Accent, " Re-evaluating"))
	case h.ManagedFile != nil:
		d.Line(ui.Paint(ui.Green, "✎ Editable here"))
	default:
		d.Line(ui.Muted("λ Code only"))
	}
}

func initial(name string) string {
	return strings.ToUpper((alphanumeric.FindString(name) + "?")[:1])
}

var alphanumeric = regexp.MustCompile(`[A-Za-z0-9]`)

// inWords says what the card says in signs, and where the machine is changed.
func inWords(h core.Host) string {
	if h.Error != "" {
		return logic.FirstLine(h.Error)
	}
	s := logic.Plural(len(h.Packages), "package") + ", " + logic.Plural(len(h.Features), "service, program or other feature", "services, programs and other features") + ", " + logic.Plural(len(h.Users), "user")
	var homes []string
	for _, u := range logic.HomeUsers(h) {
		homes = append(homes, u.Name)
	}
	if len(homes) > 0 {
		s += "; home-manager: " + strings.Join(homes, ", ")
	}
	if h.ManagedFile == nil {
		return s + ". Changed in its Nix files"
	}
	return s + ". Changed here, in " + *h.ManagedFile
}
