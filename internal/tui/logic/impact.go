package logic

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// ImpactItem is one change; Kind is add, del or up.
type ImpactItem struct{ Text, Title, Kind string }

// ImpactGroup is the changes of one sort.
type ImpactGroup struct {
	Label string
	Items []ImpactItem
}

// SettingChange is an option set here (managed.json) that a change adds, changes
// or resets. HasFrom and HasTo say whether it was, and is, set.
type SettingChange struct {
	Path           []string
	From, To       any
	HasFrom, HasTo bool
}

// Impact is a machine's diff plus the settings its managed.json changes.
type Impact struct {
	core.HostDiff
	Settings []SettingChange
}

// SettingChanges is the leaf settings (lists are leaves) that differ between two
// managed.json settings objects, in path order; nil is one that is not there.
func SettingChanges(before, after any, path ...string) []SettingChange {
	return settingDiff(before, after, before != nil, after != nil, path)
}

func settingDiff(before, after any, had, has bool, path []string) []SettingChange {
	bo, b := before.(map[string]any)
	ao, a := after.(map[string]any)
	if !b && !a {
		if had == has && Same(before, after) {
			return nil
		}
		return []SettingChange{{path, before, after, had, has}}
	}
	// A leaf that became a set of options, or the reverse, counts as reset (or set) on its own.
	var out []SettingChange
	if !b && had {
		out = append(out, SettingChange{Path: path, From: before, HasFrom: true})
	}
	if !a && has {
		out = append(out, SettingChange{Path: path, To: after, HasTo: true})
	}
	keys := map[string]bool{}
	for k := range bo {
		keys[k] = true
	}
	for k := range ao {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		x, inB := bo[k]
		y, inA := ao[k]
		out = append(out, settingDiff(x, y, inB, inA, append(slices.Clip(path), k))...)
	}
	return out
}

// NixValue is a value as Nix would show it, shortened: `"weekly"`, `true`, `[ "a" "b" ]`.
func NixValue(v any) string {
	var s string
	switch x := v.(type) {
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = JSON(e)
		}
		s = "[ " + strings.Join(parts, " ") + " ]"
	case []string:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = JSON(e)
		}
		s = "[ " + strings.Join(parts, " ") + " ]"
	default:
		s = JSON(v)
	}
	if r := []rune(s); len(r) > 48 {
		return string(r[:47]) + "…"
	}
	return s
}

func settingText(c SettingChange) string {
	if !c.HasTo {
		return strings.Join(c.Path, ".") + " reset"
	}
	return strings.Join(c.Path, ".") + " = " + NixValue(c.To)
}

// settingShort is one setting in few words: "fail2ban turned on", "PasswordAuthentication = false".
func settingShort(c SettingChange) string {
	// A package change needs its package or user, which only the whole path names.
	if len(c.Path) == 0 || slices.Contains([]string{"removedPackages", "packageOverrides", "home"}, c.Path[0]) {
		return settingText(c)
	}
	last := c.Path[len(c.Path)-1]
	if on, ok := c.To.(bool); ok && c.HasTo && last == "enable" && len(c.Path) > 1 {
		if on {
			return c.Path[len(c.Path)-2] + " turned on"
		}
		return c.Path[len(c.Path)-2] + " turned off"
	}
	if !c.HasTo {
		return last + " reset to its default"
	}
	return last + " = " + NixValue(c.To)
}

// WithSettings folds managed.json setting changes into the machine diffs; an
// unchanged machine with settings becomes changed.
func WithSettings(ds []core.HostDiff, settings map[string][]SettingChange) []Impact {
	out := make([]Impact, len(ds))
	for i, d := range ds {
		out[i] = Impact{HostDiff: d}
		if s := settings[d.Host]; len(s) > 0 && d.Status != "error" && d.Status != "removed" {
			out[i].Settings = s
			if d.Status == "unchanged" {
				out[i].Status = "changed"
			}
		}
	}
	return out
}

var featureGroupPrefix = regexp.MustCompile(`^[a-z]+\.`)

// featureName: services.desktopManager.plasma6 is desktopManager.plasma6 (the label shows the group).
func featureName(key string) string { return featureGroupPrefix.ReplaceAllString(key, "") }

const keptUnit = "Changed, but switching does not restart it: it runs the old version until it is restarted or the machine reboots."

func unitNames(d core.HostDiff, action string) []string {
	var out []string
	for _, u := range d.Units {
		if u.Action == action {
			out = append(out, u.Name)
		}
	}
	return out
}

// dependency is "hello 2.12.2" (added), "nginx 1.26.0 → 1.28.0", with the size change in the title.
func dependency(c core.ClosureChange) ImpactItem {
	versions := " " + cmp.Or(c.To, c.From)
	if c.From != "" && c.To != "" {
		versions = " " + c.From + " → " + c.To
	}
	kind, what := "up", ""
	switch {
	case c.From != "" && c.To == "":
		kind, what = "del", "Removed"
	case c.From == "" && c.To != "":
		kind, what = "add", "Added"
	}
	var title []string
	if what != "" {
		title = append(title, what)
	}
	if c.Delta != 0 {
		title = append(title, SignedBytes(c.Delta))
	}
	return ImpactItem{strings.TrimSpace(c.Name + versions), strings.Join(title, ", "), kind}
}

