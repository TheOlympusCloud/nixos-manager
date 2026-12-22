package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeNix stands in for nix: it echoes its arguments, prints a.nix from any
// path: flake it is given, fails for targets named "broken", and answers the
// target discovery eval.
const fakeNix = `#!/bin/sh
case "$*" in *" hash path "*) echo sha256-fake; exit 0 ;; esac
case "$*" in *"eval --json"*) echo "{\"nixos\":[\"web\"],\"home\":[\"pablo@web\"],\"darwin\":[]}"; exit 0 ;; esac
echo "nix $*"
for a in "$@"; do
  case "$a" in
    path:*) d="${a#path:}"; d="${d%%#*}"; [ -f "$d/a.nix" ] && cat "$d/a.nix" ;;
  esac
done
case "$*" in *slow*) sleep 0.3 ;; esac
case "$*" in
  *broken*) echo "error: broken target" >&2; exit 1 ;;
esac
`

const fakeNixfmt = `#!/bin/sh
in=$(cat)
case "$in" in *"syntax-error"*) echo "<stdin>:1:3: unexpected end of input" >&2; exit 1 ;; esac
printf '%s\n' "formatted: $in"
`

func script(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	ok(t, os.WriteFile(p, []byte(body), 0o755))
	return p
}

func newService(t *testing.T) *Service {
	t.Helper()
	s := NewService(newRepo(t))
	s.Jobs.Nix = script(t, "nix", fakeNix)
	s.Jobs.Nixfmt = script(t, "nixfmt", fakeNixfmt)
	return s
}

func wait(t *testing.T, j *Job) JobInfo {
	t.Helper()
	select {
	case <-j.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("job did not finish")
	}
	return j.Info(true)
}

func TestCheckRunsOnStagedSnapshotAndGatesCommit(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	write(t, s.Repo, "a.nix", "staged content\n")
	ok(t, s.Stage(ctx, nil))
	write(t, s.Repo, "a.nix", "unstaged edit\n")

	_, err := s.Commit(ctx, "feat: a", false)
	isErr(t, err, ErrNotChecked)
	if st := must[Status](t)(s.Status(ctx)); st.StagedChecked {
		t.Fatal("staged tree reported as checked before any check")
	}

	j := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check", Targets: []string{"nixosConfigurations.web.config.system.build.toplevel"}}))
	info := wait(t, j)
	if info.State != "passed" {
		t.Fatalf("check failed:\n%s", info.Output)
	}
	for _, want := range []string{"flake check", "--no-update-lock-file", "build --dry-run", "#nixosConfigurations.web.config.system.build.toplevel", "staged content"} {
		if !strings.Contains(info.Output, want) {
			t.Fatalf("output lacks %q:\n%s", want, info.Output)
		}
	}
	if strings.Contains(info.Output, "unstaged edit") {
		t.Fatalf("check saw unstaged content:\n%s", info.Output)
	}
	if st := must[Status](t)(s.Status(ctx)); !st.StagedChecked {
		t.Fatal("staged tree not marked checked after a passing check")
	}
	must[string](t)(s.Commit(ctx, "feat: a", false))

	// New staged content needs a new check; force overrides.
	ok(t, s.Stage(ctx, nil))
	_, err = s.Commit(ctx, "feat: b", false)
	isErr(t, err, ErrNotChecked)
	must[string](t)(s.Commit(ctx, "feat: b", true))
}

// A restart (comin redeploying the console, say) must not forget which trees
// passed: commit and push would be refused until the checks ran again.
func TestPassedChecksSurviveARestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "checks.json")
	s := newService(t)
	ok(t, s.Jobs.PersistChecks(path))
	write(t, s.Repo, "a.nix", "x\n")
	ok(t, s.Stage(ctx, nil))
	check(t, s)
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("checks.json: %v %v", fi, err)
	}

	again := NewService(s.Repo)
	ok(t, again.Jobs.PersistChecks(path))
	if st := must[Status](t)(again.Status(ctx)); !st.StagedChecked {
		t.Fatal("the passed check was forgotten after a restart")
	}
	must[string](t)(again.Commit(ctx, "feat: a", false))

	ok(t, os.WriteFile(path, []byte(`{"passed":["`), 0o600)) // torn by hand: the writes themselves are atomic
	broken := NewService(s.Repo)
	broken.Jobs.Nix = s.Jobs.Nix
	ok(t, broken.Jobs.PersistChecks(path))
	write(t, s.Repo, "b.nix", "y\n")
	ok(t, s.Stage(ctx, nil))
	if st := must[Status](t)(broken.Status(ctx)); st.StagedChecked {
		t.Fatal("an unreadable file passed a tree")
	}
	check(t, broken)
	tree := must[Status](t)(broken.Status(ctx)).StagedTree
	if b := must[[]byte](t)(os.ReadFile(path)); !strings.Contains(string(b), tree) {
		t.Fatalf("the unreadable file was not replaced: %s", b)
	}
}

