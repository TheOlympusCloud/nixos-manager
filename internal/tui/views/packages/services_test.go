package packages_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
)

func TestServicesTab(t *testing.T) {
	c := console(t, 140, 100)
	c.Go("machines/homeserver/services")
	c.Has("▌ SERVICES 8", "▌ PROGRAMS 2", "▌ VIRTUALISATION 1", "λ In code · modules/common.nix", "Turned on here; homeserver has")

	// Turned on in code: an explicit false here wins, until it is reset.
	filter(c, "forgejo")
	c.Lacks("comin")
	c.Tap("──●")
	c.Has("Disabled forgejo on homeserver", "Turning off", "✎ Set here")
	has(c, homeserver, "forgejo", `"enable": false`)
	c.Tap("Reset")
	c.Has("forgejo on homeserver follows modules/server.nix", "again")
	c.Lacks("Turning off", "✎ Set here")
	has(c, homeserver, "!forgejo")

	// Set only here: turning it off takes the value out.
	filter(c, "jellyfin")
	c.Tap("○──")
	c.Has("Enabled jellyfin on homeserver")
	has(c, homeserver, "jellyfin", `"enable": true`)
	c.Tap("──●")
	has(c, homeserver, "!jellyfin")
	filter(c, "fail2ban")
	c.Tap("▲ Turning on")
	c.Has("λ Changes")
	c.Go("machines/homeserver/services")
	filter(c, "fail2ban")
	c.Tap("──●")
	has(c, homeserver, "!fail2ban")
	c.Has("Nothing matches “fail2ban”.")

	filter(c, "forgejo")
	c.Tap("Configure")
	c.Has("Configure forgejo on homeserver")
	c.Press("esc")
	c.Tap("Add service or program")
	c.Has("Add a service or program to homeserver")
}

func TestServicesOfCodeOnlyMachine(t *testing.T) {
	c := console(t, 60, 60)
	fleet(c, func(hosts map[string]core.Host) {
		h := hosts["homeserver"]
		h.Name, h.Features = "bare", nil
		hosts["bare"] = h
	})
	c.Go("machines/pi/services")
	c.Has("pi is Code only: turn on editing to switch", "services here.", "mosquitto", "Configure")
	c.Lacks("──●", "Popular services", "Add service or program")
	c.Tap("turn on editing")
	c.Do(func(a *app.App) {
		if r := a.Route.String(); r != "machines/pi" {
			t.Errorf("went to %s", r)
		}
	})
	c.Go("machines/bare/services")
	c.Has("No services or programs are enabled on bare.", "the Add button above.")
	c.Tap("Popular services")
	c.Wait("○ Not in this NixOS")
}

func TestPopularServices(t *testing.T) {
	c := console(t, 140, 100)
	set := func(value any, path ...string) {
		t.Helper()
		c.Do(func(a *app.App) { a.SetOption("homeserver", path, value, "") })
	}
	c.Go("machines/homeserver/services")
	c.Tap("Popular services")
	c.Has("Popular services for homeserver", "▌ MEDIA", "Open http://homeserver:8096 once deployed.")
	c.Type("sync")
	c.Lacks("Immich")
	c.Tap("▐ Add ▌")
	c.Has("Added Syncthing", "Syncthing is turned on in homeserver's", "● On")
	has(c, homeserver, "syncthing", "openDefaultPorts")

	// One whose second option was not written.
	set(true, "services", "immich", "enable")
	c.Press("ctrl+u")
	c.Type("immich")
	c.Tap("▐ Finish adding ▌")
	has(c, homeserver, "immich", "openFirewall")
	c.Has("● On")

	set([]any{80.0}, "networking", "firewall", "allowedTCPPorts")
	says(c, "homeserver's open ports are set here as one list, so services cannot open their own ports.")
	c.Press("ctrl+u")
	c.Type("nope")
	says(c, "Nothing matches “nope”. The Add service or program search covers every NixOS option.")
	c.Tap("View changes")
	c.Has("λ Changes")
	c.Lacks("Popular services")
}

func TestPopularServicesWithoutValues(t *testing.T) {
	c := console(t, 100, 30)
	broken := filepath.Join(t.TempDir(), "nix")
	script := "#!/bin/sh\ncase \"$*\" in *nixmgr:values*) echo 'error: no space left' >&2; exit 1;; esac\nexec " + c.Svc.Jobs.Nix + " \"$@\"\n"
	if err := os.WriteFile(broken, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Svc.Jobs.Nix = broken
	c.Go("machines/homeserver/services")
	c.Tap("Popular services")
	c.Wait("Could not read the current values:")
	c.Has("no space left", "┆ Add ┆")
}
