package settings_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/fakesops"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

// approved is the key a machine gets its secrets with, "" when it has none.
func approved(c *tuitest.Console, host string) string {
	c.T.Helper()
	st, err := c.Svc.Secrets.Status(context.Background())
	if err != nil {
		c.T.Fatal(err)
	}
	for _, m := range st.Machines {
		if m.Name == host {
			return m.Key
		}
	}
	return ""
}

// value is a secret as its machines get it, "" when there is none.
func value(c *tuitest.Console, host, name string) string {
	v, _ := c.Svc.Secrets.Reveal(context.Background(), host, name)
	return v
}

func setKey(c *tuitest.Console, host string) {
	c.T.Helper()
	pub, _ := fakesops.HostKey(c.T)
	if _, err := c.Svc.Secrets.SetMachineKey(context.Background(), host, pub); err != nil {
		c.T.Fatal(err)
	}
}

func setSecret(c *tuitest.Console, host, name, value string) {
	c.T.Helper()
	if err := c.Svc.Secrets.Set(context.Background(), host, name, value); err != nil {
		c.T.Fatal(err)
	}
}

func TestMachineKeys(t *testing.T) {
	c := open(t, "secrets")
	c.Has("This server's key  age1", "oldbox       ▲ No key: gets no secrets", "No secrets yet.", "┆ Store every machine’s token ┆", "comin-token for every machine with a key", "(not set)")
	first, _ := fakesops.HostKey(t)
	second, _ := fakesops.HostKey(t)

	tapAfter(c, "homeserver ", "Add key")
	c.Has("SSH host key of homeserver", "┆ Save key ┆")
	c.Type("not a key")
	c.Tap("Save key")
	c.Has("SSH host key of homeserver", "no SSH ed25519 host key in it")
	eq(t, approved(c, "homeserver"), "")
	c.Press("ctrl+u")
	c.Tap("Cancel")
	c.Lacks("SSH host key of homeserver", "no SSH ed25519 host key in it")

	tapAfter(c, "homeserver ", "Add key")
	c.Type(first)
	c.Tap("Save key")
	eq(t, approved(c, "homeserver"), first)
	c.Has("homeserver   SHA256:", "Stored for: none yet.")
	c.Lacks("SSH host key of homeserver")
	if c.App.Status == nil || !strings.Contains(c.File("secrets/hosts/homeserver.pub"), first) {
		t.Fatal("the key is not in the working copy")
	}
	tapAfter(c, "homeserver ", "Change")
	c.Type(second)
	c.Tap("Save key")
	eq(t, approved(c, "homeserver"), second)

	setSecret(c, "homeserver", "wifi", "x")
	c.Go("fleet")
	c.Go("settings/secrets") // reads them again
	c.Has("homeserver only  secrets/hosts/homeserver.json")
	tapAfter(c, "homeserver ", "Remove")
	c.Has("Remove homeserver's key", "and its 1 own secret is")
	c.Press("enter")
	eq(t, approved(c, "homeserver"), second)
	tapAfter(c, "homeserver ", "Remove")
	c.Tap("[! Remove ]")
	eq(t, approved(c, "homeserver"), "")
	eq(t, c.File("secrets/hosts/homeserver.json"), "")
	c.Has("homeserver   ▲ No key")
}

// Keys that came with a pull get nothing until someone approves them.
func TestProposedKeys(t *testing.T) {
	c := open(t, "")
	setKey(c, "homeserver")
	setSecret(c, "", "wifi", "x")
	was := approved(c, "homeserver")
	other, _ := fakesops.HostKey(t)
	for path, text := range map[string]string{"secrets/hosts/pi.pub": other + "\n", "secrets/hosts/oldbox.pub": "nonsense\n", "secrets/hosts/homeserver.pub": other + "\n"} {
		_, hash, _ := c.Svc.Read(path)
		if _, err := c.Svc.Write(path, text, hash); err != nil {
			t.Fatal(err)
		}
	}
	c.Go("settings/secrets")
	c.Has("Keys waiting for approval", "differs from its approved key", "Some secrets are not encrypted for exactly")
	tapAfter(c, "Re-encrypt writes back", "[ Approve ]")
	c.Has("Approve homeserver's key", "It replaces the")
	c.Tap("[ Cancel ]")
	eq(t, approved(c, "homeserver"), was)
	c.Tap("[ Re-encrypt ]")
	c.Wait("[ Approve ]") // it waits for an evaluation
	c.Lacks("Some secrets are not encrypted", "differs from")
	eq(t, strings.Contains(c.File("secrets/hosts/homeserver.pub"), was), true)

	c.Tap("[ Approve ]")
	c.Has("Approve pi's key", "this key can read every secret pi gets.")
	c.Press("enter")
	eq(t, approved(c, "pi"), other)
}

