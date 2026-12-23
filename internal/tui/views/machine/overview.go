package machine

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/machines"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/ops"
)

type overview struct {
	*page
	install app.View
}

var groupColor = map[string]ui.Color{"services": ui.GServices, "programs": ui.GPrograms, "virtualisation": ui.GVirtualisation, "hardware": ui.GHardware}

func (v *overview) Draw(d *ui.Doc) {
	h := v.host()
	v.tiles(d, h)
	d.Gap()
	d.Columns(100,
		ui.Col{Share: 3, Draw: func(d *ui.Doc) { v.features(d, h) }},
		ui.Col{Share: 2, Draw: func(d *ui.Doc) {
			// The wizard gave it a disk layout: nixos-anywhere installs it.
			if slices.ContainsFunc(v.Entries, func(e core.Entry) bool { return e.Path == "hosts/"+h.Name+"/disk-config.nix" }) {
				if v.install == nil {
					v.install = machines.InstallCard(v.App, h.Name)
				}
				d.In("install", func() { v.install.Draw(d) })
				d.Gap()
			}
			d.In("deployment", func() { ops.DeploymentCard(v.App, d, h.Name) })
			d.Gap()
			v.access(d, h)
			if h.Secrets != nil {
				v.secrets(d, h)
			}
			v.files(d, h)
		}})
}

func (v *overview) tiles(d *ui.Doc, h *core.Host) {
	fromRepo, services := 0, 0
	for _, p := range h.Packages {
		if slices.ContainsFunc(p.Files, logic.IsRepoFile) {
			fromRepo++
		}
	}
	for _, f := range h.Features {
		if f.Group == "services" {
			services++
		}
	}
	var types []string
	for _, f := range h.FileSystems {
		if !slices.Contains(types, f.FSType) {
			types = append(types, f.FSType)
		}
	}
	firewall := "firewall off"
	if h.Ports.Firewall {
		firewall = "firewall on"
	}
	tiles := []struct {
		label string
		value int
		note  string
		tab   string
	}{
		{"Packages", len(h.Packages), fmt.Sprintf("%d from this repository", fromRepo), "packages"},
		{"Services & programs", len(h.Features), logic.Plural(services, "service"), "services"},
		{"Users", len(h.Users), fmt.Sprintf("%d with home-manager", len(logic.HomeUsers(*h))), "users"},
		{"Open ports", len(h.Ports.TCP) + len(h.Ports.UDP), firewall, "network"},
		{"File systems", len(h.FileSystems), strings.Join(types, ", "), "network"},
	}
	figure := func(d *ui.Doc, n int) { d.Line(ui.Strong(strconv.Itoa(n))) }
	if d.Left(1) >= 24 { // decided once: a lower row of tiles has less room, and they should look the same
		figure = func(d *ui.Doc, n int) {
			for _, r := range ui.Pixels(strconv.Itoa(n)) {
				d.Line(ui.Paint(ui.FgStrong, r))
			}
		}
	}
	per := max(1, min(len(tiles), (d.W+2)/21))
	even := (d.W - 2*(per-1)) / per
	for i := 0; i < len(tiles); i += per {
		cols := make([]ui.Col, per)
		for j := range cols {
			if cols[j] = (ui.Col{Share: 1, Draw: func(*ui.Doc) {}}); i+j >= len(tiles) {
				continue
			}
			t := tiles[i+j]
			if w := ui.Width(t.label) + 6; w > even && w < d.W { // its name does not fit in an even share
				cols[j].W, cols[j].Share = w, 0
			}
			cols[j].Draw = func(d *ui.Doc) {
				d.Frame(ui.Frame{Title: t.label, Lift: true}, func(d *ui.Doc) {
					figure(d, t.value)
					note := append(ui.L(ui.Muted(t.note)).Wrap(d.W, ""), nil) // all tiles have room for two rows
					d.Row(ui.Row{Key: "tile:" + t.label, Text: note[0], Do: func() { v.Open(app.MachineLink(h.Name, t.tab)) }, Hint: fmt.Sprintf("%s: %d, %s", t.label, t.value, t.note)})
					d.Lines(note[1:max(2, len(note)-1)])
				})
			}
		}
		d.Columns(0, cols...)
	}
}

func (v *overview) features(d *ui.Doc, h *core.Host) {
	d.Section("Features")
	for _, g := range logic.GroupOrder {
		var names []string
		for _, f := range h.Features {
			if f.Group == g {
				names = append(names, f.Name)
			}
		}
		if len(names) > 0 {
			labelled(d, logic.GroupLabel[g], 14, func(d *ui.Doc) { d.Text(words(groupColor[g], names)) })
		}
	}
	if len(h.Features) == 0 {
		d.Text(ui.Muted("No services, programs, virtualisation or hardware support enabled."))
	}
}

func numbers(ns []int) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = strconv.Itoa(n)
	}
	return out
}

func (v *overview) access(d *ui.Doc, h *core.Host) {
	d.Frame(ui.Frame{Title: "Users and access"}, func(d *ui.Doc) {
		users := make([]string, len(h.Users))
		for i, u := range h.Users {
			if users[i] = u.Name; u.Home != nil {
				users[i] += " · home-manager"
			}
		}
		labelled(d, "Users", 12, func(d *ui.Doc) { d.Text(words(ui.FgStrong, users)) })
		labelled(d, "TCP ports", 12, func(d *ui.Doc) { d.Text(words(ui.FgStrong, numbers(h.Ports.TCP))) })
		labelled(d, "UDP ports", 12, func(d *ui.Doc) { d.Text(words(ui.FgStrong, numbers(h.Ports.UDP))) })
		labelled(d, "File systems", 12, func(d *ui.Doc) {
			var fs []any
			for _, f := range h.FileSystems {
				fs = append(fs, ui.L(ui.Code(f.MountPoint), " ", ui.Muted(f.FSType), " "))
			}
			d.Flow(fs...)
		})
	})
}

func (v *overview) secrets(d *ui.Doc, h *core.Host) {
	d.Section("Secrets")
	if len(h.Secrets) == 0 {
		d.Text(ui.Muted("None. A machine gets secrets once its SSH host key is in Settings → Secrets."))
		d.Flow(ui.Link("Settings → Secrets", func() { v.Open("settings/secrets") }))
		return
	}
	for _, s := range h.Secrets {
		owner := s.Owner
		if owner == "" {
			owner = "root"
		}
		d.In("secret:"+s.Name, func() {
			d.Text(ui.Code(s.Path))
			var file *ui.Ctl
			if s.File != "" && logic.IsRepoFile(s.File) {
				file = ui.Link(s.File, func() { v.Open(app.CodeLink(s.File)) }).Hint("The sops file " + s.Name + " comes from")
			}
			d.Indent(2, func(d *ui.Doc) { d.Flow(ui.Muted(owner+" · "+s.Mode+" "), file) })
		})
	}
}

func (v *overview) files(d *ui.Doc, h *core.Host) {
	d.Section("Configured by")
	for _, f := range h.Files {
		var here any
		if h.ManagedFile != nil && f == *h.ManagedFile {
			here = ui.Paint(ui.Accent, " ✎ Set here")
		}
		d.Flow(ui.Link(f, func() { v.Open(app.CodeLink(f)) }), here)
	}
}
