package logic

import (
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
)

func TestTokens(t *testing.T) {
	now := at("2026-01-10T12:00:00Z")
	t.Run("offers the three scopes, least access first", func(t *testing.T) {
		eq(t, pluck(Scopes, func(s ScopeChoice) auth.Scope { return s.Value }), []auth.Scope{"read", "edit", "full"})
	})
	t.Run("turns a lifetime into the expiry to send", func(t *testing.T) {
		eq(t, ExpiresAt(0, now).IsZero(), true)
		eq(t, ExpiresAt(30, now), at("2026-02-09T12:00:00Z"))
		eq(t, Lifetimes[0].Days, 0)
	})
	t.Run("describes when a token expires", func(t *testing.T) {
		eq(t, Expiry(time.Time{}, now), "never")
		for when, want := range map[string]string{
			"2026-01-10T11:59:59Z": "expired",
			"2026-01-10T12:00:00Z": "expired",
			"2026-01-10T12:30:00Z": "in 30 min",
			"2026-01-10T17:00:00Z": "in 5 h",
			"2026-02-09T12:00:00Z": "in 30 d",
		} {
			eq(t, Expiry(at(when), now), want)
		}
	})
}
