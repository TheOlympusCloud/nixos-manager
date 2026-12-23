package logic

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// The new-machine wizard: names, role presets and a preview of the files it writes.

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?$`)

// MachineNameProblem says what is wrong with a new machine name ("" when fine). It becomes networking.hostName, so it must be a valid host name.
func MachineNameProblem(name string, existing []string) string {
	switch {
	case name == "":
		return ""
	case strings.ContainsFunc(name, func(r rune) bool { return r >= 'A' && r <= 'Z' }):
		return "Lowercase only."
	case !hostLabel.MatchString(name):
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

var diskPath = regexp.MustCompile(`^/dev/[A-Za-z0-9][A-Za-z0-9._:+/-]*$`)

// DeviceProblem says what is wrong with the disk to install on ("" when fine); the server checks the same.
func DeviceProblem(device string) string {
	if device == "" || diskPath.MatchString(device) && !strings.Contains(device, "..") && len(device) <= 200 {
		return ""
	}
	return "A disk in /dev, such as /dev/sda, /dev/nvme0n1 or /dev/disk/by-id/…"
}

// shortcut: verbatim copies of the templates in internal/core/machines.go (a test compares them);
// export them from core if they start to differ.
const defaultNixTemplate = `{ ... }:
{
  imports = [
    ./hardware-configuration.nix%[3]s
  ];
%[4]s
  networking.hostName = %[1]q;

  # The NixOS release this machine was first installed with. Keep it as it is when upgrading.
  system.stateVersion = "26.05";
}
`

const proxmoxLXCTemplate = `{ modulesPath, ... }:
{
  # A NixOS container on Proxmox (unprivileged, nesting on): no disks or
  # boot loader to configure, and Proxmox sets up the network.
  imports = [ (modulesPath + "/virtualisation/proxmox-lxc.nix") ];

  nixpkgs.hostPlatform = %[2]q;

  # comin finds this machine's configuration by its host name,
  # so NixOS sets it instead of Proxmox.
  proxmoxLXC.manageHostName = true;
  networking.hostName = %[1]q;

  # The NixOS release this machine was first installed with. Keep it as it is when upgrading.
  system.stateVersion = "26.05";
}
`

const proxmoxVMTemplate = `{ modulesPath, ... }:
{
  imports = [
    ./hardware-configuration.nix%[3]s
    (modulesPath + "/profiles/qemu-guest.nix")
  ];
%[4]s
  # Lets Proxmox show the VM's address and shut it down cleanly
  # (turn on "QEMU Guest Agent" in the VM's Options).
  services.qemuGuest.enable = true;

  networking.hostName = %[1]q;

  # The NixOS release this machine was first installed with. Keep it as it is when upgrading.
  system.stateVersion = "26.05";
}
`

const hardwarePlaceholder = `# Placeholder: replace with the output of nixos-generate-config --show-hardware-config
# on the machine itself.
{ lib, ... }:
{
  nixpkgs.hostPlatform = lib.mkDefault %q;
  fileSystems."/" = {
    device = "/dev/disk/by-label/nixos";
    fsType = "ext4";
  };
}
`

const bootUEFI = `
  # systemd-boot on UEFI, as the NixOS installer sets it up.
  boot.loader.systemd-boot.enable = true;
  boot.loader.efi.canTouchEfiVariables = true;
`

const bootBIOS = `
  # GRUB on BIOS, installed on this disk.
  boot.loader.grub.device = %q;
`

const diskoHardwarePlaceholder = `# Placeholder: nixos-anywhere writes the real one when it installs this machine
# (--generate-hardware-config). disk-config.nix sets the disks and the boot loader.
{ lib, ... }:
{
  nixpkgs.hostPlatform = lib.mkDefault %q;
}
`

const diskConfigTemplate = `# The disks: disko partitions and formats them when nixos-anywhere installs this
# machine, erasing everything on %[1]s, and mounts them from then on. A change
# here does not repartition an installed machine.
{ inputs, ... }:
{
  imports = [ inputs.disko.nixosModules.disko ];
%[2]s
  disko.devices.disk.main = {
    type = "disk";
    device = %[1]q;
    content = {
      type = "gpt";
      partitions = {%[3]s
        ESP = {
          size = "1G";
          type = "EF00";
          content = {
            type = "filesystem";
            format = "vfat";
            mountpoint = "/boot";
            mountOptions = [ "umask=0077" ];
          };
        };
        root = {
          size = "100%%";
          content = {%[4]s
          };
        };
      };
    };
  };
}
`

const grubBIOSAndUEFI = `
  # GRUB boots BIOS and UEFI machines alike: disko installs it on the disk with
  # the BIOS boot partition, and UEFI firmware finds it at the removable-media path.
  boot.loader.grub = {
    efiSupport = true;
    efiInstallAsRemovable = true;
  };
