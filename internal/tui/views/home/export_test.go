package home

import (
	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/options"
)

var EntryProblem = entryProblem

// Pick is what picking a package in a home's Add packages does.
func Pick(v app.View, target, attr string) {
	hit := core.PackageResult{Attr: attr}
	switch v := v.(type) {
	case *tab:
		v.picker(target, v.user).Pick(hit)
	case *page:
		v.picker(target, "").Pick(hit)
	}
}

// OptionsOf is what the drawer with a user's options looks through.
func OptionsOf(v app.View, query, selected string) *options.Browser {
	t := v.(*tab)
	return t.browser(t.host, query, selected, scope(t.user))
}
