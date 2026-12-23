package logic

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func TestMachineNameProblem(t *testing.T) {
	eq(t, MachineNameProblem("", nil), "")
	eq(t, MachineNameProblem("nas", []string{"pi"}), "")
	eq(t, MachineNameProblem("nas-2", nil), "")
	for _, c := range [][2]string{{"NAS", "Lowercase"}, {"-nas", "starting and ending"}, {"nas_", "starting and ending"}, {"my nas", "Letters"}, {strings.Repeat("a", 64), "63"}, {"pi", "already"}} {
		eq(t, strings.Contains(MachineNameProblem(c[0], []string{"pi"}), c[1]), true)
	}
}

func TestHardwareCheck(t *testing.T) {
	check := func(text string) [2]bool {
		problem, warning := HardwareCheck(text)
		return [2]bool{problem != "", warning != ""}
	}
	eq(t, check(""), [2]bool{false, false})
	eq(t, check("hello"), [2]bool{true, false})
	eq(t, check("{ boot.initrd.availableKernelModules = [ ]; }"), [2]bool{false, true})
	eq(t, check(`{ fileSystems."/" = { device = "/dev/sda1"; fsType = "ext4"; }; }`), [2]bool{false, false})
}

// The preview must show what the server writes: compare with the server's templates and presets.

