package machines

import (
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func (w *wizard) nameStep(d *ui.Doc) {
	name := w.name.Trim()
	label(d, "Name")
	d.Big(name)
	d.Flow(ui.Paint(ui.Accent, "λ ›"), ui.Field{In: &w.name, Name: "name", W: min(64, d.W-4), Hint: "nas", Enter: w.next}.Ctl())
	if p := w.nameProblem(); p != "" {
		d.Problem(p)
	} else {
		if name == "" {
			name = "name"
		}
		d.Text(ui.Muted("It becomes the folder "), ui.Code("hosts/"+name+"/"), ui.Muted(" and the machine's host name, which comin uses to find its configuration."))
	}
	label(d, "Architecture")
	var all []choice
	for _, a := range logic.Architectures {
		all = append(all, choice{id: a.System, label: a.Label, aside: a.System, note: a.Note})
	}
	choices(d, w.system, all, func(id string) { w.system = id })
}

func (w *wizard) roleStep(d *ui.Doc) {
	label(d, "What is "+w.name.Trim()+" for?")
	var all []choice
	for _, r := range logic.Roles {
		all = append(all, choice{id: r.Role, label: r.Label, note: r.Note, gets: r.Gets, packages: r.Packages})
	}
	choices(d, w.role, all, func(id string) {
		if id != w.role {
			w.role, w.packages = id, nil
		}
	})
	label(d, "Packages it starts with")
	var chips []any
	for _, p := range w.chosen() {
		chips = append(chips, ui.LinkOn(ui.L(ui.Code(p), ui.Muted(" ×")), func() { w.leaveOut(p) }).Name("pkg:"+p).Hint("Leave out "+p))
	}
	chips = append(chips, ui.Field{In: &w.pkg, Name: "package", W: 20, Hint: "+ attribute", Enter: w.addPackage, Explain: "Add a package: Enter adds it"}.Ctl())
	if w.packages != nil {
		chips = append(chips, ui.Link("Back to the preset", func() { w.packages = nil }))
	}
	d.Flow(chips...)
	d.Problem(packageProblem(w.pkg.Trim()))
	d.Gap()
	d.Text(ui.Muted("All of it lands in "), ui.Code("managed.json"), ui.Muted(", so you can change any of it here later."))
}

func (w *wizard) userStep(d *ui.Doc) {
	name := w.user.Trim()
	label(d, "First user", ui.Faint(" (optional)"))
	d.Flow(ui.Field{In: &w.user, Name: "user", W: min(40, d.W), Hint: "alice", Enter: w.next}.Ctl())
	if p := w.userProblem(); p != "" {
		d.Problem(p)
	} else {
		d.Text(ui.Muted("No role creates a user. Leave it empty when users come from hand-written Nix, or add them in Users later. Its password is set on the machine ("), ui.Code("passwd"), ui.Muted(", or when the installer ISO offers to)."))
	}
	label(d, "Authorized SSH keys", ui.Faint(" (one per line)"))
	who := name
	if who == "" {
		who = "alice"
	}
	d.Flow(ui.Field{In: &w.keys, Name: "keys", W: d.W, Rows: 4, Hint: "ssh-ed25519 AAAA… " + who + "@laptop"}.Ctl())
	keys, bad := w.userKeys()
	switch {
	case bad != "":
		d.Problem(bad)
	case len(keys) > 0:
		d.Text(ui.Muted(logic.Plural(len(keys), "key")))
	case name != "" && w.role == "server":
		warn(d, "The server preset allows SSH keys only: without a key, "+name+" cannot log in over SSH.")
	default:
		d.Text(ui.Muted("The contents of "), ui.Code("~/.ssh/id_ed25519.pub"), ui.Muted(" on the computer you log in from."))
	}
	d.Gap()
	d.Flow(ui.Check("Administrator", w.wheel, func() { w.wheel = !w.wheel }), ui.Muted("in the wheel group: can use sudo"))
	d.Flow(ui.Check("home-manager", w.home, func() { w.home = !w.home }), ui.Muted("their own packages, settings and dotfiles, in the Home tab"))
	if name != "" && w.home && w.flake.Ready && !mentionsHomeManager(w.flake.Val) {
		warn(d, "flake.nix does not mention home-manager: add its input and NixOS module, as the starter flake has, or "+w.name.Trim()+" will not evaluate.")
	}
}

func (w *wizard) platformStep(d *ui.Doc) {
	name := w.name.Trim()
	label(d, "Where does "+name+" run?")
	var all []choice
	for _, p := range logic.Platforms {
		all = append(all, choice{id: p.Platform, label: p.Label, note: p.Note})
	}
	choices(d, w.platform, all, func(id string) { w.platform = id })
	if w.lxc() {
		w.container(d)
		return
	}
	label(d, "Installing NixOS")
	how := "hand"
	if w.anywhere {
		how = "anywhere"
	}
	choices(d, how, []choice{
		{id: "hand", label: "Installed by hand", note: "From the NixOS installer, as usual. Its boot loader and hardware configuration go below."},
		{id: "anywhere", label: "nixos-anywhere", note: "Erases a disk, lays it out with disko and installs over SSH. It writes the hardware configuration itself."},
	}, func(id string) { w.anywhere = id == "anywhere" })
	if w.anywhere {
		w.diskLayout(d)
		return
	}
	w.bootLoader(d)
	label(d, "Hardware configuration", ui.Faint(" (optional)"))
	if w.platform == "proxmox-vm" {
		d.Text("NixOS needs to know the VM's disks. Install NixOS in it from the ISO (and turn on ", ui.Code("QEMU Guest Agent"), " in the VM's Options), then run inside it:")
	} else {
		d.Text("NixOS needs to know " + name + "'s disks and kernel modules. On the machine, booted from the NixOS installer or already running NixOS, run:")
	}
	const generate = "nixos-generate-config --show-hardware-config"
	command(d, generate, copyButton(w.App, generate, "the command"), "")
	d.Text("and paste its output here:")
	// Over the field: under it, it would be out of sight while one types there.
	switch bad, note := logic.HardwareCheck(w.hardware.Text()); {
	case bad != "":
		d.Problem(bad)
	case note != "":
		warn(d, note)
	case w.hardware.Trim() == "":
		d.Text(ui.Muted("Leave it empty to write a placeholder now; replace "), ui.Code("hosts/"+name+"/hardware-configuration.nix"), ui.Muted(" in Code before the first deploy."))
	}
	d.Flow(ui.Field{In: &w.hardware, Name: "hardware", W: d.W, Rows: 7, Hint: "{ config, lib, pkgs, modulesPath, ... }: { imports = [ ... ]; fileSystems.\"/\" = { ... }; }", Explain: "hardware-configuration.nix"}.Ctl())
}

func (w *wizard) container(d *ui.Doc) {
	name := w.name.Trim()
	label(d, "Creating the container")
	d.Text("There is no hardware configuration: ", ui.Code("default.nix"), " imports the Proxmox container module instead. On the Proxmox host, create "+name+" from the NixOS LXC template, unprivileged and with nesting on (Nix and systemd's service sandboxing need it):")
	pct := "pct create <id> local:vztmpl/nixos-26.05-proxmox-lxc.tar.xz --hostname " + name + " --ostype nixos --unprivileged 1 --features nesting=1 --net0 name=eth0,bridge=vmbr0,ip=dhcp"
	command(d, pct, copyButton(w.App, pct, "the command"), "")
	d.Text(ui.Muted("Then switch it once to this configuration with "), ui.Code("nixos-rebuild switch --flake <repository>#"+name), ui.Muted("; comin keeps it up to date from then on. The README's Proxmox section has the template download and the details."))
}

func (w *wizard) diskLayout(d *ui.Doc) {
	label(d, "Disk layout")
	var all []choice
	for _, l := range logic.Disks {
		all = append(all, choice{id: l.Disk, label: l.Label, note: l.Note})
	}
	choices(d, w.disk, all, func(id string) { w.disk = id })
	on := " on UEFI"
	if w.system == "x86_64-linux" {
		on = ", on BIOS and UEFI"
	}
	d.Text(ui.Muted("Both have a 1 GiB boot partition and boot with GRUB" + on + "."))
	label(d, "Disk to erase")
	d.Flow(ui.Field{In: &w.device, Name: "device", W: min(60, d.W), Hint: "/dev/nvme0n1", Enter: w.next}.Ctl())
	if p := logic.DeviceProblem(w.device.Trim()); p != "" {
		d.Problem(p)
		return
	}
	vm := ui.L()
	if w.platform == "proxmox-vm" {
		vm = ui.L(ui.Muted(", or "), ui.Code("/dev/vda"), ui.Muted(" for a VirtIO Block disk"))
	}
	d.Text(ui.Muted("As "), ui.Code("lsblk"), ui.Muted(" shows it on the machine: "), ui.Code("/dev/sda"), ui.Muted(", "), ui.Code("/dev/nvme0n1"), vm,
		ui.Muted(". A "), ui.Code("/dev/disk/by-id/…"), ui.Muted(" name stays right when disks are added. Everything on it is erased when you run the install."))
}

func (w *wizard) bootLoader(d *ui.Doc) {
	label(d, "Boot loader")
	if w.system != "x86_64-linux" {
		d.Text(ui.Muted("systemd-boot, on UEFI: GRUB's BIOS target is x86_64 only."))
		return
	}
	var all []choice
	for _, b := range logic.BootLoaders {
		all = append(all, choice{id: b.Boot, label: b.Label, note: b.Note})
	}
	choices(d, w.boot, all, func(id string) { w.boot = id })
	d.Text(ui.Muted("As the installer set it up: "), ui.Code("grep boot.loader /etc/nixos/configuration.nix"), ui.Muted(" on the machine tells."))
	if !w.grubBIOS() {
		return
	}
	label(d, "Disk GRUB is on")
	d.Flow(ui.Field{In: &w.grubDevice, Name: "grub", W: min(60, d.W), Hint: "/dev/sda", Enter: w.next}.Ctl())
	if p := logic.DeviceProblem(w.grubDevice.Trim()); p != "" {
		d.Problem(p)
	} else {
		d.Text(ui.Muted("The installer's "), ui.Code("boot.loader.grub.device"), ui.Muted(": a whole disk such as "), ui.Code("/dev/sda"), ui.Muted(", not a partition."))
	}
}

func (w *wizard) review(d *ui.Doc) {
	spec := w.spec()
	d.Text("These files are written to the working copy; nothing is committed until you review them in Changes.")
	if w.flake.Ready {
		if registers(w.flake.Val) {
			d.Text(ui.Paint(ui.Green, "✓ flake.nix finds hosts/"+spec.Name+"/ by itself."))
		} else {
			warn(d, "flake.nix lists its machines by hand: you will get the line to add.")
		}
	}
	if w.role == "server" && spec.User == nil {
		warn(d, "The server preset allows SSH keys only and creates no user: add yours with a key in Users before deploying, or nobody can log in over SSH.")
	} else if w.role == "server" && len(spec.User.Keys) == 0 {
		warn(d, "The server preset allows SSH keys only, and "+spec.User.Name+" has no key: add one in Users before deploying, or "+spec.User.Name+" cannot log in over SSH.")
	}
	if w.layout() && w.flake.Ready && !core.HasDiskoInput(w.flake.Val) {
		warn(d, "flake.nix has no disko input, which disk-config.nix needs: add it to its inputs, then Lock.")
		d.Indent(2, func(d *ui.Doc) {
			d.Pre(core.DiskoInputSnippet, ui.FgStrong)
			d.Flow(copyButton(w.App, core.DiskoInputSnippet, "the disko input"))
		})
	}
	d.Gap()
	files := logic.PreviewFiles(spec)
	var tabs []ui.Tab
	for _, f := range files {
		tabs = append(tabs, ui.Tab{ID: logic.Base(f.Path), Label: logic.Base(f.Path)})
	}
	at := slices.IndexFunc(tabs, func(t ui.Tab) bool { return t.ID == w.file })
	if at < 0 {
		at = len(files) - 1
	}
	d.Tabs(tabs, tabs[at].ID, func(id string) { w.file = id })
	f := files[at]
	d.Text(ui.Strong(f.Path), "  ", ui.Muted(f.Note))
	d.Frame(ui.Frame{Kind: ui.Square}, func(d *ui.Doc) {
		d.Scroll("file:"+tabs[at].ID, min(20, strings.Count(f.Content, "\n")+1), false, func(d *ui.Doc) { d.Pre(f.Content, ui.Fg) })
	})
	if w.layout() {
		label(d, "Installing it")
		d.Text(ui.Muted("Once you commit and push, " + spec.Name + "'s page walks you through it: boot the NixOS installer, fetch its SSH host key for secrets, then run this from a clone of the repository. Nothing is installed until you do."))
		d.Text(ui.Code(logic.AnywhereCommand(spec.Name, "", true)))
	}
}
