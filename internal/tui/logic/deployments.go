package logic

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// FailedStep names what a failed report failed at: comin evaluates, builds, then switches.
func FailedStep(phase string) string {
	switch phase {
	case "eval":
		return "Evaluation"
	case "build":
		return "Build"
	}
	return "Switch"
}

// StateTone is each state's tone: ok, warn, err or off.
var StateTone = map[string]string{"current": "ok", "behind": "warn", "stalled": "warn", "failed": "err", "unknown": "off", "never": "off"}

// TileOf is the tile a machine counts in (current, behind, failed or silent):
// silence hides what it runs now, unless it failed.
func TileOf(m core.MachineDeployment) string {
	switch {
	case m.State == "failed":
		return "failed"
	case m.Silent || m.State == "unknown" || m.State == "never":
		return "silent"
	case m.State == "stalled":
		return "behind"
	}
	return m.State
}

// SortRank puts failures first, then the machines that went quiet, then those that need a look, then the rest.
func SortRank(m core.MachineDeployment) int {
	if m.State == "failed" {
		return 0
	}
	if m.Silent {
		return 1
	}
	return map[string]int{"stalled": 2, "behind": 3, "unknown": 4, "never": 5, "current": 6}[m.State]
}

// SilenceDetail says why a silent machine is flagged, for titles and the machine page.
func SilenceDetail(m core.MachineDeployment, now time.Time) string {
	since := strings.TrimSuffix(Ago(m.LastSeen, now), " ago")
	return fmt.Sprintf("No report for %s, more than the %d hours it may stay silent: it may be off, comin or its report timer may have stopped, or it cannot reach this console.", since, m.SilentAfter)
}

var deployStepName = map[string]string{"eval": "Evaluating", "build": "Building", "deploy": "Switching"}

// StateLabel is a machine's state in a few words.
func StateLabel(m core.MachineDeployment) string {
	if m.Progress != nil {
		return fmt.Sprintf("%s, %d%%", deployStepName[m.Progress.Step], m.Progress.Percent)
	}
	switch m.State {
	case "current":
		return "Up to date"
	case "behind":
		return fmt.Sprintf("Pending, %d behind", m.Behind)
	case "stalled":
		return fmt.Sprintf("Stalled, %d behind", m.Behind)
	case "failed":
		switch failurePhase(m) {
		case "eval":
			return "Evaluation failed"
		case "build":
			return "Build failed"
		}
		return "Deploy failed"
	case "unknown":
		return "Unknown commit"
	case "never":
		if m.LastSeen.IsZero() {
			return "Not reporting"
		}
		return "No deployment yet"
	}
	return ""
}

func failurePhase(m core.MachineDeployment) string {
	if m.Failure == nil {
		return ""
	}
	return m.Failure.Phase
}

// StateDetail is one sentence on what the state means, for titles and the machine page.
func StateDetail(m core.MachineDeployment) string {
	switch m.State {
	case "current":
		return fmt.Sprintf("Runs the last commit of %s.", m.Branch)
	case "behind":
		it := "them"
		if m.Behind == 1 {
			it = "it"
		}
		return fmt.Sprintf("%s behind %s; comin should pick %s up within minutes, or once the machine is back on, and builds before it switches.", Plural(m.Behind, "commit"), m.Branch, it)
	case "stalled":
		return fmt.Sprintf("Sends heartbeats, but has reported nothing about %s, the last commit of %s, for over %d hours: comin may have dropped it. Restart comin there (systemctl restart comin), or push a new commit.", Short(m.Target), m.Branch, m.StalledAfter)
	case "failed":
		commit := ""
		if m.Failure != nil {
			commit = m.Failure.Commit
		}
		return fmt.Sprintf("comin could not %s %s.", failVerb(failurePhase(m)), Short(commit))
	case "unknown":
		return fmt.Sprintf("Runs %s, which is not on %s in this working copy: pull, or it ran a branch that is gone.", Short(m.Commit), m.Branch)
	case "never":
		if !m.LastSeen.IsZero() {
			return "Sends heartbeats but has not reported a deployment yet: comin reports the next one."
		}
		return "Has not reported a deployment: its report token or the address is missing there."
	}
	return ""
}