`

const grubUEFI = `
  # GRUB on UEFI, found at the removable-media path.
  boot.loader.grub = {
    device = "nodev";
    efiSupport = true;
    efiInstallAsRemovable = true;
  };
`

const biosBootPartition = `
        boot = {
          size = "1M";
          type = "EF02";
        };`

const ext4Root = `
            type = "filesystem";
            format = "ext4";
            mountpoint = "/";`

const btrfsRoot = `
            type = "btrfs";
            extraArgs = [ "-f" ];
            subvolumes = {
              "/root" = {
                mountpoint = "/";
                mountOptions = [
                  "compress=zstd"
                  "noatime"
                ];
              };
              "/home" = {
                mountpoint = "/home";
                mountOptions = [
                  "compress=zstd"
                  "noatime"
                ];
              };
              "/nix" = {
                mountpoint = "/nix";
                mountOptions = [
                  "compress=zstd"
                  "noatime"
                ];
              };
            };`

var defaultNixTemplates = map[string]string{"hardware": defaultNixTemplate, "proxmox-lxc": proxmoxLXCTemplate, "proxmox-vm": proxmoxVMTemplate}

var diskLayouts = map[string]string{"ext4": ext4Root, "btrfs": btrfsRoot}

func diskConfig(spec core.MachineSpec, disk string) string {
	device := cmp.Or(spec.Device, "/dev/<disk>")
	grub, bios := grubBIOSAndUEFI, biosBootPartition
	if spec.System != "x86_64-linux" {
		grub, bios = grubUEFI, "" // GRUB's BIOS target is x86 only
	}
	return fmt.Sprintf(diskConfigTemplate, device, grub, bios, diskLayouts[disk])
}

// DiskoInputSnippet is the lines flake.nix needs in its inputs for disk-config.nix.
const DiskoInputSnippet = `disko = {
  url = "github:nix-community/disko";
  inputs.nixpkgs.follows = "nixpkgs";
};`

var (
	diskoInput = regexp.MustCompile(`(^|[\s.{;])disko(\.url)?\s*=`)
	nixComment = regexp.MustCompile(`#[^\n]*`)
)

// HasDiskoInput says whether flake.nix declares an input named disko, outside comments (as the server tells).
func HasDiskoInput(flake string) bool {
	return diskoInput.MatchString(nixComment.ReplaceAllString(flake, ""))
}

// Role is a preset a new machine starts from.
type Role struct {
	Role, Label, Note string
	Gets, Packages    []string
	Settings          map[string]any
}

type jsonObj = map[string]any

var enabled = jsonObj{"enable": true}

var weeklyGC = jsonObj{"gc": jsonObj{"automatic": true, "dates": "weekly", "options": "--delete-older-than 14d"}, "optimise": jsonObj{"automatic": true}}

// shortcut: these mirror the presets in internal/core/machines.go; update both together.
var Roles = []Role{
	{
		Role: "server", Label: "Server", Note: "Runs unattended and is reached over SSH.",
		Gets:     []string{"SSH with keys only, no root login", "fail2ban", "Firewall on", "Weekly garbage collection and store optimisation"},
		Packages: []string{"btop", "git", "htop", "tmux"},
		Settings: jsonObj{
			"services":   jsonObj{"openssh": jsonObj{"enable": true, "settings": jsonObj{"PasswordAuthentication": false, "PermitRootLogin": "no"}}, "fail2ban": enabled},
			"networking": jsonObj{"firewall": enabled},
			"nix":        weeklyGC,
		},
	},
	{
		Role: "desktop", Label: "Desktop", Note: "A workstation or laptop with a graphical session.",
		Gets:     []string{"KDE Plasma 6 with SDDM", "PipeWire sound", "NetworkManager", "Bluetooth and printing", "zram swap", "Weekly garbage collection"},
		Packages: []string{"firefox", "git", "htop", "vlc"},
		Settings: jsonObj{
			"services": jsonObj{
				"desktopManager": jsonObj{"plasma6": enabled},
				"displayManager": jsonObj{"sddm": enabled},
				"pipewire":       jsonObj{"enable": true, "pulse": enabled},
				"printing":       enabled,
			},
			"networking": jsonObj{"networkmanager": enabled},
			"hardware":   jsonObj{"bluetooth": enabled},
			"zramSwap":   enabled,
			"nix":        weeklyGC,
		},
	},
	{
		Role: "minimal", Label: "Minimal", Note: "A bare system to build up yourself.",
		Gets:     []string{"Nothing switched on beyond NixOS defaults"},
		Packages: []string{"git", "htop"},
		Settings: jsonObj{},
	},
}

