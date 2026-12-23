package logic

import (
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

const amf = "hosts/a/managed.json"

func hostValue(over func(*core.HostValue)) *core.HostValue {
	v := &core.HostValue{Host: "a", Exists: true, Value: num("1"), Files: []string{}, Type: "integer"}
	if over != nil {
		over(v)
	}
	return v
}

func TestSourceOf(t *testing.T) {
	eq(t, SourceOf([]string{amf}, ptr(amf)), Source{Kind: "here"})
	eq(t, SourceOf([]string{"modules/managed.nix"}, ptr(amf)), Source{Kind: "here"})
	code := []string{"modules/common.nix", "hosts/a/default.nix"}
	eq(t, SourceOf(code, ptr(amf)), Source{Kind: "code", File: "modules/common.nix", Files: code})
	eq(t, SourceOf([]string{"nixos"}, ptr(amf)), Source{Kind: "default"})
	eq(t, SourceOf(nil, nil), Source{Kind: "default"})
	// A Code only machine never has values set here.
	eq(t, SourceOf([]string{"modules/managed.nix"}, nil).Kind, "code")
	eq(t, SourceLabel(SourceOf([]string{"hosts/a/default.nix"}, ptr(amf))), "In code · hosts/a/default.nix")
}

func TestEffectivePrefersManaged(t *testing.T) {
	hv := hostValue(func(v *core.HostValue) { v.Files = []string{"x.nix"} })
	eq(t, Effective(hv, ptr[any](num("2")), ptr(amf), true), &EffectiveValue{State: "value", Value: num("2"), Source: Source{Kind: "here"}})
	eq(t, Effective(nil, ptr[any]("z"), ptr(amf), true).Value, "z")
}

func TestEffectivePending(t *testing.T) {
	hv := hostValue(func(v *core.HostValue) { v.Files = []string{amf} })
	eq(t, Effective(hv, nil, ptr(amf), true).Pending, true)
	eq(t, Effective(hv, nil, ptr(amf), false).Pending, false)
}

func TestEffectiveUnknown(t *testing.T) {
	eq(t, Effective(nil, nil, ptr(amf), true), (*EffectiveValue)(nil))
	eq(t, Effective(hostValue(func(v *core.HostValue) { v.Exists = false }), nil, ptr(amf), true), &EffectiveValue{State: "missing"})
	eq(t, Effective(hostValue(func(v *core.HostValue) { v.Error = "boom" }), nil, ptr(amf), true), &EffectiveValue{State: "error", Error: "boom"})
}

func TestShowValue(t *testing.T) {
	eq(t, ShowValue("Europe/Madrid"), `"Europe/Madrid"`)
	eq(t, ShowValue([]any{num("22"), num("80")}), "[ 22 80 ]")
	eq(t, ShowValue([]any{}), "[ ]")
	eq(t, ShowValue(map[string]any{"a": true, "b.c": "x"}), `{ a = true; "b.c" = "x"; }`)
	eq(t, ShowValue(nil), "null")
	eq(t, ShowValue(Undefined), "—")
	eq(t, ShowValue("«firefox-140»"), "«firefox-140»")
}

func TestCopyable(t *testing.T) {
	eq(t, Copyable([]any{num("1"), "a", map[string]any{"b": true}}), true)
	eq(t, Copyable(nil), false)
	eq(t, Copyable([]any{"«derivation»"}), false)
	eq(t, Copyable(map[string]any{"f": "«function»"}), false)
}

var someSettings = map[string]any{
	"services": map[string]any{
		"openssh":        map[string]any{"enable": true, "settings": map[string]any{"PermitRootLogin": "no"}},
		"desktopManager": map[string]any{"plasma6": map[string]any{"enable": false}},
	},
	"networking": map[string]any{"firewall": map[string]any{"allowedTCPPorts": []any{num("80")}}},
	"users":      map[string]any{"users": map[string]any{"a.b": map[string]any{"isNormalUser": true}}},
	"empty":      map[string]any{},
}

func TestManagedOptions(t *testing.T) {
	var names []string
	for _, o := range ManagedOptions(someSettings) {
		names = append(names, o.Name)
	}
	eq(t, names, []string{
		"empty",
		"networking.firewall.allowedTCPPorts",
		"services.desktopManager.plasma6.enable",
		"services.openssh.enable",
		"services.openssh.settings.PermitRootLogin",
		`users.users."a.b".isNormalUser`,
	})
	eq(t, len(ManagedOptions(nil)), 0)
}

func TestManagedFeatures(t *testing.T) {
	eq(t, ManagedFeatures(someSettings), []ManagedFeature{{"services", "desktopManager.plasma6", false}, {"services", "openssh", true}})
}

var flake = strings.Join([]string{"{", "  outputs = { nixpkgs, ... }: {", "    nixosConfigurations.pi = nixpkgs.lib.nixosSystem {", "      modules = [", "        ./hosts/pi", "        ./modules/common.nix", "      ];", "    };", "    # ./hosts/pie is a comment", "  };", "}"}, "\n")

func TestEditingPreview(t *testing.T) {
	eq(t, EditingPreview(flake, "pi"), &FlakeEdit{
		Before: []string{"  outputs = { nixpkgs, ... }: {", "    nixosConfigurations.pi = nixpkgs.lib.nixosSystem {", "      modules = [", "        ./hosts/pi"},
		Line:   "        (import ./modules/managed.nix ./hosts/pi/managed.json)",
		After:  []string{"        ./modules/common.nix", "      ];"},
		At:     6,
	})
}

func TestEditingPreviewNoMatch(t *testing.T) {
	eq(t, EditingPreview(flake, "pie"), (*FlakeEdit)(nil))
	eq(t, EditingPreview("modules = [ ./hosts/pi/default.nix ];", "pi").At, 2)
	eq(t, EditingPreview("mkHost = name: ./hosts/${name};", "pi"), (*FlakeEdit)(nil))
}
