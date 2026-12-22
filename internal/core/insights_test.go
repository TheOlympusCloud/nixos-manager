package core

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func managed(name string) *string { p := "hosts/" + name + "/managed.json"; return &p }
func bp(b bool) *bool             { return &b }
func sp(s string) *string         { return &s }
func ip(n int) *int               { return &n }

func insightByID(in []Insight, id string) Insight {
	for _, x := range in {
		if x.ID == id {
			return x
		}
	}
	return Insight{}
}

func TestInsights(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	day := int64(24 * 3600)
	m := &Model{
		Hosts: []Host{
			{Name: "broken", Error: "error: infinite recursion encountered"},
			{Name: "pi", ManagedFile: managed("pi"), Ports: Ports{Firewall: false},
				Packages: []Package{{Name: "git", Files: []string{"modules/common.nix"}}},
				Checks:   Checks{SSH: true, SSHPasswordAuthentication: bp(true), SSHPermitRootLogin: sp("yes")}},
			{Name: "server", ManagedFile: managed("server"), ManagedVersion: 1, Ports: Ports{Firewall: true},
				Packages: []Package{{Name: "git", Files: []string{"modules/common.nix"}}, {Name: "htop", Files: []string{"modules/common.nix"}}},
				Checks:   Checks{SSH: true, SSHPasswordAuthentication: bp(false), SSHPermitRootLogin: sp("no"), Fail2ban: true, AutoGC: true, AutoOptimise: true}},
			{Name: "laptop", Ports: Ports{Firewall: true},
				Packages: []Package{{Name: "git", Files: []string{"modules/common.nix"}}, {Name: "htop", Files: []string{"modules/common.nix"}}, {Name: "nano", Files: []string{"nixos"}}},
				Checks:   Checks{AutoGC: true, AutoOptimise: true}},
		},
		Inputs: []Input{
			{Name: "nixpkgs", LastModified: now.Unix() - 75*day},
			{Name: "home-manager", LastModified: now.Unix() - 40*day},
			{Name: "comin", LastModified: now.Unix() - 3*day},
			{Name: "lanzaboote", Pinned: "v1.2.0", LastModified: now.Unix() - 86*day},
		},
	}
	got := Insights(m, nil, nil, nil, now)
	byID := map[string]Insight{}
	for _, in := range got {
		byID[in.ID] = in
	}
	for id, sev := range map[string]string{
		"eval-error":             "error",
		"firewall-off":           "warning",
		"ssh-password":           "warning",
		"ssh-root-login":         "warning",
		"ssh-no-fail2ban":        "info",
		"no-auto-gc":             "info",
		"no-store-optimise":      "info",
		"input-old:nixpkgs":      "warning",
		"input-old:home-manager": "info",
		"input-old:lanzaboote":   "info",
		"not-managed":            "info",
		"managed-old":            "warning",
		"missing-package:htop":   "info",
	} {
		in, ok := byID[id]
		if !ok {
			t.Errorf("missing insight %s (got %v)", id, ids(got))
			continue
		}
		if in.Severity != sev {
			t.Errorf("%s: severity %s, want %s", id, in.Severity, sev)
		}
	}
	// pi reports no version (0): only a machine that says 1 has the first managed.nix.
	if in := byID["managed-old"]; strings.Join(in.Hosts, ",") != "server" || in.Link != "#/machines/server/packages" {
		t.Errorf("managed-old insight %+v", in)
	}
	if _, ok := byID["input-old:comin"]; ok {
		t.Error("a fresh input reported as old")
	}
	if got[0].Severity != "error" || got[len(got)-1].Severity != "info" {
		t.Errorf("insights not ordered by severity: %v", ids(got))
	}
	if in := byID["ssh-password"]; len(in.Hosts) != 1 || in.Hosts[0] != "pi" || in.Fix == nil || strings.Join(in.Fix.Settings[0].Path, ".") != "services.openssh.settings.PasswordAuthentication" || in.Fix.Settings[0].Value != false {
		t.Errorf("ssh-password insight %+v", in)
	}
	if in := byID["ssh-password"]; len(in.NoSSHKey) != 1 || in.NoSSHKey[0] != "pi" {
		t.Errorf("pi's key count is unknown, so the fix must warn about it: %v", in.NoSSHKey)
	}
	m.Hosts[1].Checks.SSHUserKeys = ip(2)
	if in := insightByID(Insights(m, nil, nil, nil, now), "ssh-password"); in.NoSSHKey != nil {
		t.Errorf("pi has keys now: %v", in.NoSSHKey)
	}
	if in := byID["no-auto-gc"]; len(in.Hosts) != 1 || in.Hosts[0] != "pi" || len(in.Fix.Settings) != 3 {
		t.Errorf("gc insight should only list pi (server and laptop collect garbage) and set gc fully: %+v", in)
	}
	// An update of an input flake.nix pins to a release gives the same revision.
	if in := byID["input-old:lanzaboote"]; in.Fix != nil || !strings.Contains(in.Detail, "v1.2.0") {
		t.Errorf("a pinned input: %+v", in)
	}
	if in := byID["input-old:nixpkgs"]; in.Fix == nil || in.Fix.UpdateInput != "nixpkgs" {
		t.Errorf("an old input should offer an update: %+v", in)
	}
	if in := byID["missing-package:htop"]; len(in.Hosts) != 1 || in.Hosts[0] != "pi" {
		t.Errorf("htop is on every machine but pi: %+v", in)
	}
	if _, ok := byID["missing-package:nano"]; ok {
		t.Error("NixOS default packages are not a consistency issue")
	}
	if len(Insights(&Model{}, nil, nil, nil, now)) != 0 {
		t.Error("an empty fleet has nothing to report")
	}
}

