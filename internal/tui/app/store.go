package app

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
)

// Store is what the console knows. The views read it; the actions change it.
type Store struct {
	NeedLogin bool
	Info      *api.Info // nil until the server answered
	Offline   string    // why the server cannot be reached; "" while it can
	Status    *core.Status
	Entries   []core.Entry // the repository's files
	Jobs      []core.JobInfo
	Shown     string   // the job whose log Changes, Inputs or Machines shows
	Selected  []string // the machines a check builds; none: those that change
	// Targets are what a check can also dry-build; read when Changes first lists them.
	Targets Res[[]core.Target]
	// LogVersion changes whenever the history may have.
	LogVersion int

	// The files open in Code.
	Files  []*File
	Active string

	Fleet
	Health
	Deploys
	Updating SelfUpdate
	Draft    Draft
	Busy     string // the repository action under way: pull, push, revert, merge, switch, branch, try, end

	ticker    string // the bottom line: what the server or this program last did
	noted     bool   // the ticker answers the last key or click: it goes before the focused control's hint
	jobLine   string
	starting  int
	watching  bool
	jobPoll   int
	jobStates map[string]string
}

// File is a file open in Code. While Dirty, Text has edits the server does not have.
type File struct {
	Path, Hash, Text string
	Dirty            bool
	Conflict         bool // the file changed on the server meanwhile
	saving           bool
	editing          bool // the editor has it: Text and Hash stay what the edit is made from
}

// Draft is the commit message being written in Changes: a merge or a revert
// prefills it. PushTree is the staged tree of a rollback; committing exactly it
// goes on to the push.
type Draft struct{ Message, PushTree string }

func (s *Store) init() {
	s.jobStates = map[string]string{}
	s.Fleet.init()
	s.Health.Fixing = map[string]*Fix{}
}

func isLoggedOut(err error) bool { return api.Is(err, http.StatusUnauthorized) }

// unreachable says whether err is no answer at all.
func unreachable(err error) bool {
	var e *api.Error
	return errors.As(err, &e) && e.Status == 0
}

// ---- refresh ----

// RefreshStatus reads what git says; it follows everything that may have
// changed the working copy, so the machines are evaluated again too.
func (a *App) RefreshStatus() {
	st, err := a.API.Status()
	if err != nil {
		a.Report(err, "")
		return
	}
	a.Status = &st
	a.scheduleModel()
}

// RefreshTree reads the list of files.
func (a *App) RefreshTree() {
	es, err := a.API.Tree()
	if err != nil {
		a.Report(err, "")
		return
	}
	a.Entries = es
}

// Refresh reads both, and the files open in Code.
func (a *App) Refresh() { a.All(a.RefreshStatus, a.RefreshTree, a.SyncFiles) }

// Act runs an action, shows its error, then reads whatever it may have changed.
func (a *App) Act(fn func() error) bool {
	err := fn()
	a.Report(err, "")
	a.Refresh()
	return err == nil
}

// Start reads what every view needs, trying until the server answers.
func (a *App) Start() {
	a.starting++
	for mine := a.starting; ; {
		info, err := a.API.Info()
		if mine != a.starting {
			return
		}
		if err == nil {
			a.Info = &info
			break
		}
		if isLoggedOut(err) {
			a.Offline = ""
			return
		}
		a.Offline = err.Error()
		if !a.Sleep(3 * time.Second) {
			return
		}
	}
	a.Offline = ""
	a.watch()
	a.All(a.Refresh, a.RefreshJobs, a.LoadDeployments)
}

// watch keeps what changes by itself fresh, for as long as the console runs.
func (a *App) watch() {
	if a.watching {
		return
	}
	a.watching = true
	loop := func(fn func() time.Duration) {
		a.Go(func() {
			for wait := time.Duration(0); a.Sleep(wait); {
				if wait = time.Second; !a.NeedLogin && a.Info != nil {
					wait = fn()
				}
			}
		})
	}
	loop(a.pollStatus)
	loop(a.pollDeployments)
	loop(a.pollSelfUpdate)
}

