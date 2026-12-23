package packages_test

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
)

func TestCustomisePackage(t *testing.T) {
	c := console(t, 140, 100)
	c.Go("machines/homeserver/packages")
	filter(c, "restic")
	c.Tap("Customise")
	c.Has("Customise restic on homeserver", "FROM ANOTHER NIXPKGS", "[ Create restic.nix ]", "[ Find modules for restic ]")
	c.Lacks("Reset to default", "Copy to…")
	c.Tap("▐ Save ▌") // nothing set, nothing to do
	c.Lacks("FROM ANOTHER NIXPKGS")
	has(c, homeserver, "!packageOverrides")

	c.Tap("Customise")
	c.Tap("withVimKeys = true")
	c.Type("doCheck = maybe")
	c.Has("Line 1: maybe is not a JSON value", "┆ Save ┆")
	c.Press("ctrl+u")
	c.Type("withRclone = true")
	c.Tap("configureFlags = ")
	c.Type("doCheck = false")
	c.Tap("3.4.1")
	c.Type("0.19.0")
	c.Tap(" GitHub ")
	c.Tap("owner/repo")
	c.Type("restic/restic")
	c.Tap("v3.4.1")
	c.Type("v0.19.0")
	c.Tap("Patch from a URL")
	c.Tap("https://…/fix.patch")
	c.Type("https://example.invalid/a.patch")
	c.Tap("Patch file")
	c.Tap("patches/fix.patch")
	c.Type("patches/b.patch")
	c.Press("enter") // in a field of one line it saves
	c.Lacks("FROM ANOTHER NIXPKGS")
	c.Has("Changed how restic is built on homeserver", "≔ Changed · 1 argument · 1 attribute · version 0.19.0 · 2")
	has(c, homeserver, `"withRclone": true`, `"doCheck": false`, `"version": "0.19.0"`, `"github": "restic/restic"`, `"rev": "v0.19.0"`,
		"https://example.invalid/a.patch", "patches/b.patch")

	// Its form starts from that.
	c.Tap("≔ Changed")
	c.Has("withRclone = true", "restic/restic", "patches/b.patch", "Copy to…")
	c.Tap(" URL ")
	c.Has("Save first: Copy to… copies what is saved.")
	c.Tap("https://…/htop-3.4.1.tar.xz")
	c.Type("https://example.invalid/restic.tar.gz")
	c.TapNth("[ × ]", 1)
	c.Tap("▐ Save ▌")
	has(c, homeserver, "https://example.invalid/restic.tar.gz", "a.patch", "!github", "!b.patch")

	c.Tap("≔ Changed")
	c.Tap("Reset to default")
	c.Has("Put restic back as nixpkgs has it on homeserver?", "This clears what is set here.")
	c.Press("enter") // on Cancel
	has(c, homeserver, "packageOverrides")
	c.Tap("Reset to default")
	c.Press("tab", "enter")
	c.Lacks("FROM ANOTHER NIXPKGS", "≔ Changed")
	c.Has("restic is back to nixpkgs' own on homeserver")
	has(c, homeserver, "!packageOverrides")
}

func TestPackageInNix(t *testing.T) {
	const file = "hosts/homeserver/packages/git.nix"
	c := console(t, 140, 100)
	c.Go("machines/homeserver/packages")
	filter(c, "git")
	c.Tap("Customise")
	c.Tap("Create git.nix")
	c.Has("Created "+file, "λ Code")
	has(c, file, "git")

	c.Go("machines/homeserver/packages")
	filter(c, "git")
	c.Tap("≔ Changed · Nix file")
	c.Has("[ Edit git.nix ]")
	c.Tap("Reset to default")
	says(c, "This clears what is set here and deletes "+file+".")
	c.Press("tab", "enter")
	c.Lacks("≔ Changed")
	has(c, file, "!git")

	c.Tap("Customise")
	c.Tap("Configure programs.git")
	c.Has("λ Options")
	c.Lacks("FROM ANOTHER NIXPKGS")
	c.Do(func(a *app.App) {
		if q := a.Route.Query.Get("q"); q != "programs.git." {
			t.Errorf("the search is %q", q)
		}
	})
}

func TestPackageFromAnotherNixpkgs(t *testing.T) {
	c := console(t, 140, 100)
	c.Go("machines/homeserver/packages")
	filter(c, "restic")
	c.Tap("Customise")
	c.Tap("Another input…")
	c.Has("nixpkgs-unstable is not in flake.lock yet", `nixpkgs-unstable.url = "github:NixOS/nixpkgs/nixos-unstable";`)
	c.Tap("nixos-unstable  ")
	c.Press("ctrl+u")
	c.Type("master")
	c.Tap("[ Copy ]")
	if want := `nixpkgs-unstable.url = "github:NixOS/nixpkgs/master";`; c.Copied != want {
		t.Errorf("copied %q, want %q", c.Copied, want)
	}
	c.Tap("[ Lock ]")
	if c.Called("POST /api/jobs") == 0 {
		t.Error("Lock started no job")
	}
	c.Tap("nixpkgs-unstable  ")
	c.Press("ctrl+u")
	c.Type("no spaces")
	c.Has("A flake input name, such as nixpkgs-unstable.", "┆ Save ┆")
	c.Press("ctrl+u")
	c.Type("edge")
	c.Tap("▐ Save ▌")
	has(c, homeserver, `"from": "edge"`)

	c.Tap("≔ Changed · from edge")
	c.Tap("Copy to…")
	c.Has("Change restic as homeserver does on:")
	c.Press("esc")
	has(c, workstation, "!edge")
	c.Tap("Copy to…")
	c.Tap("Copy to 1 machine")
	has(c, workstation, `"from": "edge"`)

	c.Tap(" homeserver’s ")
	c.Tap("▐ Save ▌")
	has(c, homeserver, "!edge")
}

func TestCustomiseOnEveryMachine(t *testing.T) {
	c := console(t, 140, 100)
	c.Go("machines/homeserver/packages")
	c.Tap(" Every machine ")
	filter(c, "tmux")
	c.Tap("Customise")
	c.Has("Customise tmux on every machine", "Each machine’s", "every machine that loads modules/managed.json")
	c.Lacks("Create tmux.nix")
	c.Press("ctrl+u") // the attribute has the focus: only its name is known
	c.Type("not one")
	c.Has("An attribute such as htop or python3Packages.requests.", "┆ Save ┆")
	c.Press("ctrl+u")
	c.Type("tmux")
	c.Tap("withVimKeys = true")
	c.Type("withSystemd = false")
	c.Tap("▐ Save ▌")
	has(c, everywhere, "tmux", "withSystemd")
	c.Has("≔ Changed on every machine · 1 argument")

	c.Tap("homeserver   Every machine")
	c.Tap("Customise")
	c.Has("Changed on every machine: 1 argument. What you save here replaces that on homeserver.")
}
