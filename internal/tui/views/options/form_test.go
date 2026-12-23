package options_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestASwitchIsSetResetAndUndone(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options/homeserver?o=services.jellyfin.enable")
	c.Has("Whether to enable Jellyfin Media Server.", "Disabled", "┆ Save ┆")
	c.Tap("○──")
	c.Has("Enabled")
	c.Tap("Undo edits")
	c.Has("Disabled")
	wantSetting(t, c, "", "services", "jellyfin")

	c.Tap("○──")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, "true", "services", "jellyfin", "enable")
	c.Has("✎ Set here", "[ Reset ]")
	c.Press("enter") // on the switch again, not on Reset
	c.Has("Disabled")
	c.Tap("[ Reset ]")
	wantSetting(t, c, "", "services", "jellyfin")
	c.Lacks("[ Reset")
}

func TestTristate(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options/homeserver?o=services.openssh.settings.PasswordAuthentication")
	path := []string{"services", "openssh", "settings", "PasswordAuthentication"}
	c.Has("λ In code · hosts/homeserver/default.nix", "Written by hand. Saving a value here overrides it")
	c.Tap("Yes")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, "true", path...)
	c.Tap("No ")
	c.Tap("Default ") // of the option, above
	c.TapNth("Default ", 1)
	wantSetting(t, c, "", path...)
}

func TestSelect(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options/homeserver?o=services.openssh.settings.PermitRootLogin")
	c.Tap("no ▾")
	c.Has("forced-commands-only")
	c.Press("esc")
	c.Lacks("Undo edits")
	c.Tap("no ▾")
	c.Press("up", "enter")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, `"forced-commands-only"`, "services", "openssh", "settings", "PermitRootLogin")
}

func TestText(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options/homeserver?o=time.timeZone")
	path := []string{"time", "timeZone"}
	c.Tap("Europe/Madrid ")
	c.Press("ctrl+u")
	c.Has("Enter a value, or use Reset to go back to the default.", "┆ Save ┆")
	c.Type("Europe/ Paris")
	c.Has("No spaces allowed.")
	c.Press("enter")
	wantSetting(t, c, "", path...)
	c.Press("ctrl+u")
	c.Type("Europe/Paris")
	c.Press("enter")
	wantSetting(t, c, `"Europe/Paris"`, path...)
}

func TestNumber(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	declare(t, c, option("services.x.workers", "integer between 1 and 10 (both inclusive)", "4", ""))
	c.Go("options/homeserver?o=services.x.workers")
	c.Has("1 to 10")
	c.Tap("4                      1 to 10")
	for text, problem := range map[string]string{"": "Pick a value.", "0": "At least 1.", "11": "At most 10.", "2.5": "Enter a whole number.", "two": "Enter a whole number."} {
		c.Press("ctrl+u")
		c.Type(text)
		c.Has(problem, "┆ Save ┆")
	}
	c.Press("ctrl+u")
	c.Type("7")
	c.Press("enter")
	wantSetting(t, c, "7", "services", "x", "workers")
}

func TestList(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options/homeserver?o=networking.firewall.allowedTCPPorts")
	path := []string{"networking", "firewall", "allowedTCPPorts"}
	c.Has("22 ×", "8096 ×")
	c.Tap("3000 ×")
	c.Tap("Add an item")
	c.Type("70000")
	c.Press("enter")
	c.Has("70000: At most 65535.", "┆ Save ┆")
	c.Tap("70000 ×")
	c.Tap("Add an item")
	c.Type("9000")
	c.Tap("[ Add ]")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, "[22,80,443,8096,9000]", path...)
	for _, port := range []string{"22", "80", "443", "8096", "9000"} {
		c.Tap(port + " ×")
	}
	c.Has("Empty list")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, "[]", path...)
}

func TestListOfChoices(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	declare(t, c, option("services.x.modes", `list of one of "a", "b"`, "[ ]", ""))
	c.Go("options/homeserver?o=services.x.modes")
	c.Tap("Add an item ▾")
	c.Press("down", "enter")
	c.Has("b ×")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, `["b"]`, "services", "x", "modes")
}

