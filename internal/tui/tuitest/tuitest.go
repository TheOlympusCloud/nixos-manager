// Package tuitest runs the console in the terminal against a real server for
// the tests of its views: a fixture fleet, with Nix, sops and the git remote
// played by scripts and folders.
package tuitest

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/fakesops"
	"github.com/TheOlympusCloud/nixos-manager/internal/server"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/templates"
)

// Main is the TestMain of a package that uses New.
func Main(m *testing.M) {
	fakesops.Main() // when a test runs this binary as sops, age-keygen or ssh-to-age
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Unsetenv("GIT_CONFIG_COUNT")
	os.Exit(m.Run())
}

// Console is a console logged in to a server of its own.
type Console struct {
	*app.Driver
	T      *testing.T
	Svc    *core.Service
	URL    string
	State  string // where the session and choices are kept
	Editor func(name, text string) string
	Fails  error // how the editor ends

	mu    sync.Mutex
	calls []string // the requests the server got
	fails map[string]string
	late  map[string]func()
}

func root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "../../..")
}

// Machines of the fixture fleet: homeserver and workstation are Editable here,
// pi is Code only, oldbox does not evaluate; pablo@laptop is a standalone home.
// main has two commits: the machines, then a change to homeserver; both are
// pushed to a bare repository. modules/common.nix has a change not staged yet.
const (
	Password = "pw"
	managed  = `{
  "packages": ["%s"],
  "settings": { "services": { "fail2ban": { "enable": true } } }
}
`
)

// New starts a server with the fixture fleet, and a console 140 by 200 cells
// logged in to it: tall, so that most pages show whole.
func New(t *testing.T) *Console { return NewSized(t, 140, 200) }

// NewSized is New for a console of another size.
func NewSized(t *testing.T, w, h int) *Console {
	t.Helper()
	c := Serve(t)
	a, err := tui.New(c.URL, c.State)
	if err != nil {
		t.Fatal(err)
	}
	c.Driver = app.Drive(a, w, h, func(file string) error {
		b, err := os.ReadFile(file)
		if err != nil || c.Editor == nil {
			return err
		}
		if err := os.WriteFile(file, []byte(c.Editor(filepath.Base(file), string(b))), 0o600); err != nil {
			return err
		}
		return c.Fails
	})
	t.Cleanup(a.Close)
	c.Settle()
	c.Type(Password)
	c.Press("enter")
	c.Wait("OK")
	return c
}

