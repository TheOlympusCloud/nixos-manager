package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// haveBrotli says whether brotli, with which package search reads a release's
// package list, is on PATH, as the package and the Docker image put it. CI
// must have it; elsewhere the package search is left untested.
func haveBrotli(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("brotli"); err == nil {
		return true
	}
	if os.Getenv("CI") != "" {
		t.Fatal("brotli is not on PATH")
	}
	t.Log("brotli is not on PATH: the package search is not tested")
	return false
}

// releases serves testdata/releases as the bucket of NixOS releases: a
// listing of nixos/26.05/, and the package list of the release of the
// nixpkgs testdata/fleet/flake.lock pins.
func releases(t *testing.T) string {
	srv := httptest.NewServer(http.FileServer(http.Dir("testdata/releases")))
	t.Cleanup(srv.Close)
	return srv.URL
}

// The package index comes from the package list the locked nixpkgs's NixOS
// release published: nothing is evaluated. A revision no channel released has
// no index, and says so.
func TestPackageIndexFromTheRelease(t *testing.T) {
	ctx := context.Background()
	s := fleetService(t, "testdata/fleet")
	calls := filepath.Join(t.TempDir(), "calls")
	s.Jobs.Nix = script(t, "nix", "#!/bin/sh\necho \"$*\" >> "+calls+"\nexit 1\n")
	if haveBrotli(t) {
		_, job, err := s.Jobs.SearchPackages(ctx, "fire", 10)
		ok(t, err)
		if info := wait(t, job); info.State != "passed" || !strings.Contains(info.Output, "nixos-26.05.1234.9e1f0a2b3c4d/packages.json.br") {
			t.Fatalf("index: %+v", info)
		}
		res, _, err := s.Jobs.SearchPackages(ctx, "fire", 10)
		want := PackageResult{Attr: "firefox", Pname: "firefox", Version: "145.0", Description: "Web browser built from Firefox source tree"}
		if err != nil || len(res) != 2 || res[0] != want {
			t.Fatalf("results %+v %v", res, err)
		}
		if _, err := os.Stat(calls); !os.IsNotExist(err) {
			t.Fatalf("nix ran: %s", fileOf(t, calls))
		}
	}

	lock := strings.Replace(fileText(t, s.Repo, "flake.lock"), "9e1f0a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f", "1234567890abcdef1234567890abcdef12345678", 1)
	write(t, s.Repo, "flake.lock", lock)
	_, job, _ := s.Jobs.SearchPackages(ctx, "fire", 10)
	wait(t, job)
	_, _, err := s.Jobs.SearchPackages(ctx, "fire", 10)
	if err == nil || !strings.Contains(err.Error(), "no package index for this revision: nixos-26.05 has no release of nixpkgs 1234567890ab") {
		t.Fatalf("an unreleased revision: %v", err)
	}
	for channel, dir := range map[string]string{"nixos-26.05": "nixos/26.05/", "nixos-unstable-small": "nixos/unstable-small/", "nixpkgs-unstable": "nixpkgs/", "nixpkgs-26.05-darwin": "nixpkgs/26.05-darwin/", "master": "", "": ""} {
		if got := releaseDir(channel); got != dir {
			t.Errorf("%q: %q, want %q", channel, got, dir)
		}
	}
}

func TestNixpkgsRef(t *testing.T) {
	lock, _ := os.ReadFile("testdata/fleet/flake.lock")
	if got := nixpkgsRef(lock); got != "github:NixOS/nixpkgs/9e1f0a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f" {
		t.Fatalf("github ref %q", got)
	}
	git := []byte(`{"nodes":{"root":{"inputs":{"nixpkgs":"np"}},"np":{"locked":{"type":"git","url":"https://forgejo.lan/mirror/nixpkgs.git","rev":"abc"}}},"root":"root"}`)
	if got := nixpkgsRef(git); got != "git+https://forgejo.lan/mirror/nixpkgs.git?rev=abc" {
		t.Fatalf("git ref %q", got)
	}
	for _, none := range [][]byte{nil, []byte(`{"nodes":{"root":{"inputs":{}}},"root":"root"}`), []byte("{bad")} {
		if got := nixpkgsRef(none); got != "nixpkgs" {
			t.Fatalf("fallback ref %q", got)
		}
	}
}

func TestRankPackages(t *testing.T) {
	idx := []PackageResult{
		{Attr: "firefox-esr", Pname: "firefox-esr", Description: "Web browser (ESR)"},
		{Attr: "vimPlugins.fire", Pname: "fire", Description: "x"},
		{Attr: "librewolf", Pname: "librewolf", Description: "A fork of Firefox"},
		{Attr: "firefox", Pname: "firefox", Description: "Web browser"},
		{Attr: "python3Packages.firefox-helper", Pname: "firefox-helper", Description: "y"},
	}
	got := rankPackages(idx, "Firefox", 10)
	want := []string{"firefox", "firefox-esr", "python3Packages.firefox-helper", "librewolf"}
	if len(got) != len(want) {
		t.Fatalf("results %+v", got)
	}
	for i, w := range want {
		if got[i].Attr != w {
			t.Fatalf("rank %d = %s, want %s (all: %+v)", i, got[i].Attr, w, got)
		}
	}
	if len(rankPackages(idx, "fire", 2)) != 2 || len(rankPackages(idx, "", 10)) != 0 {
		t.Fatal("limit or empty query ignored")
	}
}

