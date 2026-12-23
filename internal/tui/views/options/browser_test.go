package options_test

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/options"
)

// drawer opens a browser the way the pages of a machine do.
func drawer(c *tuitest.Console, host string, set func(b *options.Browser)) {
	c.Do(func(a *app.App) {
		b := options.NewBrowser(a, host, "")
		b.Stacked = true
		set(b)
		a.Show(&app.Dialog{Title: "Browser", W: 90, Draw: b.Draw})
	})
}

func TestTurningOnAService(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	drawer(c, "workstation", func(b *options.Browser) { b.Enable = true })
	c.Has("Search the services and programs workstation can turn on", "home-assistant")
	c.TapNth("jellyfin", 1) // the first one is the field's example
	c.Has("services.jellyfin", "Whether to enable Jellyfin Media Server.")
	c.Lacks("openFirewall")
	c.Tap("[ Enable ]")
	c.Has("● On")
	if got := setting(t, c, "hosts/workstation/managed.json", "services", "jellyfin", "enable"); got != "true" {
		t.Fatal(got)
	}
}

func TestOptionsOfAHome(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	drawer(c, "homeserver", func(b *options.Browser) {
		b.Scope = &options.Scope{Prefix: "home-manager.users.<name>.", Names: []string{"pablo"}}
	})
	c.Has("Search home-manager options, e.g. programs.git", "home.sessionVariables")
	c.Lacks("services.fail2ban.enable", "networking.hostName")
	c.Tap("Search home-manager")
	c.Type("programs.git")
	c.Has("programs.git", "settings")
	c.Lacks("home-manager.users")
	c.Tap(" enable ")
	c.Has("‹ Back to results", "home-manager.users.<name>.programs.git.enable")
	c.Tap("○──")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, "true", "home-manager", "users", "pablo", "programs", "git", "enable")
	c.Tap("‹ Back to results")
	c.Has("✎ Set here")
	c.Lacks("▐ Save ▌")
}
