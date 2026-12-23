package logic

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFormats(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct{ got, want string }{
		{FirstLine("error: undefined variable 'x'\n  at flake.nix"), "undefined variable 'x'"},
		{Plural(1, "machine"), "1 machine"},
		{Plural(0, "machine"), "0 machines"},
		{Plural(2, "dependency", "dependencies"), "2 dependencies"},
		{Bytes(512), "512 B"},
		{Bytes(1536), "1.5 KiB"},
		{Bytes(3 << 30), "3.00 GiB"},
		{SignedBytes(-12 << 10), "−12.0 KiB"},
		{SignedBytes(0), "0 B"},
		{Ago(now.Add(-30*time.Second), now), "just now"},
		{Ago(now.Add(-3*24*time.Hour), now), "3 d ago"},
		{Ago(now.Add(-70*24*time.Hour), now), "2 months ago"},
		{Ago(time.Time{}, now), ""},
		{AgoISO("2026-12-23T11:00:00Z", now), "1 h ago"},
		{AgoISO("yesterday", now), "yesterday"},
		{Dir("a/b/c.nix"), "a/b"},
		{Dir("flake.nix"), ""},
		{Base("a/b/c.nix"), "c.nix"},
		{List([]string{"a", "b", "c", "d"}), "a, b and 2 more"},
	} {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
	if !Same([]any{json.Number("22")}, []int{22}) || Same("22", 22) {
		t.Error("Same compares values by what they are, not by their Go type")
	}
	if Within("hosts/pi2", "hosts/pi") || !Within("hosts/pi/a.nix", "hosts/pi") {
		t.Error("Within compares whole names")
	}
}
