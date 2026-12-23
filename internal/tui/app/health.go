package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
)

// Health is what the fleet's insights are, and the fixes under way.
type Health struct {
	Insights []core.Insight // nil until read
	// InsightsReady: they were read at least once.
	InsightsReady bool
	InsightsError string
	Judging       bool // the insights wait for an evaluation
	Server        *core.ServerUse
	Fixing        map[string]*Fix // by insight, until the next evaluation

	insightSeq int
}

// Fix is a fix in progress, or just applied. Checked: an evaluation after it
// still reports the finding.
type Fix struct {
	Done, Total int
	Host, Err   string
	Job         string
	Finished    bool
	Checked     bool
}

// LoadInsights reads the findings, waiting for the evaluation they need.
func (a *App) LoadInsights() {
	a.insightSeq++
	mine := a.insightSeq
	for range 5 {
		r, err := a.API.Insights()
		if mine != a.insightSeq {
			return
		}
		if err != nil {
			if !isLoggedOut(err) {
				a.InsightsError = err.Error()
			}
			break
		}
		if r.Server != nil {
			a.Server = r.Server
		}
		if r.State == "ready" {
			a.Insights, a.InsightsReady, a.InsightsError, a.Judging = r.Insights, true, "", false
			// This evaluation confirms applied fixes (the finding is gone) or not. A failed one
			// stays, with why, until it is tried again: a job that fails brings new findings too.
			for id, f := range a.Fixing {
				switch {
				case !f.Finished:
				case !slices.ContainsFunc(r.Insights, func(i core.Insight) bool { return i.ID == id }):
					delete(a.Fixing, id)
				case f.Err == "":
					f.Checked = !a.Computing
				}
			}
			return
		}
		a.Judging = true
		if a.WaitJob(r.Job) == "" {
			a.Sleep(1500 * time.Millisecond)
		}
		if mine != a.insightSeq {
			return
		}
	}
	a.Judging = false
}

// ApplyFix writes a fix's settings to each affected machine that is Editable
// here, one after the other.
func (a *App) ApplyFix(i core.Insight) {
	plan := logic.FixPlan(i, a.Hosts())
	if was := a.Fixing[i.ID]; len(plan.Steps) == 0 || was != nil && was.Total > 0 {
		return
	}
	f := &Fix{Total: len(plan.Steps)}
	a.Fixing[i.ID] = f
	a.Quietly(func() {
		for _, s := range plan.Steps {
			f.Host = s.Host
			if !a.SetOption(s.Host, s.Path, s.Value, "") {
				f.Err = fmt.Sprintf("Stopped on %s; %d of %d settings were written.", f.Host, f.Done, f.Total)
				return
			}
			f.Done++
		}
	})
	f.Finished = true
	if f.Err == "" {
		a.Toast(Toast{Kind: ToastOK, Title: "Fix applied", Actions: a.ViewChanges(), Text: i.Fix.Label + " on " + strings.Join(plan.Editable, ", ") + ". The machines are evaluated again; review and commit in Changes."})
	}
}

// jobFix starts the job a fix asks for and follows it in Health.
func (a *App) jobFix(i core.Insight, req core.JobRequest, failed string) *Fix {
	if was := a.Fixing[i.ID]; was != nil && was.Job != "" && !was.Finished {
		return nil
	}
	job := a.StartJob(req)
	if job == "" {
		return nil
	}
	f := &Fix{Job: job}
	a.Fixing[i.ID] = f
	state := a.WaitJob(job)
	if a.Fixing[i.ID] != f {
		return nil
	}
	if f.Finished = true; state == "failed" {
		f.Err = failed
	}
	return f
}

// CheckCommitFix checks the commit a fix names, then Health asks again.
func (a *App) CheckCommitFix(i core.Insight) {
	sha := i.Fix.Check
	if a.jobFix(i, core.JobRequest{Kind: "check", Commit: sha}, logic.Short(sha)+" failed its check; the log says why.") != nil {
		a.LoadInsights()
		delete(a.Fixing, i.ID) // the finding itself has the check's log now
	}
}

