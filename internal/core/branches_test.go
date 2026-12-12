package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDeleteBranch(t *testing.T) {
	ctx := context.Background()
	s := trialService(t)
	readyModel(t, s, "working")

	_, err := s.DeleteBranch(ctx, "main", false, true)
	isErr(t, err, ErrConflict) // the current branch, and the one the machines deploy
	gitOut(t, s.Repo.Dir, "switch", "-q", "-c", "work")
	if _, err := s.DeleteBranch(ctx, "main", false, true); err == nil || !strings.Contains(err.Error(), "deploy") {
		t.Fatalf("deleting main: %v", err)
	}
	if _, err := s.DeleteBranch(ctx, "work", false, true); err == nil || !strings.Contains(err.Error(), "current") {
		t.Fatalf("deleting the current branch: %v", err)
	}
	_, err = s.DeleteBranch(ctx, "nope", false, false)
	isErr(t, err, ErrNotFound)
	_, err = s.DeleteBranch(ctx, "--force", false, false)
	isErr(t, err, ErrInvalid)

	// A branch whose commits main has goes, here and, with remote, on the remote.
	gitOut(t, s.Repo.Dir, "branch", "merged", "main")
	gitOut(t, s.Repo.Dir, "push", "-q", "origin", "merged")
	// Not before the working copy is evaluated: its machines' comin may follow any branch.
	write(t, s.Repo, "scratch", "x\n")
	if _, err := s.DeleteBranch(ctx, "merged", true, false); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "not known yet") || remoteRef(t, s, "merged") == "" {
		t.Fatalf("deleting before the evaluation: %v", err)
	}
	readyModel(t, s, "working")
	d, err := s.DeleteBranch(ctx, "merged", true, false)
	ok(t, err)
	if !d.Remote || len(d.Dropped) != 0 || d.Commit == "" || remoteRef(t, s, "merged") != "" || strings.Contains(gitOut(t, s.Repo.Dir, "branch"), "merged") {
		t.Fatalf("merged branch: %+v", d)
	}

	// One with a commit of its own needs discard_unmerged, and names the commit.
	write(t, s.Repo, "notes", "an idea\n")
	idea := commitAll(t, s.Repo, "an idea")
	gitOut(t, s.Repo.Dir, "switch", "-q", "main")
	_, err = s.DeleteBranch(ctx, "work", false, false)
	isErr(t, err, ErrConflict)
	if !strings.Contains(err.Error(), "an idea") || !strings.Contains(err.Error(), "discard_unmerged") {
		t.Fatalf("unmerged: %v", err)
	}
	d, err = s.DeleteBranch(ctx, "work", false, true)
	ok(t, err)
	if d.Remote || len(d.Dropped) != 1 || d.Dropped[0].SHA != idea || d.Commit != idea {
		t.Fatalf("discarded: %+v", d)
	}

	// A testing branch with a trial on it stays until the trial ends.
	stageChecked(t, s, "hosts/web", "web kernel=2\n")
	must[Trial](t)(s.TryOn(ctx, "web", "try kernel 2", false))
	gitOut(t, s.Repo.Dir, "switch", "-q", "main")
	if _, err := s.DeleteBranch(ctx, "testing-web", false, true); err == nil || !strings.Contains(err.Error(), "end_trial") {
		t.Fatalf("deleting a trial's branch: %v", err)
	}
	must[string](t)(s.EndTrial(ctx, "web"))
	d, err = s.DeleteBranch(ctx, "testing-web", false, true)
	ok(t, err)
	if len(d.Dropped) != 1 || remoteRef(t, s, "testing-web") == "" { // the trial's commit; the remote branch stays without remote
		t.Fatalf("after the trial: %+v", d)
	}
}
