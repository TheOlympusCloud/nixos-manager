// nixos-manager-tui is the console of nixos-manager in a terminal: it does what
// the web page does, on the server it is given.
package main

import (
	"cmp"
	"flag"
	"fmt"
	"os"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui"
)

// version is set by the build (-X main.version).
var version = "dev"

const usage = `nixos-manager-tui: the console of nixos-manager in this terminal.

Usage:
  nixos-manager-tui [--still] [address]
  nixos-manager-tui version

address is where nixos-manager answers, such as http://nixos-manager.home.lan:8080.
Without it, NIXMGR_URL says it (the NixOS module sets it).

Options:
  --still   no motion: nothing on the screen moves by itself (or NIXMGR_STILL=1)

It asks for the web page's password and keeps the session, never the password,
in ~/.local/state/nixos-manager-tui, for this user only. Files open in $EDITOR.
`

func main() {
	still := flag.Bool("still", os.Getenv("NIXMGR_STILL") != "", "")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if flag.Arg(0) == "version" {
		fmt.Println(version)
		return
	}
	if err := run(cmp.Or(flag.Arg(0), os.Getenv("NIXMGR_URL")), *still); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(address string, still bool) error {
	if address == "" {
		return fmt.Errorf("say where nixos-manager answers: nixos-manager-tui http://nixos-manager.home.lan:8080, or set NIXMGR_URL")
	}
	state, err := tui.StateDir()
	if err != nil {
		return err
	}
	a, err := tui.New(address, state)
	if err != nil {
		return err
	}
	a.Version = version
	if still {
		a.Still()
	}
	return a.Run()
}
