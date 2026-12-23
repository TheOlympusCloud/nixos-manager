package logic

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func selfStatus(change ...func(*core.SelfUpdateStatus)) *core.SelfUpdateStatus {
	s := &core.SelfUpdateStatus{Version: "5345632", Installs: true}
	for _, f := range change {
		f(s)
	}
	return s
}

func TestSelfUpdate(t *testing.T) {
	run := func(state string) func(*core.SelfUpdateStatus) {
		return func(s *core.SelfUpdateStatus) { s.Run = &core.SelfUpdateRun{State: state} }
	}
	behind := func(n int) func(*core.SelfUpdateStatus) {
		return func(s *core.SelfUpdateStatus) { s.Behind = n }
	}
	noGitHub := func(s *core.SelfUpdateStatus) { s.Error = "cannot reach GitHub" }
	newer := func(s *core.SelfUpdateStatus) { s.Version = "abcdef0" }
	none := (*Notice)(nil)
	t.Run("says nothing while up to date, before the first answer, or when GitHub could not tell", func(t *testing.T) {
		eq(t, NoticeOf(nil), none)
		eq(t, NoticeOf(selfStatus()), none)
		eq(t, NoticeOf(selfStatus(run("done"))), none)
		eq(t, NoticeOf(selfStatus(noGitHub)), none)
	})
	t.Run("offers a new version with a button where the host installs it, else tells how", func(t *testing.T) {
		eq(t, NoticeOf(selfStatus(behind(1))), &Notice{"accent", "A new version of nixos-manager is available: 1 commit since 5345632.", "update"})
		n := NoticeOf(selfStatus(behind(3), func(s *core.SelfUpdateStatus) { s.Installs = false }))
		eq(t, n.Action, "howto")
		has(t, n.Text, "3 commits")
		eq(t, NoticeOf(selfStatus(behind(1), run("done"))).Action, "update") // main moved on since the last update
	})
	t.Run("follows an update to its end, even after the new version took over", func(t *testing.T) {
		for _, state := range []string{"requested", "fetching", "building", "checking", "reverting"} {
			s := selfStatus(newer, behind(1), run(state))
			eq(t, UnderWay(s), true)
			n := NoticeOf(s) // no button until the host is content with it
			eq(t, []string{n.Tone, n.Action}, []string{"busy", ""})
			starts(t, n.Text, "Updating nixos-manager: ")
		}
		done := selfStatus(newer, run("done"))
		eq(t, UnderWay(done), false)
		eq(t, NoticeOf(done), none)
	})
	t.Run("says that an update failed until this server is up to date some other way", func(t *testing.T) {
		n := NoticeOf(selfStatus(behind(2), run("failed")))
		eq(t, []string{n.Tone, n.Action}, []string{"err", "update"})
		has(t, n.Text, "still runs 5345632")
		n = NoticeOf(selfStatus(noGitHub, run("failed")))
		eq(t, []string{n.Tone, n.Action}, []string{"err", "update"})
		eq(t, NoticeOf(selfStatus(run("failed"))), none)
	})
}
