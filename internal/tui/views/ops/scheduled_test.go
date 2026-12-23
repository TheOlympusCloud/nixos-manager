package ops_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

// playUpdates has nix flake update move nixpkgs; when sound, oldbox evaluates
// too, so that checks pass.
func playUpdates(t *testing.T, c *tuitest.Console, sound bool) {
	t.Helper()
	fixtures := t.TempDir()
	if err := os.CopyFS(fixtures, os.DirFS("../../../core/testdata/fleet")); err != nil {
		t.Fatal(err)
	}
	if sound {
		pi, err := os.ReadFile(filepath.Join(fixtures, "host-pi.json"))
		if err == nil {
			err = os.WriteFile(filepath.Join(fixtures, "host-oldbox.json"), pi, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	nix := filepath.Join(t.TempDir(), "nix")
	script := `#!/bin/sh
export NIXMGR_FAKE_FIXTURES=` + fixtures + `
case "$*" in *"flake update"*)
  echo "nix $*"
  exec sed -i s/9e1f0a2b/1234567a/ "${*##*path:}/flake.lock" ;;
esac
exec ` + c.Svc.Jobs.Nix + ` "$@"
`
	if err := os.WriteFile(nix, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Svc.Jobs.Nix = nix
}

func TestScheduledUpdate(t *testing.T) {
	c := tuitest.New(t)
	playUpdates(t, c, true)
	c.Go("inputs")
	c.Has("Scheduled update", "No update has run yet.", "Every Monday", "04:00")

	c.Tap("○── ")
	c.Has("next Mon")
	c.Tap("Every Monday ▾")
	c.Tap("Every day")
	c.Tap("04:00 ▾")
	c.Tap("06:00")
	if s := c.Svc.Updates.Status(t.Context()).Schedule; !s.Enabled || s.Day != -1 || s.Hour != 6 {
		t.Fatalf("the schedule is %+v", s)
	}

	c.Tap("Update now")
	c.Press("enter") // still on the button: it starts no second one
	c.Wait("Ready to merge into main")
	if n := c.Called("POST /api/updates/run"); n != 1 {
		t.Fatalf("%d updates were started", n)
	}
	c.Wait("nixpkgs 9e1f0a2 → 1234567")
	c.Tap("Show the log")
	c.Has("Hide the log")

	c.Tap("Merge into main")
	c.Has("Merge the update into main?", "so comin deploys it")
	c.Tap("Cancel")
	head := commits(t, c)[0].SHA
	if c.Called("POST /api/updates/merge") != 0 {
		t.Fatal("merged in spite of Cancel")
	}
	c.Tap("Merge into main")
	c.Tap("Merge and deploy")
	c.Wait("Merged")
	out, err := exec.Command("git", "-C", c.Svc.Repo.Dir, "ls-remote", "origin", "refs/heads/main").Output()
	if err != nil || strings.HasPrefix(string(out), head) {
		t.Fatalf("main on the remote is as before: %s %v", out, err)
	}
	c.Lacks("Merge into main")
}

func TestFailedScheduledUpdate(t *testing.T) {
	c := tuitest.New(t)
	playUpdates(t, c, false)
	c.Go("inputs")
	c.Tap("Update now")
	c.Wait("oldbox does not build with it")
	c.Lacks("Merge into main")
	c.TapNth("[ Discard ]", 0)
	c.Lacks("oldbox does not build with it")
	c.Has("○ Discarded")
}

func TestScheduledUpdateErrors(t *testing.T) {
	c := tuitest.New(t)
	c.Fail("GET /api/updates", "the disk is full")
	c.Go("inputs")
	c.Has("Scheduled update", "✖ the disk is full")
	c.Lacks("Every Monday")
	c.Fail("GET /api/updates", "")
	c.Go("health")
	c.Go("inputs")
	c.Has("Every Monday")
	c.Lacks("the disk is full")

	c.Fail("POST /api/updates/run", "no network")
	c.Tap("Update now")
	c.Has("✖ no network", "No update has run yet.")
}
