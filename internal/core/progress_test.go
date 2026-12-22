package core

import (
	"context"
	"errors"
	"testing"
	"time"
)

// step is a progress report of pi for commit c.
func step(c byte, status string, p ProgressIn) ReportIn {
	return ReportIn{Host: "pi", Commit: sha(c), Phase: "progress", Status: status, Generation: "g-" + string(c), Progress: &p}
}

func TestProgressPercent(t *testing.T) {
	for _, c := range []struct {
		status string
		in     ProgressIn
		want   int
	}{
		{"eval", ProgressIn{}, 5},
		{"build", ProgressIn{}, 10},                                                 // Nix has not said yet what it builds
		{"build", ProgressIn{Built: 1, ToBuild: 1}, 10},                             // the only one still builds
		{"build", ProgressIn{Built: 11, ToBuild: 40, ToFetch: 10}, 26},              // 10 of 50 done
		{"build", ProgressIn{Built: 40, ToBuild: 40, Fetched: 10, ToFetch: 10}, 88}, // the last one still builds
		{"build", ProgressIn{Built: 90, ToBuild: 40}, 88},                           // more started than Nix announced
		{"deploy", ProgressIn{Built: 40, ToBuild: 40}, 90},
	} {
		if got := percent(c.status, c.in); got != c.want {
			t.Errorf("%s %+v: %d %%, want %d", c.status, c.in, got, c.want)
		}
	}
}

func TestProgressIsShownUntilTheDeploymentEnds(t *testing.T) {
	ctx := context.Background()
	d := must[*Deployments](t)(OpenDeployments(t.TempDir(), newRepo(t)))
	now := time.Now()
	of := func(at time.Time) *Progress {
		t.Helper()
		ov := must[DeployOverview](t)(d.Overview(ctx, nil, at))
		if len(ov.Machines) == 0 {
			return nil
		}
		p := ov.Machines[0].Progress
		if live, ok := d.Progress(at)["pi"]; ok != (p != nil) || ok && live != *p {
			t.Fatalf("Progress says %+v, the overview %+v", live, p)
		}
		return p
	}

	ok(t, d.Record(ReportIn{Host: "pi", Commit: sha('a'), Status: "done", Generation: "g-a"}, now.Add(-time.Hour)))
	ok(t, d.Record(step('b', "eval", ProgressIn{}), now))
	ok(t, d.Record(step('b', "build", ProgressIn{Built: 3, ToBuild: 9, Fetched: 2, ToFetch: 7, Item: "psysonic-1.2"}), now.Add(time.Minute)))
	p := of(now.Add(time.Minute))
	if p == nil || p.Commit != sha('b') || p.Step != "build" || p.Percent != 30 || p.Built != 3 || p.ToFetch != 7 || p.Item != "psysonic-1.2" || !p.Started.Equal(now.UTC().Truncate(time.Second)) {
		t.Fatalf("while it builds: %+v", p)
	}
	// Progress is not history: what the machine runs and its reports stay as they were.
	if ov := must[DeployOverview](t)(d.Overview(ctx, nil, now)); ov.Machines[0].Commit != sha('a') || len(ov.Machines[0].Reports) != 1 {
		t.Fatalf("the machine: %+v", ov.Machines[0])
	}
	if of(now.Add(time.Minute+progressStale+time.Second)) != nil {
		t.Fatal("a machine that stopped sending progress still shows it")
	}

	// A build is followed by the switch; the deployment's report ends it.
	at := now.Add(2 * time.Minute)
	ok(t, d.Record(ReportIn{Host: "pi", Commit: sha('b'), Phase: "build", Status: "built", Generation: "g-b"}, at))
	if of(at) == nil {
		t.Fatal("the progress ended with the build")
	}
	ok(t, d.Record(ReportIn{Host: "pi", Commit: sha('b'), Status: "done", Generation: "g-b"}, at))
	if p := of(at); p != nil {
		t.Fatalf("after the deployment: %+v", p)
	}
	// One that was on its way when the deployment ended does not bring it back.
	ok(t, d.Record(step('b', "deploy", ProgressIn{}), at.Add(time.Second)))
	if p := of(at.Add(time.Second)); p != nil {
		t.Fatalf("a late progress report: %+v", p)
	}
	// comin builds the same generation again some time after a failure.
	ok(t, d.Record(ReportIn{Host: "pi", Commit: sha('c'), Phase: "build", Status: "failed", Generation: "g-c"}, at))
	ok(t, d.Record(step('c', "build", ProgressIn{}), at.Add(2*progressLate)))
	if of(at.Add(2*progressLate)) == nil {
		t.Fatal("no progress of the second attempt")
	}
	// A heartbeat just before it says nothing about that failure.
	at = at.Add(time.Hour)
	ok(t, d.Record(ReportIn{Host: "pi", Commit: sha('c'), Phase: "build", Status: "failed", Generation: "g-c"}, at))
	ok(t, d.Record(ReportIn{Host: "pi", Phase: "heartbeat"}, at.Add(time.Minute)))
	ok(t, d.Record(step('c', "build", ProgressIn{}), at.Add(time.Minute+time.Second)))
	if of(at.Add(time.Minute+time.Second)) == nil {
		t.Fatal("a heartbeat hid the next attempt")
	}
	// comin says it still deploys until the report of a failed switch, closure
	// included, is sent. It never deploys a generation again by itself.
	at = at.Add(time.Hour)
	ok(t, d.Record(ReportIn{Host: "pi", Commit: sha('d'), Status: "failed", Generation: "g-d"}, at))
	ok(t, d.Record(step('d', "deploy", ProgressIn{}), at.Add(2*progressLate)))
	if p := of(at.Add(2 * progressLate)); p != nil {
		t.Fatalf("a failed switch goes on: %+v", p)
	}
	// The report of a build cancelled for a newer commit ends only its own progress.
	ok(t, d.Record(step('f', "eval", ProgressIn{}), at.Add(time.Minute)))
	ok(t, d.Record(ReportIn{Host: "pi", Commit: sha('e'), Phase: "build", Status: "failed", Generation: "g-e"}, at.Add(time.Minute)))
	if p := of(at.Add(time.Minute)); p == nil || p.Commit != sha('f') {
		t.Fatalf("the newer commit's progress: %+v", p)
	}
}

