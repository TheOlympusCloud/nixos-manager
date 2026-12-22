package mcpserver

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func TestDeploymentsTool(t *testing.T) {
	cs, svc := session(t)
	var ov core.DeployOverview
	if res := call(t, cs, "deployments", nil, &ov); res.IsError || ov.Reporting || len(ov.Machines) != 0 {
		t.Fatalf("without reports: %s %+v", text(res), ov)
	}
	d, err := core.OpenDeployments(t.TempDir(), svc.Repo)
	if err != nil {
		t.Fatal(err)
	}
	svc.Deploys = d
	sha := strings.Repeat("c", 40)
	if err := d.Record(core.ReportIn{Host: "pi", Commit: sha, Status: "failed", Error: "switch-to-configuration failed"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if res := call(t, cs, "deployments", nil, &ov); res.IsError || !ov.Reporting || len(ov.Machines) != 1 {
		t.Fatalf("with a report: %s %+v", text(res), ov)
	}
	if m := ov.Machines[0]; m.Host != "pi" || m.State != "failed" || m.Failure == nil || m.Failure.Error != "switch-to-configuration failed" {
		t.Fatalf("pi: %+v", m)
	}
}

func TestDependencyTools(t *testing.T) {
	cs, svc := session(t)
	d, err := core.OpenDeployments(t.TempDir(), svc.Repo)
	if err != nil {
		t.Fatal(err)
	}
	svc.Deploys = d
	store := func(c byte, name string) string { return "/nix/store/" + strings.Repeat(string(c), 32) + "-" + name }
	pi, nas := store('a', "nixos-system-pi"), store('b', "nixos-system-nas")
	for host, sys := range map[string]string{"pi": pi, "nas": nas} {
		if err := d.Record(core.ReportIn{Host: host, Phase: "heartbeat", Current: sys, SendsClosure: true}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	var md struct {
		State   string
		Count   int
		Matches []core.DepEntry
		More    int
	}
	if res := call(t, cs, "machine_dependencies", map[string]any{"host": "pi"}, &md); res.IsError || md.State != "waiting" || md.Count != 0 {
		t.Fatalf("before the closure: %s %+v", text(res), md)
	}
	bash, glibc := store('c', "bash-5.2p37"), store('d', "glibc-2.40-66")
	if err := d.RecordClosure("pi", pi, core.ClosureIn{Paths: []core.ClosurePath{{Path: pi, Refs: []int{1}}, {Path: bash, Refs: []int{2}}, {Path: glibc}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := d.RecordClosure("nas", nas, core.ClosureIn{Paths: []core.ClosurePath{{Path: nas, Refs: []int{1}}, {Path: store('f', "bash-5.3p3")}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if res := call(t, cs, "machine_dependencies", map[string]any{"host": "pi", "name": "glibc"}, &md); res.IsError || md.State != "ready" || md.Count != 3 || len(md.Matches) != 1 ||
		strings.Join(md.Matches[0].Why, " ") != "nixos-system-pi bash-5.2p37 glibc-2.40-66" {
		t.Fatalf("glibc on pi: %s %+v", text(res), md)
	}
	if res := call(t, cs, "machine_dependencies", map[string]any{"host": "../pi"}, nil); !res.IsError {
		t.Fatal("an invalid host is an error")
	}
	var f struct {
		Hosts []core.FleetDepsHost
		Rows  []core.DepRow
		Total int
	}
	if res := call(t, cs, "fleet_dependencies", map[string]any{"differs": true}, &f); res.IsError || f.Total != 1 || len(f.Rows) != 1 || f.Rows[0].Name != "bash" || len(f.Hosts) != 2 {
		t.Fatalf("differing: %s %+v", text(res), f)
	}
	if res := call(t, cs, "fleet_dependencies", map[string]any{"name": "GLI"}, &f); res.IsError || f.Total != 1 || f.Rows[0].Name != "glibc" {
		t.Fatalf("glibc: %s %+v", text(res), f)
	}
}

// Three machines with 20 failed reports each, every log 3 KB: deployments stays
// well under the 20 KB a client may cut a result at, and host picks one.
func TestDeploymentsFits(t *testing.T) {
	cs, svc := session(t)
	d, err := core.OpenDeployments(t.TempDir(), svc.Repo)
	if err != nil {
		t.Fatal(err)
	}
	svc.Deploys = d
	var log strings.Builder
	for i := range 60 { // 3 KB in 60 lines, as Nix prints a build log
		fmt.Fprintf(&log, "       > foo-%02d.c:%03d: error: 'bar' is undeclared\n", i, i)
	}
	if n := log.Len(); n < 3000 || n > 3100 {
		t.Fatalf("a log of %d bytes", n)
	}
	at := time.Now().Add(-time.Hour)
	for _, host := range []string{"ares", "athena", "hades"} {
		for i := range 20 {
			r := core.ReportIn{Host: host, Commit: fmt.Sprintf("%040x", i), Phase: "build", Status: "failed", Error: fmt.Sprintf("report %d\n%s", i, log.String())}
			if err := d.Record(r, at.Add(time.Duration(i)*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	res := call(t, cs, "deployments", nil, nil)
	if n := len(text(res)); res.IsError || n > 15000 {
		t.Fatalf("%d bytes: %.300s", n, text(res))
	}
	var ov core.DeployOverview
	call(t, cs, "deployments", nil, &ov)
	if f := ov.Machines[2].Failure; f == nil || strings.Count(f.Error, "\n") != 39 || !strings.HasPrefix(f.Error, "       > foo-20.c") || !strings.HasSuffix(f.Error, "foo-59.c:059: error: 'bar' is undeclared") {
		t.Fatalf("one of all machines' failure log: %+v", f)
	}
	call(t, cs, "deployments", map[string]any{"host": "hades", "history": 5}, &ov)
	if len(ov.Machines) != 1 || ov.Machines[0].Host != "hades" || len(ov.Machines[0].Reports) != 5 {
		t.Fatalf("hades: %+v", ov.Machines)
	}
	m := ov.Machines[0]
	if f := m.Failure; f == nil || !strings.HasPrefix(f.Error, "report 19\n       > foo-00.c") || !strings.HasSuffix(f.Error, "foo-59.c:059: error: 'bar' is undeclared\n") {
		t.Fatalf("failure log: %+v", f)
	}
	if e := m.Reports[1].Error; strings.Contains(e, "\n") || !strings.Contains(e, "foo-59") {
		t.Fatalf("an older report's error: %q", e)
	}
	if res := call(t, cs, "deployments", map[string]any{"host": "zeus"}, nil); !res.IsError {
		t.Fatal("an unknown machine is an error")
	}
}
