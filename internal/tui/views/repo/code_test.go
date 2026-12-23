package repo_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestOpenAndEdit(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("code")
	c.Has("▸ hosts", "Hand-written Nix for everything the visual editors do not cover.", "opens the file on the page in your own editor")
	c.Tap("▸ modules")
	c.Has("▾ modules", "common.nix", "M")
	c.Tap("common.nix")
	c.Has(common, "Europe/London", "3    time.timeZone", "[ Format ]", "┆ Save ┆", "[ Close ]")
	if got := c.App.Route.String(); got != "code/"+common {
		t.Errorf("the route is %s", got)
	}

	c.Editor = func(name, text string) string {
		if name != "common.nix" {
			t.Errorf("the editor gets %s", name)
		}
		return strings.Replace(text, "London", "Paris", 1)
	}
	c.Press("e")
	if !strings.Contains(c.File(common), "Paris") {
		t.Fatalf("not saved: %s", c.File(common))
	}
	c.Has("Europe/Paris", "Saved "+common)
	c.Editor = func(_, text string) string { return text }
	n := c.Called("PUT /api/file")
	c.Tap("▐ Edit ▌")
	c.Has(common + " is unchanged")
	if c.Called("PUT /api/file") != n {
		t.Error("an unchanged file was saved")
	}

	c.Editor = func(_, text string) string { return text + "# end   \n" }
	c.Press("e", "alt+shift+f")
	if got := c.File(common); !strings.HasSuffix(got, "# end\n") {
		t.Errorf("not formatted: %q", got)
	}
	c.Tap("[ Format ]")
	c.Has("Already formatted")

	c.Go("code/flake.nix") // a link, while another file is open
	c.Has("common.nix ", "flake.nix ", "inputs")
	c.Press("enter") // the focus is on Edit
	if !strings.HasSuffix(c.File("flake.nix"), "# end   \n") {
		t.Error("the linked file's Edit has not the focus")
	}
	c.Tap("[ Close ]")
	c.Has("Europe/Paris")
	c.Tap("History of this file")
	c.Has("λ History", "▾ File common.nix")
	c.Go("code")
	c.Has("Europe/Paris") // still open
	c.Tap("[ Close ]")
	c.Has("Hand-written Nix")
}

func TestConflictAndUnsavedEdits(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("code/" + common)
	theirs := "{ theirs = 1; }\n"
	c.Editor = func(string, string) string { write(c, common, theirs); return "{ mine = 1; }\n" }
	c.Press("e")
	c.Has(common+" changed on disk", "● unsaved", "common.nix ●", "mine = 1")
	if c.File(common) != theirs {
		t.Fatal("their change is gone")
	}
	c.Tap("[ Close ]")
	c.Has(common + " has unsaved changes. Close it")
	c.Press("enter") // Cancel has the focus
	c.Has("mine = 1")
	c.Tap("[! Overwrite ]")
	if got := c.File(common); got != "{ mine = 1; }\n" {
		t.Errorf("not overwritten: %q", got)
	}
	c.Lacks("changed on disk", "● unsaved")

	c.Editor = func(string, string) string { write(c, common, theirs); return "{ mine = 2; }\n" }
	c.Press("e")
	c.Tap("[ Reload from disk ]")
	c.Has("theirs = 1")
	c.Lacks("changed on disk", "● unsaved", "mine")

	c.Editor = func(string, string) string { write(c, common, "{ }\n"); return "{ mine = 3; }\n" }
	c.Press("e")
	c.Tap("[ Close ]")
	c.Tap("[! Close without saving ]")
	c.Has("Hand-written Nix")
}

func TestNewMoveAndDelete(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("code")
	c.Tap("[ New folder ]")
	c.Type("lib")
	c.Press("enter")
	c.Has("▸ lib")
	c.Tap("▸ lib") // it is the folder of what comes next
	c.Tap("[ New file ]")
	c.Has("lib/")
	c.Type("a.nix")
	c.Press("enter")
	if _, _, err := c.Svc.Read("lib/a.nix"); err != nil {
		t.Fatal(err)
	}
	c.Has("Empty file.", "a.nix", "?")
	c.Tap("New file")
	c.Press("esc")

	c.Tap("    a.nix")
	c.Press("f2")
	c.Has("Rename or move")
	c.Press("ctrl+u")
	c.Type("lib/b.nix")
	c.Press("enter")
	if _, _, err := c.Svc.Read("lib/b.nix"); err != nil {
		t.Fatal(err)
	}
	c.Has("b.nix")
	c.Lacks("a.nix")

	c.Tap("    b.nix")
	c.Press("delete")
	c.Has("Delete lib/b.nix?")
	c.Press("enter") // Cancel has the focus
	if _, _, err := c.Svc.Read("lib/b.nix"); err != nil {
		t.Fatal("deleted after Cancel")
	}
	c.Tap("▾ lib") // folds it
	c.Press("right", "delete")
	c.Has("Delete lib and everything in it?")
	c.Tap("[! Delete ]")
	if _, _, err := c.Svc.Read("lib/b.nix"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	c.Lacks("b.nix", " lib ")
}

func TestDeletedFileAndTree(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("code")
	if err := c.Svc.Delete(common); err != nil {
		t.Fatal(err)
	}
	c.Tap("[ Refresh ]")
	c.Tap("▸ modules")
	c.Tap("  common.nix")
	c.Has("± common.nix (deleted)", "Working tree changes", `−   time.timeZone = "Europe/Madrid";`)
	c.Go("code/hosts/pi/default.nix")
	c.Lacks("(deleted)")
	c.Go("code/hosts/homeserver/default.nix")
	c.Has("hosts/pi/default.nix", " hosts/homeserver/default.nix ") // the same name twice: the tabs show the paths

	c.Tap("[ Collapse all ]")
	c.Lacks("▾ hosts")
	c.Tap("▸ hosts")
	c.Press("down", "down", "down", "down", "right") // example, homeserver, oldbox, pi
	c.Has("▾ pi")
	c.Press("left")
	c.Has("▸ pi")
}

func TestAMissingFile(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("code/no/such.nix")
	c.Has("Hand-written Nix", "no/such.nix")
	if got := c.App.Route.String(); got != "code" {
		t.Errorf("the route is %s", got)
	}
}
