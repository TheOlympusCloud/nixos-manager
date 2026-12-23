package machines_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/fakesops"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/machines"
)

// homeDir gives the test a home folder of its own, with these folders in it.
func homeDir(t *testing.T, folders ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DOWNLOAD_DIR", "")
	for _, f := range folders {
		if err := os.Mkdir(filepath.Join(home, f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func files(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func TestISO(t *testing.T) {
	home := homeDir(t, "Downloads", "elsewhere")
	c := tuitest.New(t)
	c.Go("machines")
	c.Has("homeserver does not load the deployment report module")
	c.Tap("homeserver ▾")
	c.Tap("  pi")
	c.Has("pi does not load the deployment report module")
	c.Tap("[ Update the report module ]")
	c.Tap("[ Cancel ]")
	if n := c.Called("POST /api/fleet/report-module"); n != 0 {
		t.Fatal("cancelled, and updated")
	}

	c.Tap("Build ISO")
	c.Wait("● Ready")
	isos, err := c.Svc.ISOs.List()
	if err != nil || len(isos) != 1 || isos[0].Host != "pi" {
		t.Fatalf("built %+v %v", isos, err)
	}
	iso := isos[0]
	c.Has("Installing pi from "+iso.File, iso.SHA256, "Take out the stick and reboot.")
	c.Tap("[ Copy ]")
	if c.Copied != logic.FlashCommand(iso.File) {
		t.Fatalf("copied %q", c.Copied)
	}

	c.Tap("[ Download ]")
	path := filepath.Join(home, "Downloads", iso.File)
	c.Has("Downloaded")
	b, err := os.ReadFile(path)
	if sum := sha256.Sum256(b); err != nil || hex.EncodeToString(sum[:]) != iso.SHA256 {
		t.Fatalf("downloaded %d bytes, %v", len(b), err)
	}
	if got := files(t, filepath.Dir(path)); got != iso.File {
		t.Fatalf("in Downloads: %s", got)
	}

	// Never over a file that is there.
	if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.Tap("Download ◂")
	c.Has("Could not download "+iso.File, "already")
	if b, _ := os.ReadFile(path); string(b) != "mine" {
		t.Fatal("the download replaced a file")
	}
	t.Setenv("XDG_DOWNLOAD_DIR", filepath.Join(home, "elsewhere"))
	c.Tap("Download ◂")
	if got := files(t, filepath.Join(home, "elsewhere")); got != iso.File {
		t.Fatalf("in XDG_DOWNLOAD_DIR: %s", got)
	}

	// Of two, the steps are those of the one picked.
	c.Tap("pi ▾")
	c.Tap("  homeserver")
	c.Tap("Build ISO")
	c.Wait("Installing homeserver from")
	c.TapNth("[ Install steps ]", 1)
	c.Has("Installing pi from")
}

func TestISOFails(t *testing.T) {
	c := tuitest.New(t)
	c.Go("machines")
	write(t, c, "hosts/new/default.nix", "{ }\n")
	c.Do(func(a *app.App) { a.Refresh() })
	c.Do(func(a *app.App) { a.Model.Hosts[0].Name = "new" }) // one the wizard just made
	c.Tap("Build ISO")
	c.Has("new is not pushed yet: an ISO installs what the machines deploy")

	nix := filepath.Join(t.TempDir(), "nix")
	if err := os.WriteFile(nix, []byte("#!/bin/sh\necho 'evaluating the installer'\necho 'error: no space left' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.Svc.Jobs.Nix = nix
	c.Tap("new ▾")
	c.Tap("  pi")
	c.Tap("Build ISO")
	c.Lacks("is not pushed yet")
	c.Wait("✖ Failed")
	c.Has("The build of pi at", "error: no space left")
	c.Tap("Hide the log")
	c.Lacks("error: no space left")
	c.Tap("Show the log")
	c.Has("error: no space left")

	// The message about it opens the log from anywhere.
	c.Tap("Hide the log")
	job := c.Svc.Jobs.List()
	c.Go("health")
	c.Do(func(a *app.App) {
		for _, j := range job {
			if j.Kind == "iso" {
				a.ShowJob(j.ID, "iso")
			}
		}
	})
	c.Has("error: no space left")
}

// A download shows how far it is, goes on when the page is left, and leaves nothing when cancelled or cut.
func TestDownloadStops(t *testing.T) {
	home := homeDir(t) // without a Downloads folder
	sent, cut := make(chan bool, 1), make(chan bool)
	c := behind(t, map[string]http.HandlerFunc{
		"GET /api/isos": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"isos": [{"id": "pi-abcdef0-1", "host": "pi", "commit": "abcdef0123", "branch": "main", "state": "ready", "file": "nixos-pi-abcdef0.iso", "size": 1000, "sha256": "00"}]}`)
		},
		"GET /download": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "1000")
			w.Write(make([]byte, 420))
			w.(http.Flusher).Flush()
			sent <- true
			select {
			case <-r.Context().Done():
			case <-cut:
			case <-t.Context().Done():
			}
		},
	})
	start := func() chan bool {
		c.Go("machines")
		c.Wait(" Download ")
		done := make(chan bool, 1)
		go func() { done <- c.Click(" Download ", 0) }() // it returns when the download does
		<-sent
		for range 500 {
			if strings.Contains(c.Screen(), " 42%") {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if got := files(t, home); !strings.HasPrefix(got, "nixos-pi-abcdef0.iso.") || !strings.HasSuffix(got, ".part") {
			t.Errorf("while it downloads: %s", got)
		}
		return done
	}
	done := start()
	c.Tap(" Cancel ")
	<-done
	c.Has(" Download ", "Download cancelled")
	if got := files(t, home); got != "" {
		t.Fatalf("a cancelled download left %s", got)
	}

	done = start()
	cut <- true
	<-done
	c.Has("Could not download nixos-pi-abcdef0.iso", " Download ")
	if got := files(t, home); got != "" {
		t.Fatalf("a broken download left %s", got)
	}

	start() // the console closes while it downloads
	c.App.Close()
	if got := files(t, home); got != "" {
		t.Fatalf("closing the console left %s", got)
	}
}

func TestInstallCard(t *testing.T) {
	key, _ := fakesops.HostKey(t)
	other, _ := fakesops.HostKey(t)
	answer := key
	c := behind(t, map[string]http.HandlerFunc{
		"POST /api/hostkey": func(w http.ResponseWriter, _ *http.Request) {
			if answer == "" {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"error": "cannot reach nas.lan:22"}`)
				return
			}
			fmt.Fprintf(w, `{"key": %q, "fingerprint": "SHA256:of-%s"}`, answer, answer[len(answer)-6:])
		},
	})
	write(t, c, "hosts/pi/disk-config.nix", "{\n  device = \"/dev/sda\";\n}\n")
	write(t, c, "hosts/pi/hardware-configuration.nix", "# Placeholder\n{ }\n")

	c.Do(func(a *app.App) {
		a.Views["health"] = func(a *app.App) app.View { return machines.InstallCard(a, "pi") }
		a.Open("health")
	})
	c.Has("▸ INSTALL WITH NIXOS-ANYWHERE") // it runs already
	c.Tap("INSTALL WITH")
	c.Has("▾ INSTALL", "erases /dev/sda, partitions it", "which decrypts its secrets with it.", "Enter its address first", "root@<address>", "--generate-hardware-config")

	c.Tap("192.168.1.50")
	c.Type("fe80::1")
	c.Has("An IPv6 address does not work in the command", "┆ Fetch host key ┆")
	c.Press("ctrl+u")
	c.Type("nas.lan")
	c.Has("root@nas.lan")
	c.Tap("[ Copy ]")
	if !strings.Contains(c.Copied, "root@nas.lan --copy-host-keys --generate-hardware-config") {
		t.Fatalf("copied %q", c.Copied)
	}
	c.Tap("nas.lan")
	c.Press("enter")
	c.Has("SHA256:of-"+key[len(key)-6:], "Compare it with ssh-keygen")

	c.Tap("Use it for secrets")
	c.Has("is this the key of the system you booted on pi?")
	c.Lacks("It replaces the key")
	c.TapNth("[ Cancel ]", 0)
	if n := c.Called("PUT /api/secrets/machines/pi"); n != 0 {
		t.Fatal("cancelled, and approved")
	}
	c.Tap("Use it for secrets")
	c.Press("enter")
	c.Has("✓ pi's secrets are encrypted for this key.")
	st, err := c.Svc.Secrets.Status(t.Context())
	if err != nil || len(st.Machines) != 1 || st.Machines[0].Key != key {
		t.Fatalf("approved %+v %v", st.Machines, err)
	}
	if c.Called("POST /api/secrets/report-tokens") != 1 {
		t.Fatal("its report token was not stored")
	}

	// The address and the key outlive the page.
	c.Go("inputs")
	c.Go("health")
	c.Has("nas.lan", "✓ pi's secrets are encrypted for this key.")
	// Another machine answers there now.
	answer = other
	c.Tap("Fetch host key")
	c.Has("Not the key approved for pi")
	c.Tap("Use it for secrets")
	c.Has("It replaces the key")
	c.Tap("[ Cancel ]")
	answer = ""
	c.Tap("Fetch host key")
	c.Has("✖ cannot reach nas.lan:22")
	c.Lacks("SHA256:of-")

	// The hardware configuration came: the command does not write it again.
	write(t, c, "hosts/pi/hardware-configuration.nix", "{ real = true; }\n")
	c.Do(func(a *app.App) { a.Refresh() })
	c.Wait("with the hardware configuration in the repository")
	c.Lacks("--generate-hardware-config")
}

func TestInstallCardUnread(t *testing.T) {
	broken := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error": "the disk is on fire"}`)
	}
	c := behind(t, map[string]http.HandlerFunc{"GET /api/file": broken, "GET /api/secrets": broken})
	c.Do(func(a *app.App) {
		a.Views["health"] = func(a *app.App) app.View { return machines.InstallCard(a, "nas") }
		a.Open("health")
	})
	c.Has("erases the disk it names, partitions", "Cannot read disk-config.nix: the disk is on fire", "Cannot read hardware-configuration.nix", "Cannot load the secrets", "this command is not known")
	c.Lacks("which decrypts its secrets")
	c.Tap("192.168.1.50")
	c.Type("10.0.0.7")
	c.Has("┆ Copy ┆ hardware-configuration.nix could not be read")
}
