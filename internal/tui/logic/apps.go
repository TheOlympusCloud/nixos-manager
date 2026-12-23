package logic

import (
	"encoding/json"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// App configs and keyring entries in homes (managed.nix 6): what the Home tab's Apps section shows
// and edits. The server keeps them in managed.json's home.<user>.configs and keyring, with secrets by name only.

var ConfigFormats = []string{"json", "toml", "yaml", "ini", "properties"}

// ConfigNode is one key of a config as a tree: an object of keys (Children not nil), or a value, or one of the machine's secrets.
type ConfigNode struct {
	Key      string
	Path     []string
	Children []ConfigNode
	Value    any
	Secret   string
}

// ConfigTree is settings and secrets as one tree, keys in order, objects before values.
func ConfigTree(settings, secrets map[string]any, at []string) []ConfigNode {
	keys := slices.AppendSeq(slices.Collect(maps.Keys(settings)), maps.Keys(secrets))
	slices.SortFunc(keys, compareText)
	objects, values := []ConfigNode{}, []ConfigNode{}
	for _, key := range slices.Compact(keys) {
		path := append(slices.Clip(at), key)
		v, s := settings[key], secrets[key]
		vo, isV := v.(map[string]any)
		so, isS := s.(map[string]any)
		if isV || isS {
			objects = append(objects, ConfigNode{Key: key, Path: path, Children: ConfigTree(vo, so, path)})
		} else if name, ok := s.(string); ok {
			values = append(values, ConfigNode{Key: key, Path: path, Secret: name})
		} else {
			values = append(values, ConfigNode{Key: key, Path: path, Value: v})
		}
	}
	return append(objects, values...)
}

// CountKeys is how many values and secrets a config declares.
func CountKeys(nodes []ConfigNode) int {
	n := 0
	for _, x := range nodes {
		if x.Children != nil {
			n += CountKeys(x.Children)
		} else {
			n++
		}
	}
	return n
}

var keyListItem = regexp.MustCompile(`^.+\[[^=\[\]]+=[^\[\]]*\]$`)

// ParseKey splits a key as typed into its parts: a.b.c; "a.b" for a key with dots; Servers[ID=8f2c].Hostname
// for one item of a list. INI is section.key (the first dot), properties one key, dots and all.
func ParseKey(text, format string) (parts []string, problem string) {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil, "Enter a key."
	}
	if format == "properties" {
		return []string{t}, ""
	}
	cur := ""
	depth, quoted := 0, false
	for _, c := range t {
		switch {
		case quoted:
			if c == '"' {
				quoted = false
			} else {
				cur += string(c)
			}
		case c == '"' && cur == "":
			quoted = true
		case c == '.' && depth == 0:
			parts = append(parts, cur)
			cur = ""
		default:
			if c == '[' {
				depth++
			} else if c == ']' {
				depth--
			}
			cur += string(c)
		}
	}
	if quoted || depth != 0 {
		return nil, "An open quote or bracket."
	}
	parts = append(parts, cur)
	if slices.Contains(parts, "") {
		return nil, "An empty part: two dots, or one at an end."
	}
	for _, p := range parts {
		if strings.HasSuffix(p, "]") && !keyListItem.MatchString(p) {
			return nil, p + ": a list item is Name[Field=Value]."
		}
	}
	if format == "ini" {
		if len(parts) < 2 {
			return nil, "An INI key is section.key."
		}
		return []string{parts[0], strings.Join(parts[1:], ".")}, ""
	}
	return parts, ""
}

// KeyText is a key's parts as typed back: quotes around a part with dots, outside a list item.
func KeyText(path []string, format string) string {
	if format == "properties" {
		return strings.Join(path, ".")
	}
	out := slices.Clone(path)
	for i, p := range path {
		if strings.Contains(p, ".") && !(format == "ini" && i == 1) && !strings.HasSuffix(p, "]") {
			out[i] = `"` + p + `"`
		}
	}
	return strings.Join(out, ".")
}

