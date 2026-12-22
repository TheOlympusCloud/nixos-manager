package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	jobTimeout   = 30 * time.Minute
	checkTimeout = 3 * time.Hour // a check builds the machines a change touches; a new kernel can take a while
	isoTimeout   = 3 * time.Hour // an installer ISO compresses a whole system
	maxOutput    = 8 << 20       // per job; nix -L can be chatty
	keepJobs     = 50
	queueLength  = 256  // per lane; skipped model jobs keep their slot until the worker drains them
	keepChecks   = 1000 // passed trees remembered; the oldest are forgotten first
)

// Jobs runs Nix commands in five lanes, each one job at a time in submission
// order: checks, which build machines and can take long; the systems deployed
// machines should run, for Deployments; installer ISOs (iso.go); option values,
// often of one machine; and everything else (the fleet model, search indexes,
// lock and update), so none queues behind the others' whole jobs. Their Nix
// processes that evaluate still take turns, EvalJobs at a time (slot), to bound
// memory: a machine of one job, then what another job waits for. It
// keeps the jobs' output for the UI and MCP, and remembers which staged trees
// passed a check, in checks.json once PersistChecks has named it.
type Jobs struct {
	Repo   *Repo
	Nix    string // nix binary
	Nixfmt string // nixfmt binary
	// EvalJobs is how many Nix processes that evaluate run at once, in every
	// lane together (slot). Each machine is a whole NixOS evaluation, which can
	// take a gigabyte of memory. Set it before the first job.
	EvalJobs int
	// Releases is the bucket of NixOS releases package search reads
	// (NixOSReleases when ""); tests serve their own.
	Releases string
	// DiskPaths are where Nix and this server write: no Nix job is queued while
	// one has less than MinFree bytes left (roomForNix).
	DiskPaths []string
	MinFree   uint64
	// GCRoots is the folder where a check keeps each machine's last built system
	// from Nix's garbage collector, so the binary cache can still serve it; ""
	// keeps none.
	GCRoots string
	// EvalOnly makes checks evaluate and dry-build the machines a change
	// touches without building them (checks.build = false): each machine
	// builds itself when comin deploys it.
	EvalOnly bool

	statfs    func(path string) (free, total uint64, err error) // diskFree; tests replace it
	slotsOnce sync.Once
	slots     chan struct{} // one per Nix process that may evaluate now

	light    atomic.Bool // light mode (light.go)
	modePath string      // where SetLight saves it; "" keeps it in memory only
	evalDir  string      // where evaluations are kept over a restart (evalcache.go); "" keeps none

	mu           sync.Mutex
	jobs         []*Job // oldest first
	nextID       int
	passed       map[string]CheckPass // by tree
	passedOrder  []string             // the passed trees, oldest first
	checksPath   string               // "" keeps them in memory only
	queue        chan *Job            // every kind without a lane of its own
	checkQueue   chan *Job
	systemQueue  chan *Job
	isoQueue     chan *Job
	valuesQueue  chan *Job
	systems      map[string]SystemEval // by commit/host
	systemOrder  []string
	closures     map[string]closureEntry // by "from to" system paths
	closureOrder []string
	models       map[string]*Model // by git tree
	retry        *Model            // replaced by Evaluate again: the next evaluation of its tree keeps what evaluated
	modelOrder   []string
	indexes      map[string]any   // search indexes by key
	indexErrs    map[string]error // why the last build of an index failed
	valuesOrder  []string         // option value results, oldest first
	onCommit     func(*Job)       // told of every check of a commit CheckCommit queues
}

func newJobs(repo *Repo) *Jobs {
	j := &Jobs{Repo: repo, Nix: "nix", Nixfmt: "nixfmt", EvalJobs: 1, DiskPaths: []string{"/nix/store"}, MinFree: DefaultMinFree, passed: map[string]CheckPass{}, models: map[string]*Model{}, indexes: map[string]any{}, indexErrs: map[string]error{},
		queue: make(chan *Job, queueLength), checkQueue: make(chan *Job, queueLength), systemQueue: make(chan *Job, queueLength), isoQueue: make(chan *Job, queueLength), valuesQueue: make(chan *Job, queueLength), systems: map[string]SystemEval{}}
	go j.worker(j.queue)
	go j.worker(j.checkQueue)
	go j.worker(j.systemQueue)
	go j.worker(j.isoQueue)
	go j.worker(j.valuesQueue)
	return j
}

