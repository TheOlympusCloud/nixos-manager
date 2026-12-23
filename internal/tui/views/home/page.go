package home

import (
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// page is a standalone home-manager configuration (homeConfigurations.<name>):
// its packages, options, files and Nix, edited as home:<name>.
type page struct {
	base
	name, target string
}

// Page is a standalone home: machines/home:<name>.
func Page(a *app.App) app.View {
	target := a.Route.Part(0)
	return &page{base: newBase(a), name: strings.TrimPrefix(target, logic.Home), target: target}
}

func (v *page) Draw(d *ui.Doc) {
	v.Gate(d, func() {
		h := v.Home(v.target)
		if h == nil {
			d.Frame(ui.Frame{Kind: ui.Dash, Title: "No home configuration called “" + v.name + "”"}, func(d *ui.Doc) {
				d.Text("It is not in ", ui.Code("homeConfigurations"), " of the working copy. It may have been renamed or removed.")
				d.Flow(ui.Button("All machines", func() { v.Open("machines") }))
			})
			return
		}
		// here: it loads the managed.json that edits here are written to.
		here := logic.HomeEditable(*h)
		var managed *core.ManagedView
		if here {
			managed = v.ManagedOf(v.target)
		}
		v.head(d, h, here, managed != nil)
		if h.Error != "" {
			v.broken(d, h.Error)
			return
		}
		v.packages(d, h, managed)
		var set []logic.ManagedOption
		none, open := "", func(query, selected string) { v.browse(query, selected) }
		if managed != nil {
			set, none = logic.ManagedOptions(managed.Settings), "Nothing set here yet"
		} else {
			open = nil
		}
		v.base.options(d, h.Programs, set, 0, none, open)
		v.files(d, h, managed != nil)
	})
}

func (v *page) head(d *ui.Doc, h *core.Home, here, editable bool) {
	dir := logic.HomeDir(v.name)
	d.Big(h.Name)
	kind := ui.L("home-manager")
	switch {
	case h.Error != "":
		d.Flow(kind, app.Badge(ui.Err, "Does not evaluate"))
	case v.IsPending(v.target) && v.Computing:
		d.Flow(kind, ui.L(d.Spin(), " Re-evaluating"))
	case here:
		d.Flow(ui.OK.Mark(), kind, ui.Paint(ui.Accent, "✎ Editable here"))
		d.Text(ui.Muted("Packages and options can be changed here; they are kept in " + *h.ManagedFile + "."))
	default:
		items := []any{ui.OK.Mark(), kind, ui.Paint(ui.Purple, "λ Code only")}
		if core.ValidHomeName(h.Name) {
			items = append(items, ui.Link("Turn on editing", func() { TurnOnEditing(v.App, v.name, true) }))
		}
		d.Flow(items...)
		if core.ValidHomeName(h.Name) {
			d.Text(ui.Muted(h.Name + " does not load " + dir + "/managed.json, so it is changed in its Nix files."))
		} else {
			d.Text(ui.Muted("Only a name of letters, digits and _ . @ + - can be edited here."))
		}
	}
	d.Text(ui.Muted("A standalone home-manager configuration ("), ui.Code("homeConfigurations"), ui.Muted("), for a machine that is not NixOS or not managed here."))
	if h.ManagedFile != nil && !here && core.ValidHomeName(h.Name) {
		d.Note(ui.Warn, "It loads "+*h.ManagedFile+", but edits here go to "+dir+"/managed.json: load that one instead, with the line Turn on editing gives.")
	}
	if editable {
		d.Flow(v.nix(dir+"/custom.nix", logic.StandaloneNixTemplate(v.name), "Nix", v.name),
			ui.Button("Options", func() { v.browse("", "") }).Hint("Search every home-manager option"))
	}
	d.Gap()
}

func (v *page) broken(d *ui.Doc, text string) {
	d.Frame(ui.Frame{Tone: ui.Err, Title: "Evaluation failed"}, func(d *ui.Doc) {
		d.Pre(text, ui.Fg)
		d.Gap()
		var open *ui.Ctl
		if file := app.ErrorFile(text); file != "" {
			open = ui.ButtonAs(ui.Primary, "Open "+file, func() { v.Open(app.CodeLink(file)) })
		}
		d.Flow(open, ui.Button("Evaluate again", v.EvaluateAgain).Off(v.Computing))
	})
}

func (v *page) packages(d *ui.Doc, h *core.Home, managed *core.ManagedView) {
	rows := logic.StandaloneRows(*h, managed)
	tools := []any{installed(rows)}
	if managed != nil {
		tools = append(tools, ui.ButtonAs(ui.Primary, "Add packages", func() {
			v.drawer("Add packages to "+v.name, 90, v.picker(v.target, "").Draw)
		}))
	}
	d.Section("Packages", tools...)
	v.base.packages(d, rows, "No packages in "+v.name+".", func(p logic.PackageRow) *ui.Ctl {
		switch {
		case managed == nil:
			return nil
		case p.Removed:
			return ui.Button("Restore", func() {
				v.run(p.Name, func() { v.RestorePackages(v.target, "", []string{p.Name}) })
			}).Off(!slices.Contains(managed.RemovedPackages, p.Name))
		}
		return ui.Link("Remove", func() { v.remove(p, *h.ManagedFile) }).Hint("Remove " + p.Name + " from " + v.name + " (you can undo)")
	})
}

func (v *page) remove(p logic.PackageRow, file string) {
	if p.Attr != "" {
		v.run(p.Name, func() { v.RemovePackages(v.target, "", []string{p.Attr}) })
		return
	}
	if v.Confirm(app.Spec{
		Title: "Remove " + p.Name + " from " + v.name + "?", OK: "Remove",
		Message: p.Name + " comes from " + v.name + "'s home-manager configuration (a module or a program), which stays as it is: it is taken out of its packages by name, in " + file + ". Restore puts it back.",
	}) {
		v.run(p.Name, func() { v.ExcludePackages(v.target, "", []string{p.Name}) })
	}
}

func (v *page) browse(query, selected string) {
	v.drawer(v.name+"'s home-manager options", 110, v.browser(v.target, query, selected, nil).Draw)
}

func (v *page) files(d *ui.Doc, h *core.Home, editable bool) {
	dir := logic.HomeDir(v.name) + "/files/"
	own := v.filesIn(dir)
	d.Section("Files in ~")
	if editable {
		d.Text(ui.Muted("Kept in "), ui.Code(dir), ui.Muted(" and linked into the home ("), ui.Code("home.file"), ui.Muted("). They are copied to the Nix store, which every user of the machine can read: never keep a token or password here."))
		d.Gap()
	}
	for _, f := range own {
		v.file(d, dir, f, "", "the home", editable)
	}
	linked(d, h.Files, own)
	if editable {
		v.addFile(d, own, func(f string) bool { return v.OpenOrCreate(dir+f, "") })
	}
}
