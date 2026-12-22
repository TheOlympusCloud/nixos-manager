package core

import (
	"regexp"
	"time"
)

// While comin deploys, the report module follows its journal and reports every
// few seconds how far it is (phase progress). That is shown, not kept: it lives
// in memory only, until the deployment's own report or silence ends it.

const (
	// progressStale: a machine repeats its progress every 20 seconds while
	// comin works; without a word for this long it is off or cut off.
	progressStale = 90 * time.Second
	// progressLate: progress of a generation this soon after the report that
	// ended it was on its way then. Later it is comin's next attempt.
	progressLate     = 15 * time.Second
	maxProgressItems = 1_000_000
)

var progressItem = regexp.MustCompile(`^[A-Za-z0-9+._?=-]{0,211}$`) // the name part of a store path

// ProgressIn is how far a machine is: how many derivations and paths Nix has
// started to build and fetch, of how many it announced, and the last one it
// started to build.
type ProgressIn struct {
	Built   int    `json:"built"`
	ToBuild int    `json:"toBuild"`
	Fetched int    `json:"fetched"`
	ToFetch int    `json:"toFetch"`
	Item    string `json:"item,omitempty"`
}

func (p ProgressIn) valid() bool {
	for _, n := range []int{p.Built, p.ToBuild, p.Fetched, p.ToFetch} {
		if n < 0 || n > maxProgressItems {
			return false
		}
	}
	return progressItem.MatchString(p.Item)
}

// Progress is a deployment under way on a machine.
type Progress struct {
	ProgressIn
	Commit     string    `json:"commit"`
	Generation string    `json:"generation,omitempty"`
	Step       string    `json:"step"`    // eval, build or deploy (the switch)
	Percent    int       `json:"percent"` // of the whole deployment
	Started    time.Time `json:"started"` // its first progress report
	At         time.Time `json:"at"`      // its last one
}

// progressSteps are the statuses of a progress report, in comin's order.
var progressSteps = []string{"eval", "build", "deploy"}

// percent is how much of a deployment is done: evaluating is the first 10 %,
// switching the last 10 %, and between them each derivation and each path to
// fetch counts the same. Nix says when it starts one, not when it is done, so
// the last one started counts as not done yet.
// shortcut: a kernel counts as much as a text file; weigh them by how long
// each took before if the bar must run evenly.
func percent(step string, p ProgressIn) int {
	switch step {
	case "eval":
		return 5
	case "deploy":
		return 90
	}
	total := p.ToBuild + p.ToFetch
	if total == 0 {
		return 10
	}
	done := min(p.Built, p.ToBuild) + min(p.Fetched, p.ToFetch) - 1
	return 10 + 80*max(done, 0)/total
}

// ends says whether nothing of the report's deployment follows it: comin
// switches after "built".
func (r DeployReport) ends() bool { return r.Status != "built" }

// recordProgress keeps a valid progress report, unless its deployment has ended;
// d.mu must be held. comin builds a generation again after a failure, but never
// switches to it again by itself, and says it still deploys while the report runs.
func (d *Deployments) recordProgress(in ReportIn, at time.Time) {
	if rs := d.reports[in.Host]; len(rs) > 0 && rs[0].ends() && rs[0].Generation == in.Generation &&
		(rs[0].Phase == "deploy" && in.Status == "deploy" || at.Sub(rs[0].arrived()) < progressLate) {
		return
	}
	p := Progress{ProgressIn: *in.Progress, Commit: in.Commit, Generation: in.Generation, Step: in.Status, Percent: percent(in.Status, *in.Progress), Started: at, At: at}
	if old, ok := d.progress[in.Host]; ok && old.Commit == p.Commit && at.Sub(old.At) <= progressStale {
		p.Started = old.Started
	}
	d.progress[in.Host] = p
}

// Progress is the deployments under way, by machine.
func (d *Deployments) Progress(now time.Time) map[string]Progress {
	out := map[string]Progress{}
	if d == nil {
		return out
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for h, p := range d.progress {
		if now.Sub(p.At) <= progressStale {
			out[h] = p
		}
	}
	return out
}
