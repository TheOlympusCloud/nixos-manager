package packages

import (
	"slices"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type packagesTab struct {
	*app.App
	name       string
	filter     *ui.Input
	repoOnly   bool
	everywhere bool   // edits go to modules/managed.json, for every machine
	busy       string // the package being changed
	limit      int
}

// PackagesTab is Packages on a machine's page.
func PackagesTab(a *app.App, host string) app.View {
	v := &packagesTab{App: a, name: host, filter: &ui.Input{}, limit: page}
	a.Pref("repoOnly", &v.repoOnly)
	return v
}

// scope is what the tab is about in one draw: the machine, and the file its edits go to.
type scope struct {
	host    core.Host
	managed *core.ManagedView
	shared  *core.ManagedView // modules/managed.json, when the machine applies it
	target  string
	edited  *core.ManagedView // the target's
	full    bool              // removing, replacing and changing any package need managed.nix 2
	paths   []string
}

func (v *packagesTab) scope(h core.Host) scope {
	s := scope{host: h, managed: v.ManagedOf(h.Name), target: h.Name}
	s.full = h.ManagedFile != nil && s.managed != nil && h.ManagedVersion >= 2
	if s.full && logic.AppliesShared(h) { // modules/managed.json needs managed.nix 3
		s.shared = v.ManagedOf(logic.Shared)
	}
	s.edited = s.managed
	if v.everywhere && s.shared != nil {
		s.target, s.edited = logic.Shared, s.shared
	}
	for _, e := range v.Entries {
		s.paths = append(s.paths, e.Path)
	}
	return s
}

// attr is the row's attribute in the file being edited, "" when that does not add it.
func (s scope) attr(p logic.PackageRow) string {
	if s.target == logic.Shared {
		return p.SharedAttr
	}
	return p.Attr
}

// gone says that the row was taken out of the file that added it, and waits for the evaluation.
func (s scope) gone(p logic.PackageRow) bool {
	if p.Pending || p.Removed || s.host.ManagedFile == nil {
		return false
	}
	waits := false
	for _, f := range p.Files {
		stale := f == *s.host.ManagedFile && s.managed != nil && p.Attr == "" || f == logic.SharedFile && s.shared != nil && p.SharedAttr == ""
		if !stale && logic.IsRepoFile(f) {
			return false
		}
		waits = waits || stale
	}
	return waits
}

func (v *packagesTab) Draw(d *ui.Doc) {
	h := v.Host(v.name)
	if h == nil || h.Error != "" { // the page says why
		return
	}
	s := v.scope(*h)
	all := logic.SystemRows(s.host, s.managed, s.paths, s.shared)
	q := strings.ToLower(v.filter.Trim())
	var rows []logic.PackageRow
	hidden, removed := 0, 0
	for _, p := range all {
		standard := !p.Removed && p.Overridden == "" && len(repoFiles(p.Files)) == 0
		if standard {
			hidden++
		}
		if p.Removed {
			removed++
		}
		if !(v.repoOnly && standard) && strings.Contains(strings.ToLower(p.Name), q) {
			rows = append(rows, p)
		}
	}
	v.ManagedNotice(d, s.host)
	d.Gap()
	v.tools(d, s, hidden, removed)
	d.Gap()
	if len(rows) == 0 {
		none := "No packages."
		if v.filter.Text() != "" {
			none = "No package matches “" + v.filter.Text() + "”."
		}
		d.Text(ui.Muted(none))
		return
	}
	v.table(d, s, rows[:min(len(rows), v.limit)])
	showMore(d, len(rows), &v.limit)
}

func (v *packagesTab) tools(d *ui.Doc, s scope, hidden, removed int) {
	only := "Only from this repository"
	if v.repoOnly && hidden > 0 {
		only += " (" + strconv.Itoa(hidden) + " defaults hidden)"
	}
	items := []any{ui.Paint(ui.Accent, "λ ›"), ui.Field{In: v.filter, Name: "filter", W: 32, Search: true, Hint: "Filter packages"}.Ctl(),
		ui.Check(only, v.repoOnly, func() { v.repoOnly = !v.repoOnly; v.SetPref("repoOnly", v.repoOnly) }).Name("repo-only")}
	if removed > 0 {
		items = append(items, ui.Muted("· "+strconv.Itoa(removed)+" removed"))
	}
	d.Flow(items...)
	name, file := s.host.Name, managedFile(s.host)
	if file == "" {
		d.Flow(append(words(name+" is Code only: add packages in its Nix files, or"), ui.Link("turn on editing", func() { v.Open(app.MachineLink(name)) }))...)
		return
	}
	items = nil
	if s.full && logic.AppliesShared(s.host) {
		i := 0
		if s.target == logic.Shared {
			i = 1
		}
		items = append(items, ui.Muted("Changes go to"))
		for j, c := range ui.Segments([]string{name, "Every machine"}, i, func(i int) { v.everywhere = i == 1 }) {
			c := c.(*ui.Ctl)
			if j == 0 {
				c.Hint("Changes go to " + file)
			} else {
				c.Hint("Changes go to " + logic.SharedFile).Off(s.shared == nil)
			}
			items = append(items, c)
		}
	}
	items = append(items, ui.ButtonAs(ui.Primary, "Add packages", func() { v.SearchPackages("", []string{s.target}) }))
	if s.full && s.target != logic.Shared {
		items = append(items, ui.Button("Nix for "+name, func() { v.OpenOrCreate(logic.HostNixFile(s.host), logic.HostNixTemplate(name)) }).
			Name("nix").Hint(name+"'s own NixOS module, "+logic.HostNixFile(s.host)))
	}
	d.Flow(items...)
	if s.target != logic.Shared {
		return
	}
	scope := append(words("◆ Changes go to"), ui.Link(logic.SharedFile, func() { v.Open(app.CodeLink(logic.SharedFile)) }))
	scope = append(scope, words("for every machine; a machine's own managed.json wins where both set something.")...)
	var unreached []string
	for _, h := range v.Healthy() {
		if !logic.AppliesShared(h) {
			unreached = append(unreached, h.Name)
		}
	}
	if len(unreached) > 0 {
		scope = append(scope, words("Not on "+strings.Join(unreached, ", ")+": Code only, or an older managed.nix.")...)
	}
	d.Flow(scope...)
}

func (v *packagesTab) table(d *ui.Doc, s scope, rows []logic.PackageRow) {
	name, version := 14, 7
	for _, p := range rows {
		name, version = max(name, ui.Width(p.Name)), max(version, ui.Width(p.Version))
	}
	name, version = min(name, 34, max(14, d.W/3)), min(version, 16)
	wide := d.W >= 96 // else the actions are glyphs
	acts := 8
	if wide {
		acts = 24
	}
	line := func(name_, version_, from, act func(*ui.Doc)) {
		if d.W >= 64 {
			d.Columns(0, ui.Col{W: name, Draw: name_}, ui.Col{W: version, Draw: version_}, ui.Col{Share: 1, Draw: from}, ui.Col{W: acts, Draw: act})
			return
		}
		d.Columns(0, ui.Col{Share: 1, Draw: name_}, ui.Col{W: version, Draw: version_}, ui.Col{W: acts, Draw: act})
		if from != nil {
			d.Indent(2, from)
		}
	}
	head := func(s string) func(*ui.Doc) { return func(d *ui.Doc) { d.Line(ui.Muted(s)) } }
	from := head("From")
	if d.W < 64 { // it stands under the package
		from = nil
	}
	line(head("Package"), head("Version"), from, func(*ui.Doc) {})
	d.Rule()
	for _, p := range rows {
		d.In(p.Name, func() {
			out := s.gone(p)
			title, muted := ui.Strong(p.Name), ui.Muted(p.Version)
			if out || p.Removed {
				title, muted = ui.Faint(p.Name), ui.Faint(p.Version)
				title.Strike, muted.Strike = true, true
			}
			if p.Pending {
				muted.Text = ""
			}
			line(func(d *ui.Doc) { d.Line(title) }, func(d *ui.Doc) { d.Line(muted) },
				func(d *ui.Doc) { d.Flow(v.from(d, s, p, out)...) },
				func(d *ui.Doc) { d.Flow(v.actions(s, p, out, wide)...) })
		})
	}
}

// from says who adds the package, and what was done to it here.
func (v *packagesTab) from(d *ui.Doc, s scope, p logic.PackageRow, out bool) []any {
	file := managedFile(s.host)
	var items []any
	add := func(parts ...any) { items = append(items, chip(parts...)) }
	switch {
	case p.Pending && v.Computing:
		add(d.Spin(), " Adding…")
	case p.Pending:
		add(ui.Muted("○ Not in the evaluation"))
	case out && v.Computing:
		add(d.Spin(), " Removing…")
	case out:
		add(ui.Muted("○ Removing"))
	}
	if p.Removed && (!p.RemovedShared || s.managed != nil && slices.Contains(s.managed.RemovedPackages, p.Name)) {
		add(ui.Paint(ui.Yellow, "⌫ Removed here"))
	}
	if p.RemovedShared {
		add(ui.Paint(ui.Yellow, "⌫ Removed on every machine"))
	}
	if p.Removed && s.full && !s.restorable(p) {
		why := "restore it where it is removed"
		if s.edited != nil {
			why = "not removed in " + s.edited.Path
		}
		if p.RemovedShared && s.target != logic.Shared {
			why = "restore it under Every machine, or add it to " + s.host.Name
		}
		items = append(items, words("("+why+")")...)
	}
	if p.Overridden != "" {
		on, where, o := "", s.host.Name, override(s.managed, p.Overridden)
		if p.SharedOverride != "" {
			on, where, o = " on every machine", "every machine", override(s.shared, p.SharedOverride)
		}
		sum := logic.OverrideSummary(o, slices.Contains(s.paths, logic.PackageFile(s.host, p.Overridden)))
		items = append(items, ui.LinkOn(chip(ui.Paint(ui.Accent, "≔ Changed"+on+" · "+sum)), func() { v.customise(s, p) }).Name("changed").Hint("Built differently on "+where+": "+sum))
	}
	for _, f := range p.Files {
		switch {
		case f == file || f == logic.SharedFile:
			if from := setHere; !out {
				if f == logic.SharedFile {
					from = setAll
				}
				add(from.line(from.label))
			}
		case logic.IsRepoFile(f):
			items = append(items, ui.LinkOn(chip(inCode.line(f)), func() { v.Open(app.CodeLink(f)) }).Name(f).Hint("In code: open "+f))
		case p.Core:
			add(standard.line("Default · core"))
		default:
			add(standard.line(standard.label))
		}
	}
	return items
}

func override(m *core.ManagedView, attr string) *core.PackageOverride {
	if m == nil {
		return nil
	}
	if o, ok := m.PackageOverrides[attr]; ok {
		return &o
	}
	return nil
}

// restorable: the file being edited is the one that takes the package out.
func (s scope) restorable(p logic.PackageRow) bool {
	return s.edited != nil && slices.Contains(s.edited.RemovedPackages, p.Name)
}

func (v *packagesTab) actions(s scope, p logic.PackageRow, out, wide bool) []any {
	act := func(name, glyph, hint string, do func()) *ui.Ctl {
		face := chip(ui.Faint(glyph))
		if wide {
			face = ui.L(ui.Faint(name))
		}
		return ui.LinkOn(face, do).Name(name).Hint(hint)
	}
	remove := act("Remove", "×", "Remove "+p.Name+" from "+app.TargetName(s.target)+" (you can undo)", func() { v.remove(s, p) })
	switch {
	case s.full && p.Removed:
		return []any{act("Restore", "↺", "Give "+p.Name+" back to "+app.TargetName(s.target), func() {
			v.run(p.Name, func() { v.RestorePackages(s.target, "", []string{p.Name}) })
		}).Off(!s.restorable(p))}
	case s.full && !out:
		return []any{
			act("Customise", "≔", "Customise "+p.Name+": arguments, version, patches, Nix", func() { v.customise(s, p) }),
			act("Replace", "⇄", "Replace "+p.Name+" with another package", func() { v.replace(s, p) }),
			remove,
		}
	case p.Attr != "" && !out && s.host.ManagedFile != nil:
		return []any{remove}
	}
	return nil
}

// run makes one change of a package at a time.
func (v *packagesTab) run(name string, fn func()) {
	if v.busy == name {
		return
	}
	v.busy = name
	defer func() { v.busy = "" }()
	fn()
}

func (v *packagesTab) remove(s scope, p logic.PackageRow) {
	if attr := s.attr(p); attr != "" {
		v.run(p.Name, func() { v.RemovePackages(s.target, "", []string{attr}) })
		return
	}
	everywhere, host := s.target == logic.Shared, s.host.Name
	text := p.Name + " is one of NixOS's defaults: "
	if from := repoFiles(p.Files); len(from) > 0 {
		text = p.Name + " is added by " + strings.Join(from, ", ") + ", which stays as it is: "
	}
	without := host
	if everywhere {
		without = "a machine"
		text += "it is taken out of every machine's packages by name, in " + logic.SharedFile + ". A machine whose own managed.json adds it keeps it"
		if p.Attr != "" {
			text += ", as " + host + " does"
		}
		text += ". Restore puts it back."
	} else {
		text += "it is taken out of " + host + "'s packages by name, in " + managedFile(s.host) + ". Restore puts it back."
	}
	if p.Core {
		text += " NixOS needs " + p.Name + " for a working system: without it " + without + " may not boot or let anyone log in."
	}
	if v.Confirm(app.Spec{Title: "Remove " + p.Name + " from " + app.TargetName(s.target) + "?", Message: text, OK: "Remove", Danger: p.Core || everywhere}) {
		v.run(p.Name, func() { v.ExcludePackages(s.target, "", []string{p.Name}) })
	}
}

func (v *packagesTab) replace(s scope, p logic.PackageRow) {
	attr, on := s.attr(p), app.TargetName(s.target)
	dlg := &app.Dialog{Title: "Replace " + p.Name + " on " + on, Kind: ui.Heavy, W: 100}
	pick := NewPicker(v.App, "Use this", p.Name, func(hit core.PackageResult) {
		e := core.PackageEdit{Exclude: []string{p.Name}, Add: []string{hit.Attr}}
		if attr != "" {
			e = core.PackageEdit{Remove: []string{attr}, Add: []string{hit.Attr}}
		}
		if v.EditPackages(s.target, e, "Replaced "+p.Name+" with "+hit.Attr+" on "+on, nil) {
			dlg.Close()
		}
	})
	how := p.Name + " is taken out of " + on + " by name (the Nix that adds it stays)"
	if attr != "" {
		how = p.Name + " comes out of " + s.edited.Path
	}
	dlg.Draw = func(d *ui.Doc) {
		d.Text(ui.Muted(how + ", and the package you pick goes in."))
		d.Gap()
		pick.Draw(d)
	}
	v.Show(dlg)
}