// UpdateInputFix updates the flake input a fix names.
func (a *App) UpdateInputFix(i core.Insight) {
	name := i.Fix.UpdateInput
	a.jobFix(i, core.JobRequest{Kind: "update", Inputs: []string{name}}, "Updating "+name+" failed; the log says why.")
}

// ---- deployments ----

// Deploys is what the machines report after comin deploys.
type Deploys struct {
	Overview     *core.DeployOverview
	DeployErr    string
	deployStates string
}

// Deployment is a machine's deployment, or nil.
func (a *App) Deployment(host string) *core.MachineDeployment {
	if a.Overview == nil {
		return nil
	}
	if i := slices.IndexFunc(a.Overview.Machines, func(m core.MachineDeployment) bool { return m.Host == host }); i >= 0 {
		return &a.Overview.Machines[i]
	}
	return nil
}

// LoadDeployments reads what the machines reported.
func (a *App) LoadDeployments() {
	ov, err := a.API.Deployments()
	if err != nil {
		if !isLoggedOut(err) {
			a.DeployErr = err.Error()
		}
		return
	}
	a.Overview, a.DeployErr = &ov, ""
	// A new failure, or a machine that caught up, changes the findings too.
	sig := ""
	for _, m := range ov.Machines {
		sig += m.Host + ":" + m.State + ":"
		if m.Failure != nil {
			sig += m.Failure.At.String()
		}
		sig += ","
	}
	if a.deployStates != "" && sig != a.deployStates {
		a.Go(a.LoadInsights)
	}
	a.deployStates = sig
}

// pollDeployments keeps the deployments fresh: often while something deploys.
func (a *App) pollDeployments() time.Duration {
	a.LoadDeployments()
	for last := time.Now(); ; {
		// Counted again each time: a push, or opening the view, reads them too and may find a rollout.
		wait := time.Until(last.Add(logic.PollInterval(a.Overview, time.Now())))
		if wait <= 0 {
			return 0
		}
		if !a.Sleep(min(wait, 2*time.Second)) || a.NeedLogin {
			return time.Second
		}
		if a.Overview == nil || !slices.ContainsFunc(a.Overview.Machines, func(m core.MachineDeployment) bool { return m.Progress != nil }) {
			continue
		}
		// Only how far those under way are; the overview, soon, says what is wrong.
		if now, err := a.API.DeployProgress(); err == nil && a.Overview != nil && logic.MergeProgress(a.Overview, now) {
			return 0
		}
	}
}

// ---- the update of nixos-manager itself ----

// SelfUpdate is what the server knows of its own version.
type SelfUpdate struct {
	Status   *core.SelfUpdateStatus
	Starting bool
}

// LoadSelfUpdate asks for newer versions; refresh asks GitHub now.
func (a *App) LoadSelfUpdate(refresh bool) error {
	s, err := a.API.SelfUpdate(refresh)
	if err == nil {
		a.Updating.Status = &s
	}
	return err
}

func (a *App) pollSelfUpdate() time.Duration {
	a.LoadSelfUpdate(false) // the server restarts in an update: the next one tells
	if logic.UnderWay(a.Updating.Status) {
		return 2 * time.Second
	}
	return 10 * time.Minute
}

// StartSelfUpdate has the host install the newest version.
func (a *App) StartSelfUpdate() {
	a.Updating.Starting = true
	s, err := a.API.StartSelfUpdate()
	a.Updating.Starting = false
	if err != nil {
		a.Report(err, "Cannot update nixos-manager")
		return
	}
	a.Updating.Status = &s
	a.Go(func() { // the ten-minute poll is too slow for this
		for logic.UnderWay(a.Updating.Status) && a.Sleep(2*time.Second) {
			a.LoadSelfUpdate(false)
		}
	})
}
