package packages

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// customise is how one package is built on a machine: the nixpkgs it comes
// from, .override arguments, .overrideAttrs attributes, another version and
// source, patches, and a Nix file for the rest. The change is an overlay:
// everything on the machine that uses the package gets it.
type customise struct {
	*app.App
	host         core.Host
	target, name string // target is the machine, or logic.Shared for every one
	given        bool   // the attribute is known
	dlg          *app.Dialog

	attr, args, attrs, version *ui.Input
	src                        int // an index of sources
	url, github, rev, hash     *ui.Input
	patches                    []patch
	from, branch               *ui.Input
	other                      bool // from is an input other than those offered
	copied, busy               bool
}

type patch struct {
	file     bool
	at, hash *ui.Input
}

var sources = []string{"nixpkgs’ own", "URL", "GitHub"}

func (v *packagesTab) customise(s scope, p logic.PackageRow) {
	attr := p.Overridden
	if attr == "" {
		attr = s.attr(p)
	}
	c := &customise{App: v.App, host: s.host, target: s.target, name: p.Name, given: attr != "", branch: ui.NewInput("nixos-unstable")}
	if attr == "" {
		attr = p.Name
	}
	c.attr = ui.NewInput(attr)
	// The form starts from what the file has for the package.
	o := core.PackageOverride{}
	if cur := c.current(); cur != nil {
		o = *cur
	}
	c.args, c.attrs, c.version = ui.NewInput(logic.FormatArgs(o.Override)), ui.NewInput(logic.FormatArgs(o.OverrideAttrs)), ui.NewInput(o.Version)
	c.args.Multi, c.attrs.Multi = true, true
	src := core.PackageSource{}
	if o.Src != nil {
		src = *o.Src
	}
	if src.GitHub != "" {
		c.src = 2
	} else if src.URL != "" {
		c.src = 1
	}
	c.url, c.github, c.rev, c.hash = ui.NewInput(src.URL), ui.NewInput(src.GitHub), ui.NewInput(src.Rev), ui.NewInput(src.Hash)
	for _, p := range o.Patches {
		c.patches = append(c.patches, patch{p.File != "", ui.NewInput(p.File + p.URL), ui.NewInput(p.Hash)})
	}
	c.from = ui.NewInput(o.From)
	c.other = o.From != "" && !slices.Contains(logic.OtherNixpkgs(c.inputs()), o.From)
	c.dlg = &app.Dialog{Title: "Customise " + p.Name + " on " + app.TargetName(s.target), Kind: ui.Heavy, W: 100, Draw: c.draw}
	v.Show(c.dlg)
}

func (c *customise) everywhere() bool { return c.target == logic.Shared }

// current is what the file has for the package, nil when nothing.
func (c *customise) current() *core.PackageOverride {
	return override(c.Managed[c.target], c.attr.Text())
}

func (c *customise) inputs() []core.Input {
	if c.Model == nil {
		return nil
	}
	return c.Model.Inputs
}

var (
	attribute = regexp.MustCompile(`^[A-Za-z0-9_+-][A-Za-z0-9_+'-]*(\.[A-Za-z0-9_+-][A-Za-z0-9_+'-]*)*$`)
	inputName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_'-]*$`)
)

// form is what the fields say: the change, nil for none, and what is wrong with each.
type form struct {
	override                *core.PackageOverride
	attr, from, args, attrs string
}

func (f form) wrong() bool { return f.attr+f.from+f.args+f.attrs != "" }

func (c *customise) read() form {
	f := form{}
	if !attribute.MatchString(c.attr.Text()) {
		f.attr = "An attribute such as htop or python3Packages.requests."
	}
	if from := c.from.Trim(); from != "" && !inputName.MatchString(from) {
		f.from = "A flake input name, such as nixpkgs-unstable."
	}
	o := core.PackageOverride{From: c.from.Text(), Version: c.version.Text()}
	o.Override, f.args = logic.ParseArgs(c.args.Text())
	o.OverrideAttrs, f.attrs = logic.ParseArgs(c.attrs.Text())
	if f.args+f.attrs != "" {
		return f
	}
	switch c.src {
	case 1:
		o.Src = &core.PackageSource{URL: c.url.Text(), Hash: c.hash.Text()}
	case 2:
		o.Src = &core.PackageSource{GitHub: c.github.Text(), Rev: c.rev.Text(), Hash: c.hash.Text()}
	}
	for _, p := range c.patches {
		if p.file {
			o.Patches = append(o.Patches, core.PackagePatch{File: p.at.Text()})
		} else {
			o.Patches = append(o.Patches, core.PackagePatch{URL: p.at.Text(), Hash: p.hash.Text()})
		}
	}
	f.override = logic.CleanOverride(o)
	return f
}

