package app

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
)

// Fleet is the evaluated fleet and the managed files read so far.
type Fleet struct {
	// Model is the last evaluation that finished; while Computing, ModelJob makes a newer one.
	Model     *core.Model
	Computing bool
	ModelJob  string
	LoadError string
	// Pending are the machines edited since Model was evaluated.
	Pending []string
	// Managed holds the managed files, by machine, home:<name>, module:<name> or logic.Shared.
	Managed map[string]*core.ManagedView
	// Created are the machines made here, until the evaluation lists them.
	Created map[string]core.MachineCreated
	// Modules are the fleet modules (modules/fleet/); nil until read.
	Modules []core.FleetModule

	modelSeq  int
	scheduled int
	writing   map[string]chan struct{}
	reading   map[string]chan struct{}
	values    map[string]*Values

	valuesUsed int
}

func (f *Fleet) init() {
	f.Managed, f.Created = map[string]*core.ManagedView{}, map[string]core.MachineCreated{}
	f.writing, f.reading, f.values = map[string]chan struct{}{}, map[string]chan struct{}{}, map[string]*Values{}
}

// LoadModel reads the evaluation of the working copy, waiting while Nix makes it.
func (a *App) LoadModel() {
	a.modelSeq++
	for mine := a.modelSeq; ; {
		r, err := a.API.Model()
		if mine != a.modelSeq {
			return
		}
		if err != nil {
			if !isLoggedOut(err) {
				a.LoadError = err.Error()
			}
			return
		}
		a.LoadError = ""
		if r.State == "ready" {
			a.Model, a.Computing, a.ModelJob, a.Pending = r.Model, false, "", nil
			a.Go(a.LoadInsights) // every evaluation brings new findings
			return
		}
		a.Computing, a.ModelJob = true, r.Job
		state := a.WaitJob(r.Job)
		if mine != a.modelSeq {
			return
		}
		if state == "" && !a.Sleep(1500*time.Millisecond) || mine != a.modelSeq { // lost the stream: do not spin
			return
		}
	}
}

// EvaluateAgain evaluates the same working copy once more, after a failure
// outside the files (no network, Nix fixed).
func (a *App) EvaluateAgain() {
	job, err := a.API.RefreshModel()
	if err == nil {
		a.ModelJob, a.Computing = job, true
	} else if !api.Is(err, http.StatusConflict) {
		a.LoadError = err.Error()
	}
	a.LoadModel()
}

// scheduleModel asks for the model soon: the working copy changed, or may have.
func (a *App) scheduleModel() {
	a.scheduled++
	mine := a.scheduled
	a.Go(func() {
		a.Wait(func() { time.Sleep(250 * time.Millisecond) })
		if mine == a.scheduled {
			a.LoadModel()
		}
	})
}

// Hosts are the machines of the model.
func (a *App) Hosts() []core.Host {
	if a.Model == nil {
		return nil
	}
	return a.Model.Hosts
}

// Host is a machine by name, or nil.
func (a *App) Host(name string) *core.Host {
	hs := a.Hosts()
	if i := slices.IndexFunc(hs, func(h core.Host) bool { return h.Name == name }); i >= 0 {
		return &hs[i]
	}
	return nil
}

// Home is the standalone home an edit target names (home:<name>), or nil.
func (a *App) Home(target string) *core.Home {
	name, ok := strings.CutPrefix(target, logic.Home)
	if !ok || a.Model == nil {
		return nil
	}
	if i := slices.IndexFunc(a.Model.Homes, func(h core.Home) bool { return h.Name == name }); i >= 0 {
		return &a.Model.Homes[i]
	}
	return nil
}

// Healthy are the machines that evaluate.
func (a *App) Healthy() []core.Host {
	return slices.DeleteFunc(slices.Clone(a.Hosts()), func(h core.Host) bool { return h.Error != "" })
}

// TargetName is what messages call an edit target.
func TargetName(host string) string {
	if host == logic.Shared {
		return "every machine"
	}
	if name, ok := strings.CutPrefix(host, logic.Home); ok {
		return name
	}
	if name, ok := strings.CutPrefix(host, logic.Module); ok {
		return "the module " + name
	}
	return host
}

func fileOf(host string) string {
	if host == logic.Shared {
		return logic.SharedFile
	}
	return TargetName(host) + "'s managed file"
}

