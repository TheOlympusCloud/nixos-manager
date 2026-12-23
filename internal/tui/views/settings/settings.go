// Package settings has the console's settings and those of the server.
package settings

import (
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type settings struct {
	*app.App
	general  *general
	forgejo  *forgejo
	notify   *notify
	secrets  *secrets
	tokens   *tokens
	sections []section
}

// section is a part of the settings: the route settings/<id> opens it.
type section struct {
	id, label string
	draw      func(d *ui.Doc)
}

// Settings is the page.
func Settings(a *app.App) app.View {
	v := &settings{App: a, general: &general{App: a}, forgejo: newForgejo(a), notify: newNotify(a), secrets: newSecrets(a), tokens: &tokens{App: a}}
	v.sections = []section{
		{"", "General", v.general.draw},
		{"forgejo", "Forgejo", v.forgejo.draw},
		{"notifications", "Notifications", v.notify.draw},
		{"secrets", "Secrets", v.secrets.draw},
		{"tokens", "API tokens", v.tokens.draw},
		{"shortcuts", "Shortcuts", app.Keys},
	}
	return v
}

func (v *settings) Draw(d *ui.Doc) {
	d.Title("Settings", "The repository this console edits, notifications, secrets, API access, and shortcuts")
	at := v.sections[0]
	var tabs []ui.Tab
	for _, s := range v.sections {
		tabs = append(tabs, ui.Tab{ID: s.id, Label: s.label})
		if s.id == v.Route.Part(0) {
			at = s
		}
	}
	d.Tabs(tabs, at.id, func(id string) { v.Open(app.Link("settings", id)) })
	d.Gap()
	d.In(at.id, func() { at.draw(d) })
	if at.id != "secrets" && len(v.secrets.shown) > 0 { // values stay on screen, not behind it
		v.Later(func() { clear(v.secrets.shown) })
	}
}

// fold is text in rows of at most w cells, for a list of names: it cuts what is
// longer than a row, such as an address.
func fold(w int, s ui.Span) []any {
	var out []any
	for _, l := range ui.L(s).Wrap(w, "") {
		out = append(out, l)
	}
	return out
}

// output shows text in a frame of at most h rows, which scroll; with end it opens at the end.
func output(d *ui.Doc, name, text string, h int, end bool) {
	d.Frame(ui.Frame{Kind: ui.Square}, func(d *ui.Doc) {
		var rows []ui.Line
		for l := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
			rows = append(rows, ui.L(l).Wrap(d.W-2, "")...)
		}
		d.Scroll(name, min(h, len(rows)), end, func(d *ui.Doc) { d.Lines(rows) })
	})
}

// numbered lists what to do, in order.
func numbered(d *ui.Doc, steps ...ui.Line) {
	for i, s := range steps {
		d.Hang(ui.Muted(string(rune('1'+i))+"."), s)
	}
}

// failed says why an edit was refused; nothing when it was not.
func failed(d *ui.Doc, why string) {
	if why != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, why))
	}
}