// JobRequest asks for one of:
//   - "check": nix flake check on the staged changes, a build of every machine whose
//     system they change compared with what is pushed, then a dry build of each target
//     attribute; or, with Commit, the same for a commit (see CheckCommit);
//   - "lock": nix flake lock of the working copy;
//   - "update": nix flake update of Inputs (all when empty) of the working copy.
//
// The server's own work adds "update-branch": nix flake update of every input
// of a commit's tree, whose flake.lock becomes the job's Result (updates.go).
type JobRequest struct {
	Kind    string   `json:"kind"`
	Targets []string `json:"targets,omitempty"`
	Inputs  []string `json:"inputs,omitempty"`
	Host    string   `json:"host,omitempty"`  // options index jobs
	Names   []string `json:"names,omitempty"` // option value jobs
	Hosts   []string `json:"hosts,omitempty"`
	// Commit is a commit to check instead of the staged changes: a full SHA.
	Commit string `json:"commit,omitempty"`
	// Branch is the branch a webhook saw Commit pushed to. Never from a client.
	Branch string `json:"-"`
	// Base is the tree the machines are compared with, recorded when a check is
	// queued: the one a push lands on, or for a commit, the newest checked tree
	// before it. Never from a client.
	Base string `json:"-"`
}

type Job struct {
	ID  string
	Req JobRequest

	mu       sync.Mutex
	tree     string
	key      string      // what a model or index job computes
	skip     atomic.Bool // set while queued when the result would be outdated
	keep     atomic.Bool // a request for a commit waits on it too: never skipped
	state    string
	stop     context.CancelCauseFunc // ends a running job's context (Cancel)
	started  time.Time
	finished time.Time
	summary  *CheckSummary                     // a check's, once it ran
	failed   []string                          // the configurations a fleet evaluation could not evaluate
	result   []byte                            // an update-branch job's new flake.lock
	changes  []InputChange                     // what a lock or update changed in flake.lock
	do       func(context.Context, *Job) error // an iso job's work
	out      []byte
	changed  chan struct{} // closed and replaced on every write
	done     chan struct{}
}

type JobInfo struct {
	ID       string        `json:"id"`
	Kind     string        `json:"kind"`
	State    string        `json:"state"` // queued, running, passed, failed, cancelled
	Targets  []string      `json:"targets"`
	Inputs   []string      `json:"inputs,omitempty"`
	Host     string        `json:"host,omitempty"` // an options index's or an installer ISO's machine
	Tree     string        `json:"tree,omitempty"`
	Commit   string        `json:"commit,omitempty"` // a check of a commit, not of the staged changes
	Branch   string        `json:"branch,omitempty"` // the branch a webhook saw Commit pushed to
	Started  time.Time     `json:"started,omitzero"`
	Finished time.Time     `json:"finished,omitzero"`
	Summary  *CheckSummary `json:"summary,omitempty"`
	// Failed are the machines and homes an evaluation of the fleet (kind model)
	// could not evaluate: it passes with the others.
	Failed []string `json:"failed,omitempty"`
	// Changes are the flake inputs a lock or update changed, once it ran.
	Changes []InputChange `json:"changes,omitempty"`
	Output  string        `json:"output,omitempty"`
}

func newJob(id string, req JobRequest) *Job {
	return &Job{ID: id, Req: req, state: "queued", changed: make(chan struct{}), done: make(chan struct{})}
}

func (j *Job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if room := maxOutput - len(j.out); room <= 0 {
		return len(p), nil
	} else if len(p) > room {
		j.out = append(j.out, p[:room]...)
		j.out = append(j.out, "\n[output truncated]\n"...)
	} else {
		j.out = append(j.out, p...)
	}
	close(j.changed)
	j.changed = make(chan struct{})
	return len(p), nil
}

// Read returns output from offset on, whether the job has finished, and a
// channel that is closed when more output arrives.
func (j *Job) Read(offset int) ([]byte, bool, <-chan struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var chunk []byte
	if offset < len(j.out) {
		chunk = bytes.Clone(j.out[offset:])
	}
	return chunk, ended(j.state), j.changed
}