func ids(in []Insight) []string {
	out := make([]string, len(in))
	for i, x := range in {
		out[i] = x.ID
	}
	return out
}

func TestReleaseInsights(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	fleet := func(releases ...string) *Model {
		m := &Model{}
		for i, r := range releases {
			m.Hosts = append(m.Hosts, Host{Name: string(rune('a' + i)), Release: r, Ports: Ports{Firewall: true},
				Checks: Checks{AutoGC: true, AutoOptimise: true, Comin: true}, ManagedFile: managed("x")})
		}
		return m
	}
	byID := func(m *Model, at time.Time) map[string]Insight {
		out := map[string]Insight{}
		for _, in := range Insights(m, nil, nil, nil, at) {
			out[in.ID] = in
		}
		return out
	}

	got := byID(fleet("26.05", "26.05", "25.05", "26.11pre-git"), now)
	if in, ok := got["release-eol"]; !ok || in.Severity != "warning" || strings.Join(in.Hosts, ",") != "c" {
		t.Errorf("25.05 ended on 2025-12-31, so only c is unsupported: %+v", in)
	}
	if in := byID(fleet("25.11", "25.05"), now)["release-eol"]; in.Title != "NixOS 25.11 and 25.05 no longer get security updates" {
		t.Errorf("title %q", in.Title)
	}
	if in, ok := got["release-mixed"]; !ok || in.Severity != "info" || strings.Join(in.Hosts, ",") != "a,b,c" {
		t.Errorf("all but the newest release should be listed: %+v", in)
	}
	// 26.05 is supported until the end of 2026: a heads-up in December, nothing before.
	if in := byID(fleet("26.05"), time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))["release-eol-soon"]; len(in.Hosts) != 1 || in.Severity != "info" {
		t.Errorf("26.05 ends this month: %+v", in)
	}
	if got := byID(fleet("26.05", "26.05", ""), now); len(got) != 0 {
		t.Errorf("one supported release (and an unknown one) is healthy: %v", got)
	}

	// Inputs that follow a release branch whose support ended, unless the
	// machines' own release already says it.
	m := fleet("26.05", "25.05")
	m.Inputs = []Input{
		{Name: "nixpkgs", URL: "github:NixOS/nixpkgs/nixos-25.05", LastModified: now.Unix()},
		{Name: "home-manager", URL: "github:nix-community/home-manager/release-24.11", LastModified: now.Unix()},
		{Name: "stable", URL: "git+https://git.example/nixpkgs?ref=nixos-26.05-small", LastModified: now.Unix()}, // supported
		{Name: "darwin", URL: "github:NixOS/nixpkgs/nixpkgs-24.05-darwin", LastModified: now.Unix()},
		{Name: "unstable", URL: "github:NixOS/nixpkgs/nixos-unstable", LastModified: now.Unix()},
		{Name: "pinned", URL: "github:owner/repo/release-29.05", LastModified: now.Unix()},
	}
	got = byID(m, now)
	if in := got["input-eol:home-manager"]; in.Severity != "warning" || in.Title != "home-manager follows release-24.11, which no longer gets updates" || len(in.Hosts) != 0 {
		t.Errorf("home-manager: %+v", in)
	}
	if in := got["input-eol:darwin"]; in.Title != "darwin follows nixpkgs-24.05-darwin, which no longer gets updates" {
		t.Errorf("darwin: %+v", in)
	}
	for _, id := range []string{"input-eol:nixpkgs", "input-eol:stable", "input-eol:unstable", "input-eol:pinned"} {
		if in, ok := got[id]; ok {
			t.Errorf("%s: %+v", id, in)
		}
	}
}