// pollStatus notices pushes and edits made elsewhere, and a server that is gone.
func (a *App) pollStatus() time.Duration {
	before := a.Status
	if a.Busy != "" || before == nil && a.Offline == "" {
		return time.Second
	}
	now, err := a.API.Status()
	switch {
	case unreachable(err):
		a.Offline = err.Error()
		return 3 * time.Second
	case err != nil:
		return 15 * time.Second
	case a.Offline != "": // it is back, perhaps as another version
		a.Offline = ""
		a.dropToast("offline")
		a.All(a.Refresh, a.RefreshJobs, a.LoadModel, a.LoadDeployments, func() { a.LoadSelfUpdate(false) })
	case a.Status != before: // an action refreshed it meanwhile
	case now.StagedTree != before.StagedTree || now.Branch != before.Branch: // the files moved
		a.Refresh()
		a.LogVersion++
	case now.Behind != before.Behind || now.Ahead != before.Ahead || now.Upstream != before.Upstream:
		a.Status = &now
	}
	return 15 * time.Second
}

// LogIn trades the password for a session and starts.
func (a *App) LogIn(password string) error {
	err := a.API.Login(password)
	var refused *api.Error
	if errors.As(err, &refused) {
		return err
	}
	a.NeedLogin = false
	a.into = true
	if err != nil {
		a.Report(err, "Session not kept")
	}
	a.Go(a.Start)
	return nil
}

// LogOut ends the session.
func (a *App) LogOut() {
	if dirty := a.DirtyFiles(); len(dirty) > 0 && !a.Confirm(Spec{
		Title: "Log out", Message: "Discard unsaved changes in " + strings.Join(dirty, ", ") + "?", OK: "Discard and log out", Danger: true,
	}) {
		return
	}
	if err := a.API.Logout(); err != nil {
		a.Report(err, "")
		return
	}
	a.forget()
	a.Files, a.Active, a.Info, a.NeedLogin = nil, "", nil, true
	a.view, a.kept = nil, map[string]View{} // a view may show a secret; the next login starts anew
}

// ---- files ----

// DirtyFiles are the paths of the open files with edits that are not saved.
func (a *App) DirtyFiles() []string {
	var out []string
	for _, f := range a.Files {
		if f.Dirty {
			out = append(out, f.Path)
		}
	}
	return out
}

// OpenedFile is the open file at a path, or nil.
func (a *App) OpenedFile(p string) *File {
	if i := slices.IndexFunc(a.Files, func(f *File) bool { return f.Path == p }); i >= 0 {
		return a.Files[i]
	}
	return nil
}

// OpenFile opens a file in Code; nil when it cannot be read.
func (a *App) OpenFile(p string) *File {
	f := a.OpenedFile(p)
	if f == nil {
		in, err := a.API.File(p)
		if err != nil {
			a.Report(err, "")
			return nil
		}
		if f = a.OpenedFile(p); f == nil {
			f = &File{Path: p, Hash: in.Hash, Text: in.Content}
			a.Files = append(a.Files, f)
		}
	}
	a.Active = p
	return f
}

// CloseFile closes a file, asking first when it has unsaved edits.
func (a *App) CloseFile(f *File) {
	if f.Dirty && !a.Confirm(Spec{
		Title: "Unsaved changes", Message: f.Path + " has unsaved changes. Close it and lose them?", OK: "Close without saving", Danger: true,
	}) {
		return
	}
	a.dropFile(f)
}

func (a *App) dropFile(f *File) {
	i := slices.Index(a.Files, f)
	if i < 0 {
		return
	}
	a.Files = slices.Delete(a.Files, i, i+1)
	if a.Active == f.Path {
		a.Active = ""
		if n := len(a.Files); n > 0 {
			a.Active = a.Files[min(i, n-1)].Path
		}
	}
}

// EditFile opens a file in the user's editor and saves it once that closes.
func (a *App) EditFile(p string) {
	f := a.OpenFile(p)
	if f == nil || f.saving || f.editing {
		return
	}
	before, base := f.Text, f.Hash
	f.editing = true
	text, err := a.Edit(f.Path, before)
	f.editing = false
	edited := text != before
	if edited {
		f.Text, f.Hash, f.Dirty = text, base, true
	}
	switch {
	case err != nil && edited:
		a.Report(fmt.Errorf("%w. What you changed is kept, but not saved.", err), "Editing "+f.Path+" failed")
	case err != nil:
		a.Report(err, "Editing "+f.Path+" failed")
	case f.Dirty:
		a.SaveFile(f, false)
	default:
		a.Note(f.Path + " is unchanged")
	}
	if f.Conflict && !f.Dirty { // nothing of ours to keep: take what the server has
		f.Conflict = false
		a.SyncFiles()
	}
}

