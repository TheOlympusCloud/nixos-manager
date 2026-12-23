package logic

import (
	"fmt"
	"math"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
)

// ScopeChoice is a scope a token can have, in words.
type ScopeChoice struct {
	Value       auth.Scope
	Label, Hint string
}

// Scopes is what a token may do; each scope includes the ones before it.
var Scopes = []ScopeChoice{
	{auth.ScopeRead, "Read only", "Look at files, history, the fleet, checks and deployments. Changes nothing."},
	{auth.ScopeEdit, "Edit, no push", "Also edit files, run checks, commit, branch and pull. Cannot push, so nothing reaches the machines."},
	{auth.ScopeFull, "Full", "Also push, which deploys to the machines."},
}

// Lifetime is how long a new token lasts; 0 days is for ever.
type Lifetime struct {
	Days  int
	Label string
}

// Lifetimes are the ones offered.
var Lifetimes = []Lifetime{{0, "Never expires"}, {7, "7 days"}, {30, "30 days"}, {90, "90 days"}, {365, "1 year"}}

// ExpiresAt is the expiry to send for a lifetime in days; zero when it never expires.
func ExpiresAt(days int, now time.Time) time.Time {
	if days <= 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(days) * 24 * time.Hour).UTC()
}

// Expiry is when a token expires: "never", "expired", or "in 3 d".
func Expiry(t, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	s := t.Sub(now).Seconds()
	switch {
	case s <= 0:
		return "expired"
	case s < 3600:
		return fmt.Sprintf("in %.0f min", math.Ceil(s/60))
	case s < 86400:
		return fmt.Sprintf("in %.0f h", math.Ceil(s/3600))
	}
	return fmt.Sprintf("in %.0f d", math.Ceil(s/86400))
}
