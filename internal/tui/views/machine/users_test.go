package machine_test

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

const (
	pabloKey  = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFakeExampleKeyForTheFixtureFleetOnly pablo@workstation"
	laptopKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl pablo@laptop"
)

func user(name string, rest ...string) []string {
	return append([]string{"users", "users", name}, rest...)
}

func TestNewUser(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/homeserver/users")
	c.Tap("Add user")
	c.Has("New user on homeserver", "wheel makes the user an administrator (sudo).", "logins over SSH are off on this machine.")
	c.Type("pablo")
	c.Has("pablo already exists on this machine.")
	c.Press("enter", "ctrl+u")
	c.Type("alice")
	c.Press("tab")
	c.Type("Alice Example")
	c.Tap("[x] wheel")
	c.Has("Not in wheel: no sudo.")
	c.Tap("[ ] docker")
	c.Tap("ssh-ed25519 AAAA… alice@laptop")
	c.Type("ssh-ed25519 nonsense")
	c.TapNth("Add user", 1)
	is(c, "", user("alice")...)
	c.Tap("ssh-ed25519 nonsense")
	c.Press("ctrl+u")
	c.Type(laptopKey)
	c.Has("1 key")
	c.TapNth("Add user", 1)
	is(c, `{"description":"Alice Example","extraGroups":["docker"],"isNormalUser":true,"openssh":{"authorizedKeys":{"keys":["`+laptopKey+`"]}}}`, user("alice")...)
	c.Has("Pending evaluation", "Alice Example", "Remove user")

	c.Tap("Remove user")
	c.Has("Remove alice from homeserver?", "The account goes with the next deploy;")
	c.Tap("Cancel")
	c.Has("Alice Example")
	c.Tap("Remove user")
	c.Press("shift+tab", "enter") // from Cancel to the other button
	is(c, "", user("alice")...)
	c.Lacks("Alice Example")

	c.Tap("Add user")
	c.Press("esc")
	c.Lacks("New user on homeserver")
}

func TestGroups(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	groups := user("pablo", "extraGroups")
	c.Do(func(a *app.App) { a.SetOption("homeserver", groups, []string{"wheel"}, "Set") })
	c.Go("machines/homeserver/users")
	c.Tap("+ Group")
	c.Has("Add a group to pablo", "networkmanager  change network settings")
	c.Type("wheel")
	c.Has("pablo is already in wheel.")
	c.Press("enter", "ctrl+u")
	c.Type("not a group")
	c.Has("Lowercase letters")
	c.Press("enter")
	is(c, `["wheel"]`, groups...)
	c.Press("ctrl+u")
	c.Type("vid")
	c.Tap("video  cameras")
	c.Press("enter")
	is(c, `["wheel","video"]`, groups...)
	c.Tap("video ×")
	is(c, `["wheel"]`, groups...)

	c.Tap("wheel ×")
	c.Has("Remove pablo from wheel?", "pablo is the only administrator on homeserver.")
	c.Tap("Cancel")
	is(c, `["wheel"]`, groups...)
	c.Tap("wheel ×")
	c.Tap("Remove from wheel")
	is(c, `[]`, groups...)
}

func TestKeys(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	keys := user("pablo", "openssh", "authorizedKeys", "keys")
	c.Go("machines/homeserver/users")
	c.Has("ed25519 pablo@workstation", "λ In code · modules/common.nix")
	c.Lacks("+ Group") // the fixture's evaluation does not say its groups

	c.Tap("+ Add key")
	c.Has("Public key for pablo")
	c.Type("ssh-ed25519 short")
	c.Has("The key data is not valid")
	c.Tap("┆ Add key ┆")
	is(c, "", keys...)
	c.Press("esc")
	c.Lacks("Public key for pablo")
	c.Tap("+ Add key")
	c.Type(laptopKey)
	c.Press("tab", "enter")
	is(c, `["`+pabloKey+`","`+laptopKey+`"]`, keys...)
	c.Tap("+ Add key")
	c.Type(laptopKey)
	c.Has("This key is already there.")
	c.Press("esc")

	c.TapNth(" ×", 1)
	is(c, `["`+pabloKey+`"]`, keys...)
	c.Tap(" ×")
	c.Has("Remove pablo's only key?")
	c.Tap("Cancel")
	is(c, `["`+pabloKey+`"]`, keys...)
	c.Tap(" ×")
	c.Tap("Remove the key")
	is(c, `[]`, keys...)
	c.Has("No key, and password logins are off: this user cannot log in over SSH.")
}

func TestUsersReadOnly(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/pi/users")
	c.Has("Users of pi, as evaluated.", "No home-manager configuration.")
	c.Lacks("Add user", "+ Group", "+ Add key", "×")

	mend := broken(c)
	c.Go("machines/workstation/users")
	c.Has("Could not read the keys (", "home-manager: 5 programs, 7 packages")
	c.Lacks("+ Add key")
	mend()
	c.Tap("Try again")
	c.Has("+ Add key")
}
