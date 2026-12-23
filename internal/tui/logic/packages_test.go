package logic

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

const mf = "hosts/pc/managed.json"

func ptr[T any](v T) *T { return &v }

// pkgHost is a machine with a managed.json and nothing on it, changed by over.
func pkgHost(name string, over func(h *core.Host)) core.Host {
	h := core.Host{Name: name, HostName: name, System: "x86_64-linux", Release: "26.05", StateVersion: "26.05", ManagedFile: ptr("hosts/" + name + "/managed.json")}
	if over != nil {
		over(&h)
	}
	return h
}

func versioned(name string, v int) core.Host {
	return pkgHost(name, func(h *core.Host) { h.ManagedVersion = v })
}

func pkg(name, version string, files ...string) core.Package {
	return core.Package{Name: name, Version: version, Files: files}
}

func homeUser(name string, packages ...string) core.User {
	return core.User{Name: name, Home: &core.HomeInfo{Packages: packages}}
}

func byName(rows []PackageRow) map[string]PackageRow {
	out := map[string]PackageRow{}
	for _, r := range rows {
		out[r.Name] = r
	}
	return out
}

func brief(rows []PackageRow) []string {
	var out []string
	for _, r := range rows {
		s := r.Name + " " + r.Attr + r.SharedAttr
		if r.Pending {
			s += " pending"
		}
		if r.Removed {
			s += " removed"
		}
		out = append(out, s)
	}
	return out
}

func rowPC() core.Host {
	return pkgHost("pc", func(h *core.Host) {
		h.ManagedPackages = map[string]string{"nodejs_22": "nodejs", "htop": "htop"}
		h.CorePackages = []string{"bash"}
		h.Packages = []core.Package{pkg("bash", "5.3", "nixos"), pkg("nodejs", "22.1", mf), pkg("htop", "3.4.1", "modules/common.nix"), pkg("rsync", "3.4", "nixos")}
		h.RemovedPackages = []core.Package{pkg("perl", "5.40", "nixos")}
	})
}

func TestSystemRowsMarks(t *testing.T) {
	m := &core.ManagedView{Packages: []string{"nodejs_22", "ripgrep"}, RemovedPackages: []string{"perl", "rsync", "gone"},
		PackageOverrides: map[string]core.PackageOverride{"htop": {Override: map[string]any{"withVimKeys": true}}}}
	rows := SystemRows(rowPC(), m, []string{"hosts/pc/packages/bash.nix", "hosts/pc/packages/x/y.nix"}, nil)
	by := byName(rows)
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	eq(t, names, []string{"bash", "gone", "htop", "nodejs", "perl", "ripgrep", "rsync"})
	eq(t, []any{by["nodejs"].Attr, by["nodejs"].Removed}, []any{"nodejs_22", false})
	eq(t, []string{by["htop"].Attr, by["htop"].Overridden}, []string{"", "htop"})
	eq(t, []any{by["bash"].Core, by["bash"].Overridden}, []any{true, "bash"})
	eq(t, by["perl"].Removed, true)
	eq(t, by["rsync"].Removed, true) // removed here, not evaluated yet
	eq(t, []any{by["ripgrep"].Pending, by["ripgrep"].Attr}, []any{true, "ripgrep"})
	eq(t, []any{by["gone"].Removed, by["gone"].Files}, []any{true, []string{}})
}

func TestSystemRowsKeepsReplacement(t *testing.T) {
	// nodejs_20 from a hand-written file replaced by nodejs_24: removedPackages has nodejs, and nodejs stays.
	node := pkgHost("pc", func(h *core.Host) {
		h.ManagedPackages = map[string]string{"nodejs_24": "nodejs"}
		h.Packages = []core.Package{pkg("nodejs", "24.1", mf)}
	})
	rows := SystemRows(node, &core.ManagedView{Packages: []string{"nodejs_24"}, RemovedPackages: []string{"nodejs"}}, nil, nil)
	eq(t, brief(rows), []string{"nodejs nodejs_24"})
	eq(t, rows[0].Version, "24.1")
	home := pkgHost("pc", func(h *core.Host) {
		h.ManagedPackages = map[string]string{"lua5_4": "lua"}
		h.Users = []core.User{homeUser("pablo", "lua")}
	})
	m := &core.ManagedView{Home: map[string]core.HomeManaged{"pablo": {Packages: []string{"lua5_4"}, RemovedPackages: []string{"lua"}}}}
	eq(t, brief(HomeRows(home, "pablo", m, nil)), []string{"lua lua5_4"})
}

