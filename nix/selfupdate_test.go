package nix

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// host is a stand-in for the server's host: /etc/nixos with a lock, the system
// profile, the system that runs, and the commands the update runs, on PATH.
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

// is checks what the host is left with: the state, the lock, and the system,
// both the one that runs and the one of the profile, which boots next.
func (h host) is(t *testing.T, state, lock, system string) {
	t.Helper()
	got := []string{h.read(t, "run/state"), h.read(t, "nixos/flake.lock")}
	for _, link := range []string{"profile", "current"} {
		p, err := filepath.EvalSymlinks(h.path(link))
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, filepath.Base(p))
	}
	if want := []string{state, lock + " lock", system, system}; !slices.Equal(got, want) {
		t.Fatalf("state, lock, profile, running system: %q, want %q", got, want)
	}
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
			// As nixos-rebuild: the profile first, then switch-to-configuration, which may refuse.
			"cd '" + h.dir + "'\ninstall() { ln -sfn '" + h.path("new") + "' profile; }\nactivate() { ln -sfn '" + h.path("new") + "' current; }\n" + rebuild + "\n",
		"bin/nix-env":                     "#!/bin/sh\n[ \"$1 $3\" = '--profile --set' ] && ln -sfn \"$4\" \"$2\"\n",
		"bin/curl":                        "#!/bin/sh\nexec " + curl + " \"$@\" --retry 1 --retry-delay 0\n",                                                                                         // the last one counts
		"old/bin/switch-to-configuration": "#!/bin/sh\necho \"old system: $1\"\nexec flock --nonblock '" + h.path("switch.lock") + "' ln -sfn '" + h.path("old") + "' '" + h.path("current") + "'\n", // refused during another switch
		// As writeShellApplication assembles it in module.nix.
		"update": "#!/usr/bin/env bash\nset -o errexit\nset -o nounset\nset -o pipefail\nflake='" + h.path("nixos") + "#nixos-manager'\nurl='" + srv.URL + "'\nprofile='" + h.path("profile") + "'\ncurrent='" + h.path("current") + "'\nswitch_lock='" + h.path("switch.lock") + "'\n" + string(body),
	} {
		if err := os.WriteFile(h.path(name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range []string{"profile", "current"} {
		if err := os.Symlink(h.path("old"), h.path(link)); err != nil {
			t.Fatal(err)
		}
	}
	h.script = h.path("update")
	h.env = append(os.Environ(), "PATH="+h.path("bin")+":"+os.Getenv("PATH"), "RUNTIME_DIRECTORY="+h.path("run"))
	return h
}

// run runs the update as systemd does: the script, then again with "stopped"
// and how it ended. It returns the log.
func (h host) run(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("bash", h.script)
	cmd.Env = h.env
	result := "success"
	if err := cmd.Run(); err != nil {
		result = "exit-code"
	}
	h.stopped(t, result)
	log := h.read(t, "run/log")
	t.Log(log)
	return log
}

func (h host) stopped(t *testing.T, result string) {
	t.Helper()
	cmd := exec.Command("bash", h.script, "stopped")
	cmd.Env = append(h.env, "SERVICE_RESULT="+result)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stopped: %v\n%s", err, out)
	}
}

func TestSelfUpdateInstallsTheNewVersion(t *testing.T) {
	h := newHost(t, "install; activate", 200)
	os.WriteFile(h.path("run/log"), []byte("an earlier update\n"), 0o644)
	log := h.run(t)
	h.is(t, "done", "new", "new")
	if s := h.read(t, "seen"); s != "building" {
		t.Errorf("state while it built: %q", s)
	}
	for _, want := range []string{"flake update nixos-manager --flake " + h.path("nixos") + " --refresh", "nixos-rebuild switch --flake " + h.path("nixos") + "#nixos-manager"} {
		if !strings.Contains(log, want) {
			t.Errorf("no %q in the log", want)
		}
	}
	if strings.Contains(log, "an earlier update") {
		t.Error("an earlier update's log is still there")
	}
}

// A service of the host that does not start fails the switch, but the new version is in and works.
func TestSelfUpdateKeepsASwitchWithAnotherServiceFailing(t *testing.T) {
	h := newHost(t, "install; activate; exit 4", 200)
	h.run(t)
	h.is(t, "done", "new", "new")
}

// NixOS can refuse a switch when the profile has moved already. The old version still answers then.
func TestSelfUpdateFailsWhenTheSwitchIsRefused(t *testing.T) {
	h := newHost(t, "install; echo 'Pre-switch checks failed' >&2; exit 1", 200)
	log := h.run(t)
	h.is(t, "failed", "old", "old")
	// The refused switch may have changed the boot entry: only a switch puts that back.
	if !strings.Contains(log, "Pre-switch checks failed") || !strings.Contains(log, "old system: switch") {
		t.Fatal("the log lacks the reason or the way back")
	}
}

func TestSelfUpdateChangesNothingWhenTheBuildFails(t *testing.T) {
	h := newHost(t, "echo 'error: build failed' >&2; exit 1", 200)
	log := h.run(t)
	h.is(t, "failed", "old", "old")
	if !strings.Contains(log, "error: build failed") || strings.Contains(log, "old system: switch") {
		t.Fatal("the log lacks the reason, or something was switched")
	}
}

func TestSelfUpdateChangesNothingWhenItCannotFetch(t *testing.T) {
	h := newHost(t, "install; activate", 200)
	os.WriteFile(h.path("bin/nix"), []byte("#!/bin/sh\necho half > '"+h.path("nixos/flake.lock")+"'\necho 'error: unable to download' >&2\nexit 1\n"), 0o755)
	h.run(t)
	h.is(t, "failed", "old", "old")
}

func TestSelfUpdateGoesBackWhenTheNewVersionDoesNotAnswer(t *testing.T) {
	h := newHost(t, "install; activate", 500)
	h.run(t)
	h.is(t, "failed", "old", "old")
}

// Going back can fail too: the update still ends, and the next one starts from what is there then.
func TestSelfUpdateEndsWhenGoingBackFails(t *testing.T) {
	h := newHost(t, "install; activate", 500)
	os.WriteFile(h.path("old/bin/switch-to-configuration"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	cmd := exec.Command("bash", h.script)
	cmd.Env = h.env
	cmd.Run()
	cmd = exec.Command("bash", h.script, "stopped")
	cmd.Env = append(h.env, "SERVICE_RESULT=exit-code")
	if cmd.Run() == nil {
		t.Error("the failure to go back is not in the journal")
	}
	if s := h.read(t, "run/state"); s != "failed" {
		t.Errorf("state %q", s)
	}
	if _, err := os.Stat(h.path("run/before")); err == nil {
		t.Error("an update that failed later would go back to this one's system")
	}
}

// The host's proxy is for the downloads, not for asking this host's own server.
func TestSelfUpdateAsksItsServerWithoutTheProxy(t *testing.T) {
	h := newHost(t, "install; activate", 200)
	h.env = append(h.env, "http_proxy=http://127.0.0.1:9", "no_proxy=", "NO_PROXY=")
	h.run(t)
	h.is(t, "done", "new", "new")
}

// Killed at any point (stopped by hand, out of memory), it is undone all the same.
func TestSelfUpdateIsUndoneWhenKilled(t *testing.T) {
	hang := "; touch reached; sleep 60"
	for name, c := range map[string]struct {
		rebuild string
		status  int
		reached string // the file, or the state in run/state, to kill it at
	}{
		"building":              {"true" + hang, 200, ""},
		"before it switched":    {"install" + hang, 200, ""},
		"while it switched":     {"install; activate" + hang, 200, ""},
		"waiting for an answer": {"install; activate", 500, "checking"},
		// nixos-rebuild runs the switch in a unit of its own, which goes on without it.
		"with the switch going on": {"install; setsid flock switch.lock sh -c 'touch reached; sleep 1; ln -sfn new current' & sleep 60", 200, ""},
	} {
		for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
			t.Run(name+", "+sig.String(), func(t *testing.T) {
				t.Parallel()
				h := newHost(t, c.rebuild, c.status)
				if c.reached != "" { // time to kill it: the server is asked for long enough
					os.WriteFile(h.path("bin/curl"), []byte("#!/bin/sh\nsleep 60\n"), 0o755)
				}
				cmd := exec.Command("bash", h.script)
				cmd.Env = h.env
				cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // killed whole, as systemd does
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					_, err := os.Stat(h.path("reached"))
					state, _ := os.ReadFile(h.path("run/state"))
					if err == nil || c.reached != "" && strings.TrimSpace(string(state)) == c.reached {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("never got there; state %q", state)
					}
				}
				syscall.Kill(-cmd.Process.Pid, sig)
				cmd.Wait()
				h.stopped(t, "signal")
				h.is(t, "failed", "old", "old")
			})
		}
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