func TestDeployInsights(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	m := &Model{Hosts: []Host{{Name: "web"}, {Name: "pi"}, {Name: "nas"}, {Name: "new"}, {Name: "off"}, {Name: "fresh"}, {Name: "quiet"}, {Name: "old"}, {Name: "box"}}}
	rep := []DeployReport{{At: now}}
	deploys := []MachineDeployment{
		{Host: "web", State: "current", Reports: rep, Heartbeats: true},
		{Host: "pi", State: "failed", Commit: strings.Repeat("a", 40), Reports: rep, Heartbeats: true,
			Failure: &DeployReport{Commit: strings.Repeat("b", 40), Phase: "build", Status: "failed", Error: "cc a.c\ncc b.c\nerror: attribute 'foo' missing\nerror: 1 dependency"}},
		{Host: "nas", State: "behind", Behind: 2, BehindSince: now.Add(-2 * time.Hour), Reports: rep, Heartbeats: true},
		{Host: "fresh", State: "behind", Behind: 1, BehindSince: now.Add(-10 * time.Minute), Reports: rep, Heartbeats: true},
		{Host: "new", State: "never", Reports: []DeployReport{}},
		// Behind because it is off: silent says it, behind would only repeat it.
		{Host: "off", State: "behind", Behind: 3, BehindSince: now.Add(-9 * time.Hour), Silent: true, Reports: rep, Heartbeats: true},
		{Host: "quiet", State: "current", Silent: true, Reports: rep, Heartbeats: true},                          // up to date, but gone quiet
		{Host: "old", State: "current", Reports: rep, SharedToken: true},                                         // an older report module: no heartbeats, the shared token
		{Host: "box", State: "never", Reports: []DeployReport{}, LastSeen: now, Heartbeats: true},                // set up, nothing deployed since
		{Host: "gone", State: "failed", Failure: &DeployReport{Status: "failed"}, Reports: rep, Drift: "manual"}, // not in the fleet
		{Host: "hand", State: "current", Reports: rep, Heartbeats: true, Commit: strings.Repeat("c", 40), Drift: "manual", System: &SystemState{Reboot: true}},
		{Host: "half", State: "current", Reports: rep, Heartbeats: true, Commit: strings.Repeat("c", 40), Drift: "unfinished"},
		{Host: "tablet", State: "current", Reports: rep, Heartbeats: true, Commit: strings.Repeat("c", 40), Drift: "restart"},
	}
	m.Hosts = append(m.Hosts, Host{Name: "hand"}, Host{Name: "half"}, Host{Name: "tablet"})
	got := Insights(m, deploys, nil, nil, now)
	f := insightByID(got, "deploy-failed:pi")
	if f.Severity != "error" || f.Link != "#/deployments" || f.Title != "pi failed to build bbbbbbb" ||
		!strings.HasPrefix(f.Detail, "error: attribute 'foo' missing… ") || !strings.Contains(f.Detail, "still runs aaaaaaa") {
		t.Errorf("deploy-failed: %+v", f)
	}
	if e := deployEvents(m, DeployOverview{Machines: deploys[1:2]}, now); len(e) != 1 || e[0].Message != "error: attribute 'foo' missing It still runs aaaaaaa." {
		t.Errorf("the notification of the same failure: %+v", e)
	}
	if b := insightByID(got, "deploy-behind"); b.Severity != "warning" || strings.Join(b.Hosts, ",") != "nas" {
		t.Errorf("deploy-behind: %+v", b)
	}
	if s := insightByID(got, "deploy-silent"); s.Severity != "warning" || strings.Join(s.Hosts, ",") != "off,quiet" || s.Title != "off and quiet have stopped reporting" {
		t.Errorf("deploy-silent: %+v", s)
	}
	if h := insightByID(got, "drift-manual"); h.Severity != "warning" || strings.Join(h.Hosts, ",") != "hand" || h.Title != "hand runs a system no deployment made" {
		t.Errorf("drift-manual: %+v", h)
	}
	if h := insightByID(got, "drift-unfinished"); h.Severity != "warning" || strings.Join(h.Hosts, ",") != "half" || h.Title != "half did not finish switching" {
		t.Errorf("drift-unfinished: %+v", h)
	}
	if h := insightByID(got, "restart-pending"); h.Severity != "info" || strings.Join(h.Hosts, ",") != "tablet" || h.Title != "tablet runs the deployed system after a restart" {
		t.Errorf("restart-pending: %+v", h)
	}
	if h := insightByID(got, "reboot-pending"); h.Severity != "info" || strings.Join(h.Hosts, ",") != "hand" || h.Title != "hand needs a reboot" {
		t.Errorf("reboot-pending: %+v", h)
	}
	if h := insightByID(got, "deploy-shared-token"); h.Severity != "warning" || strings.Join(h.Hosts, ",") != "old" || h.Title != "old reports with the shared token" {
		t.Errorf("deploy-shared-token: %+v", h)
	}
	if h := insightByID(got, "deploy-no-heartbeat"); h.Severity != "info" || strings.Join(h.Hosts, ",") != "old" || h.Title != "old sends no heartbeats" {
		t.Errorf("deploy-no-heartbeat: %+v", h)
	}
	if n := insightByID(got, "deploy-never"); n.Severity != "info" || strings.Join(n.Hosts, ",") != "new" || n.Title != "new has never reported a deployment" {
		t.Errorf("deploy-never: %+v", n)
	}
	if g := insightByID(got, "deploy-failed:gone"); g.ID != "" {
		t.Errorf("a machine outside the fleet got a finding: %+v", g)
	}
	// Nobody reports yet: machines that never reported are not news.
	quiet := []MachineDeployment{{Host: "new", State: "never", Reports: []DeployReport{}}}
	if s := insightByID(Insights(m, quiet, nil, nil, now), "deploy-never"); s.ID != "" {
		t.Errorf("deploy-never without reporting: %+v", s)
	}
}

