package machine_test

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestEssentials(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/homeserver/essentials")
	c.Has("Europe/Madrid ✎", "14 days ✎", "λ In code · modules/common.nix", "✎ Set here Reset")

	c.Tap("Reset") // fail2ban
	is(c, "", "services", "fail2ban")

	c.Tap("Europe/Madrid ✎")
	c.Has("Time zone on homeserver")
	c.Press("ctrl+u")
	c.Type("Mars")
	c.Has("Pick a zone from the list")
	c.Press("enter")
	is(c, "", "time", "timeZone")
	c.Press("ctrl+u")
	c.Type("lisb")
	c.Tap("Europe/Lisbon")
	c.Press("enter") // on Save
	is(c, `"Europe/Lisbon"`, "time", "timeZone")
	c.Has("Europe/Lisbon ✎")
	c.Tap("Europe/Lisbon ✎")
	c.Press("esc")
	c.Lacks("Time zone on homeserver ")

	c.Tap("14 days ✎")
	c.Press("ctrl+u")
	c.Type("0")
	c.Has("Whole days, from 1 to 3650.")
	c.Press("ctrl+u")
	c.Type("30")
	c.Press("enter")
	is(c, `"--delete-older-than 30d"`, "nix", "gc", "options")
	c.Has("30 days ✎")

	c.Tap("no ▾") // Root login
	c.Has("prohibit-password")
	c.Press("esc")
	is(c, "", "services", "openssh")
	c.Tap("no ▾")
	c.Tap("  yes")
	is(c, `"yes"`, "services", "openssh", "settings", "PermitRootLogin")
	c.Has("▲  yes ▾")

	c.Go("machines/homeserver/essentials")
	c.Tap("○──") // zram asks nothing
	is(c, "true", "zramSwap", "enable")
}

func TestEssentialsAsk(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/homeserver/essentials")
	for _, x := range []struct {
		nth         int
		title, ok   string
		path        []string
		before, now string
	}{
		{2, "Turn off the firewall on homeserver?", "Turn off the firewall", []string{"networking", "firewall", "enable"}, "", "false"},
		{2, "Turn off SSH on homeserver?", "Turn off SSH", []string{"services", "openssh", "enable"}, "", "false"},
	} {
		c.TapNth("──●", x.nth)
		c.Has(x.title)
		c.Tap("Cancel")
		c.Lacks(x.title)
		is(c, x.before, x.path...)
		c.TapNth("──●", x.nth)
		c.Tap("[! " + x.ok)
		is(c, x.now, x.path...)
	}
	c.Has("▲ Off ○──", "Applies only when ssh server is on.")
}

func TestEssentialsPasswords(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Do(func(a *app.App) {
		a.SetOption("homeserver", []string{"users", "users", "pablo", "openssh", "authorizedKeys", "keys"}, []string{}, "")
		a.SetOption("homeserver", []string{"services", "openssh", "settings", "PasswordAuthentication"}, true, "")
	})
	c.Go("machines/homeserver/essentials")
	c.TapNth("──●", 4)
	c.Has("Nobody has an SSH key")
	c.Tap("Cancel")
	is(c, "true", "services", "openssh", "settings", "PasswordAuthentication")
	c.TapNth("──●", 4)
	c.Tap("Turn off anyway")
	is(c, "false", "services", "openssh", "settings", "PasswordAuthentication")
}

func TestEssentialsReadOnly(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("machines/pi/essentials")
	c.Has("pi is Code only: these are its current settings.", "Europe/Madrid", "▲ yes")
	c.Lacks("──●", "✎", "▾ Reset")

	mend := broken(c)
	c.Go("machines/workstation/essentials")
	c.Has("Could not read the settings of workstation")
	mend()
	c.Tap("Try again")
	c.Lacks("Could not read the settings of workstation")
	c.Has("Europe/Madrid ✎")
}