// file is the package's own Nix file, and whether it is there. The shared file has none next to it.
func (c *customise) file() (path string, exists bool) {
	path = logic.PackageFile(c.host, c.attr.Text())
	return path, !c.everywhere() && slices.ContainsFunc(c.Entries, func(e core.Entry) bool { return e.Path == path })
}

func (c *customise) save() {
	f := c.read()
	if f.wrong() || c.busy {
		return
	}
	if f.override == nil && c.current() == nil { // nothing set, nothing to clear
		c.dlg.Close()
		return
	}
	c.busy = true
	defer func() { c.busy = false }()
	if c.SetPackageOverride(c.target, c.attr.Text(), f.override) {
		c.dlg.Close()
	}
}

func (c *customise) reset() {
	attr := c.attr.Text()
	path, exists := c.file()
	text := "This clears what is set here."
	if exists {
		text = "This clears what is set here and deletes " + path + "."
	}
	if !c.Confirm(app.Spec{Title: "Put " + attr + " back as nixpkgs has it on " + app.TargetName(c.target) + "?", Message: text, OK: "Reset to default", Danger: true}) {
		return
	}
	c.busy = true
	defer func() { c.busy = false }()
	if c.current() != nil && !c.SetPackageOverride(c.target, attr, nil) {
		return
	}
	if exists {
		c.Report(c.API.Remove(path), "Could not delete "+path)
		c.Refresh()
	}
	c.dlg.Close()
}

// leave closes the form and goes somewhere else.
func (c *customise) leave(route string) func() {
	return func() { c.dlg.Close(); c.Open(route) }
}

func (c *customise) field(in *ui.Input, name, hint string) func(*ui.Doc) {
	return func(d *ui.Doc) {
		d.Ask(name, ui.Field{In: in, Name: name, W: d.W, Hint: hint, Enter: c.save}.Ctl())
	}
}

func problem(d *ui.Doc, text string) {
	if text != "" {
		d.Note(ui.Err, ui.Paint(ui.Red, text))
	}
}