// RolloutRow is a commit of the branch with the machines that run it.
type RolloutRow struct {
	Commit   core.Commit
	Machines []core.MachineDeployment
}

// RolloutPicture is where the machines are on the branch.
type RolloutPicture struct {
	Rows    []RolloutRow             // the newest commits of the branch, newest first
	Testing []core.MachineDeployment // they follow another branch: their testing branch, or another main branch
	Older   []core.MachineDeployment // on a commit older than the rows, or none that is known
	Waiting []core.MachineDeployment // never reported
}

// Rollout places each machine at the commit it runs.
func Rollout(ov core.DeployOverview) RolloutPicture {
	var out RolloutPicture
	for _, c := range ov.Commits {
		out.Rows = append(out.Rows, RolloutRow{Commit: c})
	}
	for _, m := range ov.Machines {
		switch {
		case m.State == "never":
			out.Waiting = append(out.Waiting, m)
		case m.Branch != ov.Branch:
			out.Testing = append(out.Testing, m)
		default:
			i := slices.IndexFunc(ov.Commits, func(c core.Commit) bool { return c.SHA == m.Commit })
			if i < 0 {
				out.Older = append(out.Older, m)
			} else {
				out.Rows[i].Machines = append(out.Rows[i].Machines, m)
			}
		}
	}
	return out
}

// RolloutCount is how far the branch's last commit got; Tip is nil without commits.
type RolloutCount struct {
	Tip         *core.Commit
	Done, Total int
}

// Progress counts the reporting machines on the branch that run its last commit.
func Progress(ov core.DeployOverview) RolloutCount {
	var out RolloutCount
	if len(ov.Commits) > 0 {
		out.Tip = &ov.Commits[0]
	}
	for _, m := range ov.Machines {
		if m.Branch != ov.Branch || m.State == "never" {
			continue
		}
		out.Total++
		if out.Tip != nil && m.Commit == out.Tip.SHA {
			out.Done++
		}
	}
	return out
}

// StepText is what a machine under way does now.
func StepText(p core.Progress) string {
	switch p.Step {
	case "eval":
		return "Evaluating the configuration"
	case "deploy":
		return "Switching to the new system"
	}
	var what []string
	if p.ToBuild != 0 {
		what = append(what, fmt.Sprintf("building %d of %d", min(p.Built, p.ToBuild), p.ToBuild))
	}
	if p.ToFetch != 0 {
		what = append(what, fmt.Sprintf("downloading %d of %d", min(p.Fetched, p.ToFetch), p.ToFetch))
	}
	if len(what) == 0 {
		return "Preparing the build"
	}
	s := strings.Join(what, ", ")
	s = strings.ToUpper(s[:1]) + s[1:]
	if p.Item != "" {
		s += " · " + p.Item
	}
	return s
}

// ProgressText is a deployment under way in one line: its commit, what the machine does now, and since when.
func ProgressText(p core.Progress, now time.Time) string {
	return fmt.Sprintf("%s · %s · started %s", Short(p.Commit), StepText(p), Ago(p.Started, now))
}

func lately(at, now time.Time) bool { return !at.IsZero() && now.Sub(at) < time.Hour }

// catchingUp: it lags a commit its branch got less than an hour ago.
func catchingUp(m core.MachineDeployment, now time.Time) bool {
	return m.State == "behind" && lately(m.BehindSince, now)
}

// SlideRow is one machine of a rollout; State is running, waiting, failed or done.
type SlideRow struct {
	M             core.MachineDeployment
	State         string
	Percent       int
	Label, Detail string
}

