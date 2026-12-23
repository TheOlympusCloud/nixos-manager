package packages

import (
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// adder is the dialog that finds packages and adds them to machines.
type adder struct {
	finder
	dlg     *app.Dialog
	picked  []core.PackageResult
	targets []string // machines, or logic.Shared
	adding  bool
	foot    int // rows under the results in the last draw
}

// Search is the dialog that finds packages and adds them to machines, with
// these picked. It returns when it closes.
func Search(a *app.App, query string, hosts []string) {
	s := &adder{finder: finder{App: a, in: ui.NewInput(query), limit: 50}, targets: slices.Clone(hosts)}
	if editable := s.editable(); len(s.targets) == 0 { // from Packages or the palette: the machines picked last time
		var last []string
		a.Pref("pkgTargets", &last)
		for _, h := range editable {
			if slices.Contains(last, h.Name) || len(editable) == 1 {
				s.targets = append(s.targets, h.Name)
			}
		}
	}
	s.dlg = &app.Dialog{Title: "Add packages", Tag: "from the nixpkgs pinned in flake.lock", W: 100, Draw: s.draw}
	if s.in.Trim() != "" {
		a.Go(s.find)
	}
	a.Show(s.dlg)
	s.seq++ // nobody waits for an answer any more
}

func (s *adder) editable() []core.Host {
	return slices.DeleteFunc(s.Healthy(), func(h core.Host) bool { return h.ManagedFile == nil })
}

// hasOn says where a machine already gets a package from, "" when it does not.
func (s *adder) hasOn(host string, r core.PackageResult) string {
	if m := s.Managed[host]; m != nil && slices.Contains(m.Packages, r.Attr) {
		if host == logic.Shared {
			return "Set for every machine"
		}
		return "Set here"
	}
	h := s.Host(host)
	if h == nil || h.Error != "" {
		return ""
	}
	i := slices.IndexFunc(h.Packages, func(p core.Package) bool { return p.Name == r.Pname || p.Name == r.Attr })
	if i < 0 {
		return ""
	}
	files := h.Packages[i].Files
	if h.ManagedFile != nil && slices.Contains(files, *h.ManagedFile) {
		return "Set here"
	}
	if code := repoFiles(files); len(code) > 0 {
		return "In code · " + code[0]
	}
	return "Default"
}

type addition struct {
	host  string
	attrs []string
}

// plan is, for each target, the picked packages it does not have yet.
func (s *adder) plan() []addition {
	var out []addition
	for _, t := range s.targets {
		p := addition{host: t}
		for _, a := range s.picked {
			if s.hasOn(t, a) == "" {
				p.attrs = append(p.attrs, a.Attr)
			}
		}
		out = append(out, p)
	}
	return out
}

func toggle[T comparable](set *[]T, v T) {
	if i := slices.Index(*set, v); i >= 0 {
		*set = slices.Delete(*set, i, i+1)
	} else {
		*set = append(*set, v)
	}
}

func (s *adder) add() {
	if s.adding {
		return
	}
	s.adding = true
	defer func() { s.adding = false }()
	s.SetPref("pkgTargets", s.targets)
	for _, p := range s.plan() {
		if len(p.attrs) > 0 && !s.AddPackages(p.host, "", p.attrs) {
			return
		}
	}
	s.dlg.Close()
}

func (s *adder) draw(d *ui.Doc) {
	d.Flow(ui.Paint(ui.Accent, "λ ›"), s.field(d.W-4, "Enter searches now; Shift+Tab goes to the buttons"))
	d.Rule()
	d.Scroll("results", max(4, min(34, d.Rows)-d.Len()-s.foot), false, s.results)
	top := d.Len()
	d.Rule()
	s.footer(d)
	s.foot = d.Len() - top
}

func (s *adder) results(d *ui.Doc) {
	if s.waiting(d) {
		return
	}
	if !s.found {
		d.Text(ui.Muted("Type a name, like "), ui.Code("firefox"), ui.Muted(" or "), ui.Code("python3Packages.requests"), ui.Muted("."))
		return
	}
	w := s.attrWidth(d.W)
	for _, r := range s.hits {
		type place struct{ host, from string }
		var on []place
		for _, t := range s.targets {
			if from := s.hasOn(t, r); from != "" {
				on = append(on, place{t, from})
			}
		}
		everywhere, picked := len(on) > 0 && len(on) == len(s.targets), slices.Contains(s.picked, r)
		box, name := ui.Muted("[ ] "), ui.Strong(r.Attr)
		if picked {
			box = ui.Paint(ui.Accent, "[x] ")
		}
		row := ui.Row{Key: r.Attr, Hint: r.Description, Do: func() { toggle(&s.picked, r) }}
		if everywhere {
			name = ui.Muted(r.Attr)
			if !picked {
				box, row.Do = ui.Faint("[ ] "), nil
			}
		}
		row.Text = append(ui.L(box), hitLine(r, name, w)...)
		d.Row(row)
		if len(on) == 0 {
			continue
		}
		var where []any
		for _, o := range on {
			text, tone := "On "+app.TargetName(o.host), ui.Plain
			if everywhere && len(on) == 1 {
				text = "Already here"
			}
			if o.from == "Set here" {
				tone = ui.OK
			}
			where = append(where, chip(app.Badge(tone, text+" · "+o.from)))
		}
		d.Indent(4, func(d *ui.Doc) { d.Flow(where...) })
	}
}

func (s *adder) footer(d *ui.Doc) {
	var chips, to, code []any
	for _, r := range s.picked {
		chips = append(chips, ui.LinkOn(chip(ui.Code(r.Attr), ui.Paint(ui.Accent, " ×")), func() { toggle(&s.picked, r) }).Name("unpick:"+r.Attr).Hint("Unselect "+r.Attr))
	}
	if len(chips) == 0 {
		chips = []any{ui.Muted("nothing yet")}
	}
	editable := s.editable()
	if slices.ContainsFunc(editable, logic.AppliesShared) {
		s.ManagedOf(logic.Shared)
		to = append(to, ui.Check("Every machine", slices.Contains(s.targets, logic.Shared), func() { toggle(&s.targets, logic.Shared) }).
			Hint("Kept in "+logic.SharedFile+", for every machine whose managed.nix applies it"))
	}
	for _, h := range editable {
		to = append(to, ui.Check(h.Name, slices.Contains(s.targets, h.Name), func() { toggle(&s.targets, h.Name) }).Hint("Kept in "+*h.ManagedFile))
	}
	switch {
	case len(editable) == 0:
		to = append(to, ui.Muted("No machine is Editable here yet."))
	case len(s.targets) == 0:
		to = append(to, ui.L(ui.Warn.Mark(), ui.Paint(ui.Yellow, " Pick at least one machine.")))
	}
	pairs := []ui.Pair{ui.P("Selected", chips...), ui.P("Add to", to...)}
	var only []string
	for _, h := range s.Healthy() {
		if h.ManagedFile == nil {
			only = append(only, h.Name)
		}
	}
	if len(only) > 0 {
		their := "their"
		if len(only) == 1 {
			their = "its"
		}
		code = append(words(strings.Join(only, ", ")+": add packages in "+their+" Nix files, or"), ui.Link("turn on editing", func() {
			s.dlg.Close()
			s.Open(app.MachineLink(only[0]))
		}))
		pairs = append(pairs, ui.P("Code only", code...))
	}
	d.Pairs(pairs...)
	d.Gap()

	plan := s.plan()
	skipped, missing := 0, 0
	for _, p := range plan {
		missing += len(p.attrs)
		skipped += len(s.picked) - len(p.attrs)
	}
	dest := logic.Plural(len(s.targets), "machine")
	if slices.Contains(s.targets, logic.Shared) {
		dest = "every machine"
		if n := len(s.targets) - 1; n > 0 {
			dest += " and " + logic.Plural(n, "machine")
		}
	}
	label := "Add " + logic.Plural(len(s.picked), "package") + " to " + dest
	switch {
	case s.adding:
		label = "Adding…"
	case len(s.picked) == 0:
		label = "Add packages"
	case len(s.targets) == 0:
		label = "Choose a machine"
	}
	note := ""
	if skipped > 0 {
		note = logic.Plural(skipped, "package") + " already there will be skipped."
	} else if s.Computing {
		note = "Machines are re-evaluating; you can still add."
	}
	d.Flow(ui.Button("Cancel", s.dlg.Close), ui.ButtonAs(ui.Primary, label, s.add).Name("add").Off(missing == 0), ui.Muted(note))
}
