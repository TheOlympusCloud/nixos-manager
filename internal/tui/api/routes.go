package api

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func get[T any](c *Client, path string, q ...string) (T, error) {
	var out T
	return out, c.do(http.MethodGet, query(path, q...), nil, &out)
}

func send[T any](c *Client, method, path string, body any) (T, error) {
	var out T
	return out, c.do(method, path, body, &out)
}

func post[T any](c *Client, path string, body any) (T, error) {
	return send[T](c, http.MethodPost, path, body)
}

func (c *Client) run(path string, body any) error { return c.do(http.MethodPost, path, body, nil) }

// query adds name, value pairs to a path; empty values are left out.
func query(path string, q ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(q); i += 2 {
		if q[i+1] != "" {
			v.Add(q[i], q[i+1])
		}
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}

type obj = map[string]any

// host is a route of one machine, home:<name>, module:<name> or every machine.
func host(name, rest string) string { return "/api/hosts/" + url.PathEscape(name) + rest }

// Info is what the console knows of itself.
type Info struct {
	Root, Branch, Author, Remote string
	Web                          string // the repository's page on Forgejo, or ""
	Light                        bool   // light mode: this server checks nothing before a commit or a push
}

func (c *Client) Info() (Info, error) { return get[Info](c, "/api/info") }

// ---- files ----

func (c *Client) Tree() ([]core.Entry, error) {
	r, err := get[struct{ Entries []core.Entry }](c, "/api/tree")
	return r.Entries, err
}

// File is a file of the working copy; Hash is what a save is based on.
type File struct{ Path, Content, Hash string }

func (c *Client) File(path string) (File, error) { return get[File](c, "/api/file", "path", path) }

// SaveFile writes a file; base is the hash it had when it was read, "" for a new one.
func (c *Client) SaveFile(path, content, base string) (string, error) {
	r, err := send[struct{ Hash string }](c, http.MethodPut, "/api/file", obj{"path": path, "content": content, "base_hash": base})
	return r.Hash, err
}

func (c *Client) Mkdir(path string) error    { return c.run("/api/mkdir", obj{"path": path}) }
func (c *Client) Move(from, to string) error { return c.run("/api/move", obj{"from": from, "to": to}) }
func (c *Client) Remove(path string) error   { return c.run("/api/delete", obj{"path": path}) }
func (c *Client) Format(content string) (string, error) {
	r, err := post[struct{ Content string }](c, "/api/format", obj{"content": content})
	return r.Content, err
}

// ---- git ----

func (c *Client) Status() (core.Status, error) { return get[core.Status](c, "/api/status") }
func (c *Client) Diff(staged bool, path string) (string, error) {
	r, err := get[struct{ Diff string }](c, "/api/diff", "staged", strconv.FormatBool(staged), "path", path)
	return r.Diff, err
}
func (c *Client) Stage(paths []string) error   { return c.run("/api/stage", obj{"paths": paths}) }
func (c *Client) Unstage(paths []string) error { return c.run("/api/unstage", obj{"paths": paths}) }
func (c *Client) Discard(paths []string) error { return c.run("/api/discard", obj{"paths": paths}) }

// Commit makes a commit; force skips the check it needs outside light mode.
func (c *Client) Commit(message string, force bool) (string, error) {
	r, err := post[struct{ SHA string }](c, "/api/commit", obj{"message": message, "force": force})
	return r.SHA, err
}
func (c *Client) Log(path string, limit int, rev string) ([]core.Commit, error) {
	r, err := get[struct{ Commits []core.Commit }](c, "/api/log", "path", path, "limit", strconv.Itoa(limit), "rev", rev)
	return r.Commits, err
}
func (c *Client) CommitDetail(rev string) (core.CommitInfo, error) {
	return get[core.CommitInfo](c, "/api/commit", "rev", rev)
}
func (c *Client) FileAt(rev, path string) (string, error) {
	r, err := get[struct{ Content string }](c, "/api/file-at", "rev", rev, "path", path)
	return r.Content, err
}
func (c *Client) Restore(path, rev, base string) error {
	return c.run("/api/restore", obj{"path": path, "rev": rev, "base_hash": base})
}
func (c *Client) Branches() (core.Branches, error) { return get[core.Branches](c, "/api/branches") }
func (c *Client) CreateBranch(name string) error   { return c.run("/api/branches", obj{"name": name}) }
func (c *Client) SwitchBranch(name string) error   { return c.run("/api/switch", obj{"name": name}) }

// DeleteBranch refuses to drop commits no other branch has, unless discard: the
// 409's Body is then a core.BranchDeleted with them.
func (c *Client) DeleteBranch(name string, remote, discard bool) (core.BranchDeleted, error) {
	return post[core.BranchDeleted](c, "/api/branches/delete", obj{"name": name, "remote": remote, "discardUnmerged": discard})
}

// Push deploys. force pushes a commit no check passed; full, in light mode,
// only one that passed a check here.
func (c *Client) Push(force, full bool) (string, error) {
	r, err := post[struct{ Output string }](c, "/api/push", obj{"force": force, "full": full})
	return r.Output, err
}
func (c *Client) Pull() (string, error) {
	r, err := post[struct{ Output string }](c, "/api/pull", nil)
	return r.Output, err
}
func (c *Client) SetMode(light bool) (bool, error) {
	r, err := post[struct{ Light bool }](c, "/api/mode", obj{"light": light})
	return r.Light, err
}

// Revert stages the inverse of rev, or of every commit after since up to rev.
func (c *Client) Revert(rev, since string) error {
	return c.run("/api/revert", obj{"rev": rev, "since": since})
}

// Merge stages a branch as one change and returns a commit message for it.
func (c *Client) Merge(branch string) (string, error) {
	r, err := post[struct{ Message string }](c, "/api/merge", obj{"branch": branch})
	return r.Message, err
}
func (c *Client) TryOn(host, message string, replace bool) (core.Trial, error) {
	return post[core.Trial](c, "/api/try", obj{"host": host, "message": message, "replace": replace})
}
func (c *Client) EndTrial(host string) (string, error) {
	r, err := post[struct{ Message string }](c, "/api/try/end", obj{"host": host})
	return r.Message, err
}

// ---- jobs ----

func (c *Client) Targets() ([]core.Target, error) {
	r, err := get[struct{ Targets []core.Target }](c, "/api/targets")
	return r.Targets, err
}
func (c *Client) CreateJob(req core.JobRequest) (string, error) {
	r, err := post[struct{ ID string }](c, "/api/jobs", req)
	return r.ID, err
}
func (c *Client) Jobs() ([]core.JobInfo, error) {
	r, err := get[struct{ Jobs []core.JobInfo }](c, "/api/jobs")
	return r.Jobs, err
}
func (c *Client) Job(id string) (core.JobInfo, error) {
	return get[core.JobInfo](c, "/api/jobs/"+url.PathEscape(id))
}
func (c *Client) CancelJob(id string) error {
	return c.run("/api/jobs/"+url.PathEscape(id)+"/cancel", nil)
}

// ---- the fleet ----

// ModelReply has the model, or the Job that computes it.
type ModelReply struct {
	State string
	Model *core.Model
	Job   string
}

func (c *Client) Model() (ModelReply, error) {
	return get[ModelReply](c, "/api/model", "at", "working")
}
func (c *Client) RefreshModel() (string, error) {
	r, err := post[struct{ Job string }](c, "/api/model/refresh", nil)
	return r.Job, err
}

// ModelDiff is what a change does to each machine, or the Jobs that compute it.
type ModelDiff struct {
	State     string
	Jobs      []string
	Hosts     []core.HostDiff
	Inputs    []core.InputChange
	Error     string
	HeadError string
}

// ModelDiff compares the working copy with the last commit; with rev, that
// commit with its parent; with pushed, the last commit with what is pushed.
func (c *Client) ModelDiff(rev string, pushed bool) (ModelDiff, error) {
	against := ""
	if pushed {
		against = "pushed"
	}
	return get[ModelDiff](c, "/api/model/diff", "rev", rev, "against", against)
}

// InsightsReply has the findings, or the Job they wait for.
type InsightsReply struct {
	State    string
	Insights []core.Insight
	Job      string
	Server   *core.ServerUse
}

func (c *Client) Insights() (InsightsReply, error) { return get[InsightsReply](c, "/api/insights") }

// ValuesReply has options' values, or the Job that computes them.
type ValuesReply struct {
	State  string
	Values []core.OptionValues
	Job    string
}

// OptionValues asks for the effective values of options on these machines, or on all.
func (c *Client) OptionValues(names, hosts []string) (ValuesReply, error) {
	var q []string
	for _, n := range names {
		q = append(q, "name", n)
	}
	for _, h := range hosts {
		q = append(q, "host", h)
	}
	return get[ValuesReply](c, "/api/fleet/values", q...)
}

func (c *Client) CreateMachine(spec core.MachineSpec) (core.MachineCreated, error) {
	return post[core.MachineCreated](c, "/api/machines", struct {
		core.MachineSpec
		Packages []string `json:"packages,omitzero"` // an empty list is sent too: the machine starts with none
	}{spec, spec.Packages})
}

// FetchHostKey asks the server for the SSH host key of the machine at an address.
func (c *Client) FetchHostKey(address string) (core.HostKey, error) {
	return post[core.HostKey](c, "/api/hostkey", obj{"address": address})
}
func (c *Client) ISOs() ([]core.ISO, error) {
	r, err := get[struct{ ISOs []core.ISO }](c, "/api/isos")
	return r.ISOs, err
}
func (c *Client) BuildISO(host string) (core.ISO, error) {
	return post[core.ISO](c, "/api/isos", obj{"host": host})
}
func (c *Client) DownloadISO(ctx context.Context, id string, w io.Writer) error {
	return c.Download(ctx, "/api/isos/"+url.PathEscape(id)+"/download", w)
}

// ---- a machine's managed file (or home:<name>'s, module:<name>'s, every machine's) ----

func (c *Client) Managed(name string) (core.ManagedView, error) {
	return get[core.ManagedView](c, host(name, "/managed"))
}
func (c *Client) EditPackages(name string, e core.PackageEdit) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/packages"), e)
}

