package home_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/home"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

const (
	managedFile = "hosts/homeserver/managed.json"
	toml        = ".config/supersonic/config.toml"
)

func machine(a *app.App) app.View { return home.Tab(a, a.Route.Part(0)) }

// tab opens a machine's Home without the page around it.
func tab(c *tuitest.Console, host string) {
	c.Do(func(a *app.App) { a.Views["machines"] = machine })
	c.Go("machines/" + host + "/home")
}

type remodelled struct {
	app.View
	change func()
}

func (v remodelled) Draw(d *ui.Doc) { v.change(); v.View.Draw(d) }

// remodel shows a machine or a home with its evaluation changed, at every
// drawing: the console may read the evaluation again at any moment.
func remodel(c *tuitest.Console, route string, view func(a *app.App) app.View, change func(a *app.App)) {
	c.Do(func(a *app.App) {
		a.Views["machines"] = func(a *app.App) app.View { return remodelled{view(a), func() { change(a) }} }
	})
	c.Go("nowhere") // or the view on the screen would stay
	c.Go("machines/" + route)
}

func ok[T any](c *tuitest.Console) func(T, error) T {
	return func(v T, err error) T {
		c.T.Helper()
		if err != nil {
			c.T.Fatal(err)
		}
		return v
	}
}

// full gives pablo a home on homeserver with something of everything in it.
func full(c *tuitest.Console) {
	c.T.Helper()
	const hs = "homeserver"
	must := ok[core.ManagedView](c)
	must(c.Svc.SetHome(hs, core.HomeEdit{User: "pablo", Enable: true, StateVersion: "26.05"}))
	must(c.Svc.EditPackages(hs, core.PackageEdit{User: "pablo", Add: []string{"supersonic", "htop"}, Exclude: []string{"nano"}}))
	must(c.Svc.EditPackages(core.SharedHost, core.PackageEdit{User: "pablo", Add: []string{"ripgrep"}, Exclude: []string{"cowsay"}}))
	must(c.Svc.LinkHomeSecret(hs, core.HomeSecretEdit{User: "pablo", Path: ".netrc", Secret: "wifi"}))
	must(c.Svc.LinkHomeSecret(core.SharedHost, core.HomeSecretEdit{User: "pablo", Path: ".config/gh/hosts.yml", Secret: "github"}))
	must(c.Svc.SetHomeConfig(hs, core.HomeConfigEdit{User: "pablo", Path: toml, Format: "toml", Process: "supersonic"}))
	for _, e := range []core.HomeConfigKeyEdit{
		{Key: []string{"Application", "EnableSystemTray"}, Value: true},
		{Key: []string{"Application", "UIScale"}, Value: 1.25},
		{Key: []string{"Servers[ID=8f2c]", "Token"}, Secret: "music-token"},
		{Key: []string{"Columns"}, Value: []any{"Title", "Artist"}},
	} {
		e.User, e.Path = "pablo", toml
		must(c.Svc.EditHomeConfigKey(hs, e))
	}
	must(c.Svc.EditKeyring(hs, core.KeyringEdit{User: "pablo", KeyringEntry: core.KeyringEntry{
		Label: "Navidrome", Attributes: map[string]string{"service": "supersonic", "username": "8f2c"}, Secret: "wifi",
	}}))
	write := ok[string](c)
	write(c.Svc.Write("hosts/homeserver/home/pablo/files/.zshrc", "x\n", ""))
	write(c.Svc.Write("hosts/homeserver/home/pablo/templates/.config/app/token", "x\n", ""))
	c.Do(func(a *app.App) { a.Refresh() })
	tab(c, hs)
}

// on clicks what stands in the first row that shows a text.
func on(c *tuitest.Console, row, what string) {
	c.T.Helper()
	n := 0
	for _, l := range strings.Split(c.Screen(), "\n") {
		if strings.Contains(l, row) && strings.Contains(l, what) {
			c.TapNth(what, n)
			return
		}
		n += strings.Count(l, what)
	}
	c.T.Fatalf("no row with %q has %q:\n%s", row, what, c.Screen())
}

// pablo is what a managed file has of pablo's home.
func pablo(c *tuitest.Console, file string) core.HomeManaged {
	c.T.Helper()
	var m struct{ Home map[string]core.HomeManaged }
	if err := json.Unmarshal([]byte(c.File(file)), &m); err != nil {
		c.T.Fatalf("%s: %v", file, err)
	}
	return m.Home["pablo"]
}

func check(c *tuitest.Console, what string, good bool) {
	c.T.Helper()
	if !good {
		c.T.Fatalf("not so: %s\n%s\n%s", what, c.File(managedFile), c.File("modules/managed.json"))
	}
}

