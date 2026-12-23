package fleet

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func (v *fleet) close() {
	id := v.selected
	if _, chip := v.graph.Solo[id]; chip {
		id = "m:" + v.graph.Solo[id].Hosts[0].Host
	}
	v.selected = ""
	v.Focus("graph", id)
}

// inspector is the details of the selected node.
func (v *fleet) inspector(d *ui.Doc) {
	n := v.lookup(v.selected)
	d.Bind("esc", "close details", v.close)
	d.In("inspector", func() {
		h := d.Left(12)
		d.Frame(ui.Frame{Kind: ui.Heavy, Title: "Inspector", Tag: "Esc", H: h}, func(d *ui.Doc) {
			d.Scroll(n.ID, h-2, false, func(d *ui.Doc) {
				title, kind := n.Label, map[string]string{"machine": "Machine", "file": "Repository file", "pkgs": "Packages", "package": "Package", "user": "User", "home": "Home configuration", "input": "Flake input"}[n.Kind]
				if n.Kind == "pkgs" {
					title = n.Of
				}
				d.Big(title)
				if n.Kind == "feature" {
					d.Text(ui.Paint(app.GroupColor(n.Group), "● "), ui.Muted(logic.GroupLabel[n.Group]))
				} else {
					d.Text(ui.Muted(kind))
				}
				d.Gap()
				switch n.Kind {
				case "machine":
					v.ofMachine(d, *n.Host)
				case "feature":
					v.ofFeature(d, n)
				case "file":
					v.ofFile(d, n)
				case "pkgs":
					v.ofPackages(d, n)
				case "package":
					v.ofPackage(d, n)
				case "user":
					v.ofUser(d, n)
				case "home":
					v.ofHome(d, *n.Home)
				case "input":
					v.ofInput(d, *n.Input)
				}
				d.Gap()
				if v.Computing {
					d.Busy(ui.Muted("Re-evaluating; this shows the last evaluation."))
				}
				d.Flow(ui.Button("Close", v.close).Hint("Back to the graph (Esc)"))
			})
		})
	})
}

func (v *fleet) ofMachine(d *ui.Doc, h core.Host) {
	page := func(more ...any) {
		d.Gap()
		d.Flow(append([]any{ui.ButtonAs(ui.Primary, "Open machine page", func() { v.Open(app.MachineLink(h.Name)) })}, more...)...)
	}
	if h.Error != "" {
		d.Text("This machine does not evaluate, so nothing else is known about it.")
		d.Gap()
		d.Pre(h.Error, ui.Red)
		if file := app.ErrorFile(h.Error); file != "" {
			page(ui.Button("Open "+file, func() { v.Open(app.CodeLink(file)) }))
			return
		}
		page()
		return
	}
	pairs := []ui.Pair{
		ui.P("Host name", h.HostName),
		ui.P("System", ui.Code(logic.Arch(h.System))),
		ui.P("NixOS", h.Release+" ", ui.Muted("(state "+h.StateVersion+")")),
	}
	if h.Kernel != nil {
		pairs = append(pairs, ui.P("Kernel", *h.Kernel))
	}
	if h.TimeZone != nil {
		pairs = append(pairs, ui.P("Time zone", *h.TimeZone))
	}
	if h.ManagedFile != nil {
		pairs = append(pairs, ui.P("Editing", "Editable here"))
	} else {
		pairs = append(pairs, ui.P("Editing", "Code only", ui.Link("Turn on editing", func() { v.Open(app.MachineLink(h.Name)) }).Hint("This machine does not load its managed.json; the machine page shows how to turn editing on")))
	}
	d.Pairs(pairs...)
	page()
	d.Section(logic.Plural(len(h.Features), "feature"))
	var chips []any
	for _, f := range h.Features {
		id := "f:" + logic.FeatureKey(f.Group, f.Name)
		chips = append(chips, ui.LinkOn(ui.L(ui.Paint(app.GroupColor(f.Group), f.Name)), func() {
			if !v.Layers.Features {
				v.Layers.Features = true
				v.keep()
			}
			v.choose(id)
		}).Name(id).Hint(f.Description))
	}
	d.Flow(chips...)
	d.Section(logic.Plural(len(h.Packages), "package") + " · " + logic.Plural(len(h.Users), "user"))
	var ports []string
	for _, p := range h.Ports.TCP {
		ports = append(ports, fmt.Sprint("tcp/", p))
	}
	if len(ports) == 0 {
		ports = append(ports, "none")
	}
	for _, p := range h.Ports.UDP {
		ports = append(ports, fmt.Sprint("udp/", p))
	}
	d.Text(ui.Muted("Open ports: " + strings.Join(ports, ", ")))
}

