package logic

import (
	"encoding/json"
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

// The preview is what the server makes of the spec (core.MachineFiles), which its own tests cover.

func spec(name, system, role string) core.MachineSpec {
	return core.MachineSpec{Name: name, System: system, Role: role}
}

func paths(files []PreviewFile) (out []string) {
	for _, f := range files {
		out = append(out, f.Path)
	}
	return
}

func notes(files []PreviewFile) (out []string) {
	for _, f := range files {
		out = append(out, f.Note)
	}
	return
}

func TestPreviewFiles(t *testing.T) {
	const byHand = "The hand-written part: yours to edit in Code."
	s := spec("nas", "aarch64-linux", "server")
	files := PreviewFiles(s)
	eq(t, paths(files), []string{"hosts/nas/default.nix", "hosts/nas/hardware-configuration.nix", "hosts/nas/managed.json"})
	eq(t, notes(files), []string{byHand, "A placeholder until you paste the real one.", "The server preset: what you change by clicking."})
	eq(t, strings.Contains(files[0].Content, `networking.hostName = "nas";`), true)

	s.Hardware, s.Packages, s.User = "{ }", []string{"git"}, &core.MachineUser{Name: "anna"}
	files = PreviewFiles(s)
	eq(t, files[1].Content, "{ }")
	eq(t, notes(files), []string{byHand, "What you pasted.", "The server preset, with your packages and anna: what you change by clicking."})

	s = spec("nas", "x86_64-linux", "minimal")
	s.Disk, s.Device = "btrfs", "/dev/sda"
	files = PreviewFiles(s)
	eq(t, paths(files), []string{"hosts/nas/default.nix", "hosts/nas/hardware-configuration.nix", "hosts/nas/disk-config.nix", "hosts/nas/managed.json"})
	eq(t, files[1].Note, "A placeholder: nixos-anywhere writes the real one when it installs.")
	eq(t, files[2].Note, "The btrfs layout disko makes when nixos-anywhere installs: it erases the disk.")
	eq(t, strings.Contains(files[2].Content, `device = "/dev/sda";`), true)
}

// What is not filled in yet shows as such.
func TestPreviewOfAnUnfinishedSpec(t *testing.T) {
	s := spec("", "x86_64-linux", "minimal")
	s.Boot = "bios"
	files := PreviewFiles(s)
	eq(t, files[0].Path, "hosts/<name>/default.nix")
	eq(t, strings.Contains(files[0].Content, `boot.loader.grub.device = "/dev/<disk>";`), true)
}

// The wizard offers what the server knows.
func TestChoices(t *testing.T) {
	for _, a := range Architectures {
		for _, r := range Roles {
			for _, p := range Platforms {
				s := spec("nas", a.System, r.Role)
				s.Platform = p.Platform
				eq(t, strings.Contains(PreviewFiles(s)[0].Content, `networking.hostName = "nas";`), true)
			}
		}
	}
	for _, r := range Roles {
		eq(t, JSON(previewManaged(t, r.Role, nil, nil)["packages"]), JSON(r.Packages))
	}
	for _, d := range Disks {
		s := spec("nas", "x86_64-linux", "minimal")
		s.Disk = d.Disk
		eq(t, strings.Contains(PreviewFiles(s)[2].Content, `mountpoint = "/";`), true)
	}
}

func previewManaged(t *testing.T, role string, packages []string, user *core.MachineUser) map[string]any {
	s := spec("nas", "x86_64-linux", role)
	s.Packages, s.User = packages, user
	files := PreviewFiles(s)
	var out map[string]any
	if err := json.Unmarshal([]byte(files[len(files)-1].Content), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPreviewPackages(t *testing.T) {
	eq(t, previewManaged(t, "server", []string{"tmux", "restic", "tmux"}, nil)["packages"], []any{"restic", "tmux"})
	eq(t, previewManaged(t, "server", []string{}, nil)["packages"], []any{})
	eq(t, previewManaged(t, "server", nil, nil)["packages"], []any{"btop", "git", "htop", "tmux"})
}

func TestPreviewFirstUser(t *testing.T) {
	const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl pablo@laptop"
	m := previewManaged(t, "server", nil, &core.MachineUser{Name: "pablo", Keys: []string{key}, Wheel: true, Home: true})
	eq(t, JSON(m["settings"].(map[string]any)["users"]), JSON(map[string]any{"users": map[string]any{"pablo": map[string]any{"isNormalUser": true, "extraGroups": []string{"wheel"}, "openssh": map[string]any{"authorizedKeys": map[string]any{"keys": []string{key}}}}}}))
	eq(t, JSON(m["settings"].(map[string]any)["home-manager"]), JSON(map[string]any{"users": map[string]any{"pablo": map[string]any{"home": map[string]any{"stateVersion": "26.05"}}}}))
	eq(t, JSON(m["home"]), JSON(map[string]any{"pablo": map[string]any{"packages": []string{}, "removedPackages": []string{}}}))
	eq(t, strings.Contains(JSON(m["settings"]), `"openssh":{"enable":true`), true)
	anna := previewManaged(t, "server", nil, &core.MachineUser{Name: "anna"})
	settings := anna["settings"].(map[string]any)
	eq(t, JSON(settings["users"]), JSON(map[string]any{"users": map[string]any{"anna": map[string]any{"isNormalUser": true, "extraGroups": []string{}}}}))
	eq(t, anna["home"], nil)
	eq(t, settings["home-manager"], nil)
	// The preset is shared by every preview.
	eq(t, previewManaged(t, "server", nil, nil)["settings"].(map[string]any)["users"], nil)
}

func TestDeviceProblem(t *testing.T) {
	for _, ok := range []string{"", "/dev/sda", "/dev/nvme0n1", "/dev/vda", "/dev/disk/by-id/nvme-Samsung_SSD_980_1TB_S6", "/dev/disk/by-path/pci-0000:00:1f.2-ata-1"} {
		eq(t, DeviceProblem(ok), "")
	}
	for _, bad := range []string{"sda", "/dev/", "/dev/../etc/passwd", `/dev/sda"; x = "`, "/dev/${x}", "/dev/sd a"} {
		eq(t, DeviceProblem(bad) != "", true)
	}
}
