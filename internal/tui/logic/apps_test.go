package logic

import (
	"strings"
	"testing"
)

func TestConfigTree(t *testing.T) {
	tree := ConfigTree(map[string]any{"theme": "dark", "Servers[ID=a]": map[string]any{"Hostname": "h"}},
		map[string]any{"Servers[ID=a]": map[string]any{"Password": "music"}, "token": "tok"}, nil)
	eq(t, tree, []ConfigNode{
		{Key: "Servers[ID=a]", Path: []string{"Servers[ID=a]"}, Children: []ConfigNode{
			{Key: "Hostname", Path: []string{"Servers[ID=a]", "Hostname"}, Value: "h"},
			{Key: "Password", Path: []string{"Servers[ID=a]", "Password"}, Secret: "music"},
		}},
		{Key: "theme", Path: []string{"theme"}, Value: "dark"},
		{Key: "token", Path: []string{"token"}, Secret: "tok"},
	})
	eq(t, CountKeys(tree), 4)
}

func TestConfigTreeList(t *testing.T) {
	l := []any{num("1"), num("2")}
	eq(t, ConfigTree(map[string]any{"l": l}, nil, nil), []ConfigNode{{Key: "l", Path: []string{"l"}, Value: l}})
}

func TestParseKey(t *testing.T) {
	for _, c := range []struct {
		text, format string
		want         []string
	}{
		{"Servers[ID=a.b].Hostname", "toml", []string{"Servers[ID=a.b]", "Hostname"}},
		{`"editor.fontSize"`, "json", []string{"editor.fontSize"}},
		{"plugins.Foo.enabled", "json", []string{"plugins", "Foo", "enabled"}},
		{"General.a.b", "ini", []string{"General", "a.b"}},
		{"leak.until", "properties", []string{"leak.until"}},
	} {
		parts, problem := ParseKey(c.text, c.format)
		eq(t, problem, "")
		eq(t, parts, c.want)
	}
}

func TestParseKeyProblems(t *testing.T) {
	for _, c := range [][3]string{
		{"size", "ini", "An INI key is section.key."},
		{"", "json", "Enter a key."},
		{"a..b", "json", "empty part"},
		{"a[b", "json", "open quote or bracket"},
		{"servers[id]", "json", "Name[Field=Value]"},
	} {
		if _, problem := ParseKey(c[0], c[1]); !strings.Contains(problem, c[2]) {
			t.Errorf("%q: %q", c[0], problem)
		}
	}
}

func TestKeyTextRoundTrip(t *testing.T) {
	for _, c := range [][2]string{{`a."b.c".d`, "json"}, {"Servers[ID=a.b].Host", "toml"}, {"General.a.b", "ini"}, {"x.y", "properties"}} {
		p, problem := ParseKey(c[0], c[1])
		eq(t, problem, "")
		again, _ := ParseKey(KeyText(p, c[1]), c[1])
		eq(t, again, p)
	}
}

func TestKindOf(t *testing.T) {
	eq(t, []string{KindOf(true), KindOf(num("3")), KindOf([]any{num("1")}), KindOf("x")}, []string{"boolean", "number", "list", "text"})
}

func TestParseAppValue(t *testing.T) {
	v, problem := ParseAppValue("number", "4.5")
	eq(t, []any{v, problem}, []any{num("4.5"), ""})
	_, problem = ParseAppValue("number", "x")
	eq(t, problem, "Enter a number.")
	v, _ = ParseAppValue("list", `["a", 1]`)
	eq(t, v, []any{"a", num("1")})
	_, problem = ParseAppValue("list", "{}")
	eq(t, problem != "", true)
	v, _ = ParseAppValue("boolean", "true")
	eq(t, v, true)
}

func TestConfigPathProblem(t *testing.T) {
	eq(t, ConfigPathProblem(".config/a.json", nil), "")
	eq(t, strings.Contains(ConfigPathProblem("/etc/x", nil), "inside the home"), true)
	eq(t, strings.Contains(ConfigPathProblem("a/../b", nil), ".."), true)
	eq(t, strings.Contains(ConfigPathProblem("a.json", []string{"a.json"}), "already"), true)
}

func TestParseAttributes(t *testing.T) {
	a, problem := ParseAttributes("service=supersonic\n username = a1 ")
	eq(t, problem, "")
	eq(t, a, map[string]string{"service": "supersonic", "username": "a1"})
	_, problem = ParseAttributes("nope")
	eq(t, strings.Contains(problem, "key=value"), true)
	_, problem = ParseAttributes("")
	eq(t, strings.Contains(problem, "attributes"), true)
	eq(t, AttributesText(map[string]string{"a": "1", "b": "2"}), "a=1\nb=2")
}

func TestAppsIn(t *testing.T) {
	names := func(apps []KnownApp) (out []string) {
		for _, a := range apps {
			out = append(out, a.Name)
		}
		return
	}
	eq(t, names(AppsIn([]string{"supersonic-wayland", "git"}, nil)), []string{"Supersonic"})
	eq(t, names(AppsIn(nil, []string{".claude/settings.json"})), []string{"Claude Code"})
}
