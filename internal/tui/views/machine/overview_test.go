package machine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestOverview(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/homeserver")
	c.Has("13 from this", "7 services", "firewall on", "ext4, vfat, xfs", "Virtualisation  podman", "/run/secrets/wifi", "root · 0400")
	c.Lacks("INSTALL WITH")
	c.Tap("firewall on")
	at(c, "machines/homeserver/network")
	c.Go("machines/homeserver")
	if _, err := c.Svc.Write("secrets/common.json", "{ }\n", ""); err != nil {
		t.Fatal(err)
	}
	c.Tap("secrets/common.json")
	at(c, "code/secrets/common.json")
	c.Go("machines/homeserver")
	c.Tap("hosts/homeserver/managed.json")
	at(c, "code/hosts/homeserver/managed.json")

	// The wizard gave it a disk layout.
	if _, err := c.Svc.Write("hosts/homeserver/disk-config.nix", "{ }\n", ""); err != nil {
		t.Fatal(err)
	}
	c.Do(func(a *app.App) { a.Refresh() })
	c.Go("machines/homeserver")
	c.Has("INSTALL WITH NIXOS-ANYWHERE")
}

func TestDeployment(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/pi")
	c.Has("Add the machines", "⎇ main", "Switch of", "activation script failed", "journalctl -u comin")
	c.Tap("Revert the commit")
	c.Has("Revert and check")
	c.Tap("Cancel")
	c.Lacks("Revert and check")
	if n := c.Called("POST /api/revert"); n != 0 {
		t.Fatalf("Cancel reverted %d times", n)
	}
	c.Tap("Revert the commit")
	c.Tap("Revert and check")
	c.Has("Cannot revert") // there is a change not committed
	c.Press("esc")
	if n := c.Called("POST /api/revert"); n != 1 {
		t.Fatalf("reverted %d times", n)
	}

	// A trial that failed. The next poll takes it away, so it may take more than one try.
	asked := false
	for i := 0; i < 20 && !asked; i++ {
		c.Do(func(a *app.App) {
			m := a.Deployment("pi")
			m.Testing, m.Branch = "testing-pi", "testing-pi"
		})
		asked = c.Click("End the trial", 0)
	}
	c.Has("End the trial on pi?")
	c.Tap("Cancel")
	c.Lacks("End the trial on pi?")
}

func TestDeploymentReports(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/workstation")
	c.Has("3 h ago", "1 behind")
	now := time.Now()
	for _, in := range []core.ReportIn{
		{Host: "workstation", Phase: "heartbeat", Current: store("a", "nixos-system-workstation-26.05"), Booted: store("b", "nixos-system-workstation-26.05"), Reboot: true, SendsProgress: true},
		{Host: "workstation", Phase: "progress", Status: "build", Commit: strings.Repeat("c", 40), Ref: "main", Generation: "7", Progress: &core.ProgressIn{Built: 1, ToBuild: 4}},
	} {
		if err := c.Svc.Deploys.Record(in, now); err != nil {
			t.Fatal(err)
		}
	}
	c.Do(func(a *app.App) { a.LoadDeployments() })
	c.Has("% left", "A reboot is pending")
	c.Tap("All deployments ›")
	at(c, "deployments")

	if err := c.Svc.Deploys.Forget("workstation"); err != nil {
		t.Fatal(err)
	}
	c.Do(func(a *app.App) { a.LoadDeployments() })
	c.Go("machines/workstation")
	c.Has("workstation has not reported a")
	c.TapNth("Turn on reporting", 1) // the link, after the words
	at(c, "deployments")
}
