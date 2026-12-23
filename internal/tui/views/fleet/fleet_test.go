package fleet_test

import (
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

func TestGraph(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 160, 60)
	c.Go("fleet")
	c.Has("╭─ pi ", "home-assistant  mosquitto", "≋ openssh  3", "✖ 2 errors", "4 machines · 2 editable here")
	c.Lacks("modules/common.nix", "◫ 13 packages")

	// The focus starts on the first machine; the arrows walk over the graph.
	c.Has("┏━ homeserver ")
	c.Press("down", "down")
	c.Has("┏━ pi ")
	c.Press("enter")
	c.Has("┏━ Inspector ", "Code only", "Open ports: ")
	c.Press("esc")
	c.Lacks("Inspector")
	c.Has("┏━ pi ")
	c.Press("enter", "esc", "enter")
	c.Tap("Open machine page")
	if got := c.App.Route.Parts[0]; got != "pi" {
		t.Fatalf("went to %s", got)
	}

	// Layers and direction are kept for the next time, and the graph while the console runs.
	c.Go("fleet")
	c.Has("Inspector")
	c.Press("esc")
	c.Tap("[ ] Files")
	c.Tap("[ Top to bottom ]")
	c.Has("▤ modules/common.nix  3", "Left to right")
	var kept struct {
		Layers struct{ Features, Files bool }
		Down   bool
	}
	c.App.Pref("graph", &kept)
	if !kept.Down || !kept.Layers.Files || !kept.Layers.Features {
		t.Errorf("kept %+v", kept)
	}
	c.Tap("−")
	c.Has(" ≋ openssh  3 ")
	c.Lacks("│ ≋ openssh")
	c.Tap("+ ◂") // the one that took the focus while − was off
	c.Has("│ ≋ openssh")
}

// A search result opens its details, drawing whatever layer it is in.
func TestSearch(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 160, 60)
	c.Go("fleet")
	c.Press("/")
	c.Type("nothing like this")
	c.Has("Nothing in the fleet matches.")
	c.Press("esc")
	c.Has("┏━ homeserver ")
	c.Press("/")
	c.Type("restic")
	c.Has("Package")
	c.Press("enter")
	c.Has("[x] Packages", "◫ restic", "▌ INSTALLED ON 1 MACHINE", "+ Add to workstation…")

	// It is in managed.json: it goes from here.
	c.Tap("[ Remove ]")
	if text := c.File("hosts/homeserver/managed.json"); strings.Contains(text, "restic") || !strings.Contains(text, "rclone") {
		t.Errorf("managed.json is %s", text)
	}
}

func TestInspector(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 160, 80)
	c.Go("fleet")
	c.Tap("[ ] Users")
	c.Tap("[ ] Inputs")
	c.Tap("pablo@laptop")
	c.Has("▌ 4 PACKAGES", "Open home page")

	c.Tap("↧ nixpkgs")
	c.Has("Every machine is built from this input.")
	c.Tap("Copy")
	if len(c.Copied) != 40 {
		t.Errorf("copied %q", c.Copied)
	}
	c.Tap("Update nixpkgs")
	if c.Called("POST /api/jobs") == 0 {
		t.Error("no update was started")
	}

	// A chip of a machine is not a node, but has its details, and its switch.
	c.Tap("╭─ workstation ")
	c.Tap("docker")
	c.Has("ON 1 OF 3 MACHINES", "● Virtualisation")
}
