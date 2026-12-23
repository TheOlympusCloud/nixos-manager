package home_test

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/fakesops"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/home"
)

func TestKeysThatAreSet(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	full(c)
	settings := func() map[string]any { return pablo(c, managedFile).Configs[toml].Settings }
	application := func() map[string]any { m, _ := settings()["Application"].(map[string]any); return m }
	c.Has("Supersonic · toml · merged · waits while supersonic runs", "Servers[ID=8f2c]", "music-token (not on homeserver yet)", "a list, replaced whole", "fails until it gets music-token")

	c.Tap("──●")
	check(c, "the switch is off", application()["EnableSystemTray"] == false)
	c.Tap("1.25")
	c.Press("ctrl+u")
	c.Type("big")
	c.Has("✖ Enter a number.")
	c.Press("enter")
	check(c, "no number, no change", application()["UIScale"] == 1.25)
	c.Press("ctrl+u")
	c.Type("2")
	c.Press("enter")
	check(c, "a number is saved with Enter", application()["UIScale"] == 2.0)
	c.Tap(`["Title"`)
	c.Press("ctrl+u")
	c.Type(`["Album"]`)
	c.Tap("[ Save ]")
	check(c, "a list is saved", reflect.DeepEqual(settings()["Columns"], []any{"Album"}))
	c.Lacks("[ Save ]")
	on(c, "EnableSystemTray", "Stop setting")
	check(c, "a key is unset", application()["EnableSystemTray"] == nil && application()["UIScale"] == 2.0)
	c.Tap("music-token (not on homeserver yet)")
	c.Has("Secret for Servers[ID=8f2c].Token")
	c.Press("down", "enter")
	token := pablo(c, managedFile).Configs[toml].Secrets["Servers[ID=8f2c]"]
	check(c, "another secret is used", reflect.DeepEqual(token, map[string]any{"Token": "wifi"}))
	c.Lacks("music-token")
}

func TestNewKeys(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	full(c)
	pub, _ := fakesops.HostKey(t)
	ok[core.SecretMachine](c)(c.Svc.Secrets.SetMachineKey(context.Background(), "homeserver", pub))
	cfg := func() core.HomeConfig { return pablo(c, managedFile).Configs[toml] }
	kind := "Text"
	as := func(to string) {
		t.Helper()
		on(c, "Servers[ID=…].Hostname", " "+kind+" ▾")
		c.Tap("  " + to)
		kind = to
	}
	key := func(name string) { t.Helper(); c.Tap("Servers[ID=…].Hostname"); c.Type(name) }

	key("Theme..x")
	c.Has("An empty part: two dots, or one at an end.")
	c.Press("ctrl+u")
	c.Type("Theme")
	c.Press("tab", "tab")
	c.Type("Dark")
	c.Press("enter")
	check(c, "a text is set", cfg().Settings["Theme"] == "Dark")
	c.Has("Servers[ID=…].Hostname") // the form is empty again

	as("Number")
	key("Volume")
	c.Has("✖ Enter a number.", "┆ Set ┆")
	c.Press("tab", "tab")
	c.Type("80")
	c.Tap("[ Set ]")
	check(c, "a number is set", cfg().Settings["Volume"] == 80.0)

	as("Yes/no")
	key("Shuffle")
	c.Tap(" Yes ")
	c.Tap("[ Set ]")
	check(c, "a yes is set", cfg().Settings["Shuffle"] == true)

	as("Secret")
	key("Password")
	c.Has("✖ Pick a secret.")
	c.Tap("Pick a secret…")
	c.Tap("New secret…")
	c.Type("bad name")
	c.Has("Letters, digits,", "┆ Save for homeserver ┆")
	c.Press("ctrl+u")
	c.Type("music-password")
	c.Press("tab")
	c.Type("hunter2")
	c.Lacks("hunter2")
	c.Has("•••••••")
	c.Press("enter")
	c.Has("music-password (not on homeserver")
	c.Tap("[ Set ]")
	check(c, "the secret's name is set", cfg().Secrets["Password"] == "music-password")
	if v, err := c.Svc.Secrets.Reveal(context.Background(), "homeserver", "music-password"); err != nil || v != "hunter2" {
		t.Fatalf("the secret is %q, %v", v, err)
	}
	c.Lacks("hunter2")
}

// A secret for a machine without a key is refused: what was typed stays.
func TestNewSecretFails(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	full(c)
	c.Tap("Add entry…")
	c.Tap("Pick a secret…")
	c.Tap("New secret…")
	c.Type("music-password")
	c.Press("tab")
	c.Type("hunter2")
	c.Press("enter")
	c.Has("Could not save music-password", "New secret for homeserver", "•••••••")
}

