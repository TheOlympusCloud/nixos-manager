package logic

import (
	"slices"
	"testing"
)

func essentialItem(option string) Essential {
	for _, g := range Essentials {
		for _, i := range g.Items {
			if i.Option == option {
				return i
			}
		}
	}
	return Essential{}
}

func TestEssentialOptions(t *testing.T) {
	eq(t, len(EssentialOptions) <= 40, true)
	eq(t, len(slices.Compact(slices.Sorted(slices.Values(EssentialOptions)))), len(EssentialOptions))
	// Dependencies point at options of the page.
	for _, o := range EssentialOptions {
		if when := essentialItem(o).When; when != "" {
			eq(t, slices.Contains(EssentialOptions, when), true)
		}
	}
}

func TestEssentialChecks(t *testing.T) {
	locale := essentialItem("i18n.defaultLocale").Check
	eq(t, locale("en_US.UTF-8"), "")
	eq(t, locale("english"), "")
	eq(t, locale("en US") != "", true)
	eq(t, TimeZones()[0], "UTC")
	if len(TimeZones()) == 1 {
		t.Skip("no zone database here")
	}
	zone := essentialItem("time.timeZone").Check
	eq(t, zone("Europe/Madrid"), "")
	eq(t, zone("Mars/Olympus") != "", true)
}

func TestRetention(t *testing.T) {
	days, ok := RetentionDays("--delete-older-than 14d")
	eq(t, []any{days, ok}, []any{14, true})
	_, ok = RetentionDays("--max-freed 1G")
	eq(t, ok, false)
	_, ok = RetentionDays(nil)
	eq(t, ok, false)
	eq(t, WithRetention("--delete-older-than 14d", 30), "--delete-older-than 30d")
	eq(t, WithRetention("--max-freed 1G", 7), "--max-freed 1G --delete-older-than 7d")
	eq(t, WithRetention("", 7), "--delete-older-than 7d")
}
