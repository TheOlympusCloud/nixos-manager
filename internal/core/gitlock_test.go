package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A git command whose request goes away (the browser reloads mid-request, a
// push times out) must not leave .git/index.lock behind: every later status
// runs git write-tree, which then fails, and the console cannot be used.
func TestCancelledGitLeavesNoLock(t *testing.T) {
	r := newRepo(t)
	// A clean filter that takes its time keeps git add inside the index lock.
	gitOut(t, r.Dir, "config", "filter.slow.clean", "sleep 2; cat")
	write(t, r, ".gitattributes", "* filter=slow\n")
	write(t, r, "a.nix", "1\n")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := r.Stage(ctx, nil); err == nil {
		t.Fatal("staging outlived its context")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, ".git", "index.lock")); err == nil {
		t.Fatal("the cancelled git add left .git/index.lock behind")
	}
}

// Lock files a git killed outright left (a crash, a power cut, the container
// stopped) are dropped when the console opens its working copy, so a restart
// brings it back.
func TestOpeningDropsStaleLocks(t *testing.T) {
	r := newRepo(t)
	write(t, r, "a.nix", "1\n")
	commitAll(t, r, "a")
	stale := []string{".git/index.lock", ".git/HEAD.lock", ".git/refs/heads/main.lock"}
	for _, p := range stale {
		ok(t, os.WriteFile(filepath.Join(r.Dir, p), nil, 0o644))
	}
	if _, err := r.Status(context.Background()); err == nil {
		t.Fatal("status worked with a stale index.lock: the test does not reproduce it")
	}
	again, err := OpenRepo(r.Dir, "", testName, testEmail)
	ok(t, err)
	for _, p := range stale {
		if _, err := os.Stat(filepath.Join(r.Dir, p)); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	must[Status](t)(again.Status(context.Background()))
	write(t, again, "b.nix", "2\n")
	commitAll(t, again, "b")
}