func TestNestedValue(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	declare(t, c, option("services.x.settings", "JSON value", `{ }`, ""))
	c.Go("options/homeserver?o=services.x.settings")
	path := []string{"services", "x", "settings"}
	add := func(name string, down int) { // in Text, Number, Yes/no, Attribute set, List
		t.Helper()
		c.Tap("New attribute")
		c.Type(name)
		c.Press("tab", "enter")
		for range down {
			c.Press("down")
		}
		c.Press("enter")
		c.Tap("[ Add ]")
	}
	c.Has("No attributes", "┆ Save ┆")
	add("port", 1)
	add("tls", 1)
	c.Tap("○──")
	add("names", 2)
	c.Has("Empty list")
	c.Tap(" Text ▾") // the list's, the set's stays
	c.Press("esc")
	c.Tap("[ Add an item ]")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, `{"names":[""],"port":0,"tls":true}`, path...)

	c.Tap("New attribute")
	c.Type("port")
	c.Has("It is there already", "┆ Add ┆")
	c.Press("ctrl+u")
	c.TapNth("0        ", 1) // the first one is in the list of what is set
	c.Press("ctrl+u")
	c.Type("80x")
	c.Has("Enter a number.", "┆ Save ┆")
	c.Press("ctrl+u")
	c.Type("8080")
	c.TapNth("×", 0) // the list
	c.Tap("▐ Save ▌")
	wantSetting(t, c, `{"port":8080,"tls":true}`, path...)

	c.Tap("Edit as JSON")
	c.Has(`"port": 8080,`)
	c.Tap(`"port": 8080,`)
	c.Type("x")
	c.Has("Not valid JSON", "┆ Save ┆")
	c.Press("backspace")
	c.Lacks("Not valid JSON")
	c.Tap("Edit as a form")
	c.Has("New attribute")
}

func TestJSON(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 100, 60)
	declare(t, c, option("services.x.package", "package", "", ""))
	c.Go("options/homeserver?o=services.x.package")
	c.Has("This type has no dedicated control")
	path := []string{"services", "x", "package"}
	c.Press("tab", "tab")
	for text, problem := range map[string]string{" ": "Enter a JSON value.", "[1": "Not valid JSON", "null": "null cannot be stored; use Reset instead."} {
		c.Press("ctrl+u")
		c.Type(text)
		c.Has(problem, "┆ Save ┆")
	}
	c.Press("ctrl+u")
	c.Type("{\"a\":\n[1.50]}")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, `{"a":[1.5]}`, path...)
	c.Has(`"a": [`)
}

func TestSecretFile(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	declare(t, c,
		option("users.users.<name>.hashedPasswordFile", "null or string", "null", ""),
		option("services.x.environmentFile", "null or absolute path", "null", ""),
	)
	c.Go("options/homeserver?o=services.x.environmentFile")
	c.Tap("Use a secret…")
	c.Press("esc")
	c.Lacks("Undo edits")
	c.Tap("Use a secret…")
	c.Has("pablo-password", "wifi")
	c.Press("down", "enter")
	c.Has("/run/secrets/wifi")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, `"/run/secrets/wifi"`, "services", "x", "environmentFile")

	// a password hash is decrypted before users are made
	c.Go("options/homeserver?o=users.users.pablo.hashedPasswordFile")
	c.Has("╭─ users.users.<name>.hashedPasswordFile", "Nothing is set for “pablo” on homeserver")
	c.Tap("Use a secret…")
	c.Press("down", "enter")
	c.Has("/run/secrets-for-users/wifi")
	c.Tap("▐ Save ▌")
	wantSetting(t, c, `"/run/secrets-for-users/wifi"`, "users", "users", "pablo", "hashedPasswordFile")
	wantSetting(t, c, "true", "sops", "secrets", "wifi", "neededForUsers")
}

