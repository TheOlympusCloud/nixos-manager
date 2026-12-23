package packages_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
)

func TestPackageMatrix(t *testing.T) {
	c := console(t, 140, 60)
	c.Go("packages")
	c.Has("26 packages across 3 machines · ✖ oldbox not evaluated", "Code only", "✎ 0.18.1 ×", "λ 145.0", "✎ Set here", "⇉ Every machine", "λ In code", "· Default", "3/3 ████")
	c.Lacks("nano ")
	c.Tap("Hide defaults")
	c.Has("30 packages", "nano ", "· 8.6")
	c.Tap("Only where machines differ")
	c.Has("perl ", "restic ")
	c.Lacks("nano ")

	c.Tap("Hide defaults")
	c.Tap("Only where machines differ")

	// Every cell says in the bottom line what it is.
	c.Tap("λ 4.4")
	c.Has("λ Code") // a cell set in code opens the file
	c.Press("alt+left")
	c.Has("i2c-tools on pi: in code · hosts/pi/default.nix; Enter opens it")
	c.Press("left")
	c.Has("i2c-tools on homeserver: not there; Enter adds it…")
	c.Tap("–")
	c.Has("btop on pi: not there; Code only: change it in code")

	c.Tap("✎ 0.18.1 ×")
	c.Has("Removed restic from homeserver")
	has(c, homeserver, "!restic", "rclone")
	c.Tap("Undo")
	has(c, homeserver, "restic")

	// The palette comes here with a name to look for.
	c.Go("packages?q=RCL")
	c.Has("1 package across", "rclone")
	c.Tap("RCL")
	c.Press("ctrl+u")
	c.Type("zzz")
	c.Has("Nothing matches “zzz”.")
	c.Press("ctrl+u")
	c.Has("26 packages")

	c.Tap("workstation ")
	c.Has("λ Machines › workstation")
}

func TestServiceMatrix(t *testing.T) {
	c := console(t, 140, 60)
	c.Go("services")
	c.Has("20 features across 3 machines", "▪ SERVICES", "▪ PROGRAMS", "▪ VIRTUALISATION", "▪ HARDWARE", "✓ λ", "✓ ✎")
	c.Go("services?q=jellyfin")
	c.Has("1 feature across", "jellyfin")
	c.Tap("+ ")
	c.Has("Set services.jellyfin.enable on workstation")
	has(c, workstation, "jellyfin")

	// homeserver has it on in managed.json only, so it can be turned off.
	c.Do(func(a *app.App) { a.SetOption("homeserver", []string{"services", "jellyfin", "enable"}, true, "") })
	has(c, homeserver, "jellyfin")
	c.Tap("✓ ✎")
	c.Has("Reset services.jellyfin.enable on homeserver", "jellyfin on homeserver: on, set here; Enter turns it off")
	has(c, homeserver, "!jellyfin")

	// The description is searched too, and the options are one key away.
	c.Go("services?q=secure shell")
	c.Has("openssh")
	c.Tap("3/3")
	c.TapNth("≔ ", 1) // after the one in the navigation
	c.Do(func(a *app.App) {
		if r := a.Route.String(); r != "options/homeserver?q=services.openssh." {
			t.Errorf("went to %s", r)
		}
	})
}

// A cell edited since the evaluation says so until the next one.
func TestPendingCell(t *testing.T) {
	c := console(t, 140, 60)
	c.Go("services?q=forgejo")
	gate := filepath.Join(t.TempDir(), "open")
	slow := filepath.Join(t.TempDir(), "nix")
	script := fmt.Sprintf("#!/bin/sh\nwhile [ ! -e %s ]; do sleep 0.02; done\nexec %s \"$@\"\n", gate, c.Svc.Jobs.Nix)
	if err := os.WriteFile(slow, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Svc.Jobs.Nix = slow
	done := make(chan bool)
	go func() { c.Click("+ ", 0); close(done) }()
	for !strings.Contains(c.Screen(), "◐ on") {
		time.Sleep(10 * time.Millisecond)
	}
	c.Has("forgejo on workstation: turning on")
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	<-done
	c.Lacks("◐ on")
}

func TestWideFleet(t *testing.T) {
	c := console(t, 100, 30)
	c.Go("packages")
	fleet(c, func(hosts map[string]core.Host) {
		ws := hosts["workstation"]
		for i := range 320 {
			ws.Packages = append(ws.Packages, core.Package{Name: fmt.Sprintf("pkg-%03d", i), Version: "1", Files: []string{"modules/many.nix"}})
		}
		clear(hosts)
		for i := range 11 {
			h := ws
			if h.Name = fmt.Sprintf("machine-%02d", i+1); i == 0 {
				h.Packages = slices.DeleteFunc(slices.Clone(ws.Packages), func(p core.Package) bool { return p.Name == "gimp" })
			}
			hosts[h.Name] = h
		}
	})
	seen := map[string]bool{}
	look := func() {
		for i := range 11 {
			if name := fmt.Sprintf("machine-%02d", i+1); strings.Contains(c.Screen(), name) {
				seen[name] = true
			}
		}
	}
	c.Has("across 11 machines", "Machines 1 to 3 of 11", "300 of 338 shown")
	c.Tap("+ ")
	c.Has("Add packages", "λ › gimp")
	c.Press("esc")
	for range 4 {
		look()
		c.Press(">")
	}
	if len(seen) != 11 {
		t.Fatalf("only %v can be reached", seen)
	}
	c.Has("Machines 9 to 11 of 11", "machine-11", "gimp on machine-09") // the focus stays where it was on screen
	c.Lacks("> machines after")
	c.Press("<")
	c.Has("Machines 6 to 8 of 11")
	c.Tap("Show 38 more")
	c.Lacks("shown")
	c.Has("Machines 6 to 8 of 11")
	for _, line := range strings.Split(c.Screen(), "\n") {
		if n := len([]rune(line)); n > 100 {
			t.Fatalf("a row is %d cells wide: %s", n, line)
		}
	}
}