// SaveFile writes an open file; overwrite replaces what someone else saved meanwhile.
func (a *App) SaveFile(f *File, overwrite bool) {
	if f.saving { // a second save would send a stale hash and report a false conflict
		return
	}
	f.saving = true
	text := f.Text
	err := func() error {
		base := f.Hash
		if overwrite {
			in, err := a.API.File(f.Path)
			if err != nil && !api.Is(err, http.StatusNotFound) {
				return err
			}
			base = in.Hash
		}
		hash, err := a.API.SaveFile(f.Path, text, base)
		if err == nil {
			f.Hash, f.Dirty, f.Conflict = hash, f.Text != text, false
			a.Note("Saved " + f.Path)
		}
		return err
	}()
	f.saving = false
	if api.Is(err, http.StatusConflict) {
		f.Conflict = true
		a.Open(CodeLink(f.Path)) // it offers to reload or to overwrite
	} else {
		a.Report(err, "Saving "+f.Path+" failed")
	}
	a.All(a.RefreshStatus, a.RefreshTree)
}

// ReloadFile drops the edits of an open file for what the server has.
func (a *App) ReloadFile(f *File) {
	in, err := a.API.File(f.Path)
	if err != nil {
		a.Report(err, "Reloading "+f.Path+" failed")
		return
	}
	f.Text, f.Hash, f.Dirty, f.Conflict = in.Content, in.Hash, false, false
}

// FormatFile formats an open file with nixfmt and saves it.
func (a *App) FormatFile(f *File) {
	before := f.Text
	out, err := a.API.Format(before)
	switch {
	case api.Is(err, http.StatusUnprocessableEntity):
		a.Report(err, "nixfmt could not format the file")
	case err != nil:
		a.Report(err, "Format failed")
	case f.Text != before:
		a.Toast(Toast{Text: "The file changed while formatting; try again."})
	case out == before:
		a.Note("Already formatted")
	default:
		f.Text, f.Dirty = out, true
		a.SaveFile(f, false)
	}
}

// SyncFiles catches the open files up with git and with other people's edits.
func (a *App) SyncFiles() {
	var fns []func()
	for _, f := range a.Files {
		fns = append(fns, func() {
			was := f.Hash
			in, err := a.API.File(f.Path)
			ours := f.Dirty || f.editing
			switch {
			case f.Hash != was: // saved meanwhile: the answer may be from before that
			case err == nil && (in.Hash == f.Hash || f.saving):
			case api.Is(err, http.StatusNotFound) && !ours:
				a.dropFile(f)
			case err != nil && !api.Is(err, http.StatusNotFound):
				a.Report(err, "")
			case ours:
				f.Conflict = true
			default:
				f.Text, f.Hash = in.Content, in.Hash
			}
		})
	}
	a.All(fns...)
}

func cleanPath(p string) string { return strings.Trim(strings.TrimSpace(p), "/") }

func inFolder(folder string) string {
	if folder == "" {
		return ""
	}
	return folder + "/"
}

// NewFile asks for a path and creates an empty file there.
func (a *App) NewFile(folder string) {
	p := cleanPath(a.Prompt(Spec{Title: "New file", OK: "Create"}, "Path", inFolder(folder)))
	if p != "" && a.Act(func() error { _, err := a.API.SaveFile(p, "", ""); return err }) {
		a.OpenFile(p)
	}
}

// NewFolder asks for a path and creates a folder there.
func (a *App) NewFolder(folder string) {
	p := cleanPath(a.Prompt(Spec{Title: "New folder", OK: "Create"}, "Path", inFolder(folder)))
	if p != "" {
		a.Act(func() error { return a.API.Mkdir(p) })
	}
}

func (a *App) openWithin(p string) (files []*File, dirty string) {
	for _, f := range a.Files {
		if logic.Within(f.Path, p) {
			files = append(files, f)
			if f.Dirty && dirty == "" {
				dirty = f.Path
			}
		}
	}
	return files, dirty
}