// DeploySlide is the machines of a rollout while one of them still deploys, or
// is about to: the nearest to its end first. Else none.
func DeploySlide(ov *core.DeployOverview, now time.Time) []SlideRow {
	if ov == nil {
		return nil
	}
	var rows []SlideRow
	active := false
	for _, m := range ov.Machines {
		switch {
		case m.Progress != nil:
			rows = append(rows, SlideRow{m, "running", m.Progress.Percent, fmt.Sprintf("%d%% left", 100-m.Progress.Percent), ProgressText(*m.Progress, now)})
			active = true
		case catchingUp(m, now) && !m.Silent:
			if m.SendsProgress {
				rows = append(rows, SlideRow{m, "waiting", 0, "Waiting", "comin picks the commit up within a minute or so"})
			} else {
				rows = append(rows, SlideRow{m, "waiting", 0, "No live progress", "its report module is older: update it from Health to see how far it is"})
			}
			active = true
		case m.Failure != nil && m.Failure.Commit == m.Target && lately(m.Failure.At, now):
			rows = append(rows, SlideRow{m, "failed", 0, StateLabel(m), StateDetail(m)})
		case m.State == "current" && lately(m.DeployedAt, now):
			rows = append(rows, SlideRow{m, "done", 100, "Done", StateDetail(m)})
		}
	}
	if !active {
		return nil
	}
	rank := map[string]int{"running": 0, "waiting": 1, "failed": 2, "done": 3}
	slices.SortStableFunc(rows, func(a, b SlideRow) int {
		return cmp.Or(rank[a.State]-rank[b.State], b.Percent-a.Percent, localeCompare(a.M.Host, b.M.Host))
	})
	return rows
}

// MergeProgress puts the newest progress in the overview; true when a deployment
// started, moved to another commit or ended, which changes more than that.
func MergeProgress(ov *core.DeployOverview, now map[string]*core.Progress) bool {
	commit := func(p *core.Progress) string {
		if p == nil {
			return ""
		}
		return p.Commit
	}
	changed := false
	for i := range ov.Machines {
		m := &ov.Machines[i]
		p := now[m.Host]
		if (m.Progress == nil) != (p == nil) || commit(m.Progress) != commit(p) {
			changed = true
		}
		m.Progress = p
	}
	return changed
}

// RollingOut says whether something is catching up: a machine lags a commit made less than an hour ago.
func RollingOut(ov *core.DeployOverview, now time.Time) bool {
	return ov != nil && slices.ContainsFunc(ov.Machines, func(m core.MachineDeployment) bool { return catchingUp(m, now) })
}

// PollInterval is 5 s while a rollout runs, 15 s while machines lag, else a minute.
func PollInterval(ov *core.DeployOverview, now time.Time) time.Duration {
	if RollingOut(ov, now) {
		return 5 * time.Second
	}
	if ov != nil && slices.ContainsFunc(ov.Machines, func(m core.MachineDeployment) bool { return m.State == "behind" }) {
		return 15 * time.Second
	}
	return time.Minute
}

// ForgetQuestion is the question before forgetting a machine's reports.
func ForgetQuestion(m core.MachineDeployment) string {
	what := "the deployment report"
	if n := len(m.Reports); n != 1 {
		what = fmt.Sprintf("the %d deployment reports", n)
	}
	return fmt.Sprintf("Delete %s of %s? If it still runs comin and reports again, it comes back.", what, m.Host)
}