func TestSecrets(t *testing.T) {
	c := open(t, "")
	setKey(c, "homeserver")
	if _, err := c.Svc.Write("modules/fleet/media/managed.json", "{\n  \"options\": {}\n}\n", ""); err != nil {
		t.Fatal(err)
	}
	c.Go("settings/secrets")

	// The name first, then its value.
	c.Tap("wifi-password")
	c.Type("wi fi")
	c.Lacks("On the machine: /run/secrets/")
	c.Press("ctrl+u")
	c.Type("wifi")
	c.Has("On the machine: /run/secrets/wifi", "┆ Save secret ┆")
	c.Press("enter")
	c.Type("one\ntwo")
	c.Tap("Save secret")
	eq(t, value(c, "", "wifi"), "one\ntwo")
	c.Has("Every machine with a key  secrets/common.json")
	c.Lacks("│ two")
	if strings.Contains(c.File("secrets/common.json"), "two") {
		t.Fatal("the value is in the repository")
	}

	c.Tap("Show")
	c.Has("│ one", "│ two")
	c.Tap("Copy")
	eq(t, c.Copied, "one\ntwo")
	c.Tap("Hide")
	c.Lacks("│ two")
	c.Tap("Show")
	c.Go("settings/tokens")
	c.Go("settings/secrets") // a value does not wait behind another page
	c.Lacks("│ two")

	tapAfter(c, "secrets/common.json", "Change")
	c.Type("three")
	c.Tap("Save secret")
	eq(t, value(c, "", "wifi"), "three")

	save := func(name, text string) {
		t.Helper()
		c.Tap("wifi-password")
		c.Type(name)
		c.Press("enter")
		c.Type(text)
		c.Tap("Save secret")
	}
	c.Tap("Every machine with a key ▾")
	c.Tap("homeserver only")
	save("disk", "four")
	eq(t, value(c, "homeserver", "disk"), "four")
	c.Tap("homeserver only ▾")
	c.Tap("Machines with module media")
	save("api-key", "five")
	c.Wait("Machines with module media  secrets") // it waits for an evaluation
	eq(t, value(c, "module:media", "api-key"), "five")
	c.Has("Machines with module media  secrets/modules/media.json  No machine opens it yet")

	tapAfter(c, "secrets/common.json", "Delete")
	c.Has("Delete wifi from secrets/common.json?")
	c.Press("enter")
	eq(t, value(c, "", "wifi"), "three")
	tapAfter(c, "secrets/common.json", "Delete")
	c.Tap("[! Delete ]")
	eq(t, value(c, "", "wifi"), "")
	c.Lacks("secrets/common.json")
}

func TestSecretsSetup(t *testing.T) {
	c := open(t, "")
	setKey(c, "homeserver")
	c.Go("settings/secrets")
	c.Tap("Forgejo access token ")
	c.Type("pull-me")
	c.Lacks("pull-me")
	c.Press("enter")
	eq(t, value(c, "", "comin-token"), "pull-me")
	c.Has("saved: paste a new token to replace it", "(saved)")
	c.Tap("Store every machine’s token")
	c.Has("Stored for: homeserver.")
	if value(c, "homeserver", "nixos-manager-report") == "" {
		t.Fatal("no token was stored")
	}
}

// What the server cannot do, next to what was asked for.
func TestSecretsRefused(t *testing.T) {
	c := open(t, "")
	setKey(c, "homeserver")
	setSecret(c, "", "wifi", "x")
	c.Go("settings/secrets")
	sops := c.Svc.Secrets.Sops
	remove(t, c.Svc.Secrets.KeyFile)
	c.Tap("Show")
	c.Has("this server's key cannot open secrets/common.json")
	c.Lacks("Hide")
	remove(t, filepath.Join(filepath.Dir(sops), "sops"))
	c.Go("fleet")
	c.Go("settings/secrets")
	c.Has("Not found on the server:", "sops, age and ssh-to-age")
	c.Lacks("MACHINE KEYS")
}
