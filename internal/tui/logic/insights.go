package logic

import (
	"slices"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// Severities are the insights' severities, most serious first.
var Severities = []string{"error", "warning", "info"}

// SeverityLabel heads each group.
var SeverityLabel = map[string]string{"error": "Needs attention", "warning": "Warnings", "info": "Suggestions"}

// SeverityGroup is the insights of one severity.
type SeverityGroup struct {
	Severity string
	Items    []core.Insight
}

// BySeverity groups insights, most serious first; empty groups are left out.
func BySeverity(insights []core.Insight) []SeverityGroup {
	var out []SeverityGroup
	for _, s := range Severities {
		g := SeverityGroup{Severity: s}
		for _, i := range insights {
			if i.Severity == s {
				g.Items = append(g.Items, i)
			}
		}
		if len(g.Items) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// InsightTitle is the console's words for findings whose server title uses older ones.
func InsightTitle(i core.Insight) string {
	if i.ID == "not-managed" {
		if len(i.Hosts) == 1 {
			return i.Hosts[0] + " is Code only"
		}
		return strconv.Itoa(len(i.Hosts)) + " machines are Code only"
	}
	return i.Title
}

// InsightDetail goes with InsightTitle.
func InsightDetail(i core.Insight) string {
	if i.ID == "not-managed" {
		return "They do not load their managed.json, so nothing on them can be changed by clicking here. Open a machine to turn on editing."
	}
	return i.Detail
}

// MissingPackage is the package every machine but one has, from the insight id; "" for other findings.
func MissingPackage(i core.Insight) string {
	name, ok := strings.CutPrefix(i.ID, "missing-package:")
	if !ok {
		return ""
	}
	return name
}

// FixStep is one setting to write on one machine.
type FixStep struct {
	Host  string
	Path  []string
	Value any
}

// InsightPlan is who a settings fix can reach.
type InsightPlan struct {
	Editable []string // machines the settings can be written to (Editable here)
	CodeOnly []string // affected machines that only change in code
	NoKey    []string // editable machines left out: the fix allows SSH keys only, and no user there has one
	Steps    []FixStep
}

// FixPlan says who a settings fix can reach. Machines that are not in the model
// (or do not evaluate) are left out.
func FixPlan(i core.Insight, hosts []core.Host) InsightPlan {
	var out InsightPlan
	var settings []core.Setting
	if i.Fix != nil {
		settings = i.Fix.Settings
	}
	keysOnly := restrictsSSH(settings)
	for _, name := range i.Hosts {
		at := slices.IndexFunc(hosts, func(h core.Host) bool { return h.Name == name })
		if at < 0 || hosts[at].Error != "" {
			continue
		}
		h := hosts[at]
		switch keys := h.Checks.SSHUserKeys; {
		case h.ManagedFile == nil || *h.ManagedFile == "":
			out.CodeOnly = append(out.CodeOnly, name)
		case keysOnly && (keys == nil || *keys <= 0):
			out.NoKey = append(out.NoKey, name)
		default:
			out.Editable = append(out.Editable, name)
			for _, s := range settings {
				out.Steps = append(out.Steps, FixStep{name, s.Path, s.Value})
			}
		}
	}
	return out
}

// restrictsSSH: the fix turns SSH password or root logins off, which locks out a
// machine where no user has a key.
func restrictsSSH(settings []core.Setting) bool {
	return slices.ContainsFunc(settings, func(s core.Setting) bool {
		path := strings.Join(s.Path, ".")
		return (path == "services.openssh.settings.PasswordAuthentication" || path == "services.openssh.settings.PermitRootLogin") &&
			s.Value != true && s.Value != "yes"
	})
}

// NixLines is the fix for doing it by hand: `services.openssh.settings.PasswordAuthentication = false;`.
func NixLines(i core.Insight) string {
	if i.Fix == nil {
		return ""
	}
	var lines []string
	for _, s := range i.Fix.Settings {
		lines = append(lines, strings.Join(s.Path, ".")+" = "+JSON(s.Value)+";")
	}
	return strings.Join(lines, "\n")
}

// Serious is the error and warning findings, for the badges.
func Serious(insights []core.Insight) []core.Insight {
	var out []core.Insight
	for _, i := range insights {
		if i.Severity != "info" {
			out = append(out, i)
		}
	}
	return out
}

// ServerUse is "12.30 GiB free on /nix/store · 85.0 MiB memory (1.20 GiB with
// its Nix processes)"; low: a disk is under the space Nix jobs need.
func ServerUse(s core.ServerUse) (text string, low bool) {
	var parts []string
	for _, d := range s.Disks {
		if d.Error != "" {
			continue
		}
		parts = append(parts, Bytes(int64(d.Free))+" free on "+d.Path)
		low = low || d.Free < s.MinFree
	}
	if s.Memory != 0 {
		m := Bytes(int64(s.Memory)) + " memory"
		if s.ServiceMemory != 0 {
			m += " (" + Bytes(int64(s.ServiceMemory)) + " with its Nix processes)"
		}
		parts = append(parts, m)
	}
	return strings.Join(parts, " · "), low
}