func TestFailureLog(t *testing.T) {
	long := "cc 0\ncc 1\ncc 2\ncc 3\nerror: builder for 'x' failed\nerror: 1 dependency\nerror: 2 dependencies\n\ncomin says no\n"
	for _, c := range []struct {
		log  string
		n    int
		want string
	}{
		{long, 1, "error: builder for 'x' failed"},
		{long, 4, "cc 3\nerror: builder for 'x' failed\nerror: 1 dependency\nerror: 2 dependencies"},
		{long, 40, strings.TrimRight(long, "\n")},
		{"starting\nwarning: the following units failed: a.service\nstatus\n\nfailed units on this machine: a.service, old.service\n\nexit status 4", 1, "warning: the following units failed: a.service"},
		{"starting\nActivation script snippet 'agenix' failed (1)\n\nfailed units on this machine: old.service\n\nexit status 2", 1, "Activation script snippet 'agenix' failed (1)"},
		{"starting\n\nfailed units on this machine: old.service\n\nexit status 2", 1, "exit status 2"},
		{"a\nb\nc", 2, "b\nc"}, // nothing says what failed: the end
		{"", 1, ""},
	} {
		if got := FailureLog(c.log, c.n); got != c.want {
			t.Errorf("%d lines of %q: %q, want %q", c.n, c.log, got, c.want)
		}
	}
}