func (c *customise) draw(d *ui.Doc) {
	if h := c.Host(c.host.Name); h != nil { // evaluated again meanwhile
		c.host = *h
	}
	f, attr, host, current := c.read(), c.attr.Text(), c.host.Name, c.current()
	where := host
	if c.everywhere() {
		where = "every machine that loads modules/managed.json, unless the machine changes it itself"
	}
	d.Text(ui.Muted("Changes how "), ui.Code(attr), ui.Muted(" is built on "+where+", for everything there that uses it (home-manager too, when it shares the system's packages: "), ui.Code("useGlobalPkgs"),
		ui.Muted("). Nix then builds it instead of downloading it. Values are JSON, as "), ui.Code("managed.json"), ui.Muted(" keeps them."))
	if !c.everywhere() {
		if theirs := override(c.Managed[logic.Shared], attr); theirs != nil {
			d.Note(ui.Info, ui.Muted("Changed on every machine: "+logic.OverrideSummary(theirs, false)+". What you save here replaces that on "+host+"."))
		}
	}
	d.Gap()
	fixed := c.given || current != nil
	in := ui.Field{In: c.attr, Name: "attr", W: min(40, d.W), Off: fixed, Enter: c.save}.Ctl()
	d.Ask("Attribute in nixpkgs", in.Auto())
	problem(d, f.attr)

	c.nixpkgs(d, f, fixed)

	text := func(in *ui.Input, name, hint string) {
		d.Flow(ui.Field{In: in, Name: name, W: d.W, Rows: 4, Hint: hint}.Ctl())
	}
	d.Section("Arguments", ui.Muted(".override"))
	text(c.args, "args", "withVimKeys = true, one to a line")
	problem(d, f.args)
	d.Section("Attributes", ui.Muted(".overrideAttrs"))
	text(c.attrs, "attrs", `configureFlags = ["--enable-x"], one to a line`)
	problem(d, f.attrs)

	c.source(d)
	c.patchList(d)

	path, exists := c.file()
	if !c.everywhere() {
		d.Section("Nix")
		d.Text(ui.Muted("Anything else, in Nix: "), ui.Code(path), ui.Muted(" gets the package with the changes above and returns the one to use."))
		label := "Create " + attr + ".nix"
		if exists {
			label = "Edit " + attr + ".nix"
		}
		d.Flow(ui.Button(label, func() {
			if c.OpenOrCreate(path, logic.PackageFileTemplate(attr, host)) {
				c.dlg.Close()
			}
		}).Name("nix").Off(f.attr != ""))
	}

	d.Section("Settings")
	var links []any
	options := app.Link("options", host) + "?q="
	for _, x := range c.host.Features {
		if (x.Group == "programs" || x.Group == "services") && x.Name == c.name {
			links = append(links, ui.Button("Configure "+x.Group+"."+x.Name, c.leave(options+url.QueryEscape(x.Group+"."+x.Name+"."))))
			break
		}
	}
	d.Flow(append(links, ui.Button("Find modules for "+c.name, c.leave(options+url.QueryEscape(c.name+".enable"))))...)

	changed := current != nil || exists
	if changed && !c.everywhere() {
		c.copies(d, f, current, exists)
	}
	d.Gap()
	label := "Save"
	if c.busy {
		label = "Saving…"
	}
	items := []any{ui.ButtonAs(ui.Primary, label, c.save).Name("save").Off(c.busy || f.wrong())}
	if changed {
		items = append(items, ui.ButtonAs(ui.Danger, "Reset to default", c.reset).Off(c.busy))
	}
	d.Flow(append(items, ui.Button("Cancel", c.dlg.Close))...)
}

// nixpkgs picks where the package comes from: the machine's own nixpkgs, or another flake input.
func (c *customise) nixpkgs(d *ui.Doc, f form, first bool) {
	attr, from := c.attr.Text(), c.from.Trim()
	d.Section("From another nixpkgs")
	d.Text(ui.Muted("Take " + attr + " from another nixpkgs in flake.nix's inputs, such as nixos-unstable for a newer version. The changes below apply on top."))
	own := c.host.Name + "’s"
	if c.everywhere() {
		own = "Each machine’s"
	}
	choices := logic.OtherNixpkgs(c.inputs())
	at := slices.Index(choices, c.from.Text()) + 1
	if c.other {
		at = len(choices) + 1
	}
	picks := ui.Segments(append(append([]string{own}, choices...), "Another input…"), at, func(i int) {
		c.other = i == len(choices)+1
		switch {
		case c.other && !slices.Contains(choices, "nixpkgs-unstable"):
			c.from.Set("nixpkgs-unstable")
		case c.other || i == 0:
			c.from.Set("")
		default:
			c.from.Set(choices[i-1])
		}
	})
	if first { // the attribute cannot be changed
		picks[0].(*ui.Ctl).Auto()
	}
	d.Flow(picks...)
	unlocked := from != "" && f.from == "" && c.Model != nil && !slices.ContainsFunc(c.inputs(), func(i core.Input) bool { return i.Name == from })
	if c.other {
		cols := []ui.Col{{Share: 1, Draw: c.field(c.from, "Input name", "nixpkgs-unstable")}}
		if unlocked {
			cols = append(cols, ui.Col{Share: 1, Draw: c.field(c.branch, "Branch of NixOS/nixpkgs", "nixos-unstable")})
		}
		d.Columns(50, cols...)
		problem(d, f.from)
	}
	if unlocked {
		d.Note(ui.Warn, ui.Code(from), ui.Paint(ui.Yellow, " is not in flake.lock yet: add this line to the inputs in flake.nix, then Lock. Until then, the check fails where "+attr+" comes from it."))
		branch := c.branch.Trim()
		if branch == "" {
			branch = "nixos-unstable"
		}
		line := logic.NixpkgsInputLine(from, branch)
		d.Pre(line, ui.FgStrong)
		label := "Copy"
		if c.copied {
			label = "Copied"
		}
		d.Flow(ui.Button(label, func() {
			c.Copy(line, "the input")
			c.copied = true
			c.Sleep(2 * time.Second)
			c.copied = false
		}).Name("copy"), ui.Button("Lock", func() { c.StartJob(core.JobRequest{Kind: "lock"}) }))
	}
	if from != "" && !logic.TakesFromInputs(c.host) {
		d.Note(ui.Warn, ui.Paint(ui.Yellow, c.host.Name+" loads an older modules/managed.nix, which ignores this: update it on the Packages tab."))
	}
}