// LoadManaged reads a target's managed file; callers asking at the same time share one read.
func (a *App) LoadManaged(host string) {
	if other := a.reading[host]; other != nil {
		a.Wait(func() { <-other })
		return
	}
	done := make(chan struct{})
	a.reading[host] = done
	defer func() { delete(a.reading, host); close(done) }()
	m, err := a.API.Managed(host)
	if err != nil {
		a.Report(err, "Could not read "+fileOf(host))
		return
	}
	a.Managed[host] = &m
}

// ManagedOf is a target's managed file; nil while it is being read, which this
// starts. It is called while drawing.
func (a *App) ManagedOf(host string) *core.ManagedView {
	m, ok := a.Managed[host]
	if !ok {
		a.Managed[host] = nil // asked for: a read that fails says so once
		a.Later(func() { a.LoadManaged(host) })
	}
	return m
}

// ManagedValue is a setting in a target's managed file, and whether it is there.
func (a *App) ManagedValue(host string, path []string) (any, bool) {
	m := a.Managed[host]
	if m == nil {
		return nil, false
	}
	var v any = m.Settings
	for _, p := range path {
		in, _ := v.(map[string]any)
		next, ok := in[p]
		if !ok {
			return nil, false
		}
		v = next
	}
	return v, true
}

// seenHash is the hash of the managed file as this console last saw it, so that
// an old form cannot overwrite a newer edit.
func (a *App) seenHash(host string) (string, error) {
	if a.Managed[host] == nil {
		a.LoadManaged(host)
	}
	if m := a.Managed[host]; m != nil {
		return m.Hash, nil
	}
	return "", errors.New(fileOf(host) + " could not be read, so nothing was changed. Reload and try again.")
}

// write edits a managed file, one edit at a time for each, so that every one
// starts from the hash the one before it left. done is the toast.
func (a *App) write(host, done string, undo *Do, fn func() (core.ManagedView, error)) bool {
	before, mine := a.writing[host], make(chan struct{})
	a.writing[host] = mine
	defer close(mine)
	if before != nil {
		a.Wait(func() { <-before })
	}
	m, err := fn()
	if api.Is(err, http.StatusConflict) {
		a.Toast(Toast{Kind: ToastError, Title: "Edit not applied", Text: "Someone changed " + fileOf(host) + " at the same time. It has been reloaded; check it and try again."})
		a.LoadManaged(host)
		return false
	}
	if err != nil {
		a.Report(err, "Could not change "+TargetName(host))
		return false
	}
	a.Managed[host] = &m
	switch name, module := strings.CutPrefix(host, logic.Module); {
	case host == logic.Shared:
		for _, h := range a.Hosts() {
			if h.ManagedFile != nil {
				a.pend(h.Name)
			}
		}
	case module:
		a.pend(logic.MachinesWith(a.Hosts(), name)...)
	default:
		a.pend(host)
	}
	actions := a.ViewChanges()
	if undo != nil {
		actions = []Do{*undo}
	}
	a.Toast(Toast{Kind: ToastOK, Text: done, Actions: actions})
	a.RefreshStatus() // this also evaluates the machines again
	return true
}

func (a *App) pend(hosts ...string) {
	for _, h := range hosts {
		if !slices.Contains(a.Pending, h) {
			a.Pending = append(a.Pending, h)
		}
	}
}

