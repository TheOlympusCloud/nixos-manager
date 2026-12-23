package machines

import (
	"fmt"
	"slices"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// installer is the installer ISO on the list of machines: a USB stick that
// installs one machine as the repository has it, built on the server from what
// is pushed; then how to install it, with the step that approves its SSH host
// key for its secrets.
type installer struct {
	*app.App
	onNew func()

	isos    app.Res[[]core.ISO]
	secrets app.Res[core.SecretsStatus]
	host    string // the machine picked
	busy    bool   // a build is being asked for
	err     string
	log     string // the build whose log is open, by its job
	asked   string // the job another view last asked to show
	chosen  string // the ISO whose install steps are shown
	polls   int
}

// load reads the list, and again every three seconds while one is being built.
func (v *installer) load() ([]core.ISO, error) {
	list, err := v.API.ISOs()
	if err != nil {
		list = v.isos.Val
	} else {
		v.RefreshJobs() // its message says when a build ends
	}
	v.polls++
	if mine := v.polls; logic.IsoBuilding(list) {
		v.Go(func() {
			if v.Sleep(3*time.Second) && mine == v.polls {
				v.isos.Again()
			}
		})
	}
	return list, err
}

func (v *installer) build() {
	if v.busy {
		return
	}
	v.busy, v.err = true, ""
	iso, err := v.API.BuildISO(v.picked().Name)
	if v.busy = false; err != nil {
		v.err = err.Error()
	} else {
		v.log = iso.Job
	}
	v.isos.Again()
}

// picked is the machine to build an ISO of: the first one until another is
// picked. The Gate draws this view only with machines.
func (v *installer) picked() *core.Host {
	if h := v.Host(v.host); h != nil {
		return h
	}
	return &v.Hosts()[0]
}

func (v *installer) pick() {
	names, at := []string{}, 0
	for i, h := range v.Hosts() {
		if names = append(names, h.Name); h.Name == v.host {
			at = i
		}
	}
	if i := v.Pick("Machine", names, at); i >= 0 {
		v.host = names[i]
	}
}

// shown is the ISO whose install steps are on screen, or nil.
func (v *installer) shown() *core.ISO {
	var first *core.ISO
	for i := range v.isos.Val {
		switch iso := &v.isos.Val[i]; {
		case iso.State != "ready":
		case iso.ID == v.chosen:
			return iso
		case first == nil:
			first = iso
		}
	}
	return first
}

func (v *installer) draw(d *ui.Doc) {
	v.isos.Load(v.App, "", v.load)
	v.secrets.Load(v.App, "", v.API.Secrets) // when they are off on this server, the key step says so
	if v.Shown != v.asked && v.isos.Ready {
		v.Later(func() { // Show log, in a message about a build
			v.asked = v.Shown
			if slices.ContainsFunc(v.isos.Val, func(i core.ISO) bool { return i.Job != "" && i.Job == v.Shown }) {
				v.log = v.Shown
			}
		})
	}
	d.Section("Installer ISO")
	d.Text(ui.Muted("A USB stick that installs one machine as the repository has it: the NixOS installer from the fleet's nixpkgs, and "), ui.Code("sudo fleet-install"),
		ui.Muted(", which fetches the repository, partitions the disk with the machine's disk layout and installs it, already enrolled: comin pulls from the repository and the machine reports to Deployments. Nothing secret is on it."))
	d.Gap()
	host, label := v.picked(), "Build ISO"
	if v.busy {
		label = "Starting…"
	}
	d.Flow(ui.Muted("Machine"), ui.Choice("iso-host", host.Name, v.pick).Hint("The machine the ISO installs"),
		ui.ButtonAs(ui.Primary, label, v.build).Name("build").Off(v.busy), ui.Muted("or"), ui.Button("+ New machine", v.onNew))
	if r := logic.ReportReadiness(host); r != nil {
		warn(d, r.Text)
		if r.Fix {
			d.Flow(ui.Button("Update the report module", func() { v.UpdateReportModule() }), ui.Paint(ui.Yellow, "then commit and push it before you build."))
		}
	}
	prose(d, ui.Muted("It installs the machine as it is pushed: commit and push a new one in"), ui.Link("Changes", func() { v.Open("changes") }),
		ui.Muted("before you build its ISO. A build runs apart from the checks; the last 3 ISOs are kept."))
	for _, e := range []string{v.err, message(v.isos.Err)} {
		if e != "" {
			problem(d, e)
		}
	}
	v.list(d)
	if iso := v.shown(); iso != nil {
		v.steps(d, *iso)
	}
}

func message(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (v *installer) list(d *ui.Doc) {
	isos := v.isos.Val
	if len(isos) == 0 {
		return
	}
	d.Gap()
	shown := v.shown()
	wide := d.W >= 104
	var rows []ui.Cells
	for _, i := range isos {
		dot, text := logic.IsoState(i)
		mark := app.ToneOf(dot).Mark()
		if dot == "busy" {
			mark = d.Spin()
		}
		at := i.Finished
		if at.IsZero() {
			at = i.Started
		}
		size, sum := "", ""
		if i.Size > 0 {
			size = logic.Bytes(i.Size)
		}
		if i.SHA256 != "" {
			sum = i.SHA256[:min(12, len(i.SHA256))] + "…"
		}
		cells := []ui.Line{
			ui.L(ui.Strong(i.Host)),
			ui.L(ui.Code(logic.Short(i.Commit)), " ", ui.Muted(i.Branch)),
			ui.L(mark, " "+text+" ", ui.Muted(logic.Ago(at, v.Now()))),
		}
		if wide {
			cells = append(cells, ui.L(size), ui.L(ui.Code(sum)))
			rows = append(rows, ui.Cells{Row: ui.Row{Key: "iso:" + i.ID, Items: v.actions(d, i), Selected: shown != nil && shown.ID == i.ID}, Cells: cells})
			continue
		}
		d.In("iso:"+i.ID, func() {
			d.Flow(cells[0], cells[1], cells[2], size)
			d.Indent(2, func(d *ui.Doc) { d.Flow(v.actions(d, i)...) })
		})
	}
	if wide {
		d.Table([]ui.Head{{Text: "Machine", Max: 24}, {Text: "Commit", Max: 24}, {Text: "State", Grow: true}, {Text: "Size", Right: true}, {Text: "SHA-256"}}, rows)
	}
	for _, i := range isos {
		if i.Job != "" && i.Job == v.log && i.State != "ready" {
			d.Gap()
			d.Text(ui.Strong("The build of " + i.Host + " at " + logic.Short(i.Commit)))
			v.JobLog(d, i.Job, 16, true)
		}
	}
}

// actions are what can be done with an ISO.
func (v *installer) actions(d *ui.Doc, i core.ISO) []any {
	if dl := memoryOf(v.App).downloads[i.ID]; dl != nil {
		got := float64(dl.got.Load()) / float64(max(1, i.Size))
		return []any{d.Meter(got, 12, true, ui.Accent), fmt.Sprintf("%3d%%", int(got*100)), ui.Button("Cancel", dl.cancel).Hint("Stop the download and delete what came")}
	}
	switch {
	case i.State == "ready":
		return []any{
			ui.Button("Download", func() { save(v.App, i) }).Hint(i.File + ", into your Downloads folder"),
			ui.Button("Install steps", func() { v.chosen = i.ID }),
		}
	case i.Job != "" && i.Job == v.log:
		return []any{ui.Link("Hide the log", func() { v.log = "" }).Name("log")}
	case i.Job != "":
		return []any{ui.Link("Show the log", func() { v.log = i.Job }).Name("log")}
	}
	return nil
}

// steps are how to install a machine from its ISO.
func (v *installer) steps(d *ui.Doc, iso core.ISO) {
	d.Gap()
	d.Text(ui.Strong("Installing "+iso.Host+" from "), ui.Code(iso.File))
	step(d, 1, func(d *ui.Doc) {
		d.Text("Check the download: ", ui.Code("sha256sum "+iso.File), " prints ", ui.Code(iso.SHA256), ". Then write it to a USB stick, which it erases (", ui.Code("lsblk"), " names the stick):")
		flash := logic.FlashCommand(iso.File)
		command(d, flash, copyButton(v.App, flash, "the command"), "")
	})
	step(d, 2, func(d *ui.Doc) {
		d.Text("Boot "+iso.Host+" from the stick and run ", ui.Code("sudo fleet-install"), ". It shows the machine's addresses and the SSH host key "+iso.Host+" will keep, and waits.")
	})
	step(d, 3, func(d *ui.Doc) {
		d.Text("Its key, so that " + iso.Host + " opens its secrets and its report token from its first start:")
		var secrets *core.SecretsStatus
		if v.secrets.Ready {
			secrets = &v.secrets.Val
		}
		keyStepOf(v.App, iso.Host).draw(d, secrets, v.secrets.Set)
		prose(d, ui.Span{Text: "Then commit and push the secrets in"}, ui.Link("Changes.", func() { v.Open("changes") }))
	})
	step(d, 4, func(d *ui.Doc) {
		d.Text("Back on " + iso.Host + ", press Enter. fleet-install fetches the repository (a private one asks for a Forgejo user and a token), erases the disk once you type the machine's name, installs it, and pushes the hardware configuration it wrote. Take out the stick and reboot.")
	})
}
