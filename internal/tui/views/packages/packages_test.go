package packages_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/packages"
)

// TestMain puts a brotli first on the PATH that unpacks any release to the packages below.
func TestMain(m *testing.M) {
	type obj = map[string]any
	list := obj{}
	for attr, p := range nixpkgs {
		list[attr] = obj{"pname": p[0], "version": p[1], "meta": obj{"description": p[2]}}
	}
	text, err := json.Marshal(obj{"packages": list})
	if err != nil {
		panic(err)
	}
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	dir, err := os.MkdirTemp(filepath.Dir(exe), "bin") // go test removes it with the binary
	if err != nil {
		panic(err)
	}
	script := "#!/bin/sh\ncat > /dev/null\ncat <<'EOF'\n" + string(text) + "\nEOF\n"
	if err := os.WriteFile(filepath.Join(dir, "brotli"), []byte(script), 0o755); err != nil {
		panic(err)
	}
	os.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	tuitest.Main(m)
}

// machine is a machine's page with only the tabs of this package.
type machine struct {
	*app.App
	packages, services app.View
}

func (m *machine) Draw(d *ui.Doc) {
	if m.Route.Part(1) == "services" {
		m.services.Draw(d)
	} else {
		m.packages.Draw(d)
	}
}

// nixpkgs are the packages of the index, by attribute: name, version, description.
var nixpkgs = map[string][3]string{
	"firefox":                  {"firefox", "145.0", "Web browser built from Firefox source tree"},
	"firefox-esr":              {"firefox-esr", "140.4.0esr", "Web browser built from Firefox Extended Support Release source tree"},
	"firefox-devedition":       {"firefox-devedition", "146.0b2", "Web browser built from Firefox Developer Edition source tree"},
	"python3Packages.requests": {"requests", "2.32.5", "HTTP library for Python"},
	"restic":                   {"restic", "0.18.1", "Backup program that is fast, efficient and secure"},
	"nano":                     {"nano", "8.6", "Small, user-friendly console text editor"},
	"neovim":                   {"neovim", "0.11.5", "Vim text editor fork focused on extensibility and agility"},
}

func console(t *testing.T, w, h int) *tuitest.Console {
	t.Helper()
	t.Parallel()
	c := tuitest.NewSized(t, w, h)
	c.Do(func(a *app.App) {
		a.Views["machines"] = func(a *app.App) app.View {
			name := a.Route.Part(0)
			return &machine{a, packages.PackagesTab(a, name), packages.ServicesTab(a, name)}
		}
	})
	return c
}

// filter types into the page's filter, whatever has the focus.
func filter(c *tuitest.Console, text string) {
	c.T.Helper()
	c.Press("/", "ctrl+u")
	c.Type(text)
}

// has fails the test unless a file of the working copy holds every text, and none of those after "!".
func has(c *tuitest.Console, file string, texts ...string) {
	c.T.Helper()
	got := c.File(file)
	for _, s := range texts {
		if not, ok := strings.CutPrefix(s, "!"); strings.Contains(got, strings.TrimPrefix(s, "!")) == ok {
			c.T.Fatalf("%s: %q should be there: %v\n%s", file, not, !ok, got)
		}
	}
}

// The rows of a dialog, and of a drawer.
var inDialog, inDrawer = regexp.MustCompile(`║(.*)║`), regexp.MustCompile(`┃(.*)┃`)

// says is Has for the sentences of the dialog on top, which wrap.
func says(c *tuitest.Console, texts ...string) {
	c.T.Helper()
	rows := inDialog.FindAllStringSubmatch(c.Screen(), -1)
	if rows == nil {
		rows = inDrawer.FindAllStringSubmatch(c.Screen(), -1)
	}
	var all []string
	for _, m := range rows {
		all = append(all, strings.Fields(m[1])...)
	}
	for _, s := range texts {
		if !strings.Contains(strings.Join(all, " "), s) {
			c.T.Fatalf("the dialog does not say %q:\n%s", s, c.Screen())
		}
	}
}

// fleet makes Nix answer with other machines from now on, and evaluates them.
func fleet(c *tuitest.Console, change func(hosts map[string]core.Host)) {
	c.T.Helper()
	must := func(err error) {
		c.T.Helper()
		if err != nil {
			c.T.Fatal(err)
		}
	}
	nix, dir := c.Svc.Jobs.Nix, c.T.TempDir()
	must(os.CopyFS(dir, os.DirFS(filepath.Join(filepath.Dir(nix), "../../internal/core/testdata/fleet"))))
	hosts := map[string]core.Host{}
	for _, name := range []string{"homeserver", "workstation", "pi"} {
		var h core.Host
		b, err := os.ReadFile(filepath.Join(dir, "host-"+name+".json"))
		must(err)
		must(json.Unmarshal(b, &h))
		hosts[name] = h
	}
	change(hosts)
	write := func(file string, v any) {
		b, err := json.Marshal(v)
		must(err)
		must(os.WriteFile(filepath.Join(dir, file), b, 0o600))
	}
	for name, h := range hosts {
		write("host-"+name+".json", h)
	}
	write("discover.json", map[string]any{"nixos": slices.Sorted(maps.Keys(hosts))})
	script := filepath.Join(dir, "nix")
	must(os.WriteFile(script, []byte("#!/bin/sh\nNIXMGR_FAKE_FIXTURES="+dir+" exec "+nix+" \"$@\"\n"), 0o755))
	c.Svc.Jobs.Nix = script
	c.Do(func(a *app.App) {
		_, err := a.API.SaveFile("NOTES", "", "") // an evaluation of the same files would keep the machines
		must(err)
		a.LoadModel()
	})
	for wait := true; wait; {
		c.Do(func(a *app.App) { wait = a.Computing })
	}
}

const (
	homeserver  = "hosts/homeserver/managed.json"
	workstation = "hosts/workstation/managed.json"
	everywhere  = "modules/managed.json"
)