// ImpactGroups is the changes of one machine, grouped for the expanded view.
// Empty groups are left out.
func ImpactGroups(d Impact) []ImpactGroup {
	items := func(xs []string, kind string, name func(string) string) []ImpactItem {
		var out []ImpactItem
		for _, s := range xs {
			text := s
			if name != nil {
				text = name(s)
			}
			out = append(out, ImpactItem{text, s, kind})
		}
		return out
	}
	units := func(action, kind, title string) []ImpactItem {
		var out []ImpactItem
		for _, name := range unitNames(d.HostDiff, action) {
			out = append(out, ImpactItem{name, title, kind})
		}
		return out
	}
	etc := func(es []core.EtcChange) []ImpactItem {
		var out []ImpactItem
		for _, e := range es {
			out = append(out, ImpactItem{Text: e.Path, Kind: map[string]string{"added": "add", "removed": "del", "changed": "up"}[e.Status]})
		}
		return out
	}
	var updated, settings, deps, size []ImpactItem
	versions := d.VersionsChanged
	if d.Kernel != nil {
		versions = append([]core.VersionChange{*d.Kernel}, versions...)
	}
	for _, v := range versions {
		updated = append(updated, ImpactItem{Text: v.Name + " " + v.From + " → " + v.To, Kind: "up"})
	}
	for _, c := range d.Settings {
		title, kind := "Was not set here", "up"
		if c.HasFrom {
			title = "Was " + NixValue(c.From)
		}
		if !c.HasTo {
			kind = "del"
		}
		settings = append(settings, ImpactItem{settingText(c), title, kind})
	}
	if c := d.Closure; c != nil {
		for _, ch := range c.Changes {
			deps = append(deps, dependency(ch))
		}
		size = []ImpactItem{{Text: fmt.Sprintf("%s → %s (%s)", Bytes(c.SizeFrom), Bytes(c.SizeTo), SignedBytes(c.SizeTo-c.SizeFrom)), Kind: "up"}}
	}
	all := []ImpactGroup{
		{"Updated", updated},
		{"Settings", settings},
		{"Installed", items(d.PackagesAdded, "add", nil)},
		{"Removed", items(d.PackagesRemoved, "del", nil)},
		{"Turned on", items(d.FeaturesAdded, "add", featureName)},
		{"Turned off", items(d.FeaturesRemoved, "del", featureName)},
		{"Users", append(items(d.UsersAdded, "add", nil), items(d.UsersRemoved, "del", nil)...)},
		{"Ports", append(items(d.PortsAdded, "add", nil), items(d.PortsRemoved, "del", nil)...)},
		{"Restarts", units("restart", "up", "")},
		{"Reloads", units("reload", "up", "")},
		{"New units", units("start", "add", "Started now if a running target wants it, else when it is triggered.")},
		{"Stops", units("stop", "del", "")},
		{"Not restarted", units("keep", "up", keptUnit)},
		{"/etc", etc(d.Etc)},
		{"Home packages", append(items(d.HomePackagesAdded, "add", nil), items(d.HomePackagesRemoved, "del", nil)...)},
		{"Home programs", append(items(d.HomeProgramsAdded, "add", nil), items(d.HomeProgramsRemoved, "del", nil)...)},
		{"Home files", etc(d.HomeFiles)},
		{"Dependencies", deps},
		{"Size", size},
	}
	return slices.DeleteFunc(all, func(g ImpactGroup) bool { return len(g.Items) == 0 })
}

// few is "a", "a and b", or "3 packages" when there are more than two.
func few(xs []string, what string, many ...string) string {
	if len(xs) <= 2 {
		return strings.Join(xs, " and ")
	}
	return Plural(len(xs), what, many...)
}