// SetPackageOverride changes how a package is built; nil puts it back.
func (c *Client) SetPackageOverride(name, attr string, o *core.PackageOverride, base string) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/package-overrides"), obj{"attr": attr, "override": o, "base_hash": base})
}
func (c *Client) EditHome(name string, e core.HomeEdit) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/home"), e)
}
func (c *Client) LinkHomeSecret(name string, e core.HomeSecretEdit) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/home-secrets"), e)
}
func (c *Client) SetHomeConfig(name string, e core.HomeConfigEdit) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/home-configs"), e)
}
func (c *Client) EditHomeConfigKey(name string, e core.HomeConfigKeyEdit) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/home-config-keys"), e)
}
func (c *Client) EditKeyring(name string, e core.KeyringEdit) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/keyring"), e)
}
func (c *Client) Copy(from string, req core.CopyRequest) ([]core.CopyResult, error) {
	return post[[]core.CopyResult](c, host(from, "/copy"), req)
}

// SetOption sets an option in the managed file; UnsetOption takes it out. A
// file that changed since base is refused (409).
func (c *Client) SetOption(name string, path []string, value any, base string) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/settings"), obj{"path": path, "value": value, "base_hash": base})
}
func (c *Client) UnsetOption(name string, path []string, base string) (core.ManagedView, error) {
	return post[core.ManagedView](c, host(name, "/settings"), obj{"path": path, "unset": true, "base_hash": base})
}
func (c *Client) UpdateManagedModule(base string, home bool) error {
	return c.run("/api/managed-module", obj{"base_hash": base, "home": home})
}
func (c *Client) UpdateReportModule(address string) (core.ReportModuleUpdate, error) {
	return post[core.ReportModuleUpdate](c, "/api/report-module", obj{"url": address})
}

