package core

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

// BranchDeleted is what DeleteBranch removed.
type BranchDeleted struct {
	Branch string `json:"branch"`
	Commit string `json:"commit"` // its last commit: create_branch from it brings it back while git keeps it
	Remote bool   `json:"remote"` // its branch on the remote went too
	// Dropped are its commits that no deploy branch has, newest first: the
	// first maxDropped, and how many More.
	Dropped []Commit `json:"dropped"`
	More    int      `json:"more,omitempty"`
}

// maxDropped is how many unmerged commits a result or refusal names.
const maxDropped = 20

// DeleteBranch deletes a local branch, and with remote its branch on the
// remote too. It refuses the current branch, a branch the machines deploy
// (the main branch their comin follows, main by default), and a testing branch
// that a trial is on (it is ahead of its main branch on the remote); and any
// other branch until the working copy's evaluation says which branches the
// machines' comin follows (it queues the evaluation when none is at hand). Unless
// discard, it also refuses a branch with commits no deploy branch has, here or
// on the remote; a branch squashed into main with Merge counts as one.
func (s *Service) DeleteBranch(ctx context.Context, name string, remote, discard bool) (BranchDeleted, error) {
	out := BranchDeleted{Branch: name, Dropped: []Commit{}}
	r := s.Repo
	if err := r.checkBranch(ctx, name); err != nil {
		return out, err
	}
	m, _, err := s.Jobs.Model(ctx, "working") // the machines' comin branches; queued when not evaluated yet
	if err != nil {
		return out, err
	}
	follows := cominFollows(ctx, r, m)
	deploy := []string{defaultBranch}
	trialMain := "" // the main branch of the machine whose testing branch this is
	for _, b := range follows {
		deploy = append(deploy, b.Main)
		if b.Testing == name {
			trialMain = cmp.Or(b.Main, fleetBranch(follows))
		}
	}
	if trialMain == "" && strings.HasPrefix(name, "testing-") { // comin's default name; the machine's settings are not known
		trialMain = fleetBranch(follows)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	_, noRemote := r.git(ctx, "remote", "get-url", "origin")
	if remote && noRemote != nil {
		return out, errorf(ErrInvalid, "no remote is configured")
	}
	if remote {
		nctx, cancel := context.WithTimeout(ctx, netTimeout)
		defer cancel()
		if _, err := r.git(nctx, "fetch", "-q", "origin"); err != nil {
			return out, err
		}
	}
	tip := func(ref string) string {
		sha, _ := r.git(ctx, "rev-parse", "--verify", "-q", ref)
		return strings.TrimSpace(sha)
	}
	if out.Commit = tip("refs/heads/" + name); out.Commit == "" {
		return out, errorf(ErrNotFound, "no local branch named %s", name)
	}
	if cur, _ := r.git(ctx, "symbolic-ref", "--short", "-q", "HEAD"); strings.TrimSpace(cur) == name {
		return out, errorf(ErrConflict, "%s is the current branch: switch to another one first", name)
	}
	if slices.Contains(deploy, name) {
		return out, errorf(ErrConflict, "the machines deploy %s: it is not deleted", name)
	}
	if m == nil {
		return out, errorf(ErrConflict, "the branches the machines' comin follows are not known yet: try again once the fleet is evaluated")
	}
	pushed := tip("refs/remotes/origin/" + name)
	if main := tip("refs/remotes/origin/" + trialMain); trialMain != "" && pushed != "" && main != "" && pushed != main && r.isAncestor(ctx, main, pushed) {
		return out, errorf(ErrConflict, "a trial is on %s: it is ahead of %s on the remote, so comin deploys it. End the trial first (end_trial)", name, trialMain)
	}

	have := []string{out.Commit}
	if remote && pushed != "" {
		have = append(have, pushed)
	}
	deploy = slices.Compact(slices.Sorted(slices.Values(deploy)))
	args := append([]string{"log", logFormat, "--end-of-options"}, have...)
	for _, d := range deploy {
		for _, ref := range []string{"refs/heads/" + d, "refs/remotes/origin/" + d} {
			if tip(ref) != "" {
				args = append(args, "^"+ref)
			}
		}
	}
	log, err := r.git(ctx, append(args, "--")...)
	if err != nil {
		return out, err
	}
	all := parseLog(log)
	out.Dropped, out.More = all[:min(len(all), maxDropped)], max(len(all)-maxDropped, 0)
	if len(all) > 0 && !discard {
		var b strings.Builder
		for _, c := range out.Dropped {
			fmt.Fprintf(&b, "\n%s %s", c.Short, c.Subject)
		}
		if out.More > 0 {
			fmt.Fprintf(&b, "\nand %d more", out.More)
		}
		return out, errorf(ErrConflict, "%s has commits that %s does not: deleting it drops them (pass discard_unmerged to do so anyway):%s", name, strings.Join(deploy, " or "), b.String())
	}

	if remote && pushed != "" {
		nctx, cancel := context.WithTimeout(ctx, netTimeout)
		defer cancel()
		lease := fmt.Sprintf("--force-with-lease=refs/heads/%s:%s", name, pushed)
		if _, errOut, err := r.gitRun(nctx, nil, nil, "push", lease, "origin", ":refs/heads/"+name); err != nil {
			if strings.Contains(errOut, "stale info") || strings.Contains(errOut, "[rejected]") {
				return out, errorf(ErrConflict, "%s changed on the remote meanwhile: try again.\n%s", name, strings.TrimSpace(errOut))
			}
			return out, err
		}
		out.Remote = true
	}
	if _, err := r.git(ctx, "branch", "-q", "-D", name); err != nil {
		return out, err
	}
	return out, nil
}