func (c *customise) source(d *ui.Doc) {
	d.Section("Version and source")
	d.Columns(60, ui.Col{W: 24, Draw: c.field(c.version, "Version", "3.4.1")}, ui.Col{Share: 1, Draw: func(d *ui.Doc) {
		d.Ask("Source", ui.Segments(sources, c.src, func(i int) { c.src = i })...)
	}})
	switch c.src {
	case 1:
		c.field(c.url, "Source URL", "https://…/htop-3.4.1.tar.xz")(d)
	case 2:
		d.Columns(50, ui.Col{Share: 3, Draw: c.field(c.github, "Repository", "owner/repo")}, ui.Col{Share: 2, Draw: c.field(c.rev, "Tag or commit", "v3.4.1")})
	}
	if c.src > 0 {
		c.field(c.hash, "Hash", "empty: the check fails and prints it")(d)
	}
}

func (c *customise) patchList(d *ui.Doc) {
	d.Section("Patches", ui.Muted("after the package's own"))
	for i, p := range c.patches {
		d.In(fmt.Sprint("patch", i), func() {
			cols := []ui.Col{{Share: 3, Draw: c.field(p.at, "URL", "https://…/fix.patch")}, {Share: 2, Draw: c.field(p.hash, "Hash", "empty: printed")}}
			if p.file {
				name := "File in " + c.host.Name + "'s folder"
				if c.everywhere() {
					name = "File in modules/"
				}
				cols = []ui.Col{{Share: 1, Draw: c.field(p.at, name, "patches/fix.patch")}}
			}
			d.Columns(50, append(cols, ui.Col{W: 5, Draw: func(d *ui.Doc) {
				d.Ask("", ui.Button("×", func() { c.patches = slices.Delete(c.patches, i, i+1) }).Name("remove").Hint("Remove this patch"))
			}})...)
		})
	}
	more := func(file bool) func() {
		return func() { c.patches = append(c.patches, patch{file, &ui.Input{}, &ui.Input{}}) }
	}
	d.Flow(ui.Button("Patch from a URL", more(false)), ui.Button("Patch file", more(true)))
}

// copies offers the change to other machines. A copy takes what is saved, so it waits for that.
func (c *customise) copies(d *ui.Doc, f form, current *core.PackageOverride, exists bool) {
	attr, host := c.attr.Text(), c.host.Name
	var to []app.CopyTarget
	for _, h := range logic.CopyTargets(c.Hosts(), host, "") {
		if current == nil || current.From == "" || logic.TakesFromInputs(h) {
			to = append(to, app.CopyTarget{Name: h.Name})
		}
	}
	if len(to) == 0 {
		return
	}
	d.Section("Other machines")
	if !logic.Same(f.override, current) {
		d.Text(ui.Muted("Save first: Copy to… copies what is saved."))
		return
	}
	with := ""
	if exists {
		with = ", with " + attr + ".nix"
	}
	if current != nil && slices.ContainsFunc(current.Patches, func(p core.PackagePatch) bool { return p.File != "" }) {
		with += " and its patch files"
	}
	d.Flow(c.CopyTo("Change "+attr+" as "+host+" does on:",
		"Each machine gets this change in its managed.json"+with+". A machine that already changes "+attr+" another way is left as it is.", to,
		func(to []string) {
			c.CopyToMachines(host, core.CopyRequest{PackageOverride: attr, To: to}, "how "+attr+" is built")
		}))
}