func (c *Client) Modules() ([]core.FleetModule, error) {
	return get[[]core.FleetModule](c, "/api/modules")
}
func (c *Client) CreateModule(name, description string) (core.FleetModule, error) {
	return post[core.FleetModule](c, "/api/modules", obj{"name": name, "description": description})
}
func (c *Client) EditModule(name string, e core.ModuleEdit) (core.FleetModule, error) {
	return post[core.FleetModule](c, "/api/modules/"+url.PathEscape(name), e)
}
func (c *Client) DeleteModule(name string) (core.ModuleDeleted, error) {
	return post[core.ModuleDeleted](c, "/api/modules/"+url.PathEscape(name)+"/delete", nil)
}

// ---- searches: an index may have to be built first, by Job ----

// Found has a search's results, or the Job that builds its index.
type Found[T any] struct {
	State   string
	Results []T
	Job     string
}

func (c *Client) SearchPackages(q string, limit int) (Found[core.PackageResult], error) {
	return get[Found[core.PackageResult]](c, "/api/search/packages", "q", q, "limit", strconv.Itoa(limit))
}
func (c *Client) SearchOptions(host, q string, limit int, exact bool) (Found[core.OptionDoc], error) {
	args := []string{"host", host, "q", q, "limit", strconv.Itoa(limit)}
	if exact {
		args = append(args, "exact", "1")
	}
	return get[Found[core.OptionDoc]](c, "/api/search/options", args...)
}

