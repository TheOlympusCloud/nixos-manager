package logic

import (
	"fmt"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// ScheduleDay is a day the update can run on: -1 every day, else 0 (Sunday) to 6.
type ScheduleDay struct {
	Value int
	Label string
}

// ScheduleDays are the schedule's days, Monday first.
var ScheduleDays = []ScheduleDay{
	{-1, "Every day"},
	{1, "Every Monday"}, {2, "Every Tuesday"}, {3, "Every Wednesday"}, {4, "Every Thursday"},
	{5, "Every Friday"}, {6, "Every Saturday"}, {0, "Every Sunday"},
}

// HourText is "04:00".
func HourText(h int) string { return fmt.Sprintf("%02d:00", h) }

// ScheduleText is "Every Monday at 04:00 (CET)", or "Off".
func ScheduleText(s core.UpdateSchedule, zone string) string {
	if !s.Enabled {
		return "Off"
	}
	day := "Every day"
	for _, d := range ScheduleDays {
		if d.Value == s.Day {
			day = d.Label
		}
	}
	text := day + " at " + HourText(s.Hour)
	if zone != "" {
		text += " (" + zone + ")"
	}
	return text
}

// UpdateSummary is how the latest update reads; Tone is ok, busy, bad or muted.
type UpdateSummary struct{ Tone, Title, Detail string }

// UpdateLine is what the latest update's state says, given whether its branch moved on since.
func UpdateLine(u core.Update, outdated ...bool) UpdateSummary {
	branch := u.Branch
	if branch == "" {
		branch = "the fleet branch"
	}
	var failed, built, evaluated []string
	if s := u.Summary; s != nil {
		failed, built, evaluated = s.Failed, s.Built, s.EvaluatedOnly
	}
	switch u.State {
	case "updating":
		return UpdateSummary{"busy", "Updating the inputs…", "nix flake update, on top of " + branch + " as it is on the remote."}
	case "checking":
		return UpdateSummary{"busy", "Checking the update…", "nix flake check, then a dry build (a build, with checks.build = true) of every machine it changes."}
	case "ready":
		if len(outdated) > 0 && outdated[0] {
			return UpdateSummary{"bad", branch + " moved on since this update", "Update again to make one on top of it."}
		}
		detail := "Passed its check; no machine had to be built."
		if n := len(built); n > 0 {
			detail = fmt.Sprintf("Passed its check, which built %s: %s.", Plural(n, "machine"), strings.Join(built, ", "))
		} else if n := len(evaluated); n > 0 {
			it := "them"
			if n == 1 {
				it = "it"
			}
			detail = fmt.Sprintf("Passed its check, which evaluated %s without building %s here: %s.", Plural(n, "machine"), it, strings.Join(evaluated, ", "))
		}
		return UpdateSummary{"ok", "Ready to merge into " + branch, detail}
	case "failed":
		detail := "The log says why."
		if len(failed) > 0 {
			does := "do"
			if len(failed) == 1 {
				does = "does"
			}
			detail = fmt.Sprintf("%s %s not build with it. The log says why.", strings.Join(failed, ", "), does)
		}
		return UpdateSummary{"bad", "The update failed its check", detail}
	case "current":
		return UpdateSummary{"ok", "Every input is up to date", "Nothing moved, so there is nothing to merge."}
	case "error":
		return UpdateSummary{"bad", "The update could not run", u.Error}
	case "merged":
		return UpdateSummary{"ok", "Merged into " + branch, "comin deploys it to the machines it changes."}
	case "discarded":
		return UpdateSummary{"muted", "Discarded", "Its branch stays until the next update replaces it."}
	}
	return UpdateSummary{}
}

// UpdateBusy says whether the update is being made or checked.
func UpdateBusy(u *core.Update) bool {
	return u != nil && (u.State == "updating" || u.State == "checking")
}
