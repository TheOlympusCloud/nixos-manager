package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// healthyFixtures is the fixture fleet without its machine that does not evaluate.
func healthyFixtures(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src, _ := filepath.Abs("testdata/fleet")
	entries, err := os.ReadDir(src)
	ok(t, err)
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		ok(t, err)
		ok(t, os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644))
	}
	var d map[string][]string
	b := must[[]byte](t)(os.ReadFile(filepath.Join(dir, "discover.json")))
	ok(t, json.Unmarshal(b, &d))
	d["nixos"] = []string{"homeserver", "pi", "workstation"}
	b, _ = json.Marshal(d)
	ok(t, os.WriteFile(filepath.Join(dir, "discover.json"), b, 0o644))
	return dir
}

// restarted is s as it comes back after a restart: the same working copy and
// Nix, with nothing evaluated in memory, keeping its evaluations in dir.
func restarted(t *testing.T, s *Service, dir string) *Service {
	t.Helper()
	again := NewService(s.Repo)
	again.Jobs.Nix = s.Jobs.Nix
	ok(t, again.Jobs.PersistEvaluations(dir))
	return again
}

// After a restart, the fleet's last evaluation is read back, details
// included, instead of evaluating every machine again; one with a machine
// that failed is evaluated again, and so is one asked to be evaluated again.
func TestModelSurvivesARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := fleetService(t, healthyFixtures(t))
	ok(t, s.Jobs.PersistEvaluations(dir))
	m := readyModel(t, s, "working")

	again := restarted(t, s, dir)
	got, j, err := again.Jobs.Model(ctx, "working")
	if err != nil || j != nil || got == nil {
		t.Fatalf("after a restart: model %v, job %v, err %v", got != nil, j, err)
	}
	if len(got.Hosts) != 3 || got.Tree != m.Tree || got.Hosts[2].Name != "workstation" || len(got.Hosts[2].Packages) != len(m.Hosts[2].Packages) {
		t.Fatalf("kept model %+v", got.Hosts)
	}
	if d := got.Hosts[2].Detail; d == nil || d.SystemPath != m.Hosts[2].Detail.SystemPath || d.Etc["hosts"] != "9d2e" {
		t.Fatalf("workstation's detail was not kept: %+v", d)
	}

	// Evaluate again: evaluated again, even after a restart.
	j, err = again.Jobs.RefreshModel(ctx)
	ok(t, err)
	wait(t, j)
	if again2, j2, _ := restarted(t, s, dir).Jobs.Model(ctx, "working"); again2 == nil || j2 != nil {
		t.Fatal("the evaluation asked for again was not kept")
	}

	// A fleet with a machine that does not evaluate is not kept.
	broken := fleetService(t, "testdata/fleet")
	bdir := t.TempDir()
	ok(t, broken.Jobs.PersistEvaluations(bdir))
	readyModel(t, broken, "working")
	if m, j, _ := restarted(t, broken, bdir).Jobs.Model(ctx, "working"); m != nil || j == nil {
		t.Fatal("a model with a machine that failed was kept")
	}
	if files, _ := os.ReadDir(filepath.Join(bdir, "models")); len(files) != 0 {
		t.Fatalf("kept files %v", files)
	}
}

// A model kept by a server whose Nix expressions differ is not read.
func TestKeptModelNamesTheExpressions(t *testing.T) {
	dir := t.TempDir()
	s := fleetService(t, healthyFixtures(t))
	ok(t, s.Jobs.PersistEvaluations(dir))
	m := readyModel(t, s, "working")
	files, _ := os.ReadDir(filepath.Join(dir, "models"))
	if len(files) != 1 || files[0].Name() != m.Tree+"-"+modelVersion+".json.gz" {
		t.Fatalf("kept files %v", files)
	}
	ok(t, os.Rename(filepath.Join(dir, "models", files[0].Name()), filepath.Join(dir, "models", m.Tree+"-000000000000.json.gz")))
	if m, j, _ := restarted(t, s, dir).Jobs.Model(context.Background(), "working"); m != nil || j == nil {
		t.Fatal("a model from other expressions was read")
	}
}

// The systems the machines build at a commit are read back after a restart;
// a failure is evaluated again.
func TestExpectedSystemsSurviveARestart(t *testing.T) {
	s := newService(t)
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("NIXMGR_TEST_LOG", log)
	s.Jobs.Nix = script(t, "nix", systemsNix)
	dir := t.TempDir()
	ok(t, s.Jobs.PersistEvaluations(dir))
	write(t, s.Repo, "flake.nix", "{ }\n")
	c := commitAll(t, s.Repo, "first")
	got := waitSystems(t, s.Jobs, c, []string{"web", "broken"}, 10e9)
	if got["web"].Path == "" || got["broken"].Error == "" {
		t.Fatalf("before the restart: %+v", got)
	}

	ok(t, os.Remove(log))
	again := restarted(t, s, dir)
	if got := again.Jobs.ExpectedSystems(c, []string{"web"}); got["web"].Path != s.Jobs.ExpectedSystems(c, []string{"web"})["web"].Path {
		t.Fatalf("web after a restart: %+v", got)
	}
	if got := again.Jobs.ExpectedSystems(c, []string{"broken"}); len(got) != 0 {
		t.Fatalf("a failure was kept: %+v", got)
	}
	waitSystems(t, again.Jobs, c, []string{"broken"}, 10e9)
	calls, _ := os.ReadFile(log)
	if strings.Contains(string(calls), "nixosConfigurations.web.") || !strings.Contains(string(calls), "nixosConfigurations.broken.") {
		t.Fatalf("nix after the restart: %s", calls)
	}
}
