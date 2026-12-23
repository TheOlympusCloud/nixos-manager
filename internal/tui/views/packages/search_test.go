package packages_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
)

func TestSearchAddsToMachines(t *testing.T) {
	c := console(t, 140, 60)
	c.Go("packages")
	c.Tap("Add packages")
	c.Has("Type a name, like firefox or python3Packages.requests.", "from the nixpkgs pinned in flake.lock", "nothing yet",
		"▲ Pick at least one machine.", "pi: add packages in its Nix files, or turn on editing", "┆ Add packages ┆")
	c.Type("fire") // searched as it is typed, a moment later
	c.Wait("firefox-devedition")
	c.Tap("firefox-esr")
	c.Has("[x] firefox-esr", "┆ Choose a machine ┆")
	c.Tap("] workstation")
	c.Has("Already here · In code · modules/desktop.nix", "▐ Add 1 package to 1 machine ▌", "Kept in "+workstation)
	c.Tap("[ ] firefox ") // workstation has it, so it cannot be picked
	c.Lacks("[x] firefox ")
	c.Tap("] homeserver")
	c.Has("On workstation · In code · modules/desktop.nix")
	c.Tap("[ ] firefox ")
	c.Has("Add 2 packages to 2 machines", "1 package already there will be skipped.")

	c.Tap("fire")
	c.Press("ctrl+u")
	c.Type("nothing-like-it")
	c.Press("enter")
	c.Has("No package matches “nothing-like-it”.", "firefox-esr ×", "firefox ×")
	c.Press("shift+tab", "enter") // the last control is the main action
	c.Lacks("Already here", "Selected")
	has(c, workstation, "firefox-esr", "!\"firefox\"")
	has(c, homeserver, "firefox-esr", "\"firefox\"")

	// The machines picked are the ones offered next time.
	c.Go("packages")
	c.Tap("Add packages")
	c.Has("[x] homeserver", "[x] workstation")
	c.Type("requests")
	c.Press("enter")
	c.Tap("] homeserver")
	c.Tap("] workstation")
	c.Tap("] Every machine")
	c.Tap("[ ] python3Packages.requests")
	c.Has("Add 1 package to every machine")
	c.Tap("python3Packages.requests ×")
	c.Has("nothing yet")
	c.Tap("[ ] python3Packages.requests")
	c.Tap("Add 1 package")
	has(c, everywhere, "python3Packages.requests")

	c.Tap("Add packages")
	c.Tap("turn on editing")
	c.Lacks("Selected")
	c.Has("λ Machines › pi")
}

func TestSearchWithoutAnIndex(t *testing.T) {
	c := console(t, 100, 30)
	broken := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(broken.Close)
	c.Svc.Jobs.Releases = broken.URL
	c.Do(func(a *app.App) { a.Go(func() { a.SearchPackages("git", []string{"homeserver"}) }) })
	c.Has("λ › git", "[x] homeserver", "404 Not", "✖ Building the search index failed; the log above says why.")
	c.Tap("[ Cancel ]")
	c.Lacks("Selected")
}
