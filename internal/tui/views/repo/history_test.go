package repo_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

const homeserver = "hosts/homeserver/managed.json" // both commits touch it

func TestCommits(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	c := tuitest.New(t)
	last := head(c).SHA
	c.Go("history") // opens the latest commit
	c.Has("▾ Repository", "◉ Install rclone on homeserver", "○ Add the machines", "· you · just now",
		"[! Revert this commit ]", "▌ ON THE MACHINES", "rclone", "▌ FILES")
	if got := c.App.Route.String(); got != "history?rev="+last {
		t.Errorf("the route is %s", got)
	}
	c.Tap(last[:7] + " ❐")
	if c.Copied != last {
		t.Errorf("copied %q", c.Copied)
	}

	c.Tap("Add the machines")
	c.Has("◉ Add the machines", "○ Install rclone on homeserver", "flake.nix")
	c.Go("history?rev=" + last[:10]) // a link, with the start of a hash, to a view that is open already
	c.Has("◉ Install rclone on homeserver")

	c.Lacks("↗")
	c.Do(func(a *app.App) { a.Info.Web = "https://git.example/ada/nixos-config" })
	c.Tap(" ↗") // the newest commit's
	c.Has("https://git.example/ada/nixos-config/commit/" + last[:7])
	c.Press("esc")

	c.Tap("▾ Repository")
	c.Lacks("○ Add the machines")
	c.Tap("▸ Repository")
	c.Has("○ Add the machines")
}

func TestRevert(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("history")
	if err := c.Svc.Discard(t.Context(), []string{common}); err != nil {
		t.Fatal(err)
	}
	c.Tap("[! Revert this commit ]")
	c.Has("Revert this commit?")
	c.Press("esc")
	if c.Called("POST /api/revert") != 0 {
		t.Fatal("reverted after Cancel")
	}
	c.Tap("Revert this commit")
	c.Press("enter")
	if strings.Contains(c.File(homeserver), "rclone") || !strings.Contains(files(c), homeserver+":M/") {
		t.Errorf("not staged: %s", files(c))
	}
	c.Has("λ Changes", `Revert "Install rclone on homeserver"`)
}

func TestFileHistory(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("history")
	c.Tap("Any file, e.g. flake.nix")
	c.Type("managed.json")
	c.Has("hosts/workstation/managed.json", "homes/pablo@laptop/managed.json")
	c.Tap("  " + homeserver)
	if got := c.App.Route.String(); got != "history/"+homeserver {
		t.Errorf("the route is %s", got)
	}
	c.Has("▾ File managed.json", "Only the repository history", "Compare Restore")

	c.TapNth("Add the machines", 0) // the older version of the file
	c.Has(homeserver+" at ", `3    "settings": {`, "[ Compare with current ]", "[! Restore this version ]")
	c.Lacks(`"rclone"`)
	c.Tap("[ Compare with current ]")
	c.Has("(−) ↔ current (+)", `+   "packages": ["restic", "rclone"],`)
	c.TapNth("Compare ", 0) // the newest version is what the file is now
	c.Has("No differences.")

	c.TapNth("Compare Restore", 1)
	c.Press("tab", "enter")
	c.Has("Replace " + homeserver + " in the working copy")
	c.Press("enter") // Cancel has the focus
	if c.Called("POST /api/restore") != 0 {
		t.Fatal("restored after Cancel")
	}
	c.Press("enter")
	c.Tap("[! Restore ]")
	if strings.Contains(c.File(homeserver), "rclone") {
		t.Error("the older version is not back")
	}
	c.Has("λ Code", homeserver, "Restored "+homeserver)
	c.Tap("History of this file")
	c.Tap("Only the repository history")
	c.Lacks("File managed.json")

	c.Go("history/no/such.nix")
	c.Has("No commits touch this file yet.")
}

func TestCompareWithUnsavedEdits(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Editor = func(string, string) string {
		write(c, common, "{ }\n") // someone else is first
		return "{ mine = 1; }\n"
	}
	c.Do(func(a *app.App) { a.EditFile(common) })
	c.Go("history/" + common)
	c.Tap("Compare ")
	c.Has("+ { mine = 1; }", `−   time.timeZone = "Europe/Madrid";`)
}

func TestHistoryWithoutCommits(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	if err := os.WriteFile(filepath.Join(c.App.Info.Root, ".git/HEAD"), []byte("ref: refs/heads/empty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.Go("history")
	c.Has("No commits yet. Commit from Changes and", "Every commit you make in Changes shows here")
	c.Tap("[ Go to Changes ]")
	c.Has("λ Changes")

	c.Go("history?rev=abcdef1")
	c.Has("Commit abcdef1", "✖")
	c.Lacks("Revert this commit", "Reading the changes…")
}
