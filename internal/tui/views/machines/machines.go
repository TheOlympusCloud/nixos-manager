// Package machines has the list of machines and all that brings a new one up:
// the wizard, the installer ISO and the install steps.
package machines

import (
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type machines struct {
	*app.App
	filter ui.Input
	wizard bool // it is open
	iso    installer
}

// Machines is the list, with the installer ISO, the standalone homes and the
// flake inputs. machines?new=1 opens the wizard.
func Machines(a *app.App) app.View {
	v := &machines{App: a}
	v.iso = installer{App: a, onNew: v.newMachine}
	return v
}

func (v *machines) newMachine() {
	if v.wizard {
		return
	}
	v.wizard = true
	newWizard(v.App).show()
	v.wizard = false
	if v.Route.Query.Get("new") == "1" { // not when the wizard already moved on to the new machine
		v.Replace("machines")
	}
}

func matches(h core.Host, q string) bool {
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	return has(h.Name) || has(h.HostName) || has(h.System) || slices.ContainsFunc(h.Features, func(f core.Feature) bool { return has(f.Name) })
}

func (v *machines) Draw(d *ui.Doc) {
	if v.Route.Query.Get("new") == "1" && !v.wizard {
		v.Later(v.newMachine)
	}
	tools := []any{ui.ButtonAs(ui.Primary, "+ New machine", v.newMachine)}
	var sub any
	if n := len(v.Hosts()); n > 0 {
		sub = ui.L(logic.Plural(n, "machine")+" in ", ui.Code("nixosConfigurations"))
		tools = append(tools, ui.Paint(ui.Accent, " λ ›"), ui.Field{In: &v.filter, Name: "filter", W: min(44, max(20, d.W-23)), Search: true, Hint: "Filter by name, system or service"}.Ctl())
	}
	d.Title("Machines", sub, tools...)
	v.Gate(d, func() {
		v.cards(d)
		v.iso.draw(d)
		if len(v.Model.Homes) > 0 {
			v.homes(d)
		}
		v.inputs(d)
	})
}

func (v *machines) cards(d *ui.Doc) {
	q := strings.ToLower(v.filter.Trim())
	shown := slices.DeleteFunc(slices.Clone(v.Hosts()), func(h core.Host) bool { return !matches(h, q) })
	if len(shown) == 0 {
		d.Text(ui.Muted("No machine matches “" + v.filter.Text() + "”."))
	}
	d.Grid(34, len(shown), func(i int, d *ui.Doc) {
		h := shown[i]
		f := ui.Frame{Title: h.Name, Lift: true}
		if h.System != "" {
			f.Tag = logic.Arch(h.System)
		}
		if h.Error != "" {
			f.Tone = ui.Err
		}
		d.Frame(f, func(d *ui.Doc) {
			Card(v.App, d, h)
			opens(d, h.Name, inWords(h), 3, func() { v.Open(app.MachineLink(h.Name)) })
		})
	})
}

// opens is the last row of a card, under at least so many others: it goes to what the card is about.
func opens(d *ui.Doc, name, hint string, under int, do func()) {
	for d.Len() < under {
		d.Line()
	}
	d.Row(ui.Row{Key: "open:" + name, Text: ui.L(ui.Paint(ui.Accent, "Open "+name)), Do: do, Hint: hint})
}

func (v *machines) homes(d *ui.Doc) {
	d.Section("Home configurations")
	d.Text(ui.Muted("Standalone home-manager configurations ("), ui.Code("homeConfigurations"), ui.Muted("), for machines that are not NixOS or not managed here."))
	d.Grid(34, len(v.Model.Homes), func(i int, d *ui.Doc) {
		h := v.Model.Homes[i]
		f := ui.Frame{Title: h.Name, Lift: true}
		if h.Error != "" {
			f.Tone = ui.Err
		}
		d.Frame(f, func(d *ui.Doc) {
			hint := ""
			if h.Error != "" {
				hint, _, _ = strings.Cut(h.Error, "\n")
				d.Text(ui.Paint(ui.Red, hint))
			} else {
				d.Line(logic.Plural(len(h.Packages), "package") + " · " + logic.Plural(len(h.Programs), "program"))
				var chips []any
				for _, p := range h.Programs {
					chips = append(chips, ui.Paint(ui.GPrograms, p))
				}
				d.Flow(chips...)
				if logic.HomeEditable(h) {
					d.Line(ui.Paint(ui.Green, "✎ Editable here"))
				} else {
					d.Line(ui.Muted("λ Code only"))
				}
			}
			opens(d, h.Name, hint, 0, func() { v.Open(app.MachineLink(logic.Home + h.Name)) })
		})
	})
}

func (v *machines) inputs(d *ui.Doc) {
	d.Section("Flake inputs")
	if len(v.Model.Inputs) == 0 {
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Text(ui.Muted("No "), ui.Code("flake.lock"), ui.Muted(" yet, so the inputs are not pinned. Lock the flake to record the exact revision of nixpkgs and every other input."))
			d.Flow(ui.Button("Lock the flake", func() { v.StartJob(core.JobRequest{Kind: "lock"}) }))
		})
		return
	}
	updating := slices.ContainsFunc(v.Jobs, func(j core.JobInfo) bool {
		return j.Kind == "update" && (j.State == "running" || j.State == "queued")
	})
	update := func(inputs ...string) { v.StartJob(core.JobRequest{Kind: "update", Inputs: inputs}) }
	var rows []ui.Cells
	for _, i := range v.Model.Inputs {
		at := time.Unix(i.LastModified, 0)
		rows = append(rows, ui.Cells{
			Row: ui.Row{Key: "input:" + i.Name, Items: []any{
				ui.Button("Update", func() { update(i.Name) }).Off(updating).Hint("Update " + i.Name + ", now of " + at.Format("2 Jan 2006 15:04")),
			}},
			Cells: []ui.Line{ui.L(ui.Strong(i.Name)), ui.L(ui.Muted(i.URL)), ui.L(ui.Code(i.Rev[:min(12, len(i.Rev))])), ui.L(logic.Ago(at, v.Now()))},
		})
	}
	d.Table([]ui.Head{{Text: "Input"}, {Text: "Source", Grow: true}, {Text: "Revision"}, {Text: "Updated"}}, rows)
	d.Gap()
	d.Flow(ui.Button("Update all inputs", func() { update() }).Off(updating))
	d.Text(ui.Muted("Updates change "), ui.Code("flake.lock"), ui.Muted(" in the working copy; review and commit them from Changes."))
}