// ImpactLine is one readable line per machine, e.g. "Reboot needed · kernel
// 6.12.1 → 6.12.2 · curl 8.16.0 → 8.17.0 and 2 more updated · jellyfin turned on".
func ImpactLine(d Impact) string {
	switch d.Status {
	case "error":
		return "Does not evaluate"
	case "unchanged":
		return "No change"
	case "removed":
		return "Removed from the flake"
	case "added":
		parts := []string{"New machine"}
		if n := len(d.PackagesAdded); n > 0 {
			parts = append(parts, Plural(n, "package"))
		}
		if n := len(d.FeaturesAdded); n > 0 {
			parts = append(parts, Plural(n, "service or program", "services and programs"))
		}
		return strings.Join(parts, " · ")
	}
	var parts []string
	add := func(format string, a ...any) { parts = append(parts, fmt.Sprintf(format, a...)) }
	if k := d.Kernel; k != nil {
		add("kernel %s → %s", k.From, k.To)
	}
	if v := d.VersionsChanged; len(v) > 0 {
		more := ""
		if len(v) > 1 {
			more = fmt.Sprintf(" and %d more updated", len(v)-1)
		}
		add("%s %s → %s%s", v[0].Name, v[0].From, v[0].To, more)
	}
	if st := d.Settings; len(st) == 1 {
		add("%s", settingShort(st[0]))
	} else if len(st) > 1 {
		add("%d settings changed", len(st))
	}
	if xs := d.PackagesAdded; len(xs) > 0 {
		add("%s installed", few(xs, "package"))
	}
	if xs := d.PackagesRemoved; len(xs) > 0 {
		add("%s removed", few(xs, "package"))
	}
	for _, f := range []struct {
		keys []string
		verb string
	}{{d.FeaturesAdded, "on"}, {d.FeaturesRemoved, "off"}} {
		if len(f.keys) == 0 {
			continue
		}
		names := make([]string, len(f.keys))
		for i, k := range f.keys {
			names[i] = featureName(k)
		}
		add("%s turned %s", few(names, "service or program", "services and programs"), f.verb)
	}
	for _, c := range []struct {
		xs         []string
		word, verb string
	}{{d.UsersAdded, "user", "added"}, {d.UsersRemoved, "user", "removed"}, {d.PortsAdded, "port", "opened"}, {d.PortsRemoved, "port", "closed"}} {
		if len(c.xs) == 0 {
			continue
		}
		lead := ""
		if len(c.xs) <= 2 {
			lead = c.word + " "
		}
		add("%s%s %s", lead, few(c.xs, c.word), c.verb)
	}
	for _, c := range [][3]string{{"restart", "restarts", "restart"}, {"stop", "stops", "stop"}} {
		if names := unitNames(d.HostDiff, c[0]); len(names) == 1 {
			add("%s %s", few(names, "unit"), c[1])
		} else if len(names) > 1 {
			add("%s %s", few(names, "unit"), c[2])
		}
	}
	etc := make([]string, len(d.Etc))
	for i, e := range d.Etc {
		etc[i] = e.Path
	}
	if len(etc) == 1 {
		add("%s changes", few(etc, "/etc file"))
	} else if len(etc) > 1 {
		add("%s change", few(etc, "/etc file"))
	}
	// home-manager users, as "pablo: ripgrep": one count per kind keeps the line short.
	home := slices.Concat(d.HomePackagesAdded, d.HomePackagesRemoved, d.HomeProgramsAdded, d.HomeProgramsRemoved)
	for _, f := range d.HomeFiles {
		home = append(home, f.Path)
	}
	if len(home) > 0 {
		users := make([]string, len(home))
		for i, x := range home {
			users[i], _, _ = strings.Cut(x, ": ")
		}
		slices.Sort(users)
		users = slices.Compact(users)
		who := Plural(len(users), "home")
		switch len(users) {
		case 1:
			who = users[0] + "'s home"
		case 2:
			who = strings.Join(users, " and ") + "'s homes"
		}
		add("%s: %s", who, Plural(len(home), "change"))
	}
	// The system derivation moved, but in nothing listed: a sysctl, a reload…
	if len(parts) == 0 {
		if d.Reboot {
			parts = []string{"other configuration"}
		} else {
			parts = []string{"Other configuration"}
		}
	}
	if c := d.Closure; c != nil && c.SizeTo != c.SizeFrom {
		add("%s", SignedBytes(c.SizeTo-c.SizeFrom))
	}
	// First, so a long line never cuts it off.
	if d.Reboot {
		parts = append([]string{"Reboot needed"}, parts...)
	}
	return strings.Join(parts, " · ")
}

// ImpactSplit is the changed machines (new, changed, removed), the ones that do
// not evaluate, and the unchanged ones.
type ImpactSplit struct{ Changed, Broken, Unchanged []Impact }

// SplitImpact sorts the machines apart.
func SplitImpact(ds []Impact) ImpactSplit {
	order := []string{"added", "changed", "removed"}
	var out ImpactSplit
	for _, d := range ds {
		switch {
		case slices.Contains(order, d.Status):
			out.Changed = append(out.Changed, d)
		case d.Status == "error":
			out.Broken = append(out.Broken, d)
		case d.Status == "unchanged":
			out.Unchanged = append(out.Unchanged, d)
		}
	}
	slices.SortStableFunc(out.Changed, func(a, b Impact) int {
		return cmp.Or(slices.Index(order, a.Status)-slices.Index(order, b.Status), localeCompare(a.Host, b.Host))
	})
	return out
}

// ShortRev is the start of an input's revision.
func ShortRev(rev string) string { return Short(rev) }

// RevDistance is "9 days newer", "same day", "3 days older" between an input's two revisions.
func RevDistance(c core.InputChange) string {
	if c.FromDate == 0 || c.ToDate == 0 {
		return ""
	}
	d := int(math.Floor(float64(c.ToDate-c.FromDate)/86400 + 0.5))
	switch {
	case d == 0:
		return "same day"
	case d > 0:
		return Plural(d, "day") + " newer"
	}
	return Plural(-d, "day") + " older"
}
