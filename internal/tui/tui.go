// Package tui is the console in the terminal: everything the web page does,
// through the same API of the same server.
package tui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/fleet"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/home"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/machine"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/machines"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/modules"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/ops"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/options"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/packages"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/repo"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/settings"
)

// New is a console of the nixos-manager at an address; state is the folder that
// keeps this user's session and choices.
func New(address, state string) (*app.App, error) {
	c, err := api.New(address, state)
	if err != nil {
		return nil, err
	}
	a := app.New(c, state)
	a.Views = map[string]func(*app.App) app.View{
		"fleet": fleet.Fleet,
		"machines": func(a *app.App) app.View {
			switch name := a.Route.Part(0); {
			case name == "":
				return machines.Machines(a)
			case strings.HasPrefix(name, logic.Home):
				return home.Page(a)
			}
			return machine.Page(a)
		},
		"packages":     packages.Packages,
		"services":     packages.Services,
		"modules":      modules.Modules,
		"options":      options.Options,
		"health":       ops.Health,
		"deployments":  ops.Deployments,
		"dependencies": ops.Dependencies,
		"inputs":       ops.Inputs,
		"changes":      repo.Changes,
		"history":      repo.History,
		"code":         repo.Code,
		"settings":     settings.Settings,
	}
	a.SearchPackages = func(query string, hosts []string) { packages.Search(a, query, hosts) }
	return a, nil
}

// StateDir is where a user's session and choices are kept.
func StateDir() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "nixos-manager-tui"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "nixos-manager-tui"), nil
}
