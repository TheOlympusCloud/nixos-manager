package machine_test

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestNetwork(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	ports := []string{"networking", "firewall", "allowedTCPPorts"}
	c.Go("machines/homeserver/network")
	c.Has("On: only the ports below accept connections.", "UDP   41641", "/srv/media", "Changing the list sets it here, whole")
	c.Lacks("Reset")

	c.Tap("Port, e.g. 8080")
	for text, problem := range map[string]string{"443": "443 is already open.", "70000": "A port is a whole number from 1 to 65535.", "http": "A port is a whole number"} {
		c.Press("ctrl+u")
		c.Type(text)
		c.Has(problem)
		c.Press("enter")
		is(c, "", ports...)
	}
	c.Press("ctrl+u")
	c.Type("25565")
	c.Press("enter")
	is(c, "[22,80,443,3000,8096,25565]", ports...)
	c.Has("25565 ×", "Port, e.g. 8080")
	c.Lacks("Changing the list sets it here, whole")

	c.Tap("80 ×")
	is(c, "[22,443,3000,8096,25565]", ports...)
	c.Tap("Reset")
	is(c, "", ports...)

	c.Go("machines/pi/network")
	c.Has("pi is Code only: open ports in")
	c.Lacks("22 ×", "Open port ")
}

func TestNetworkUnread(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	mend := broken(c)
	c.Go("machines/homeserver/network")
	c.Lacks("Port, e.g. 8080", "22 ×")
	mend()
	c.Tap("Try again")
	c.Has("22 ×")
}