func TestTurnOnAndOff(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	tab(c, "homeserver")
	c.Has("pablo has no home here", "It starts at release 26.05")
	c.Tap("Turn on home-manager for pablo")
	c.Has("✎ Managed here", "No packages in pablo's home.", "home.stateVersion", `"26.05"`)
	check(c, "the home is on", strings.Contains(c.File(managedFile), `"stateVersion": "26.05"`) && pablo(c, managedFile).Packages != nil)

	c.Tap("Stop managing here")
	c.Has("Stop managing pablo's home here?", "custom.nix stay in the repository,")
	c.Press("enter") // the harmless answer is the first one
	check(c, "it is still on", pablo(c, managedFile).Packages != nil)
	c.Tap("Stop managing here")
	c.Tap("[! Stop managing ]")
	c.Has("pablo has no home here")
	check(c, "it is off", pablo(c, managedFile).Packages == nil)
}

func TestPackages(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	full(c)
	c.Has("PACKAGES 3", "⌫ Removed on every machine", "⌫ Removed here", "⇉ Every machine · modules/managed.json", "┆ Restore ┆")
	remove := func(name string) { t.Helper(); on(c, " "+name+" ", "Remove ") }
	remove("htop")
	check(c, "htop is gone", slices.Equal(pablo(c, managedFile).Packages, []string{"supersonic"}))
	on(c, "nano ", "Restore")
	check(c, "nano is back", len(pablo(c, managedFile).RemovedPackages) == 0)

	remove("ripgrep")
	c.Has("Remove ripgrep from pablo's home?", "ripgrep comes from modules/managed.json, which stays as it is")
	c.Press("esc")
	check(c, "nothing was removed", len(pablo(c, managedFile).RemovedPackages) == 0)
	remove("ripgrep")
	c.Press("enter")
	check(c, "ripgrep is removed here", slices.Equal(pablo(c, managedFile).RemovedPackages, []string{"ripgrep"}))

	c.Tap(" Every machine ")
	c.Has("Changes go to modules/managed.json,")
	remove("supersonic")
	c.Has("Remove supersonic from pablo's home on every machine?", "homeserver adds it itself, so it")
	c.Press("enter")
	all := pablo(c, "modules/managed.json")
	check(c, "supersonic is removed everywhere", slices.Contains(all.RemovedPackages, "supersonic") && slices.Contains(pablo(c, managedFile).Packages, "supersonic"))

	c.Tap("Add packages")
	c.Has("Add packages to pablo's home on every machine")
	c.Press("esc")
	c.Do(func(a *app.App) { home.Pick(a.Current(), "homeserver", "fd") })
	check(c, "fd is added", slices.Contains(pablo(c, managedFile).Packages, "fd"))
}

func TestHomeWrittenByHand(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	tab(c, "workstation")
	c.Has("λ Written by hand", "· home-manager configuration", "~/.zshrc · from home-manager modules", "workstation has no sops-nix: secrets need")
	c.Tap("Remove")
	c.Has("Remove bat from pablo's home?", "bat comes from pablo's home-manager configuration (a module or a")
	c.Press("enter")
	check(c, "bat is removed by name", slices.Equal(pablo(c, "hosts/workstation/managed.json").RemovedPackages, []string{"bat"}))

	c.Tap("direnv ")
	c.Has("pablo's home-manager options on workstation")
	c.Press("esc")
	c.Do(func(a *app.App) {
		o := home.OptionsOf(a.Current(), "programs.git.", "")
		if o.Host != "workstation" || !o.Stacked || o.Query.Text() != "programs.git." || o.Scope.Prefix != "home-manager.users.<name>." || !slices.Equal(o.Scope.Names, []string{"pablo"}) {
			t.Errorf("the options are %+v", o)
		}
	})
	c.Tap("Create Nix for pablo")
	check(c, "the module is there", strings.Contains(c.File("hosts/workstation/home/pablo/custom.nix"), "pkgs"))
	check(c, "it is open in Code", c.App.Route.String() == app.CodeLink("hosts/workstation/home/pablo/custom.nix"))
}

