package machine_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func store(c, name string) string { return "/nix/store/" + strings.Repeat(c, 32) + "-" + name }

// homeserver's system uses bash and hello, both on glibc.
var closure = []core.ClosurePath{
	{Path: store("a", "nixos-system-homeserver-26.05"), NarSize: 10, Refs: []int{1, 2}},
	{Path: store("b", "bash-5.2p37"), NarSize: 200, Refs: []int{3}},
	{Path: store("c", "hello-2.12.2"), NarSize: 30000, Refs: []int{3}},
	{Path: store("d", "glibc-2.40-66"), NarSize: 40000000, Refs: []int{4}},
	{Path: store("f", "xgcc-14.3.0-libgcc"), NarSize: 400000},
}

// installed reports what homeserver has, its system first.
func installed(c *tuitest.Console, paths []core.ClosurePath) {
	c.T.Helper()
	now := time.Now()
	if err := c.Svc.Deploys.Record(core.ReportIn{Host: "homeserver", Phase: "heartbeat", Current: paths[0].Path, SendsClosure: true}, now); err != nil {
		c.T.Fatal(err)
	}
	if err := c.Svc.Deploys.RecordClosure("homeserver", paths[0].Path, core.ClosureIn{Paths: paths}, now); err != nil {
		c.T.Fatal(err)
	}
}

func TestDependencies(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	installed(c, closure)
	c.Go("machines/homeserver/dependencies")
	c.Has("nixos-system-homeserver-26.05 · 5 store paths · 38.6 MiB", "▸ bash 5.2p37", "▸ hello 2.12.2")
	c.Lacks("glibc")

	c.Tap("hello 2.12.2")
	c.Has("╭─ hello ─", "29.3 KiB", "Used by 1", "glibc-2.40-66")
	c.Press("enter") // it is selected: this opens it
	c.Has("▾ hello 2.12.2", "▸ glibc 2.40-66")
	c.Press("left")
	c.Has("▸ hello 2.12.2")
	c.Press("right")
	c.Has("▾ hello 2.12.2")

	c.Tap("Find a package")
	c.Type("gcc")
	c.Tap("xgcc-14.3.0-libgcc")
	c.Has("╭─ xgcc ─", "nixos-system-homeserver-26.05 › bash-5.2p37 ›", "glibc-2.40-66 › xgcc-14.3.0-libgcc", "▾ bash 5.2p37", "nothing")
	c.Tap("glibc-2.40-66")
	c.Has("╭─ glibc ─", "Used by 2")
	c.Tap("gcc") // in the search
	c.Press("ctrl+u")
	c.Type("emacs")
	c.Has("Nothing on homeserver is called “emacs”.")

	n := c.Called("GET /api/hosts/homeserver/dependencies")
	c.Tap("Refresh")
	if c.Called("GET /api/hosts/homeserver/dependencies") != n+1 {
		t.Error("Refresh did not read it again")
	}

	// From the fleet's table; and it has switched since it sent the tree.
	if err := c.Svc.Deploys.Record(core.ReportIn{Host: "homeserver", Phase: "heartbeat", Current: store("g", "nixos-system-homeserver-26.05"), SendsClosure: true}, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.Go("machines/homeserver/dependencies?q=hello")
	c.Tap("Refresh")
	c.Has("╭─ hello ─", "homeserver now runs another system; its tree arrives with its next report.")
}

func TestNoDependencies(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/homeserver/dependencies")
	c.Has("No dependency tree for homeserver", "homeserver's report module is older")
	installed(c, closure)
	c.Tap("Check again")
	c.Has("▸ bash 5.2p37")

	c.Go("machines/workstation/dependencies")
	c.Has("No dependency tree for workstation")
}

// The tree scrolls to what is picked in the search.
func TestDependenciesScroll(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 140, 40)
	paths := []core.ClosurePath{{Path: store("a", "nixos-system-homeserver-26.05")}}
	for i := range 60 {
		paths[0].Refs = append(paths[0].Refs, i+1)
		paths = append(paths, core.ClosurePath{Path: store("b", fmt.Sprintf("part%02d-1.0", i))})
	}
	installed(c, paths)
	c.Go("machines/homeserver/dependencies")
	c.Has("· part00 1.0")
	c.Lacks("part50")
	c.Tap("Find a package")
	c.Type("part50")
	c.Tap("part50-1.0")
	c.Has("· part50 1.0")
	c.Lacks("· part00 1.0")
}
