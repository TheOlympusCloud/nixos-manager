package home_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/home"
)

const laptop = "home:pablo@laptop"

func TestStandaloneHome(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/" + laptop)
	c.Has("✎ Editable here", "they are kept in homes/pablo@laptop/managed.json", "PACKAGES 4", "~/.zshrc · from home-manager modules", "Nothing set here yet: Options searches")
	managed := func() core.ManagedView { return ok[core.ManagedView](c)(c.Svc.ManagedView(laptop)) }

	on(c, "bat ", "Remove ")
	check(c, "bat is not added any more", len(managed().Packages) == 0)
	on(c, "neovim ", "Remove ")
	c.Has("Remove neovim from pablo@laptop?")
	c.Press("esc")
	check(c, "neovim stays", len(managed().RemovedPackages) == 0)
	on(c, "neovim ", "Remove ")
	c.Press("enter")
	check(c, "neovim is taken out by name", slices.Equal(managed().RemovedPackages, []string{"neovim"}))
	c.Has("⌫ Removed here")
	on(c, "neovim ", "Restore")
	check(c, "neovim is back", len(managed().RemovedPackages) == 0)
	c.Do(func(a *app.App) { home.Pick(a.Current(), laptop, "fd") })
	check(c, "fd is added", slices.Equal(managed().Packages, []string{"fd"}))
	c.Tap("Add packages")
	c.Has("Add packages to pablo@laptop")
	c.Press("esc")

	c.Do(func(a *app.App) { a.SetOption(laptop, []string{"programs", "git", "enable"}, true, "") })
	c.Tap("programs.git.enable  true")
	c.Has("pablo@laptop's home-manager options")
	c.Press("esc")

	c.Tap(".config/starship.toml")
	c.Type(".inputrc")
	c.Press("enter")
	if c.App.Route.View != "code" {
		t.Fatalf("a new file opens in Code, not %s", c.App.Route)
	}
	c.Go("machines/" + laptop)
	c.Tap("Delete")
	c.Has("Delete ~/.inputrc?")
	c.Tap("[! Delete ]")
	c.Lacks("~/.inputrc")
	c.Tap("Create Nix")
	check(c, "it has a module of its own", c.File("homes/pablo@laptop/custom.nix") != "")
	c.Go("machines/" + laptop)
	c.Has("Edit Nix")
}

func TestStandaloneHomeThatIsNot(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/home:nobody")
	c.Has("No home configuration called “nobody”")
	c.Tap("All machines")
	if c.App.Route.String() != "machines" {
		t.Fatalf("at %s", c.App.Route)
	}
	other := "homes/pablo/managed.json"
	with := func(change func(h *core.Home)) {
		remodel(c, laptop, home.Page, func(a *app.App) { change(a.Home(laptop)) })
	}
	with(func(h *core.Home) { h.ManagedFile = &other })
	c.Has("λ Code only", "It loads homes/pablo/managed.json, but edits here go to homes/pablo@laptop/managed.json")
	c.Lacks("Remove", "Add packages", "New file", "Nothing set here")
	with(func(h *core.Home) { h.ManagedFile = nil })
	c.Has("pablo@laptop does not load homes/pablo@laptop/managed.json, so it is changed in its Nix files.")
	c.Tap("Turn on editing")
	c.Has("Turn on editing for pablo@laptop", `(import ./modules/managed-home.nix (./homes + "/pablo@laptop/managed.json"))`)
	c.Press("esc")
	with(func(h *core.Home) {
		if c.Called("POST /api/model/refresh") == 0 {
			h.Error = "error: x\n at /nix/store/x-source/homes/laptop.nix:3:1"
		}
	})
	c.Has("✖ Does not evaluate", "Evaluation failed", "Open homes/laptop.nix")
	c.Lacks("PACKAGES")
	c.Tap("Evaluate again")
	c.Wait("PACKAGES 4")
}

func TestTurnOnEditing(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	show := func() { c.Do(func(a *app.App) { home.TurnOnEditing(a, "pi", false) }) }
	show()
	c.Has("flake.nix does not import ./hosts/pi on a line of its own")
	c.Lacks("This repository has no")
	c.Tap("[ Copy ]")
	if c.Copied != "(import ./modules/managed.nix ./hosts/pi/managed.json)" {
		t.Fatalf("copied %q", c.Copied)
	}
	c.Tap("[ Close ]")
	c.Lacks("Turn on editing for pi")

	_, hash, err := c.Svc.Read("flake.nix")
	if err != nil {
		t.Fatal(err)
	}
	ok[string](c)(c.Svc.Write("flake.nix", "{\n  modules = [\n    ./hosts/pi\n    ./modules/common.nix\n  ];\n}\n", hash))
	if err := c.Svc.Delete("modules/managed.nix"); err != nil {
		t.Fatal(err)
	}
	c.Do(func(a *app.App) { a.Refresh() })
	show()
	c.Has("Where it goes in flake.nix", "3       ./hosts/pi", "4 +     (import ./modules/managed.nix ./hosts/pi/managed.json)", "5       ./modules/common.nix", "▲ This repository has no modules/managed.nix yet.")
	c.Tap("[ Create it ]")
	c.Has("Create modules/managed.nix?")
	c.Press("enter")
	check(c, "the module is there", strings.Contains(c.File("modules/managed.nix"), "nixosManager.version"))
	c.Lacks("This repository has no")
	c.Tap("Open flake.nix")
	if c.App.Route.String() != app.CodeLink("flake.nix") {
		t.Fatalf("at %s", c.App.Route)
	}
}
