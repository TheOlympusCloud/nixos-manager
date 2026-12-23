package home

import (
	"fmt"
	"slices"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// TurnOnEditing is the dialog that makes a target Editable here: a machine by
// name, or with home a standalone home. It returns when it closes.
func TurnOnEditing(a *app.App, name string, home bool) {
	line, file, module := "(import ./modules/managed.nix ./hosts/"+name+"/managed.json)", "hosts/"+name+"/managed.json", "modules/managed.nix"
	if home {
		line, file, module = logic.HomeEditingLine(name), logic.HomeDir(name)+"/managed.json", logic.HomeModule
	}
	var where app.Res[*logic.FlakeEdit]
	dlg := &app.Dialog{Title: "Turn on editing for " + name, Tone: ui.Info, W: 104}
	step := func(d *ui.Doc, n string, draw func(d *ui.Doc)) {
		d.Gap()
		d.Columns(0, ui.Col{W: 3, Draw: func(d *ui.Doc) { d.Line(ui.L(" " + n + " ").Reverse(ui.Accent)) }}, ui.Col{Share: 1, Draw: draw})
	}
	dlg.Draw = func(d *ui.Doc) {
		d.Text("Editing here keeps the packages and options you set in ", ui.Code(file), ". Your hand-written Nix stays as it is; a value set here wins over it.")
		step(d, "1", func(d *ui.Doc) {
			if home {
				d.Text("Add this line to the ", ui.Code("modules"), " of ", ui.Code(`homeConfigurations."`+name+`"`), " in ", ui.Code("flake.nix"), ", the list its ", ui.Code("homeManagerConfiguration"), " gets:")
			} else {
				where.Load(a, name, func() (*logic.FlakeEdit, error) {
					f, err := a.API.File("flake.nix")
					return logic.EditingPreview(f.Content, name), err
				})
				d.Text("Add this line to "+name+"'s ", ui.Code("modules"), " in ", ui.Code("flake.nix"), ":")
			}
			d.Pre(line, ui.FgStrong)
			d.Flow(ui.Button("Copy", func() { a.Copy(line, "the line") }))
			switch {
			case where.Val != nil:
				d.Frame(ui.Frame{Kind: ui.Square, Title: "Where it goes in flake.nix"}, func(d *ui.Doc) { preview(d, where.Val) })
			case where.Ready || where.Err != nil:
				d.Text(ui.Muted("flake.nix does not import "), ui.Code("./hosts/"+name), ui.Muted(" on a line of its own (a helper function may build the machines): add the line to the list of modules that builds "+name+"."))
			}
			if !slices.ContainsFunc(a.Entries, func(e core.Entry) bool { return e.Path == module }) {
				d.Note(ui.Warn, "This repository has no "+module+" yet.")
				d.Flow(ui.Button("Create it", func() { a.UpdateManagedModule(home) }))
			}
		})
		step(d, "2", func(d *ui.Doc) {
			d.Text("Save, then review and commit it in Changes. "+name+" becomes ", ui.Strong("Editable here"), " as soon as it is evaluated again; ", ui.Code("managed.json"), " is created with your first change.")
		})
		d.Gap()
		d.Flow(ui.ButtonAs(ui.Primary, "Open flake.nix", func() { dlg.Close(); a.Open(app.CodeLink("flake.nix")) }).Auto(), ui.Button("Close", dlg.Close))
	}
	a.Show(dlg)
}

// preview is the line among those around it.
func preview(d *ui.Doc, p *logic.FlakeEdit) {
	row := func(n int, sign string, c ui.Color, text string) {
		d.Hang(ui.L(ui.Faint(fmt.Sprintf("%4d ", n)), ui.Paint(c, sign)), ui.Paint(c, text))
	}
	for i, l := range p.Before {
		row(p.At-len(p.Before)+i, " ", ui.FgMuted, l)
	}
	row(p.At, "+", ui.Green, p.Line)
	for i, l := range p.After {
		row(p.At+1+i, " ", ui.FgMuted, l)
	}
}
