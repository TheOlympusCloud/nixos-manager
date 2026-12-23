package logic

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func TestBuiltText(t *testing.T) {
	// says which machines the check built, compared with what
	eq(t, BuiltText(core.CheckPass{Base: "abc"}), "no machine changes, so nothing needed building")
	eq(t, BuiltText(core.CheckPass{Base: "abc", Built: []string{"pi"}}), "built pi, the one machine it changes")
	eq(t, BuiltText(core.CheckPass{Base: "abc", Built: []string{"pi", "web"}}), "built the 2 machines it changes: pi, web")
	eq(t, BuiltText(core.CheckPass{Built: []string{"pi", "web"}}), "built every machine (2), as no pushed commit had passed a check")
	// says which machines it only evaluated, when checks do not build
	eq(t, BuiltText(core.CheckPass{Base: "abc", EvaluatedOnly: []string{"hades"}}), "evaluated hades, the one machine it changes, without building it here: each machine builds itself when comin deploys")
	eq(t, BuiltText(core.CheckPass{EvaluatedOnly: []string{"pi", "web"}}), "evaluated every machine (2), as no pushed commit had passed a check, without building them here: each machine builds itself when comin deploys")
}

func TestSummaryLines(t *testing.T) {
	ss := func(s ...string) []string { return s }
	t.Run("lists the builds, failures, reboots and what Nix did", func(t *testing.T) {
		s := core.CheckSummary{Base: "abc", Changed: ss("pi", "web"), Built: ss("web"), Failed: ss("pi"), Reboot: ss("web"), ToBuild: 14, ToFetch: 230, Download: "512.30 MiB", Unpacked: "2101.12 MiB"}
		eq(t, SummaryLines(s), ss("Built: web", "Failed: pi", "Reboot needed: web", "Nix had to build 14 derivations and download 230 paths (512.30 MiB, 2101.12 MiB unpacked)"))
	})
	t.Run("says when no machine changes, and when everything was already built", func(t *testing.T) {
		eq(t, SummaryLines(core.CheckSummary{Base: "abc"}), ss("No machine changes compared with the newest pushed commit that passed a check"))
		eq(t, SummaryLines(core.CheckSummary{Changed: ss("web"), Built: ss("web")}), ss("Built: web (every machine: no pushed commit had passed a check)", "Everything was already in the server’s store"))
	})
	t.Run("names the machines only evaluated, and what a build here would have needed", func(t *testing.T) {
		s := core.CheckSummary{Base: "abc", Changed: ss("hades"), EvaluatedOnly: ss("hades"), ToBuild: 3, ToFetch: 2, Download: "450 MiB", Unpacked: "1.4 GiB"}
		eq(t, SummaryLines(s), ss("Evaluated only, not built here: hades (it builds itself when comin deploys)", "A build here would build 3 derivations and download 2 paths (450 MiB, 1.4 GiB unpacked)"))
	})
	t.Run("names a machine that did not evaluate, without claiming anything was built", func(t *testing.T) {
		eq(t, SummaryLines(core.CheckSummary{Base: "abc", Failed: ss("pi")}), ss("Failed: pi"))
	})
}

func TestChecksOfACommit(t *testing.T) {
	const sha = "abcdef0123456789abcdef0123456789abcdef01"
	job := func(id, kind, commit string) core.JobInfo {
		return core.JobInfo{ID: id, Kind: kind, State: "passed", Commit: commit}
	}
	t.Run("names the commit and where it was pushed", func(t *testing.T) {
		j := job("j1", "check", sha)
		eq(t, JobTitle(j), "Commit abcdef0")
		j.Branch = "main"
		eq(t, JobTitle(j), "Commit abcdef0 on main")
		eq(t, JobTitle(job("j7", "check", "")), "Checks j7")
		eq(t, JobTitle(job("j8", "update", "")), "Update inputs j8")
		iso := job("j9", "iso", "")
		iso.Host = "pc"
		eq(t, JobTitle(iso), "Installer ISO of pc")
	})
	t.Run("finds the newest check of a commit", func(t *testing.T) {
		jobs := []core.JobInfo{job("j9", "update", ""), job("j8", "check", sha), job("j3", "check", sha), job("j2", "check", "")}
		eq(t, CheckOf(jobs, sha).ID, "j8")
		eq(t, CheckOf(jobs, "other"), (*core.JobInfo)(nil))
		eq(t, CheckOf(jobs, ""), (*core.JobInfo)(nil))
	})
	t.Run("compares a commit with the last checked one, not with what is pushed", func(t *testing.T) {
		s := core.CheckSummary{Changed: []string{"web"}, Built: []string{"web"}}
		eq(t, SummaryLines(s, true)[0], "Built: web (every machine: no commit before it passed a check)")
		eq(t, SummaryLines(core.CheckSummary{Base: "abc"}, true), []string{"No machine changes compared with the last checked commit before it"})
	})
}