// MovePath renames or moves a file or folder, and what is open of it.
func (a *App) MovePath(from string) {
	open, dirty := a.openWithin(from)
	if dirty != "" {
		a.Toast(Toast{Kind: ToastError, Text: "Save or close " + dirty + " before moving it."})
		return
	}
	to := cleanPath(a.Prompt(Spec{Title: "Rename or move", OK: "Move"}, "New path", from))
	if to == "" || to == from {
		return
	}
	if err := a.API.Move(from, to); err != nil {
		a.Report(err, "")
		return
	}
	for _, f := range open {
		moved := to + strings.TrimPrefix(f.Path, from)
		if a.Active == f.Path {
			a.Active = moved
		}
		f.Path = moved
	}
	a.Refresh()
}

// DeletePath deletes a file or folder, once confirmed.
func (a *App) DeletePath(p string, dir bool) {
	open, dirty := a.openWithin(p)
	s := Spec{Title: "Delete file", Message: "Delete " + p + "?", OK: "Delete", Danger: true}
	if dir {
		s.Title, s.Message = "Delete folder", "Delete "+p+" and everything in it?"
	}
	if dirty != "" {
		s.Message += " Unsaved changes in open files will be lost."
	}
	if !a.Confirm(s) {
		return
	}
	if err := a.API.Remove(p); err != nil {
		a.Report(err, "")
		return
	}
	for _, f := range open {
		a.dropFile(f)
	}
	a.Refresh()
}

// RestoreVersion puts a file back as it was in a commit, as an uncommitted change.
func (a *App) RestoreVersion(p, rev, short string) {
	f := a.OpenedFile(p)
	unsaved := ""
	if f != nil && f.Dirty {
		unsaved = " Unsaved edits in the open file will be lost."
	}
	if !a.Confirm(Spec{
		Title:   "Restore this version",
		Message: "Replace " + p + " in the working copy with its version from " + short + "?" + unsaved + " The result is an uncommitted change.",
		OK:      "Restore", Danger: true,
	}) {
		return
	}
	// The server only replaces the version we saw: the open file's, or what is there now.
	base := ""
	if f != nil {
		base = f.Hash
	} else if in, err := a.API.File(p); err == nil {
		base = in.Hash
	} else if !api.Is(err, http.StatusNotFound) {
		a.Report(err, "")
		return
	}
	if !a.Act(func() error { return a.API.Restore(p, rev, base) }) {
		return
	}
	if f != nil {
		a.ReloadFile(f)
	}
	a.Open(CodeLink(p))
	a.Note("Restored " + p + " from " + short)
}

// CodeLink is the route that shows a file in Code.
func CodeLink(p string) string { return "code/" + Link(strings.Split(path.Clean(p), "/")...) }

// MachineLink is the route of a machine, or of one of its tabs.
func MachineLink(parts ...string) string { return Link(append([]string{"machines"}, parts...)...) }

// ---- jobs ----

func active(state string) bool { return state == "queued" || state == "running" }

var jobRunning = map[string]string{"check": "Running the checks…", "lock": "Locking the flake inputs…", "update": "Updating the flake inputs…"}

var jobDone = map[string][2]string{
	"check":  {"Checks passed", "Checks failed"},
	"lock":   {"Flake inputs locked", "Locking the flake inputs failed"},
	"update": {"Flake inputs updated", "Updating the flake inputs failed"},
	"iso":    {"Installer ISO ready", "Building the installer ISO failed"},
}

// RefreshJobs reads the jobs, tells about those that ended, and goes on while any runs.
func (a *App) RefreshJobs() {
	a.jobPoll++
	mine := a.jobPoll
	jobs, err := a.API.Jobs()
	if err != nil {
		a.Report(err, "")
		return
	}
	a.Jobs = jobs
	// Compared with what any earlier call saw, so overlapping calls tell about an end only once.
	var finished []core.JobInfo
	running := false
	for _, j := range jobs {
		if active(a.jobStates[j.ID]) && !active(j.State) {
			finished = append(finished, j)
		}
		a.jobStates[j.ID] = j.State
		running = running || active(j.State)
	}
	for _, j := range finished {
		if done, ok := jobDone[j.Kind]; ok { // the others report through their own views
			a.jobEnded(j, done)
		}
	}
	if line := jobLine(jobs); line != a.jobLine {
		a.jobLine, a.ticker = line, line
	}
	if running && mine == a.jobPoll {
		a.Go(func() {
			if a.Sleep(2*time.Second) && mine == a.jobPoll {
				a.RefreshJobs()
			}
		})
	}
	if len(finished) > 0 {
		a.Refresh()
	}
}

