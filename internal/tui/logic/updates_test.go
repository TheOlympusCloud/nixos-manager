package logic

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func TestScheduledUpdates(t *testing.T) {
	up := func(state string, change ...func(*core.Update)) core.Update {
		u := core.Update{State: state, Scheduled: true, Started: at("2026-11-23T04:00:00Z"), Branch: "main"}
		for _, f := range change {
			f(&u)
		}
		return u
	}
	sum := func(s core.CheckSummary) func(*core.Update) { return func(u *core.Update) { u.Summary = &s } }
	pi := []string{"pi"}
	t.Run("lists every day, then Monday to Sunday with their Go weekday numbers", func(t *testing.T) {
		eq(t, pluck(ScheduleDays, func(d ScheduleDay) int { return d.Value }), []int{-1, 1, 2, 3, 4, 5, 6, 0})
		eq(t, ScheduleDays[7].Label, "Every Sunday")
	})
	t.Run("says when the schedule runs, in the server time zone", func(t *testing.T) {
		eq(t, ScheduleText(core.UpdateSchedule{Day: 1, Hour: 4}, "CET"), "Off")
		eq(t, ScheduleText(core.UpdateSchedule{Enabled: true, Day: 1, Hour: 4}, "CET"), "Every Monday at 04:00 (CET)")
		eq(t, ScheduleText(core.UpdateSchedule{Enabled: true, Day: -1, Hour: 23}, ""), "Every day at 23:00")
		eq(t, HourText(0), "00:00")
	})
	t.Run("says where the update stands", func(t *testing.T) {
		eq(t, UpdateLine(up("ready", sum(core.CheckSummary{Changed: pi, Built: []string{"pi", "web"}}))), UpdateSummary{"ok", "Ready to merge into main", "Passed its check, which built 2 machines: pi, web."})
		eq(t, UpdateLine(up("ready", sum(core.CheckSummary{Base: "abc", Changed: pi, EvaluatedOnly: pi}))).Detail, "Passed its check, which evaluated 1 machine without building it here: pi.")
		moved := UpdateLine(up("ready"), true)
		eq(t, []string{moved.Tone, moved.Title}, []string{"bad", "main moved on since this update"})
		eq(t, UpdateLine(up("failed", sum(core.CheckSummary{Changed: pi, Failed: pi}))).Detail, "pi does not build with it. The log says why.")
		eq(t, UpdateLine(up("error", func(u *core.Update) { u.Error = "no remote is configured" })), UpdateSummary{"bad", "The update could not run", "no remote is configured"})
		eq(t, UpdateLine(up("updating", func(u *core.Update) { u.Branch = "" })).Detail, "nix flake update, on top of the fleet branch as it is on the remote.")
		eq(t, UpdateLine(up("current")).Title, "Every input is up to date")
		checking, failed := up("checking"), up("failed")
		eq(t, UpdateBusy(&checking), true)
		eq(t, UpdateBusy(&failed), false)
		eq(t, UpdateBusy(nil), false)
	})
}