// A check that passed stays passed when the file cannot be written, and says so.
func TestPassedCheckThatCannotBeSaved(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	ok(t, s.Jobs.PersistChecks(filepath.Join(t.TempDir(), "gone", "checks.json")))
	write(t, s.Repo, "a.nix", "x\n")
	ok(t, s.Stage(ctx, nil))
	info := wait(t, must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check"})))
	if info.State != "passed" || !strings.Contains(info.Output, "saving that failed") {
		t.Fatalf("job %s:\n%s", info.State, info.Output)
	}
	if st := must[Status](t)(s.Status(ctx)); !st.StagedChecked {
		t.Fatal("the pass was lost with the file")
	}
}

// The list is capped; a tree that passes again counts as new.
func TestPassedChecksKeepTheNewest(t *testing.T) {
	s := newService(t)
	js := s.Jobs
	pass := func(i int) { js.pass(CheckPass{Tree: fmt.Sprintf("%040x", i)}) }
	for i := range keepChecks + 1 {
		pass(i)
	}
	pass(1)
	pass(keepChecks + 1)
	if js.Passed(fmt.Sprintf("%040x", 0)) || js.Passed(fmt.Sprintf("%040x", 2)) {
		t.Fatal("the oldest passed trees were kept past the cap")
	}
	if !js.Passed(fmt.Sprintf("%040x", 1)) || !js.Passed(fmt.Sprintf("%040x", keepChecks+1)) || len(js.passedOrder) != keepChecks {
		t.Fatalf("kept %d trees; the newest are missing", len(js.passedOrder))
	}
}

func TestFailingCheckDoesNotPass(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	write(t, s.Repo, "a.nix", "x\n")
	ok(t, s.Stage(ctx, nil))
	j := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check", Targets: []string{"nixosConfigurations.broken.config.system.build.toplevel"}}))
	info := wait(t, j)
	if info.State != "failed" || !strings.Contains(info.Output, "error: broken target") {
		t.Fatalf("job %+v", info)
	}
	if st := must[Status](t)(s.Status(ctx)); st.StagedChecked {
		t.Fatal("failed check marked the tree as checked")
	}
}

// gateNix holds every nix flake check until the file $RELEASE exists, and
// writes a flake.lock for nix flake lock, so a test can keep a check running.
// Its flake has no machines.
const gateNix = `#!/bin/sh
case "$*" in *" hash path "*) echo sha256-fake; exit 0 ;; esac
case "$*" in *"eval --json"*) echo '{"nixos":[],"home":[],"darwin":[]}'; exit 0 ;; esac
echo "nix $*"
case "$*" in
  *"flake check"*) while [ ! -f "$RELEASE" ]; do sleep 0.02; done ;;
  *"flake lock"*) for a in "$@"; do case "$a" in path:*) d="${a#path:}" ;; esac; done; echo '{}' > "$d/flake.lock" ;;
esac
`

// gatedService runs checks that wait for release().
func gatedService(t *testing.T) (*Service, func()) {
	t.Helper()
	s := newService(t)
	s.Jobs.Nix = script(t, "nix", gateNix)
	// These tests are about the lanes: the held check's nix flake check keeps one evaluation slot,
	// the fleet model the check queues gets the other (TestOneNixEvaluationAtATime has one).
	s.Jobs.EvalJobs = 2
	release := filepath.Join(t.TempDir(), "release")
	t.Setenv("RELEASE", release)
	t.Cleanup(func() { os.WriteFile(release, nil, 0o644) }) // never leave a worker waiting
	return s, func() { ok(t, os.WriteFile(release, nil, 0o644)) }
}

func TestChecksRunOneAtATimeInOrder(t *testing.T) {
	ctx := context.Background()
	s, release := gatedService(t)
	a := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check"}))
	b := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check", Targets: []string{"x"}})) // the same request would join a
	for a.Info(false).State != "running" {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if st := b.Info(false).State; st != "queued" {
		t.Fatalf("second check %s while the first runs, want queued", st)
	}
	release()
	ai, bi := wait(t, a), wait(t, b)
	if bi.Started.Before(ai.Finished) {
		t.Fatalf("checks overlapped: a finished %s, b started %s", ai.Finished, bi.Started)
	}
	list := slices.DeleteFunc(s.Jobs.List(), func(j JobInfo) bool { return j.Kind == "model" }) // the fleet the checks compare
	if len(list) != 2 || list[0].ID != b.ID || list[0].Output != "" {
		t.Fatalf("list %+v", list)
	}
	if got, ok := s.Jobs.Get(a.ID); !ok || got != a {
		t.Fatal("Get did not find the job")
	}
}

// A check can run for half an hour: lock, update, the fleet model and the
// search indexes have their own lane and do not wait for it.
func TestACheckDoesNotHoldUpTheOtherJobs(t *testing.T) {
	ctx := context.Background()
	s, release := gatedService(t)
	check := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check"}))
	lock := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "lock"}))
	if info := wait(t, lock); info.State != "passed" {
		t.Fatalf("lock: %+v", info)
	}
	if st := check.Info(false).State; st != "running" {
		t.Fatalf("check %s, want still running", st)
	}
	release()
	if info := wait(t, check); info.State != "passed" {
		t.Fatalf("check: %+v", info)
	}
}

