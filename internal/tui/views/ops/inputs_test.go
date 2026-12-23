package ops_test

import (
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestInputs(t *testing.T) {
	c := tuitest.New(t)
	playUpdates(t, c, false)
	was := c.File("flake.lock")
	c.Go("inputs")
	c.Has("3 flake inputs every machine is built from", "github:NixOS/nixpkgs/nixos-26.05", "9e1f0a2", "Outdated")
	c.Lacks("WHAT THE UPDATE CHANGES", "Hide the log")

	c.TapNth("Copy", 2)
	if !strings.HasPrefix(c.Copied, "9e1f0a2b") || len(c.Copied) != 40 {
		t.Fatalf("copied %q", c.Copied)
	}

	c.TapNth("[ Update ]", 2) // nixpkgs
	c.Wait("passed")
	c.Has("WHAT THE UPDATE CHANGES", "flake.lock is not committed yet; 1 other uncommitted file may add to this", "flake update nixpkgs", "1234567")
	c.Wait("nixpkgs 9e1f0a2 → 1234567")
	if c.File("flake.lock") == was {
		t.Fatal("flake.lock is as before")
	}
	c.Tap("Hide the log")
	c.Lacks("flake update nixpkgs")
	c.Tap("Show the log")
	c.Has("flake update nixpkgs")

	c.Tap("Discard the update")
	c.Has("Discard the update?", "flake.lock goes back to the last commit")
	c.Tap("Cancel")
	if c.File("flake.lock") == was {
		t.Fatal("discarded in spite of Cancel")
	}
	c.Tap("Discard the update")
	c.Tap("[! Discard ]")
	if c.File("flake.lock") != was {
		t.Fatal("the update is still there")
	}
	c.Lacks("WHAT THE UPDATE CHANGES")
	if !strings.Contains(c.File("modules/common.nix"), "London") {
		t.Fatal("another file was discarded too")
	}

	c.Tap("Update all")
	c.Wait("Review and commit")
	c.Wait("nixpkgs 9e1f0a2 → 1234567")
	c.Tap("Review and commit")
	c.Has("λ Changes")
	if m := c.App.Draft.Message; m != "flake.lock: update nixpkgs" {
		t.Fatalf("the message is %q", m)
	}
}

func TestLockFlake(t *testing.T) {
	c := tuitest.New(t)
	c.Go("inputs")
	c.Tap("▸ Lock ◂")
	c.Wait("passed")
	c.Has("╭─ Lock", "flake lock path:")
	c.Lacks("WHAT THE UPDATE CHANGES") // nothing was missing

	c.Do(func(a *app.App) { a.Model.Inputs = nil })
	c.Has("No inputs locked", "Declare inputs in flake.nix, then lock them.", "Lock the flake")
	c.Lacks("Scheduled update")
	asked := c.Called("POST /api/jobs")
	c.Tap("Lock the flake")
	if c.Called("POST /api/jobs") != asked+1 {
		t.Fatal("it locks nothing")
	}
}

// An input held at a release says so, and has no update of its own.
func TestHeldInput(t *testing.T) {
	c := tuitest.New(t)
	c.Go("inputs")
	c.Do(func(a *app.App) { a.Model.Inputs[0].Pinned = "v0.5.0" })
	c.Has("held at v0.5.0", "Of an input held at a release an update changes nothing")
	c.Lacks("162 d")
}
