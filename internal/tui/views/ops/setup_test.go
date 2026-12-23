package ops_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func token(t *testing.T, c *tuitest.Console, host string) string {
	t.Helper()
	s, err := c.Svc.Deploys.HostToken(host)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSetup(t *testing.T) {
	c := tuitest.New(t)
	if err := c.Svc.Deploys.Forget("homeserver", "workstation", "pi"); err != nil {
		t.Fatal(err)
	}
	c.Go("deployments")
	c.Tap("Refresh")
	c.Has("No machine has reported a deployment yet", "fleet.deployReport.url = \""+c.URL+"\";", "which the machines cannot reach",
		"ssh root@homeserver", "− homeserver  − oldbox  − pi  − workstation")
	c.Lacks("Rollout on main", "Update the report module")

	c.TapNth("[ Copy ]", 0)
	if want := `fleet.deployReport.url = "` + c.URL + `";`; c.Copied != want {
		t.Fatalf("copied %q, want %q", c.Copied, want)
	}
	own := token(t, c, "homeserver")
	c.Lacks(own)
	c.Tap("[ Show ]")
	c.Has(own)
	c.Tap("Hide")
	c.Lacks(own)

	c.Tap("homeserver ▾")
	c.Tap("  workstation")
	c.Has("ssh root@workstation")
	c.TapNth("[ Copy ]", 1)
	if own = token(t, c, "workstation"); c.Copied != own {
		t.Fatal("copied something else than workstation's token")
	}
	c.TapNth("[ Copy ]", 1) // the token's has the focus now
	if !strings.HasPrefix(c.Copied, "echo '"+own+"' | ssh root@workstation ") {
		t.Fatal("copied something else than the command")
	}
	c.Lacks(own)

	c.Tap("New tokens for every machine")
	c.Has("Make new report tokens?")
	c.Tap("Cancel")
	if token(t, c, "workstation") != own {
		t.Fatal("new tokens in spite of Cancel")
	}
	c.Tap("New tokens for every machine")
	c.Tap("Make new tokens")
	if token(t, c, "workstation") == own {
		t.Fatal("the tokens are the old ones")
	}
	c.Has(token(t, c, "workstation"))
}

func TestSetupReportModule(t *testing.T) {
	const file = "hosts/workstation/managed.json"
	c := tuitest.New(t)
	address := strings.Replace(c.URL, "127.0.0.1", "0.0.0.0", 1) // the same server, by a name that is not only local
	c.Do(func(a *app.App) { a.API.Base = address })
	c.Go("deployments")
	c.Tap("Setup: the address")
	c.Has("its LAN name or its Tailscale name", "Or let this console do it", "✓ homeserver")
	c.Tap("Update the report module")
	c.Tap("Cancel")
	if strings.Contains(c.File(file), "deployReport") {
		t.Fatal("updated in spite of Cancel")
	}
	c.Tap("Update the report module")
	c.Tap("Update it")
	if !strings.Contains(c.File(file), address) {
		t.Fatalf("the address is not in %s:\n%s", file, c.File(file))
	}
}

func TestStopSharedToken(t *testing.T) {
	c := tuitest.New(t)
	data := filepath.Dir(c.Svc.Repo.Dir)
	shared := filepath.Join(data, "deploy-token")
	if err := os.WriteFile(shared, []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deploys, err := core.OpenDeployments(data, c.Svc.Repo)
	if err != nil {
		t.Fatal(err)
	}
	deploys.Systems = c.Svc.Jobs
	c.Svc.Deploys = deploys
	report(t, c, core.ReportIn{Host: "workstation", Phase: "heartbeat", SharedToken: true})

	c.Go("deployments")
	c.Tap("Refresh")
	c.Tap("Setup: the address")
	c.Has("This console still accepts the shared fleet token", "Still on it: workstation.")
	c.Tap("Stop accepting the shared token")
	c.Has("Stop accepting the shared token?", "workstation still reports with it")
	c.Tap("Cancel")
	if _, err := os.Stat(shared); err != nil {
		t.Fatal("dropped in spite of Cancel")
	}
	c.Tap("Stop accepting the shared token")
	c.Tap("Stop accepting it")
	if _, err := os.Stat(shared); err == nil {
		t.Fatal("the shared token is still there")
	}
	c.Lacks("This console still accepts")
}