// Jobs keep finishing in one lane while the other runs a long job: the list
// forgets the oldest finished ones, never the running one.
func TestFinishedJobsAreForgottenBehindARunningOne(t *testing.T) {
	ctx := context.Background()
	s, release := gatedService(t)
	defer release()
	check := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check"}))
	var first *Job
	for i := 0; i < keepJobs; i++ {
		j := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "lock"}))
		if first == nil {
			first = j
		}
		wait(t, j)
	}
	list := s.Jobs.List()
	if len(list) != keepJobs || list[len(list)-1].ID != check.ID {
		t.Fatalf("%d jobs listed, the oldest %s; want %d with the running check %s kept", len(list), list[len(list)-1].ID, keepJobs, check.ID)
	}
	if _, ok := s.Jobs.Get(first.ID); ok {
		t.Fatal("the oldest finished job is still kept")
	}
}

// lockNix plays nix flake lock and update: it lists the flake it was given
// and prints its flake.nix, then writes flake.lock there. With TOUCH set it
// also changes that file in the working copy, like a save during the lock.
const lockNix = `#!/bin/sh
echo "nix $*"
for a in "$@"; do case "$a" in path:*) d="${a#path:}" ;; esac; done
(cd "$d" && find . -mindepth 1 | LC_ALL=C sort)
echo "flake.nix: $(cat "$d/flake.nix")"
printf 'locked by %s\n' "$3 $4" > "$d/flake.lock"
[ -z "$TOUCH" ] || echo changed > "$TOUCH"
case "$*" in *broken*) exit 1 ;; esac
`

func fileText(t *testing.T, r *Repo, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(r.Dir, p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func lockService(t *testing.T) *Service {
	t.Helper()
	s := NewService(newRepo(t))
	s.Jobs.Nix = script(t, "nix", lockNix)
	return s
}

// Lock and update run on an export of the tracked files plus flake.nix and
// flake.lock, as they are in the working copy, and copy flake.lock back:
// untracked and ignored files and .git never reach the world-readable store.
func TestLockAndUpdateRunOnAnExport(t *testing.T) {
	ctx := context.Background()
	s := lockService(t)
	write(t, s.Repo, "flake.nix", "{ committed }\n")
	write(t, s.Repo, ".gitignore", "ignored.txt\n")
	write(t, s.Repo, "hosts/a.nix", "{ }\n")
	commitAll(t, s.Repo, "init")
	write(t, s.Repo, "flake.nix", "{ edited }\n")
	write(t, s.Repo, "secret.txt", "untracked\n")
	write(t, s.Repo, "ignored.txt", "ignored\n")
	ok(t, s.Repo.Delete("hosts/a.nix"))

	info := wait(t, must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "lock"})))
	if info.State != "passed" {
		t.Fatalf("lock %s:\n%s", info.State, info.Output)
	}
	for _, leak := range []string{"secret.txt", "ignored.txt", "./.git\n", "hosts/a.nix", "path:" + s.Repo.Dir} {
		if strings.Contains(info.Output, leak) {
			t.Errorf("%q reached nix:\n%s", leak, info.Output)
		}
	}
	if !strings.Contains(info.Output, "./.gitignore\n./flake.nix\n") || !strings.Contains(info.Output, "flake.nix: { edited }") {
		t.Fatalf("nix did not get the working copy's tracked files:\n%s", info.Output)
	}
	if lock := fileText(t, s.Repo, "flake.lock"); lock != "locked by flake lock\n" {
		t.Fatalf("flake.lock = %q", lock)
	}

	info = wait(t, must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "update", Inputs: []string{"nixpkgs", "home-manager"}})))
	if info.State != "passed" || !strings.Contains(info.Output, "flake update nixpkgs home-manager --flake path:") ||
		!strings.Contains(info.Output, "./flake.lock") || strings.Contains(info.Output, s.Repo.Dir) {
		t.Fatalf("update %s:\n%s", info.State, info.Output)
	}
	if lock := fileText(t, s.Repo, "flake.lock"); lock != "locked by flake update\n" {
		t.Fatalf("flake.lock = %q", lock)
	}
	for _, bad := range []JobRequest{{Kind: "update", Inputs: []string{"--override-input"}}, {Kind: "rm"}, {Kind: "check", Targets: []string{"a\nb"}}} {
		_, err := s.Jobs.Submit(ctx, bad)
		isErr(t, err, ErrInvalid)
	}
}