// Serve starts the server alone.
func Serve(t *testing.T) *Console {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	data := t.TempDir()
	remote := filepath.Join(t.TempDir(), "nixos-config.git")
	must(exec.Command("git", "init", "-q", "--bare", "-b", "main", remote).Run())
	repo, err := core.OpenRepoSSH(filepath.Join(data, "repo"), remote, "Ada Lovelace", "ada@example.invalid", filepath.Join(data, "ssh"))
	must(err)
	_, err = repo.Seed(templates.Fleet)
	must(err)
	write := func(path, text string) {
		t.Helper()
		_, hash, err := repo.Read(path)
		if err != nil {
			hash = ""
		}
		_, err = repo.Write(path, text, hash)
		must(err)
	}
	lock, err := os.ReadFile(filepath.Join(root(), "internal/core/testdata/fleet/flake.lock"))
	must(err)
	write("flake.lock", string(lock))
	for host, pkg := range map[string]string{"homeserver": "restic", "workstation": "vscode"} {
		write("hosts/"+host+"/managed.json", fmt.Sprintf(managed, pkg))
	}
	for _, host := range []string{"homeserver", "workstation", "pi", "oldbox"} {
		write("hosts/"+host+"/default.nix", "{ pkgs, ... }:\n{\n  networking.hostName = \""+host+"\";\n}\n")
	}
	write("homes/pablo@laptop/managed.json", "{\n  \"packages\": [\"bat\"],\n  \"settings\": {}\n}\n")
	write("modules/common.nix", "{ ... }:\n{\n  time.timeZone = \"Europe/Madrid\";\n}\n")
	commit := func(message string) string {
		t.Helper()
		must(repo.Stage(ctx, nil))
		sha, err := repo.Commit(ctx, message)
		must(err)
		return sha
	}
	first := commit("Add the machines")
	write("hosts/homeserver/managed.json", fmt.Sprintf(managed, `restic", "rclone`))
	second := commit("Install rclone on homeserver")
	_, err = repo.Push(ctx)
	must(err)
	write("modules/common.nix", "{ ... }:\n{\n  time.timeZone = \"Europe/London\";\n}\n")

	svc := core.NewService(repo)
	svc.Jobs.Nix = filepath.Join(root(), "scripts/dev/fake-nix")
	cat := filepath.Join(t.TempDir(), "nixfmt")
	must(os.WriteFile(cat, []byte("#!/bin/sh\nsed 's/  *$//'\n"), 0o755)) // it only strips spaces at the end of lines
	svc.Jobs.Nixfmt = cat
	svc.Jobs.EvalOnly = true
	releases := httptest.NewServer(http.FileServer(http.Dir(filepath.Join(root(), "internal/core/testdata/releases"))))
	t.Cleanup(releases.Close)
	svc.Jobs.Releases = releases.URL
	svc.ISOs, err = core.OpenISOs(filepath.Join(data, "isos"), svc.Jobs)
	must(err)
	svc.Deploys, err = core.OpenDeployments(data, repo)
	must(err)
	svc.Deploys.Systems = svc.Jobs
	tools := fakesops.Tools(t)
	svc.Secrets = core.OpenSecrets(data, repo)
	svc.Secrets.Sops, svc.Secrets.AgeKeygen, svc.Secrets.SSHToAge = tools.Sops, tools.AgeKeygen, tools.SSHToAge
	svc.Secrets.ModulesOn = svc.Jobs.ModulesOn
	notifier, err := core.OpenNotifier(data, svc)
	must(err)
	svc.Updates, err = core.OpenUpdates(data, svc)
	must(err)
	// homeserver runs the last commit, workstation the one before; the last one failed on pi.
	now := time.Now()
	for _, in := range []core.ReportIn{
		{Host: "homeserver", Commit: second, Ref: "main", Status: "done", At: now.Add(-time.Hour).Unix()},
		{Host: "workstation", Commit: first, Ref: "main", Status: "done", At: now.Add(-3 * time.Hour).Unix()},
		{Host: "pi", Commit: first, Ref: "main", Status: "done", At: now.Add(-3 * time.Hour).Unix()},
		{Host: "pi", Commit: second, Ref: "main", Status: "failed", Error: "activation script failed", At: now.Add(-time.Hour).Unix()},
	} {
		must(svc.Deploys.Record(in, now))
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(Password), bcrypt.MinCost)
	must(err)
	a, err := auth.New(string(hash), filepath.Join(data, "tokens.json"))
	must(err)
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"behind_by": 0, "ahead_by": 0, "html_url": "https://github.com/TheOlympusCloud/nixos-manager/compare/abc...main"}`)
	}))
	t.Cleanup(github.Close)
	s := &server.Server{
		Svc: svc, Auth: a, MCP: http.NotFoundHandler(), UI: fs.FS(fstest.MapFS{"index.html": {Data: []byte("app")}}),
		Forgejo:    &core.Forgejo{Repo: repo, DataDir: data, EnvRemote: remote, Jobs: svc.Jobs},
		Notify:     notifier,
		SelfUpdate: &core.SelfUpdate{Version: "abc1234", API: github.URL + "/", Request: filepath.Join(data, "update-request"), Jobs: svc.Jobs},
	}
	c := &Console{T: t, Svc: svc, State: t.TempDir(), fails: map[string]string{}, late: map[string]func(){}}
	h := s.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		route := r.Method + " " + r.URL.Path
		c.calls = append(c.calls, route)
		why, meanwhile := c.fails[route], c.late[route]
		delete(c.late, route)
		c.mu.Unlock()
		if why != "" {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": why})
			return
		}
		if meanwhile != nil {
			answer := httptest.NewRecorder()
			h.ServeHTTP(answer, r)
			meanwhile()
			w.WriteHeader(answer.Code)
			w.Write(answer.Body.Bytes())
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c.URL = srv.URL
	return c
}

// Called counts the requests the server got for "METHOD /path".
func (c *Console) Called(route string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, r := range c.calls {
		if r == route {
			n++
		}
	}
	return n
}

// Fail has the server fail "METHOD /path" with a message; "" ends that.
func (c *Console) Fail(route, why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fails[route] = why
}

// Late has the server's next answer to "METHOD /path" arrive only after meanwhile.
func (c *Console) Late(route string, meanwhile func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.late[route] = meanwhile
}

// Meanwhile runs fn while another action waits, which Do would wait for too.
func (c *Console) Meanwhile(fn func(a *app.App)) {
	done := make(chan struct{})
	c.With(func(a *app.App) { a.Go(func() { fn(a); close(done) }) })
	<-done
}

// Go opens a route and waits until the view has what it asks for.
func (c *Console) Go(route string) {
	c.T.Helper()
	c.Do(func(a *app.App) { a.Open(route) })
}

// Has fails the test unless the screen shows every text.
func (c *Console) Has(texts ...string) {
	c.T.Helper()
	c.HasWith(func(*app.App) {}, texts...)
}

// HasWith is Has for the screen with a state fn makes.
func (c *Console) HasWith(fn func(a *app.App), texts ...string) {
	c.T.Helper()
	screen := c.With(fn)
	for _, s := range texts {
		if !strings.Contains(screen, s) {
			c.T.Fatalf("the screen does not show %q:\n%s", s, trim(screen))
		}
	}
}

// Lacks fails the test if the screen shows any of the texts.
func (c *Console) Lacks(texts ...string) {
	c.T.Helper()
	screen := c.Screen()
	for _, s := range texts {
		if strings.Contains(screen, s) {
			c.T.Fatalf("the screen shows %q:\n%s", s, trim(screen))
		}
	}
}

// Wait waits until the screen shows a text, for what takes longer than the
// actions: a job, a poll.
func (c *Console) Wait(text string) {
	c.T.Helper()
	for range 1000 {
		if strings.Contains(c.Screen(), text) {
			c.Settle()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.T.Fatalf("the screen never showed %q:\n%s", text, trim(c.Screen()))
}

// Tap clicks the first place that shows a text; the test fails when there is none.
func (c *Console) Tap(text string) { c.T.Helper(); c.TapNth(text, 0) }

// TapNth clicks the nth place, from 0, that shows a text.
func (c *Console) TapNth(text string, n int) {
	c.T.Helper()
	if !c.Click(text, n) {
		c.T.Fatalf("nothing on the screen to click says %q:\n%s", text, trim(c.Screen()))
	}
}

// File is a file of the working copy, "" when there is none.
func (c *Console) File(path string) string {
	text, _, _ := c.Svc.Read(path)
	return text
}

// trim drops the empty rows at the end of a screen.
func trim(s string) string {
	lines := strings.Split(s, "\n")
	last := 0
	for i, l := range lines[:len(lines)-1] {
		if strings.Trim(l, " │") != "" {
			last = i
		}
	}
	return strings.Join(lines[:min(len(lines), last+2)], "\n")
}