// Pushes only deploy machines whose comin pulls the repository this console pushes to.
func TestCominInsights(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	repo := "https://forgejo.home.lan/pablo/nixos-config.git"
	host := func(name string, comin bool, remotes ...string) Host {
		return Host{Name: name, ManagedFile: managed(name), Ports: Ports{Firewall: true},
			Checks: Checks{AutoGC: true, AutoOptimise: true, Comin: comin, CominRemotes: remotes}}
	}
	m := &Model{Hosts: []Host{
		host("same", true, repo),
		host("same-over-ssh", true, "ssh://git@Forgejo.home.lan:2222/pablo/nixos-config"),
		host("other", true, "https://github.com/someone/dotfiles.git"),
		host("off", false),
		{Name: "broken", Error: "boom"},
	}}
	got := map[string]Insight{}
	for _, in := range Insights(m, nil, []string{"git@forgejo.home.lan:pablo/nixos-config.git"}, nil, now) {
		got[in.ID] = in
	}
	if in := got["no-comin"]; strings.Join(in.Hosts, ",") != "off" || in.Severity != "warning" {
		t.Errorf("no-comin: %+v", in)
	}
	if in := got["comin-other-repo"]; strings.Join(in.Hosts, ",") != "other" || !strings.Contains(in.Detail, "github.com/someone/dotfiles") {
		t.Errorf("comin-other-repo: %+v", in)
	}
	for _, in := range Insights(m, nil, nil, nil, now) {
		if in.ID == "comin-other-repo" {
			t.Error("without a remote there is nothing to compare with")
		}
	}
}

// The last commit of the branch comin deploys shows until it passed a check.
func TestUncheckedCommitInsight(t *testing.T) {
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	sha := strings.Repeat("ab", 20)
	at := func(state, job string) Insight {
		return insightByID(Insights(&Model{}, nil, nil, &CommitCheck{Branch: "main", Commit: sha, Subject: "pi: add htop", State: state, Job: job}, now), "unchecked-commit")
	}
	in := at("unchecked", "")
	if in.Severity != "warning" || in.Title != "abababa on main has not passed a check" ||
		in.Fix == nil || in.Fix.Check != sha || in.Fix.Label != "Check abababa" || in.Link != "" || in.Hosts == nil || !strings.Contains(in.Detail, "“pi: add htop”") {
		t.Fatalf("unchecked: %+v", in)
	}
	for _, state := range []string{"queued", "running"} {
		if in := at(state, "j4"); in.Severity != "info" || in.Title != "abababa on main is being checked" || in.Fix != nil || in.Link != "#/changes?check="+sha {
			t.Fatalf("%s: %+v", state, in)
		}
	}
	if in := at("failed", "j4"); in.Severity != "error" || in.Title != "abababa on main failed its check" || in.Fix == nil || in.Fix.Check != sha ||
		in.Fix.Label != "Check again" || in.Link != "#/changes?check="+sha {
		t.Fatalf("failed: %+v", in)
	}
	if in := at("passed", ""); in.ID != "" {
		t.Fatalf("passed: %+v", in)
	}
	if in := insightByID(Insights(&Model{}, nil, nil, nil, now), "unchecked-commit"); in.ID != "" {
		t.Fatalf("no tip: %+v", in)
	}
}

// Only packages are compared: a desktop entry or another file a module puts in
// systemPackages (makeDesktopItem, writeText) is not a package a machine lacks.
func TestMissingPackageIgnoresFiles(t *testing.T) {
	pkgs := func(names ...string) []Package {
		var out []Package
		for _, n := range names {
			out = append(out, Package{Name: n, Files: []string{"modules/common.nix"}})
		}
		return out
	}
	m := &Model{Hosts: []Host{
		{Name: "ares", Packages: pkgs("papercut-client", "papercut-client.desktop", "printers.conf", "python3.12", "unknown")},
		{Name: "hades", Packages: pkgs("papercut-client", "papercut-client.desktop", "printers.conf", "python3.12", "unknown")},
		{Name: "athena", Packages: pkgs()},
	}}
	var got []string
	for _, in := range Insights(m, nil, nil, nil, time.Now()) {
		if strings.HasPrefix(in.ID, "missing-package:") {
			got = append(got, strings.TrimPrefix(in.ID, "missing-package:"))
		}
	}
	slices.Sort(got)
	if strings.Join(got, ",") != "papercut-client,python3.12" {
		t.Errorf("missing-package for %v, want papercut-client and python3.12", got)
	}
}

