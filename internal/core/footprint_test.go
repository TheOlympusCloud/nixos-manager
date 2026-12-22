package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// lowDisk makes the store's file system report free bytes, the others plenty.
func lowDisk(js *Jobs, free uint64) {
	js.statfs = func(p string) (uint64, uint64, error) {
		if p == "/nix/store" {
			return free, 30 * gib, nil
		}
		return 20 * gib, 30 * gib, nil
	}
}

// With the disk nearly full no Nix job is queued, with a message that says
// so, while editing, staging, committing and pushing still work.
func TestLowDiskRefusesNixJobsButNotEdits(t *testing.T) {
	ctx := context.Background()
	s, _ := lightService(t)
	s.Jobs.DiskPaths = []string{"/nix/store", t.TempDir()}
	lowDisk(s.Jobs, 3*gib/2)

	_, err := s.Jobs.Submit(ctx, JobRequest{Kind: "check"})
	isErr(t, err, ErrDiskLow)
	if !strings.HasPrefix(err.Error(), "server disk low: 1.5 GiB free on /nix/store") {
		t.Fatalf("message %q", err)
	}
	if _, _, err := s.Jobs.Model(ctx, "working"); !isKind(err, ErrDiskLow) {
		t.Fatalf("model: %v", err)
	}
	if _, err := s.Jobs.Submit(ctx, JobRequest{Kind: "lock"}); !isKind(err, ErrDiskLow) {
		t.Fatalf("lock: %v", err)
	}
	if _, err := s.Jobs.Targets(ctx); !isKind(err, ErrDiskLow) {
		t.Fatalf("targets: %v", err)
	}
	if _, _, err := s.Jobs.WorkingFlake(ctx); !isKind(err, ErrDiskLow) {
		t.Fatalf("the editor's flake: %v", err)
	}
	if jobs := s.Jobs.List(); len(jobs) != 0 {
		t.Fatalf("queued %+v", jobs)
	}
	if in := s.Jobs.DiskInsights(); len(in) != 1 || in[0].ID != "server-disk-low" || in[0].Severity != "warning" || !strings.Contains(in[0].Detail, "1.5 GiB free on /nix/store") {
		t.Fatalf("insights %+v", in)
	}

	must[string](t)(s.Repo.Write("hosts/web/default.nix", "{ }\n", ""))
	ok(t, s.Stage(ctx, nil))
	sha := must[string](t)(s.Commit(ctx, "feat: web", false))
	must[string](t)(s.Push(ctx, false))
	if got := strings.TrimSpace(gitOut(t, s.Repo.Dir, "rev-parse", "origin/main")); got != sha {
		t.Fatalf("pushed %s, want %s", got, sha)
	}

	lowDisk(s.Jobs, 5*gib)
	wait(t, must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "lock"})))
	if in := s.Jobs.DiskInsights(); len(in) != 0 {
		t.Fatalf("insights with room: %+v", in)
	}
	use := s.Jobs.Use()
	if len(use.Disks) != 2 || use.Disks[0].Free != 5*gib || use.MinFree != DefaultMinFree || use.Memory == 0 {
		t.Fatalf("use %+v", use)
	}
}

// By default one Nix evaluation runs at a time in all lanes together: here the
// fleet model of the working copy and a check of a different staged tree.
func TestOneNixEvaluationAtATime(t *testing.T) {
	ctx := context.Background()
	s := fleetService(t, "testdata/fleet")
	overlaps := filepath.Join(t.TempDir(), "overlaps")
	t.Setenv("OVERLAPS", overlaps)
	t.Setenv("RUNNING", filepath.Join(t.TempDir(), "running"))
	s.Jobs.Nix = script(t, "nix", `#!/bin/sh
case "$*" in *" hash path "*) exec `+s.Jobs.Nix+` "$@" ;; esac
mkdir "$RUNNING" 2>/dev/null || echo "$*" >> "$OVERLAPS"
sleep 0.1
`+s.Jobs.Nix+` "$@"; code=$?
rmdir "$RUNNING" 2>/dev/null
exit $code
`)
	_, model, err := s.Jobs.Model(ctx, "working")
	ok(t, err)
	write(t, s.Repo, "a.nix", "{ }\n")
	ok(t, s.Stage(ctx, nil))
	check := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check"}))
	if check.tree == model.tree {
		t.Fatal("both evaluate the same tree")
	}
	wait(t, model)
	wait(t, check)
	if b, err := os.ReadFile(overlaps); err == nil {
		t.Fatalf("Nix processes overlapped:\n%s", b)
	}
}

