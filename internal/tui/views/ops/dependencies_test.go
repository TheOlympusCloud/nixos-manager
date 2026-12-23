package ops_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

// installed has a machine report the packages of its system.
func installed(t *testing.T, c *tuitest.Console, host string, names ...string) {
	t.Helper()
	at := func(i int, name string) string { return fmt.Sprintf("/nix/store/%032d-%s", i, name) }
	system := core.ClosurePath{Path: at(0, "nixos-system-"+host+"-26.05")}
	paths := []core.ClosurePath{}
	for i, n := range names {
		system.Refs = append(system.Refs, i+1)
		paths = append(paths, core.ClosurePath{Path: at(i+1, n)})
	}
	report(t, c, core.ReportIn{Host: host, Phase: "heartbeat", SendsClosure: true, Current: system.Path, Booted: system.Path, Profile: system.Path})
	if err := c.Svc.Deploys.RecordClosure(host, system.Path, core.ClosureIn{Paths: append([]core.ClosurePath{system}, paths...)}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestDependencies(t *testing.T) {
	c := tuitest.New(t)
	c.Go("dependencies")
	c.Has("No machine has sent what it has installed yet", "homeserver", "oldbox")
	c.Tap("[ Deployments ]")
	c.Has("λ Deployments")

	installed(t, c, "homeserver", "bash-5.2p37", "glibc-2.40-66")
	installed(t, c, "workstation", "bash-5.3p1", "glibc-2.40-66", "firefox-140.1")
	c.Go("dependencies")
	c.Has("3 dependencies across 2 machines · no tree from oldbox, pi", "≠ bash      5.2p37", "5.3p1", "firefox", "1/2", "2/2")

	c.Tap("Why there is no tree from oldbox, pi")
	c.Has("oldbox does not report to this console.", "pi's report module is older")

	c.Tap("Versions differ")
	c.Has("1 dependency across 2 machines", "bash")
	c.Lacks("glibc")
	c.Tap("Versions differ")

	c.Tap("firefox") // only on workstation
	c.Has("λ Machines › workstation")
	if r := c.App.Route; strings.Join(r.Parts, "/") != "workstation/dependencies" || r.Query.Get("q") != "firefox" {
		t.Fatalf("opens %+v", r)
	}
	c.Press("alt+left")
	c.Tap("glibc")
	c.Has("glibc on…")
	c.Tap("homeserver  2.40-66")
	c.Has("λ Machines › homeserver")

	c.Go("dependencies?q=fire")
	c.Has("1 dependency across", "firefox")
	c.Lacks("glibc")
	c.Press("/")
	c.Type("zz")
	c.Has("Nothing matches “firezz”.")
}

func TestDependenciesError(t *testing.T) {
	c := tuitest.New(t)
	installed(t, c, "homeserver", "bash-5.2p37")
	c.Fail("GET /api/dependencies", "the disk is full")
	c.Go("dependencies")
	c.Has("Cannot load the fleet's dependencies", "the disk is full")
	c.Fail("GET /api/dependencies", "")
	c.Tap("Try again")
	c.Has("1 dependency across 1 machine · no tree from oldbox, pi, workstation", "bash")
}

// Many machines with many packages: the columns that do not fit come in turns.
func TestManyDependencies(t *testing.T) {
	c := tuitest.NewSized(t, 100, 30)
	names := make([]string, 700)
	for i := range names {
		names[i] = fmt.Sprintf("x%03d-with-a-long-name-for-a-package-1.2.%d", i, i)
	}
	for _, h := range []string{"homeserver", "workstation", "pi", "oldbox"} {
		installed(t, c, h, append(names, "zwide-20260101-unstable-1234567")...)
	}
	c.Go("dependencies")
	c.Has("701 dependencies across 4 machines", "machines 1 to 3 of 4")
	c.Lacks("x299-with")
	c.Tap("[ › ]")
	c.Has("machines 4 to 4 of 4")
	c.Tap("[ ‹ ]")
	c.Has("machines 1 to 3 of 4")
	c.Press("enter") // it has the focus still, and goes round
	c.Has("machines 2 to 4 of 4")
	c.Press("end")
	c.Has("300 of 701 shown")
	c.Tap("Show 300 more")
	c.Has("See why a machine has x30")
	c.Press("end")
	c.Tap("Show 101 more")
	c.Press("end")
	c.Has("zwide")
	c.Lacks("shown", "more")
}
