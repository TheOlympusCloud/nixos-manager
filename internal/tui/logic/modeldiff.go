package logic

import (
	"encoding/json"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
)

// ModelDiff is the comparison of two evaluations.
type ModelDiff = api.ModelDiff

var managedPath = regexp.MustCompile(`^hosts/([^/]+)/managed\.json$`)

// ManagedFiles is the managed.json files among paths.
func ManagedFiles(paths []string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !managedPath.MatchString(p) })
}

// Absent are the files known to be missing on one side (new or deleted), so they
// are not asked for.
type Absent struct{ Before, After []string }

// managedSettingsOf is what a managed.json sets; false when it is not a JSON
// object. The package keys read as settings too (removedPackages,
// packageOverrides.htop.version…): a change that only rebuilds a package is then
// named before the evaluation, not shown as "Other configuration".
func managedSettingsOf(text string) (map[string]any, bool) {
	var in map[string]any
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if !json.Valid([]byte(text)) || dec.Decode(&in) != nil || in == nil {
		return nil, false
	}
	out := map[string]any{}
	if s, ok := in["settings"].(map[string]any); ok {
		maps.Copy(out, s)
	}
	for _, k := range []string{"removedPackages", "packageOverrides", "home"} {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	return out, true
}

// ManagedSettings is what each changed managed.json sets differently, per
// machine: before is a revision, after a revision or "" for the working copy. A
// missing file counts as empty; one that cannot be read or parsed leaves its
// machine out, rather than every setting shown as changed.
func ManagedSettings(c *api.Client, paths []string, before, after string, absent ...Absent) map[string][]SettingChange {
	var gone Absent
	if len(absent) > 0 {
		gone = absent[0]
	}
	read := func(rev, path string, missing []string) (map[string]any, bool) {
		if slices.Contains(missing, path) {
			return map[string]any{}, true
		}
		var text string
		var err error
		if rev != "" {
			text, err = c.FileAt(rev, path)
		} else {
			var f api.File
			f, err = c.File(path)
			text = f.Content
		}
		switch {
		case api.Is(err, http.StatusNotFound):
			return map[string]any{}, true
		case err != nil:
			return nil, false
		}
		return managedSettingsOf(text)
	}
	out := map[string][]SettingChange{}
	for _, path := range ManagedFiles(paths) {
		a, aok := read(before, path, gone.Before)
		b, bok := read(after, path, gone.After)
		if !aok || !bok {
			continue
		}
		if changes := SettingChanges(a, b); len(changes) > 0 {
			out[managedPath.FindStringSubmatch(path)[1]] = changes
		}
	}
	return out
}