// ended says whether a job in this state has finished.
func ended(state string) bool { return state == "passed" || state == "failed" || state == "cancelled" }

// Result is the new flake.lock of an update-branch job that passed.
func (j *Job) Result() []byte {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.result
}

// Done is closed when the job has finished.
func (j *Job) Done() <-chan struct{} { return j.done }

func (j *Job) Info(withOutput bool) JobInfo {
	j.mu.Lock()
	defer j.mu.Unlock()
	info := JobInfo{ID: j.ID, Kind: j.Req.Kind, State: j.state, Targets: j.Req.Targets, Inputs: j.Req.Inputs, Host: j.Req.Host, Tree: j.tree, Commit: j.Req.Commit, Branch: j.Req.Branch,
		Started: j.started, Finished: j.finished, Summary: j.summary, Failed: j.failed, Changes: j.changes}
	if info.Targets == nil {
		info.Targets = []string{}
	}
	if withOutput {
		info.Output = string(j.out)
	}
	return info
}

// finish sets the job's final state and tells its readers.
func (j *Job) finish(state string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.end(state)
}

// end is finish with j.mu held.
func (j *Job) end(state string) {
	j.state, j.finished = state, time.Now()
	close(j.changed)
	j.changed = make(chan struct{})
	close(j.done)
}

// errCancelled is the cause of a cancelled job's context.
var errCancelled = errors.New("stopped: cancelled")

// cancelled says whether ctx is a job's that Cancel stopped.
func cancelled(ctx context.Context) bool { return errors.Is(context.Cause(ctx), errCancelled) }

// stopped is why a job whose context ended stopped: cancelled, or out of time.
func stopped(ctx context.Context, what string) error {
	if cancelled(ctx) {
		return errCancelled
	}
	return fmt.Errorf("stopped: the %s ran out of time", what)
}

