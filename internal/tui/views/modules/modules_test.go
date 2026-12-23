package modules_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

const (
	module     = "modules/fleet/media/managed.json"
	homeserver = "hosts/homeserver/managed.json"
)

// media is a console with a module "media", on its page.
func media(t *testing.T) *tuitest.Console {
	t.Helper()
	c := tuitest.New(t)
	c.Do(func(a *app.App) { a.CreateModule("media", "Jellyfin and its disk") })
	c.Go("modules/media")
	return c
}

// at is what a JSON file has at a path, as JSON; "" for nothing.
func at(t *testing.T, c *tuitest.Console, file string, path ...string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(c.File(file)), &v); err != nil {
		t.Fatal(file, err)
	}
	for _, k := range path {
		m, _ := v.(map[string]any)
		there := false
		if v, there = m[k]; !there {
			return ""
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func want(t *testing.T, c *tuitest.Console, file, value string, path ...string) {
	t.Helper()
	if got := at(t, c, file, path...); got != value {
		t.Fatalf("%v in %s is %s, want %s\n%s", path, file, got, value, c.Screen())
	}
}

func TestMakingAModule(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("modules")
	c.Has("No modules yet.")
	c.Tap("New module")
	c.Has("┆ Create module ┆", "fleet.modules.<name>.enable")
	c.Tap("[ Cancel ]")
	c.Lacks("Create module")

	c.Tap("New module")
	c.Tap("media ")
	c.Type("9media")
	c.Has("Letters, digits, _ and -, starting with a letter or _", "┆ Create module ┆")
	c.Press("ctrl+u")
	c.Type("media")
	c.Has("fleet.modules.media.enable")
	c.Press("tab")
	c.Type("Films")
	c.Press("enter")
	want(t, c, module, `"Films"`, "description")
	c.Has("Modules › media", "Films", "No packages.")

	c.Tap("‹ Modules")
	c.Has("1 module. A machine's Modules tab", "No machine")
	c.Tap("New module")
	c.Tap("media ")
	c.Type("media")
	c.Has("There is already a module media")
}

func TestAModuleThatCannotBeRead(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	if _, err := c.Svc.Write(module, "{", ""); err != nil {
		t.Fatal(err)
	}
	c.Go("modules")
	c.Has("✖ Cannot be read")
	c.Go("modules/media")
	c.Has("No module called “media”", "Open in Code")
	c.Tap("All modules")
	c.Has("✖ Cannot be read")
}

func TestDescriptionAndDelete(t *testing.T) {
	t.Parallel()
	c := media(t)
	c.Tap("Edit description")
	c.Tap("Jellyfin and its disk")
	c.Type("!")
	c.Tap("[ Cancel ]")
	want(t, c, module, `"Jellyfin and its disk"`, "description")
	c.Tap("Edit description")
	c.Tap("Jellyfin and its disk")
	c.Press("ctrl+u")
	c.Type("Films")
	c.Press("enter")
	want(t, c, module, `"Films"`, "description")
	c.Has("Edit description")

	c.Tap("! Delete")
	c.Tap("Cancel")
	want(t, c, module, `"Films"`, "description")
	c.Press("enter") // the button has the focus again
	c.Tap("! Delete")
	if c.File(module) != "" {
		t.Fatal(c.Screen())
	}
	c.Has("No modules yet.")
}

func TestTurningAModuleOn(t *testing.T) {
	t.Parallel()
	c := media(t)
	enable := []string{"settings", "fleet", "modules", "media", "enable"}
	const shared = "modules/managed.json"
	c.Has("Code only", "It does not load a managed.json")
	c.TapNth("○──", 1) // homeserver
	want(t, c, homeserver, "true", enable...)
	c.Wait("Set here")
	c.Tap("──●")
	want(t, c, homeserver, "", enable...)

	c.Tap("○──") // every machine
	want(t, c, shared, "true", enable...)
	c.Do(func(a *app.App) { a.EvaluateAgain() })
	c.Wait("  Every machine")
	c.TapNth("──●", 1) // a machine turns it off over it
	want(t, c, homeserver, "false", enable...)
	c.Tap("──●")
	want(t, c, shared, "", enable...)
}

func TestOptionsOfAModule(t *testing.T) {
	t.Parallel()
	c := media(t)
	c.Has("No options: the module is the same on every machine that has it on.")
	c.Tap("Add option")
	c.Has("New option", "A name: letters, digits, _ and -", "┆ Add option ┆")
	c.Tap("[ Cancel ]")
	c.Lacks("New option")

	c.Tap("Add option")
	c.Tap("port   ")
	c.Type("port")
	c.Tap("str ▾")
	c.Press("up", "enter")
	c.Has("The default must be ")
	c.Tap("[ ] No default")
	c.Tap("▐ Add option ▌")
	c.Has("Each machine sets it")
	want(t, c, module, "", "options", "port", "default")

	c.Tap("[ Edit ]")
	c.Has("Option port")
	c.Tap("[x] No default")
	c.Press("tab")
	c.Type("8096")
	c.Press("enter")
	want(t, c, module, "8096", "options", "port", "default")

	// an option a setting uses stays
	c.Do(func(a *app.App) { a.SetOption("module:media", []string{"services", "x", "port"}, "@option:port@", "") })
	c.Has("Used by services.x.port", "┆ Remove ┆")
	c.Do(func(a *app.App) { a.UnsetOption("module:media", []string{"services", "x", "port"}, "") })
	c.Tap("[ Remove ]")
	want(t, c, module, "", "options", "port")
}

func TestANullDefaultIsNotNone(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	if _, err := c.Svc.Write(module, `{"description":"","options":{"disk":{"type":"anything","description":"","default":null}},"packages":[],"settings":{}}`+"\n", ""); err != nil {
		t.Fatal(err)
	}
	c.Go("modules/media")
	c.Has("null")
	c.Lacks("Each machine sets it")
	c.Tap("[ Edit ]")
	c.Has("[ ] No default")
	c.Tap("What a machine sets it to")
	c.Type("A disk")
	c.Press("enter")
	want(t, c, module, `"A disk"`, "options", "disk", "description")
	want(t, c, module, "null", "options", "disk", "default")
}

func TestPackagesOfAModule(t *testing.T) {
	t.Parallel()
	c := media(t)
	c.Has("No packages.")
	c.Tap("Add package")
	c.Has("Add a package to media")
	c.Press("esc")
	c.Do(func(a *app.App) { a.AddPackages("module:media", "", []string{"htop", "jq"}) })
	c.Tap("htop ×")
	want(t, c, module, `["jq"]`, "packages")
}

func TestSettingsOfAModule(t *testing.T) {
	t.Parallel()
	c := media(t)
	for range 1000 { // the first question for options builds their index
		if _, job, err := c.Svc.Jobs.SearchOptions(t.Context(), "homeserver", "jellyfin", 1); err != nil {
			t.Fatal(err)
		} else if job == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.Tap("services.jellyfin.enable")
	c.Type("services..x")
	c.Has("An option name such as services.jellyfin.enable", "┆ Set ┆")
	c.Press("ctrl+u")
	c.Type("jellyfin.open")
	c.Has("services.jellyfin.openFirewall")
	c.Tap("services.jellyfin.openFirewall")
	c.Tap("true, 8080")
	c.Type("{ nope")
	c.Press("enter")
	want(t, c, module, "{}", "settings")
	c.Press("ctrl+u")
	c.Type("true")
	c.Press("enter")
	want(t, c, module, "true", "settings", "services", "jellyfin", "openFirewall")
	c.Has("services.jellyfin.openFirewall = true")
	c.Tap("[ Remove ]")
	want(t, c, module, "{}", "settings")
}

func TestSecretsOfAModule(t *testing.T) {
	t.Parallel()
	c := media(t)
	const file = "secrets/modules/media.json"
	c.Tap("bsc-password")
	c.Type("no spaces")
	c.Has("┆ Save secret ┆")
	c.Press("ctrl+u")
	c.Type("token")
	c.Press("tab")
	c.Type("hunter2")
	c.Lacks("hunter2")
	c.Press("enter")
	if text := c.File(file); !strings.Contains(text, "token") || strings.Contains(text, "hunter2") {
		t.Fatalf("%s\n%s", text, c.Screen())
	}
	c.Has("No machine opens them yet", "[ Change ]", "┆ Save secret ┆")

	c.Tap("[ Change ]")
	c.Has("Encrypted before it is written")
	c.Tap("Encrypted before it is written")
	c.Type("hunter3")
	before := c.File(file)
	c.Press("enter")
	if c.File(file) == before {
		t.Fatal(c.Screen())
	}

	c.Tap("[ Delete ]")
	c.Has("Machines with media on lose /run/secrets/token")
	c.Tap("Cancel")
	if !strings.Contains(c.File(file), "token") {
		t.Fatal(c.File(file))
	}
	c.Press("enter") // the button has the focus again
	c.TapNth("! Delete", 1)
	if strings.Contains(c.File(file), "token") {
		t.Fatal(c.File(file))
	}
}
