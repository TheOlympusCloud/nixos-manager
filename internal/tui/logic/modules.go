package logic

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

const (
	// Module and a name stand for a fleet module where a machine name goes, as Shared and Home do: module:media.
	Module       = core.ModulePrefix
	ModuleFolder = "modules/fleet"
)

var ModuleTypes = []string{"bool", "int", "port", "str", "listOf str", "anything"}

var moduleNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)

func ModuleNameOk(name string) bool { return moduleNamePattern.MatchString(name) }

// OptionNameOk refuses enable, the module's own switch.
func OptionNameOk(name string) bool { return ModuleNameOk(name) && name != "enable" }

func ModuleFile(name string) string    { return ModuleFolder + "/" + name + "/managed.json" }
func ModuleNixFile(name string) string { return ModuleFolder + "/" + name + "/custom.nix" }

// ModulePath is fleet.modules.<name>[.<rest>] as an option path.
func ModulePath(name string, rest ...string) []string {
	return append([]string{"fleet", "modules", name}, rest...)
}

// OptionRef stands, in a module's settings, for that option's value on each machine.
func OptionRef(option string) string { return "@option:" + option + "@" }

// UsesModules says whether its managed.nix applies fleet modules (version 7).
func UsesModules(host core.Host) bool { return managedAtLeast(host, 7) }

func ModuleNixTemplate(name string) string {
	return `# The NixOS settings of the fleet module ` + name + ` that its managed.json cannot hold.
# It is loaded on every machine with managed.nix: keep what it sets under mkIf enable.
{ config, lib, pkgs, ... }:
let
  cfg = config.fleet.modules.` + name + `;
in
{
  config = lib.mkIf cfg.enable {
  };
}
`
}

// ModuleOrigin is where a module's switch or option on a machine is set: Kind "here" (its managed.json),
// "shared" (every machine's), "code" (hand-written Nix, File) or "default" (nowhere).
type ModuleOrigin struct{ Kind, File string }

// ModuleSource reads it from the files the model reports; at its default, the module's own managed.json declares the value.
func ModuleSource(files []string, name string, managedFile *string) ModuleOrigin {
	if managedFile != nil && *managedFile != "" && slices.Contains(files, *managedFile) {
		return ModuleOrigin{Kind: "here"}
	}
	if slices.Contains(files, SharedFile) {
		return ModuleOrigin{Kind: "shared"}
	}
	for _, f := range files {
		if f != "nixos" && f != ModuleFile(name) {
			return ModuleOrigin{"code", f}
		}
	}
	return ModuleOrigin{Kind: "default"}
}

// ModuleOn says whether the module is on: a value set in the machine's managed.json wins (it applies at
// priority 90) and shows at once; one turned on only there and since reset is off.
func ModuleOn(hm *core.HostModule, setHere any, name string, managedFile *string) bool {
	if on, ok := setHere.(bool); ok {
		return on
	}
	return hm != nil && hm.Enable && ModuleSource(hm.Files, name, managedFile).Kind != "here"
}

// OffValue is what turning it off sets: false over every machine's or hand-written Nix, else nil (reset what is set here).
func OffValue(hm *core.HostModule, name string, managedFile *string) any {
	if hm != nil && hm.Enable {
		if k := ModuleSource(hm.Files, name, managedFile).Kind; k == "shared" || k == "code" {
			return false
		}
	}
	return nil
}

// ValueText is a value as a form shows it for its type; null only as anything's.
func ValueText(typ string, v any) string {
	if v == Undefined || v == nil && typ != "anything" {
		return ""
	}
	if s, ok := v.(string); ok && typ == "str" {
		return s
	}
	if items, ok := v.([]any); ok && typ == "listOf str" {
		lines := make([]string, len(items))
		for i, x := range items {
			if s, ok := x.(string); ok {
				lines[i] = s
			} else {
				lines[i] = JSON(x)
			}
		}
		return strings.Join(lines, "\n")
	}
	return JSON(v)
}

var wholeNumber = regexp.MustCompile(`^-?\d+$`)

// ParseValue is a form's text as a value of the type: a list of text is one item per line, anything is JSON.
func ParseValue(typ, text string) (value any, problem string) {
	t := strings.TrimSpace(text)
	switch typ {
	case "bool":
		if t == "true" || t == "false" {
			return t == "true", ""
		}
		return nil, "true or false"
	case "int", "port":
		if !wholeNumber.MatchString(t) {
			return nil, "a whole number"
		}
		n := jsNumber(t)
		if p, err := strconv.ParseInt(t, 10, 64); typ == "port" && (err != nil || p < 0 || p > 65535) {
			return nil, "a port, from 0 to 65535"
		}
		return n, ""
	case "str":
		return text, ""
	case "listOf str":
		items := []any{}
		for _, x := range strings.Split(text, "\n") {
			if x = strings.TrimSpace(x); x != "" {
				items = append(items, x)
			}
		}
		return items, ""
	}
	if v, ok := parseJSON(t); ok {
		return v, ""
	}
	return nil, "a JSON value: true, 8080, \"text\", [ … ] or { … }"
}

// SettingValue is a setting's value from a form: JSON, or else the text itself (Europe/Madrid, @option:port@).
func SettingValue(text string) (value any, problem string) {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil, "Write a value"
	}
	if v, ok := parseJSON(t); ok {
		return v, ""
	}
	if strings.ContainsRune(`[{"`, rune(t[0])) {
		return nil, "This is not valid JSON"
	}
	return t, ""
}

// MachinesWith are the machines where the last evaluation has the module on.
func MachinesWith(hosts []core.Host, name string) []string {
	var out []string
	for _, h := range hosts {
		if slices.ContainsFunc(h.Modules, func(m core.HostModule) bool { return m.Name == name && m.Enable }) {
			out = append(out, h.Name)
		}
	}
	return out
}
