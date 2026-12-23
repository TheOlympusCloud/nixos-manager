package machines

import (
	"fmt"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type installCard struct {
	*app.App
	host string
	read app.Res[logic.InstallState]
}

// InstallCard is how to install a machine that has a disk layout
// (hosts/<host>/disk-config.nix) with nixos-anywhere, on its Overview. The
// console only reads the installer's SSH host key, on a click; the install is a
// command a person runs. Keep what it returns: it holds what it read.
func InstallCard(a *app.App, host string) app.View { return &installCard{App: a, host: host} }

func (v *installCard) load() (logic.InstallState, error) {
	var disk, hardware api.File
	var secrets core.SecretsStatus
	var diskErr, hardwareErr, secretsErr error
	v.All(
		func() { disk, diskErr = v.API.File("hosts/" + v.host + "/disk-config.nix") },
		func() { hardware, hardwareErr = v.API.File("hosts/" + v.host + "/hardware-configuration.nix") },
		func() { secrets, secretsErr = v.API.Secrets() },
	)
	return logic.InstallReads(disk.Content, diskErr, hardware.Content, hardwareErr, &secrets, secretsErr), nil
}

func (v *installCard) Draw(d *ui.Doc) {
	// Every evaluation follows a change of the files, such as a pull after the install.
	v.read.Load(v.App, fmt.Sprintf("%p", v.Model), v.load)
	m := v.Deployment(v.host)
	installed := m != nil && (m.State != "never" || !m.LastSeen.IsZero())
	fold := "install:" + v.host
	folded := v.Folded(fold, installed)
	d.Gap()
	d.Flow(ui.LinkOn(ui.L(app.Chevron(folded), " ", ui.Strong("INSTALL WITH NIXOS-ANYWHERE")), func() { v.Fold(fold, !folded) }).Name("install").Hint("Show or hide the install steps"))
	if folded {
		return
	}
	st, dir, placeholder := v.read.Val, "hosts/"+v.host, true
	if !v.read.Ready {
		st.Generate = &placeholder
	}
	disk := ui.Muted("the disk it names,")
	if st.Disk != "" {
		disk = ui.Code(st.Disk + ",")
	}
	prose(d, ui.Muted(v.host+" has a disk layout,"), ui.Link("disk-config.nix:", func() { v.Open(app.CodeLink(dir + "/disk-config.nix")) }), ui.Muted("nixos-anywhere erases"), disk,
		ui.Muted("partitions it and installs "+v.host+" on it. This console never starts an install: you run it."))
	for _, e := range st.Errors {
		problem(d, e)
	}
	secretsOn := st.Secrets != nil && len(st.Secrets.Missing) == 0
	step(d, 1, func(d *ui.Doc) {
		prose(d, ui.Muted("Commit and push"), ui.Code(dir+"/"), ui.Muted("in"), ui.Link("Changes:", func() { v.Open("changes") }), ui.Muted("nixos-anywhere installs what the repository has."))
	})
	step(d, 2, func(d *ui.Doc) {
		d.Text("Boot "+v.host+" from the NixOS installer (or any Linux reachable as root over SSH: nixos-anywhere replaces it) and let root in over SSH: ", ui.Code("sudo passwd"), " on the installer, or your key in ", ui.Code("/root/.ssh/authorized_keys"), ".")
	})
	key := keyStepOf(v.App, v.host)
	step(d, 3, func(d *ui.Doc) {
		decrypts := "."
		if secretsOn {
			decrypts = ", which decrypts its secrets with it."
		}
		d.Text("Its SSH host key. nixos-anywhere copies the installer's key to " + v.host + decrypts)
		key.draw(d, st.Secrets, func(s core.SecretsStatus) { v.read.Val.Secrets = &s })
	})
	step(d, 4, func(d *ui.Doc) {
		first := "In"
		if secretsOn {
			first = "Commit and push the secrets. Then, in"
		}
		d.Text(first + " a clone of the repository, on a computer with Nix:")
		address, ready := key.ready()
		text := logic.AnywhereCommand(v.host, address, st.Generate != nil && *st.Generate)
		off := ""
		switch {
		case !ready:
			off = "Enter its address first"
		case !v.read.Ready:
			off = "Reading " + dir + "/"
		case st.Generate == nil:
			off = "hardware-configuration.nix could not be read"
		}
		command(d, text, copyButton(v.App, text, "the install command").Off(off != ""), off)
		switch {
		case st.Generate == nil:
			d.Text(ui.Muted("Until hardware-configuration.nix can be read, this command is not known."))
		case *st.Generate:
			d.Text(ui.Muted("It erases the disk, installs " + v.host + " and reboots it, then commits and pushes the hardware configuration nixos-anywhere wrote, so that comin deploys the same system."))
		default:
			d.Text(ui.Muted("It erases the disk, installs " + v.host + " with the hardware configuration in the repository, and reboots it."))
		}
	})
}
