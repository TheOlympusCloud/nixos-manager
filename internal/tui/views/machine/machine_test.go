package machine_test

import (
	"encoding/json"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

// at fails the test unless the console is on a route.
func at(c *tuitest.Console, want string) {
	c.T.Helper()
	got := ""
	c.Do(func(a *app.App) { got = a.Route.String() })
	if got != want {
		c.T.Fatalf("the console is on %s, not %s", got, want)
	}
}

// is fails the test unless homeserver's managed.json has a setting with this value, as JSON; "" for none.
func is(c *tuitest.Console, want string, path ...string) {
	c.T.Helper()
	var file struct{ Settings map[string]any }
	if err := json.Unmarshal([]byte(c.File("hosts/homeserver/managed.json")), &file); err != nil {
		c.T.Fatal(err)
	}
	var now any = file.Settings
	for _, p := range path {
		in, _ := now.(map[string]any)
		now = in[p]
	}
	got := ""
	if now != nil {
		b, _ := json.Marshal(now)
		got = string(b)
	}
	if got != want {
		c.T.Fatalf("%v is %s in managed.json, not %s", path, got, want)
	}
}

// broken makes every evaluation from now on fail, until the function it returns is called.
func broken(c *tuitest.Console) (mend func()) {
	nix := c.Svc.Jobs.Nix
	c.Svc.Jobs.Nix = "/bin/false"
	return func() { c.Svc.Jobs.Nix = nix }
}

func TestPage(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/homeserver")
	c.Has("x86_64", "✎ Editable here", "● Up to date", "Host name homeserver", "Kernel 6.12.58", "Packages 17", "Users 1", "FEATURES")
	c.Tap("Essentials")
	at(c, "machines/homeserver/essentials")
	c.Has("Region")
	c.Press("right", "enter") // the tabs, by keyboard
	at(c, "machines/homeserver/packages")
	c.Go("machines/homeserver/nonsense")
	c.Has("FEATURES")
	c.Tap("✎ Editable here")
	at(c, "code/hosts/homeserver/managed.json")
	c.Go("machines/homeserver")
	c.Tap("[ Options ]")
	at(c, "options/homeserver")

	c.Go("machines/pi")
	c.Has("λ Code only", "Turn on editing", "✖ Deploy failed")
	c.Lacks("Editable here")
}

func TestBroken(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/oldbox/essentials")
	c.Has("Does not evaluate", "Evaluation failed", "infinite recursion")
	c.Lacks("Overview", "Region", "[ Options ]")
	c.Tap("Open hosts/oldbox/default.nix")
	at(c, "code/hosts/oldbox/default.nix")
	c.Go("machines/oldbox")
	c.Tap("Run checks")
	at(c, "changes")
	c.Go("machines/oldbox")
	c.Tap("Evaluate again")
	if c.Called("POST /api/model/refresh") == 0 {
		t.Error("nothing was evaluated again")
	}
}

func TestUnknown(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/nova")
	c.Has("No machine called “nova”", "It may have been renamed or removed.")
	c.Tap("New machine")
	at(c, "machines?new=1")
	c.Press("esc") // the wizard

	// Made here, and not in the evaluation.
	made := core.MachineCreated{Name: "nova", Files: []string{"hosts/nova/default.nix"}, Snippet: "nova = mkHost \"nova\";"}
	c.Do(func(a *app.App) { a.Created["nova"] = made })
	c.Go("machines/nova")
	c.Has("nova was created", "This flake lists its machines by hand", "Open flake.nix")
	c.Tap("Copy")
	if c.Copied != made.Snippet {
		t.Errorf("copied %q", c.Copied)
	}
	if _, err := c.Svc.Write("hosts/nova/default.nix", "{ }\n", ""); err != nil {
		t.Fatal(err)
	}
	c.Tap("hosts/nova/default.nix")
	at(c, "code/hosts/nova/default.nix")
	made.Registered = true
	c.Do(func(a *app.App) { a.Created["nova"] = made })
	c.Go("machines/nova")
	c.Has("but the last evaluation does not list it")
	c.Lacks("Open flake.nix")
}

func TestSmall(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 60, 40)
	for _, tab := range []string{"overview", "essentials", "network", "dependencies", "users", "modules"} {
		c.Go("machines/homeserver/" + tab)
		c.Has("Network & storage")
	}
}
