// Package home has the homes home-manager makes: a user's on a machine, and the
// standalone ones.
package home

import (
	"fmt"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/options"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/packages"
)

// base is what both kinds of home have: packages, options and files in ~.
type base struct {
	*app.App
	busy    map[string]bool
	newFile *ui.Input
}

func newBase(a *app.App) base { return base{a, map[string]bool{}, &ui.Input{}} }

// run does what key names, unless it is under way already.
func (b *base) run(key string, fn func()) {
	if b.busy[key] {
		return
	}
	b.busy[key] = true
	defer delete(b.busy, key)
	fn()
}

// prose is a muted paragraph with links in it.
func prose(d *ui.Doc, parts ...any) {
	var items []any
	for _, p := range parts {
		if s, ok := p.(string); ok {
			for _, w := range strings.Fields(s) {
				items = append(items, ui.Muted(w))
			}
		} else {
			items = append(items, p)
		}
	}
	d.Flow(items...)
}

func problem(d *ui.Doc, text string) {
	if text != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, text))
	}
}

// ---- packages ----

// packages lists a home's packages; act is what can be done to one, or nil.
func (b *base) packages(d *ui.Doc, rows []logic.PackageRow, none string, act func(p logic.PackageRow) *ui.Ctl) {
	if len(rows) == 0 {
		d.Text(ui.Muted(none))
		return
	}
	var cells []ui.Cells
	for _, p := range rows {
		name, from := ui.L(ui.Strong(p.Name)), ui.L(ui.Faint("· home-manager configuration"))
		switch {
		case p.Removed:
			where := "here"
			if p.RemovedShared {
				where = "on every machine"
			}
			name = ui.L(ui.Span{Text: p.Name, Style: ui.Style{FG: ui.FgFaint, Strike: true}})
			from = ui.L(ui.Paint(ui.Yellow, "⌫ Removed "+where))
		case p.Attr != "":
			from = ui.L(ui.Paint(ui.Accent, "✎ Set here"))
		case p.SharedAttr != "":
			from = ui.L(ui.Paint(ui.Accent, "⇉ Every machine"), ui.Faint(" · "+logic.SharedFile))
		}
		if p.Pending && b.Computing {
			from = append(ui.L(d.Spin(), " Adding…  "), from...)
		} else if p.Pending {
			from = append(ui.L(ui.Paint(ui.Accent, "◐"), " Adding  "), from...)
		}
		cells = append(cells, ui.Cells{Row: ui.Row{Key: p.Name, Items: []any{act(p)}}, Cells: []ui.Line{name, from}})
	}
	d.Table([]ui.Head{{Text: "Package", Max: 40}, {Text: "From", Grow: true}}, cells)
}

func installed(rows []logic.PackageRow) ui.Span {
	n := 0
	for _, p := range rows {
		if !p.Removed {
			n++
		}
	}
	return ui.Muted(fmt.Sprint(n))
}

// picker searches nixpkgs and adds what is picked to a user's home, or with no
// user to a standalone one.
func (b *base) picker(target, user string) *packages.Picker {
	return packages.NewPicker(b.App, "Add", "", func(hit core.PackageResult) { b.AddPackages(target, user, []string{hit.Attr}) })
}

// ---- programs and options ----

// options lists the programs a home turns on and the options set here, without
// the first skip parts of their names. open shows the options; nil when they
// cannot be changed.
func (b *base) options(d *ui.Doc, programs []string, set []logic.ManagedOption, skip int, none string, open func(query, selected string)) {
	d.Section("Programs and options")
	var chips []any
	for _, p := range programs {
		face := ui.L(ui.Paint(ui.GPrograms, p), " ")
		if open == nil {
			chips = append(chips, face)
			continue
		}
		chips = append(chips, ui.LinkOn(face, func() { open("programs."+p+".", "") }).Name("program:"+p).Hint("The options of programs."+p))
	}
	d.Flow(chips...)
	for _, o := range set {
		name := logic.PathName(o.Path[skip:])
		d.Row(ui.Row{Key: "option:" + o.Name, Text: ui.L(name, "  ", ui.Muted(logic.ShowValue(o.Value))), Do: func() { open("", o.Name) }, Hint: "Change " + name})
	}
	if len(set) == 0 && none != "" {
		d.Text(ui.Muted(none+": "), ui.Strong("Options"), ui.Muted(" searches every home-manager option."))
	}
}