// ReportUpdateText is what Update the report module did, and what is left.
func ReportUpdateText(u core.ReportModuleUpdate) string {
	and := func(xs []string) string {
		if len(xs) > 1 {
			return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
		}
		return strings.Join(xs, "")
	}
	one := func(xs []string, a, b string) string {
		if len(xs) == 1 {
			return a
		}
		return b
	}
	parts := []string{"The report module was already this release’s."}
	if len(u.Files) > 0 {
		parts[0] = "Wrote " + and(u.Files) + "."
	}
	if xs := u.Machines; len(xs) > 0 {
		parts = append(parts, fmt.Sprintf("%s %s it now, from a custom.nix next to %s managed.json.", and(xs), one(xs, "loads", "load"), one(xs, "its", "their")))
	}
	if xs := u.Addressed; len(xs) > 0 {
		parts = append(parts, fmt.Sprintf("%s %s to %s now, set in %s managed.json.", and(xs), one(xs, "reports", "report"), u.URL, one(xs, "its", "their")))
	}
	if u.URL == "" {
		parts = append(parts, "No machine reports yet and the address this program uses is not one the machines reach: set fleet.deployReport.url as Deployments → Setup shows.")
	}
	if xs := u.ByHand; len(xs) > 0 {
		parts = append(parts, fmt.Sprintf("%s %s a file of yours changed: an import of modules/report-deployments.nix, or fleet.deployReport.url.", and(xs), one(xs, "needs", "need")))
	}
	if xs := u.NotEvaluated; len(xs) > 0 {
		parts = append(parts, fmt.Sprintf("%s did not evaluate: update again once %s.", and(xs), one(xs, "it does", "they do")))
	}
	if len(u.Files)+len(u.Machines)+len(u.Addressed) > 0 {
		parts = append(parts, "Commit and push it: comin deploys it on every machine.")
	}
	return strings.Join(parts, " ")
}

// ReportText is what one report says, for a machine's recent reports.
func ReportText(r core.DeployReport) string {
	switch {
	case r.Status == "superseded":
		what := "deploy"
		if r.Phase == "build" {
			what = "build"
		}
		return what + " cancelled for a newer commit"
	case r.Phase == "eval":
		return "evaluation failed"
	case r.Phase == "build":
		return "build " + r.Status
	case r.Status == "done":
		return "deployed"
	}
	return "deploy failed"
}

var errorCause = regexp.MustCompile(`^\s*error:|units failed:|^Activation script snippet `)

// Excerpt is the first lines of an error, or those around what failed when more
// comes before it, for cards and table cells. limits: lines (4), characters (360).
func Excerpt(text string, limits ...int) string {
	lines, chars := 4, 360
	if len(limits) > 0 {
		lines = limits[0]
	}
	if len(limits) > 1 {
		chars = limits[1]
	}
	all := strings.Split(strings.TrimSpace(text), "\n")
	from := 0
	if cause := slices.IndexFunc(all, errorCause.MatchString); cause >= lines {
		from = cause - lines/2
	}
	out := strings.Join(all[from:min(from+lines, len(all))], "\n")
	if r := []rune(out); len(r) > chars {
		return strings.TrimRight(string(r[:chars]), " \t\r\n") + "…"
	}
	return out
}

// DriftLabel names each way a machine differs from its commit.
var DriftLabel = map[string]string{"manual": "Changed by hand", "restart": "After a restart", "unfinished": "Switch unfinished"}

// DriftDetail is how what a machine runs differs from what its deployed commit builds, or "".
func DriftDetail(m core.MachineDeployment) string {
	switch m.Drift {
	case "manual":
		return fmt.Sprintf("Runs a system that no deployment made: not what %s builds, and not what it boots into from comin. Someone ran nixos-rebuild there, or rolled back; the next commit that changes it replaces it.", Short(m.Commit))
	case "unfinished":
		return fmt.Sprintf("Did not finish switching: what runs is not what %s builds, but comin got it there. A switch failed partway: journalctl -u comin says why.", Short(m.Commit))
	case "restart":
		return Short(m.Commit) + ` is installed and runs from the next start of the machine: comin only installs there (operation = "boot"), or another boot entry was picked.`
	}
	return ""
}

// OnSharedToken is the machines whose last report used the shared fleet token, while it is accepted.
func OnSharedToken(ov *core.DeployOverview) []string {
	var out []string
	if ov != nil && ov.SharedToken {
		for _, m := range ov.Machines {
			if m.SharedToken {
				out = append(out, m.Host)
			}
		}
	}
	slices.Sort(out)
	return out
}

// TokenFile is where a machine keeps its report token.
const TokenFile = "/var/lib/nixos-manager-report/token"

