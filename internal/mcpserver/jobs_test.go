package mcpserver

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// slowNix is a nix whose flake check takes $CHECK_SECONDS and whose
// evaluations take $EVAL_SECONDS, for a flake without machines, or with
// $MACHINE, which does not evaluate. With $PIDFILE, a check leaves the sleeping
// child's pid there.
const slowNix = `#!/bin/sh
case "$*" in *" hash path "*) echo sha256-fake; exit ;; esac
case "$*" in *"eval --json"*) sleep "${EVAL_SECONDS:-0}"
  case "$*" in *nixmgr:host*) echo "error: broken" >&2; exit 1 ;; esac
  echo '{"nixos":['"${MACHINE:+\"$MACHINE\"}"'],"home":[],"darwin":[]}'; exit ;; esac
case "$*" in *"flake check"*)
  sleep "${CHECK_SECONDS:-0}" &
  [ -n "$PIDFILE" ] && echo $! > "$PIDFILE"
  wait ;;
esac
echo "nix $*"
`

func slowSession(t *testing.T) (*mcp.ClientSession, *core.Service) {
	t.Helper()
	cs, svc := session(t)
	nix := filepath.Join(t.TempDir(), "nix")
	if err := os.WriteFile(nix, []byte(slowNix), 0o755); err != nil {
		t.Fatal(err)
	}
	svc.Jobs.Nix = nix
	return cs, svc
}

func stageFile(t *testing.T, cs *mcp.ClientSession, path, content string) {
	t.Helper()
	for _, c := range []struct {
		name string
		args map[string]any
	}{{"write_file", map[string]any{"path": path, "content": content}}, {"stage", nil}} {
		if res := call(t, cs, c.name, c.args, nil); res.IsError {
			t.Fatalf("%s: %s", c.name, text(res))
		}
	}
}

func info(t *testing.T, svc *core.Service, id string) core.JobInfo {
	t.Helper()
	j, ok := svc.Jobs.Get(id)
	if !ok {
		t.Fatalf("no job %s", id)
	}
	return j.Info(false)
}

// pollJob calls get_job until the job has ended.
func pollJob(t *testing.T, cs *mcp.ClientSession, id string) jobOut {
	t.Helper()
	var job jobOut
	for range 30 {
		if res := call(t, cs, "get_job", map[string]any{"id": id, "wait": 1}, &job); res.IsError {
			t.Fatalf("get_job: %s", text(res))
		}
		if job.State != "queued" && job.State != "running" {
			return job
		}
	}
	t.Fatalf("job %s did not end: %+v", id, job)
	return job
}

// A tool answers with the job's state once wait is up, and get_job follows it.
func TestRunCheckAnswersAfterWait(t *testing.T) {
	cs, _ := slowSession(t)
	t.Setenv("CHECK_SECONDS", "5")
	stageFile(t, cs, "a.nix", "{ }\n")
	start := time.Now()
	var job jobOut
	if res := call(t, cs, "run_check", map[string]any{"wait": 1}, &job); res.IsError {
		t.Fatal(text(res))
	}
	if took := time.Since(start); job.ID == "" || job.Kind != "check" || job.State != "running" || took > 2*time.Second {
		t.Fatalf("after %s: %+v", took, job)
	}
	if job = pollJob(t, cs, job.ID); job.State != "passed" || job.Summary == nil {
		t.Fatalf("the check: %+v", job)
	}
	if res := call(t, cs, "get_job", map[string]any{"id": "j999"}, nil); !res.IsError || !strings.Contains(text(res), "no job") {
		t.Fatalf("an unknown job: %s", text(res))
	}
}