func TestFiles(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	tab(c, "workstation")
	c.Tap(".config/starship.toml     ") // the field's hint, not the file above it
	c.Type("../x")
	c.Has("✖ A path inside the home folder")
	c.Press("enter", "ctrl+u")
	c.Type(".config/foot/foot.ini")
	c.Press("enter")
	if c.App.Route.View != "code" {
		t.Fatalf("a new file opens in Code, not %s", c.App.Route)
	}
	check(c, "the file is there and applies", slices.ContainsFunc(ok[[]core.Entry](c)(c.Svc.Repo.Tree()), func(e core.Entry) bool {
		return e.Path == "hosts/workstation/home/pablo/files/.config/foot/foot.ini"
	}) && pablo(c, "hosts/workstation/managed.json").Packages != nil)

	c.Go("machines/workstation/home")
	c.Tap("Delete")
	c.Has("Delete ~/.config/foot/foot.ini?", "into pablo's home.  ")
	c.Press("enter")
	c.Has("~/.config/foot/foot.ini  ")
	c.Tap("Delete")
	c.Tap("[! Delete ]")
	c.Lacks("foot.ini")
	if n := c.Called("POST /api/delete"); n != 1 {
		t.Fatalf("%d files deleted", n)
	}
}

func TestSecretsInHome(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	full(c)
	c.Has("~/.netrc = the secret wifi", "▲ Not one of homeserver's secrets", "fails until it gets github, in Settings → Secrets", "~/.config/app/token · text with secrets", "homeserver gets pablo-password, wifi.")

	c.Tap("Unlink")
	c.Tap("Unlink")
	c.Has("Unlink ~/.config/gh/hosts.yml on every machine?")
	c.Press("esc")
	check(c, "only the machine's own link is gone", len(pablo(c, managedFile).Secrets) == 0 && len(pablo(c, "modules/managed.json").Secrets) == 1)
	c.Tap("Unlink")
	c.Press("enter")
	check(c, "the shared link is gone", len(pablo(c, "modules/managed.json").Secrets) == 0)

	c.Tap("Text with secrets, edited in Code")
	c.Tap("The secret wifi")
	c.Tap(".netrc   ")
	c.Type(".config/app/token")
	c.Has("That file is already here.")
	c.Press("ctrl+u")
	c.Type(".pgpass")
	c.Tap("[ Link ]")
	check(c, "wifi is linked", pablo(c, managedFile).Secrets[".pgpass"] == "wifi")

	c.Tap("The secret wifi ")
	c.Tap("  Text with secrets, edited in Code")
	c.Tap(".netrc   ")
	c.Type(".config/msmtp/config")
	c.Press("enter")
	if c.App.Route.View != "code" {
		t.Fatalf("a file with secrets opens in Code, not %s", c.App.Route)
	}
}

func TestCopyHome(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	ok[core.ManagedView](c)(c.Svc.EditPackages("workstation", core.PackageEdit{User: "pablo", Add: []string{"fd"}}))
	tab(c, "workstation")
	c.Tap("Copy to…")
	c.Has("Give pablo on these machines the home pablo has on workstation:", "[x] homeserver turns home-manager on (26.05)")
	c.Press("esc")
	check(c, "nothing was copied", pablo(c, managedFile).Packages == nil)
	c.Tap("Copy to…")
	c.Press("enter")
	check(c, "the home is there, with its own release", slices.Equal(pablo(c, managedFile).Packages, []string{"fd"}) && strings.Contains(c.File(managedFile), `"stateVersion": "26.05"`))
}

// A machine changed only in code, or with an older managed.nix, says what is missing.
func TestLimits(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	tab(c, "pi")
	c.Has("home-manager is not loaded on pi", "inputs.home-manager.nixosModules.home-manager")
	host := func(name string, change func(h *core.Host)) {
		remodel(c, name+"/home", machine, func(a *app.App) { change(a.Host(name)) })
	}
	host("homeserver", func(h *core.Host) { h.ManagedFile = nil })
	c.Has("pablo has no home here", "homeserver is Code only:", "from managed.json and")
	c.Tap("turn on editing")
	c.Has("Turn on editing for homeserver")
	c.Press("esc")
	host("workstation", func(h *core.Host) { h.ManagedFile = nil })
	c.Has("λ Written by hand", "neovim")
	c.Lacks("Remove", "Add packages", "New file", "Add file", "Nothing set here")
	host("homeserver", func(h *core.Host) { h.Users = nil })
	c.Has("No users on homeserver", "add one in Users first.")

	c = tuitest.New(t)
	ok[core.ManagedView](c)(c.Svc.SetHome("homeserver", core.HomeEdit{User: "pablo", Enable: true}))
	host("homeserver", func(h *core.Host) { h.ManagedVersion = 2 })
	c.Has("An older managed.nix", "This needs a newer modules/managed.nix: Update managed.nix above.")
	c.Lacks("Every machine", "File, relative to ~", "Add file", "Add entry")
}
