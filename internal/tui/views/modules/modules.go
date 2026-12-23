// Package modules has the fleet modules: the list and a module's own page.
package modules

import (
	"fmt"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// Modules is the list, and modules/<name> a module's page.
func Modules(a *app.App) app.View {
	if name := a.Route.Part(0); name != "" {
		return newPage(a, name)
	}
	return &list{App: a, name: &ui.Input{}, about: &ui.Input{}}
}

type list struct {
	*app.App
	asked bool // for the modules, once

	creating    bool
	name, about *ui.Input
	busy        bool
}

func (v *list) Draw(d *ui.Doc) {
	if !v.asked {
		v.asked = true
		v.Later(v.LoadModules)
	}
	v.Gate(d, func() { v.draw(d) })
}

func (v *list) draw(d *ui.Doc) {
	d.Title("Modules", "Packages and settings bundled as a NixOS module, turned on machine by machine, with options each machine can set its own way. Kept in "+logic.ModuleFolder+"/.",
		ui.ButtonAs(ui.Primary, "New module", func() { v.creating = !v.creating }))
	hosts := v.Healthy()
	var older []string // they load managed.json, but their managed.nix cannot apply modules yet
	for _, h := range hosts {
		if h.ManagedFile != nil && !logic.UsesModules(h) {
			older = append(older, h.Name)
		}
	}
	if len(older) > 0 {
		load := "loads"
		if len(older) > 1 {
			load = "load"
		}
		d.Frame(ui.Frame{Tone: ui.Warn, Title: "An older managed.nix"}, func(d *ui.Doc) {
			d.Note(ui.Warn, strings.Join(older, ", ")+" "+load+" a ", ui.Code("modules/managed.nix"), " that cannot apply modules yet.")
			d.Flow(ui.Button("Update managed.nix", func() { v.UpdateManagedModule(false) }))
		})
		d.Gap()
	}
	if v.creating {
		d.In("new", func() { d.Frame(ui.Frame{Kind: ui.Dash, Title: "New module"}, v.form) })
		d.Gap()
	}
	switch {
	case v.App.Modules == nil:
		d.Busy(ui.Muted("Reading the modules…"))
	case len(v.App.Modules) == 0:
		d.Frame(ui.Frame{Kind: ui.Dash, Title: "No modules yet."}, func(d *ui.Doc) {
			d.Text(ui.Muted("A module groups packages, services and option values (a media server, a desktop, a build machine) so a machine gets them all with one switch, and can set the module's options its own way."))
		})
	default:
		v.table(d, hosts)
		d.Gap()
		d.Text(ui.Muted(logic.Plural(len(v.App.Modules), "module") + ". A machine's Modules tab turns them on and sets their options."))
	}
}

func (v *list) table(d *ui.Doc, hosts []core.Host) {
	heads := []ui.Head{{Text: "Module", Max: 30}, {Text: "Description", Grow: true}, {Text: "Options", Right: true}, {Text: "Packages", Right: true}, {Text: "On", Max: d.W / 3}}
	var rows []ui.Cells
	for _, m := range v.App.Modules {
		on := logic.MachinesWith(hosts, m.Name)
		r := ui.Cells{Row: ui.Row{Key: m.Name, Do: func() { v.Open(app.Link("modules", m.Name)) }}}
		name := ui.L(ui.Paint(ui.Accent, m.Name))
		if m.Error != "" {
			r.Hint = m.Error
			r.Cells = []ui.Line{name, append(app.Badge(ui.Err, "Cannot be read"), ui.L(" "+logic.FirstLine(m.Error))...)}
		} else {
			where := ui.L(ui.Muted("No machine"))
			if r.Hint = m.Description; len(on) > 0 {
				where = ui.L(strings.Join(on, ", "))
				r.Hint = "On " + strings.Join(on, ", ")
			}
			r.Cells = []ui.Line{name, ui.L(m.Description), ui.L(fmt.Sprint(len(m.Options))), ui.L(fmt.Sprint(len(m.Packages))), where}
		}
		rows = append(rows, r)
	}
	d.Table(heads, rows)
}

func (v *list) problem() string {
	name := v.name.Text()
	switch {
	case name == "":
	case !core.ValidModuleName(name):
		return "Letters, digits, _ and -, starting with a letter or _"
	case slices.ContainsFunc(v.App.Modules, func(m core.FleetModule) bool { return m.Name == name }):
		return "There is already a module " + name
	}
	return ""
}

func (v *list) form(d *ui.Doc) {
	d.Ask("Name", ui.Field{In: v.name, Name: "name", W: min(d.W, 40), Hint: "media", Enter: v.create}.Ctl())
	if p := v.problem(); p != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, p))
	} else {
		name := v.name.Text()
		if name == "" {
			name = "<name>"
		}
		d.Text(ui.Muted("Machines turn it on with fleet.modules." + name + ".enable"))
	}
	d.Ask("Description", ui.Field{In: v.about, Name: "about", W: min(d.W, 72), Hint: "Jellyfin, its firewall and the media disk", Enter: v.create}.Ctl())
	d.Gap()
	label := "Create module"
	if v.busy {
		label = "Creating…"
	}
	d.Flow(ui.ButtonAs(ui.Primary, label, v.create).Name("create").Off(v.name.Text() == "" || v.problem() != ""), ui.Button("Cancel", func() { v.creating = false }))
}

func (v *list) create() {
	name := v.name.Text()
	if v.busy || name == "" || v.problem() != "" {
		return
	}
	v.busy = true
	made := v.CreateModule(name, v.about.Text())
	v.busy = false
	if made {
		v.creating = false
		v.name.Set("")
		v.about.Set("")
		v.Open(app.Link("modules", name))
	}
}