// A tool that needs the fleet's evaluation answers {id, kind, state, next}
// while it runs; called again once get_job says it passed, it answers.
func TestModelToolAnswersAgainOnceTheJobPassed(t *testing.T) {
	cs, _ := slowSession(t)
	t.Setenv("EVAL_SECONDS", "1")
	t.Setenv("MACHINE", "oldbox")
	var p pending
	if res := call(t, cs, "fleet_overview", map[string]any{"wait": 0}, &p); res.IsError || p.ID == "" || p.Kind != "model" || !strings.Contains(p.Next, "fleet_overview again") {
		t.Fatalf("while it evaluates: %s", text(res))
	}
	if job := pollJob(t, cs, p.ID); job.State != "passed" || !slices.Equal(job.Failed, []string{"oldbox"}) {
		t.Fatalf("the evaluation: %+v", job)
	}
	var ov struct {
		Hosts []struct{ Name string }
		ID    string
	}
	if res := call(t, cs, "fleet_overview", map[string]any{"wait": 0}, &ov); res.IsError || ov.Hosts == nil || ov.ID != "" {
		t.Fatalf("once it passed: %s", text(res))
	}
}

// idleConn fails a read when nothing arrived for idle, as a reverse proxy's
// read timeout does (openresty's proxy_read_timeout).
type idleConn struct {
	net.Conn
	idle time.Duration
}

func (c idleConn) Read(b []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(c.idle))
	return c.Conn.Read(b)
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// Through a proxy that cuts a request quiet for 2 s, a 6 s check comes back
// with wait 1 and get_job, never as a proxy error.
func TestJobsWorkBehindAProxyThatCutsQuietRequests(t *testing.T) {
	_, svc := slowSession(t)
	t.Setenv("CHECK_SECONDS", "6")
	verify := func(ctx context.Context, token string, _ *http.Request) (*mcpauth.TokenInfo, error) {
		return &mcpauth.TokenInfo{Scopes: []string{string(auth.ScopeFull)}, Expiration: time.Now().Add(time.Hour)}, nil
	}
	backend := httptest.NewServer(mcpauth.RequireBearerToken(verify, nil)(Handler(svc, "test", 0)))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.Transport = &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		return idleConn{c, 2 * time.Second}, err
	}}
	front := httptest.NewServer(proxy)
	defer front.Close()

	ctx := context.Background()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: front.URL, HTTPClient: &http.Client{Transport: bearer("t")}, MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	stageFile(t, cs, "a.nix", "{ }\n")
	var job jobOut
	if res := call(t, cs, "run_check", map[string]any{"wait": 1}, &job); res.IsError || job.State != "running" {
		t.Fatalf("run_check: %s", text(res))
	}
	// The proxy does cut a quiet request: a wait past its timeout fails.
	if _, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_job", Arguments: map[string]any{"id": job.ID, "wait": 3}}); err == nil {
		t.Fatal("a 3 s wait came through a proxy that cuts at 2 s")
	}
	if job = pollJob(t, cs, job.ID); job.State != "passed" || job.Summary == nil {
		t.Fatalf("the check: %+v", job)
	}
}

// A retry while the first check is queued gets the same job.
func TestRepeatedRunCheckJoinsTheQueuedJob(t *testing.T) {
	cs, svc := slowSession(t)
	t.Setenv("CHECK_SECONDS", "30")
	stageFile(t, cs, "a.nix", "{ }\n")
	var first, queued, again jobOut
	call(t, cs, "run_check", map[string]any{"wait": 0}, &first) // runs, and keeps the check lane busy
	stageFile(t, cs, "b.nix", "{ }\n")
	call(t, cs, "run_check", map[string]any{"wait": 0}, &queued)
	call(t, cs, "run_check", map[string]any{"wait": 0}, &again)
	if queued.State != "queued" || again.ID != queued.ID || queued.ID == first.ID {
		t.Fatalf("first %+v, then %+v and %+v", first, queued, again)
	}
	checks := 0
	for _, j := range svc.Jobs.List() {
		if j.Kind == "check" && j.Tree == info(t, svc, queued.ID).Tree {
			checks++
		}
	}
	if checks != 1 {
		t.Fatalf("%d checks of the staged tree", checks)
	}
	for _, id := range []string{queued.ID, first.ID} {
		call(t, cs, "cancel_job", map[string]any{"id": id}, nil)
	}
}

