package logic

import (
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func mod(enable bool, files ...string) *core.HostModule {
	return &core.HostModule{Name: "media", Enable: enable, Files: files}
}

func TestModuleNames(t *testing.T) {
	for _, ok := range []string{"media", "desk_top-2", "_x"} {
		eq(t, OptionNameOk(ok), true)
	}
	for _, bad := range []string{"", "1st", "-x", "a.b", "a b", "../x", strings.Repeat("x", 64)} {
		eq(t, OptionNameOk(bad), false)
	}
	eq(t, OptionNameOk("port"), true)
	eq(t, OptionNameOk("enable"), false)
}

func TestModuleSource(t *testing.T) {
	eq(t, ModuleSource([]string{mf}, "media", ptr(mf)), ModuleOrigin{Kind: "here"})
	eq(t, ModuleSource([]string{"modules/managed.json"}, "media", ptr(mf)), ModuleOrigin{Kind: "shared"})
	eq(t, ModuleSource([]string{"hosts/pc/default.nix"}, "media", ptr(mf)), ModuleOrigin{"code", "hosts/pc/default.nix"})
	// At its default, the module's own file declares the value.
	eq(t, ModuleSource([]string{"modules/fleet/media/managed.json"}, "media", ptr(mf)), ModuleOrigin{Kind: "default"})
	eq(t, ModuleSource(nil, "media", nil), ModuleOrigin{Kind: "default"})
}

func TestModuleOnSetHere(t *testing.T) {
	eq(t, ModuleOn(mod(false), true, "media", ptr(mf)), true)
	eq(t, ModuleOn(mod(true, "hosts/pc/default.nix"), false, "media", ptr(mf)), false)
}

func TestModuleOnReset(t *testing.T) {
	eq(t, ModuleOn(mod(true, mf), nil, "media", ptr(mf)), false)
	eq(t, ModuleOn(mod(true, "modules/managed.json"), nil, "media", ptr(mf)), true)
	eq(t, ModuleOn(nil, nil, "media", ptr(mf)), false)
}

func TestOffValue(t *testing.T) {
	eq(t, OffValue(mod(true, "modules/managed.json"), "media", ptr(mf)), false)
	eq(t, OffValue(mod(true, "hosts/pc/default.nix"), "media", ptr(mf)), false)
	eq(t, OffValue(mod(true, mf), "media", ptr(mf)), nil)
	eq(t, OffValue(mod(false, "modules/fleet/media/managed.json"), "media", ptr(mf)), nil)
}

func TestParseValue(t *testing.T) {
	for _, c := range []struct {
		typ, text string
		want      any
	}{
		{"bool", "true", true},
		{"port", "8096", num("8096")},
		{"int", "-3", num("-3")},
		{"str", " a b ", " a b "},
		{"listOf str", "a\n\n b \n", []any{"a", "b"}},
		{"anything", `{"a": [1]}`, map[string]any{"a": []any{num("1")}}},
	} {
		v, problem := ParseValue(c.typ, c.text)
		eq(t, problem, "")
		eq(t, v, c.want)
	}
	for _, c := range [][2]string{{"bool", "yes"}, {"port", "70000"}, {"int", "1.5"}, {"anything", "{"}} {
		if _, problem := ParseValue(c[0], c[1]); problem == "" {
			t.Errorf("%v: no problem", c)
		}
	}
}

func TestValueText(t *testing.T) {
	for typ, v := range map[string]any{"bool": false, "port": num("8096"), "str": "x y", "listOf str": []any{"a", "b"}, "anything": map[string]any{"a": num("1")}} {
		got, problem := ParseValue(typ, ValueText(typ, v))
		eq(t, problem, "")
		eq(t, got, v)
	}
	eq(t, ValueText("str", Undefined), "")
	eq(t, ValueText("str", nil), "")
	// A null default (type anything) stays null when its option is edited.
	v, problem := ParseValue("anything", ValueText("anything", nil))
	eq(t, problem, "")
	eq(t, v, nil)
}

func TestSettingValue(t *testing.T) {
	for text, want := range map[string]any{`[ "@option:port@" ]`: []any{"@option:port@"}, "@option:port@": "@option:port@", "Europe/Madrid": "Europe/Madrid", "8080": num("8080")} {
		v, problem := SettingValue(text)
		eq(t, problem, "")
		eq(t, v, want)
	}
	for _, bad := range []string{"[1,", " "} {
		if _, problem := SettingValue(bad); problem == "" {
			t.Errorf("%q: no problem", bad)
		}
	}
}

func TestUsesModulesAndMachinesWith(t *testing.T) {
	eq(t, UsesModules(versioned("a", 7)), true)
	eq(t, UsesModules(versioned("a", 6)), false)
	code := versioned("a", 7)
	code.ManagedFile = nil
	eq(t, UsesModules(code), false)
	hosts := []core.Host{
		pkgHost("a", func(h *core.Host) { h.Modules = []core.HostModule{*mod(true)} }),
		pkgHost("b", func(h *core.Host) { h.Modules = []core.HostModule{*mod(false)} }),
		pkgHost("c", nil),
	}
	eq(t, MachinesWith(hosts, "media"), []string{"a"})
}