func TestSettingsFiles(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	full(c)
	const json = ".config/app/settings.json"
	configs := func() map[string]core.HomeConfig { return pablo(c, managedFile).Configs }

	c.Tap("[ Add file… ]")
	c.Type("/etc/x")
	c.Has("✖ A path inside the home folder", "┆ Add file ┆")
	c.Press("ctrl+u")
	c.Type(toml)
	c.Has("~/" + toml + " is already set here.")
	c.Press("ctrl+u")
	c.Type(json)
	c.Tap(" json ▾")
	c.Tap("  yaml")
	c.Tap("Whole file, when missing")
	c.Tap("text in its command line")
	c.Type("app")
	c.Press("enter")
	want := core.HomeConfig{Format: "yaml", Mode: "seed", Process: "app"}
	check(c, "the file is added", reflect.DeepEqual(configs()[json], want))
	c.Has("yaml · when missing · waits while app runs", "No keys set yet.")

	on(c, "when missing", "How it is written")
	c.Has("How ~/" + json + " is written")
	c.Tap("Merge the keys")
	c.Tap(".claude/settings.json.lock")
	c.Type(".config/app/lock")
	c.Press("enter")
	want.Mode, want.Lock = "merge", ".config/app/lock"
	check(c, "it is written another way", reflect.DeepEqual(configs()[json], want))
	c.Has("takes ~/.config/app/lock")

	on(c, "takes ~/.config/app/lock", "Stop writing it")
	c.Has("Stop writing ~/"+json+"?", "Its 0 keys are taken out of "+managedFile)
	c.Press("esc")
	check(c, "it is still written", len(configs()) == 2)
	on(c, "takes ~/.config/app/lock", "Stop writing it")
	c.Press("enter")
	check(c, "it is no longer written", len(configs()) == 1)
	on(c, "waits while supersonic runs", "Stop writing it")
	c.Has("Its 4 keys are taken out")
	c.Press("enter")
	check(c, "none is left", len(configs()) == 0)

	remodel(c, "homeserver/home", machine, func(a *app.App) {
		a.Host("homeserver").Packages = []core.Package{{Name: "supersonic"}}
	})
	c.Has("Known:")
	c.Tap("Supersonic: ~/" + toml)
	c.Press("enter") // all of it is known
	check(c, "the known file is added", reflect.DeepEqual(configs()[toml], core.HomeConfig{Format: "toml", Mode: "merge", Process: "supersonic"}))
	c.Has("No keys set yet: Servers[ID=<id>].Hostname")
	c.Lacks("Known:")
}

func TestKeyring(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	full(c)
	labels := func() (out []string) {
		for _, e := range pablo(c, managedFile).Keyring {
			out = append(out, e.Label+" "+e.Attributes["username"]+" "+e.Secret)
		}
		return out
	}
	c.Has("service=supersonic username=8f2c", "Kept in the app only", "config.toml.bak, its own backup")
	on(c, "Navidrome", "Edit")
	c.Has("Edit “Navidrome”")
	c.Type(" at home")
	c.Press("enter")
	check(c, "the label changed", slices.Equal(labels(), []string{"Navidrome at home 8f2c wifi"}))
	on(c, "Navidrome", "Edit")
	c.Press("tab")
	c.Type("0")
	c.Tap("▐ Save ▌")
	check(c, "its attributes changed, in the same entry", slices.Equal(labels(), []string{"Navidrome at home 8f2c0 wifi"}))

	c.Tap("Supersonic's password")
	c.Has("New keyring entry", "✖ Replace each <…> with the real value")
	c.Press("ctrl+u")
	c.Type("Other")
	c.Press("tab", "ctrl+u")
	c.Type("username=other")
	c.Has("Pick the secret it stores.", "┆ Add entry ┆")
	c.Tap("Pick a secret…")
	c.Tap("  wifi  ")
	c.Tap("▐ Add entry ▌")
	check(c, "an entry is added", slices.Equal(labels(), []string{"Navidrome at home 8f2c0 wifi", "Other other wifi"}))

	on(c, "Navidrome", "Remove")
	check(c, "one is removed", slices.Equal(labels(), []string{"Other other wifi"}))
}

func TestEntryProblem(t *testing.T) {
	t.Parallel()
	others := []string{"service=a\nusername=b"}
	for _, x := range []struct{ label, attrs, secret, want string }{
		{"", "", "", ""},
		{"", "service=a", "s", "Give it a label."},
		{"L", "", "s", "Give the attributes the app looks its item up by, such as service=…"},
		{"L", "service", "s", "service: write key=value."},
		{"L", "service=<ID>", "s", "Replace each <…> with the real value, such as the server ID from Supersonic’s config.toml."},
		{"L", "username=b\nservice=a", "s", "Another entry has the same attributes."},
		{"L", "service=a", "", "Pick the secret it stores."},
		{"L", "service=a", "s", ""},
	} {
		if got := home.EntryProblem(x.label, x.attrs, x.secret, others); got != x.want {
			t.Errorf("%q, %q, %q: %q, want %q", x.label, x.attrs, x.secret, got, x.want)
		}
	}
}