func TestNamesInAnOption(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	const root = "services.nginx.virtualHosts.<name>.root"
	c.Go("options/homeserver?o=" + root)
	c.Tap("<name>  ")
	c.Press("tab")
	c.Type("/srv")
	c.Has("Name the <name> first.", "┆ Save ┆")
	c.Tap("<name>  ")
	c.Type("a.example")
	c.Has("Nothing is set for “a.example”")
	c.Press("tab")
	c.Type("/srv/a")
	c.Press("enter")
	wantSetting(t, c, `"/srv/a"`, "services", "nginx", "virtualHosts", "a.example", "root")

	c.Tap("a.example   ")
	c.Press("ctrl+u")
	c.Type("a")
	c.Has("Set here: a.example")
	c.Tap("a.example")
	c.Has("✎ Set here", "[ Reset ]")

	// one of what is set here opens the option that declares it, or holds it
	c.Go("options/homeserver")
	c.Tap(`services.nginx.virtualHosts."a.ex`)
	c.Has("╭─ "+root, `"/srv/a"`, "[ Reset ]")
}

func TestWhatCannotBeSet(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	declare(t, c, option("services.x.items.*.name", "string", "", ""))
	c.Go("options/homeserver?o=system.nixos.release")
	c.Has("Read-only: NixOS computes this option; it cannot be set.")
	c.Lacks("Save")
	c.Go("options/homeserver?o=services.x.items.*.name")
	c.Has("This option sits inside a list of submodules")
	c.Lacks("Save", "ON EVERY MACHINE")
}

func TestDocumentation(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	declare(t, c, option("services.x.enable", "boolean", "false", "Whether to run *x*, see [the manual](https://example.org/x).\n\n- one\n- {option}`services.x.port`\n\n::: {.warning}\nMind the dog.\n:::"))
	c.Go("options/homeserver?o=services.x.enable")
	c.Has("Whether to run x, see the manual.", "• one", "• services.x.port", "▲ Warning", "Mind the dog.", "the manual ↗")
}

func TestCopyingToOtherMachines(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("options/homeserver?o=services.openssh.settings.PermitRootLogin")
	path := []string{"services", "openssh", "settings", "PermitRootLogin"}
	const workstation = "hosts/workstation/managed.json"
	c.Has("3 different values")
	c.Tap("[ Copy to… ]")
	c.Has(`Set "no"`, "from homeserver on:", "[x] workstation", "Each machine gets it in its managed.json")
	c.Lacks("[x] pi", "[ ] pi")
	c.Tap("[x] workstation")
	c.Has("┆ Pick machines ┆")
	c.Tap("[ Cancel ]")
	c.Lacks("from homeserver on:")
	c.Tap("[ Copy to… ]")
	c.Tap("Copy to 1 machine")
	if got := setting(t, c, workstation, path...); got != `"no"` {
		t.Fatal(got)
	}
	c.Lacks("from homeserver on:")

	// pi is Code only, but its value can go to the others
	c.TapNth("[ Copy to… ]", 1)
	c.Has("from pi on:", "[x] homeserver", "[x] workstation")
	c.Tap("Copy to 2 machines")
	wantSetting(t, c, `"yes"`, path...)
	if got := setting(t, c, workstation, path...); got != `"yes"` {
		t.Fatal(got)
	}
	c.Tap("[ Copy to… ]")
	c.Has("[ ] workstation already")
}

func TestAValueSavedWholeStartsFromTheOneThatApplies(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	held := filepath.Join(t.TempDir(), "held")
	if err := os.WriteFile(held, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(held) // or the server waits for it to close
	nix(t, c, `case "$*" in *nixmgr:values*) while [ -f `+held+` ]; do sleep 0.05; done ;; esac`)
	open := make(chan struct{})
	go func() { c.Go("options/homeserver?o=networking.firewall.allowedTCPPorts"); close(open) }()
	for range 1000 {
		if strings.Contains(c.Screen(), "Reading the value that applies now") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.Has("Reading the value that applies now", "Empty list")
	os.Remove(held)
	<-open
	c.Has("22 ×", "8096 ×")
	c.Lacks("Reading the value that applies now")
}
