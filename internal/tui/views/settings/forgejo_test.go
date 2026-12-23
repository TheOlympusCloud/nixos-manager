package settings_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

const sshRemote = "ssh://git@forgejo.lan:2222/pablo/fleet.git"

// fakeSSH puts an ssh on the PATH that only fails; what it says can be changed.
func fakeSSH(t *testing.T) (says func(text string)) {
	t.Helper()
	dir := t.TempDir()
	says = func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "says"), []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	says("git@forgejo.lan: Permission denied (publickey).")
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte("#!/bin/sh\ncat '"+dir+"/says' >&2\nexit 255\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return says
}

// setRemote types another remote and saves it, which tests it.
func setRemote(c *tuitest.Console, url string) {
	c.T.Helper()
	c.Tap(remote(c)[:20])
	c.Press("ctrl+u")
	c.Type(url)
	c.Press("enter")
}

// tapAfter clicks the first place after some text, when there are several.
func tapAfter(c *tuitest.Console, after, text string) {
	c.T.Helper()
	before, _, _ := strings.Cut(c.Screen(), after)
	c.TapNth(text, strings.Count(before, text))
}

func remote(c *tuitest.Console) string { return c.Svc.Remote(context.Background()) }

func commitAll(c *tuitest.Console, message string) {
	c.T.Helper()
	ctx := context.Background()
	if err := c.Svc.Repo.Stage(ctx, nil); err != nil {
		c.T.Fatal(err)
	}
	if _, err := c.Svc.Repo.Commit(ctx, message); err != nil {
		c.T.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func TestRemote(t *testing.T) {
	says := fakeSSH(t)
	c := open(t, "forgejo")
	c.Has("● Connected", "Connected. Pull and Push work.", "Branches ⎇ main", "This remote is a folder on this server", "NIXMGR_REMOTE sets the remote", "┆ Change ┆")
	c.Go("settings/tokens")
	c.Go("settings/forgejo")
	eq(t, c.Called("POST /api/forgejo/test"), 1) // by itself only the first time
	c.Tap("[ Test connection ]")
	eq(t, c.Called("POST /api/forgejo/test"), 2)

	before := remote(c)
	setRemote(c, "https://ada:hunter2@forgejo.lan/pablo/fleet.git")
	c.Has("remove the password or token from the URL")
	eq(t, remote(c), before)
	c.Press("ctrl+u")
	c.Type("https://forgejo.invalid/pablo/fleet.git")
	c.Has("[ Change ]")

	c.Press("ctrl+u")
	c.Type(sshRemote)
	c.Press("enter")
	eq(t, remote(c), sshRemote)
	eq(t, c.App.Info.Remote, sshRemote)
	c.Lacks("remove the password")
	c.Has("Authentication refused", "Forgejo refused this server's key", "ssh-ed25519 AAAA", "Fingerprint SHA256:", "tick Enable write access")
	tapAfter(c, "2 DEPLOY KEY", "Copy")
	if key, err := os.ReadFile(filepath.Join(c.Svc.SSHDir, "id_ed25519.pub")); err != nil || !strings.HasPrefix(string(key), strings.Join(strings.Fields(c.Copied)[:2], " ")) {
		t.Fatalf("copied %q, the key is %q %v", c.Copied, key, err)
	}
	c.Lacks("Permission denied")
	c.Tap("What git said")
	c.Has("Permission denied (publickey)")
	c.Tap("What git said")
	c.Lacks("Permission denied")

	says("WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!")
	c.Tap("[ Test connection ]")
	c.Has("Host key changed", "ssh-keygen -R '[forgejo.lan]:2222' -f")
	tapAfter(c, "ssh-keygen -R", "Copy")
	eq(t, c.Copied, "ssh-keygen -R '[forgejo.lan]:2222' -f '"+filepath.Join(c.Svc.SSHDir, "known_hosts")+"'")

	t.Setenv("GIT_SSH_COMMAND", "ssh -v")
	c.Tap("Refresh")
	c.Has("GIT_SSH_COMMAND is set on the server")
}

func TestKeyInHome(t *testing.T) {
	fakeSSH(t)
	c := open(t, "forgejo")
	dir := filepath.Join(os.Getenv("HOME"), ".ssh")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "id_ed25519"), []byte("a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	setRemote(c, sshRemote)
	c.Has("git uses the SSH key in ~/.ssh on this server")
	c.Tap("[ Create a deploy key ]")
	c.Has("Fingerprint SHA256:")
	c.Lacks("Create a deploy key")
	if _, err := os.Stat(filepath.Join(c.Svc.SSHDir, "id_ed25519")); err != nil {
		t.Fatal(err)
	}
	setRemote(c, "https://127.0.0.1:1/pablo/fleet.git")
	c.Has("This remote does not use SSH", "What git said")
}

func TestAddresses(t *testing.T) {
	ctx := context.Background()
	fakeSSH(t)
	c := open(t, "forgejo")
	c.Has("None: the remote has no web page.", "The remote needs a Forgejo web address first.")
	setRemote(c, sshRemote)
	c.Has("https://forgejo.lan/pablo/fleet · derived from the remote ·")
	c.Tap("[ Open in Forgejo ↗ ]")
	c.Has("Open it in a browser")
	c.Press("esc")

	// The field has the focus at once.
	tapAfter(c, "5 WEB ADDRESS", "Change")
	c.Type("forgejo:3000")
	c.Press("enter")
	c.Has("enter the address you open Forgejo at")
	c.Tap("Cancel")
	c.Lacks("enter the address you open Forgejo at", "Where you open Forgejo")
	eq(t, c.Svc.WebBase(ctx), "")
	c.Press("enter") // the focus went back to Change
	c.Type("http://forgejo.lan:3000/")
	c.Tap("[ Save ]")
	eq(t, c.Svc.WebBase(ctx), "http://forgejo.lan:3000")
	eq(t, c.App.Info.Web, "http://forgejo.lan:3000/pablo/fleet")
	c.Has("http://forgejo.lan:3000/pablo/fleet · set here ·")

	tapAfter(c, "6 OTHER ADDRESSES", "Change")
	c.Type("/srv/fleet.git")
	c.Tap("[ Save ]")
	c.Has("is a path on this server")
	c.Tap("Cancel")
	c.Press("enter")
	c.Type("https://forgejo.lan/pablo/fleet.git\ngit@10.0.0.2:pablo/fleet.git")
	c.Tap("[ Save ]")
	eq(t, strings.Join(c.Svc.OtherAddresses(ctx), " "), "https://forgejo.lan/pablo/fleet.git git@10.0.0.2:pablo/fleet.git")
	c.Has("git@10.0.0.2:pablo/fleet.git")
	tapAfter(c, "6 OTHER ADDRESSES", "Change")
	c.Has("[ Save ]", "git@10.0.0.2:pablo/fleet.git")
}

func TestStatusToken(t *testing.T) {
	forgejo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/pablo/fleet" || r.Header.Get("Authorization") != "token s3cret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(forgejo.Close)
	fakeSSH(t)
	c := open(t, "forgejo")
	setRemote(c, sshRemote)
	tapAfter(c, "5 WEB ADDRESS", "Change")
	c.Type(forgejo.URL)
	c.Press("enter")
	c.Has("No status sent since the server started.", "┆ Save ┆")

	c.Tap("Access token")
	c.Type("wrong-token")
	c.Press("enter")
	c.Has("refused the token")
	c.Lacks("wrong-token", "Token saved")
	c.Press("ctrl+u")
	c.Type("s3cret-token")
	c.Tap("[ Save ]")
	c.Has("✓ Token saved", "links open "+c.URL, "Paste a new token to replace it")
	c.Lacks("s3cret-token", "refused the token")
	c.Tap("Remove")
	c.Lacks("Token saved")
	c.Has("Access token")
}

func TestWebhook(t *testing.T) {
	c := open(t, "forgejo")
	c.Has("This address only works on this server itself", "No delivery since the server started", "••••••••")
	tapAfter(c, "Target URL", "Copy")
	eq(t, c.Copied, c.URL+"/api/hooks/forgejo")
	tapAfter(c, "Secret  ", "Copy")
	secret := c.Copied
	c.Lacks(secret)
	c.Tap("[ Show ]")
	c.Has(secret)
	c.Tap("Hide")
	c.Lacks(secret)

	body := []byte(`{"zen":"x"}`)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	req, err := http.NewRequest("POST", c.URL+"/api/hooks/forgejo", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forgejo-Event", "ping")
	req.Header.Set("X-Forgejo-Signature", hex.EncodeToString(m.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	eq(t, resp.StatusCode, http.StatusOK)
	c.Tap("Refresh")
	c.Has("Last delivery just now")
	c.Lacks("No delivery since")
}

// A working copy without commits, next to a repository that has some.
func TestAdopt(t *testing.T) {
	c := open(t, "")
	remove(t, filepath.Join(c.Svc.Dir, ".git/refs/heads/main"))
	c.Go("settings/forgejo")
	c.Has("Use the repository's files instead")
	c.Tap("▐ Use the Forgejo repository ▌")
	c.Has("Use the Forgejo repository?", "refs/nixmgr/starter-backup")
	c.Tap("[ Cancel ]")
	eq(t, c.Called("POST /api/forgejo/adopt"), 0)
	c.Press("enter", "enter") // the button again, then the dialog's
	c.Has("Connected. Pull and Push work.")
	if text := c.File("modules/common.nix"); !strings.Contains(text, "Europe/Madrid") {
		t.Fatalf("the file is not the repository's: %s", text)
	}

	remove(t, filepath.Join(c.Svc.Dir, ".git/refs/heads/main"))
	c.Tap("[ Test connection ]")
	commitAll(c, "A history of its own")
	c.Tap("▐ Use the Forgejo repository ▌") // too late: it has a commit now
	c.Press("enter")
	c.Has("Nothing was replaced", "this working copy already has commits")
	c.Press("enter")
	c.Has("Connected · unrelated history")
}

func TestPushFromSettings(t *testing.T) {
	c := open(t, "")
	c.Tap("○──") // light mode: a push needs no check
	commitAll(c, "One more")
	head := filepath.Join(remote(c), "refs/heads/main")
	remove(t, head)
	c.Go("settings/forgejo")
	c.Has("Connected · the repository is empty")
	c.Tap("▐ Push ▌")
	c.Tap("[ Cancel ]")
	if _, err := os.Stat(head); err == nil {
		t.Fatal("cancelled, but it pushed")
	}
	c.Tap("▸ Push ◂")
	c.Press("enter")
	if _, err := os.Stat(head); err != nil {
		t.Fatal(err)
	}
	c.Has("Connected. Pull and Push work.")
	c.Lacks("▐ Push ▌")
}