// KindOf is the kind of input a value gets, from the value itself: "text", "number", "boolean" or "list".
func KindOf(v any) string {
	switch v.(type) {
	case bool:
		return "boolean"
	case json.Number, float64, int, int64:
		return "number"
	case []any, []string:
		return "list"
	}
	return "text"
}

const listProblem = `Enter a JSON list, e.g. ["a", 1].`

// ParseAppValue is a typed value from an input's text, or a problem.
func ParseAppValue(kind, text string) (value any, problem string) {
	switch kind {
	case "text":
		return text, ""
	case "boolean":
		return text == "true", ""
	case "number":
		t := strings.TrimSpace(text)
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			return jsNumber(strconv.FormatInt(n, 10)), ""
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return jsNumber(t), ""
		}
		return nil, "Enter a number."
	}
	if v, ok := parseJSON(strings.TrimSpace(text)); ok {
		if list, ok := v.([]any); ok {
			return list, ""
		}
	}
	return nil, listProblem
}

// ConfigPathProblem checks a path in ~ for a config: inside the home, no .. or //.
func ConfigPathProblem(p string, taken []string) string {
	t := strings.TrimSpace(p)
	switch {
	case t == "":
		return ""
	case strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~"):
		return "A path inside the home folder, such as .config/app/settings.json."
	case slices.ContainsFunc(strings.Split(t, "/"), func(s string) bool { return s == "" || s == "." || s == ".." }):
		return "No empty parts, . or .. in the path."
	case slices.Contains(taken, t):
		return "~/" + t + " is already set here."
	}
	return ""
}

// ParseAttributes reads keyring attributes typed one per line, key=value.
func ParseAttributes(text string) (attrs map[string]string, problem string) {
	attrs = map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		at := strings.IndexByte(line, '=')
		if at < 1 {
			return nil, line + ": write key=value."
		}
		attrs[strings.TrimSpace(line[:at])] = strings.TrimSpace(line[at+1:])
	}
	if len(attrs) == 0 {
		return nil, "Give the attributes the app looks its item up by, such as service=…"
	}
	return attrs, ""
}

func AttributesText(a map[string]string) string {
	var lines []string
	for _, k := range slices.Sorted(maps.Keys(a)) {
		lines = append(lines, k+"="+a[k])
	}
	return strings.Join(lines, "\n")
}

// ---- Known apps: what desktop apps keep where ----

// AppFile is a file an app also writes, to manage by its keys; Process or Lock keep the merge off while it runs.
type AppFile struct{ Path, Format, Process, Lock, Note string }

// AppKeyring is the password an app keeps in the keyring: the attributes it looks it up by.
type AppKeyring struct {
	core.KeyringEntry
	Note string
}

// KnownApp is an app whose settings are known.
type KnownApp struct {
	Name string
	// Packages are the package names (pname) it comes as.
	Packages []string
	Files    []AppFile
	Keyring  *AppKeyring
	// InApp is what stays in the app: logins in its own databases, rotating tokens, keys it made.
	InApp []string
	Note  string
}