// Await waits for a job a request needs, until ctx ends; a cancelled job is an error.
func Await(ctx context.Context, j *Job) error {
	select {
	case <-j.Done():
		if j.Info(false).State == "cancelled" {
			return errorf(ErrConflict, "job %s was cancelled", j.ID)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Lookup is Get with the error to show when there is no such job.
func (js *Jobs) Lookup(id string) (*Job, error) {
	if j, ok := js.Get(id); ok {
		return j, nil
	}
	return nil, errorf(ErrNotFound, "no job %s: the server keeps the last %d jobs, and none from before a restart", id, keepJobs)
}

// Cancel stops a queued or running job: a queued one ends at once, a running
// one when its Nix processes, killed with their process group, have exited.
func (js *Jobs) Cancel(id string) (*Job, error) {
	j, err := js.Lookup(id)
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	switch j.state {
	case "queued":
		j.out = append(j.out, "Cancelled before it started.\n"...)
		j.end("cancelled")
	case "running":
		j.stop(errCancelled)
	default:
		return nil, errorf(ErrConflict, "job %s already finished: %s", id, j.state)
	}
	return j, nil
}

var inputName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_'-]*$`)

// Submit validates and queues a job. A check records the staged tree and the
// tree a push lands on now, so later staging or fetching does not change what
// it validates.
func (js *Jobs) Submit(ctx context.Context, req JobRequest) (*Job, error) {
	var tree string
	req.Base, req.Branch = "", ""
	if req.Commit != "" && req.Kind != "check" {
		return nil, errorf(ErrInvalid, "only a check takes a commit")
	}
	switch req.Kind {
	case "check":
		if req.Commit != "" {
			if len(req.Targets) > 0 {
				return nil, errorf(ErrInvalid, "a check of a commit builds the machines it changes; it takes no extra targets")
			}
			job, pass, err := js.CheckCommit(ctx, req.Commit, "")
			if pass != nil {
				return nil, errorf(ErrConflict, "commit %.7s already passed a check", req.Commit)
			}
			return job, err
		}
		for _, t := range req.Targets {
			if t == "" || strings.ContainsAny(t, "\x00\r\n") {
				return nil, errorf(ErrInvalid, "invalid target %q", t)
			}
		}
		js.Repo.mu.Lock()
		var err error
		tree, err = js.Repo.stagedTree(ctx)
		if err == nil {
			req.Base, err = js.pushedBase(ctx)
		}
		js.Repo.mu.Unlock()
		if err != nil {
			return nil, err
		}
	case "lock":
	case "update":
		for _, in := range req.Inputs {
			if !inputName.MatchString(in) {
				return nil, errorf(ErrInvalid, "invalid input name %q", in)
			}
		}
	default:
		return nil, errorf(ErrInvalid, "unknown job kind %q (want check, lock or update)", req.Kind)
	}
	js.mu.Lock()
	defer js.mu.Unlock()
	// A retry of the same request (a client whose call timed out) gets the job already waiting or running.
	for _, j := range js.jobs {
		if j.Req.Kind == req.Kind && j.Req.Commit == "" && j.tree == tree && j.Req.Base == req.Base && sameSet(j.Req.Targets, req.Targets) && sameSet(j.Req.Inputs, req.Inputs) && !j.finishedState() {
			return j, nil
		}
	}
	return js.enqueue(req, tree, "")
}

// sameSet says whether a and b hold the same strings, in any order.
func sameSet(a, b []string) bool {
	return slices.Equal(slices.Compact(slices.Sorted(slices.Values(a))), slices.Compact(slices.Sorted(slices.Values(b))))
}

// enqueue queues a job in its lane; js.mu must be held.
func (js *Jobs) enqueue(req JobRequest, tree, key string) (*Job, error) {
	return js.enqueueDo(req, tree, key, nil)
}

// enqueueDo is enqueue for a job whose work is do; js.mu must be held.
func (js *Jobs) enqueueDo(req JobRequest, tree, key string, do func(context.Context, *Job) error) (*Job, error) {
	if err := js.roomForNix(); err != nil {
		return nil, err
	}
	js.nextID++
	job := newJob(fmt.Sprintf("j%d", js.nextID), req)
	job.tree, job.key, job.do = tree, key, do
	lane := js.queue
	switch req.Kind {
	case "check":
		lane = js.checkQueue
	case "system":
		lane = js.systemQueue
	case "iso":
		lane = js.isoQueue
	case "values":
		lane = js.valuesQueue
	}
	select {
	case lane <- job:
	default:
		return nil, errorf(ErrConflict, "too many jobs are waiting; try again when they finish")
	}
	js.jobs = append(js.jobs, job)
	// Forget the oldest finished jobs; one lane may finish many while the other runs a long one.
	for len(js.jobs) > keepJobs {
		i := slices.IndexFunc(js.jobs, (*Job).finishedState)
		if i < 0 {
			break
		}
		js.jobs = slices.Delete(js.jobs, i, i+1)
	}
	return job, nil
}

// List returns the jobs newest first, without their output.
func (js *Jobs) List() []JobInfo {
	js.mu.Lock()
	defer js.mu.Unlock()
	out := make([]JobInfo, 0, len(js.jobs))
	for i := len(js.jobs) - 1; i >= 0; i-- {
		out = append(out, js.jobs[i].Info(false))
	}
	return out
}

func (js *Jobs) Get(id string) (*Job, bool) {
	js.mu.Lock()
	defer js.mu.Unlock()
	for _, j := range js.jobs {
		if j.ID == id {
			return j, true
		}
	}
	return nil, false
}

// Passed reports whether a check passed for exactly this staged tree.
func (js *Jobs) Passed(tree string) bool {
	_, ok := js.PassOf(tree)
	return ok
}

// PassOf returns the check that passed for exactly this tree.
func (js *Jobs) PassOf(tree string) (CheckPass, bool) {
	js.mu.Lock()
	defer js.mu.Unlock()
	p, ok := js.passed[tree]
	return p, ok
}

type checksFile struct {
	Checks []CheckPass `json:"checks"` // oldest first
	// Passed are trees that passed a check before checks built the machines:
	// they only evaluated, so they no longer count.
	Passed []string `json:"passed,omitempty"`
}

// PersistChecks loads the trees that passed a check from path and saves every
// new one there, so a restart does not ask for the checks again. An unreadable
// file only means running checks again, so it is reported and then replaced.
func (js *Jobs) PersistChecks(path string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var f checksFile
	if err == nil {
		if err := json.Unmarshal(b, &f); err != nil {
			slog.Warn("cannot read the passed checks; they must run again", "file", path, "err", err)
			f = checksFile{}
		}
	}
	if len(f.Passed) > 0 {
		slog.Info("checks that passed before checks built the machines only evaluated; they must run again", "count", len(f.Passed))
	}
	js.mu.Lock()
	defer js.mu.Unlock()
	js.checksPath = path
	for _, p := range f.Checks {
		js.pass(p)
	}
	return nil
}

// pass records a passed check as the newest and returns the list to save;
// js.mu must be held.
func (js *Jobs) pass(p CheckPass) []CheckPass {
	js.passedOrder = append(slices.DeleteFunc(js.passedOrder, func(t string) bool { return t == p.Tree }), p.Tree)
	js.passed[p.Tree] = p
	if n := len(js.passedOrder) - keepChecks; n > 0 {
		for _, t := range js.passedOrder[:n] {
			delete(js.passed, t)
		}
		js.passedOrder = slices.Delete(js.passedOrder, 0, n)
	}
	out := make([]CheckPass, len(js.passedOrder))
	for i, t := range js.passedOrder {
		out[i] = js.passed[t]
	}
	return out
}

func (js *Jobs) worker(lane <-chan *Job) {
	for job := range lane {
		job.mu.Lock()
		switch {
		case job.state != "queued": // cancelled while it waited
			job.mu.Unlock()
			continue
		case job.skip.Load():
			job.out = append(job.out, "Skipped: the files changed again before this evaluation started.\n"...)
			job.end("failed")
			job.mu.Unlock()
			continue
		}
		ctx, stop := context.WithCancelCause(context.Background())
		job.state, job.started, job.stop = "running", time.Now(), stop
		job.mu.Unlock()
		err := js.run(ctx, job)
		halted := err != nil && cancelled(ctx)
		stop(nil)
		if halted {
			err = errCancelled // whatever the killed command said
		}
		if err != nil {
			fmt.Fprintf(job, "\n%v\n", err)
		}
		if err == nil && job.Req.Kind == "check" {
			js.mu.Lock()
			sum := job.Info(false).Summary
			passed, path := js.pass(CheckPass{Tree: job.tree, Base: job.Req.Base, Built: sum.Built, EvaluatedOnly: sum.EvaluatedOnly}), js.checksPath
			js.mu.Unlock()
			if path != "" { // only the check lane saves, so the writes cannot overtake each other
				b, _ := json.Marshal(checksFile{Checks: passed}) // strings always marshal
				if err := writeAtomic(path, b); err != nil {
					fmt.Fprintf(job, "\nThe check passed, but saving that failed (%v): after a restart it must run again.\n", err)
				}
			}
		}
		state := "failed"
		switch {
		case err == nil:
			state = "passed"
		case halted:
			state = "cancelled"
		}
		job.finish(state)
	}
}

func (js *Jobs) nixArgs(args ...string) []string {
	return append([]string{"--extra-experimental-features", "nix-command flakes"}, args...)
}

// nixCmd runs nix with args (nixArgs included). When ctx ends, nix and what it
// started are killed, and Wait returns even if a child keeps the output open.
func (js *Jobs) nixCmd(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, js.Nix, args...)
	// An evaluation keeps a core busy for minutes: the server and git, which answer
	// the machines and the views, go first. The kernel lowers its disk priority with it.
	if nice, err := exec.LookPath("nice"); err == nil && cmd.Err == nil {
		cmd.Path, cmd.Args = nice, append([]string{"nice", "-n", "19"}, cmd.Args...)
	}
	ownGroup(cmd)
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

func (js *Jobs) run(ctx context.Context, job *Job) error {
	timeout := jobTimeout
	switch job.Req.Kind {
	case "check":
		timeout = checkTimeout
	case "iso":
		timeout = isoTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch job.Req.Kind {
	case "iso":
		return job.do(ctx, job)
	case "check":
		return js.runCheck(ctx, job)
	case "model":
		return js.runModel(ctx, job)
	case "packages", "options":
		return js.runIndex(ctx, job)
	case "values":
		return js.runValues(ctx, job)
	case "system":
		return js.runSystems(ctx, job)
	}
	var dir string
	var steps [][]string
	var after func() error // once every step passed
	switch job.Req.Kind {
	case "lock", "update", "update-branch":
		// Nix copies a path: flake whole into the world-readable store, so it gets an
		// export, never the working copy with .git and stray files. Repo.mu is held
		// only to export and to copy flake.lock back, not for the whole download.
		tree, base := job.tree, map[string]string(nil) // update-branch: a commit's tree, nothing written back
		if job.Req.Kind != "update-branch" {
			var err error
			if tree, base, err = js.Repo.lockSource(ctx); err != nil {
				return err
			}
		}
		src, cleanup, err := js.snapshot(ctx, tree)
		if err != nil {
			return err
		}
		defer cleanup()
		dir = src
		old, _ := os.ReadFile(filepath.Join(src, "flake.lock")) // none before the first lock
		if job.Req.Kind == "lock" {
			steps = append(steps, js.nixArgs("flake", "lock", "path:"+src))
		} else {
			steps = append(steps, js.nixArgs(append(append([]string{"flake", "update"}, job.Req.Inputs...), "--flake", "path:"+src)...))
		}
		after = func() error {
			lock, err := os.ReadFile(filepath.Join(src, "flake.lock"))
			if err != nil {
				return fmt.Errorf("nix wrote no flake.lock: %v", err)
			}
			if now, err := parseInputs(lock); err == nil {
				before, _ := parseInputs(old) // none, or unreadable: every input counts as added
				job.mu.Lock()
				job.changes = DiffInputs(before, now)
				job.mu.Unlock()
			}
			if job.Req.Kind == "update-branch" {
				job.mu.Lock()
				job.result = lock
				job.mu.Unlock()
				return nil
			}
			return js.Repo.putLock(base, lock)
		}
	}
	for _, args := range steps {
		if err := js.step(ctx, job, dir, args); err != nil {
			return err
		}
	}
	if after != nil {
		if err := after(); err != nil {
			return err
		}
	}
	fmt.Fprintln(job, "\nAll steps passed.")
	return nil
}

// step runs one nix command in dir, its output going to the job's.
func (js *Jobs) step(ctx context.Context, job *Job, dir string, args []string) error {
	fmt.Fprintf(job, "$ nix %s\n", strings.Join(args[2:], " "))
	cmd := js.nixCmd(ctx, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = job, job
	run := js.runNix
	if args[2] == "flake" && args[3] != "check" { // lock and update only read flake.nix's inputs: little memory
		run = func(context.Context, *exec.Cmd) error { return cmd.Run() }
	}
	if err := run(ctx, cmd); err != nil {
		if ctx.Err() != nil {
			return stopped(ctx, "job")
		}
		return fmt.Errorf("failed: %v", err)
	}
	return nil
}

// Target is a buildable flake output that a check can dry-build.
type Target struct {
	Kind string `json:"kind"` // nixos, home or darwin
	Name string `json:"name"`
	Attr string `json:"attr"`
}

var plainAttr = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_'-]*$`)

func attrName(n string) string {
	if plainAttr.MatchString(n) {
		return n
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `${`, `\${`).Replace(n) + `"`
}

// Targets lists the NixOS, home-manager and nix-darwin configurations of the
// staged flake.
func (js *Jobs) Targets(ctx context.Context) ([]Target, error) {
	if err := js.roomForNix(); err != nil {
		return nil, err
	}
	js.Repo.mu.Lock()
	tree, err := js.Repo.stagedTree(ctx)
	js.Repo.mu.Unlock()
	if err != nil {
		return nil, err
	}
	src, cleanup, err := js.snapshot(ctx, tree)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	names, err := js.discover(ctx, src)
	if err != nil {
		return nil, err
	}
	targets := []Target{}
	for _, k := range []struct{ kind, prefix, suffix string }{
		{"nixos", "nixosConfigurations.", ".config.system.build.toplevel"},
		{"home", "homeConfigurations.", ".activationPackage"},
		{"darwin", "darwinConfigurations.", ".system"},
	} {
		for _, n := range names[k.kind] {
			targets = append(targets, Target{Kind: k.kind, Name: n, Attr: k.prefix + attrName(n) + k.suffix})
		}
	}
	return targets, nil
}

func lastLine(b []byte) []byte {
	lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	return lines[len(lines)-1]
}

// Format runs nixfmt on content.
func (js *Jobs) Format(ctx context.Context, content string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, js.Nixfmt)
	cmd.Stdin = strings.NewReader(content)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return "", fmt.Errorf("running nixfmt: %w", err)
		}
		return "", errorf(ErrSyntax, "nixfmt: %s", strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
