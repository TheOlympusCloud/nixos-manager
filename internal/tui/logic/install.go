package logic

import (
	"regexp"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
)

// Installing a machine that has a disk layout: nixos-anywhere, run by a person from a clone of the repository.

var hostAddress = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

// AddressProblem says what is wrong with the machine's address ("" when fine). It goes into a shell command, so only a
// host name or IPv4 address passes: nixos-anywhere also gives it to nix copy as ssh://root@<address>, where an IPv6
// address needs brackets that ssh itself does not take.
func AddressProblem(address string) string {
	switch {
	case address == "":
		return ""
	case strings.Contains(address, ":"):
		return "An IPv6 address does not work in the command: use the machine’s host name."
	case !hostAddress.MatchString(address):
		return "A host name or IPv4 address, such as 192.168.1.50 or nas.lan (SSH on port 22)."
	}
	return ""
}

// AnywhereCommand installs name on the machine at address (validated, or <address>): it pulls, runs nixos-anywhere
// with the host key the installer has, and with generateHardware writes hardware-configuration.nix, then commits and
// pushes it so comin deploys the same system.
func AnywhereCommand(name, address string, generateHardware bool) string {
	target := "<address>"
	if address != "" && AddressProblem(address) == "" {
		target = address
	}
	hw := "hosts/" + name + "/hardware-configuration.nix"
	cmd := "git pull --ff-only && nix run github:nix-community/nixos-anywhere -- --flake .#" + name + " --target-host root@" + target + " --copy-host-keys"
	if generateHardware {
		cmd += " --generate-hardware-config nixos-generate-config ./" + hw + " && git commit -m \"" + name + ": hardware configuration from nixos-anywhere\" -- " + hw + " && git push"
	}
	return cmd
}

var diskDeviceLine = regexp.MustCompile(`(?m)^\s*device\s*=\s*"(/dev/[^"]+)";`)

// DiskOf is the disk a disk-config.nix installs on ("" when it does not say plainly).
func DiskOf(diskConfig string) string {
	if m := diskDeviceLine.FindStringSubmatch(diskConfig); m != nil {
		return m[1]
	}
	return ""
}

// IsPlaceholder says whether hardware-configuration.nix is still the placeholder the wizard wrote.
func IsPlaceholder(hardware string) bool { return strings.HasPrefix(hardware, "# Placeholder") }

// InstallState is what the install card shows. Generate is nil while the hardware configuration is unknown:
// --generate-hardware-config would overwrite a real one.
type InstallState struct {
	Disk     string
	Generate *bool
	Secrets  *core.SecretsStatus
	Errors   []string
}

// InstallReads makes the card from its reads of disk-config.nix, hardware-configuration.nix and the secrets, each
// with its error. Only a 404 means a file is absent; any other failure is an error to show.
func InstallReads(disk string, diskErr error, hardware string, hardwareErr error, secrets *core.SecretsStatus, secretsErr error) InstallState {
	s := InstallState{Errors: []string{}}
	if diskErr == nil {
		s.Disk = DiskOf(disk)
	} else if !api.Is(diskErr, 404) {
		s.Errors = append(s.Errors, "Cannot read disk-config.nix: "+diskErr.Error())
	}
	switch {
	case hardwareErr == nil:
		generate := IsPlaceholder(hardware)
		s.Generate = &generate
	case api.Is(hardwareErr, 404):
		generate := true
		s.Generate = &generate
	default:
		s.Errors = append(s.Errors, "Cannot read hardware-configuration.nix: "+hardwareErr.Error())
	}
	if secretsErr != nil {
		s.Errors = append(s.Errors, "Cannot load the secrets: "+secretsErr.Error())
	} else {
		s.Secrets = secrets
	}
	return s
}