var KnownApps = []KnownApp{
	{
		Name:     "Supersonic",
		Packages: []string{"supersonic", "supersonic-wayland"},
		Files:    []AppFile{{Path: ".config/supersonic/config.toml", Format: "toml", Process: "supersonic", Note: "Servers[ID=<id>].Hostname, Username…; Application.*"}},
		Keyring: &AppKeyring{
			KeyringEntry: core.KeyringEntry{Label: "Password for '<server ID>' on 'supersonic'", Attributes: map[string]string{"service": "supersonic", "username": "<server ID>"}},
			Note:         "A server's password, by its ID in config.toml (go-keyring, login collection).",
		},
		InApp: []string{"The play queue (saved_queue.json…) and the cache in ~/.cache/supersonic", "config.toml.bak, its own backup"},
	},
	{
		Name:     "Vesktop",
		Packages: []string{"vesktop"},
		Files: []AppFile{
			{Path: ".config/vesktop/settings.json", Format: "json", Process: "vesktop", Note: "tray, minimizeToTray, arRPC, splash…"},
			{Path: ".config/vesktop/settings/settings.json", Format: "json", Process: "vesktop", Note: "Vencord: plugins.<Name>.enabled, enabledThemes, themeLinks…"},
		},
		InApp: []string{"The Discord login (Local Storage in sessionData, LevelDB)", "Vencord's cloud token (IndexedDB VencordData)", "native-settings.json and sessionData/"},
	},
	{
		Name:     "Brave",
		Packages: []string{"brave"},
		InApp: []string{
			"Profile preferences (Preferences, Secure Preferences: protected by MACs)",
			"Saved passwords (Login Data, encrypted with its Brave Safe Storage key)",
			"The Brave Safe Storage key in the keyring, which Brave made",
			"Bookmarks, extensions and the rest of the profile",
		},
		Note: "Its settings go through managed policies (/etc/brave/policies/managed), set for the machine, not the home.",
	},
	{
		Name:     "Hydra Launcher",
		Packages: []string{"hydralauncher", "hydra-launcher"},
		InApp:    []string{"Settings and the self-hosted server URL (hydra-db, LevelDB, locked while it runs)", "The login (hydra-db auth) and API tokens", "Its safeStorage key in the keyring"},
	},
	{
		Name:     "unbraid",
		Packages: []string{"unbraid"},
		Files: []AppFile{
			{Path: ".local/share/unbraid/unbraid_ui.properties", Format: "properties", Process: "unbraid", Note: "terms, intro_seen, tour_pending…"},
			{Path: ".local/share/unbraid/desktop.properties", Format: "properties", Process: "unbraid", Note: "theme, close_to_tray, remember_window…"},
		},
		InApp: []string{"VPN logins and setup (accounts.bin, setup.bin, links.bin: sealed)", "Its store key (keyring, or ~/.local/share/unbraid/key), which it made", "The engine state in /var/lib/unbraid-engine"},
	},
	{
		Name:     "Claude Code",
		Packages: []string{"claude-code"},
		Files: []AppFile{
			{Path: ".claude/settings.json", Format: "json", Lock: ".claude/settings.json.lock", Note: "model, permissions, env, hooks, enabledPlugins…"},
			{Path: ".claude.json", Format: "json", Lock: ".claude.json.lock", Note: "mcpServers…"},
		},
		InApp: []string{"The login (.claude/.credentials.json: OAuth tokens that rotate)", "~/.claude.json's primaryApiKey and account", "Sessions, projects and history"},
	},
	{
		Name:     "Multica",
		Packages: []string{"multica-desktop"},
		// multica-desktop, its package: plain "multica" also matches the CLI's daemon, which runs all the time.
		Files: []AppFile{{Path: ".multica/desktop_prefs.json", Format: "json", Process: "multica-desktop", Note: "autoStart, autoStop"}},
		InApp: []string{"The login token (~/.multica/profiles/…/config.json and Local Storage)", "Window state"},
	},
	{
		Name:     "Steam",
		Packages: []string{"steam"},
		InApp:    []string{"The login (loginusers.vdf, registry.vdf, ssfn files)", "Everything in ~/.local/share/Steam: library folders and Proton default are VDF, not editable here yet"},
	},
	{
		Name:     "Xodus Nexus",
		Packages: []string{"xodus-nexus"},
		Files:    []AppFile{{Path: ".config/xodus-nexus/launcher-state.json", Format: "json", Process: "xodus-nexus", Note: "settings.externalXodusRoot, installRoot, closeToTray…"}},
		InApp:    []string{`Xbox and Microsoft logins (keyring: service "Xodus Service")`, "The Xbox profile, window state and backends"},
	},
}

// AppsIn are the known apps a home has: installed (by package name) or with one of its files managed.
func AppsIn(packages, paths []string) []KnownApp {
	var out []KnownApp
	for _, a := range KnownApps {
		if slices.ContainsFunc(a.Packages, func(p string) bool { return slices.Contains(packages, p) }) ||
			slices.ContainsFunc(a.Files, func(f AppFile) bool { return slices.Contains(paths, f.Path) }) {
			out = append(out, a)
		}
	}
	return out
}
