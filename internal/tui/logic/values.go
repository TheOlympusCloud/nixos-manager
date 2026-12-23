package logic

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// Source is where a value comes from: Kind "here" (managed.json), "code" (File, Files) or "default".
type Source struct {
	Kind  string
	File  string
	Files []string
}

type undefinedValue struct{}

// Undefined stands for no value at all, which is not the same as null (nil).
var Undefined any = undefinedValue{}

// SourceOf says where a value comes from; files are the repo files that define it.
func SourceOf(files []string, managedFile *string) Source {
	// The module that applies managed.json reports its definitions as the JSON file; older setups as the module.
	if managedFile != nil && *managedFile != "" && slices.ContainsFunc(files, func(f string) bool { return f == *managedFile || f == "modules/managed.nix" }) {
		return Source{Kind: "here"}
	}
	var code []string
	for _, f := range files {
		if IsRepoFile(f) {
			code = append(code, f)
		}
	}
	if len(code) > 0 {
		return Source{Kind: "code", File: code[0], Files: code}
	}
	return Source{Kind: "default"}
}

func SourceLabel(s Source) string {
	switch s.Kind {
	case "here":
		return "Set here"
	case "code":
		return "In code · " + s.File
	}
	return "Default"
}

// EffectiveValue is a machine's final value: State "value" (Value, Source, Pending),
// "missing" (the machine has no such option) or "error" (Error).
type EffectiveValue struct {
	State   string
	Value   any
	Source  Source
	Pending bool
	Error   string
}

// Effective is a machine's final value, nil while unknown. A value set here (managed not nil) wins over
// the evaluation (it applies at priority 90), so it is shown at once; a value reset here but still in the
// last evaluation is pending.
func Effective(hv *core.HostValue, managed *any, managedFile *string, managedLoaded bool) *EffectiveValue {
	if managed != nil {
		return &EffectiveValue{State: "value", Value: *managed, Source: Source{Kind: "here"}}
	}
	if hv == nil {
		return nil
	}
	if hv.Error != "" {
		return &EffectiveValue{State: "error", Error: hv.Error}
	}
	if !hv.Exists {
		return &EffectiveValue{State: "missing"}
	}
	source := SourceOf(hv.Files, managedFile)
	return &EffectiveValue{State: "value", Value: hv.Value, Source: source, Pending: source.Kind == "here" && managedLoaded}
}

func isMarker(v any) bool {
	s, ok := v.(string)
	return ok && strings.HasPrefix(s, "«") && strings.HasSuffix(s, "»")
}

// ShowValue is a value as short Nix: [22 80] -> [ 22 80 ].
func ShowValue(v any) string {
	switch x := v.(type) {
	case undefinedValue:
		return "—"
	case nil:
		return "null"
	case string:
		if isMarker(x) {
			return x
		}
		return JSON(x)
	case []any:
		if len(x) == 0 {
			return "[ ]"
		}
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = ShowValue(item)
		}
		return "[ " + strings.Join(parts, " ") + " ]"
	case []string:
		items := make([]any, len(x))
		for i, s := range x {
			items[i] = s
		}
		return ShowValue(items)
	case map[string]any:
		if len(x) == 0 {
			return "{ }"
		}
		var parts []string
		for _, k := range slices.Sorted(maps.Keys(x)) {
			parts = append(parts, PathName([]string{k})+" = "+ShowValue(x[k])+";")
		}
		return "{ " + strings.Join(parts, " ") + " }"
	}
	return JSON(v)
}

// Copyable says whether a value can be written to managed.json as it is: not null, not a package or function marker.
func Copyable(v any) bool {
	switch x := v.(type) {
	case nil, undefinedValue:
		return false
	case []any:
		return !slices.ContainsFunc(x, func(item any) bool { return !Copyable(item) })
	case []string:
		return !slices.ContainsFunc(x, func(s string) bool { return isMarker(s) })
	case map[string]any:
		for _, item := range x {
			if !Copyable(item) {
				return false
			}
		}
		return true
	}
	return !isMarker(v)
}

func SameValue(a, b any) bool { return Same(a, b) }

// ManagedOption is one value of a managed.json `settings` tree.
type ManagedOption struct {
	Name  string
	Path  []string
	Value any
}

// ManagedOptions are every value in a settings tree, as option names, in order of their keys.
func ManagedOptions(settings map[string]any) []ManagedOption {
	var out []ManagedOption
	var walk func(node map[string]any, path []string)
	walk = func(node map[string]any, path []string) {
		for _, k := range slices.Sorted(maps.Keys(node)) {
			at := append(slices.Clip(path), k)
			if sub, ok := node[k].(map[string]any); ok && len(sub) > 0 {
				walk(sub, at)
			} else {
				out = append(out, ManagedOption{Name: PathName(at), Path: at, Value: node[k]})
			}
		}
	}
	walk(settings, nil)
	return out
}

var FeatureGroups = []string{"services", "programs", "virtualisation", "hardware"}

// ManagedFeature is an `….enable` switch set in managed.json.
type ManagedFeature struct {
	Group, Name string
	On          bool
}

// ManagedFeatures are the switches as features: services.desktopManager.plasma6.enable -> desktopManager.plasma6.
func ManagedFeatures(settings map[string]any) []ManagedFeature {
	var out []ManagedFeature
	for _, o := range ManagedOptions(settings) {
		on, ok := o.Value.(bool)
		if ok && slices.Contains(FeatureGroups, o.Path[0]) && len(o.Path) > 2 && o.Path[len(o.Path)-1] == "enable" {
			out = append(out, ManagedFeature{o.Path[0], strings.Join(o.Path[1:len(o.Path)-1], "."), on})
		}
	}
	return out
}

// FlakeEdit is the line "turn on editing" adds to flake.nix, with some context; At is its line number.
type FlakeEdit struct {
	Before []string
	Line   string
	After  []string
	At     int
}

var indentation = regexp.MustCompile(`^\s*`)

// EditingPreview says where the line goes: after the one that imports hosts/<name>. Nil when there is none.
func EditingPreview(flake, host string) *FlakeEdit {
	lines := strings.Split(flake, "\n")
	ref := regexp.MustCompile(`\./hosts/` + regexp.QuoteMeta(host) + `(?:[/\s\]";)]|$)`)
	i := slices.IndexFunc(lines, func(l string) bool {
		return ref.MatchString(l) && !strings.Contains(l, "managed.nix") && !strings.HasPrefix(strings.TrimSpace(l), "#")
	})
	if i < 0 {
		return nil
	}
	return &FlakeEdit{
		Before: lines[max(0, i-3) : i+1],
		Line:   indentation.FindString(lines[i]) + "(import ./modules/managed.nix ./hosts/" + host + "/managed.json)",
		After:  lines[i+1 : min(i+3, len(lines))],
		At:     i + 2,
	}
}
