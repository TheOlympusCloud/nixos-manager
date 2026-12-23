package logic

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func eq(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func num(s string) json.Number { return json.Number(s) }

func TestControlFor(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	number := func(min, max *float64, nullable bool) Control {
		return Control{Scalar: Scalar{Kind: "number", Min: min, Max: max}, Nullable: nullable}
	}
	text := func(noSpaces, nullable bool) Control {
		return Control{Scalar: Scalar{Kind: "text", NoSpaces: noSpaces}, Nullable: nullable}
	}
	sel := func(nullable bool, choices ...any) Control {
		return Control{Scalar: Scalar{Kind: "select", Choices: choices}, Nullable: nullable}
	}
	kind := func(k string) Control { return Control{Scalar: Scalar{Kind: k}} }
	list := func(item Scalar) Control { return Control{Scalar: Scalar{Kind: "list"}, Item: &item} }
	for typ, want := range map[string]Control{
		"boolean":         kind("switch"),
		"null or boolean": kind("tristate"),
		"signed integer":  number(nil, nil, false),
		"16 bit unsigned integer; between 0 and 65535 (both inclusive)":              number(f(0), f(65535), false),
		"32 bit signed integer; between -2147483648 and 2147483647 (both inclusive)": number(f(-2147483648), f(2147483647), false),
		"positive integer, meaning >0":                                               number(f(1), nil, false),
		"unsigned integer, meaning >=0":                                              number(f(0), nil, false),
		"integer between 1 and 10 (both inclusive)":                                  number(f(1), f(10), false),
		"null or signed integer":                                                     number(nil, nil, true),
		"string":                                                                     text(false, false),
		"string without spaces":                                                      text(true, false),
		"null or string":                                                             text(false, true),
		"null or string without spaces":                                              text(true, true),
		"null or absolute path":                                                      text(false, true),
		`one of "yes", "without-password", "no"`:                                     sel(false, "yes", "without-password", "no"),
		`null or one of "a", "b"`:                                                    sel(true, "a", "b"),
		"one of 1, 2, 3":                                                             sel(false, num("1"), num("2"), num("3")),
		"list of 16 bit unsigned integer; between 0 and 65535 (both inclusive)": list(Scalar{Kind: "number", Min: f(0), Max: f(65535)}),
		"list of string":              list(Scalar{Kind: "text"}),
		`list of one of "tcp", "udp"`: list(Scalar{Kind: "select", Choices: []any{"tcp", "udp"}}),
	} {
		t.Run(typ, func(t *testing.T) { eq(t, ControlFor(typ), want) })
	}
}

func TestControlForNested(t *testing.T) {
	for _, typ := range []string{"attribute set of string", "lazy attribute set of (submodule)", "list of (submodule)", "list of attribute set of string", "submodule", "open submodule of (JSON value)", "JSON value", "YAML 1.1 value"} {
		eq(t, ControlFor(typ).Kind, "tree")
	}
}

func TestControlForJSON(t *testing.T) {
	for _, typ := range []string{"package", "string or signed integer", "null or (list of string)", "null or (attribute set of string)", "anything"} {
		eq(t, ControlFor(typ).Kind, "json")
	}
}

func segTexts(segs []Seg) (texts, kinds []string) {
	for _, s := range segs {
		texts, kinds = append(texts, s.Text), append(kinds, s.Kind)
	}
	return
}

func TestOptionSegmentsSplits(t *testing.T) {
	segs := OptionSegments("services.nginx.virtualHosts.<name>.root")
	texts, kinds := segTexts(segs)
	eq(t, texts, []string{"services", "nginx", "virtualHosts", "<name>", "root"})
	eq(t, kinds, []string{"attr", "attr", "attr", "name", "attr"})
	eq(t, FillPath(segs, []string{"example.org"}), []string{"services", "nginx", "virtualHosts", "example.org", "root"})
}

func TestOptionSegmentsQuoted(t *testing.T) {
	eq(t, FillPath(OptionSegments(`services.nginx.virtualHosts."a.b".root`), nil), []string{"services", "nginx", "virtualHosts", "a.b", "root"})
	texts, _ := segTexts(OptionSegments(`x."say \"hi\"".y`))
	eq(t, texts, []string{"x", `say "hi"`, "y"})
	eq(t, OptionSegments(`"<name>".a`)[0], Seg{"<name>", "attr"})
}

func TestOptionSegmentsPlaceholders(t *testing.T) {
	segs := OptionSegments("users.users.<name>.openssh.<key>.x")
	eq(t, FillPath(segs, []string{"pablo", "k"}), []string{"users", "users", "pablo", "openssh", "k", "x"})
	eq(t, OptionSegments("networking.interfaces.<name>.ipv4.addresses.*.address")[5].Kind, "list")
}

func TestPathName(t *testing.T) {
	eq(t, PathName([]string{"services", "nginx", "virtualHosts", "a.b", "root"}), `services.nginx.virtualHosts."a.b".root`)
	eq(t, FillPath(OptionSegments(PathName([]string{"a", "b c", "d"})), nil), []string{"a", "b c", "d"})
}

func TestParseNix(t *testing.T) {
	for src, want := range map[string]any{
		"false": false, "null": nil, "42": num("42"), `"prohibit-password"`: "prohibit-password", `"a\"b\n"`: "a\"b\n",
		"[\n  22\n  2222\n]": []any{num("22"), num("2222")}, "[ ]": []any{}, `[ "a" [ 1 ] ]`: []any{"a", []any{num("1")}},
	} {
		got, ok := ParseNix(&src)
		if !ok {
			t.Errorf("%q: not read", src)
		}
		eq(t, got, want)
	}
}

func TestParseNixGivesUp(t *testing.T) {
	for _, src := range []string{"pkgs.hello", "{ a = 1; }", `"${x}"`, "true false", "[ 1"} {
		if v, ok := ParseNix(&src); ok {
			t.Errorf("%q: got %#v", src, v)
		}
	}
	if _, ok := ParseNix(nil); ok {
		t.Error("nil read")
	}
}

func TestDocsKeepMarkupAsText(t *testing.T) {
	prose := func(s string) []DocBlock { return []DocBlock{{Kind: "text", Text: []DocSpan{{Text: s}}}} }
	for _, s := range []string{`<script>alert(1)</script> & "x"`, "[x](javascript:alert(1))", "a*b*c", "*.nix and *.json"} {
		eq(t, Docs(s), prose(s))
	}
	eq(t, Docs(`\<name\> of \*all\*`), prose("<name> of *all*"))
	eq(t, Docs("`[x](https://a.b)`")[0].Text, []DocSpan{{Kind: "code", Text: "[x](https://a.b)"}})
}

func TestDocsVoices(t *testing.T) {
	eq(t, Docs("Use `a <b>`, ``a`b`` or {option}`services.x.enable`.")[0].Text, []DocSpan{
		{Text: "Use "}, {Kind: "code", Text: "a <b>"}, {Text: ", "}, {Kind: "code", Text: "a`b"}, {Text: " or "}, {Kind: "code", Text: "services.x.enable"}, {Text: "."},
	})
	eq(t, Docs("**bold** and *em*, see [the `docs`](https://nixos.org) or <https://nix.dev>.")[0].Text, []DocSpan{
		{Kind: "strong", Text: "bold"}, {Text: " and "}, {Kind: "em", Text: "em"}, {Text: ", see "}, {"link", "the docs", "https://nixos.org"}, {Text: " or "}, {"link", "https://nix.dev", "https://nix.dev"}, {Text: "."},
	})
	eq(t, Docs("See [](#opt-services.x.enable) and [the manual](#sec-x).")[0].Text, []DocSpan{
		{Text: "See "}, {Kind: "code", Text: "services.x.enable"}, {Text: " and "}, {Kind: "code", Text: "the manual"}, {Text: "."},
	})
}

func TestDocsBlocks(t *testing.T) {
	var got []string
	for _, b := range Docs("One\nline, since\n2024. Then:\n- a\n  goes on\n\n  ```nix\n  { x = 1;\n\n    y = 2; }\n  ```\n  - `b*c*`\n\n1. first\n2. second\n\n# More\n::: {.warning}\nCareful.\n:::\nEnd") {
		s := strings.Repeat(">", b.Depth) + b.Kind + b.Mark + ":" + b.Code
		for _, x := range b.Text {
			s += x.Text
		}
		got = append(got, s)
	}
	eq(t, got, []string{
		"text:One line, since 2024. Then:", "item•:a goes on", ">code:{ x = 1;\n\n  y = 2; }", ">item•:b*c*",
		"item1.:first", "item2.:second", "text:More", "note:Warning", ">text:Careful.", "text:End",
	})
	eq(t, len(Docs("```\nnever closed")), 1)
	eq(t, Docs(" \n"), []DocBlock(nil))
}

func TestMatchOption(t *testing.T) {
	for _, c := range []struct {
		generic string
		path    []string
		names   []string
	}{
		{"users.users.<name>.openssh.authorizedKeys.keys", []string{"users", "users", "pablo", "openssh", "authorizedKeys", "keys"}, []string{"pablo"}},
		{"services.nginx.virtualHosts.<name>.root", []string{"services", "nginx", "virtualHosts", "a.lan", "root"}, []string{"a.lan"}},
		{"time.timeZone", []string{"time", "timeZone"}, []string{}},
		{"time.timeZone", []string{"time", "zone"}, nil},
		{"users.users.<name>.shell", []string{"users", "users", "pablo"}, nil},
		{"fileSystems.<name>.options.*", []string{"fileSystems", "/", "options", "x"}, nil},
	} {
		names, ok := MatchOption(c.generic, c.path)
		eq(t, names, c.names)
		eq(t, ok, c.names != nil)
	}
}
