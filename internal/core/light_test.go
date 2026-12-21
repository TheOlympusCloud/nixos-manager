package core

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeNixInstantiate plays nix-instantiate --parse: content with
// "syntax-error" does not parse, as Nix says it for stdin.
const fakeNixInstantiate = `#!/bin/sh
[ "$*" = "--parse -" ] || { echo "unexpected arguments: $*" >&2; exit 2; }
in=$(cat)
case "$in" in *syntax-error*)
  printf 'error: syntax error, unexpected end of file\n       at «stdin»:1:13:\n' >&2; exit 1 ;;
esac
echo '(parsed)'
`

// lightService is a service with a remote, in light mode saved in mode.json,
// with nix-instantiate next to its nix.
func lightService(t *testing.T) (*Service, string) {
	t.Helper()
	r, _ := remotePair(t)
	s := NewService(r)
	s.Jobs.Nix = script(t, "nix", fakeNix)
	ok(t, os.WriteFile(filepath.Join(filepath.Dir(s.Jobs.Nix), "nix-instantiate"), []byte(fakeNixInstantiate), 0o755))
	mode := filepath.Join(t.TempDir(), "mode.json")
	ok(t, s.Jobs.PersistMode(mode))
	if !s.Jobs.Light() {
		t.Fatal("a new install is not in light mode")
	}
	ok(t, s.Jobs.SetLight(true))
	return s, mode
}

// In light mode a commit only needs its Nix files to parse and a push needs
// no check, for a token too; PushChecked still asks for one.
func TestLightModeCommitsAndPushesWithoutACheck(t *testing.T) {
	ctx := context.Background()
	s, _ := lightService(t)
	token := WithCaller(ctx, Caller{Via: "token ci (K3J9QW2M4X1A)"})

	write(t, s.Repo, "a.nix", "{ }\n")
	write(t, s.Repo, "notes.txt", "syntax-error is fine outside Nix files\n")
	ok(t, s.Stage(ctx, nil))
	sha := must[string](t)(s.Commit(token, "feat: a", false))

	_, err := s.PushChecked(ctx)
	isErr(t, err, ErrNotChecked)
	must[string](t)(s.Push(token, false))
	if got := strings.TrimSpace(gitOut(t, s.Repo.Dir, "rev-parse", "origin/main")); got != sha {
		t.Fatalf("origin/main is %s, want %s", got, sha)
	}

	// PushChecked goes through once the commit passed a check, with nothing staged.
	write(t, s.Repo, "c.nix", "{ }\n")
	ok(t, s.Stage(ctx, nil))
	checked := must[string](t)(s.Commit(token, "feat: c", false))
	ok(t, passCheck(t, s))
	must[string](t)(s.PushChecked(ctx))
	if got := strings.TrimSpace(gitOut(t, s.Repo.Dir, "rev-parse", "origin/main")); got != checked {
		t.Fatalf("origin/main is %s, want the checked %s", got, checked)
	}

	// A file that does not parse is refused, named in Nix's error; a deleted one is not parsed.
	write(t, s.Repo, "hosts/web/default.nix", "{ syntax-error\n")
	ok(t, s.Repo.Delete("a.nix"))
	ok(t, s.Stage(ctx, nil))
	_, err = s.Commit(token, "feat: web", false)
	isErr(t, err, ErrSyntax)
	if msg := err.Error(); !strings.Contains(msg, "hosts/web/default.nix does not parse") || !strings.Contains(msg, "at hosts/web/default.nix:1:13") {
		t.Fatalf("error %q", msg)
	}
	// Only the staged content counts.
	write(t, s.Repo, "hosts/web/default.nix", "{ }\n")
	_, err = s.Commit(token, "feat: web", false)
	isErr(t, err, ErrSyntax)
	ok(t, s.Stage(ctx, nil))
	must[string](t)(s.Commit(token, "feat: web", false))

	// Back in full mode, the check is needed again.
	ok(t, s.Jobs.SetLight(false))
	write(t, s.Repo, "b.nix", "{ }\n")
	ok(t, s.Stage(ctx, nil))
	_, err = s.Commit(token, "feat: b", false)
	isErr(t, err, ErrNotChecked)
	_, err = s.Push(token, false)
	isErr(t, err, ErrNotChecked)
}

// Light mode survives a restart, and so does full mode once chosen, though a
// new install starts in light mode; an unreadable mode.json means full mode.
func TestLightModeIsSaved(t *testing.T) {
	s, mode := lightService(t)
	again := newJobs(s.Repo)
	ok(t, again.PersistMode(mode))
	if !again.Light() {
		t.Fatal("the restart forgot light mode")
	}
	if fi, err := os.Stat(mode); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode.json: %v %v", fi, err)
	}
	ok(t, again.SetLight(false))
	full := newJobs(s.Repo)
	ok(t, full.PersistMode(mode))
	if full.Light() {
		t.Fatal("the restart forgot full mode")
	}
	ok(t, os.WriteFile(mode, []byte("{"), 0o600))
	broken := newJobs(s.Repo)
	ok(t, broken.PersistMode(mode))
	if broken.Light() {
		t.Fatal("light mode from an unreadable file")
	}
}