// short is up to three names, or two and how many more.
func short(xs []string) string {
	if len(xs) <= 3 {
		return strings.Join(xs, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(xs[:2], ", "), len(xs)-2)
}

// ---- packages ----

// where a package edit lands: the machine, or a home-manager user on it.
func where(host, user string) string {
	if user == "" {
		return TargetName(host)
	}
	return user + "'s home on " + TargetName(host)
}

// EditPackages makes any edit of packages in one write; done is the toast.
func (a *App) EditPackages(host string, e core.PackageEdit, done string, undo *Do) bool {
	return a.write(host, done, undo, func() (core.ManagedView, error) { return a.API.EditPackages(host, e) })
}

// AddPackages installs packages, by attribute, on a machine or in a user's home.
func (a *App) AddPackages(host, user string, attrs []string) bool {
	done := "Added " + short(attrs) + " to " + where(host, user)
	// Adding a removed name clears its removal, so its other copies come back.
	var removed, back []string
	if m := a.Managed[host]; m != nil {
		if removed = m.RemovedPackages; user != "" {
			removed = m.Home[user].RemovedPackages
		}
	}
	for _, p := range attrs {
		if slices.Contains(removed, p) {
			back = append(back, p)
		}
	}
	switch len(back) {
	case 0:
	case 1:
		done += ". " + back[0] + " is no longer removed by name, so what else adds it comes back too"
	default:
		done += ". " + short(back) + " are no longer removed by name, so what else adds them comes back too"
	}
	return a.EditPackages(host, core.PackageEdit{User: user, Add: attrs}, done, nil)
}

// RemovePackages takes attributes out of managed.json's list.
func (a *App) RemovePackages(host, user string, attrs []string) bool {
	return a.EditPackages(host, core.PackageEdit{User: user, Remove: attrs}, "Removed "+short(attrs)+" from "+where(host, user),
		&Do{"Undo", func() { a.AddPackages(host, user, attrs) }})
}

// ExcludePackages takes packages, by name, out wherever they are added.
func (a *App) ExcludePackages(host, user string, names []string) bool {
	return a.EditPackages(host, core.PackageEdit{User: user, Exclude: names}, "Removed "+short(names)+" from "+where(host, user),
		&Do{"Undo", func() { a.RestorePackages(host, user, names) }})
}

// RestorePackages gives back packages taken out by name.
func (a *App) RestorePackages(host, user string, names []string) bool {
	return a.EditPackages(host, core.PackageEdit{User: user, Restore: names}, "Put "+short(names)+" back on "+where(host, user), nil)
}

// ManagedAttr is the managed.json attribute that installs a package the model
// knows by name (nodejs: nodejs_22), or "".
func (a *App) ManagedAttr(host, name string) string {
	m, h := a.Managed[host], a.Host(host)
	if m == nil {
		return ""
	}
	if slices.Contains(m.Packages, name) {
		return name
	}
	if h != nil {
		for attr, pname := range h.ManagedPackages {
			if pname == name && slices.Contains(m.Packages, attr) {
				return attr
			}
		}
	}
	for _, attr := range m.Packages {
		if attr[strings.LastIndex(attr, ".")+1:] == name {
			return attr
		}
	}
	return ""
}

// RemovePackageByName removes a package the model knows by name from managed.json.
func (a *App) RemovePackageByName(host, name string) bool {
	if a.Managed[host] == nil {
		a.LoadManaged(host)
	}
	attr := a.ManagedAttr(host, name)
	if attr == "" {
		a.Toast(Toast{Kind: ToastError, Text: name + " is not in " + host + "'s managed packages any more."})
		return false
	}
	return a.RemovePackages(host, "", []string{attr})
}

// SetPackageOverride changes how a package is built; nil puts it back as nixpkgs has it.
func (a *App) SetPackageOverride(host, attr string, o *core.PackageOverride) bool {
	done := "Changed how " + attr + " is built on " + TargetName(host)
	if o == nil {
		done = attr + " is back to nixpkgs' own on " + TargetName(host)
	}
	return a.write(host, done, nil, func() (core.ManagedView, error) {
		base, err := a.seenHash(host)
		if err != nil {
			return core.ManagedView{}, err
		}
		return a.API.SetPackageOverride(host, attr, o, base)
	})
}

// ---- homes ----

// SetHome turns home-manager on (with a state version, for a user without it yet) or off for a user.
func (a *App) SetHome(host, user string, enable bool, stateVersion string) bool {
	done := user + "'s home on " + host + " is no longer set here"
	if enable {
		done = "home-manager is on for " + user + " on " + host
	}
	return a.write(host, done, nil, func() (core.ManagedView, error) {
		return a.API.EditHome(host, core.HomeEdit{User: user, Enable: enable, StateVersion: stateVersion})
	})
}

// LinkHomeSecret makes a secret of the machine the file at path in a user's home.
func (a *App) LinkHomeSecret(host, user, path, secret string) bool {
	return a.write(host, "~/"+path+" of "+user+" on "+TargetName(host)+" is the secret "+secret, nil, func() (core.ManagedView, error) {
		return a.API.LinkHomeSecret(host, core.HomeSecretEdit{User: user, Path: path, Secret: secret})
	})
}

// UnlinkHomeSecret takes the link away; the secret stays. was is that secret, for Undo.
func (a *App) UnlinkHomeSecret(host, user, path, was string) bool {
	return a.write(host, "~/"+path+" of "+user+" on "+TargetName(host)+" is no longer linked",
		&Do{"Undo", func() { a.LinkHomeSecret(host, user, path, was) }}, func() (core.ManagedView, error) {
			return a.API.LinkHomeSecret(host, core.HomeSecretEdit{User: user, Path: path})
		})
}

// SetHomeConfig adds an app's config file to a user's home, or changes how it
// is written; its keys stay.
func (a *App) SetHomeConfig(host string, e core.HomeConfigEdit) bool {
	done := e.User + "'s ~/" + e.Path + " on " + TargetName(host) + " is written as " + e.Format
	if e.Mode == "seed" {
		done += " when missing"
	}
	return a.write(host, done, nil, func() (core.ManagedView, error) { return a.API.SetHomeConfig(host, e) })
}

// RemoveHomeConfig stops writing a config; the file stays on the machine.
func (a *App) RemoveHomeConfig(host, user, path string) bool {
	return a.write(host, user+"'s ~/"+path+" on "+TargetName(host)+" is no longer written; the file stays as it is", nil, func() (core.ManagedView, error) {
		return a.API.SetHomeConfig(host, core.HomeConfigEdit{User: user, Path: path, Remove: true})
	})
}

// SetConfigKey sets a key of a config to a value or a secret, or unsets it.
func (a *App) SetConfigKey(host string, e core.HomeConfigKeyEdit) bool {
	key := strings.Join(e.Key, ".")
	done := "Set " + key + " in ~/" + e.Path
	if e.Unset {
		done = key + " is no longer set in ~/" + e.Path
	} else if e.Secret != "" {
		done = key + " in ~/" + e.Path + " is the secret " + e.Secret
	}
	return a.write(host, done, nil, func() (core.ManagedView, error) { return a.API.EditHomeConfigKey(host, e) })
}

// SetKeyringEntry adds an entry to a user's keyring, or replaces the one with
// the same attributes, or with those in was.
func (a *App) SetKeyringEntry(host, user string, e core.KeyringEntry, was map[string]string) bool {
	return a.write(host, user+"'s keyring on "+TargetName(host)+" gets “"+e.Label+"” from the secret "+e.Secret, nil, func() (core.ManagedView, error) {
		return a.API.EditKeyring(host, core.KeyringEdit{User: user, KeyringEntry: e, Was: was})
	})
}

// RemoveKeyringEntry stops storing an entry.
func (a *App) RemoveKeyringEntry(host, user string, e core.KeyringEntry) bool {
	return a.write(host, "“"+e.Label+"” is no longer stored in "+user+"'s keyring; the item already there stays",
		&Do{"Undo", func() { a.SetKeyringEntry(host, user, e, nil) }}, func() (core.ManagedView, error) {
			return a.API.EditKeyring(host, core.KeyringEdit{User: user, KeyringEntry: core.KeyringEntry{Attributes: e.Attributes}, Remove: true})
		})
}

// CopyToMachines copies a package's customisation or a user's home to other
// machines, in one toast for all, and returns those it was copied to.
func (a *App) CopyToMachines(from string, req core.CopyRequest, what string) []string {
	results, err := a.API.Copy(from, req)
	if err != nil {
		a.Report(err, "Could not copy "+what)
		return nil
	}
	var changed, copied []string
	for _, r := range results {
		if !r.Changed {
			continue
		}
		changed = append(changed, r.Host)
		if r.Error == "" { // files written before a failed managed.json changed the working copy, not the machine
			copied = append(copied, r.Host)
		}
		if a.Managed[r.Host] != nil {
			a.Go(func() { a.LoadManaged(r.Host) })
		}
	}
	a.pend(changed...)
	text, ok := logic.CopySummary(what, results)
	t := Toast{Kind: ToastOK, Text: text}
	if !ok {
		t.Kind, t.Title = ToastError, "Not copied everywhere"
	}
	if len(changed) > 0 {
		t.Actions = a.ViewChanges()
	}
	a.Toast(t)
	if len(changed) > 0 {
		a.RefreshStatus()
	}
	return copied
}

// ---- options ----

// SetOption sets an option in a target's managed file; done is the toast, the
// option's name when it is "".
func (a *App) SetOption(host string, path []string, value any, done string) bool {
	if done == "" {
		done = "Set " + logic.PathName(path) + " on " + TargetName(host)
	}
	return a.write(host, done, nil, func() (core.ManagedView, error) {
		base, err := a.seenHash(host)
		if err != nil {
			return core.ManagedView{}, err
		}
		return a.API.SetOption(host, path, value, base)
	})
}

// UnsetOption takes an option out of a target's managed file.
func (a *App) UnsetOption(host string, path []string, done string) bool {
	if done == "" {
		done = "Reset " + logic.PathName(path) + " on " + TargetName(host)
	}
	return a.write(host, done, nil, func() (core.ManagedView, error) {
		base, err := a.seenHash(host)
		if err != nil {
			return core.ManagedView{}, err
		}
		return a.API.UnsetOption(host, path, base)
	})
}

// EnablePath is services + desktopManager.plasma6: services.desktopManager.plasma6.enable.
func EnablePath(group, name string) []string {
	return append(append([]string{group}, logic.FillPath(logic.OptionSegments(name), nil)...), "enable")
}

// ToggleFeature turns a service or program on, or stops setting it.
func (a *App) ToggleFeature(host, group, name string, on bool) bool {
	if on {
		return a.SetOption(host, EnablePath(group, name), true, "")
	}
	return a.UnsetOption(host, EnablePath(group, name), "")
}

// Values are the effective values of options on machines, once computed.
type Values struct {
	List    []core.OptionValues
	Job     string // computes them
	Err     string
	Loading bool
	used    int
}

// Of is one machine's answer for one option, or nil.
func (v *Values) Of(name, host string) *core.HostValue {
	if v == nil {
		return nil
	}
	for i := range v.List {
		if v.List[i].Name == name {
			for j := range v.List[i].Hosts {
				if v.List[i].Hosts[j].Host == host {
					return &v.List[i].Hosts[j]
				}
			}
		}
	}
	return nil
}

// ValuesOf are the values of options (full names) on these machines, all when
// there are none. It is called while drawing: a question asked of the same
// evaluation twice is answered once. After a new evaluation the last answers
// stay while Loading.
func (a *App) ValuesOf(names []string, hosts ...string) *Values {
	if len(names) == 0 || a.Model == nil {
		return &Values{}
	}
	ns, hs := slices.Sorted(slices.Values(names)), slices.Sorted(slices.Values(hosts))
	question := "|" + strings.Join(ns, "\x00") + "|" + strings.Join(hs, ",")
	key := a.Model.Tree + question
	v := a.values[key]
	if v == nil {
		if len(a.values) > 60 {
			old := make([]string, 0, len(a.values))
			for k := range a.values {
				old = append(old, k)
			}
			sort.Slice(old, func(i, j int) bool { return a.values[old[i]].used < a.values[old[j]].used })
			for _, k := range old[:20] {
				delete(a.values, k)
			}
		}
		v = &Values{Loading: true}
		last := 0
		for k, old := range a.values { // the last evaluation's answer holds until the new one is there
			if old.used > last && strings.HasSuffix(k, question) {
				last, v.List = old.used, old.List
			}
		}
		a.values[key] = v
		a.Later(func() {
			err := a.computeValues(v, ns, hs)
			v.Loading, v.Job = false, ""
			if err != nil {
				v.Err = err.Error()
			}
		})
	}
	a.valuesUsed++
	v.used = a.valuesUsed
	return v
}

// RetryValues asks again for values that could not be computed.
func (a *App) RetryValues() {
	for k, v := range a.values {
		if v.Err != "" {
			delete(a.values, k)
		}
	}
}

func (a *App) computeValues(v *Values, names, hosts []string) error {
	for range 5 {
		r, err := a.API.OptionValues(names, hosts)
		if err != nil {
			return err
		}
		if r.State == "ready" {
			v.List = r.Values
			return nil
		}
		v.Job = r.Job
		switch a.WaitJob(r.Job) {
		case "failed":
			_, _ = a.API.OptionValues(names, hosts) // the server hands a failure out once: taken now, asking again computes
			if j, err := a.API.Job(r.Job); err == nil {
				if out := strings.TrimSpace(j.Output); out != "" {
					return errors.New(out[strings.LastIndex(out, "\n")+1:])
				}
			}
			return errors.New("Nix could not compute the values.")
		case "cancelled":
			return errors.New("Computing the values was cancelled.")
		case "":
			a.Sleep(1500 * time.Millisecond) // lost the stream: do not spin
		}
	}
	return errors.New("The values are still being computed; try again in a moment.")
}

// Search runs a search that may have to build its index first: onJob gets the
// job that does. found is false when nobody wants the answer any more (alive
// says no) or the index was never ready.
func Search[T any](a *App, fn func() (api.Found[T], error), onJob func(job string), alive func() bool) (results []T, found bool, err error) {
	for range 4 {
		if !alive() {
			break
		}
		r, err := fn()
		if err != nil {
			return nil, false, err
		}
		if r.State == "ready" {
			return r.Results, true, nil
		}
		onJob(r.Job)
		switch a.WaitJob(r.Job) {
		case "failed":
			return nil, false, errors.New("Building the search index failed; the log above says why.")
		case "cancelled":
			return nil, false, errors.New("Building the search index was cancelled.")
		}
	}
	return nil, false, nil
}

// ---- files next to the managed ones ----

// OpenOrCreate opens a file in Code, written from a template first when there is none.
func (a *App) OpenOrCreate(path, template string) bool {
	_, err := a.API.File(path)
	if api.Is(err, http.StatusNotFound) {
		if _, err := a.API.SaveFile(path, template, ""); err != nil {
			a.Report(err, "Could not create "+path)
			return false
		}
		a.Refresh()
		a.Toast(Toast{Kind: ToastOK, Text: "Created " + path, Actions: a.ViewChanges()})
	} else if err != nil {
		a.Report(err, "Could not open "+path)
		return false
	}
	a.Open(CodeLink(path))
	return true
}

// UpdateManagedModule writes the server's modules/managed.nix over the
// repository's (an older one lacks features), or creates it, once confirmed.
// With home it is modules/managed-home.nix, for standalone homes.
func (a *App) UpdateManagedModule(home bool) bool {
	path, each := "modules/managed.nix", "machine"
	if home {
		path, each = logic.HomeModule, "standalone home"
	}
	f, err := a.API.File(path)
	if err != nil && !api.Is(err, http.StatusNotFound) {
		a.Report(err, "Could not read "+path)
		return false
	}
	s, done := Spec{
		Title: "Update " + path + "?", OK: "Update it",
		Message: "It is replaced with this nixos-manager's version, which also applies removed and changed packages, home-manager users with their secrets, app settings and keyring entries, the Nix files next to managed.json, modules/managed.json, set for every machine, and the fleet modules in modules/fleet/. modules/managed-configs.py, which writes the app settings on the machines, is written next to it. Changes made to them by hand are replaced too: the diff shows in Changes before you commit.",
	}, "Updated "
	if f.Hash == "" {
		s, done = Spec{
			Title: "Create " + path + "?", OK: "Create it",
			Message: "It is this nixos-manager's module that applies each " + each + "'s managed.json, with modules/managed-configs.py next to it. Review them in Changes before you commit.",
		}, "Created "
	}
	if !a.Confirm(s) {
		return false
	}
	if err := a.API.UpdateManagedModule(f.Hash, home); err != nil {
		a.Report(err, "Could not write "+path)
		return false
	}
	a.Toast(Toast{Kind: ToastOK, Text: done + path + ": review it in Changes", Actions: a.ViewChanges()})
	a.Refresh()
	return true
}

// UpdateReportModule writes the server's deployment report module into
// modules/ and has each machine comin deploys without it load it, once confirmed.
func (a *App) UpdateReportModule() bool {
	// The machines reach the server where this program does, unless it runs on the server itself.
	address, given := "", ""
	if u, err := url.Parse(a.API.Base); err == nil && !logic.LocalOnly(u.Hostname()) {
		address = a.API.Base
		given = " (" + address + " when none does yet)"
	}
	if !a.Confirm(Spec{
		Title: "Update the deployment report module?", OK: "Update it",
		Message: "modules/report-deployment.sh and modules/report-deployments.nix are replaced with this nixos-manager's. Each machine comin deploys without loading them gets a custom.nix next to its managed.json that loads them, and each one without an address gets the one the fleet reports to" + given + " in its managed.json. Changes made to the module by hand are replaced: the diff shows in Changes before you commit and push.",
	}) {
		return false
	}
	u, err := a.API.UpdateReportModule(address)
	if err != nil {
		a.Report(err, "Could not update the report module")
		return false
	}
	t := Toast{Kind: ToastOK, Title: "Report module", Text: logic.ReportUpdateText(u), Actions: a.ViewChanges()}
	if len(u.ByHand) > 0 || len(u.NotEvaluated) > 0 || u.URL == "" {
		t.Kind = ToastInfo
	}
	a.Toast(t)
	a.Refresh()
	return true
}

// ---- fleet modules ----

// LoadModules reads the fleet modules; callers asking at the same time share one read.
func (a *App) LoadModules() {
	if other := a.reading["modules"]; other != nil {
		a.Wait(func() { <-other })
		return
	}
	done := make(chan struct{})
	a.reading["modules"] = done
	defer func() { delete(a.reading, "modules"); close(done) }()
	ms, err := a.API.Modules()
	if err != nil {
		a.Report(err, "Could not read the fleet modules")
		return
	}
	if a.Modules = ms; ms == nil {
		a.Modules = []core.FleetModule{}
	}
}

// CreateModule creates an empty module, on no machine yet.
func (a *App) CreateModule(name, description string) bool {
	m, err := a.API.CreateModule(name, description)
	if err != nil {
		a.Report(err, "Could not create the module "+name)
		return false
	}
	a.Managed[logic.Module+name] = &m.ManagedView
	a.Toast(Toast{Kind: ToastOK, Text: "Created the module " + name + ": add packages and settings, then turn it on where you want it", Actions: a.ViewChanges()})
	a.All(a.LoadModules, a.RefreshStatus)
	return true
}

// EditModule changes a module's description, or adds, replaces or (nil)
// removes options; the machines and other modules lose the values of a removed one.
func (a *App) EditModule(name string, e core.ModuleEdit, done string) bool {
	target := logic.Module + name
	if !a.write(target, done, nil, func() (core.ManagedView, error) {
		base, err := a.seenHash(target)
		if err != nil {
			return core.ManagedView{}, err
		}
		e.BaseHash = &base
		m, err := a.API.EditModule(name, e)
		return m.ManagedView, err
	}) {
		return false
	}
	a.LoadModules()
	for _, o := range e.Options {
		if o == nil {
			a.reloadManaged(target)
			break
		}
	}
	return true
}

// reloadManaged reads every managed file held here again, but skip.
func (a *App) reloadManaged(skip string) {
	var fns []func()
	for host, m := range a.Managed {
		if host != skip && m != nil {
			fns = append(fns, func() { a.LoadManaged(host) })
		}
	}
	a.All(fns...)
}

// DeleteModule deletes a module, once confirmed, and its settings everywhere.
func (a *App) DeleteModule(name string) bool {
	on, now := logic.MachinesWith(a.Hosts(), name), ""
	if len(on) == 1 {
		now = " (" + on[0] + " has it on now)"
	} else if len(on) > 1 {
		now = " (" + short(on) + " have it on now)"
	}
	if !a.Confirm(Spec{
		Title: "Delete the module " + name + "?", OK: "Delete it", Danger: true,
		Message: "Its folder, modules/fleet/" + name + "/, goes with its secrets (secrets/modules/" + name + ".json), and every managed.json stops turning it on or setting its options" + now + ". Hand-written Nix that still uses it fails the next check. Review it all in Changes before you commit.",
	}) {
		return false
	}
	r, err := a.API.DeleteModule(name)
	if err != nil {
		a.Report(err, "Could not delete the module "+name)
		return false
	}
	delete(a.Managed, logic.Module+name)
	a.pend(on...)
	done := "Deleted the module " + name
	if len(r.Machines) > 0 {
		done += ", and its settings in " + short(r.Machines)
	}
	a.Toast(Toast{Kind: ToastOK, Text: done, Actions: a.ViewChanges()})
	a.All(a.LoadModules, a.RefreshStatus)
	if len(r.Machines) > 0 {
		a.reloadManaged("")
	}
	return true
}

// ---- new machines ----

// CreateMachine writes a machine's files; nil when that failed.
func (a *App) CreateMachine(spec core.MachineSpec) *core.MachineCreated {
	m, err := a.API.CreateMachine(spec)
	if api.Is(err, http.StatusConflict) {
		a.Toast(Toast{Kind: ToastError, Title: "Not created", Text: "A machine called " + spec.Name + " already exists in hosts/."})
		return nil
	}
	if err != nil {
		a.Report(err, "Could not create the machine")
		return nil
	}
	a.Created[m.Name] = m
	a.Refresh() // new files: the tree, the status, and a new evaluation
	return &m
}

var storeSource = regexp.MustCompile(`/nix/store/[^/\s]+-source/([^:\s]+)`)

// ErrorFile is the repository's file an evaluation error names, or "".
func ErrorFile(text string) string {
	if m := storeSource.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}