func (b *base) browser(target, query, selected string, scope *options.Scope) *options.Browser {
	o := options.NewBrowser(b.App, target, query)
	o.Selected, o.Scope, o.Stacked = selected, scope, true
	return o
}

func (b *base) drawer(title string, w int, draw func(*ui.Doc)) {
	b.Show(&app.Dialog{Title: title, Kind: ui.Heavy, W: w, Draw: draw})
}

// ---- files in ~ ----

// filesIn are the paths of the repository's files under a folder, relative to it.
func (b *base) filesIn(dir string) []string {
	var out []string
	for _, e := range b.Entries {
		if f, ok := strings.CutPrefix(e.Path, dir); ok && !e.Dir {
			out = append(out, f)
		}
	}
	return out
}

func (b *base) exists(path string) bool {
	return slices.ContainsFunc(b.Entries, func(e core.Entry) bool { return e.Path == path })
}

// nix is the button that opens a home's own module in Code, written first when
// there is none.
func (b *base) nix(path, template, what, whose string) *ui.Ctl {
	verb := "Create"
	if b.exists(path) {
		verb = "Edit"
	}
	return ui.Button(verb+" "+what, func() { b.run("nix", func() { b.OpenOrCreate(path, template) }) }).Name("nix").
		Hint(whose + "'s own home-manager module, " + path)
}

// file is a file of the repository that is linked into a home.
func (b *base) file(d *ui.Doc, dir, f, note, home string, can bool) {
	var del *ui.Ctl
	if can {
		del = ui.Link("Delete", func() { b.deleteFile(dir, f, home) }).Hint("Delete ~/" + f)
	}
	d.Row(ui.Row{Key: dir + f, Text: ui.L(ui.Paint(ui.Accent, "~/"+f), ui.Muted(note)), Do: func() { b.Open(app.CodeLink(dir + f)) }, Hint: "Open " + dir + f + " in Code", Items: []any{del}})
}

func (b *base) deleteFile(dir, f, home string) {
	if !b.Confirm(app.Spec{
		Title: "Delete ~/" + f + "?", OK: "Delete", Danger: true,
		Message: dir + f + " is deleted from the repository, so home-manager no longer links it into " + home + ".",
	}) {
		return
	}
	b.run("file:"+dir+f, func() {
		b.Report(b.API.Remove(dir+f), "Could not delete "+f)
		b.Refresh()
	})
}

// linked lists what home-manager links into ~ from modules and programs, not
// from the files here (own).
func linked(d *ui.Doc, files, own []string) {
	for _, f := range files {
		if !slices.Contains(own, f) {
			d.Line(ui.Muted("~/"+f), ui.Faint(" · from home-manager modules"))
		}
	}
}

// addFile asks for the path of a new file, none of taken; create makes it and
// says whether it did.
func (b *base) addFile(d *ui.Doc, taken []string, create func(f string) bool) {
	why := logic.HomePathProblem(b.newFile.Text(), taken)
	add := func() {
		if f := b.newFile.Trim(); f != "" && why == "" {
			b.run("new-file", func() {
				if create(f) {
					b.newFile.Set("")
				}
			})
		}
	}
	d.Gap()
	d.Ask("New file, relative to ~",
		ui.Field{In: b.newFile, Name: "new-file", W: min(44, d.W), Hint: ".config/starship.toml", Enter: add}.Ctl(),
		ui.Button("Create and edit", add).Name("create-file").Off(b.newFile.Trim() == "" || why != ""))
	problem(d, why)
}

// ---- forms ----

// ask is a field in a row of a form, its label above it.
func ask(label string, f ui.Field) ui.Col {
	return ui.Col{Share: 1, Draw: func(d *ui.Doc) {
		f.W = min(d.W, 44)
		d.Ask(label, f.Ctl())
	}}
}

// form draws fields in a row with the button that sends them, w cells wide, at
// its end; one under another where there are fewer than low cells.
func form(d *ui.Doc, low, w int, send *ui.Ctl, fields ...ui.Col) {
	d.Gap()
	if d.W < low {
		d.Columns(low, fields...)
		d.Flow(send)
		return
	}
	d.Columns(low, append(fields, ui.Col{W: w, Draw: func(d *ui.Doc) { d.Ask("", send) }})...)
}