// A new repository has nothing tracked yet (the starter flake is written but
// not staged), and must still lock before its first check.
func TestLockANewRepository(t *testing.T) {
	s := lockService(t)
	write(t, s.Repo, "flake.nix", "{ starter }\n")
	write(t, s.Repo, "hosts/example/default.nix", "{ }\n")
	info := wait(t, must[*Job](t)(s.Jobs.Submit(context.Background(), JobRequest{Kind: "lock"})))
	if info.State != "passed" || !strings.Contains(info.Output, "flake.nix: { starter }") || strings.Contains(info.Output, "hosts") {
		t.Fatalf("lock %s:\n%s", info.State, info.Output)
	}
	if lock := fileText(t, s.Repo, "flake.lock"); lock != "locked by flake lock\n" {
		t.Fatalf("flake.lock = %q", lock)
	}
}

// A flake.nix or flake.lock saved while Nix locked wins: the stale lock is not
// written over it, and a failed lock writes nothing.
func TestLockDoesNotOverwriteAConcurrentChange(t *testing.T) {
	ctx := context.Background()
	for _, f := range []string{"flake.lock", "flake.nix"} {
		s := lockService(t)
		write(t, s.Repo, "flake.nix", "{ }\n")
		write(t, s.Repo, "flake.lock", "old\n")
		t.Setenv("TOUCH", filepath.Join(s.Repo.Dir, f))
		info := wait(t, must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "lock"})))
		if info.State != "failed" || !strings.Contains(info.Output, "changed while") {
			t.Fatalf("%s: lock %s:\n%s", f, info.State, info.Output)
		}
		if lock := fileText(t, s.Repo, "flake.lock"); lock != map[string]string{"flake.lock": "changed\n", "flake.nix": "old\n"}[f] {
			t.Fatalf("%s: flake.lock = %q", f, lock)
		}
	}
	s := lockService(t)
	write(t, s.Repo, "flake.nix", "{ }\n")
	info := wait(t, must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "update", Inputs: []string{"broken"}})))
	if _, err := os.Stat(filepath.Join(s.Repo.Dir, "flake.lock")); info.State != "failed" || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed update: %s, flake.lock %v", info.State, err)
	}
}

func TestTargets(t *testing.T) {
	s := newService(t)
	got := must[[]Target](t)(s.Jobs.Targets(context.Background()))
	want := []Target{
		{Kind: "nixos", Name: "web", Attr: "nixosConfigurations.web.config.system.build.toplevel"},
		{Kind: "home", Name: "pablo@web", Attr: `homeConfigurations."pablo@web".activationPackage`},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("targets %+v", got)
	}
}

func TestFormat(t *testing.T) {
	s := newService(t)
	out := must[string](t)(s.Jobs.Format(context.Background(), "{ }"))
	if out != "formatted: { }\n" {
		t.Fatalf("format = %q", out)
	}
	_, err := s.Jobs.Format(context.Background(), "{ syntax-error")
	isErr(t, err, ErrSyntax)
	if !strings.Contains(err.Error(), "unexpected end of input") {
		t.Fatalf("nixfmt message lost: %v", err)
	}
}

