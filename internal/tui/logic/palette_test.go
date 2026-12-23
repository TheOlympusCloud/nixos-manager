package logic

import "testing"

func TestFuzzy(t *testing.T) {
	t.Run("matches subsequences and rejects the rest", func(t *testing.T) {
		eq(t, Fuzzy("hsrv", "homeserver").Hits, []int{0, 4, 6, 7})
		eq(t, Fuzzy("xyz", "homeserver"), (*Match)(nil))
		eq(t, Fuzzy("", "anything"), &Match{})
	})
	t.Run("ranks prefixes over word starts over scattered letters", func(t *testing.T) {
		s := func(q, text string) float64 { return Fuzzy(q, text).Score }
		eq(t, s("fire", "firefox") > s("fire", "networking.firewall.enable"), true)
		eq(t, s("fire", "networking.firewall.enable") > s("fire", "xfirex"), true)
		eq(t, s("ssh", "services.openssh.enable") > s("soe", "services.openssh.enable"), true)
		eq(t, s("soe", "services.openssh.enable") > 0, true)
	})
	t.Run("prefers word starts for scattered letters", func(t *testing.T) {
		eq(t, Fuzzy("nfe", "networking.firewall.enable").Hits, []int{0, 11, 20})
	})
}

func TestHighlight(t *testing.T) {
	eq(t, Highlight("firefox", []int{0, 1, 4}), []Run{{"fi", true}, {"re", false}, {"f", true}, {"ox", false}})
}

func TestRank(t *testing.T) {
	items := []Candidate{
		{ID: "m:pi", Group: "Machines", Label: "pi"},
		{ID: "m:ws", Group: "Machines", Label: "workstation"},
		{ID: "p:fx", Group: "Packages", Label: "firefox", Keywords: "web browser"},
		{ID: "p:ff", Group: "Packages", Label: "ffmpeg"},
		{ID: "v:fl", Group: "Views", Label: "Fleet"},
	}
	ids := func(rs []Ranked) []string { return pluck(rs, func(r Ranked) string { return r.ID }) }
	t.Run("orders by group, then score, and caps each group", func(t *testing.T) {
		eq(t, ids(Rank(items, "f", []string{"Views", "Packages", "Machines"}, map[string]int{"Packages": 1})), []string{"v:fl", "p:ff"})
		eq(t, ids(Rank(items, "ws", []string{"Machines"})), []string{"m:ws"})
	})
	t.Run("matches keywords below labels, at word starts only, without highlights", func(t *testing.T) {
		r := Rank(items, "browser", []string{"Packages"})
		eq(t, ids(r), []string{"p:fx"})
		eq(t, len(r[0].Match.Hits), 0)
		eq(t, len(Rank(items, "rowser", []string{"Packages"})), 0)
		eq(t, len(Rank(items, "wbr", []string{"Packages"})), 0)
	})
}
