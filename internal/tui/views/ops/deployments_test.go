package ops_test

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/ops"
)

// commits are the fixture's, the last one first.
func commits(t *testing.T, c *tuitest.Console) []core.Commit {
	t.Helper()
	list, err := c.Svc.Repo.Log(t.Context(), "", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func report(t *testing.T, c *tuitest.Console, in core.ReportIn) {
	t.Helper()
	if err := c.Svc.Deploys.Record(in, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// builds has workstation build the last commit, n of its 40 derivations done.
func builds(t *testing.T, c *tuitest.Console, n int) {
	t.Helper()
	report(t, c, core.ReportIn{Host: "workstation", Commit: commits(t, c)[0].SHA, Phase: "progress", Status: "build", Generation: "g",
		Progress: &core.ProgressIn{Built: n, ToBuild: 40, Item: "linux-6.12"}})
}

func TestDeployments(t *testing.T) {
	c := tuitest.New(t)
	log := commits(t, c)
	c.Go("deployments")
	c.Has("Up to date", "Silent or unknown", "Rollout on main", "1 of 3 machines on "+log[0].Short, "Add the machines",
		"✖ pi Deploy failed", "○ Not reporting  ○ oldbox", "MACHINES", "Install rclone on homeserver",
		"pi: Switch of "+log[0].Short+" failed 1 h ago", "activation script failed")

	asked := c.Called("GET /api/deployments")
	c.Tap("Refresh")
	if c.Called("GET /api/deployments") == asked {
		t.Fatal("Refresh asks for nothing")
	}

	c.Tap("Commit") // of pi, the first row
	c.Has("λ History")
	if q := c.App.Route.Query.Get("rev"); q != log[1].SHA {
		t.Fatalf("History opens at %q", q)
	}
	c.Press("alt+left")
	c.Tap("Deploy failed") // the rail's pi
	c.Has("λ Machines › pi")
}

func TestForgetMachine(t *testing.T) {
	const forget = "DELETE /api/deployments/machines/pi"
	c := tuitest.New(t)
	c.Go("deployments")
	c.Tap("[ Forget ]")
	c.Has("Delete the 2 deployment reports of pi?")
	c.Tap("Cancel")
	if c.Called(forget) != 0 {
		t.Fatal("forgotten in spite of Cancel")
	}
	c.Tap("▸ Forget ◂") // still on it
	c.Tap("[! Forget ]")
	if c.Called(forget) != 1 {
		t.Fatal("the server was not asked to forget it")
	}
	c.Lacks("Deploy failed", "activation script failed")
	c.Has("○ Not reporting  ○ oldbox  ○ pi")
}

func TestRevertFailedDeployment(t *testing.T) {
	const file, fix = "hosts/homeserver/managed.json", "Revert the commit that broke pi"
	c := tuitest.New(t)
	if err := c.Svc.Repo.Discard(t.Context(), []string{"modules/common.nix"}); err != nil { // git reverts in a clean working copy
		t.Fatal(err)
	}
	c.Go("deployments")
	c.Tap(fix)
	c.Has(fix+"?", "“Install rclone on homeserver”")
	c.Tap("Cancel")
	if c.Called("POST /api/revert") != 0 {
		t.Fatal("reverted in spite of Cancel")
	}
	c.Tap(fix)
	c.Tap("Revert and check")
	c.Has("λ Changes")
	if strings.Contains(c.File(file), "rclone") {
		t.Fatalf("not reverted:\n%s", c.File(file))
	}
}

func TestEndFailedTrial(t *testing.T) {
	c := tuitest.New(t)
	dir, log := c.Svc.Repo.Dir, commits(t, c)
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Ada Lovelace", "-c", "user.email=ada@example.invalid"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	trial := git("commit-tree", "-p", log[0].SHA, "-m", "Try another kernel", log[0].SHA+"^{tree}")
	git("push", "-q", "origin", trial+":refs/heads/testing-pi")
	git("fetch", "-q", "origin")
	report(t, c, core.ReportIn{Host: "pi", Commit: trial, Ref: "testing-pi", Status: "failed", Error: "no such device"})

	c.Go("deployments")
	c.Has("no such device", "[ End the trial ]")
	c.Lacks("Revert the commit")
	c.Tap("End the trial")
	c.Has("End the trial on pi?")
	c.Tap("Cancel")
	on := func() string { return strings.Fields(git("ls-remote", "origin", "refs/heads/testing-pi"))[0] }
	if on() != trial {
		t.Fatal("ended in spite of Cancel")
	}
	c.Tap("End the trial")
	c.Tap("[! End the trial ]")
	c.Has("Trial ended")
	if on() != log[0].SHA {
		t.Fatalf("testing-pi is at %s", on())
	}
}

func TestWatchRollout(t *testing.T) {
	c := tuitest.New(t)
	report(t, c, core.ReportIn{Host: "workstation", Phase: "heartbeat", SendsProgress: true})
	c.Go("deployments")
	c.Has("Deploying now", "Waiting") // the last commit is new, and it does not run it
	builds(t, c, 11)
	c.Tap("Refresh")
	c.Has("Rolling out · checking every few seconds", "Deploying now", "0 of 1 machine done", "Building 11 of 40", "linux-6.12", "catching up now", "30%")
	builds(t, c, 31)
	c.Wait("Building 31 of 40") // by itself
	c.Has("70%")
}

func TestDeploymentsError(t *testing.T) {
	c := tuitest.New(t)
	c.Fail("GET /api/deployments", "the disk is full")
	c.Do(func(a *app.App) { a.Overview = nil })
	c.Go("deployments")
	c.Has("Cannot load the deployments", "the disk is full")
	c.Fail("GET /api/deployments", "")
	c.Tap("Try again")
	c.Has("Rollout on main")
}

type cards struct{ *app.App }

func (v cards) Draw(d *ui.Doc) {
	for _, h := range []string{"pi", "workstation", "oldbox"} {
		d.In(h, func() { ops.DeploymentCard(v.App, d, h) })
	}
}

func TestDeploymentCard(t *testing.T) {
	c := tuitest.New(t)
	log := commits(t, c)
	open := func() {
		c.Do(func(a *app.App) {
			a.Views["cards"] = func(a *app.App) app.View { return cards{a} }
			a.Open("cards")
		})
	}
	builds(t, c, 11)
	c.Do(func(a *app.App) { a.LoadDeployments() })
	open()
	c.Has("Runs", "Add the machines", "Deployed", "3 h ago", "⎇ main · 1 behind", "Building 11 of 40", "70% left",
		"Switch of "+log[0].Short+" failed", "The whole log is on the machine: journalctl -u comin", "deploy failed",
		"oldbox has not reported a deployment yet, so what it runs is unknown here.")
	c.Tap("Revert the commit that broke pi")
	c.Has("Revert and check")
	c.Press("esc")
	c.Tap(log[1].Short)
	c.Has("λ History")
	open()
	c.TapNth("Turn on reporting", 1) // the text says it too
	c.Has("Rollout on main")

	// What takes hours to come about.
	open()
	c.HasWith(func(a *app.App) {
		m := a.Deployment("workstation")
		m.Progress, m.Silent, m.SilentAfter, m.Drift = nil, true, 24, "manual"
		m.System = &core.SystemState{Reboot: true}
	}, "No report for", "Runs a system that no deployment made", "A reboot is pending: a deployment changed the kernel, its modules or the initrd")
	c.Go("deployments")
	c.HasWith(func(a *app.App) {
		m := a.Deployment("workstation")
		m.Progress, m.Silent, m.SilentAfter, m.Drift = nil, true, 24, "manual"
	}, "workstation · Silent: No report for", "workstation · Changed by hand: Runs a system that no deployment made")
}