func TestOverriddenAttrs(t *testing.T) {
	m := &core.ManagedView{PackageOverrides: map[string]core.PackageOverride{"b": {}}}
	eq(t, OverriddenAttrs(rowPC(), m, []string{"hosts/pc/packages/a.nix", "hosts/pc/packages/a.txt", "hosts/other/packages/c.nix"}), []string{"a", "b"})
	eq(t, PackageFile(rowPC(), "python3Packages.requests"), "hosts/pc/packages/python3Packages.requests.nix")
}

func sharedSetup() (core.Host, *core.ManagedView, *core.ManagedView) {
	pc := pkgHost("pc", func(h *core.Host) {
		h.ManagedVersion = 3
		h.ManagedPackages = map[string]string{"nodejs_22": "nodejs", "jq": "jq", "hello": "hello", "ripgrep": "ripgrep", "fd": "fd"}
		h.Packages = []core.Package{pkg("jq", "1.8", SharedFile), pkg("nodejs", "22.1", mf), pkg("htop", "3.4.1", "modules/common.nix"), pkg("bash", "5.3", "nixos")}
		h.RemovedPackages = []core.Package{pkg("hello", "2.12", SharedFile), pkg("perl", "5.40", "nixos")}
		h.Users = []core.User{homeUser("pablo", "cowsay", "git"), homeUser("anna", "git")}
	})
	m := &core.ManagedView{
		Packages:         []string{"nodejs_22"},
		RemovedPackages:  []string{"hello", "fd"},
		PackageOverrides: map[string]core.PackageOverride{"bash": {OverrideAttrs: map[string]any{"a": 1}}},
		Home:             map[string]core.HomeManaged{"pablo": {RemovedPackages: []string{"git"}}},
	}
	s := &core.ManagedView{
		Packages:         []string{"jq", "hello", "ripgrep", "fd"},
		RemovedPackages:  []string{"perl", "nodejs", "gone"},
		PackageOverrides: map[string]core.PackageOverride{"htop": {Version: "3.5"}, "bash": {Version: "5.4"}},
		Home:             map[string]core.HomeManaged{"pablo": {Packages: []string{"cowsay"}}, "anna": {Packages: []string{"cowsay"}}},
	}
	return pc, m, s
}

func TestSystemRowsShared(t *testing.T) {
	pc, m, s := sharedSetup()
	by := byName(SystemRows(pc, m, nil, s))
	eq(t, slices.Sorted(maps.Keys(by)), []string{"bash", "fd", "gone", "hello", "htop", "jq", "nodejs", "perl", "ripgrep"})
	eq(t, []any{by["jq"].SharedAttr, by["jq"].Attr, by["jq"].Removed}, []any{"jq", "", false})
	eq(t, []any{by["hello"].SharedAttr, by["hello"].Removed, by["hello"].RemovedShared}, []any{"hello", true, false}) // the machine takes it out
	eq(t, []bool{by["perl"].Removed, by["perl"].RemovedShared}, []bool{true, true})
	eq(t, []any{by["nodejs"].Attr, by["nodejs"].Removed}, []any{"nodejs_22", false}) // added here: a shared removal leaves it
	eq(t, []any{by["ripgrep"].Pending, by["ripgrep"].SharedAttr, by["ripgrep"].Files}, []any{true, "ripgrep", []string{SharedFile}})
	eq(t, []bool{by["fd"].Removed, by["fd"].RemovedShared, by["fd"].Pending}, []bool{true, false, false}) // shared, but removed here: not pending
	eq(t, []bool{by["gone"].Removed, by["gone"].RemovedShared}, []bool{true, true})
	eq(t, []string{by["htop"].Overridden, by["htop"].SharedOverride}, []string{"htop", "htop"})
	eq(t, []string{by["bash"].Overridden, by["bash"].SharedOverride}, []string{"bash", ""}) // its own change wins whole
}

func TestSystemRowsWithoutShared(t *testing.T) {
	pc, m, _ := sharedSetup()
	by := byName(SystemRows(pc, m, nil, nil))
	eq(t, []any{by["jq"].SharedAttr, by["jq"].Removed}, []any{"", false})
	_, ripgrep := by["ripgrep"]
	_, gone := by["gone"]
	eq(t, ripgrep || gone, false)
}

func TestHomeRowsShared(t *testing.T) {
	pc, m, s := sharedSetup()
	eq(t, brief(HomeRows(pc, "pablo", m, s)), []string{"cowsay cowsay", "git  removed"})
	eq(t, brief(HomeRows(pc, "anna", m, s)), []string{"git "})
}

