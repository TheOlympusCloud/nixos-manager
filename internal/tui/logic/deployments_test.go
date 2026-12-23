package logic

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func starts(t *testing.T, got, want string) {
	t.Helper()
	if !strings.HasPrefix(got, want) {
		t.Errorf("got %q, want it to start with %q", got, want)
	}
}

func has(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("got %q, want it to contain %q", got, want)
	}
}

func at(s string) time.Time {
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return v
}

func pluck[T, U any](xs []T, f func(T) U) []U {
	out := []U{}
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

func depCommit(sha string, subject ...string) core.Commit {
	s := sha
	if len(subject) > 0 {
		s = subject[0]
	}
	return core.Commit{SHA: sha, Short: Short(sha), Author: "Pablo", Email: "p@x", Date: "2026-11-19T10:00:00Z", Subject: s}
}

func machine(host string, extra ...func(*core.MachineDeployment)) core.MachineDeployment {
	m := core.MachineDeployment{Host: host, State: "current", Branch: "main", Main: "main", Testing: "testing-" + host, SilentAfter: 2, StalledAfter: 3, Heartbeats: true}
	for _, f := range extra {
		f(&m)
	}
	return m
}

var depNow = at("2026-11-19T12:00:00Z")

func overview() core.DeployOverview {
	return core.DeployOverview{
		Reporting: true,
		Branch:    "main",
		Commits:   []core.Commit{depCommit("c3"), depCommit("c2"), depCommit("c1")},
		Machines: []core.MachineDeployment{
			machine("web", func(m *core.MachineDeployment) { m.Commit = "c3" }),
			machine("nas", func(m *core.MachineDeployment) {
				m.State, m.Commit, m.Behind, m.BehindSince = "behind", "c2", 1, at("2026-11-19T11:50:00Z")
			}),
			machine("pi", func(m *core.MachineDeployment) { m.Branch, m.Commit = "testing-pi", "tp" }),
			machine("old", func(m *core.MachineDeployment) {
				m.State, m.Silent, m.SilentAfter, m.Heartbeats, m.Commit, m.Behind, m.LastSeen = "behind", true, 168, false, "c0", 3, at("2026-11-09T12:00:00Z")
			}),
			machine("laptop", func(m *core.MachineDeployment) {
				m.State, m.Failure = "failed", &core.DeployReport{Commit: "c3", Phase: "build", Status: "failed", Error: "boom"}
			}),
			machine("new", func(m *core.MachineDeployment) { m.State = "never" }),
		},
	}
}

func hostOf(m core.MachineDeployment) string { return m.Host }

func TestDeployments(t *testing.T) {
	ov := overview()
	t.Run("places each machine at the commit it runs", func(t *testing.T) {
		r := Rollout(ov)
		eq(t, pluck(r.Rows, func(row RolloutRow) string { return fmt.Sprint(row.Commit.SHA, pluck(row.Machines, hostOf)) }), []string{"c3[web]", "c2[nas]", "c1[]"})
		eq(t, pluck(r.Testing, hostOf), []string{"pi"})
		eq(t, pluck(r.Older, hostOf), []string{"old", "laptop"})
		eq(t, pluck(r.Waiting, hostOf), []string{"new"})
	})
	t.Run("counts the reporting machines on the branch that run its last commit", func(t *testing.T) {
		eq(t, Progress(ov), RolloutCount{&ov.Commits[0], 1, 4})
		empty := ov
		empty.Commits = nil
		eq(t, Progress(empty), RolloutCount{nil, 0, 4})
	})
	t.Run("polls quickly only while a recent commit is rolling out", func(t *testing.T) {
		eq(t, RollingOut(&ov, depNow), true)
		eq(t, PollInterval(&ov, depNow), 5*time.Second)
		later := depNow.Add(2 * time.Hour)
		eq(t, RollingOut(&ov, later), false)
		eq(t, PollInterval(&ov, later), 15*time.Second)
		one := ov
		one.Machines = []core.MachineDeployment{machine("web", func(m *core.MachineDeployment) { m.Commit = "c3" })}
		eq(t, PollInterval(&one, depNow), time.Minute)
		eq(t, PollInterval(nil, depNow), time.Minute)
	})
	t.Run("words each state", func(t *testing.T) {
		eq(t, pluck(ov.Machines, StateLabel), []string{"Up to date", "Pending, 1 behind", "Up to date", "Pending, 3 behind", "Build failed", "Not reporting"})
		eq(t, StateLabel(machine("box", func(m *core.MachineDeployment) { m.State, m.LastSeen = "never", at("2026-11-19T11:59:00Z") })), "No deployment yet")
		eq(t, StateDetail(ov.Machines[1]), "1 commit behind main; comin should pick it up within minutes, or once the machine is back on, and builds before it switches.")
		eq(t, StateDetail(ov.Machines[2]), "Runs the last commit of testing-pi.")
		eq(t, StateDetail(ov.Machines[4]), "comin could not build c3.")
		// comin could not evaluate it: the report script asks comin status (light mode's typos past parsing).
		e := machine("pi", func(m *core.MachineDeployment) {
			m.State, m.Failure = "failed", &core.DeployReport{Commit: "c4c4c4c4", Phase: "eval", Status: "failed"}
		})
		eq(t, []string{StateLabel(e), StateDetail(e), FailedStep(e.Failure.Phase)}, []string{"Evaluation failed", "comin could not evaluate c4c4c4c.", "Evaluation"})
		eq(t, []string{FailedStep("build"), FailedStep("deploy")}, []string{"Build", "Switch"})
	})
	t.Run("words a stalled machine and a superseded report", func(t *testing.T) {
		stalled := machine("ares", func(m *core.MachineDeployment) {
			m.State, m.Commit, m.Target, m.Behind, m.StalledAfter = "stalled", "c0c0c0c0", "e806fd3e", 2, 3
		})
		eq(t, []string{StateLabel(stalled), TileOf(stalled), StateTone[stalled.State]}, []string{"Stalled, 2 behind", "behind", "warn"})
		eq(t, StateDetail(stalled), "Sends heartbeats, but has reported nothing about e806fd3, the last commit of main, for over 3 hours: comin may have dropped it. Restart comin there (systemctl restart comin), or push a new commit.")
		eq(t, SortRank(stalled) < SortRank(machine("nas", func(m *core.MachineDeployment) { m.State = "behind" })), true)
		var got []string
		for _, r := range [][2]string{{"build", "superseded"}, {"deploy", "superseded"}, {"deploy", "done"}, {"deploy", "failed"}, {"build", "already built"}, {"eval", "failed"}} {
			got = append(got, ReportText(core.DeployReport{Commit: "a", Phase: r[0], Status: r[1]}))
		}
		eq(t, got, []string{"build cancelled for a newer commit", "deploy cancelled for a newer commit", "deployed", "deploy failed", "build already built", "evaluation failed"})
	})
	t.Run("says how long a machine has been silent", func(t *testing.T) {
		eq(t, SilenceDetail(ov.Machines[3], depNow), "No report for 10 d, more than the 168 hours it may stay silent: it may be off, comin or its report timer may have stopped, or it cannot reach this console.")
		starts(t, SilenceDetail(machine("pi", func(m *core.MachineDeployment) { m.Silent, m.LastSeen = true, at("2026-11-19T09:00:00Z") }), depNow), "No report for 3 h, more than the 2 hours it may stay silent")
	})
	t.Run("sorts and counts silent machines apart", func(t *testing.T) {
		quiet := machine("quiet", func(m *core.MachineDeployment) { m.Silent = true }) // up to date, but gone quiet
		all := append(slices.Clone(ov.Machines), quiet)
		eq(t, pluck(all, TileOf), []string{"current", "behind", "current", "silent", "failed", "silent", "silent"})
		slices.SortStableFunc(all, func(a, b core.MachineDeployment) int {
			return cmp.Or(SortRank(a)-SortRank(b), localeCompare(a.Host, b.Host))
		})
		eq(t, pluck(all, hostOf), []string{"laptop", "old", "quiet", "nas", "new", "pi", "web"})
	})
	t.Run("asks before forgetting a machine", func(t *testing.T) {
		r := core.DeployReport{Commit: "c1", Phase: "deploy", Status: "done"}
		m := machine("oldpi", func(m *core.MachineDeployment) { m.Reports = []core.DeployReport{r} })
		eq(t, ForgetQuestion(m), "Delete the deployment report of oldpi? If it still runs comin and reports again, it comes back.")
		m.Reports = []core.DeployReport{r, r}
		starts(t, ForgetQuestion(m), "Delete the 2 deployment reports of oldpi?")
	})
	t.Run("cuts long errors", func(t *testing.T) {
		eq(t, Excerpt("a\nb\nc\nd\ne"), "a\nb\nc\nd")
		eq(t, len([]rune(Excerpt(strings.Repeat("x", 500)))), 361)
		eq(t, Excerpt(""), "")
		// The report has a dozen lines of the build before the error: show the lines around it.
		var build []string
		for i := range 12 {
			build = append(build, fmt.Sprintf("cc %d", i))
		}
		full := append(slices.Clone(build), "error: builder for 'x' failed", "error: 1 dependency")
		eq(t, Excerpt(strings.Join(full, "\n")), "cc 10\ncc 11\nerror: builder for 'x' failed\nerror: 1 dependency")
		snippet := append(slices.Clone(build), "Activation script snippet 'agenix' failed (1)", "", "failed units on this machine: old.service", "", "exit status 2")
		eq(t, Excerpt(strings.Join(snippet, "\n")), "cc 10\ncc 11\nActivation script snippet 'agenix' failed (1)\n")
	})
	t.Run("says how what a machine runs differs from its commit", func(t *testing.T) {
		drift := func(d string) string {
			return DriftDetail(machine("pi", func(m *core.MachineDeployment) { m.Drift, m.Commit = d, "c3abcdef" }))
		}
		eq(t, drift("manual"), "Runs a system that no deployment made: not what c3abcde builds, and not what it boots into from comin. Someone ran nixos-rebuild there, or rolled back; the next commit that changes it replaces it.")
		starts(t, drift("unfinished"), "Did not finish switching")
		starts(t, drift("restart"), "c3abcde is installed and runs from the next start")
		eq(t, DriftDetail(machine("pi")), "")
	})
	t.Run("lists the machines still on the shared token", func(t *testing.T) {
		on := func(m *core.MachineDeployment) { m.SharedToken = true }
		shared := ov
		shared.SharedToken = true
		shared.Machines = []core.MachineDeployment{machine("pi", on), machine("nas"), machine("box", on)}
		eq(t, OnSharedToken(&shared), []string{"box", "pi"})
		eq(t, len(OnSharedToken(&ov)), 0)
	})
	t.Run("writes the setup lines", func(t *testing.T) {
		eq(t, URLLine("http://manager.lan:8080"), `fleet.deployReport.url = "http://manager.lan:8080";`)
		eq(t, InstallCommand("nxh_ABC", "pi"), "echo 'nxh_ABC' | ssh root@pi 'install -D -m 600 /dev/stdin /var/lib/nixos-manager-report/token'")
		eq(t, LocalOnly("localhost"), true)
		eq(t, LocalOnly("nixmgr.home.lan"), false)
	})
	t.Run("finds the machine a branch tries changes on", func(t *testing.T) {
		eq(t, TrialOf(&ov, "testing-pi").Host, "pi")
		eq(t, TrialOf(&ov, "main"), (*core.MachineDeployment)(nil))
		eq(t, TrialOf(nil, "testing-pi"), (*core.MachineDeployment)(nil))
	})
	t.Run("offers a trial on the machines the check built, from the branch their comin follows", func(t *testing.T) {
		fleet := ov
		fleet.Machines = []core.MachineDeployment{
			machine("web"),
			machine("nas", func(m *core.MachineDeployment) { m.Main = "stable" }),
			machine("pi", func(m *core.MachineDeployment) { m.Testing = "" }),
			machine("db"),
		}
		eq(t, pluck(TryTargets(&fleet, "main", []string{"web", "nas", "pi"}), hostOf), []string{"web"})
		eq(t, pluck(TryTargets(&fleet, "stable", []string{"web", "nas"}), hostOf), []string{"nas"})
		eq(t, len(TryTargets(&fleet, "main", nil)), 0)
		eq(t, len(TryTargets(nil, "main", []string{"web"})), 0)
	})
	t.Run("rolls a failed machine back with the commits since its last deployment", func(t *testing.T) {
		failure := core.DeployReport{Commit: "c3c3c3c3", Phase: "build", Status: "failed"}
		one := machine("laptop", func(m *core.MachineDeployment) {
			m.State, m.Commit, m.Failure, m.Culprits = "failed", "c2c2c2c2", &failure, []core.Commit{depCommit("c3c3c3c3", "enable foo")}
		})
		eq(t, RollbackOf(one), &Rollback{
			Label:    "Revert the commit that broke laptop",
			Question: "laptop failed to build c3c3c3c “enable foo”, the only commit since c2c2c2c, which it runs. This stages the opposite of that commit, runs the checks, and then you commit and push it: every machine it changed gets the revert.",
			Message:  "Revert \"enable foo\"\n\nThis reverts commit c3c3c3c3.",
			Rev:      "c3c3c3c3",
			Since:    "c2c2c2c2",
		})
		three := one
		deploy := failure
		deploy.Phase = "deploy"
		three.Failure = &deploy
		three.Culprits = []core.Commit{depCommit("c5c5c5c5", "e"), depCommit("c4c4c4c4", "d"), depCommit("c3c3c3c3", "c")}
		r := RollbackOf(three)
		eq(t, r.Label, "Revert the 3 commits since laptop last deployed")
		eq(t, r.Question, "laptop failed to switch to c5c5c5c after 3 commits since c2c2c2c, which it runs. Any of them may have broken it, so this stages the opposite of all 3 as one change, runs the checks, and then you commit and push it. To keep some, revert only the one at fault from History instead.")
		eq(t, r.List, "c5c5c5c e\nc4c4c4c d\nc3c3c3c c")
		eq(t, r.Message, "Revert the 3 commits that broke laptop\n\nThis reverts commits c5c5c5c5, c4c4c4c4, c3c3c3c3.")
		eq(t, []string{r.Rev, r.Since}, []string{"c5c5c5c5", "c2c2c2c2"})
		// Light mode: nothing is checked here before the commit.
		eq(t, RollbackOf(one, true).Question, "laptop failed to build c3c3c3c “enable foo”, the only commit since c2c2c2c, which it runs. This stages the opposite of that commit, then you commit and push it: every machine it changed gets the revert.")
		eq(t, RollbackOf(machine("web", func(m *core.MachineDeployment) { m.Commit = "c3" })), (*Rollback)(nil))
		none := one
		none.Culprits = nil
		eq(t, RollbackOf(none), (*Rollback)(nil))
	})
	t.Run("says what Update the report module did and what is left", func(t *testing.T) {
		eq(t, ReportUpdateText(core.ReportModuleUpdate{
			Files:        []string{"modules/report-deployment.sh", "modules/report-deployments.nix"},
			Machines:     []string{"web"},
			URL:          "http://manager:8080",
			Addressed:    []string{"quiet", "web"},
			ByHand:       []string{"own", "old"},
			NotEvaluated: []string{"broken"},
		}), "Wrote modules/report-deployment.sh and modules/report-deployments.nix. web loads it now, from a custom.nix next to its managed.json. quiet and web report to http://manager:8080 now, set in their managed.json. own and old need a file of yours changed: an import of modules/report-deployments.nix, or fleet.deployReport.url. broken did not evaluate: update again once it does. Commit and push it: comin deploys it on every machine.")
		eq(t, ReportUpdateText(core.ReportModuleUpdate{URL: "http://manager:8080"}), "The report module was already this release’s.")
		has(t, ReportUpdateText(core.ReportModuleUpdate{}), "set fleet.deployReport.url as Deployments → Setup shows")
	})
}

func deploying(extra ...func(*core.Progress)) *core.Progress {
	p := &core.Progress{
		ProgressIn: core.ProgressIn{Built: 12, ToBuild: 40, Fetched: 9, ToFetch: 310, Item: "psysonic-1.2"},
		Commit:     "c3", Step: "build", Percent: 30, Started: at("2026-11-19T11:57:00Z"), At: at("2026-11-19T11:59:58Z"),
	}
	for _, f := range extra {
		f(p)
	}
	return p
}

func TestDeploymentsUnderWay(t *testing.T) {
	recent := func(m *core.MachineDeployment) {
		m.Behind, m.BehindSince, m.Target = 1, at("2026-11-19T11:55:00Z"), "c3"
	}
	behind := func(host string, extra ...func(*core.MachineDeployment)) core.MachineDeployment {
		return machine(host, append([]func(*core.MachineDeployment){func(m *core.MachineDeployment) { m.State, m.Commit = "behind", "c2" }, recent}, extra...)...)
	}
	sends := func(p *core.Progress) func(*core.MachineDeployment) {
		return func(m *core.MachineDeployment) { m.SendsProgress, m.Progress = true, p }
	}
	rolling := overview()
	rolling.Machines = []core.MachineDeployment{
		machine("web", func(m *core.MachineDeployment) {
			m.Commit, m.Target, m.DeployedAt = "c3", "c3", at("2026-11-19T11:58:00Z")
		}),
		behind("nas", sends(nil)),
		behind("hades", sends(deploying())),
		behind("ares", sends(deploying(func(p *core.Progress) { p.Step, p.Percent = "deploy", 90 }))),
		behind("old"),
		machine("laptop", func(m *core.MachineDeployment) {
			m.State, m.Target, m.Failure = "failed", "c3", &core.DeployReport{At: at("2026-11-19T11:59:00Z"), Commit: "c3", Phase: "build", Status: "failed"}
		}),
		behind("off", func(m *core.MachineDeployment) { m.Silent = true }),
		machine("settled", func(m *core.MachineDeployment) {
			m.Commit, m.Target, m.DeployedAt = "c3", "c3", at("2026-11-18T09:00:00Z")
		}),
	}
	host := func(r SlideRow) string { return r.M.Host }

	t.Run("lists the machines of a rollout, the nearest to its end first, with what is left", func(t *testing.T) {
		eq(t, pluck(DeploySlide(&rolling, depNow), func(r SlideRow) string { return fmt.Sprintf("%s %s %d %s", r.M.Host, r.State, r.Percent, r.Label) }), []string{
			"ares running 90 10% left",
			"hades running 30 70% left",
			"nas waiting 0 Waiting",
			"old waiting 0 No live progress",
			"laptop failed 0 Build failed",
			"web done 100 Done",
		})
	})
	t.Run("says what each machine does", func(t *testing.T) {
		got := map[string]string{}
		for _, r := range DeploySlide(&rolling, depNow) {
			got[r.M.Host] = r.Detail
		}
		eq(t, got, map[string]string{
			"ares":   "c3 · Switching to the new system · started 3 min ago",
			"hades":  "c3 · Building 12 of 40, downloading 9 of 310 · psysonic-1.2 · started 3 min ago",
			"nas":    "comin picks the commit up within a minute or so",
			"old":    "its report module is older: update it from Health to see how far it is",
			"laptop": "comin could not build c3.",
			"web":    "Runs the last commit of main.",
		})
		eq(t, StepText(*deploying(func(p *core.Progress) { p.Step = "eval" })), "Evaluating the configuration")
		eq(t, StepText(*deploying(func(p *core.Progress) { p.ProgressIn = core.ProgressIn{} })), "Preparing the build")
		eq(t, StepText(*deploying(func(p *core.Progress) { p.ToBuild, p.Built, p.Item = 0, 0, "" })), "Downloading 9 of 310")
		// Nix can start more than it announced.
		eq(t, StepText(*deploying(func(p *core.Progress) { p.Built, p.Fetched = 41, 400 })), "Building 40 of 40, downloading 310 of 310 · psysonic-1.2")
	})
	t.Run("is empty when nothing deploys", func(t *testing.T) {
		quiet := overview()
		quiet.Machines = slices.DeleteFunc(slices.Clone(rolling.Machines), func(m core.MachineDeployment) bool {
			return !slices.Contains([]string{"web", "laptop", "off", "settled"}, m.Host)
		})
		eq(t, len(DeploySlide(&quiet, depNow)), 0)
		eq(t, pluck(DeploySlide(&rolling, depNow.Add(2*time.Hour)), host), []string{"ares", "hades"}) // hours later only what still works
		eq(t, len(DeploySlide(nil, depNow)), 0)
	})
	t.Run("shows how far a machine is in its state", func(t *testing.T) {
		eq(t, pluck(rolling.Machines, StateLabel)[:4], []string{"Up to date", "Pending, 1 behind", "Building, 30%", "Switching, 90%"})
		eq(t, StateLabel(machine("pi", func(m *core.MachineDeployment) {
			m.State, m.Progress = "failed", deploying(func(p *core.Progress) { p.Step, p.Percent = "eval", 5 })
		})), "Evaluating, 5%") // the next attempt
	})
	t.Run("puts the newest progress in the overview, and says when to ask for the rest", func(t *testing.T) {
		fresh := func() *core.DeployOverview {
			o := rolling
			o.Machines = slices.Clone(rolling.Machines)
			return &o
		}
		progressOf := func(o *core.DeployOverview, h string) *core.Progress {
			return o.Machines[slices.IndexFunc(o.Machines, func(m core.MachineDeployment) bool { return m.Host == h })].Progress
		}
		now30 := func(change map[string]*core.Progress) map[string]*core.Progress {
			out := map[string]*core.Progress{"hades": deploying(), "ares": deploying(func(p *core.Progress) { p.Step, p.Percent = "deploy", 90 })}
			for k, v := range change {
				out[k] = v
			}
			return out
		}
		o := fresh()
		eq(t, MergeProgress(o, now30(map[string]*core.Progress{"hades": deploying(func(p *core.Progress) { p.Percent = 55 })})), false)
		eq(t, progressOf(o, "hades").Percent, 55)
		o = fresh()
		eq(t, MergeProgress(o, map[string]*core.Progress{"hades": deploying()}), true) // ares ended: its report says how
		eq(t, progressOf(o, "ares"), (*core.Progress)(nil))
		eq(t, MergeProgress(fresh(), now30(map[string]*core.Progress{"nas": deploying()})), true)
		eq(t, MergeProgress(fresh(), now30(map[string]*core.Progress{"hades": deploying(func(p *core.Progress) { p.Commit = "c4" })})), true)
	})
}
