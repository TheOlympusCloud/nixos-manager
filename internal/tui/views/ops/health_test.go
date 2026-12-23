package ops_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

func TestHealth(t *testing.T) {
	c := tuitest.New(t)
	c.Go("health")
	c.Has("NEEDS ATTENTION", "oldbox does not evaluate", "WARNINGS", "SUGGESTIONS", "15 findings on 4 machines")

	c.Tap("pi is Code only: how to fix it in code")
	c.Has("add this to hosts/pi/default.nix", "PasswordAuthentication = false;")
	c.Tap("[ Copy ]")
	if !strings.Contains(c.Copied, "PasswordAuthentication = false;") {
		t.Fatalf("copied %q", c.Copied)
	}

	c.Tap("Open oldbox")
	c.Has("λ Machines › oldbox")
	c.Press("alt+left")
	asked := c.Called("GET /api/insights")
	c.Tap("Check again")
	if c.Called("GET /api/insights") == asked {
		t.Fatal("Check again asks for nothing")
	}
}

func TestHealthSettingsFix(t *testing.T) {
	c := tuitest.New(t)
	const file, fix = "hosts/workstation/managed.json", "Allow SSH keys only on workstation"
	c.Go("health")
	c.Do(func(a *app.App) {
		a.LoadManaged("workstation")
		a.Managed["workstation"].Hash = "older" // somebody else edited the file since
	})
	c.Tap(fix)
	c.Has("Edit not applied")
	c.Do(func(a *app.App) { a.LoadInsights() }) // new findings do not end a failed fix
	c.Has("Stopped on workstation; 0 of 1 settings were written.")
	if strings.Contains(c.File(file), "PasswordAuthentication") {
		t.Fatal("written over a newer edit")
	}

	c.Tap("Try again")
	c.Has("Fix applied")
	if !strings.Contains(c.File(file), `"PasswordAuthentication": false`) {
		t.Fatalf("not written:\n%s", c.File(file))
	}
	c.Tap("in Changes")
	c.Has("λ Changes")
}

func TestHealthInputFix(t *testing.T) {
	c := tuitest.New(t)
	fake := c.Svc.Jobs.Nix
	broken := filepath.Join(t.TempDir(), "nix")
	if err := os.WriteFile(broken, []byte("#!/bin/sh\ncase \"$*\" in *\"flake update\"*) echo 'error: unable to download' >&2; exit 1 ;; esac\nexec "+fake+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Go("health")
	c.Svc.Jobs.Nix = broken
	c.Tap("Update comin")
	c.Wait("Updating the flake inputs failed")
	c.Do(func(a *app.App) { a.LoadInsights() }) // the end of the job asks for them too
	c.Has("Updating comin failed; the log says why.")

	c.Svc.Jobs.Nix = fake
	playUpdates(t, c, false)
	c.Tap("Update comin")
	c.Wait("✓ comin updated")
	if !strings.Contains(c.File("flake.lock"), "1234567a") {
		t.Fatal("flake.lock is as before")
	}
	c.Tap("See what changed")
	c.Has("λ Inputs", "WHAT THE UPDATE CHANGES")
}

func TestHealthCheckFix(t *testing.T) {
	c := tuitest.New(t)
	c.Go("health")
	c.Tap("▐ Check ")
	c.Wait("Show the last check's log") // oldbox fails it, and Health says so now
	c.Tap("Show the last check's log")
	c.Has("λ Changes")
}
