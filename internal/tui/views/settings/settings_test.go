package settings_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

// open starts a console on a part of the settings. Neither it nor the server
// can reach a browser, another host, or the keys of whoever runs the test.
func open(t *testing.T, section string) *tuitest.Console {
	t.Helper()
	for _, name := range []string{"DISPLAY", "WAYLAND_DISPLAY", "GIT_SSH_COMMAND"} {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", t.TempDir())
	c := tuitest.New(t)
	c.Go("settings/" + section)
	return c
}

func eq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRepositoryAndMode(t *testing.T) {
	c := open(t, "")
	c.Has("NIXMGR_REPO", "origin/main", "Ada Lovelace <ada@example.invalid>", "Changes → Try on pushes one", "Full mode: a commit")
	c.Tap("○──")
	c.Has("This server checks and builds nothing")
	eq(t, c.Svc.Jobs.Light(), true)
	c.Press("enter")
	c.Has("Full mode:")
	eq(t, c.Svc.Jobs.Light(), false)

	c.Do(func(a *app.App) { a.Info.Remote, a.Status.Upstream = "", "" })
	c.Has("Upstream       None")
	c.Lacks("Try on pushes one")
}

func TestVersion(t *testing.T) {
	c := open(t, "")
	c.Has("Connected to", "This server   abc1234", "The same: up to date")
	asked := c.Called("GET /api/self-update")
	c.Tap("[ Check now ]")
	eq(t, c.Called("GET /api/self-update"), asked+1)

	status := func(s core.SelfUpdateStatus) {
		c.Do(func(a *app.App) { a.Version, a.Updating.Status = "def5678", &s })
	}
	status(core.SelfUpdateStatus{Version: "abc1234", Behind: 3, URL: "https://github.com/x/y/compare/a...b", Run: &core.SelfUpdateRun{State: "failed", Log: "error: hash mismatch"}})
	c.Has("This program  def5678", "This program and the server have", "The last update failed:", "error: hash mismatch")
	c.Tap("3 commits newer")
	c.Has("Open it in a browser", "https://github.com/x/y/compare/a...b")
	c.Press("esc")
	status(core.SelfUpdateStatus{Version: "def5678", Error: "GitHub answered 403"})
	c.Has("Not known: GitHub answered")
	c.Lacks("This program and the server have", "The last update failed:")
}

func TestLook(t *testing.T) {
	c := open(t, "")
	c.Tap("Print")
	eq(t, c.App.Theme(), "print")
	kept, err := os.ReadFile(filepath.Join(c.State, "state.json"))
	if err != nil || !strings.Contains(string(kept), "print") {
		t.Fatalf("the choice is not kept: %s %v", kept, err)
	}
	c.Tap("Night")
	eq(t, c.App.Theme(), "night")
	c.Tap("Watch the intro")
	c.Has(c.URL + "/#/intro")
}

func TestSections(t *testing.T) {
	c := open(t, "nothing-like-it")
	c.Has("Working copy") // an unknown one is the first
	for section, text := range map[string]string{
		"Forgejo": "4 PUSH WEBHOOK", "Notifications": "Console address", "Secrets": "This server's key", "API tokens": "MCP ENDPOINT", "Shortcuts": "GO TO: G, THEN",
	} {
		c.Tap(section + " ")
		c.Has(text)
	}
	c.Do(func(a *app.App) { eq(t, a.Route.View, "settings") })
	c.Press("?")
	c.Has("Search and run commands")
}

// Each part says why it cannot be read, and reads it when asked again.
func TestUnreachable(t *testing.T) {
	c := open(t, "")
	for section, text := range map[string]string{"forgejo": "1 REPOSITORY", "notifications": "Console address", "secrets": "MACHINE KEYS", "tokens": "No tokens yet."} {
		c.Fail("GET /api/"+section, "the disk is full")
		c.Go("settings/" + section)
		c.Has("✖ the disk is full")
		c.Lacks(text)
		c.Fail("GET /api/"+section, "")
		c.Tap("[ Try again ]")
		c.Has(text)
		c.Lacks("Try again", "the disk is full")
	}
}

// Everything can be reached with the keyboard in a small terminal.
func TestSmall(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c := tuitest.NewSized(t, 100, 30)
	c.Go("settings/tokens")
	c.Press("g", ",") // the route a key opens
	c.Has("General")
	for range 40 {
		if strings.Contains(c.Screen(), "▸ Check now ◂") {
			break
		}
		c.Press("tab")
	}
	c.Has("▸ Check now ◂")
	asked := c.Called("GET /api/self-update")
	c.Press("enter")
	eq(t, c.Called("GET /api/self-update"), asked+1)
}