// The server and git answer first: Nix gets the processor time they leave.
func TestNixRunsAtTheLowestPriority(t *testing.T) {
	s := fleetService(t, "testdata/fleet")
	at := filepath.Join(t.TempDir(), "nice")
	s.Jobs.Nix = script(t, "nix", "#!/bin/sh\nnice >> "+at+"\nexec "+s.Jobs.Nix+" \"$@\"\n")
	_, j, err := s.Jobs.Model(context.Background(), "working")
	ok(t, err)
	if info := wait(t, j); info.State != "passed" {
		t.Fatalf("model: %+v", info)
	}
	for _, n := range strings.Fields(fileOf(t, at)) {
		if n != "19" {
			t.Fatalf("Nix ran at niceness %s", n)
		}
	}
}

func TestCleanTemp(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	for _, n := range []string{"nixmgr-src-1", "nixmgr-check-2", "nixmgr-index-3", "other"} {
		ok(t, os.MkdirAll(filepath.Join(dir, n, "src"), 0o700))
	}
	ok(t, os.Chtimes(filepath.Join(dir, "nixmgr-src-1"), old, old))
	ok(t, os.Chtimes(filepath.Join(dir, "other"), old, old))
	if n := CleanTemp(dir, time.Now().Add(-tempMaxAge)); n != 1 {
		t.Fatalf("daily: removed %d", n)
	}
	if n := CleanTemp(dir, time.Now().Add(time.Second)); n != 2 { // at start-up
		t.Fatalf("at start-up: removed %d", n)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 || entries[0].Name() != "other" {
		t.Fatalf("left %v", entries)
	}
}

// Nix's cache is trimmed to its cap, the least recently changed first: each
// evaluation cache with its WAL, each git clone, the tarball cache as a whole.
func TestPruneNixCache(t *testing.T) {
	dir := t.TempDir()
	const mib = 1 << 20
	at := time.Now().Add(-10 * time.Hour)
	file := func(p string, size int64, age int) {
		t.Helper()
		p = filepath.Join(dir, p)
		ok(t, os.MkdirAll(filepath.Dir(p), 0o700))
		ok(t, os.WriteFile(p, nil, 0o600))
		ok(t, os.Truncate(p, size))
		mt := at.Add(time.Duration(age) * time.Hour)
		ok(t, os.Chtimes(p, mt, mt))
	}
	file("gitv3/abc/objects/pack/a.pack", mib/2, 0)
	file("eval-cache-v5/a.sqlite", mib, 1)
	file("tarball-cache/objects/pack/b.pack", 3*mib, 2)
	file("tarball-cache/HEAD", 10, 0)
	file("eval-cache-v5/b.sqlite", mib, 3)
	file("eval-cache-v5/b.sqlite-wal", mib/4, 3)
	file("fetcher-cache-v3.sqlite", mib/10, 4)

	if freed, err := PruneNixCache(dir, 8*mib); err != nil || freed != 0 {
		t.Fatalf("under the cap: freed %d, %v", freed, err)
	}
	freed, err := PruneNixCache(dir, 2*mib)
	ok(t, err)
	if want := int64(mib/2 + mib + 3*mib + 10); freed != want {
		t.Fatalf("freed %d, want %d", freed, want)
	}
	var left []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			left = append(left, rel)
		}
		return nil
	})
	if strings.Join(left, " ") != "eval-cache-v5/b.sqlite eval-cache-v5/b.sqlite-wal fetcher-cache-v3.sqlite" {
		t.Fatalf("left %v", left)
	}
	if freed, err := PruneNixCache(filepath.Join(dir, "missing"), 0); freed != 0 || err != nil {
		t.Fatalf("no cache: %d %v", freed, err)
	}
}

// Nix's cache is trimmed only while no Nix process evaluates, and a held slot
// makes the trim wait without keeping the other slots from evaluations.
func TestPruneCacheWaitsForEverySlot(t *testing.T) {
	ctx := context.Background()
	js := &Jobs{EvalJobs: 2}
	dir := t.TempDir()
	cache := filepath.Join(dir, "fetcher-cache-v3.sqlite")
	ok(t, os.WriteFile(cache, []byte("cache"), 0o600))
	within := func(d time.Duration) context.Context {
		c, cancel := context.WithTimeout(ctx, d)
		t.Cleanup(cancel)
		return c
	}
	hold := must[func()](t)(js.slot(ctx))
	waited := make(chan struct{})
	go func() {
		js.pruneCache(within(time.Second), dir, 0)
		close(waited)
	}()
	time.Sleep(50 * time.Millisecond)
	other := must[func()](t)(js.slot(within(300 * time.Millisecond))) // the trim waiting holds none
	other()
	<-waited
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("trimmed while a Nix process ran: %v", err)
	}
	hold()
	js.pruneCache(ctx, dir, 0)
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("not trimmed with every slot free: %v", err)
	}
	for range 2 { // every slot is free again
		release := must[func()](t)(js.slot(within(time.Second)))
		defer release()
	}
}