func serverSource(t *testing.T) string {
	b, err := os.ReadFile("../../core/machines.go")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func raw(t *testing.T, name string) string {
	m := regexp.MustCompile("const " + name + " = `([^`]*)`").FindStringSubmatch(serverSource(t))
	if m == nil {
		t.Fatalf("no %s in core", name)
	}
	return m[1]
}

func spec(name, system, role string) core.MachineSpec {
	return core.MachineSpec{Name: name, System: system, Role: role}
}

func paths(files []PreviewFile) (out []string) {
	for _, f := range files {
		out = append(out, f.Path)
	}
	return
}

func fill(t string, with ...string) string { return strings.NewReplacer(with...).Replace(t) }

func TestPreviewMatchesServer(t *testing.T) {
	files := PreviewFiles(spec("nas", "aarch64-linux", "server"))
	eq(t, paths(files), []string{"hosts/nas/default.nix", "hosts/nas/hardware-configuration.nix", "hosts/nas/managed.json"})
	eq(t, files[0].Content, fill(raw(t, "defaultNixTemplate"), "%[1]q", `"nas"`, "%[3]s", "", "%[4]s", raw(t, "bootUEFI")))
	eq(t, files[1].Content, fill(raw(t, "hardwarePlaceholder"), "%q", `"aarch64-linux"`))
	s := spec("nas", "x86_64-linux", "minimal")
	s.Hardware = "{ }"
	eq(t, PreviewFiles(s)[1].Content, "{ }")
}

func previewManaged(t *testing.T, packages []string, user *core.MachineUser) map[string]any {
	s := spec("nas", "x86_64-linux", "server")
	s.Packages, s.User = packages, user
	files := PreviewFiles(s)
	var out map[string]any
	if err := json.Unmarshal([]byte(files[len(files)-1].Content), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPreviewPackages(t *testing.T) {
	eq(t, previewManaged(t, []string{"tmux", "restic", "tmux"}, nil)["packages"], []any{"restic", "tmux"})
	eq(t, previewManaged(t, []string{}, nil)["packages"], []any{})
	eq(t, previewManaged(t, nil, nil)["packages"], []any{"btop", "git", "htop", "tmux"})
}

func TestPreviewFirstUser(t *testing.T) {
	const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl pablo@laptop"
	m := previewManaged(t, nil, &core.MachineUser{Name: "pablo", Keys: []string{key}, Wheel: true, Home: true})
	version := regexp.MustCompile(`const newStateVersion = "([^"]+)"`).FindStringSubmatch(serverSource(t))[1]
	eq(t, JSON(m["settings"].(map[string]any)["users"]), JSON(jsonObj{"users": jsonObj{"pablo": jsonObj{"isNormalUser": true, "extraGroups": []string{"wheel"}, "openssh": jsonObj{"authorizedKeys": jsonObj{"keys": []string{key}}}}}}))
	eq(t, JSON(m["settings"].(map[string]any)["home-manager"]), JSON(jsonObj{"users": jsonObj{"pablo": jsonObj{"home": jsonObj{"stateVersion": version}}}}))
	eq(t, JSON(m["home"]), JSON(jsonObj{"pablo": jsonObj{"packages": []string{}, "removedPackages": []string{}}}))
	eq(t, strings.Contains(JSON(m["settings"]), `"openssh":{"enable":true`), true)
	anna := previewManaged(t, nil, &core.MachineUser{Name: "anna"})
	settings := anna["settings"].(map[string]any)
	eq(t, JSON(settings["users"]), JSON(jsonObj{"users": jsonObj{"anna": jsonObj{"isNormalUser": true, "extraGroups": []string{}}}}))
	eq(t, anna["home"], nil)
	eq(t, settings["home-manager"], nil)
	// The preset is shared by every preview.
	eq(t, Roles[0].Settings["users"], nil)
}

func TestPreviewPlatforms(t *testing.T) {
	filled := func(name, boot string) string {
		return fill(raw(t, name), "%[1]q", `"ct"`, "%[2]q", `"x86_64-linux"`, "%[3]s", "", "%[4]s", boot)
	}
	on := func(platform string) []PreviewFile {
		s := spec("ct", "x86_64-linux", "server")
		s.Platform = platform
		return PreviewFiles(s)
	}
	lxc := on("proxmox-lxc")
	eq(t, paths(lxc), []string{"hosts/ct/default.nix", "hosts/ct/managed.json"})
	eq(t, lxc[0].Content, filled("proxmoxLXCTemplate", ""))
	eq(t, strings.Contains(lxc[0].Content, `networking.hostName = "ct";`), true)
	vm := on("proxmox-vm")
	eq(t, paths(vm), []string{"hosts/ct/default.nix", "hosts/ct/hardware-configuration.nix", "hosts/ct/managed.json"})
	eq(t, vm[0].Content, filled("proxmoxVMTemplate", raw(t, "bootUEFI")))
	eq(t, on("hardware")[0].Content, filled("defaultNixTemplate", raw(t, "bootUEFI")))
	for _, p := range Platforms {
		eq(t, strings.Contains(serverSource(t), `"`+p.Platform+`":`), true)
	}
}

func TestPreviewBootLoaders(t *testing.T) {
	def := func(boot string) string {
		return fill(raw(t, "defaultNixTemplate"), "%[1]q", `"pc"`, "%[3]s", "", "%[4]s", boot)
	}
	with := func(boot, device string) string {
		s := spec("pc", "x86_64-linux", "minimal")
		s.Boot, s.Device = boot, device
		return PreviewFiles(s)[0].Content
	}
	eq(t, with("uefi", ""), def(raw(t, "bootUEFI")))
	eq(t, with("bios", "/dev/sda"), def(fill(raw(t, "bootBIOS"), "%q", `"/dev/sda"`)))
	eq(t, strings.Contains(with("bios", ""), `boot.loader.grub.device = "/dev/<disk>";`), true)
	for _, b := range BootLoaders {
		eq(t, strings.Contains(serverSource(t), `"`+b.Boot+`"`), true)
	}
}

func TestPreviewDiskLayouts(t *testing.T) {
	layout := func(system, disk, platform string) []PreviewFile {
		s := spec("nas", system, "minimal")
		s.Platform, s.Disk, s.Device = platform, disk, "/dev/sda"
		return PreviewFiles(s)
	}
	x86 := layout("x86_64-linux", "ext4", "hardware")
	eq(t, paths(x86), []string{"hosts/nas/default.nix", "hosts/nas/hardware-configuration.nix", "hosts/nas/disk-config.nix", "hosts/nas/managed.json"})
	eq(t, x86[0].Content, fill(raw(t, "defaultNixTemplate"), "%[1]q", `"nas"`, "%[3]s", "\n    ./disk-config.nix", "%[4]s", ""))
	eq(t, x86[1].Content, fill(raw(t, "diskoHardwarePlaceholder"), "%q", `"x86_64-linux"`))
	disk := func(grub, bios, root string) string {
		if bios != "" {
			bios = raw(t, bios)
		}
		return fill(raw(t, "diskConfigTemplate"), "%[1]q", `"/dev/sda"`, "%[1]s", "/dev/sda", "%[2]s", raw(t, grub), "%[3]s", bios, "%[4]s", raw(t, root), "%%", "%")
	}
	eq(t, x86[2].Content, disk("grubBIOSAndUEFI", "biosBootPartition", "ext4Root"))
	eq(t, layout("x86_64-linux", "btrfs", "hardware")[2].Content, disk("grubBIOSAndUEFI", "biosBootPartition", "btrfsRoot"))
	eq(t, layout("aarch64-linux", "btrfs", "hardware")[2].Content, disk("grubUEFI", "", "btrfsRoot"))
	vm := layout("aarch64-linux", "ext4", "proxmox-vm")
	eq(t, vm[0].Content, fill(raw(t, "proxmoxVMTemplate"), "%[1]q", `"nas"`, "%[3]s", "\n    ./disk-config.nix", "%[4]s", ""))
	eq(t, vm[2].Content, disk("grubUEFI", "", "ext4Root"))
	for _, d := range Disks {
		eq(t, strings.Contains(serverSource(t), `"`+d.Disk+`": `), true)
	}
	eq(t, raw(t, "diskoInputSnippet"), DiskoInputSnippet)
}

func TestPreviewPresets(t *testing.T) {
	for _, r := range Roles {
		block := regexp.MustCompile(`"` + r.Role + `":\s*\{\s*"packages": \[\]string\{([^}]*)\}`).FindStringSubmatch(serverSource(t))
		if block == nil {
			t.Fatalf("no preset %s in core", r.Role)
		}
		var packages []string
		if err := json.Unmarshal([]byte("["+block[1]+"]"), &packages); err != nil {
			t.Fatal(err)
		}
		eq(t, packages, r.Packages)
	}
	ssh := previewManaged(t, nil, nil)["settings"].(map[string]any)["services"].(map[string]any)["openssh"].(map[string]any)
	eq(t, ssh["settings"], map[string]any{"PasswordAuthentication": false, "PermitRootLogin": "no"})
}

func TestDeviceProblem(t *testing.T) {
	for _, ok := range []string{"", "/dev/sda", "/dev/nvme0n1", "/dev/vda", "/dev/disk/by-id/nvme-Samsung_SSD_980_1TB_S6", "/dev/disk/by-path/pci-0000:00:1f.2-ata-1"} {
		eq(t, DeviceProblem(ok), "")
	}
	for _, bad := range []string{"sda", "/dev/", "/dev/../etc/passwd", `/dev/sda"; x = "`, "/dev/${x}", "/dev/sd a"} {
		eq(t, DeviceProblem(bad) != "", true)
	}
}

func TestHasDiskoInput(t *testing.T) {
	eq(t, HasDiskoInput(`{ inputs.disko.url = "github:nix-community/disko"; }`), true)
	eq(t, HasDiskoInput("{\n  inputs = {\n    disko = {\n      url = \"x\";\n    };\n  };\n}"), true)
	eq(t, HasDiskoInput("{\n  # Add more inputs here (disko, nixos-hardware, ...)\n}"), false)
	eq(t, HasDiskoInput("# disko = later\n{ }"), false)
	eq(t, HasDiskoInput(`{ inputs.mydisko.url = "x"; }`), false)
}