// cancel_job kills a running check and what nix started; a read token cannot.
func TestCancelJob(t *testing.T) {
	cs, svc := slowSession(t)
	pid := filepath.Join(t.TempDir(), "pid")
	t.Setenv("CHECK_SECONDS", "60")
	t.Setenv("PIDFILE", pid)
	stageFile(t, cs, "a.nix", "{ }\n")
	var job jobOut
	call(t, cs, "run_check", map[string]any{"wait": 0}, &job)
	var child []byte
	for range 200 {
		if child, _ = os.ReadFile(pid); len(child) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(child) == 0 {
		t.Fatal("the check did not start nix flake check")
	}

	reader := connect(t, svc, auth.ScopeRead)
	if res, err := reader.CallTool(context.Background(), &mcp.CallToolParams{Name: "cancel_job", Arguments: map[string]any{"id": job.ID}}); err == nil && !res.IsError {
		t.Fatal("a read token cancelled a job")
	}
	if st := info(t, svc, job.ID).State; st != "running" {
		t.Fatalf("after the read token: %s", st)
	}

	var out jobOut
	if res := call(t, cs, "cancel_job", map[string]any{"id": job.ID}, &out); res.IsError || out.State != "cancelled" {
		t.Fatalf("cancel_job: %s", text(res))
	}
	if exec.Command("kill", "-0", strings.TrimSpace(string(child))).Run() == nil {
		t.Fatal("the child of nix still runs")
	}
	if res := call(t, cs, "cancel_job", map[string]any{"id": job.ID}, nil); !res.IsError || !strings.Contains(text(res), "already finished") {
		t.Fatalf("cancelling it again: %s", text(res))
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.invalid"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestDeleteBranchTool(t *testing.T) {
	cs, svc := session(t)
	dir := svc.Repo.Dir
	os.WriteFile(filepath.Join(dir, "a.nix"), []byte("{ }\n"), 0o644)
	gitIn(t, dir, "add", "a.nix")
	gitIn(t, dir, "commit", "-qm", "first")
	gitIn(t, dir, "branch", "merged")
	gitIn(t, dir, "switch", "-qc", "work")
	os.WriteFile(filepath.Join(dir, "b.nix"), []byte("{ }\n"), 0o644)
	gitIn(t, dir, "add", "b.nix")
	gitIn(t, dir, "commit", "-qm", "an idea")

	refused := func(name, why string, args map[string]any) {
		t.Helper()
		if res := call(t, cs, "delete_branch", args, nil); !res.IsError || !strings.Contains(text(res), why) {
			t.Fatalf("deleting %s: %s", name, text(res))
		}
	}
	refused("work", "current", map[string]any{"name": "work", "discard_unmerged": true})
	gitIn(t, dir, "switch", "-q", "main")
	refused("work", "not known yet", map[string]any{"name": "work", "discard_unmerged": true}) // until the evaluation says what the machines deploy
	call(t, cs, "fleet_overview", nil, nil)
	refused("main", "current", map[string]any{"name": "main"}) // the current branch here, and the deployed one
	refused("work", "an idea", map[string]any{"name": "work"})

	var d core.BranchDeleted
	if res := call(t, cs, "delete_branch", map[string]any{"name": "merged"}, &d); res.IsError || len(d.Dropped) != 0 || d.Remote {
		t.Fatalf("merged: %s", text(res))
	}
	if res := call(t, cs, "delete_branch", map[string]any{"name": "work", "discard_unmerged": true}, &d); res.IsError || len(d.Dropped) != 1 || d.Dropped[0].Subject != "an idea" {
		t.Fatalf("work: %s", text(res))
	}
	var b core.Branches
	if call(t, cs, "list_branches", nil, &b); strings.Join(b.Branches, " ") != "main" {
		t.Fatalf("left: %v", b.Branches)
	}
	if res, err := connect(t, svc, auth.ScopeEdit).CallTool(context.Background(), &mcp.CallToolParams{Name: "delete_branch", Arguments: map[string]any{"name": "x"}}); err == nil && !res.IsError {
		t.Fatal("an edit token may delete a branch")
	}
}

// Every reading tool, with its defaults, on the fixture fleet: each result
// fits in the 20 KB a client may cut it at.
func TestReadResultsFit(t *testing.T) {
	cs := fleetSession(t)
	var p pending
	call(t, cs, "fleet_overview", map[string]any{"wait": 0}, &p)
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"list_files", nil}, {"read_file", map[string]any{"path": "flake.lock"}}, {"status", nil}, {"diff", nil}, {"log", nil},
		{"list_branches", nil}, {"fleet_overview", nil}, {"fleet_insights", nil}, {"deployments", nil}, {"get_job", map[string]any{"id": p.ID}},
		{"compare_option", map[string]any{"names": []string{"services.openssh.enable", "networking.hostName"}}},
		{"host_details", map[string]any{"host": "workstation"}}, {"model_diff", nil},
		{"search_packages", map[string]any{"query": "a"}}, {"search_options", map[string]any{"host": "workstation", "query": "services"}},
		{"list_targets", nil}, {"list_secrets", nil}, {"list_modules", nil}, {"fleet_dependencies", nil},
	} {
		if c.name == "search_packages" && !haveBrotli(t) {
			continue
		}
		res := call(t, cs, c.name, c.args, nil)
		if n := len(text(res)); res.IsError || n > 20000 || strings.Contains(text(res), `"next"`) {
			t.Errorf("%s: %d bytes: %.200s", c.name, n, text(res))
		}
	}
}

