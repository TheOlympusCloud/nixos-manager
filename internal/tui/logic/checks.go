package logic

import (
	"fmt"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// BuiltText is the machines a passed check built, or only evaluated, as the end of a sentence.
func BuiltText(p core.CheckPass) string {
	ms, verb, end := p.Built, "built", ""
	if len(p.EvaluatedOnly) > 0 { // a check builds every changed machine, or none
		ms, verb = p.EvaluatedOnly, "evaluated"
		it := "them"
		if len(ms) == 1 {
			it = "it"
		}
		end = ", without building " + it + " here: each machine builds itself when comin deploys"
	}
	switch {
	case p.Base == "":
		return fmt.Sprintf("%s every machine (%d), as no pushed commit had passed a check%s", verb, len(ms), end)
	case len(ms) == 0:
		return "no machine changes, so nothing needed building"
	case len(ms) == 1:
		return fmt.Sprintf("%s %s, the one machine it changes%s", verb, ms[0], end)
	}
	return fmt.Sprintf("%s the %d machines it changes: %s%s", verb, len(ms), strings.Join(ms, ", "), end)
}

// SummaryLines is one line per fact of a check's summary; commit: it checked a
// commit, compared with the last checked one before it.
func SummaryLines(s core.CheckSummary, commit ...bool) []string {
	all, before := "every machine: no pushed commit had passed a check", "the newest pushed commit that passed a check"
	if slices.Contains(commit, true) {
		all, before = "every machine: no commit before it passed a check", "the last checked commit before it"
	}
	var lines []string
	if len(s.Built) > 0 {
		line := "Built: " + strings.Join(s.Built, ", ")
		if s.Base == "" {
			line += " (" + all + ")"
		}
		lines = append(lines, line)
	}
	if ev := s.EvaluatedOnly; len(ev) > 0 {
		why, who := "", "each builds itself"
		if s.Base == "" {
			why = all + "; "
		}
		if len(ev) == 1 {
			who = "it builds itself"
		}
		lines = append(lines, fmt.Sprintf("Evaluated only, not built here: %s (%s%s when comin deploys)", strings.Join(ev, ", "), why, who))
	}
	if len(s.Failed) > 0 {
		lines = append(lines, "Failed: "+strings.Join(s.Failed, ", "))
	}
	if len(s.Changed) == 0 && len(s.Failed) == 0 {
		lines = append(lines, "No machine changes compared with "+before)
	}
	if len(s.Reboot) > 0 {
		lines = append(lines, "Reboot needed: "+strings.Join(s.Reboot, ", "))
	}
	if s.ToBuild != 0 || s.ToFetch != 0 {
		var parts []string
		if s.ToBuild != 0 {
			parts = append(parts, "build "+Plural(s.ToBuild, "derivation"))
		}
		if s.ToFetch != 0 {
			parts = append(parts, fmt.Sprintf("download %s (%s, %s unpacked)", Plural(s.ToFetch, "path"), s.Download, s.Unpacked))
		}
		who := "Nix had to"
		if len(s.EvaluatedOnly) > 0 {
			who = "A build here would"
		}
		lines = append(lines, who+" "+strings.Join(parts, " and "))
	} else if len(s.Built) > 0 {
		lines = append(lines, "Everything was already in the server’s store")
	}
	return lines
}

var jobKinds = map[string]string{"check": "Checks", "lock": "Lock inputs", "update": "Update inputs", "update-branch": "Scheduled update", "iso": "Installer ISO"}

// JobTitle is a job's name in lists; a check of a commit names the commit, and
// the branch it was pushed to.
func JobTitle(j core.JobInfo) string {
	if j.Commit != "" {
		if j.Branch != "" {
			return "Commit " + Short(j.Commit) + " on " + j.Branch
		}
		return "Commit " + Short(j.Commit)
	}
	if j.Kind == "iso" {
		return "Installer ISO of " + j.Host
	}
	kind, ok := jobKinds[j.Kind]
	if !ok {
		kind = j.Kind
	}
	return kind + " " + j.ID
}

// CheckOf is the newest check of a commit; jobs come newest first.
func CheckOf(jobs []core.JobInfo, sha string) *core.JobInfo {
	if sha == "" {
		return nil
	}
	for i := range jobs {
		if jobs[i].Kind == "check" && jobs[i].Commit == sha {
			return &jobs[i]
		}
	}
	return nil
}
