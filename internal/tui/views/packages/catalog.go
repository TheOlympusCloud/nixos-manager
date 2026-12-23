package packages

import (
	"cmp"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// catalog is the drawer of popular services, each added with one button.
type catalog struct {
	*app.App
	name   string
	filter *ui.Input
	busy   string // the recipe being added
}

func (v *servicesTab) catalog() {
	c := &catalog{App: v.App, name: v.name, filter: &ui.Input{}}
	v.Show(&app.Dialog{Title: "Popular services for " + v.name, Kind: ui.Heavy, W: 100, Draw: c.draw})
}

var recipeNames = func() []string {
	var out []string
	for _, r := range logic.Recipes {
		out = append(out, logic.PathName(r.Settings[0].Path))
	}
	return out
}()

// state is on, partial (a write after the first one failed), off, missing (this
// NixOS has no such option), or unknown.
func (c *catalog) state(h core.Host, vals *app.Values, r logic.Recipe) string {
	path := r.Settings[0].Path
	var here *any
	if v, ok := c.ManagedValue(h.Name, path); ok {
		here = &v
	}
	switch e := logic.Effective(vals.Of(logic.PathName(path), h.Name), here, h.ManagedFile, c.Managed[h.Name] != nil); {
	case e == nil || e.State == "error":
		return "unknown"
	case e.State == "missing":
		return "missing"
	case e.Value != true:
		return "off"
	}
	if here != nil {
		for _, s := range r.Settings {
			if v, _ := c.ManagedValue(h.Name, s.Path); v != s.Value {
				return "partial"
			}
		}
	}
	return "on"
}

func (c *catalog) add(r logic.Recipe) {
	if c.busy != "" {
		return
	}
	c.busy = r.ID
	ok := true
	c.Quietly(func() {
		for _, s := range r.Settings {
			if ok = ok && c.SetOption(c.name, s.Path, s.Value, ""); !ok {
				return
			}
		}
	})
	c.busy = ""
	if ok {
		c.Toast(app.Toast{Kind: app.ToastOK, Title: "Added " + r.Name, Actions: c.ViewChanges(),
			Text: r.Name + " is turned on in " + c.name + "'s managed settings. Check and commit to deploy it."})
	}
}

func (c *catalog) draw(d *ui.Doc) {
	host := c.Host(c.name)
	if host == nil {
		return
	}
	h := *host
	vals := c.ValuesOf(recipeNames, h.Name)
	d.Text(ui.Muted("Common services, ready to go. Adding one sets the options below in " + h.Name + "'s managed settings; review and commit in Changes to deploy it."))
	d.Gap()
	d.Flow(ui.Paint(ui.Accent, "λ ›"), ui.Field{In: c.filter, Name: "filter", W: d.W - 4, Search: true, Hint: "Filter: media, backup, containers…"}.Ctl().Auto())
	why := vals.Err
	for _, name := range recipeNames {
		if v := vals.Of(name, h.Name); why == "" && v != nil { // its Add stays off
			why = v.Error
		}
	}
	if why != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, "Could not read the current values: "+why))
	}
	if vals.Loading {
		d.Busy(ui.Muted("Reading what " + h.Name + " runs today…"))
	}
	// A port list set here replaces the whole option, so a recipe's openFirewall adds nothing.
	if _, set := c.ManagedValue(h.Name, []string{"networking", "firewall", "allowedTCPPorts"}); set {
		d.Note(ui.Warn, ui.Paint(ui.Yellow, h.Name+"'s open ports are set here as one list, so services cannot open their own ports. After adding one that needs a port, add it in Network & storage."))
	}
	q, category := strings.ToLower(c.filter.Trim()), ""
	for _, r := range logic.Recipes {
		if !strings.Contains(strings.ToLower(r.Name+" "+r.Summary+" "+r.Category), q) {
			continue
		}
		if r.Category != category {
			category = r.Category
			d.Section(category)
		} else {
			d.Gap()
		}
		c.recipe(d, h, vals, r)
	}
	if category == "" {
		d.Gap()
		d.Text(ui.Muted("Nothing matches “" + c.filter.Text() + "”. The Add service or program search covers every NixOS option."))
	}
}

func (c *catalog) recipe(d *ui.Doc, h core.Host, vals *app.Values, r logic.Recipe) {
	state := c.state(h, vals, r)
	var is any
	switch state {
	case "on":
		is = app.Badge(ui.OK, "On")
	case "missing":
		is = ui.Faint("○ Not in this NixOS")
	default:
		look, label := ui.Primary, "Add"
		switch {
		case c.busy == r.ID:
			label = "Adding…"
		case state == "partial":
			label = "Finish adding"
		case state == "unknown":
			look = ui.Normal
		}
		is = ui.ButtonAs(look, label, func() { c.add(r) }).Name("add").Off(state == "unknown" || c.busy != "" && c.busy != r.ID)
	}
	d.Row(ui.Row{Key: r.ID, Text: ui.L(ui.Strong(r.Name)), Items: []any{is}})
	d.Indent(2, func(d *ui.Doc) {
		d.Text(ui.Muted(r.Summary))
		if state == "on" && r.URL != "" {
			d.Text(ui.Muted("Open "), ui.Code(strings.Replace(r.URL, "<machine>", cmp.Or(h.HostName, h.Name), 1)), ui.Muted(" once deployed."))
		}
		var sets []any
		for _, s := range r.Settings {
			sets = append(sets, ui.Faint(logic.PathName(s.Path)+" = "+logic.ShowValue(s.Value)+";"))
		}
		d.Flow(sets...)
	})
}