// In light mode a pushed commit is fetched but not checked, and Health does
// not ask for a check of what comin deploys.
func TestLightModeChecksNoPushedCommit(t *testing.T) {
	s, f, fake := forgejoFleet(t)
	ok(t, s.Jobs.SetLight(true))
	clone := laptop(t, s)
	before := gitOut(t, clone, "rev-parse", "HEAD")
	otherCommit(t, clone, "hosts/web", "web kernel=2\n")
	sha := strings.TrimSpace(gitOut(t, clone, "rev-parse", "HEAD"))

	if code := deliver(t, f, "main", before, sha); code != 202 {
		t.Fatalf("hook: %d", code)
	}
	waitFor(t, "the fetch", func() bool { c, _, _ := s.Repo.Read("hosts/web"); return c == "web kernel=2\n" })
	time.Sleep(50 * time.Millisecond) // a check would be queued with the fetch
	for _, j := range s.Jobs.List() {
		if j.Commit == sha {
			t.Fatalf("light mode checked the pushed commit: %+v", j)
		}
	}
	if got := pushedFile(t, f); len(got) != 0 {
		t.Fatalf("waiting for a check: %+v", got)
	}
	if got := fake.states(sha); len(got) != 0 {
		t.Fatalf("statuses %v", got)
	}
	if tip := s.TipCheck(context.Background(), "main"); tip != nil {
		t.Fatalf("tip check in light mode: %+v", tip)
	}
}

// In light mode nothing that runs unasked evaluates the fleet: a commit, a
// push, the push webhook, Deployments and the notifier run no nix eval,
// search, build or flake check, and queue no job. The machines evaluate and
// build what they deploy.
func TestLightModeEvaluatesNothingByItself(t *testing.T) {
	ctx := context.Background()
	s, f, _ := forgejoFleet(t)
	ok(t, s.Jobs.SetLight(true))
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("NIXMGR_CALLS", calls)
	s.Jobs.Nix = script(t, "nix", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$NIXMGR_CALLS\"\nexec "+s.Jobs.Nix+" \"$@\"\n")
	ok(t, os.WriteFile(filepath.Join(filepath.Dir(s.Jobs.Nix), "nix-instantiate"), []byte(fakeNixInstantiate), 0o755))
	s.Deploys = must[*Deployments](t)(OpenDeployments(t.TempDir(), s.Repo))
	s.Deploys.Systems = s.Jobs
	before := len(s.Jobs.List())

	write(t, s.Repo, "hosts/web", "web kernel=2\n")
	ok(t, s.Stage(ctx, nil))
	sha := must[string](t)(s.Commit(ctx, "feat: web", false))
	must[string](t)(s.Push(ctx, false))
	clone := laptop(t, s)
	otherCommit(t, clone, "hosts/db", "db kernel=2\n")
	pushed := strings.TrimSpace(gitOut(t, clone, "rev-parse", "HEAD"))
	if code := deliver(t, f, "main", sha, pushed); code != 202 {
		t.Fatalf("hook: %d", code)
	}
	waitFor(t, "the fetch", func() bool { c, _, _ := s.Repo.Read("hosts/db"); return c == "db kernel=2\n" })
	now := time.Now()
	ok(t, s.Deploys.Record(ReportIn{Host: "web", Commit: sha, Status: "done", Current: storePath('a', "nixos-system-web")}, now))
	ok(t, s.Deploys.Record(ReportIn{Host: "db", Commit: pushed, Status: "failed", Error: "error: db does not evaluate"}, now))
	ov := must[DeployOverview](t)(s.Deployments(ctx))
	if len(ov.Machines) != 2 || ov.Machines[1].Host != "web" || ov.Machines[1].State != "behind" || ov.Machines[1].Expected != "" {
		t.Fatalf("deployments %+v", ov.Machines)
	}
	n := must[*Notifier](t)(OpenNotifier(t.TempDir(), s))
	es, looked := n.fleetEvents(ctx, now)
	if !looked["deploy"] || !slices.ContainsFunc(es, func(e Event) bool { return e.Key == "deploy-failed:db:"+pushed }) {
		t.Fatalf("the notifier saw %+v %v", es, looked)
	}
	n.Tick(ctx, now.Add(notifyWarmup))
	time.Sleep(100 * time.Millisecond) // a job queued by any of them would start

	b, _ := os.ReadFile(calls)
	for _, c := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		for _, bad := range []string{" eval ", " search ", " build ", " flake check "} {
			if strings.Contains(" "+c+" ", bad) {
				t.Errorf("ran nix %s", c)
			}
		}
	}
	if jobs := s.Jobs.List(); len(jobs) != before {
		t.Fatalf("queued %+v", jobs[:len(jobs)-before])
	}
}
