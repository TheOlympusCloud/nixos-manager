package nix

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// host is a stand-in for the server's host: /etc/nixos with a lock, the system
// profile, and the commands the update runs, on PATH.
type host struct {
	dir, script string
	env         []string
}

func (h host) path(name string) string { return filepath.Join(h.dir, name) }

func (h host) read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(h.path(name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// system is the name of the system the profile points at.
func (h host) system(t *testing.T) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(h.path("profile"))
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Base(p)
}

// newHost makes one whose nixos-rebuild does what rebuild says (sh) and whose
// nixos-manager answers with status.
func newHost(t *testing.T, rebuild string, status int) host {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	t.Cleanup(srv.Close)
	h := host{dir: t.TempDir()}
	for _, d := range []string{"bin", "run", "nixos", "old/bin", "new/bin"} {
		if err := os.MkdirAll(h.path(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	body, err := os.ReadFile("self-update.sh")
	if err != nil {
		t.Fatal(err)
	}
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("needs curl")
	}
	for name, text := range map[string]string{
		"nixos/flake.lock": "old lock\n",
		"bin/nix":          "#!/bin/sh\necho \"nix $*\"\necho 'new lock' > '" + h.path("nixos/flake.lock") + "'\n",
		"bin/nixos-rebuild": "#!/bin/sh\necho \"nixos-rebuild $*\"\ncp '" + h.path("run/state") + "' '" + h.path("seen") + "'\n" +
			"switch() { ln -sfn '" + h.path("new") + "' '" + h.path("profile") + "'; }\n" + rebuild + "\n",
		"bin/nix-env":                     "#!/bin/sh\n[ \"$1 $3\" = '--profile --set' ] && ln -sfn \"$4\" \"$2\"\n",
		"bin/curl":                        "#!/bin/sh\nexec " + curl + " \"$@\" --retry 1 --retry-delay 0\n", // the last one counts
		"old/bin/switch-to-configuration": "#!/bin/sh\necho \"old system: $1\"\n",
		// As writeShellApplication assembles it in module.nix.
		"update": "#!/usr/bin/env bash\nset -o errexit\nset -o nounset\nset -o pipefail\nflake='" + h.path("nixos") + "#nixos-manager'\nurl='" + srv.URL + "'\nprofile='" + h.path("profile") + "'\n" + string(body),
	} {
		if err := os.WriteFile(h.path(name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(h.path("old"), h.path("profile")); err != nil {
		t.Fatal(err)
	}
	h.script = h.path("update")
	h.env = append(os.Environ(), "PATH="+h.path("bin")+":"+os.Getenv("PATH"), "RUNTIME_DIRECTORY="+h.path("run"))
	return h
}

// run runs the update as systemd does: the script, then again with "stopped"
// and how it ended. It returns the state left.
func (h host) run(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("bash", h.script)
	cmd.Env = h.env
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	result := "success"
	if err != nil {
		result = "exit-code"
	}
	return h.stopped(t, result)
}

func (h host) stopped(t *testing.T, result string) string {
	t.Helper()
	cmd := exec.Command("bash", h.script, "stopped")
	cmd.Env = append(h.env, "SERVICE_RESULT="+result)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stopped: %v\n%s", err, out)
	}
	return h.read(t, "run/state")
}

func TestSelfUpdateInstallsTheNewVersion(t *testing.T) {
	h := newHost(t, "switch", 200)
	os.WriteFile(h.path("run/log"), []byte("an earlier update\n"), 0o644)
	if s := h.run(t); s != "done" {
		t.Fatalf("state %q", s)
	}
	if h.read(t, "nixos/flake.lock") != "new lock" || h.system(t) != "new" || h.read(t, "seen") != "building" {
		t.Fatalf("lock %q, system %s, state while it built %q", h.read(t, "nixos/flake.lock"), h.system(t), h.read(t, "seen"))
	}
	log := h.read(t, "run/log")
	for _, want := range []string{"flake update nixos-manager --flake " + h.path("nixos") + " --refresh", "nixos-rebuild switch --flake " + h.path("nixos") + "#nixos-manager"} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in the log:\n%s", want, log)
		}
	}
	if strings.Contains(log, "an earlier update") {
		t.Errorf("an earlier update's log is still there:\n%s", log)
	}
}

// A service of the host that does not start fails the switch, but the new version is in and works.
func TestSelfUpdateKeepsASwitchWithAnotherServiceFailing(t *testing.T) {
	h := newHost(t, "switch; exit 4", 200)
	if s := h.run(t); s != "done" || h.system(t) != "new" || h.read(t, "nixos/flake.lock") != "new lock" {
		t.Fatalf("state %q, system %s, lock %q", s, h.system(t), h.read(t, "nixos/flake.lock"))
	}
}

func TestSelfUpdateChangesNothingWhenTheBuildFails(t *testing.T) {
	h := newHost(t, "echo 'error: build failed' >&2; exit 1", 200)
	if s := h.run(t); s != "failed" || h.system(t) != "old" || h.read(t, "nixos/flake.lock") != "old lock" {
		t.Fatalf("state %q, system %s, lock %q", s, h.system(t), h.read(t, "nixos/flake.lock"))
	}
	if log := h.read(t, "run/log"); !strings.Contains(log, "error: build failed") {
		t.Fatalf("the log does not say why:\n%s", log)
	}
}

func TestSelfUpdateChangesNothingWhenItCannotFetch(t *testing.T) {
	h := newHost(t, "switch", 200)
	os.WriteFile(h.path("bin/nix"), []byte("#!/bin/sh\necho half > '"+h.path("nixos/flake.lock")+"'\necho 'error: unable to download' >&2\nexit 1\n"), 0o755)
	if s := h.run(t); s != "failed" || h.system(t) != "old" || h.read(t, "nixos/flake.lock") != "old lock" {
		t.Fatalf("state %q, system %s, lock %q", s, h.system(t), h.read(t, "nixos/flake.lock"))
	}
}

func TestSelfUpdateGoesBackWhenTheNewVersionDoesNotAnswer(t *testing.T) {
	h := newHost(t, "switch", 500)
	if s := h.run(t); s != "failed" || h.system(t) != "old" || h.read(t, "nixos/flake.lock") != "old lock" {
		t.Fatalf("state %q, system %s, lock %q", s, h.system(t), h.read(t, "nixos/flake.lock"))
	}
	if log := h.read(t, "run/log"); !strings.Contains(log, "old system: switch") {
		t.Fatalf("the old system was not switched to:\n%s", log)
	}
}

// Killed (out of memory, a reboot of the service): the page must not wait for it forever.
func TestSelfUpdateFailsWhenKilled(t *testing.T) {
	h := newHost(t, "", 200)
	os.WriteFile(h.path("run/state"), []byte("building\n"), 0o644)
	if s := h.stopped(t, "oom-kill"); s != "failed" {
		t.Fatalf("state %q", s)
	}
}

func TestSelfUpdateScriptPassesShellcheck(t *testing.T) {
	if _, err := exec.LookPath("shellcheck"); err != nil {
		t.Skip("needs shellcheck")
	}
	if out, err := exec.Command("shellcheck", newHost(t, "", 200).script).CombinedOutput(); err != nil {
		t.Fatalf("shellcheck: %v\n%s", err, out)
	}
}