func TestHomeRows(t *testing.T) {
	pc := pkgHost("pc", func(h *core.Host) {
		h.ManagedPackages = map[string]string{"ripgrep": "ripgrep"}
		h.Users = []core.User{homeUser("pablo", "git", "htop", "ripgrep")}
	})
	m := &core.ManagedView{Home: map[string]core.HomeManaged{"pablo": {Packages: []string{"ripgrep", "fd"}, RemovedPackages: []string{"htop", "nano"}}}}
	eq(t, brief(HomeRows(pc, "pablo", m, nil)), []string{"fd fd pending", "git ", "htop  removed", "nano  removed", "ripgrep ripgrep"})
	eq(t, HomeStateVersion(pc), "26.05")
}

func TestArgsRoundTrip(t *testing.T) {
	args := map[string]any{"withVimKeys": true, "jobs": num("4"), "name": "x", "flags": []any{"-a"}}
	got, problem := ParseArgs(FormatArgs(args))
	eq(t, problem, "")
	eq(t, got, args)
	got, _ = ParseArgs("# comment\n\n  doCheck = false;  ")
	eq(t, got, map[string]any{"doCheck": false})
}

func TestParseArgsProblems(t *testing.T) {
	_, problem := ParseArgs("doCheck false")
	eq(t, problem, "Line 1: write name = value.")
	_, problem = ParseArgs("a = 1\nb = yes")
	eq(t, strings.HasPrefix(problem, "Line 2: yes is not a JSON value"), true)
}

func TestOverrideSummaryAndClean(t *testing.T) {
	o := core.PackageOverride{Override: map[string]any{"a": 1}, Version: "2", Patches: []core.PackagePatch{{File: "a"}, {URL: "u"}}}
	eq(t, OverrideSummary(&o, true), "1 argument · version 2 · 2 patches · Nix file")
	eq(t, CleanOverride(core.PackageOverride{Override: map[string]any{}, Version: " ", Src: &core.PackageSource{}, Patches: []core.PackagePatch{{URL: " "}}}), (*core.PackageOverride)(nil))
	eq(t, CleanOverride(core.PackageOverride{Src: &core.PackageSource{GitHub: " a/b ", Rev: " v1 "}, Patches: []core.PackagePatch{{File: "p.patch", Hash: "x"}, {URL: "https://x"}}}),
		&core.PackageOverride{Src: &core.PackageSource{GitHub: "a/b", Rev: "v1"}, Patches: []core.PackagePatch{{File: "p.patch"}, {URL: "https://x"}}})
}

func TestOverrideFrom(t *testing.T) {
	eq(t, OverrideSummary(&core.PackageOverride{From: "nixpkgs-unstable", Patches: []core.PackagePatch{{URL: "u"}}}, false), "from nixpkgs-unstable · 1 patch")
	eq(t, JSON(CleanOverride(core.PackageOverride{Version: "2", From: " nixpkgs-unstable "})), `{"from":"nixpkgs-unstable","version":"2"}`)
	eq(t, CleanOverride(core.PackageOverride{From: " "}), (*core.PackageOverride)(nil))
}

func TestOtherNixpkgs(t *testing.T) {
	eq(t, OtherNixpkgs([]core.Input{
		{Name: "nixpkgs", URL: "github:NixOS/nixpkgs/nixos-26.05"},
		{Name: "nixpkgs-unstable", URL: "github:nixos/nixpkgs/nixos-unstable"},
		{Name: "home-manager", URL: "github:nix-community/home-manager/release-26.05"},
		{Name: "fork", URL: "github:pablo/nixpkgs"},
		{Name: "nixpkgs-wayland", URL: "github:nix-community/nixpkgs-wayland"},
	}), []string{"nixpkgs-unstable", "fork"})
}

func TestNixpkgsInputLine(t *testing.T) {
	eq(t, NixpkgsInputLine("nixpkgs-unstable", "nixos-unstable"), `nixpkgs-unstable.url = "github:NixOS/nixpkgs/nixos-unstable";`)
	// A name starting with a digit is not a Nix identifier, so it is quoted.
	eq(t, NixpkgsInputLine("9p", "nixos-unstable"), `"9p".url = "github:NixOS/nixpkgs/nixos-unstable";`)
}

func TestTakesFromInputs(t *testing.T) {
	eq(t, []bool{TakesFromInputs(versioned("pc", 3)), TakesFromInputs(versioned("pc", 4))}, []bool{false, true})
	code := versioned("code", 4)
	code.ManagedFile = nil
	eq(t, TakesFromInputs(code), false)
}

func TestLinksSecrets(t *testing.T) {
	eq(t, []bool{LinksSecrets(versioned("pc", 4)), LinksSecrets(versioned("pc", 5))}, []bool{false, true})
	code := versioned("code", 5)
	code.ManagedFile = nil
	eq(t, LinksSecrets(code), false)
}

