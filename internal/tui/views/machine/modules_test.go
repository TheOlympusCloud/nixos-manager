package machine_test

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func fleetModule(path ...string) []string { return append([]string{"fleet", "modules"}, path...) }

// media makes a module with an option of each kind.
func media(c *tuitest.Console) {
	c.T.Helper()
	ok := false
	c.Do(func(a *app.App) {
		ok = a.CreateModule("media", "Plays and serves films.") && a.EditModule("media", core.ModuleEdit{Options: map[string]*core.ModuleOption{
			"port":   {Type: "port", Default: 8096, Description: "Where it listens."},
			"folder": {Type: "str"},
			"users":  {Type: "listOf str", Default: []string{"pablo"}},
			"public": {Type: "bool", Default: false},
			"extra":  {Type: "anything"},
		}}, "Added the options")
	})
	if !ok {
		c.T.Fatal("no module")
	}
}

func TestModules(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/homeserver/modules")
	c.Has("There are no modules yet.")
	c.Tap("Create one")
	c.TapNth("Create one", 1)
	at(c, "modules")
}

func TestModuleSwitch(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	media(c)
	c.Go("machines/homeserver/modules")
	c.Has("╭─ media ─", "Plays and serves films.")
	c.Lacks("folder", "✎ Set here")
	c.Tap("○──")
	is(c, `{"enable":true}`, fleetModule("media")...)
	c.Has("✎ Set here", "▲ Not set: needed", "· Default", "Where it listens.")
	c.Tap("──●")
	is(c, "", fleetModule("media")...)
	c.Lacks("folder")
	c.Tap("All modules")
	at(c, "modules")
	c.Go("machines/homeserver/modules")
	c.TapNth("Module", 3)
	at(c, "modules/media")

	c.Go("machines/pi/modules")
	c.Has("pi is Code only: turn on editing to turn modules on here", "╭─ media ─")
	c.Lacks("○──")
}

func TestModuleOptions(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	media(c)
	c.Go("machines/homeserver/modules")
	c.Tap("○──")

	c.Tap("8096")
	c.Press("ctrl+u")
	c.Type("99999")
	c.Has("Must be a port, from 0 to 65535")
	c.Press("enter")
	is(c, "", fleetModule("media", "port")...)
	c.Tap("Undo")
	c.Has("8096")
	c.Tap("8096")
	c.Press("ctrl+u")
	c.Type("8920")
	c.Press("enter")
	is(c, "8920", fleetModule("media", "port")...)
	c.Lacks("Undo")
	c.Tap("Reset")
	is(c, "", fleetModule("media", "port")...)
	c.Has("8096")

	c.Tap("true")
	is(c, "", fleetModule("media", "public")...)
	c.Tap("Save")
	is(c, "true", fleetModule("media", "public")...)

	c.Tap("JSON")
	c.Type(`{"a": `)
	c.Has("Must be a JSON value")
	c.Type("1}")
	c.Tap("Save")
	is(c, `{"a":1}`, fleetModule("media", "extra")...)
}