// URLLine is the line that turns reporting on, for modules/common.nix.
func URLLine(url string) string { return `fleet.deployReport.url = "` + url + `";` }

// InstallCommand puts the token on a machine over SSH. It travels on stdin, so
// it is in no command line on either side.
func InstallCommand(token, host string) string {
	return fmt.Sprintf("echo '%s' | ssh root@%s 'install -D -m 600 /dev/stdin %s'", token, host, TokenFile)
}

// LocalOnly says whether only this computer can reach the address: the machines
// need the manager's LAN or Tailscale address.
func LocalOnly(hostname string) bool {
	return slices.Contains([]string{"localhost", "127.0.0.1", "[::1]", "::1"}, hostname)
}

// TrialOf is the machine a branch tries changes on: the one whose testing branch it is.
func TrialOf(ov *core.DeployOverview, branch string) *core.MachineDeployment {
	if ov == nil || branch == "" {
		return nil
	}
	for i := range ov.Machines {
		if ov.Machines[i].Testing == branch {
			return &ov.Machines[i]
		}
	}
	return nil
}

// TryTargets are the machines a change checked on branch can be tried on: those
// the check built whose comin follows branch, with a testing branch.
func TryTargets(ov *core.DeployOverview, branch string, built []string) []core.MachineDeployment {
	var out []core.MachineDeployment
	if ov != nil {
		for _, m := range ov.Machines {
			if slices.Contains(built, m.Host) && m.Main == branch && m.Testing != "" {
				out = append(out, m)
			}
		}
	}
	return out
}

// Rollback is the words and commits for rolling a failed machine back.
type Rollback struct{ Label, Question, List, Message, Rev, Since string }

// failVerb is the verb for what failed: comin could not … the commit.
func failVerb(phase string) string {
	switch phase {
	case "eval":
		return "evaluate"
	case "build":
		return "build"
	}
	return "switch to"
}

// RollbackOf is rolling a failed machine back: reverting the commits since the
// one it runs (one change), or nil. light: light mode, where the revert is not
// checked here before it is committed.
func RollbackOf(m core.MachineDeployment, light ...bool) *Rollback {
	cs := m.Culprits
	if len(cs) == 0 || m.Commit == "" || m.Failure == nil {
		return nil
	}
	newest := cs[0]
	did := failVerb(m.Failure.Phase)
	checks := " runs the checks, and"
	if len(light) > 0 && light[0] {
		checks = ""
	}
	if len(cs) == 1 {
		return &Rollback{
			Label:    "Revert the commit that broke " + m.Host,
			Question: fmt.Sprintf("%s failed to %s %s “%s”, the only commit since %s, which it runs. This stages the opposite of that commit,%s then you commit and push it: every machine it changed gets the revert.", m.Host, did, Short(newest.SHA), newest.Subject, Short(m.Commit), checks),
			Message:  fmt.Sprintf("Revert \"%s\"\n\nThis reverts commit %s.", newest.Subject, newest.SHA),
			Rev:      newest.SHA,
			Since:    m.Commit,
		}
	}
	list, shas := make([]string, len(cs)), make([]string, len(cs))
	for i, c := range cs {
		list[i], shas[i] = Short(c.SHA)+" "+c.Subject, c.SHA
	}
	return &Rollback{
		Label:    fmt.Sprintf("Revert the %d commits since %s last deployed", len(cs), m.Host),
		Question: fmt.Sprintf("%s failed to %s %s after %d commits since %s, which it runs. Any of them may have broken it, so this stages the opposite of all %d as one change,%s then you commit and push it. To keep some, revert only the one at fault from History instead.", m.Host, did, Short(newest.SHA), len(cs), Short(m.Commit), len(cs), checks),
		List:     strings.Join(list, "\n"),
		Message:  fmt.Sprintf("Revert the %d commits that broke %s\n\nThis reverts commits %s.", len(cs), m.Host, strings.Join(shas, ", ")),
		Rev:      newest.SHA,
		Since:    m.Commit,
	}
}