func TestProgressIsValidated(t *testing.T) {
	d := must[*Deployments](t)(OpenDeployments(t.TempDir(), newRepo(t)))
	noCounts, noCommit := step('a', "build", ProgressIn{}), step('a', "build", ProgressIn{})
	noCounts.Progress, noCommit.Commit = nil, ""
	for name, in := range map[string]ReportIn{
		"status":    step('a', "done", ProgressIn{}),
		"negative":  step('a', "build", ProgressIn{Built: -1}),
		"too many":  step('a', "build", ProgressIn{ToFetch: maxProgressItems + 1}),
		"item":      step('a', "build", ProgressIn{Item: "<b>\n"}),
		"no counts": noCounts,
		"no commit": noCommit,
	} {
		if err := d.Record(in, time.Now()); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
	if p := d.Progress(time.Now()); len(p) != 0 {
		t.Fatalf("kept %+v", p)
	}
}

// A long build is under way, not dropped: athena compiles its kernel for hours.
func TestMachineThatBuildsForHoursIsNotStalled(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)
	write(t, r, "flake.nix", "0\n")
	old := commitAll(t, r, "deployed")
	write(t, r, "flake.nix", "1\n")
	tip := commitAll(t, r, "a new kernel")
	d := must[*Deployments](t)(OpenDeployments(t.TempDir(), r))
	now := time.Now().Add(4 * time.Hour)
	ok(t, d.Record(ReportIn{Host: "pi", Commit: old, Ref: "origin/main", Status: "done"}, now.Add(-5*time.Hour)))
	ok(t, d.Record(ReportIn{Host: "pi", Phase: "heartbeat", SilentAfter: 2, SendsProgress: true}, now))
	pi := func() MachineDeployment {
		t.Helper()
		return must[DeployOverview](t)(d.Overview(ctx, fleet("pi"), now)).Machines[0]
	}
	if m := pi(); m.State != "stalled" || !m.SendsProgress {
		t.Fatalf("without progress: %+v", m)
	}
	in := step('a', "build", ProgressIn{Built: 1, ToBuild: 1, Item: "linux-6.18.60"})
	in.Commit = old
	ok(t, d.Record(in, now))
	if m := pi(); m.State != "stalled" {
		t.Fatalf("while it builds another commit: %+v", m)
	}
	in.Commit = tip
	ok(t, d.Record(in, now))
	if m := pi(); m.State != "behind" || m.Progress == nil {
		t.Fatalf("while it builds the tip: %+v", m)
	}
	// Nor is it said to lag, until it stops building.
	lags := func(at time.Time) (string, int) {
		ov := must[DeployOverview](t)(d.Overview(ctx, fleet("pi"), at))
		return insightByID(Insights(fleet("pi"), ov.Machines, nil, nil, at), "deploy-behind").ID, len(deployEvents(fleet("pi"), ov, at))
	}
	if id, n := lags(now); id != "" || n != 0 {
		t.Fatalf("while it builds: insight %q, %d notifications", id, n)
	}
	d.progress = map[string]Progress{}
	d.reports["pi"][0].Commit, d.live["pi"] = old, liveState{Seen: now, Beat: now, SilentAfter: 2, StalledAfter: ip(0)}
	if id, n := lags(now); id == "" || n != 1 {
		t.Fatalf("once it stops: insight %q, %d notifications", id, n)
	}
}

// Only machines that report otherwise can have progress: with the shared
// token a machine could invent any number of names.
func TestProgressOfUnknownAndForgottenMachines(t *testing.T) {
	d := must[*Deployments](t)(OpenDeployments(t.TempDir(), newRepo(t)))
	now := time.Now()
	ok(t, d.Record(step('a', "eval", ProgressIn{}), now))
	if p := d.Progress(now); len(p) != 0 {
		t.Fatalf("progress of a machine that never reported: %+v", p)
	}
	ok(t, d.Record(ReportIn{Host: "pi", Phase: "heartbeat"}, now))
	ok(t, d.Record(step('a', "eval", ProgressIn{}), now))
	if p := d.Progress(now); len(p) != 1 {
		t.Fatalf("progress after a heartbeat: %+v", p)
	}
	ok(t, d.Forget("pi"))
	if p := d.Progress(now); len(p) != 0 {
		t.Fatalf("progress of a forgotten machine: %+v", p)
	}
}
