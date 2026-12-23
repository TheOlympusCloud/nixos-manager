package logic

import (
	"cmp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// The new-machine wizard: names, role presets and a preview of the files it writes.

// MachineNameProblem says what is wrong with a new machine name ("" when fine). It becomes networking.hostName, so it must be a valid host name.
func MachineNameProblem(name string, existing []string) string {
	switch {
	case name == "":
		return ""
	case strings.ContainsFunc(name, func(r rune) bool { return r >= 'A' && r <= 'Z' }):
		return "Lowercase only."
	case !core.ValidMachineName(name):
		return "Letters, digits, - and _, starting and ending with a letter or digit (at most 63)."
	case slices.Contains(existing, name):
		return "There is already a machine called " + name + "."
	}
	return ""
}

type Architecture struct{ System, Label, Note string }

var Architectures = []Architecture{
	{"x86_64-linux", "x86_64", "Intel and AMD PCs, most servers and virtual machines"},
	{"aarch64-linux", "aarch64", "Raspberry Pi 4 and 5, ARM servers and boards"},
}

type Platform struct{ Platform, Label, Note string }

var Platforms = []Platform{
	{"hardware", "Physical machine", "A PC, laptop, server or board. NixOS needs its hardware configuration."},
	{"proxmox-vm", "Proxmox VM", "A virtual machine: QEMU guest drivers and the guest agent, plus its hardware configuration."},
	{"proxmox-lxc", "Proxmox LXC", "A NixOS container: light and fast, with no disks or boot loader to set up."},
}

type BootLoader struct{ Boot, Label, Note string }

var BootLoaders = []BootLoader{
	{"uefi", "UEFI", "systemd-boot, as the installer sets up a UEFI machine (boot.loader.systemd-boot)."},
	{"bios", "BIOS", "GRUB on a disk (boot.loader.grub.device). A Proxmox VM boots BIOS unless set to OVMF."},
}

type Disk struct{ Disk, Label, Note string }

var Disks = []Disk{
	{"ext4", "ext4", "One ext4 file system for everything: simple and robust."},
	{"btrfs", "Btrfs", "Subvolumes for /, /home and /nix, compressed with zstd."},
}

// DeviceProblem says what is wrong with the disk to install on ("" when fine).
func DeviceProblem(device string) string {
	if device == "" || core.ValidDevice(device) {
		return ""
	}
	return "A disk in /dev, such as /dev/sda, /dev/nvme0n1 or /dev/disk/by-id/…"
}

// Role is a preset a new machine starts from.
type Role struct {
	Role, Label, Note string
	Gets, Packages    []string
}

var Roles = []Role{
	{
		"server", "Server", "Runs unattended and is reached over SSH.",
		[]string{"SSH with keys only, no root login", "fail2ban", "Firewall on", "Weekly garbage collection and store optimisation"},
		core.PresetPackages("server"),
	},
	{
		"desktop", "Desktop", "A workstation or laptop with a graphical session.",
		[]string{"KDE Plasma 6 with SDDM", "PipeWire sound", "NetworkManager", "Bluetooth and printing", "zram swap", "Weekly garbage collection"},
		core.PresetPackages("desktop"),
	},
	{
		"minimal", "Minimal", "A bare system to build up yourself.",
		[]string{"Nothing switched on beyond NixOS defaults"},
		core.PresetPackages("minimal"),
	},
}

// PreviewFile is a file the server will write, for the review step.
type PreviewFile struct {
	core.MachineFile
	Note string
}

// PreviewFiles are the files the server writes for this spec, whose name and disk may still be missing.
func PreviewFiles(spec core.MachineSpec) (out []PreviewFile) {
	spec.Name, spec.Device = cmp.Or(spec.Name, "<name>"), cmp.Or(spec.Device, "/dev/<disk>")
	hardware := "What you pasted."
	switch {
	case spec.Disk != "":
		hardware = "A placeholder: nixos-anywhere writes the real one when it installs."
	case strings.TrimSpace(spec.Hardware) == "":
		hardware = "A placeholder until you paste the real one."
	}
	managed := "The " + spec.Role + " preset"
	if spec.Packages != nil {
		managed += ", with your packages"
	}
	if spec.User != nil {
		managed += " and " + spec.User.Name
	}
	notes := map[string]string{
		"default.nix":                "The hand-written part: yours to edit in Code.",
		"hardware-configuration.nix": hardware,
		"disk-config.nix":            "The " + spec.Disk + " layout disko makes when nixos-anywhere installs: it erases the disk.",
		"managed.json":               managed + ": what you change by clicking.",
	}
	files, _ := core.MachineFiles(spec) // it fails only on what JSON cannot hold, and a spec is strings and booleans
	for _, f := range files {
		out = append(out, PreviewFile{f, notes[Base(f.Path)]})
	}
	return out
}

// HardwareCheck lightly checks a pasted hardware-configuration.nix: errors block, warnings inform.
func HardwareCheck(text string) (problem, warning string) {
	t := strings.TrimSpace(text)
	switch {
	case t == "":
	case len(text) > 64<<10:
		return "This is larger than 64 KiB; paste only hardware-configuration.nix.", ""
	case !strings.Contains(t, "{") || !strings.Contains(t, "}"):
		return "This does not look like a Nix file. Paste the whole output of the command.", ""
	case !strings.Contains(t, "fileSystems") || !strings.Contains(t, `"/"`):
		return "", `No root file system (fileSystems."/") in it; the machine will not boot without one.`
	}
	return "", ""
}