func (v *fleet) ofFeature(d *ui.Doc, n *logic.GNode) {
	if n.Description != "" {
		d.Text(n.Description)
	}
	healthy := v.Healthy()
	d.Section(fmt.Sprintf("On %d of %d machines", len(n.Hosts), len(healthy)))
	for _, h := range healthy {
		d.In(h.Name, func() { v.featureOn(d, n, h) })
	}
	first := ""
	if len(n.Hosts) > 0 {
		first = n.Hosts[0].Host
	} else if len(healthy) > 0 {
		first = healthy[0].Name
	}
	if first != "" {
		d.Gap()
		d.Flow(ui.Button("Configure options", func() { v.Open(app.Link("options", first) + "?q=" + url.QueryEscape(n.Group+"."+n.Name+".")) }))
	}
}

// featureOn is a machine's row of a feature: where it is turned on, and its switch.
func (v *fleet) featureOn(d *ui.Doc, n *logic.GNode, h core.Host) {
	i := slices.IndexFunc(n.Hosts, func(x logic.NodeHost) bool { return x.Host == h.Name })
	has := i >= 0
	var files []string
	if has {
		files = n.Hosts[i].Files
	}
	setHere := has && h.ManagedFile != nil && slices.Contains(files, *h.ManagedFile)
	// The managed file is the truth for the switch: the model may still be re-evaluating.
	on := setHere
	if h.ManagedFile != nil && v.ManagedOf(h.Name) != nil {
		value, _ := v.ManagedValue(h.Name, app.EnablePath(n.Group, n.Name))
		on = value == true
	}
	byHand := slices.ContainsFunc(files, func(f string) bool {
		return logic.IsRepoFile(f) && (h.ManagedFile == nil || f != *h.ManagedFile)
	})
	byDefault := has && !byHand && !on && !setHere
	waiting := v.IsPending(h.Name) && h.ManagedFile != nil && !byHand && !byDefault && on != has

	name := ui.Strong(h.Name)
	if !has && !waiting {
		name = ui.Muted(h.Name)
	}
	row := []any{ui.LinkOn(ui.L(name), func() { v.Open(app.MachineLink(h.Name, "services")) }).Name("host").Hint("Services & programs of " + h.Name)}
	switch {
	case waiting && on:
		row = append(row, d.Spin(), "Turning on; re-evaluating…")
	case waiting:
		row = append(row, d.Spin(), "Turning off; re-evaluating…")
	case has:
		row = append(row, v.SourceTag(logic.SourceOf(files, h.ManagedFile), false))
	default:
		row = append(row, ui.Muted("Not enabled"))
	}
	switch {
	case byDefault:
		row = append(row, ui.Muted("On by default"))
	case h.ManagedFile != nil && !byHand:
		checked := on || setHere
		if waiting {
			checked = on
		}
		row = append(row, ui.Switch("switch", checked, func() {
			v.run(h.Name, func() { v.ToggleFeature(h.Name, n.Group, n.Name, !checked) })
		}).Off(v.busy == h.Name).Hint("Turn "+n.Name+" on or off on "+h.Name))
	case !byHand: // its source says that the change goes in code
		row = append(row, ui.LinkOn(ui.L(ui.Muted("Code only")), func() { v.Open(app.MachineLink(h.Name)) }).Name("code-only").Hint("This machine does not load its managed.json: turn on editing from its page"))
	}
	d.Flow(row...)
}

