package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func impactChanged() core.HostDiff {
	return core.HostDiff{
		Host: "ws", Status: "changed",
		VersionsChanged: []core.VersionChange{{Name: "curl", From: "8.16.0", To: "8.17.0"}, {Name: "firefox", From: "145.0", To: "146.0"}},
		PackagesAdded:   []string{"vlc"},
		PackagesRemoved: []string{"nano", "vim", "htop"},
		FeaturesAdded:   []string{"services.jellyfin"},
		PortsAdded:      []string{"tcp/8096"},
	}
}

func line(d core.HostDiff) string          { return ImpactLine(Impact{HostDiff: d}) }
func groups(d core.HostDiff) []ImpactGroup { return ImpactGroups(Impact{HostDiff: d}) }
func groupLabel(g ImpactGroup) string      { return g.Label }
func itemText(i ImpactItem) string         { return i.Text }
func diffHost(d Impact) string             { return d.Host }
func settingPath(c SettingChange) string   { return strings.Join(c.Path, ".") }
func changedHost(extra core.HostDiff) string {
	extra.Host, extra.Status = "x", "changed"
	return line(extra)
}

func TestImpact(t *testing.T) {
	ss := func(s ...string) []string { return s }
	t.Run("says what changes on a machine in one line", func(t *testing.T) {
		eq(t, line(impactChanged()), "curl 8.16.0 → 8.17.0 and 1 more updated · vlc installed · 3 packages removed · jellyfin turned on · port tcp/8096 opened")
		eq(t, changedHost(core.HostDiff{VersionsChanged: []core.VersionChange{{Name: "git", From: "1", To: "2"}}}), "git 1 → 2")
		eq(t, changedHost(core.HostDiff{UsersAdded: ss("alice", "bob")}), "user alice and bob added")
		eq(t, line(core.HostDiff{Host: "n", Status: "added", PackagesAdded: ss("a", "b"), FeaturesAdded: ss("services.x")}), "New machine · 2 packages · 1 service or program")
		eq(t, line(core.HostDiff{Host: "x", Status: "unchanged"}), "No change")
		eq(t, line(core.HostDiff{Host: "x", Status: "error", Error: "boom"}), "Does not evaluate")
	})
	t.Run("names a change the lists do not show, and a reboot first so it is never cut off", func(t *testing.T) {
		eq(t, changedHost(core.HostDiff{}), "Other configuration")
		eq(t, changedHost(core.HostDiff{Reboot: true}), "Reboot needed · other configuration")
		k := core.HostDiff{Host: "x", Status: "changed", Reboot: true, Kernel: &core.VersionChange{Name: "kernel", From: "6.12.1", To: "6.12.2"}, VersionsChanged: []core.VersionChange{{Name: "git", From: "1", To: "2"}}}
		eq(t, line(k), "Reboot needed · kernel 6.12.1 → 6.12.2 · git 1 → 2")
		eq(t, pluck(groups(k)[0].Items, itemText), ss("kernel 6.12.1 → 6.12.2", "git 1 → 2"))
	})
	t.Run("groups the details and drops empty groups", func(t *testing.T) {
		g := groups(impactChanged())
		eq(t, pluck(g, groupLabel), ss("Updated", "Installed", "Removed", "Turned on", "Ports"))
		eq(t, g[0].Items[1], ImpactItem{Text: "firefox 145.0 → 146.0", Kind: "up"})
		eq(t, g[3].Items[0], ImpactItem{"jellyfin", "services.jellyfin", "add"})
	})

	const mib = 1024 * 1024
	to := int64(13184 * mib / 10)
	detailed := core.HostDiff{
		Host: "web", Status: "changed",
		VersionsChanged: []core.VersionChange{{Name: "nginx", From: "1.26.0", To: "1.28.0"}},
		Units: []core.UnitChange{
			{Name: "dhcpcd.service", Action: "keep"}, {Name: "new.service", Action: "start"}, {Name: "nginx.service", Action: "restart"},
			{Name: "old.service", Action: "stop"}, {Name: "phpfpm.service", Action: "reload"},
		},
		Etc: []core.EtcChange{{Path: "/etc/hosts", Status: "changed"}, {Path: "/etc/new.conf", Status: "added"}, {Path: "/etc/old.conf", Status: "removed"}},
		Closure: &core.ClosureDiff{SizeFrom: 1300 * mib, SizeTo: to, Changes: []core.ClosureChange{
			{Name: "glibc", Delta: -12288}, {Name: "hello", To: "2.12.2", Delta: 268902}, {Name: "nano", From: "8.6", Delta: -2930176}, {Name: "nginx", From: "1.26.0", To: "1.28.0"},
		}},
	}
	t.Run("lists units, /etc files, dependencies and the size of a built system", func(t *testing.T) {
		g := groups(detailed)
		eq(t, pluck(g, groupLabel), ss("Updated", "Restarts", "Reloads", "New units", "Stops", "Not restarted", "/etc", "Dependencies", "Size"))
		by := map[string][]ImpactItem{}
		for _, x := range g {
			by[x.Label] = x.Items
		}
		eq(t, by["Restarts"], []ImpactItem{{Text: "nginx.service", Kind: "up"}})
		eq(t, pluck(by["New units"], func(i ImpactItem) string { return i.Text + " " + i.Kind }), ss("new.service add"))
		has(t, by["New units"][0].Title, "running target wants it")
		eq(t, by["Stops"], []ImpactItem{{Text: "old.service", Kind: "del"}})
		has(t, by["Not restarted"][0].Title, "old version until")
		eq(t, pluck(by["/etc"], func(i ImpactItem) string { return i.Text + " " + i.Kind }), ss("/etc/hosts up", "/etc/new.conf add", "/etc/old.conf del"))
		eq(t, by["Dependencies"], []ImpactItem{
			{"glibc", "−12.0 KiB", "up"},
			{"hello 2.12.2", "Added, +262.6 KiB", "add"},
			{"nano 8.6", "Removed, −2.8 MiB", "del"},
			{"nginx 1.26.0 → 1.28.0", "", "up"},
		})
		eq(t, by["Size"], []ImpactItem{{Text: "1.27 GiB → 1.29 GiB (+18.4 MiB)", Kind: "up"}})
	})
	t.Run("says which units restart or stop and which /etc files change, and the size change last", func(t *testing.T) {
		eq(t, line(detailed), "nginx 1.26.0 → 1.28.0 · nginx.service restarts · old.service stops · 3 /etc files change · +18.4 MiB")
		eq(t, changedHost(core.HostDiff{Units: []core.UnitChange{{Name: "a.service", Action: "restart"}, {Name: "b.service", Action: "restart"}}}), "a.service and b.service restart")
		eq(t, changedHost(core.HostDiff{Etc: []core.EtcChange{{Path: "/etc/hosts", Status: "changed"}}}), "/etc/hosts changes")
		// Reloads and new units alone are not news in one line; the details list them.
		eq(t, changedHost(core.HostDiff{Units: []core.UnitChange{{Name: "a.service", Action: "reload"}}}), "Other configuration")
		eq(t, changedHost(core.HostDiff{Closure: &core.ClosureDiff{SizeFrom: 10, SizeTo: 10}}), "Other configuration")
	})
	t.Run("lists home-manager changes per user, and counts them in the line", func(t *testing.T) {
		h := core.HostDiff{
			Host: "pc", Status: "changed",
			HomePackagesAdded:   ss("pablo: ripgrep"),
			HomePackagesRemoved: ss("pablo: htop"),
			HomeProgramsAdded:   ss("anna: starship"),
			HomeFiles:           []core.EtcChange{{Path: "pablo: ~/.config/git/config", Status: "changed"}},
		}
		eq(t, line(h), "anna and pablo's homes: 4 changes")
		eq(t, line(core.HostDiff{Host: "pc", Status: "changed", HomePackagesAdded: ss("pablo: fd")}), "pablo's home: 1 change")
		eq(t, pluck(groups(h), func(g ImpactGroup) string {
			return g.Label + ": " + strings.Join(pluck(g.Items, func(i ImpactItem) string { return i.Kind + " " + i.Text }), ", ")
		}), ss("Home packages: add pablo: ripgrep, del pablo: htop", "Home programs: add anna: starship", "Home files: up pablo: ~/.config/git/config"))
	})
	t.Run("keeps broken and unchanged machines apart from the changes", func(t *testing.T) {
		d := func(host, status string) Impact { return Impact{HostDiff: core.HostDiff{Host: host, Status: status}} }
		s := SplitImpact([]Impact{d("z", "unchanged"), {HostDiff: impactChanged()}, d("b", "error"), d("n", "added"), d("r", "removed")})
		eq(t, pluck(s.Changed, diffHost), ss("n", "ws", "r"))
		eq(t, pluck(s.Broken, diffHost), ss("b"))
		eq(t, pluck(s.Unchanged, diffHost), ss("z"))
	})
	t.Run("measures how far an input moved", func(t *testing.T) {
		rev := func(from, to int64) string {
			return RevDistance(core.InputChange{Name: "n", Status: "updated", FromDate: from, ToDate: to})
		}
		eq(t, rev(0, 9*86400), "")
		eq(t, rev(100, 100+9*86400), "9 days newer")
		eq(t, rev(100+86400, 100), "1 day older")
	})
}

