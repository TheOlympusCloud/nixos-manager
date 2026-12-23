package settings

import (
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// general is what the server runs on, its mode and version, and this console's look.
type general struct {
	*app.App
	switching bool // the mode
	modeErr   string
	checking  bool // for a new version
}

func (v *general) draw(d *ui.Doc) {
	d.Columns(100,
		ui.Col{Share: 3, Draw: func(d *ui.Doc) { v.repository(d); d.Gap(); v.checks(d) }},
		ui.Col{Share: 2, Draw: func(d *ui.Doc) { v.version(d); d.Gap(); v.look(d); d.Gap(); v.about(d) }})
}

func (v *general) repository(d *ui.Doc) {
	upstream := ""
	if v.Status != nil {
		upstream = v.Status.Upstream
	}
	up := ui.Code(upstream)
	switch {
	case upstream != "":
	case v.Info.Remote != "":
		up = ui.Muted("Not pushed yet")
	default:
		up = ui.Muted("None")
	}
	d.Frame(ui.Frame{Title: "Repository"}, func(d *ui.Doc) {
		w := d.W - len("Commit author") - 2
		d.Pairs(
			ui.P("Working copy", append(fold(w, ui.Code(v.Info.Root)), ui.Faint("NIXMGR_REPO"))...),
			ui.P("Branch", append([]any{ui.Paint(ui.Accent, "⎇")}, fold(w-2, ui.Code(v.Branch()))...)...),
			ui.P("Upstream", fold(w, up)...),
			ui.P("Commit author", append(fold(w, ui.Paint(ui.Fg, v.Info.Author)), ui.Faint("NIXMGR_AUTHOR_NAME,"), ui.Faint("NIXMGR_AUTHOR_EMAIL"))...),
		)
		d.Gap()
		d.Text(ui.Muted("These come from the server’s environment variables (shown on the right) and change when it restarts with new values."))
		if v.Info.Remote != "" && upstream != "" {
			d.Gap()
			d.Note(ui.Info, "Machines running comin deploy what is pushed to ", ui.Code("main"), "; a ", ui.Code("testing-<machine>"), " branch deploys to that machine only, for a trial: Changes → Try on pushes one.")
		}
	})
}

func (v *general) checks(d *ui.Doc) {
	d.Frame(ui.Frame{Title: "Checks"}, func(d *ui.Doc) {
		var busy any
		if v.switching {
			busy = d.Spin()
		}
		d.Flow(ui.Switch("light", v.Light(), v.switchMode).Off(v.switching).Hint("Light mode: commit and push without checks here"), "Light mode", busy)
		d.Gap()
		if v.Light() {
			d.Text(ui.Muted("This server checks and builds nothing before a commit or a push: a commit only needs its Nix files to parse, and the push webhook checks nothing. Each machine evaluates and builds what comin pulls before it switches, keeps the system it runs when that fails, and reports how it went in Deployments, with what Nix said. Checks still run when you start them, and the push dialog can check one push here."))
		} else {
			d.Text(ui.Muted("Full mode: a commit and a push need a passing check here, which runs "), ui.Code("nix flake check"), ui.Muted(" and evaluates and dry-builds every machine they change (builds them, with "), ui.Code("checks.build = true"), ui.Muted("). Light mode skips that for speed and lets each machine validate what it pulls."))
		}
		failed(d, v.modeErr)
	})
}

func (v *general) switchMode() {
	v.switching, v.modeErr = true, ""
	light, err := v.API.SetMode(!v.Light())
	v.switching = false
	if err != nil {
		v.modeErr = err.Error()
	} else if v.Info != nil {
		v.Info.Light = light
	}
}

// version is which server this is and what it runs, whether main has more, and
// what the last update said.
func (v *general) version(d *ui.Doc) {
	s := v.Updating.Status
	d.Frame(ui.Frame{Title: "Version"}, func(d *ui.Doc) {
		w := d.W - len("This program") - 2
		pairs := []ui.Pair{ui.P("Connected to", fold(w, ui.Code(v.API.Base))...)}
		if s != nil {
			pairs = append(pairs, ui.P("This server", fold(w, ui.Code(s.Version))...))
			switch {
			case s.Error != "":
				pairs = append(pairs, ui.P("Newest", fold(w, ui.Paint(ui.Red, "Not known: "+s.Error))...))
			case s.Behind != 0:
				pairs = append(pairs, ui.P("Newest", ui.Link(logic.Plural(s.Behind, "commit")+" newer ↗", func() { v.OpenURL(s.URL) })))
			default:
				pairs = append(pairs, ui.P("Newest", "The same: up to date"))
			}
		}
		if v.Version != "" {
			pairs = append(pairs, ui.P("This program", fold(w, ui.Code(v.Version))...))
		}
		d.Pairs(pairs...)
		if s == nil {
			return
		}
		if v.Version != "" && s.Version != "" && v.Version != s.Version {
			d.Note(ui.Warn, "This program and the server have different versions.")
		}
		d.Gap()
		label := "Check now"
		if v.checking {
			label = "Checking…"
		}
		d.Flow(ui.Button(label, v.check).Name("check").Off(v.checking))
		if s.Run != nil && s.Run.Log != "" && (logic.UnderWay(s) || s.Run.State == "failed") {
			d.Gap()
			if s.Run.State == "failed" {
				d.Text(ui.Muted("The last update failed:"))
			} else {
				d.Text(ui.Muted("The update under way:"))
			}
			output(d, "log", s.Run.Log, 20, true)
		}
	})
}

func (v *general) check() {
	v.checking = true
	v.Report(v.LoadSelfUpdate(true), "Cannot check for a new version")
	v.checking = false
}

func (v *general) look(d *ui.Doc) {
	d.Frame(ui.Frame{Kind: ui.Dash, Title: "Theme"}, func(d *ui.Doc) {
		theme := func(name, label string) *ui.Ctl {
			return ui.Radio(label, v.Theme() == name, func() { v.SetTheme(name) })
		}
		d.Flow(theme("night", "Night"), " ", theme("print", "Print"))
		d.Gap()
		d.Text(ui.Muted("Night is the default. Print is the same console on greenbar paper, for daylight. This program remembers the choice."))
	})
}

const mark = " ╲  λ  ╱\n  ╲ │ ╱\nλ ──❄── λ\n  ╱ │ ╲\n ╱  λ  ╲"

func (v *general) about(d *ui.Doc) {
	d.Frame(ui.Frame{Title: "About"}, func(d *ui.Doc) {
		d.Columns(0,
			ui.Col{W: 9, Draw: func(d *ui.Doc) { d.Pre(mark, ui.Accent) }},
			ui.Col{Share: 1, Draw: func(d *ui.Doc) {
				d.Text(ui.Muted("The story of how NixOS and this console fit together is on the web page."))
				d.Flow(ui.Link("Watch the intro ↗", func() { v.OpenURL(v.API.Base + "/#/intro") }))
			}})
	})
}