// ---- API tokens ----

func (c *Client) Tokens() ([]auth.TokenInfo, error) {
	r, err := get[struct{ Tokens []auth.TokenInfo }](c, "/api/tokens")
	return r.Tokens, err
}

// NewToken is a token just created, with its secret, which the server shows only now.
type NewToken struct {
	auth.TokenInfo
	Token string
}

// CreateToken makes a token; a zero expires never expires.
func (c *Client) CreateToken(name string, scope auth.Scope, expires time.Time) (NewToken, error) {
	in := obj{"name": name, "scope": scope}
	if !expires.IsZero() {
		in["expires"] = expires
	}
	return post[NewToken](c, "/api/tokens", in)
}
func (c *Client) RevokeToken(id string) error {
	return c.do(http.MethodDelete, "/api/tokens/"+url.PathEscape(id), nil, nil)
}

// ---- deployments ----

func (c *Client) Deployments() (core.DeployOverview, error) {
	return get[core.DeployOverview](c, "/api/deployments")
}

// DeployProgress is how far the deployments under way are, by machine.
func (c *Client) DeployProgress() (map[string]*core.Progress, error) {
	return get[map[string]*core.Progress](c, "/api/deployments/progress")
}
func (c *Client) DeployToken(host string) (string, error) {
	r, err := get[struct{ Token string }](c, "/api/deployments/token", "host", host)
	return r.Token, err
}

// RegenerateDeployTokens makes new report tokens and returns the machines
// whose secret got theirs.
func (c *Client) RegenerateDeployTokens() ([]string, error) {
	r, err := post[struct{ Stored []string }](c, "/api/deployments/token", nil)
	return r.Stored, err
}
func (c *Client) DropSharedDeployToken() error {
	return c.do(http.MethodDelete, "/api/deployments/shared-token", nil, nil)
}
func (c *Client) ForgetMachine(host string) error {
	return c.do(http.MethodDelete, "/api/deployments/machines/"+url.PathEscape(host), nil, nil)
}
func (c *Client) MachineDependencies(name string) (core.MachineDeps, error) {
	return get[core.MachineDeps](c, host(name, "/dependencies"))
}
func (c *Client) FleetDependencies() (core.FleetDeps, error) {
	return get[core.FleetDeps](c, "/api/dependencies")
}

// ---- scheduled updates of the flake inputs ----

func (c *Client) Updates() (core.UpdateStatus, error) {
	return get[core.UpdateStatus](c, "/api/updates")
}
func (c *Client) SetUpdateSchedule(s core.UpdateSchedule) (core.UpdateStatus, error) {
	return post[core.UpdateStatus](c, "/api/updates/schedule", s)
}
func (c *Client) RunUpdate() (core.UpdateStatus, error) {
	return post[core.UpdateStatus](c, "/api/updates/run", nil)
}
func (c *Client) MergeUpdate(commit string) (string, error) {
	r, err := post[struct{ Message string }](c, "/api/updates/merge", obj{"commit": commit})
	return r.Message, err
}
func (c *Client) DiscardUpdate() (core.UpdateStatus, error) {
	return post[core.UpdateStatus](c, "/api/updates/discard", nil)
}

// ---- the update of nixos-manager itself ----

// SelfUpdate says whether there is a newer version; refresh asks GitHub now.
func (c *Client) SelfUpdate(refresh bool) (core.SelfUpdateStatus, error) {
	q := ""
	if refresh {
		q = "true"
	}
	return get[core.SelfUpdateStatus](c, "/api/self-update", "refresh", q)
}
func (c *Client) StartSelfUpdate() (core.SelfUpdateStatus, error) {
	return post[core.SelfUpdateStatus](c, "/api/self-update", nil)
}

