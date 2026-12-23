package machines_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

// behind is a console whose server answers some routes ("GET /api/file") as the test wants.
func behind(t *testing.T, answers map[string]http.HandlerFunc) *tuitest.Console {
	t.Helper()
	c := tuitest.Serve(t)
	to, err := url.Parse(c.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(to)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasSuffix(path, "/download") {
			path = "/download"
		}
		if answer := answers[r.Method+" "+path]; answer != nil {
			answer(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	a, err := tui.New(srv.URL, c.State)
	if err != nil {
		t.Fatal(err)
	}
	c.Driver = app.Drive(a, 140, 200, func(string) error { return nil })
	t.Cleanup(a.Close)
	c.Settle()
	c.Type(tuitest.Password)
	c.Press("enter")
	c.Wait("OK")
	return c
}

func TestList(t *testing.T) {
	c := tuitest.New(t)
	c.Go("machines")
	c.Has("4 machines in nixosConfigurations", "✖ Does not evaluate", "✎ Editable here", "λ Code only", "aarch64", "4 packages · 2 programs", "github:nlewo/comin")

	c.Press("/")
	c.Type("aarch")
	c.Has("Open pi")
	c.Lacks("Open homeserver")
	c.Type("zz")
	c.Has("No machine matches “aarchzz”.")
	c.Press("ctrl+u")
	c.Type("openssh")
	c.Has("Open pi", "Open homeserver")
	c.Press("ctrl+u")

	c.Tap("Open workstation")
	c.Has("λ Machines › workstation")
	c.Press("alt+left")
	c.Tap("Open pablo@laptop")
	c.Has("λ Machines › pablo@laptop")
}

func TestInputs(t *testing.T) {
	c := tuitest.New(t)
	c.Go("machines")
	if err := c.Svc.Delete("flake.lock"); err != nil {
		t.Fatal(err)
	}
	c.Do(func(a *app.App) { a.Refresh() })
	c.Wait("so the inputs are not pinned")
	c.Tap("[ Lock the flake ]")
	c.Wait("Flake inputs locked")

	c.TapNth("[ Update ]", 1) // comin, home-manager, nixpkgs
	c.Wait("Flake inputs updated")
	jobs := c.Svc.Jobs.List()
	if j := jobs[0]; j.Kind != "update" || strings.Join(j.Inputs, " ") != "home-manager" {
		t.Fatalf("the update asked for: %+v", j)
	}
	c.Tap("[ Update all inputs ]")
	if j := c.Svc.Jobs.List()[0]; j.Kind != "update" || len(j.Inputs) != 0 || j.ID == jobs[0].ID {
		t.Fatalf("the update of all: %+v", j)
	}
}

func TestWizard(t *testing.T) {
	c := tuitest.New(t)
	c.Go("machines")
	c.Tap("+ New machine")
	c.Has("1 / 5", "┆ Next › ┆")
	for _, bad := range [][2]string{{"Nas", "Lowercase only."}, {"pi", "There is already a machine called pi."}, {"-", "starting and ending with a letter or digit"}} {
		c.Press("ctrl+u")
		c.Type(bad[0])
		c.Press("enter")
		c.Has(bad[1], "1 / 5")
	}
	c.Press("ctrl+u")
	c.Type("nas")
	c.Has("hosts/nas/")
	c.Press("enter")

	c.Has("What is nas for?", "✓ fail2ban")
	c.Tap("btop ×")
	c.Tap("+ attribute")
	c.Type("not a name")
	c.Press("enter")
	c.Has("A nixpkgs attribute, such as htop.")
	c.Press("ctrl+u")
	c.Type("kdePackages.kate")
	c.Press("enter")
	c.Has("kdePackages.kate ×", "Back to the preset")
	c.Tap("( ) Desktop") // another role brings its own packages
	c.Has("firefox ×")
	c.Lacks("kdePackages.kate", "Back to the preset")
	c.Tap("( ) Server")
	c.Tap("tmux ×")
	c.Tap("Next ›")

	c.Tap("ssh-ed25519 AAAA…")
	c.Type("ssh-ed25519")
	c.Has("Give the keys a user name, or clear them.", "┆ Next › ┆")
	c.Press("ctrl+u", "shift+tab")
	c.Type("root")
	c.Has("root is a system account.")
	c.Press("ctrl+u")
	c.Type("ada")
	c.Has("without a key, ada cannot log in over SSH")
	c.Tap("[ ] home-manager")
	c.Tap("Next ›")

	c.Has("Where does nas run?", "Hardware configuration")
	c.Tap("( ) BIOS")
	c.Has("Disk GRUB is on", "┆ Next › ┆")
	c.Tap("/dev/sda")
	c.Type("sda")
	c.Has("A disk in /dev, such as")
	c.Press("ctrl+u")
	c.Type("/dev/sda")
	c.Press("tab", "tab") // past Copy
	c.Type("fileSystems")
	c.Has("This does not look like a Nix file.", "┆ Next › ┆")
	c.Press("ctrl+u")
	c.Type("{ ... }:\n{ }\n")
	c.Has("No root file system")
	c.Tap("[ Copy ]")
	if c.Copied != "nixos-generate-config --show-hardware-config" {
		t.Fatalf("copied %q", c.Copied)
	}
	c.Tap("Next ›")

	c.Has("✓ flake.nix finds hosts/nas/ by itself.", "and ada has no key", "with your packages and ada")
	c.Tap(" default.nix ")
	c.Has(`boot.loader.grub.device = "/dev/sda";`)
	c.Tap("✓ Name") // the answers stay
	c.Has("1 / 5", "hosts/nas/")
	c.Press("enter", "enter", "enter", "enter")
	c.Has("5 / 5")
	c.Press("enter")
	c.Wait("Created nas")
	c.Has("λ Machines › nas", "nas is in hosts/nas/; it is being evaluated now.")
	c.Lacks("5 / 5")
	if s := c.File("hosts/nas/managed.json"); !strings.Contains(s, `"ada"`) || !strings.Contains(s, "stateVersion") || !strings.Contains(s, "wheel") || !strings.Contains(s, "htop") || strings.Contains(s, "tmux") {
		t.Fatalf("managed.json:\n%s", s)
	}
	if s := c.File("hosts/nas/default.nix"); !strings.Contains(s, `boot.loader.grub.device = "/dev/sda";`) {
		t.Fatalf("default.nix:\n%s", s)
	}
	if s := c.File("hosts/nas/hardware-configuration.nix"); !strings.HasPrefix(s, "{ ... }:\n{ }") {
		t.Fatalf("hardware-configuration.nix:\n%s", s)
	}
}

func TestWizardOtherPlatforms(t *testing.T) {
	c := tuitest.New(t)
	c.Go("machines?new=1")
	c.Type("box")
	c.Tap("( ) aarch64")
	c.Tap("Next ›")
	c.Tap("( ) Minimal")
	c.Tap("git ×")
	c.Tap("htop ×") // none at all is an answer too
	c.Tap("Next ›")
	c.Tap("Next ›")
	c.Has("GRUB's BIOS target is x86_64 only")
	c.Tap("( ) Proxmox LXC")
	c.Has("Creating the container", "--hostname box")
	c.Tap("Next ›")
	c.Tap("Create box")
	c.Has("λ Machines › box")
	if s := c.File("hosts/box/managed.json"); !strings.Contains(s, `"packages": []`) {
		t.Fatalf("managed.json:\n%s", s)
	}
	if s := c.File("hosts/box/default.nix"); !strings.Contains(s, "proxmox-lxc.nix") || !strings.Contains(s, "aarch64-linux") {
		t.Fatalf("default.nix:\n%s", s)
	}

	flake := c.File("flake.nix")
	write(t, c, "flake.nix", strings.NewReplacer("disko", "other", "readDir ./hosts", "readDir ./machines", "home-manager", "hm").Replace(flake))
	c.Go("machines")
	c.Tap("+ New machine")
	c.Type("vm")
	c.Press("enter", "enter")
	c.Type("ada")
	c.Tap("[ ] home-manager")
	c.Has("flake.nix does not mention home-manager")
	c.Tap("Next ›")
	c.Tap("( ) Proxmox VM")
	c.Tap("( ) nixos-anywhere")
	c.Tap("( ) Btrfs")
	c.Has("┆ Next › ┆", "/dev/vda")
	c.Tap("/dev/nvme0n1")
	c.Type("/dev/vda")
	c.Press("enter")
	c.Has("you will get the line to add", "flake.nix has no disko input")
	c.Tap("[ Copy ]")
	if !strings.HasPrefix(c.Copied, "disko = {") {
		t.Fatalf("copied %q", c.Copied)
	}
	c.Tap(" disk-config.nix ")
	c.Press("pgdown", "pgdown")
	c.Has("Installing it", "root@<address>")
	c.Tap("Create vm")
	c.Has("Add the disko input to flake.nix, then Lock")
	if s := c.File("hosts/vm/disk-config.nix"); !strings.Contains(s, `device = "/dev/vda";`) || !strings.Contains(s, "btrfs") {
		t.Fatalf("disk-config.nix:\n%s", s)
	}
}

func TestWizardLeft(t *testing.T) {
	c := tuitest.New(t)
	c.Go("machines?new=1")
	c.Type("nas")
	c.Press("esc")
	c.Lacks("1 / 5")
	c.Go("machines?new=1") // the address forgot it, so it opens again, empty
	c.Has("1 / 5", "hosts/name/")
	c.Tap("[ Cancel ]")
	c.Lacks("1 / 5")
	if n := c.Called("POST /api/machines"); n != 0 {
		t.Fatalf("%d machines created", n)
	}
	// Someone else makes it meanwhile: the wizard stays, with its answers.
	c.Tap("+ New machine")
	c.Type("nas")
	c.Press("enter", "enter", "enter", "enter")
	write(t, c, "hosts/nas/default.nix", "{ }\n")
	c.Press("enter")
	c.Has("A machine called nas already exists in hosts/.", "5 / 5")
}

// write puts a file into the working copy behind the console's back.
func write(t *testing.T, c *tuitest.Console, path, text string) {
	t.Helper()
	_, hash, _ := c.Svc.Read(path)
	if _, err := c.Svc.Write(path, text, hash); err != nil {
		t.Fatal(err)
	}
}

func TestNoMachines(t *testing.T) {
	c := behind(t, map[string]http.HandlerFunc{
		"GET /api/model": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"state": "ready", "model": {"tree": "0"}}`)
		},
	})
	c.Go("machines")
	c.Has("No machines yet")
	c.Lacks("Filter by name", "INSTALLER ISO")
	c.Press("enter")
	c.Has("1 / 5")
}