func obj(t *testing.T, s string) any {
	t.Helper()
	var v any
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestSettingsSetHere(t *testing.T) {
	t.Run("lists the leaf settings that change, lists as leaves", func(t *testing.T) {
		before := obj(t, `{"services":{"openssh":{"settings":{"PasswordAuthentication":true}}},"nix":{"gc":{"automatic":true}}}`)
		after := obj(t, `{"services":{"openssh":{"settings":{"PasswordAuthentication":false}},"fail2ban":{"enable":true}},"users":{"pablo":{"keys":["a","b"]}}}`)
		p := func(s string) []string { return strings.Split(s, ".") }
		eq(t, SettingChanges(before, after), []SettingChange{
			{Path: p("nix.gc.automatic"), From: true, HasFrom: true},
			{Path: p("services.fail2ban.enable"), To: true, HasTo: true},
			{Path: p("services.openssh.settings.PasswordAuthentication"), From: true, To: false, HasFrom: true, HasTo: true},
			{Path: p("users.pablo.keys"), To: []any{"a", "b"}, HasTo: true},
		})
		eq(t, len(SettingChanges(obj(t, `{"a":[1]}`), obj(t, `{"a":[1]}`))), 0)
		eq(t, len(SettingChanges(nil, map[string]any{})), 0)
	})
	t.Run("turns an unchanged machine with new settings into a change, in few words", func(t *testing.T) {
		with := func(status string, c ...SettingChange) Impact {
			return WithSettings([]core.HostDiff{{Host: "ws", Status: status}}, map[string][]SettingChange{"ws": c})[0]
		}
		set := func(path string, v any) SettingChange {
			return SettingChange{Path: strings.Split(path, "."), To: v, HasTo: true}
		}
		d := with("unchanged", set("services.fail2ban.enable", true))
		eq(t, d.Status, "changed")
		eq(t, ImpactLine(d), "fail2ban turned on")
		eq(t, ImpactLine(with("unchanged", set("packageOverrides.htop.override.withVimKeys", true))), "packageOverrides.htop.override.withVimKeys = true")
		eq(t, ImpactGroups(d)[0], ImpactGroup{"Settings", []ImpactItem{{"services.fail2ban.enable = true", "Was not set here", "up"}}})
		e := with("changed", SettingChange{Path: []string{"a", "b"}, From: 1, HasFrom: true}, set("nix.gc.dates", "weekly"))
		eq(t, ImpactLine(e), "2 settings changed")
		eq(t, pluck(ImpactGroups(e)[0].Items, itemText), []string{"a.b reset", `nix.gc.dates = "weekly"`})
		eq(t, with("error", set("a", 1)).Status, "error")
	})
	t.Run("shows values the way Nix writes them, shortened", func(t *testing.T) {
		eq(t, NixValue([]any{"a", "b"}), `[ "a" "b" ]`)
		eq(t, len([]rune(NixValue(strings.Repeat("x", 60)))), 48)
	})
}
