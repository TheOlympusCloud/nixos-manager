package options_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

// declare adds options to those the fixture's machines have.
func declare(t *testing.T, c *tuitest.Console, more ...core.OptionDoc) {
	t.Helper()
	const fixtures = "../../../core/testdata/fleet"
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(fixtures)); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(fixtures, "options.json"))
	if err != nil {
		t.Fatal(err)
	}
	var all []core.OptionDoc
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(append(all, more...))
	if err := os.WriteFile(filepath.Join(dir, "options.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	nix(t, c, "export NIXMGR_FAKE_FIXTURES="+dir)
}

// nix puts a line of shell before what plays Nix.
func nix(t *testing.T, c *tuitest.Console, line string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nix")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+line+"\nexec "+c.Svc.Jobs.Nix+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Svc.Jobs.Nix = path
}

func option(name, typ, def, about string) core.OptionDoc {
	o := core.OptionDoc{Name: name, Type: typ}
	if def != "" {
		o.Default = &def
	}
	if about != "" {
		o.Description = &about
	}
	return o
}

const homeserver = "hosts/homeserver/managed.json"

// setting is what a managed file sets at a path, as JSON; "" for nothing.
func setting(t *testing.T, c *tuitest.Console, file string, path ...string) string {
	t.Helper()
	var all struct{ Settings any }
	if err := json.Unmarshal([]byte(c.File(file)), &all); err != nil {
		t.Fatal(err)
	}
	v := all.Settings
	for _, k := range path {
		m, _ := v.(map[string]any)
		if v = m[k]; v == nil {
			return ""
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func wantSetting(t *testing.T, c *tuitest.Console, want string, path ...string) {
	t.Helper()
	if got := setting(t, c, homeserver, path...); got != want {
		t.Fatalf("%v is %s, want %s\n%s", path, got, want, c.Screen())
	}
}

func route(c *tuitest.Console) (r string) {
	c.Do(func(a *app.App) { r = a.Route.String() })
	return r
}

func wantRoute(t *testing.T, c *tuitest.Console, want string) {
	t.Helper()
	if got := route(c); got != want {
		t.Fatalf("the route is %s, want %s", got, want)
	}
}

func TestThePageFollowsItsRoute(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options")
	wantRoute(t, c, "options/homeserver")
	c.Has("Machine", "Set here on homeserver", "services.fail2ban.enable  true", "Popular", "Browse", "Pick an option to read its document")

	c.Go("options/homeserver?o=time.timeZone&q=time")
	c.Has("null or string without spaces", "On homeserver", "Europe/Madrid")

	c.Tap("homeserver ▾")
	c.Has("pi · Code only")
	c.Press("down", "enter")
	wantRoute(t, c, "options/pi?o=time.timeZone&q=time")
	c.Has("pi is Code only: change options in its Nix files, or")
	c.Lacks("[ Save ]")
	c.Tap("Turn on editing")
	wantRoute(t, c, "machines/pi")
}

func TestSearching(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options/homeserver")
	c.Press("tab")
	c.Tap("Search options, e.g.")
	c.Type("openssh")
	c.Settle()
	c.Has("services.openssh", "enable", "settings.PermitRootLogin")
	c.Lacks("Popular")
	wantRoute(t, c, "options/homeserver?q=openssh")

	c.Tap("settings.PermitRootLogin")
	wantRoute(t, c, "options/homeserver?o=services.openssh.settings.PermitRootLogin&q=openssh")
	c.Has("╭─ services.openssh.settings.PermitRootLogin")

	c.Go("options/homeserver?q=nothinglikeit")
	c.Has("No option matches “nothinglikeit”.")
	c.Go("options/homeserver")
	c.Has("Popular")
	c.Tap("services.   ")
	wantRoute(t, c, "options/homeserver?q=services.")
	c.Has("services.jellyfin", "services.tailscale")

	c.Go("options/homeserver?o=services.nothing.enable")
	c.Has("homeserver has no option called services.nothing.enable.", "A module it does not import may declare it.")
}

func TestAFailedIndexShowsItsLog(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	nix(t, c, "exit 1")
	c.Go("options/homeserver?q=openssh")
	c.Has("✖")
	c.Lacks("Searching…", "No option matches")
}