func TestSecretTemplatesDir(t *testing.T) {
	pc := pkgHost("pc", func(h *core.Host) { h.ManagedFile = ptr("machines/pc/managed.json") })
	eq(t, SecretTemplatesDir(pc, "pablo"), "machines/pc/home/pablo/templates/")
}

func TestHomePathProblem(t *testing.T) {
	taken := []string{".netrc", ".config/gh/hosts.yml"}
	eq(t, []string{HomePathProblem("", taken), HomePathProblem(" .config/rclone/rclone.conf ", taken)}, []string{"", ""})
	for _, bad := range []string{"/etc/passwd", "~/.netrc", "../x", "a//b", "./a", "a/"} {
		eq(t, strings.Contains(HomePathProblem(bad, taken), "inside the home folder"), true)
	}
	eq(t, strings.Contains(HomePathProblem(".git/config", taken), ".git"), true)
	eq(t, HomePathProblem(".netrc", taken), "That file is already here.")
}

func TestCopyTargets(t *testing.T) {
	to := func(name string, v int, hm bool, users ...core.User) core.Host {
		return pkgHost(name, func(h *core.Host) { h.ManagedVersion, h.HomeManager, h.Users = v, hm, users })
	}
	pablo := core.User{Name: "pablo"}
	code := to("code", 3, true, pablo)
	code.ManagedFile = nil
	hosts := []core.Host{to("pc", 3, true, pablo), to("laptop", 2, true, pablo), to("old", 1, true, pablo), code, to("nohm", 3, false, pablo), to("nouser", 3, true)}
	names := func(hs []core.Host) (out []string) {
		for _, h := range hs {
			out = append(out, h.Name)
		}
		return
	}
	eq(t, names(CopyTargets(hosts, "pc", "")), []string{"laptop", "nohm", "nouser"})
	eq(t, names(CopyTargets(hosts, "pc", "pablo")), []string{"laptop"})
}

func TestCopySummary(t *testing.T) {
	check := func(want string, wantOk bool, results ...core.CopyResult) {
		t.Helper()
		text, ok := CopySummary("htop", results)
		eq(t, text, want)
		eq(t, ok, wantOk)
	}
	check("Copied htop to a, b.", true, core.CopyResult{Host: "a", Changed: true}, core.CopyResult{Host: "b", Changed: true})
	check("Copied htop to a. b already has it. Not copied to c, which has another value for packageOverrides.htop, hosts/c/packages/htop.nix. Not copied to d: hosts/d/managed.json is not valid JSON.", false,
		core.CopyResult{Host: "a", Changed: true},
		core.CopyResult{Host: "b"},
		core.CopyResult{Host: "c", Conflicts: []string{"packageOverrides.htop", "hosts/c/packages/htop.nix"}},
		core.CopyResult{Host: "d", Error: "hosts/d/managed.json is not valid JSON"})
	check("a, b already have it.", true, core.CopyResult{Host: "a"}, core.CopyResult{Host: "b"})
	check("Not copied to a: hosts/a/managed.json changed since it was loaded.", false, core.CopyResult{Host: "a", Changed: true, Error: "hosts/a/managed.json changed since it was loaded"})
}

func TestHomeEditingLine(t *testing.T) {
	eq(t, HomeEditingLine("pablo"), "(import ./modules/managed-home.nix ./homes/pablo/managed.json)")
	eq(t, HomeEditingLine("pablo@laptop"), `(import ./modules/managed-home.nix (./homes + "/pablo@laptop/managed.json"))`)
}

func TestHomeEditable(t *testing.T) {
	home := core.Home{Name: "pablo@laptop"}
	eq(t, HomeDir(home.Name), "homes/pablo@laptop")
	eq(t, HomeEditable(home), false)
	home.ManagedFile = ptr("homes/pablo@laptop/managed.json")
	eq(t, HomeEditable(home), true)
	// Loaded from another folder: edits would go to a file nothing reads.
	home.ManagedFile = ptr("home/pablo/managed.json")
	eq(t, HomeEditable(home), false)
	// A name the server refuses, even with the file it would be.
	eq(t, core.ValidHomeName("pablo laptop"), false)
	eq(t, HomeEditable(core.Home{Name: "pablo laptop", ManagedFile: ptr("homes/pablo laptop/managed.json")}), false)
}

func TestStandaloneRows(t *testing.T) {
	home := core.Home{Name: "laptop", Packages: []string{"bat", "nodejs"}, ManagedFile: ptr("homes/laptop/managed.json"), ManagedPackages: map[string]string{"nodejs_22": "nodejs"}}
	m := &core.ManagedView{Packages: []string{"nodejs_22", "jq"}, RemovedPackages: []string{"nano"}}
	eq(t, brief(StandaloneRows(home, m)), []string{"bat ", "jq jq pending", "nano  removed", "nodejs nodejs_22"})
}