func (a *App) jobEnded(j core.JobInfo, done [2]string) {
	t := Toast{Key: "job:" + j.ID, Actions: []Do{{"Show log", func() { a.ShowJob(j.ID, j.Kind) }}}}
	switch {
	case j.State == "cancelled":
		t.Text = logic.JobTitle(j) + " cancelled"
	case j.State == "passed":
		t.Kind, t.Text = ToastOK, done[0]
		if j.Commit != "" {
			t.Text = logic.JobTitle(j) + " passed its check"
		}
		if j.Kind == "update" {
			t.Actions = append([]Do{{"See what changed", func() { a.Open("inputs") }}}, t.Actions...)
		}
	default:
		t.Kind, t.Text = ToastError, done[1]
		if j.Commit != "" {
			t.Text = logic.JobTitle(j) + " failed its check"
		}
	}
	a.Toast(t)
}

var jobKinds = map[string]string{
	"check": "check", "lock": "lock the flake", "update": "update inputs", "update-branch": "scheduled update", "model": "evaluate the fleet",
	"options": "index the options", "packages": "index the packages", "values": "read option values", "iso": "installer ISO of",
}

// jobLine says in the bottom line what the server last did.
func jobLine(jobs []core.JobInfo) string {
	if len(jobs) == 0 {
		return ""
	}
	at := func(j core.JobInfo) time.Time {
		if !j.Finished.IsZero() {
			return j.Finished
		}
		return j.Started
	}
	j := slices.MaxFunc(jobs, func(a, b core.JobInfo) int { return at(a).Compare(at(b)) })
	s := jobKinds[j.Kind]
	if s == "" {
		s = j.Kind
	}
	switch {
	case j.Commit != "":
		s += " " + logic.Short(j.Commit)
	case len(j.Targets) > 0:
		s += " " + strings.Join(j.Targets, ", ")
	case j.Kind == "iso":
		s += " " + j.Host
	}
	if active(j.State) {
		return s + ": " + j.State + "…"
	}
	s += " " + j.State
	if j.Summary != nil {
		if n := len(j.Summary.EvaluatedOnly); n > 0 {
			return s + " · evaluated " + strconv.Itoa(n)
		}
		return s + " · built " + strconv.Itoa(len(j.Summary.Built))
	}
	return s
}

// ShowJob goes to a job's log: checks are in Changes, installer ISOs in
// Machines, updates and locks in Inputs.
func (a *App) ShowJob(id, kind string) {
	a.Shown = id
	switch kind {
	case "check":
		a.Open("changes")
	case "iso":
		a.Open("machines")
	default:
		a.Open("inputs")
	}
}

// StartJob starts a job, followed by one toast from start to end. It returns
// the job's id, "" when it did not start.
func (a *App) StartJob(req core.JobRequest) string {
	id, err := a.API.CreateJob(req)
	if err != nil {
		what := req.Kind
		if what == "check" {
			what = "checks"
		}
		a.Report(err, "Could not start the "+what)
		return ""
	}
	a.Shown = id
	a.Toast(Toast{Kind: ToastBusy, Text: jobRunning[req.Kind], Key: "job:" + id, Actions: []Do{{"Show log", func() { a.ShowJob(id, req.Kind) }}}})
	a.jobStates[id] = "queued" // it may end before the first look
	a.RefreshJobs()
	return id
}

// CheckStaged checks what is staged on the picked machines.
func (a *App) CheckStaged() string {
	return a.StartJob(core.JobRequest{Kind: "check", Targets: slices.Clone(a.Selected)})
}

// WaitJob waits until a job ends and returns its state, "" when that is not known.
func (a *App) WaitJob(id string) (state string) {
	a.Wait(func() { state = a.API.Follow(a.ctx, id, func() {}, func(string) {}) })
	return state
}