// ---- notifications ----

func (c *Client) Notifications() (core.NotifySettings, []core.ChannelStatus, error) {
	r, err := get[struct {
		Settings core.NotifySettings
		Status   []core.ChannelStatus
	}](c, "/api/notifications")
	return r.Settings, r.Status, err
}
func (c *Client) SaveNotifications(s core.NotifySettings) (core.NotifySettings, error) {
	r, err := post[struct{ Settings core.NotifySettings }](c, "/api/notifications", s)
	return r.Settings, err
}
func (c *Client) TestNotifications() ([]core.ChannelStatus, error) {
	r, err := post[struct{ Status []core.ChannelStatus }](c, "/api/notifications/test", nil)
	return r.Status, err
}

// ---- secrets ----

func (c *Client) Secrets() (core.SecretsStatus, error) {
	return get[core.SecretsStatus](c, "/api/secrets")
}

// SetMachineKey approves a machine's SSH host key: it can then decrypt its secrets.
func (c *Client) SetMachineKey(host, key string) (core.SecretMachine, error) {
	return send[core.SecretMachine](c, http.MethodPut, "/api/secrets/machines/"+url.PathEscape(host), obj{"key": key})
}
func (c *Client) RemoveMachineKey(host string) error {
	return c.do(http.MethodDelete, "/api/secrets/machines/"+url.PathEscape(host), nil, nil)
}

// SetSecret stores a value for a machine, for every machine with a key (host
// ""), or for those that turn a fleet module on (module:<name>).
func (c *Client) SetSecret(host, name, value string) error {
	return c.do(http.MethodPut, "/api/secrets", obj{"host": host, "name": name, "value": value}, nil)
}
func (c *Client) DeleteSecret(host, name string) error {
	return c.run("/api/secrets/delete", obj{"host": host, "name": name})
}
func (c *Client) RevealSecret(host, name string) (string, error) {
	r, err := post[struct{ Value string }](c, "/api/secrets/reveal", obj{"host": host, "name": name})
	return r.Value, err
}
func (c *Client) ReencryptSecrets() error { return c.run("/api/secrets/reencrypt", nil) }

// StoreReportTokens keeps machines' report tokens as their secrets: every
// machine with a key when hosts is nil. It returns those stored.
func (c *Client) StoreReportTokens(hosts []string) ([]string, error) {
	in := obj{}
	if hosts != nil {
		in["hosts"] = hosts
	}
	r, err := post[struct{ Hosts []string }](c, "/api/secrets/report-tokens", in)
	return r.Hosts, err
}

// ---- Forgejo ----

func (c *Client) Forgejo() (core.ForgejoState, error) {
	return get[core.ForgejoState](c, "/api/forgejo")
}
func (c *Client) SetForgejoRemote(address string) (core.ForgejoState, error) {
	return post[core.ForgejoState](c, "/api/forgejo/remote", obj{"url": address})
}
func (c *Client) SetForgejoWeb(address string) (core.ForgejoState, error) {
	return post[core.ForgejoState](c, "/api/forgejo/web", obj{"url": address})
}
func (c *Client) SetForgejoOther(addresses []string) (core.ForgejoState, error) {
	return post[core.ForgejoState](c, "/api/forgejo/other", obj{"urls": addresses})
}
func (c *Client) CreateForgejoKey() (core.ForgejoState, error) {
	return post[core.ForgejoState](c, "/api/forgejo/key", nil)
}
func (c *Client) TestForgejo() (core.Check, error) {
	return post[core.Check](c, "/api/forgejo/test", nil)
}
func (c *Client) AdoptForgejo() (string, error) {
	r, err := post[struct{ Output string }](c, "/api/forgejo/adopt", nil)
	return r.Output, err
}

// SetForgejoStatus keeps the token that reports checks as commit statuses; an empty one removes it.
func (c *Client) SetForgejoStatus(token, console string) (core.ForgejoState, error) {
	return post[core.ForgejoState](c, "/api/forgejo/status", obj{"token": token, "console": console})
}
