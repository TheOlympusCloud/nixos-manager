package packages_test

import (
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func TestPackagesTab(t *testing.T) {
	c := console(t, 140, 60)
	c.Go("machines/homeserver/packages")
	c.Has("restic", "0.18.1", "✎ Set here", "λ modules/server.nix", "· Default", "Changes go to", "Every machine")

	c.Tap("Only from this repository")
	c.Has("(4 defaults hidden)")
	c.Lacks("perl")
	c.Go("machines/workstation/packages")
	c.Has("[x] Only from this repository") // kept for the next time
	c.Lacks("strace")
	c.Has("⌫ Removed here", "(not removed in", "· 1 removed", "○ Removing")
	c.Go("machines/homeserver/packages")
	c.Tap("Only from this repository")

	filter(c, "nope")
	c.Has("No package matches “nope”.")

	// Set here: out of the list, at once.
	filter(c, "restic")
	c.Tap("Remove")
	has(c, homeserver, "!restic")
	c.Has("Removed restic from homeserver", "○ Removing")
	c.Tap("Undo")
	has(c, homeserver, "restic")

	// Added in code: by name, once confirmed.
	filter(c, "tmux")
	c.Tap("Remove")
	c.Has("Remove tmux from homeserver?")
	says(c, "tmux is added by modules/server.nix, which stays as it is: it is taken out of homeserver's packages by name, in "+homeserver+". Restore puts it back.")
	c.Tap("[ Cancel ]")
	has(c, homeserver, "!tmux")
	c.Tap("Remove")
	c.Tap("▸ Remove ◂")
	has(c, homeserver, "removedPackages", "tmux")
	c.Has("⌫ Removed here", "· 1 removed")
	c.Lacks("Customise")
	c.Tap("Restore")
	has(c, homeserver, "!tmux")
	c.Has("Put tmux back on homeserver", "Customise")

	c.Tap("λ modules/server.nix")
	c.Has("λ Code")
}

func TestReplacePackage(t *testing.T) {
	c := console(t, 140, 60)
	c.Go("machines/homeserver/packages")
	filter(c, "nano")
	c.Tap("Replace")
	c.Has("Replace nano on homeserver", "λ › nano")
	says(c, "nano is taken out of homeserver by name (the Nix that adds it stays), and the package you pick goes in.")
	c.Press("ctrl+u")
	c.Type("neo")
	c.Press("enter")
	c.Has("neovim", "0.11.5", "Vim text editor fork")
	c.Tap("[ Use this ]")
	c.Has("Replaced nano with neovim on homeserver")
	c.Lacks("you pick goes in")
	has(c, homeserver, "neovim", "nano", "removedPackages")

	filter(c, "restic")
	c.Tap("Replace")
	says(c, "restic comes out of "+homeserver+", and the package you pick goes in.")
	c.Press("esc")
	has(c, homeserver, "restic")
}

func TestPackagesOfEveryMachine(t *testing.T) {
	c := console(t, 140, 60)
	fleet(c, func(hosts map[string]core.Host) {
		for name, h := range hosts {
			h.CorePackages = []string{"nano"}
			hosts[name] = h
		}
	})
	c.Go("machines/homeserver/packages")
	c.Tap(" Every machine ")
	c.Has("◆ Changes go to modules/managed.json for every machine; a machine's own managed.json wins where both set", "something. Not on pi: Code only, or an older managed.nix.")
	c.Lacks("Nix for homeserver")
	filter(c, "nano")
	c.Has("· Default · core")
	c.Tap("Remove")
	says(c, "nano is one of NixOS's defaults: it is taken out of every machine's packages by name, in modules/managed.json.",
		"NixOS needs nano for a working system: without it a machine may not boot or let anyone log in.", "[! Remove ]")
	c.Press("enter") // the harmless answer has the focus
	has(c, everywhere, "!nano")
	c.Tap("Remove")
	c.Tap("[! Remove ]")
	has(c, everywhere, "nano")
	c.Has("⌫ Removed on every machine", "Restore")
	c.Tap("homeserver   Every machine")
	c.Has("(restore it under Every", "machine, or add it to homeserver)")
	c.Tap(" Every machine ")
	c.Tap("Restore")
	has(c, everywhere, "!nano")

	c.Press("/", "ctrl+u")
	c.Tap("Add packages")
	c.Has("[x] Every machine", "[ ] homeserver")
}

func TestPackagesOfCodeOnlyMachine(t *testing.T) {
	c := console(t, 60, 40)
	c.Go("machines/pi/packages")
	c.Has("pi is Code only: add packages in its Nix files,", "or turn on editing", "i2c-tools", "λ hosts/pi/default.nix")
	c.Lacks("Add packages")
	if strings.Count(c.Screen(), "≔") > 1 { // the navigation has one
		t.Errorf("a Code only machine's packages can be customised:\n%s", c.Screen())
	}

	c.Go("machines/homeserver/packages")
	c.Tap("Nix for homeserver")
	c.Has("Created hosts/homeserver/custom.nix")
	has(c, "hosts/homeserver/custom.nix", "homeserver's own NixOS settings")
}
