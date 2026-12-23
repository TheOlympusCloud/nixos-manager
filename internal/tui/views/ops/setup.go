package ops

import (
	"cmp"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// setup is how to turn reporting on: the address for the repository, and each
// machine's own token.
type setup struct {
	*app.App
	picked string
	token  app.Res[string] // the picked machine's, while this is on screen
	reveal bool
}

// forget drops the token once nobody looks at it.
func (s *setup) forget() {
	s.token.Reset()
	s.reveal = false
}

// known are the fleet's machines, those that never reported first, and which reported.
func (s *setup) known() (names []string, reported map[string]bool) {
	reported = map[string]bool{}
	for _, h := range s.Hosts() {
		reported[h.Name] = false
	}
	if s.Overview != nil {
		for _, m := range s.Overview.Machines {
			reported[m.Host] = len(m.Reports) > 0 || !m.LastSeen.IsZero()
		}
	}
	names = slices.Sorted(maps.Keys(reported))
	slices.SortStableFunc(names, func(a, b string) int {
		switch {
		case reported[a] == reported[b]:
			return 0
		case reported[b]:
			return -1
		}
		return 1
	})
	return names, reported
}

func (s *setup) Draw(d *ui.Doc) {
	names, reported := s.known()
	step := func(n, title string, fn func(*ui.Doc)) {
		d.Gap()
		d.Line(ui.Span{Text: " " + n + " ", Style: ui.Style{FG: ui.OnAccent, BG: ui.Accent, Bold: true}}, " ", ui.Strong(title))
		d.Indent(4, fn)
	}
	d.In("setup", func() {
		step("1", "Tell the machines where this console is", s.address)
		step("2", "Put each machine's report token on it", func(d *ui.Doc) { s.install(d, names, reported) })
		step("3", "Deploy", func(d *ui.Doc) {
			d.Text(ui.Muted("The first report arrives with the next deployment after both are in place: comin runs the hook its running version knows, so push one more change if a machine stays silent."))
			var chips []any
			for _, h := range names {
				face, hint := ui.L(ui.Muted("− "+h+" ")), h+" has not reported yet"
				if reported[h] {
					face, hint = ui.L(ui.Paint(ui.Green, "✓ "+h+" ")), h+" reports its deployments"
				}
				chips = append(chips, ui.LinkOn(face, func() { s.Open(app.MachineLink(h)) }).Name("who:"+h).Hint(hint))
			}
			d.Flow(chips...)
		})
	})
}

func (s *setup) address(d *ui.Doc) {
	line := logic.URLLine(s.API.Base)
	d.Text(ui.Muted("In modules/common.nix, then commit and push. comin installs the report hook on every machine."))
	d.Pre(line, ui.FgStrong)
	d.Flow(ui.Button("Copy", func() { s.Copy(line, "the line for common.nix") }).Name("copy-url").Hint("Copy the line for common.nix"),
		ui.Link("Open modules/common.nix", func() { s.Open(app.CodeLink("modules/common.nix")) }))
	d.Gap()
	if u, err := url.Parse(s.API.Base); err == nil && logic.LocalOnly(u.Hostname()) {
		d.Note(ui.Warn, "This program reaches the server at "+u.Hostname()+", which the machines cannot reach. Use the LAN or Tailscale address they know this server by.")
		return
	}
	d.Text(ui.Muted("Use the address the machines reach this server at: its LAN name or its Tailscale name."))
	d.Text(ui.Muted("Or let this console do it: it writes the module, has every machine comin deploys load it, and sets this address in each one's managed.json, to commit and push."))
	d.Flow(ui.Button("Update the report module", func() { s.UpdateReportModule() }))
}

func (s *setup) install(d *ui.Doc, names []string, reported map[string]bool) {
	d.Text(ui.Muted("Every machine has its own token, kept in a file on that machine and never in the repository. A token only reports for its machine; a machine without one reports nothing."))
	if len(names) == 0 {
		d.Text(ui.Muted("The machines show here once the fleet is evaluated."))
	} else {
		s.tokenOf(d, cmp.Or(s.picked, names[0]), names, reported)
	}
	d.Gap()
	d.Text(ui.Muted("Logs in as root, and the token travels on stdin. With sudo instead, use your user and "), ui.Code("sudo install"),
		ui.Muted(" (sudo must not ask for a password). Or, with no SSH at all, store every machine's token as its secret in Settings → Secrets (the starter fleet's sops-nix setup uses it); with agenix or your own sops-nix setup, set "),
		ui.Code("fleet.deployReport.tokenFile"), ui.Muted(" to the secret's path instead of "), ui.Code(logic.TokenFile), ui.Muted("."))
	d.Flow(ui.Link("Open Settings", func() { s.Open("settings/secrets") }), ui.Button("New tokens for every machine", s.regenerate))
	if s.Overview == nil || !s.Overview.SharedToken {
		return
	}
	d.Gap()
	d.Frame(ui.Frame{Tone: ui.Warn}, func(d *ui.Doc) {
		d.Note(ui.Warn, "This console still accepts the shared fleet token machines were set up with before each had its own. Whoever holds it can report as any machine.")
		if on := logic.OnSharedToken(s.Overview); len(on) > 0 {
			d.Text("Still on it: ", ui.Strong(strings.Join(on, ", ")), ". Install their own tokens in the same file, then stop accepting it.")
		} else {
			d.Text("No machine reported with it lately.")
		}
		d.Text("The next release stops accepting it anyway.")
		d.Flow(ui.Button("Stop accepting the shared token", s.dropShared))
	})
}

func (s *setup) tokenOf(d *ui.Doc, host string, names []string, reported map[string]bool) {
	s.token.Load(s.App, host, func() (string, error) { return s.API.DeployToken(host) })
	token, shown, toggle := s.token.Val, "…", "Show"
	if token != "" {
		shown = token[:min(4, len(token))] + strings.Repeat("•", 12)
	}
	if s.reveal {
		toggle = "Hide"
		shown = cmp.Or(token, "…")
	}
	to := host
	if h := s.Host(host); h != nil && h.HostName != "" {
		to = h.HostName
	}
	note := func(h string) string {
		if reported[h] {
			return h + " · reports"
		}
		return h
	}
	d.Flow(ui.Muted("Machine  "), ui.Choice("machine", note(host), func() {
		options := make([]string, len(names))
		for i, h := range names {
			options[i] = note(h)
		}
		if i := s.Pick("Machine", options, slices.Index(names, host)); i >= 0 && names[i] != host {
			s.picked = names[i]
			s.token.Reset()
		}
	}))
	d.Flow(ui.Muted("Its token"), ui.L(ui.Strong(shown)), ui.Button(toggle, func() { s.reveal = !s.reveal }).Name("reveal"),
		ui.Button("Copy", func() { s.Copy(token, "the report token of "+host) }).Name("copy-token").Hint("Copy the report token of "+host).Off(token == ""))
	if s.token.Err != nil {
		d.Note(ui.Err, s.token.Err.Error())
		d.Flow(ui.Link("Try again", s.token.Again))
	}
	d.Gap()
	d.Pre(logic.InstallCommand(shown, to), ui.FgStrong)
	d.Flow(ui.Button("Copy", func() { s.Copy(logic.InstallCommand(token, to), "the command for "+host) }).Name("copy-command").Hint("Copy the command for " + host).Off(token == ""))
}

func (s *setup) regenerate() {
	if !s.Confirm(app.Spec{
		Title: "Make new report tokens?", OK: "Make new tokens", Danger: true,
		Message: "Every machine gets a new token. Machines that keep theirs in the secrets get the new one there, to commit and push; the others stop reporting until they get it.",
	}) {
		return
	}
	stored, err := s.API.RegenerateDeployTokens()
	if err != nil {
		s.Report(err, "Could not make new tokens")
		return
	}
	if n := len(stored); n > 0 {
		stops := "they stop"
		if n == 1 {
			stops = "it stops"
		}
		s.Toast(app.Toast{Kind: app.ToastOK, Title: "New tokens", Actions: s.ViewChanges(), Text: "New tokens are in the secrets of " + strings.Join(stored, ", ") + ": commit and push them, or " + stops + " reporting."})
	}
	s.token.Reset()
	s.reveal = true
	s.LoadDeployments()
}

func (s *setup) dropShared() {
	on := logic.OnSharedToken(s.Overview)
	spec := app.Spec{Title: "Stop accepting the shared token?", OK: "Stop accepting it", Danger: len(on) > 0}
	switch len(on) {
	case 0:
		spec.Message = "No machine reported with it lately. Machines that still have it stop reporting until they get their own token."
	case 1:
		spec.Message = on[0] + " still reports with it and will stop reporting until it gets its own token."
	default:
		spec.Message = strings.Join(on, ", ") + " still report with it and will stop reporting until they get their own token."
	}
	if !s.Confirm(spec) {
		return
	}
	if err := s.API.DropSharedDeployToken(); err != nil {
		s.Report(err, "Could not stop accepting the shared token")
		return
	}
	s.LoadDeployments()
}
