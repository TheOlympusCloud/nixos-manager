package app

import (
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// ToneOf reads a tone by the name the logic gives it: ok, warn, err, info, busy, off.
func ToneOf(name string) ui.Tone {
	switch name {
	case "ok":
		return ui.OK
	case "warn", "warning":
		return ui.Warn
	case "err", "error":
		return ui.Err
	case "info", "accent", "busy":
		return ui.Info
	case "off":
		return ui.Off
	}
	return ui.Plain
}

// GroupColor is the colour of a group of features: services, programs….
func GroupColor(group string) ui.Color {
	switch group {
	case "services":
		return ui.GServices
	case "programs":
		return ui.GPrograms
	case "virtualisation":
		return ui.GVirtualisation
	case "hardware":
		return ui.GHardware
	}
	return ui.FgMuted
}

// Badge is a state in a word or two: ● Current.
func Badge(t ui.Tone, text string) ui.Line { return ui.L(t.Mark(), " ", ui.Paint(t.Color(), text)) }

// SourceTag says where a value comes from: Set here, In code · file, Default.
// pending: it was reset, and the evaluation does not know yet.
func (a *App) SourceTag(s logic.Source, pending bool) *ui.Ctl {
	switch {
	case pending:
		return ui.LinkOn(ui.L(ui.Paint(ui.Accent, "◐ Reset here")), nil).Off(true)
	case s.Kind == "here":
		return ui.LinkOn(ui.L(ui.Paint(ui.Accent, "✎ Set here")), nil).Off(true)
	case s.Kind == "code":
		more := ""
		if len(s.Files) > 1 {
			more = " +" + itoa(len(s.Files)-1)
		}
		return ui.LinkOn(ui.L(ui.Paint(ui.Purple, "λ In code · "), ui.Code(s.File), ui.Faint(more)), func() { a.Open(CodeLink(s.File)) }).
			Name("source:" + s.File).Hint("Defined in " + strings.Join(s.Files, ", ") + ": open it in Code")
	}
	return ui.LinkOn(ui.L(ui.Faint("· Default")), nil).Off(true)
}

// DeployBadges are a machine's deployment state, and more when it went silent,
// drifted or needs a reboot. They go in a Flow; the details are the hints of
// links to Deployments.
func (a *App) DeployBadges(m core.MachineDeployment) []any {
	badge := func(name string, t ui.Tone, text, detail string) *ui.Ctl {
		return ui.LinkOn(Badge(t, text), func() { a.Open("deployments") }).Name(name + ":" + m.Host).Hint(detail)
	}
	out := []any{badge("state", ToneOf(logic.StateTone[m.State]), logic.StateLabel(m), logic.StateDetail(m))}
	if m.Silent {
		out = append(out, badge("silent", ui.Warn, "Silent", logic.SilenceDetail(m, a.Now())))
	}
	if m.Drift != "" {
		t := ui.Warn
		if m.Drift == "restart" {
			t = ui.Off
		}
		out = append(out, badge("drift", t, logic.DriftLabel[m.Drift], logic.DriftDetail(m)))
	}
	if m.System != nil && m.System.Reboot {
		out = append(out, badge("reboot", ui.Off, "Reboot pending", "A deployment changed the kernel, its modules or the initrd: a reboot loads them."))
	}
	return out
}

// CopyTarget is a machine something can be copied to, and what that means there.
type CopyTarget struct{ Name, Note string }

// CopyTo is the button "Copy to…": it asks which machines, all of them picked
// at first, then runs do with those. nil when there is no other machine.
func (a *App) CopyTo(title, note string, targets []CopyTarget, do func(to []string)) *ui.Ctl {
	if len(targets) == 0 {
		return nil
	}
	return ui.Button("Copy to…", func() {
		picked := map[string]bool{}
		for _, t := range targets {
			picked[t.Name] = true
		}
		var to []string
		dlg := &Dialog{Title: "Copy to…"}
		run := func() {
			for _, t := range targets {
				if picked[t.Name] {
					to = append(to, t.Name)
				}
			}
			dlg.Close()
		}
		dlg.Draw = func(d *ui.Doc) {
			d.Text(title)
			n := 0
			for _, t := range targets {
				if picked[t.Name] {
					n++
				}
				d.Flow(ui.Check(t.Name, picked[t.Name], func() { picked[t.Name] = !picked[t.Name] }), ui.Muted(t.Note))
			}
			d.Text(ui.Muted(note))
			label := "Pick machines"
			if n > 0 {
				label = "Copy to " + logic.Plural(n, "machine")
			}
			d.Flow(ui.ButtonAs(ui.Primary, label, run).Name("copy").Off(n == 0).Auto(), ui.Button("Cancel", dlg.Close))
		}
		a.Show(dlg)
		if len(to) > 0 {
			do(to)
		}
	})
}

// ManagedNotice says that a machine's modules/managed.nix is older than what
// the console can do, and offers to update it.
func (a *App) ManagedNotice(d *ui.Doc, h core.Host) {
	version := h.ManagedVersion
	if h.ManagedFile == nil || h.Error != "" || version >= 7 {
		return
	}
	var lacks []string
	for _, x := range []struct {
		before int
		what   []string
	}{
		{2, []string{"remove or change packages", "manage home-manager users"}},
		{3, []string{"apply what is set for every machine"}},
		{4, []string{"take a package from another nixpkgs"}},
		{5, []string{"put secrets in homes"}},
		{6, []string{"manage apps' settings and keyring entries in homes"}},
	} {
		if version < x.before {
			lacks = append(lacks, x.what...)
		}
	}
	cannot := "turn fleet modules on"
	if len(lacks) > 0 {
		cannot = strings.Join(lacks, ", ") + " or " + cannot
	}
	d.Frame(ui.Frame{Tone: ui.Warn, Title: "An older managed.nix"}, func(d *ui.Doc) {
		d.Note(ui.Warn, h.Name+" loads a modules/managed.nix from an older nixos-manager. It applies packages and options set here, but cannot "+cannot+".")
		d.Flow(ui.ButtonAs(ui.Primary, "Update managed.nix", func() { a.UpdateManagedModule(false) }), ui.Link("Open modules/managed.nix", func() { a.Open(CodeLink("modules/managed.nix")) }))
	})
}

// IsPending says whether a machine was edited since the model was evaluated.
func (a *App) IsPending(host string) bool { return slices.Contains(a.Pending, host) }