func TestJobReadStreams(t *testing.T) {
	j := newJob("j1", JobRequest{Kind: "lock"})
	j.Write([]byte("hello "))
	chunk, done, waitCh := j.Read(0)
	if string(chunk) != "hello " || done {
		t.Fatalf("first read %q %v", chunk, done)
	}
	go func() { j.Write([]byte("world")); j.finish("passed") }()
	<-waitCh
	chunk, _, _ = j.Read(6)
	<-j.Done()
	rest, done, _ := j.Read(6 + len(chunk))
	if string(chunk)+string(rest) != "world" || !done {
		t.Fatalf("second read %q+%q %v", chunk, rest, done)
	}
}

func check(t *testing.T, s *Service) {
	t.Helper()
	if info := wait(t, must[*Job](t)(s.Jobs.Submit(context.Background(), JobRequest{Kind: "check"}))); info.State != "passed" {
		t.Fatalf("check failed:\n%s", info.Output)
	}
}

// A pull that rebases local commits produces a tree nobody checked; it must
// not reach the remote (and comin) until it is checked or the push is forced.
func TestPushNeedsACheckedHead(t *testing.T) {
	ctx := context.Background()
	r, other := remotePair(t)
	s := NewService(r)
	s.Jobs.Nix = script(t, "nix", fakeNix)

	write(t, r, "c.nix", "c\n")
	ok(t, s.Stage(ctx, nil))
	check(t, s)
	must[string](t)(s.Commit(ctx, "add c", false))
	must[string](t)(s.Push(ctx, false)) // checked commit: allowed

	gitOut(t, other, "pull", "-q")
	otherCommit(t, other, "d.nix", "d\n")
	must[string](t)(s.Pull(ctx)) // fast-forward: nothing of ours to push
	must[string](t)(s.Push(ctx, false))

	otherCommit(t, other, "e.nix", "e\n")
	write(t, r, "f.nix", "f\n")
	ok(t, s.Stage(ctx, nil))
	check(t, s)
	must[string](t)(s.Commit(ctx, "add f", false))
	must[string](t)(s.Pull(ctx)) // rebases "add f" onto e.nix: a new, unchecked tree
	_, err := s.Push(ctx, false)
	isErr(t, err, ErrNotChecked)
	if gitOut(t, other, "ls-remote", "origin", "main") == gitOut(t, r.Dir, "rev-parse", "HEAD") {
		t.Fatal("the unchecked rebase reached the remote")
	}
	check(t, s) // clean working copy: the staged tree is HEAD's tree
	must[string](t)(s.Push(ctx, false))

	write(t, r, "g.nix", "g\n")
	ok(t, s.Stage(ctx, nil))
	must[string](t)(s.Commit(ctx, "add g unchecked", true))
	_, err = s.Push(ctx, false)
	isErr(t, err, ErrNotChecked)
	must[string](t)(s.Push(ctx, true))
}

// Without a remote there is nothing to push, checked or not: say that first.
func TestPushWithoutRemoteSaysSoBeforeTheCheckGate(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	write(t, s.Repo, "a.nix", "1\n")
	ok(t, s.Stage(ctx, nil))
	must[string](t)(s.Commit(ctx, "unchecked", true))
	_, err := s.Push(ctx, false)
	isErr(t, err, ErrInvalid)
	if !strings.Contains(err.Error(), "remote") {
		t.Fatalf("message %q", err)
	}
}

// A nix that leaves a child holding its output (an ssh to a builder, a git
// fetch) must not keep a job past its time: the child dies with nix.
func TestNixTimeoutKillsItsChildren(t *testing.T) {
	pid := filepath.Join(t.TempDir(), "pid")
	js := &Jobs{Nix: script(t, "nix", "#!/bin/sh\nsleep 120 &\necho $! > '"+pid+"'\nwait\n")}
	for name, run := range map[string]func(context.Context) error{
		"step": func(ctx context.Context) error {
			return js.step(ctx, newJob("1", JobRequest{}), t.TempDir(), js.nixArgs("build"))
		},
		"eval": func(ctx context.Context) error {
			var out any
			return js.evalJSON(ctx, t.TempDir(), nil, "{ flakeRef }: 1", &out)
		},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		start := time.Now()
		err := run(ctx)
		cancel()
		if err == nil || !strings.Contains(err.Error(), "ran out of time") || time.Since(start) > 3*time.Second {
			t.Fatalf("%s: returned %q after %s", name, err, time.Since(start))
		}
		child, err := os.ReadFile(pid)
		ok(t, err)
		// It is killed, but there until the kernel ran its end, at the lowest priority, and init collected it.
		for end := time.Now().Add(5 * time.Second); exec.Command("kill", "-0", strings.TrimSpace(string(child))).Run() == nil; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: the child of nix still runs", name)
			}
		}
	}
}