// run does an edit; what names its control, which waits meanwhile.
func (v *fleet) run(what string, fn func()) {
	v.busy = what
	defer func() { v.busy = "" }()
	fn()
}

func machineLinks(v *fleet, hosts []logic.NodeHost) []any {
	var out []any
	for _, h := range hosts {
		out = append(out, ui.Link(h.Host, func() { v.Open(app.MachineLink(h.Host)) }))
	}
	return out
}

func (v *fleet) ofFile(d *ui.Doc, n *logic.GNode) {
	d.Section("Used by " + logic.Plural(len(n.Hosts), "machine"))
	d.Flow(machineLinks(v, n.Hosts)...)
	var enables, installs []any
	seen := map[string]bool{}
	for _, h := range v.Healthy() {
		for _, f := range h.Features {
			if key := logic.FeatureKey(f.Group, f.Name); slices.Contains(f.Files, n.Path) && !seen[key] {
				seen[key] = true
				enables = append(enables, ui.Paint(app.GroupColor(f.Group), f.Name))
			}
		}
		for _, p := range h.Packages {
			if slices.Contains(p.Files, n.Path) && !seen["p:"+p.Name] {
				seen["p:"+p.Name] = true
				installs = append(installs, ui.Code(p.Name))
			}
		}
	}
	if len(enables) > 0 {
		d.Section("Enables")
		d.Flow(enables...)
	}
	if len(installs) > 0 {
		d.Section("Installs " + logic.Plural(len(installs), "package"))
		d.Flow(installs...)
	}
	d.Gap()
	d.Flow(ui.ButtonAs(ui.Primary, "Open in Code", func() { v.Open(app.CodeLink(n.Path)) }),
		ui.Button("History", func() { v.Open(app.Link(append([]string{"history"}, strings.Split(n.Path, "/")...)...)) }))
}

func (v *fleet) ofPackages(d *ui.Doc, n *logic.GNode) {
	h := v.Host(n.Of)
	if h == nil {
		return
	}
	d.Text(logic.Plural(len(h.Packages), "package") + " installed system-wide on " + h.Name + ".")
	d.Gap()
	toggle := "Show each package"
	if n.Expanded {
		toggle = "Collapse in graph"
	}
	tools := []any{ui.Button(toggle, func() { v.expand(h.Name) }).Name("expand"), ui.Button("Packages page", func() { v.Open(app.MachineLink(h.Name, "packages")) })}
	if h.ManagedFile != nil {
		tools = append(tools, ui.ButtonAs(ui.Primary, "+ Add", func() { v.SearchPackages("", []string{h.Name}) }))
	}
	d.Flow(tools...)
	d.Gap()
	var rows []ui.Cells
	for _, p := range h.Packages {
		rows = append(rows, ui.Cells{Row: ui.Row{Key: p.Name}, Cells: []ui.Line{ui.L(ui.Code(p.Name)), ui.L(ui.Muted(p.Version))}})
	}
	d.Table([]ui.Head{{Grow: true}, {Right: true, Max: 22}}, rows)
}