// updateNix answers nix flake update after $UPDATE_SECONDS by moving nixpkgs
// to a new revision in the flake.lock of the flake it is given.
const updateNix = `#!/bin/sh
case "$*" in *" hash path "*) echo sha256-fake; exit ;; esac
case "$*" in *"eval --json"*) echo '{"nixos":[],"home":[],"darwin":[]}'; exit ;; esac
case "$*" in *"flake update"*)
  sleep "${UPDATE_SECONDS:-0}"
  for a in "$@"; do case "$a" in path:*) d="${a#path:}" ;; esac; done
  sed 's/"rev": "old"/"rev": "new"/; s/"lastModified": 1/"lastModified": 2/' "$d/flake.lock" > "$d/flake.lock.new" && mv "$d/flake.lock.new" "$d/flake.lock" ;;
esac
echo "nix $*"
`

const lockWith = `{"nodes": {"root": {"inputs": {"nixpkgs": "nixpkgs"}},
 "nixpkgs": {"locked": {"type": "github", "owner": "NixOS", "repo": "nixpkgs", "rev": "old", "lastModified": 1}, "original": {"type": "github", "owner": "NixOS", "repo": "nixpkgs"}}},
 "root": "root", "version": 7}
`

// A flake_update polled with get_job comes back with what it changed.
func TestGetJobGivesAnUpdatesResult(t *testing.T) {
	cs, svc := session(t)
	nix := filepath.Join(t.TempDir(), "nix")
	os.WriteFile(nix, []byte(updateNix), 0o755)
	svc.Jobs.Nix = nix
	t.Setenv("UPDATE_SECONDS", "2")
	stageFile(t, cs, "flake.lock", lockWith)
	var job jobOut
	if res := call(t, cs, "flake_update", map[string]any{"inputs": []string{"nixpkgs"}, "wait": 0}, &job); res.IsError || job.State == "passed" || job.Result != nil {
		t.Fatalf("flake_update: %s", text(res))
	}
	job = pollJob(t, cs, job.ID)
	if job.State != "passed" || job.Result == nil || len(job.Result.Inputs) != 1 {
		t.Fatalf("the update: %+v", job)
	}
	if c := job.Result.Inputs[0]; c.Name != "nixpkgs" || c.Status != "updated" || c.FromRev != "old" || c.ToRev != "new" || c.CompareURL == "" {
		t.Fatalf("the change: %+v", c)
	}
	if lock, _, err := svc.Read("flake.lock"); err != nil || !strings.Contains(lock, `"rev": "new"`) {
		t.Fatalf("flake.lock in the working copy: %v\n%s", err, lock)
	}
}