// A client whose call timed out asks again: it gets the job already waiting or
// running for the same request, not a second one.
func TestARepeatedRequestGetsTheSameJob(t *testing.T) {
	ctx := context.Background()
	s, release := gatedService(t)
	// Every flake command waits for release, so each job stays queued or running.
	s.Jobs.Nix = script(t, "nix", strings.Replace(gateNix, `*"flake check"*)`, `*"flake "*)`, 1))
	check := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check", Targets: []string{"a", "b"}}))
	if again := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check", Targets: []string{"b", "a"}})); again != check {
		t.Fatalf("the same check queued twice: %s and %s", check.ID, again.ID)
	}
	if other := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check", Targets: []string{"a"}})); other == check {
		t.Fatal("a check of other targets shares the job")
	}
	lock := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "lock"}))
	if again := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "lock"})); again != lock {
		t.Fatal("the same lock queued twice")
	}
	update := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "update", Inputs: []string{"nixpkgs", "home-manager"}}))
	if again := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "update", Inputs: []string{"home-manager", "nixpkgs"}})); again != update {
		t.Fatal("the same update queued twice")
	}
	if all := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "update"})); all == update {
		t.Fatal("an update of every input shares the job of two")
	}
	release()
	wait(t, check)
	wait(t, update)
	if again := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "update", Inputs: []string{"nixpkgs", "home-manager"}})); again == update {
		t.Fatal("a finished job was given again")
	}
}

func TestCancel(t *testing.T) {
	ctx := context.Background()
	s, release := gatedService(t)
	running := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check"}))
	queued := must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check", Targets: []string{"x"}}))
	for running.Info(false).State != "running" {
		time.Sleep(5 * time.Millisecond)
	}
	must[*Job](t)(s.Jobs.Cancel(queued.ID))
	if info := queued.Info(true); info.State != "cancelled" || !info.Started.IsZero() {
		t.Fatalf("queued job: %+v", info)
	}
	must[*Job](t)(s.Jobs.Cancel(running.ID))
	if info := wait(t, running); info.State != "cancelled" || !strings.Contains(info.Output, "stopped: cancelled") {
		t.Fatalf("running job: %+v", info)
	}
	if st := must[Status](t)(s.Status(ctx)); st.StagedChecked {
		t.Fatal("a cancelled check counts as passed")
	}
	if _, err := s.Jobs.Cancel(running.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("cancelling a finished job: %v", err)
	}
	if _, err := s.Jobs.Cancel("j999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancelling no job: %v", err)
	}
	release()
	// The lane goes on: the next check runs and passes.
	if info := wait(t, must[*Job](t)(s.Jobs.Submit(ctx, JobRequest{Kind: "check"}))); info.State != "passed" {
		t.Fatalf("next check: %+v", info)
	}
}

// A cancelled evaluation leaves nothing behind: asking for the model again
// evaluates it again.
func TestCancelledModelIsNotKept(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	s.Jobs.Nix = script(t, "nix", "#!/bin/sh\ncase \"$*\" in *\" hash path \"*) echo sha256-fake; exit 0 ;; esac\nsleep 30\n")
	must[string](t)(s.Write("a.nix", "{}", ""))
	_, j, err := s.Jobs.Model(ctx, "working")
	if err != nil || j == nil {
		t.Fatalf("model: %v %v", j, err)
	}
	for j.Info(false).State != "running" {
		time.Sleep(5 * time.Millisecond)
	}
	must[*Job](t)(s.Jobs.Cancel(j.ID))
	if info := wait(t, j); info.State != "cancelled" {
		t.Fatalf("model job: %+v", info)
	}
	m, again, err := s.Jobs.Model(ctx, "working")
	if err != nil || m != nil || again == nil || again == j {
		t.Fatalf("after the cancel: model %v, job %v, %v", m, again, err)
	}
	s.Jobs.Cancel(again.ID)
	wait(t, again)
}