func TestRankOptions(t *testing.T) {
	str := func(s string) *string { return &s }
	idx := []OptionDoc{
		{Name: "services.openssh.settings.PermitRootLogin"},
		{Name: "services.openssh.enable", Description: str("Whether to enable the OpenSSH daemon.")},
		{Name: "programs.ssh.startAgent", Description: str("Whether to start the OpenSSH agent.")},
		{Name: "services.openssh.ports"},
	}
	got := rankOptions(idx, "services.openssh.", 10)
	if len(got) != 3 || got[0].Name != "services.openssh.enable" || got[1].Name != "services.openssh.ports" {
		t.Fatalf("prefix browse %+v", got)
	}
	if got := rankOptions(idx, "openssh agent", 10); len(got) != 1 || got[0].Name != "programs.ssh.startAgent" {
		t.Fatalf("all words must match %+v", got)
	}
}

func TestSearchIndexesBuildInTheBackground(t *testing.T) {
	ctx := context.Background()
	s := fleetService(t, "testdata/fleet")

	if haveBrotli(t) {
		res, job, err := s.Jobs.SearchPackages(ctx, "fire", 10)
		if err != nil || res != nil || job == nil || job.Req.Kind != "packages" {
			t.Fatalf("first package search: %v %v %v", res, job, err)
		}
		wait(t, job)
		res, job, err = s.Jobs.SearchPackages(ctx, "fire", 10)
		if err != nil || job != nil || len(res) != 2 || res[0].Attr != "firefox" || res[0].Version != "145.0" {
			t.Fatalf("package results %+v %v %v", res, job, err)
		}
	}

	opts, job, err := s.Jobs.SearchOptions(ctx, "workstation", "services.openssh", 10)
	if err != nil || opts != nil || job == nil {
		t.Fatalf("first option search: %v %v %v", opts, job, err)
	}
	wait(t, job)
	opts, _, err = s.Jobs.SearchOptions(ctx, "workstation", "services.openssh", 10)
	if err != nil || len(opts) != 4 || opts[0].Name != "services.openssh.enable" || opts[0].Type != "boolean" {
		t.Fatalf("option results %+v %v", opts, err)
	}
	_, _, err = s.Jobs.SearchOptions(ctx, "../x", "a", 10)
	isErr(t, err, ErrInvalid)
}

func TestSearchIndexFailureIsReportedOnce(t *testing.T) {
	ctx := context.Background()
	s := fleetService(t, "testdata/fleet")
	write(t, s.Repo, "flake.lock", `{"nodes":{"root":{"inputs":{"nixpkgs":"np"}},"np":{"locked":{"type":"github","owner":"NixOS","repo":"nixpkgs","rev":"abc"}}},"root":"root"}`)
	_, job, _ := s.Jobs.SearchPackages(ctx, "git", 10)
	wait(t, job)
	_, job, err := s.Jobs.SearchPackages(ctx, "git", 10)
	if err == nil || job != nil {
		t.Fatalf("a failed index must report its error, not start again: %v %v", job, err)
	}
	job, err = s.Jobs.RefreshIndex(ctx, "packages", "")
	if err != nil || job == nil {
		t.Fatalf("refresh after a failure: %v %v", job, err)
	}
}

// Options declared by the repo's own modules appear once committed, without a manual refresh.
func TestOptionsIndexFollowsCommits(t *testing.T) {
	ctx := context.Background()
	s := fleetService(t, "testdata/fleet")
	_, job, _ := s.Jobs.SearchOptions(ctx, "workstation", "openssh", 10)
	wait(t, job)
	if _, again, _ := s.Jobs.SearchOptions(ctx, "workstation", "openssh", 10); again != nil {
		t.Fatal("index rebuilt without a change")
	}
	write(t, s.Repo, "modules/mine.nix", "{ lib, ... }: { options.my.thing = lib.mkEnableOption \"thing\"; }\n")
	ok(t, s.Stage(ctx, nil))
	must[string](t)(s.Commit(ctx, "feat: my module", true))
	_, rebuild, _ := s.Jobs.SearchOptions(ctx, "workstation", "openssh", 10)
	if rebuild == nil {
		t.Fatal("a commit did not refresh the option index")
	}
	wait(t, rebuild)
	// Each commit builds a new index: only the newest one per machine is kept.
	s.Jobs.mu.Lock()
	defer s.Jobs.mu.Unlock()
	if n := len(s.Jobs.indexes); n != 1 {
		t.Fatalf("%d indexes kept for one machine, want 1", n)
	}
}