// managed.nix 6 ignores fleet modules, so it is older too; 7 is this console's.
func TestInsightsManagedVersions(t *testing.T) {
	m := &Model{Hosts: []Host{
		{Name: "a", ManagedFile: managed("a"), ManagedVersion: 6, Ports: Ports{Firewall: true}},
		{Name: "b", ManagedFile: managed("b"), ManagedVersion: 7, Ports: Ports{Firewall: true}},
	}}
	old := ""
	for _, in := range Insights(m, nil, nil, nil, time.Now()) {
		if in.ID == "managed-old" {
			old = strings.Join(in.Hosts, ",")
		}
	}
	if old != "a" {
		t.Errorf("managed-old for %q, want a", old)
	}
}

// The console and comin may reach one Forgejo repository through different
// addresses (an IP over SSH here, its name over HTTPS there). The same owner
// and repository is the same repository once the machines on that address
// deploy commits this working copy has, and none it lacks; or once the address
// is set in Settings → Forgejo.
func TestCominOtherAddressOfTheSameRepository(t *testing.T) {
	ctx := context.Background()
	r := newRepo(t)
	write(t, r, "flake.nix", "1\n")
	c1 := commitAll(t, r, "first")
	d := must[*Deployments](t)(OpenDeployments(t.TempDir(), r))
	now := time.Now()
	console, byName := "ssh://10.0.0.5/Pablo/nixos-config.git", "https://git.example/Pablo/nixos-config.git"
	host := func(name string, remotes ...string) Host {
		return Host{Name: name, ManagedFile: managed(name), Ports: Ports{Firewall: true},
			Checks: Checks{AutoGC: true, AutoOptimise: true, Comin: true, CominRemotes: remotes}}
	}
	m := &Model{Hosts: []Host{host("ares", byName), host("hades", byName), host("pi", "https://git.example/Pablo/other-config.git")}}
	other := func(remotes ...string) Insight {
		t.Helper()
		ov := must[DeployOverview](t)(d.Overview(ctx, m, now))
		return insightByID(Insights(m, ov.Machines, remotes, nil, now), "comin-other-repo")
	}

	in := other(console)
	if strings.Join(in.Hosts, ",") != "ares,hades,pi" || !strings.Contains(in.Detail, "Settings → Forgejo") {
		t.Errorf("nothing reported yet proves it: %+v", in)
	}
	if in := other(console, byName); strings.Join(in.Hosts, ",") != "pi" {
		t.Errorf("the address is set in Settings: %+v", in)
	}
	ok(t, d.Record(ReportIn{Host: "ares", Commit: c1, Ref: "origin/main", Status: "done"}, now))
	ok(t, d.Record(ReportIn{Host: "pi", Commit: c1, Ref: "origin/main", Status: "done"}, now))
	if in := other(console); strings.Join(in.Hosts, ",") != "pi" || !strings.Contains(in.Detail, "other-config") {
		t.Errorf("ares deploys the console's commits; pi pulls another path: %+v", in)
	}
	ok(t, d.Record(ReportIn{Host: "hades", Commit: sha('e'), Ref: "origin/main", Status: "done"}, now))
	in = other(console)
	if strings.Join(in.Hosts, ",") != "ares,hades,pi" {
		t.Errorf("hades deploys a commit the console does not have: %+v", in)
	}
	// Each kind of remote gets its own words: pi's is another repository, ares' and hades' maybe this one.
	if !strings.Contains(in.Detail, "pi deploys from https://git.example/Pablo/other-config.git, not from the repository this console pushes to") ||
		!strings.Contains(in.Detail, "ares and hades deploy from "+byName+": the same owner and repository as "+console) ||
		strings.Contains(in.Detail, "other-config.git: the same owner") {
		t.Errorf("mixed remotes: %s", in.Detail)
	}
}