func (v *fleet) ofPackage(d *ui.Doc, n *logic.GNode) {
	d.Section("Installed on " + logic.Plural(len(n.Hosts), "machine"))
	for _, ref := range n.Hosts {
		h := v.Host(ref.Host)
		var managed *string
		if h != nil {
			managed = h.ManagedFile
		}
		row := []any{ui.LinkOn(ui.L(ui.Strong(ref.Host)), func() { v.Open(app.MachineLink(ref.Host, "packages")) }).Name(ref.Host), ui.Muted(ref.Version), v.SourceTag(logic.SourceOf(ref.Files, managed), false)}
		if managed != nil && slices.Contains(ref.Files, *managed) {
			row = append(row, ui.Button("Remove", func() { v.run(ref.Host, func() { v.RemovePackageByName(ref.Host, n.Name) }) }).Name("remove:"+ref.Host).Off(v.busy == ref.Host))
		}
		d.In(ref.Host, func() { d.Flow(row...) })
	}
	var missing []string
	for _, h := range v.Healthy() {
		if h.ManagedFile != nil && !slices.ContainsFunc(n.Hosts, func(r logic.NodeHost) bool { return r.Host == h.Name }) {
			missing = append(missing, h.Name)
		}
	}
	if len(missing) > 0 {
		d.Gap()
		d.Flow(ui.ButtonAs(ui.Primary, "+ Add to "+strings.Join(missing, ", ")+"…", func() { v.SearchPackages(n.Name, missing) }).Name("add"))
	}
}

func (v *fleet) ofUser(d *ui.Doc, n *logic.GNode) {
	for _, x := range n.Hosts {
		u := x.User
		head := []any{ui.LinkOn(ui.L(ui.Strong(x.Host)), func() { v.Open(app.MachineLink(x.Host, "users")) }).Name(x.Host).Hint("Users of " + x.Host)}
		if u.Description != "" {
			head = append(head, ui.Muted("· "+u.Description))
		}
		d.Gap()
		d.Flow(head...)
		if len(u.Groups) > 0 {
			d.Text(ui.Muted(strings.Join(u.Groups, "  ")))
		}
		if u.Home != nil {
			d.Text(ui.Muted("home-manager: " + logic.Plural(len(u.Home.Programs), "program") + ", " + logic.Plural(len(u.Home.Packages), "package")))
			installed(d, u.Home.Programs, u.Home.Packages)
		}
	}
}

func installed(d *ui.Doc, programs, packages []string) {
	var chips []any
	for _, p := range programs {
		chips = append(chips, ui.Paint(ui.GPrograms, p))
	}
	for _, p := range packages {
		chips = append(chips, ui.Code(p))
	}
	d.Flow(chips...)
}

func (v *fleet) ofHome(d *ui.Doc, h core.Home) {
	if h.Error != "" {
		d.Pre(h.Error, ui.Red)
	} else {
		d.Text("A standalone home-manager configuration (", ui.Code("homeConfigurations"), ").")
		d.Section(logic.Plural(len(h.Programs), "program"))
		installed(d, h.Programs, nil)
		d.Section(logic.Plural(len(h.Packages), "package"))
		installed(d, nil, h.Packages)
	}
	d.Gap()
	d.Flow(ui.ButtonAs(ui.Primary, "Open home page", func() { v.Open(app.MachineLink(logic.Home + h.Name)) }))
}

func (v *fleet) ofInput(d *ui.Doc, i core.Input) {
	at := time.Unix(i.LastModified, 0)
	d.Pairs(
		ui.P("Source", ui.Code(i.URL)),
		ui.P("Type", i.Type),
		ui.P("Updated", at.Format("2 Jan 2006")+" ", ui.Muted("("+logic.Ago(at, v.Now())+")")),
		ui.P("Revision", ui.Code(i.Rev[:min(12, len(i.Rev))]), ui.Button("Copy", func() { v.Copy(i.Rev, "the full revision") }).Hint("Copy the full revision")),
	)
	d.Gap()
	d.Text(ui.Muted("Every machine is built from this input. Updating it changes "), ui.Code("flake.lock"), ui.Muted(" in the working copy; review and commit it from Changes."))
	d.Gap()
	d.Flow(ui.ButtonAs(ui.Primary, "Update "+i.Name, func() { v.StartJob(core.JobRequest{Kind: "update", Inputs: []string{i.Name}}) }))
}
