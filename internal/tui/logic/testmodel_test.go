package logic

import "github.com/TheOlympusCloud/nixos-manager/internal/core"

// A small fleet used by the tests only.

func testHost(name string, over ...func(*core.Host)) core.Host {
	managed := "hosts/" + name + "/managed.json"
	h := core.Host{
		Name: name, HostName: name, System: "x86_64-linux", Release: "26.05", StateVersion: "26.05",
		ManagedFile: &managed,
		Ports:       core.Ports{Firewall: true},
		Files:       []string{"flake.nix", "hosts/" + name + "/default.nix"},
	}
	for _, f := range over {
		f(&h)
	}
	return h
}

func testModel() *core.Model {
	const common = "modules/common.nix"
	pkg := func(name, version, file string) core.Package {
		return core.Package{Name: name, Version: version, Files: []string{file}}
	}
	feature := func(group, name, file, description string) core.Feature {
		return core.Feature{Group: group, Name: name, Files: []string{file}, Description: description}
	}
	return &core.Model{
		Tree: "t",
		Hosts: []core.Host{
			testHost("a", func(h *core.Host) {
				h.Files = []string{"flake.nix", "hosts/a/default.nix", common, "hosts/a/managed.json"}
				h.Packages = []core.Package{pkg("git", "2.51.0", common), pkg("htop", "3.4.1", common), pkg("vlc", "3.0.21", "hosts/a/default.nix"), pkg("vscode", "1.105.1", "hosts/a/managed.json"), pkg("nano", "8.6", "nixos")}
				h.Features = []core.Feature{feature("services", "openssh", common, "ssh"), feature("programs", "steam", "hosts/a/managed.json", "steam")}
				h.Users = []core.User{{Name: "pablo", Description: "Pablo", Groups: []string{"wheel"}, Home: &core.HomeInfo{Packages: []string{"bat"}, Programs: []string{"git"}}}}
				h.Ports = core.Ports{TCP: []int{22}, UDP: []int{41641}, Firewall: true}
			}),
			testHost("b", func(h *core.Host) {
				h.ManagedFile = nil
				h.Files = []string{"flake.nix", "hosts/b/default.nix", common}
				h.Packages = []core.Package{pkg("git", "2.51.0", common), pkg("nano", "8.6", "nixos")}
				h.Features = []core.Feature{feature("services", "openssh", common, "ssh"), feature("services", "home-assistant", "hosts/b/default.nix", "ha")}
				h.Users = []core.User{{Name: "pablo", Description: "Pablo", Groups: []string{"wheel", "gpio"}}}
				h.Ports = core.Ports{TCP: []int{22, 8123}, Firewall: true}
			}),
			testHost("broken", func(h *core.Host) {
				h.Error = "error: infinite recursion encountered\n  at /nix/store/x-source/hosts/broken/default.nix:12:3"
				h.Files, h.HostName = nil, ""
			}),
		},
		Homes: []core.Home{{Name: "pablo@laptop", Packages: []string{"neovim"}, Programs: []string{"git"}}},
		Inputs: []core.Input{
			{Name: "nixpkgs", Type: "github", URL: "github:NixOS/nixpkgs/nixos-26.05", Rev: "9e1f0a2b3c4d", LastModified: 1763400000},
			{Name: "comin", Type: "github", URL: "github:nlewo/comin", Rev: "c84768279d6c", LastModified: 1762300000},
		},
	}
}
