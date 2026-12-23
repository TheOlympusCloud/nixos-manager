package tui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

// Every view opens at every size, and none draws past the edge of the screen.
func TestEveryViewFits(t *testing.T) {
	routes := map[string]string{ // and what tells that it is there
		"fleet": "λ Fleet", "machines": "λ Machines", "machines/homeserver": "Overview", "machines/homeserver/essentials": "Time zone",
		"machines/homeserver/packages": "restic", "machines/homeserver/dependencies": "Dependencies", "machines/homeserver/services": "openssh",
		"machines/homeserver/modules": "Modules", "machines/homeserver/users": "pablo", "machines/homeserver/home": "home-manager",
		"machines/homeserver/network": "Firewall", "machines/oldbox": "Does not evaluate", "machines/home:pablo@laptop": "home-manager",
		"packages": "btop", "services": "openssh", "modules": "New module", "options": "λ Options", "health": "λ Health",
		"deployments": "λ Deployments", "dependencies": "λ Dependencies", "inputs": "nixpkgs", "changes": "common.nix",
		"history": "Add the machines", "code": "flake.nix", "settings": "Repository", "settings/forgejo": "Forgejo",
		"settings/notifications": "ntfy", "settings/secrets": "Secrets", "settings/tokens": "Tokens", "settings/shortcuts": "Shortcuts",
	}
	for _, size := range [][2]int{{60, 20}, {100, 30}, {200, 60}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			c := tuitest.NewSized(t, size[0], size[1])
			for route, text := range routes {
				c.Go(route)
				screen := c.Screen()
				if rows := strings.Split(strings.TrimSuffix(screen, "\n"), "\n"); len(rows) > size[1] {
					t.Errorf("%s has %d rows", route, len(rows))
				} else {
					for _, row := range rows {
						if w := ui.Width(row); w > size[0] {
							t.Errorf("%s has a row of %d cells: %s", route, w, row)
						}
					}
				}
				if size[1] > 20 && !strings.Contains(screen, text) {
					t.Errorf("%s does not say %q:\n%s", route, text, screen)
				}
			}
			c.Do(func(a *app.App) { // each view was one step
				for range routes {
					a.Back()
				}
			})
			if c.App.Route.View != "fleet" {
				t.Errorf("Back leads to %s", c.App.Route)
			}
		})
	}
}