// PreviewFile is a file the server will write, for the review step.
type PreviewFile struct{ Path, Content, Note string }

// PreviewFiles are the files the server writes for this spec.
func PreviewFiles(spec core.MachineSpec) []PreviewFile {
	dir := "hosts/" + cmp.Or(spec.Name, "<name>")
	preset := Roles[2]
	if i := slices.IndexFunc(Roles, func(r Role) bool { return r.Role == spec.Role }); i >= 0 {
		preset = Roles[i]
	}
	platform := cmp.Or(spec.Platform, "hardware")
	lxc := platform == "proxmox-lxc"
	disk := spec.Disk
	if lxc {
		disk = ""
	}
	// The server's default for a machine installed by hand is UEFI.
	boot := ""
	switch {
	case lxc || disk != "":
	case spec.Boot == "bios":
		boot = fmt.Sprintf(bootBIOS, cmp.Or(spec.Device, "/dev/<disk>"))
	default:
		boot = bootUEFI
	}
	diskImport, hardware, hardwareNote := "", spec.Hardware, "What you pasted."
	switch {
	case disk != "":
		diskImport = "\n    ./disk-config.nix"
		hardware = fmt.Sprintf(diskoHardwarePlaceholder, spec.System)
		hardwareNote = "A placeholder: nixos-anywhere writes the real one when it installs."
	case strings.TrimSpace(spec.Hardware) == "":
		hardware = fmt.Sprintf(hardwarePlaceholder, spec.System)
		hardwareNote = "A placeholder until you paste the real one."
	}
	files := []PreviewFile{{dir + "/default.nix", fmt.Sprintf(defaultNixTemplates[platform], spec.Name, spec.System, diskImport, boot), "The hand-written part: yours to edit in Code."}}
	if !lxc {
		files = append(files, PreviewFile{dir + "/hardware-configuration.nix", hardware, hardwareNote})
	}
	if disk != "" {
		files = append(files, PreviewFile{dir + "/disk-config.nix", diskConfig(spec, disk), "The " + disk + " layout disko makes when nixos-anywhere installs: it erases the disk."})
	}
	note := "The " + strings.ToLower(preset.Label) + " preset"
	if spec.Packages != nil {
		note += ", with your packages"
	}
	if spec.User != nil {
		note += " and " + spec.User.Name
	}
	return append(files, PreviewFile{dir + "/managed.json", managedPreview(spec, preset), note + ": what you change by clicking."})
}

// shortcut: mirrors newStateVersion in internal/core/machines.go (a test compares them).
const newStateVersion = "26.05"

// managedPreview is managed.json as CreateMachine writes it: the preset, the packages chosen and the
// first user (as Users → Add user and the Home tab would).
func managedPreview(spec core.MachineSpec, preset Role) string {
	packages := preset.Packages
	if spec.Packages != nil {
		packages = append([]string{}, slices.Compact(slices.Sorted(slices.Values(spec.Packages)))...)
	}
	doc := jsonObj{"packages": packages, "settings": preset.Settings}
	if u := spec.User; u != nil {
		groups := []string{}
		if u.Wheel {
			groups = []string{"wheel"}
		}
		user := jsonObj{"isNormalUser": true, "extraGroups": groups}
		if len(u.Keys) > 0 {
			user["openssh"] = jsonObj{"authorizedKeys": jsonObj{"keys": u.Keys}}
		}
		settings := maps.Clone(preset.Settings)
		settings["users"] = jsonObj{"users": jsonObj{u.Name: user}}
		if u.Home {
			settings["home-manager"] = jsonObj{"users": jsonObj{u.Name: jsonObj{"home": jsonObj{"stateVersion": newStateVersion}}}}
			doc["home"] = jsonObj{u.Name: jsonObj{"packages": []string{}, "removedPackages": []string{}}}
		}
		doc["settings"] = settings
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(doc) // strings, booleans, lists and objects always encode
	return b.String()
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
