// Package mcpserver exposes the same core.Service the web UI uses as MCP tools.
package mcpserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// outputTail is how much of a job's output a tool returns: its end, which says
// what failed. Results stay under the 20 KB some clients cut them at.
const outputTail = 12000

// DefaultWait is how long a tool waits for its job by default, and at most:
// under the 60 s after which a reverse proxy commonly drops a quiet request.
const DefaultWait = 45 * time.Second

const instructions = `This server edits a git-backed Nix flake repository (NixOS, home-manager and other flake outputs).
Typical flow: list_files / read_file, write_file with the base_hash from read_file, stage, run_check, commit, push.
Tools that wait for a job (run_check, flake_lock, flake_update, and those that need the fleet's evaluation, a search index or option values) wait at most wait seconds (the server's limit by default). A job still queued or running then comes back as {id, kind, state}: poll get_job with that id (it waits too) until state is passed, failed or cancelled. A tool whose answer has next is then called again with the same arguments: it answers at once with the result or the failure, and after a cancel it starts the job again. A repeated request joins the job already queued or running for it. cancel_job stops a job.
Commits and pushes are only accepted after run_check passed for exactly that content; it evaluates and dry-builds every machine the change touches (summary.evaluatedOnly) and each machine builds itself when comin deploys, or, when the server sets checks.build = true, builds them here (summary.built). In light mode (a setting in the web UI) neither needs run_check: a commit only needs its changed Nix files to parse, and each machine evaluates and builds what is pushed before it switches, keeps its running system when that fails, and reports the result: watch it with deployments. Never write a secret in a file: set_secret stores it encrypted for the machines (sops-nix).`

type secretIn struct {
	Host   string `json:"host,omitempty" jsonschema:"the machine that alone gets it; without host or module, every machine with a key"`
	Module string `json:"module,omitempty" jsonschema:"the fleet module whose machines get it (list_modules), instead of host"`
	Name   string `json:"name" jsonschema:"its name: the file /run/secrets/<name> on the machine"`
}

// target is the file's host as core.Secrets names it: "", a machine, or module:<name>.
func (in secretIn) target() (string, error) {
	switch {
	case in.Module == "":
		return in.Host, nil
	case in.Host != "":
		return "", fmt.Errorf("give host or module, not both")
	}
	return core.ModulePrefix + in.Module, nil
}

type done struct {
	Done bool `json:"done"`
}

type pathIn struct {
	Path string `json:"path" jsonschema:"repository-relative path, e.g. hosts/web/default.nix"`
}

type pathsIn struct {
	Paths []string `json:"paths,omitempty" jsonschema:"repository-relative paths; empty means all changes"`
}

// copyOut wraps copy_to_machines' results: a tool's output is an object.
type copyOut struct {
	Results []core.CopyResult `json:"results"`
}

// modulesOut wraps the module list: a tool's result is an object.
type modulesOut struct {
	Modules []core.FleetModule `json:"modules"`
}

// statusOut is the status tool's result: the working copy's, and this
// server's own use of its host.
type statusOut struct {
	core.Status
	Server core.ServerUse `json:"server"`
}

type jobOut struct {
	ID      string             `json:"id"`
	Kind    string             `json:"kind" jsonschema:"check, lock, update, model (the fleet's evaluation), packages or options (a search index), values (option values), system, iso or update-branch"`
	State   string             `json:"state" jsonschema:"queued or running (call get_job with id until it ends), passed, failed or cancelled"`
	Summary *core.CheckSummary `json:"summary,omitempty" jsonschema:"for a check: the machines it compared, built, only evaluated (evaluatedOnly: checks.build = false) or failed, and what Nix built and downloaded"`
	Failed  []string           `json:"failed,omitempty" jsonschema:"for model: the machines and homes (home:<name>) that do not evaluate; the job passes with the others"`
	Result  *jobResult         `json:"result,omitempty" jsonschema:"what the job produced, once it passed: for flake_lock and flake_update, the inputs it changed in flake.lock"`
	Output  string             `json:"output" jsonschema:"the end of the command output"`
}

type jobResult struct {
	Inputs []core.InputChange `json:"inputs" jsonschema:"each changed input: added, removed or updated, its revisions and dates before and after, and for GitHub the compare URL"`
}

// toolScope is the token scope each tool needs. A tool missing here needs full.
var toolScope = map[string]auth.Scope{
	"list_files": auth.ScopeRead, "read_file": auth.ScopeRead, "format_nix": auth.ScopeRead, "status": auth.ScopeRead,
	"diff": auth.ScopeRead, "log": auth.ScopeRead, "show_commit": auth.ScopeRead, "read_file_at": auth.ScopeRead,
	"list_branches": auth.ScopeRead, "fleet_overview": auth.ScopeRead, "fleet_insights": auth.ScopeRead,
	"deployments": auth.ScopeRead, "compare_option": auth.ScopeRead, "host_details": auth.ScopeRead,
	"model_diff": auth.ScopeRead, "search_packages": auth.ScopeRead, "search_options": auth.ScopeRead,
	"list_targets": auth.ScopeRead, "list_secrets": auth.ScopeRead, "list_modules": auth.ScopeRead, "machine_dependencies": auth.ScopeRead, "fleet_dependencies": auth.ScopeRead,

	"write_file": auth.ScopeEdit, "create_folder": auth.ScopeEdit, "move_path": auth.ScopeEdit, "delete_path": auth.ScopeEdit,
	"stage": auth.ScopeEdit, "unstage": auth.ScopeEdit, "discard": auth.ScopeEdit, "commit": auth.ScopeEdit,
	"restore_file": auth.ScopeEdit, "create_branch": auth.ScopeEdit, "switch_branch": auth.ScopeEdit,
	"revert_commit": auth.ScopeEdit, "merge_branch": auth.ScopeEdit, "pull": auth.ScopeEdit,
	"create_machine": auth.ScopeEdit, "add_packages": auth.ScopeEdit, "remove_packages": auth.ScopeEdit,
	"set_option": auth.ScopeEdit, "unset_option": auth.ScopeEdit, "run_check": auth.ScopeEdit,
	"edit_packages": auth.ScopeEdit, "set_package_override": auth.ScopeEdit, "set_home_manager": auth.ScopeEdit, "link_home_secret": auth.ScopeEdit,
	"set_home_config": auth.ScopeEdit, "set_home_config_key": auth.ScopeEdit, "remove_home_config_key": auth.ScopeEdit,
	"set_keyring_entry": auth.ScopeEdit, "remove_keyring_entry": auth.ScopeEdit,
	"copy_to_machines": auth.ScopeEdit,
	"create_module":    auth.ScopeEdit, "edit_module": auth.ScopeEdit, "delete_module": auth.ScopeEdit,
	"update_managed_module": auth.ScopeEdit, "update_report_module": auth.ScopeEdit,
	"get_job": auth.ScopeRead, "cancel_job": auth.ScopeEdit,
	"flake_lock": auth.ScopeEdit, "flake_update": auth.ScopeEdit, "set_secret": auth.ScopeEdit, "delete_secret": auth.ScopeEdit, "reencrypt_secrets": auth.ScopeEdit,

	"push": auth.ScopeFull, "try_on_machine": auth.ScopeFull, "end_trial": auth.ScopeFull, "delete_branch": auth.ScopeFull,
}

// server is an MCP server with the tools one token scope allows.
type server struct {
	*mcp.Server
	scope   auth.Scope
	maxWait time.Duration
}

// tool adds a tool when the scope allows it. Every call names the token, from
// the request's token info, as the caller.
func tool[In, Out any](s server, name, desc string, fn func(context.Context, In) (Out, error)) {
	need, ok := toolScope[name]
	if !ok {
		need = auth.ScopeFull
	}
	if !s.scope.Allows(need) {
		return
	}
	mcp.AddTool(s.Server, &mcp.Tool{Name: name, Description: desc}, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		c := core.Caller{}
		if req != nil && req.Extra != nil && req.Extra.TokenInfo != nil {
			c.Via, _ = req.Extra.TokenInfo.Extra["via"].(string)
		}
		out, err := fn(core.WithCaller(ctx, c), in)
		return nil, out, err
	})
}

var scopeNote = map[auth.Scope]string{
	auth.ScopeRead: "\nThis token is read-only: it can look at everything but change nothing.",
	auth.ScopeEdit: "\nThis token cannot push: its commits stay on the server until a person or a token with full access pushes them.",
}

type waitIn struct {
	Wait *int `json:"wait,omitempty" jsonschema:"seconds to wait for the job before answering with its state instead (0: at once); at most, and by default, the server's limit"`
}

// until is when a call stops waiting for its jobs: after wait seconds, at most maxWait.
func (s server) until(wait *int) time.Time {
	d := s.maxWait
	if wait != nil {
		d = min(d, time.Duration(max(*wait, 0))*time.Second)
	}
	return time.Now().Add(d)
}

// waitJob waits for a job until the time is up (or the call ends) and returns
// where it stands, with the end of its output.
func waitJob(ctx context.Context, j *core.Job, until time.Time) jobOut {
	t := time.NewTimer(time.Until(until))
	defer t.Stop()
	select {
	case <-j.Done():
	case <-t.C:
	case <-ctx.Done():
	}
	info := j.Info(true)
	if len(info.Output) > outputTail {
		info.Output = "[…]\n" + info.Output[len(info.Output)-outputTail:]
	}
	out := jobOut{ID: info.ID, Kind: info.Kind, State: info.State, Summary: info.Summary, Failed: info.Failed, Output: info.Output}
	if info.State == "passed" && info.Changes != nil {
		out.Result = &jobResult{info.Changes}
	}
	return out
}

// waits ends the description of a tool that answers from a job's result.
const waits = " Waits at most wait seconds for the job that computes it; past that it answers {id, kind, state, next} instead: call get_job with that id until the job has ended (passed, failed or cancelled), then this tool again with the same arguments."

// jobWaits ends the description of a tool that starts a job.
const jobWaits = " Waits at most wait seconds for the result; a job still queued or running then comes back with its state: call get_job with its id. Asked again while the same job is queued or running, it answers with that job."

// limit is n, or def when n is not between 1 and most.
func limit(n, def, most int) int {
	if n < 1 || n > most {
		return def
	}
	return n
}

// cutDiff cuts a diff that would not fit in a result, saying what reads the rest.
func cutDiff(d, rest string) string {
	if len(d) <= 15000 {
		return d
	}
	return strings.ToValidUTF8(d[:15000], "") + "\n[… the diff is cut here: " + rest + " shows the rest]\n"
}

// lastLines is the end of s: its last n lines.
func lastLines(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '\n' {
			if n--; n == 0 {
				return s[i+1:]
			}
		}
	}
	return s
}

// pending is the answer of a tool whose job did not end in time.
type pending struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	State string `json:"state"`
	Next  string `json:"next"`
}

func later(j *core.Job, tool string) pending {
	info := j.Info(false)
	return pending{ID: info.ID, Kind: info.Kind, State: info.State,
		Next: fmt.Sprintf("call get_job with id %s until the job has ended (passed, failed or cancelled), then call %s again with the same arguments: it answers at once with the result or the failure, and after a cancel it starts the job again", info.ID, tool)}
}

// ready waits for the jobs that compute a model, an index or option values,
// asking f again after each, until the time is up. Then tool's answer is the
// pending job instead: p, or the error, is what tool returns when not nil.
func ready[T any](ctx context.Context, until time.Time, tool string, f func() (T, *core.Job, error)) (v T, p any, err error) {
	wctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	for {
		v, j, err := f()
		if err != nil || j == nil {
			return v, nil, err
		}
		if err := core.Await(wctx, j); err != nil {
			if wctx.Err() != nil && ctx.Err() == nil { // waited as long as it may
				return v, later(j, tool), nil
			}
			return v, nil, err
		}
	}
}

// New builds the MCP server for a token scope. Every tool calls the shared
// service, and waits at most maxWait for a job (DefaultWait when 0).
func New(svc *core.Service, version string, scope auth.Scope, maxWait time.Duration) *mcp.Server {
	if maxWait <= 0 {
		maxWait = DefaultWait
	}
	s := server{mcp.NewServer(&mcp.Implementation{Name: "nixos-manager", Version: version}, &mcp.ServerOptions{Instructions: instructions + scopeNote[scope]}), scope, maxWait}

	tool(s, "list_files", "List every file and folder in the working copy.", func(ctx context.Context, _ struct{}) (map[string][]core.Entry, error) {
		e, err := svc.Tree()
		return map[string][]core.Entry{"entries": e}, err
	})
	tool(s, "read_file", "Read a text file. Returns its content and the hash to pass to write_file.", func(ctx context.Context, in pathIn) (map[string]string, error) {
		c, h, err := svc.Read(in.Path)
		return map[string]string{"path": in.Path, "content": c, "hash": h}, err
	})
	tool(s, "write_file", "Create or replace a text file. Pass base_hash from read_file when replacing (the write is refused if the file changed since), or an empty base_hash to create a new file. Parent folders are created.",
		func(ctx context.Context, in struct {
			Path     string `json:"path"`
			Content  string `json:"content"`
			BaseHash string `json:"base_hash,omitempty" jsonschema:"hash from read_file; empty to create a new file"`
		}) (map[string]string, error) {
			h, err := svc.Write(in.Path, in.Content, in.BaseHash)
			return map[string]string{"hash": h}, err
		})
	tool(s, "create_folder", "Create a folder.", func(ctx context.Context, in pathIn) (done, error) {
		return done{true}, svc.Mkdir(in.Path)
	})
	tool(s, "move_path", "Rename or move a file or folder.", func(ctx context.Context, in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}) (done, error) {
		return done{true}, svc.Move(in.From, in.To)
	})
	tool(s, "delete_path", "Delete a file, or a folder with everything in it.", func(ctx context.Context, in pathIn) (done, error) {
		return done{true}, svc.Delete(in.Path)
	})
	tool(s, "format_nix", "Format Nix code with nixfmt and return the result (does not write any file).", func(ctx context.Context, in struct {
		Content string `json:"content"`
	}) (map[string]string, error) {
		out, err := svc.Jobs.Format(ctx, in.Content)
		return map[string]string{"content": out}, err
	})

	tool(s, "status", "Show the branch, ahead/behind counts and changed files (staged and unstaged), and whether the staged changes passed a check. server is this server's own use: the free and total bytes of the file systems of the Nix store and of its data (no Nix job runs while one has less than minFree), and its memory in bytes (memory: this process; serviceMemory: its service, with the Nix processes it runs, when known).", func(ctx context.Context, _ struct{}) (statusOut, error) {
		st, err := svc.Status(ctx)
		return statusOut{st, svc.Jobs.Use()}, err
	})
	tool(s, "diff", "Show a unified diff of unstaged changes (default) or staged changes, optionally for one path. A diff longer than 15000 characters is cut: ask for one path.", func(ctx context.Context, in struct {
		Path   string `json:"path,omitempty"`
		Staged bool   `json:"staged,omitempty"`
	}) (map[string]string, error) {
		d, err := svc.Diff(ctx, in.Path, in.Staged)
		return map[string]string{"diff": cutDiff(d, "diff with one path")}, err
	})
	tool(s, "stage", "Stage changes (all when paths is empty) for the next commit.", func(ctx context.Context, in pathsIn) (done, error) {
		return done{true}, svc.Stage(ctx, in.Paths)
	})
	tool(s, "unstage", "Unstage changes (all when paths is empty); the files keep their content.", func(ctx context.Context, in pathsIn) (done, error) {
		return done{true}, svc.Unstage(ctx, in.Paths)
	})
	tool(s, "discard", "Throw away unstaged changes to the given paths; untracked files are deleted.", func(ctx context.Context, in struct {
		Paths []string `json:"paths"`
	}) (done, error) {
		return done{true}, svc.Discard(ctx, in.Paths)
	})
	// Agents never get the force flag: only a person in the web UI may skip a check.
	tool(s, "commit", "Commit the staged changes. Refused unless run_check passed for exactly these staged changes; a pass that only evaluated the machines (checks.build = false) counts. In light mode, refused only when a changed Nix file does not parse (nix-instantiate --parse; nothing is evaluated).", func(ctx context.Context, in struct {
		Message string `json:"message"`
	}) (map[string]string, error) {
		sha, err := svc.Commit(ctx, in.Message, false)
		return map[string]string{"sha": sha}, err
	})
	tool(s, "log", "List commits newest first, for the repository or one file (following renames).", func(ctx context.Context, in struct {
		Path  string `json:"path,omitempty"`
		Rev   string `json:"rev,omitempty" jsonschema:"branch or commit to start from; default HEAD"`
		Limit int    `json:"limit,omitempty" jsonschema:"how many (default 30)"`
	}) (map[string][]core.Commit, error) {
		c, err := svc.Log(ctx, in.Path, in.Rev, cmp.Or(in.Limit, 30))
		return map[string][]core.Commit{"commits": c}, err
	})
	tool(s, "show_commit", "Show a commit's message and diff. A diff longer than 15000 characters is cut: read_file_at reads a file at the commit and at its parent (rev^).", func(ctx context.Context, in struct {
		Rev string `json:"rev"`
	}) (core.CommitInfo, error) {
		c, err := svc.CommitInfo(ctx, in.Rev)
		c.Diff = cutDiff(c.Diff, "read_file_at")
		return c, err
	})
	tool(s, "read_file_at", "Read a file as it was at a commit.", func(ctx context.Context, in struct {
		Rev  string `json:"rev"`
		Path string `json:"path"`
	}) (map[string]string, error) {
		c, err := svc.FileAt(ctx, in.Rev, in.Path)
		return map[string]string{"content": c}, err
	})
	tool(s, "restore_file", "Put a file back the way it was at a commit (as an uncommitted change). Pass base_hash from read_file, or an empty base_hash when the file does not exist now; it is refused if the file changed since.", func(ctx context.Context, in struct {
		Path     string `json:"path"`
		Rev      string `json:"rev"`
		BaseHash string `json:"base_hash,omitempty" jsonschema:"hash from read_file; empty when the file does not exist now"`
	}) (done, error) {
		return done{true}, svc.Restore(ctx, in.Path, in.Rev, in.BaseHash)
	})
	tool(s, "list_branches", "List local branches and the current one.", func(ctx context.Context, _ struct{}) (core.Branches, error) {
		return svc.Branches(ctx)
	})
	tool(s, "create_branch", "Create a branch (from HEAD, or from the given commit) and switch to it.", func(ctx context.Context, in struct {
		Name string `json:"name"`
		From string `json:"from,omitempty"`
	}) (done, error) {
		return done{true}, svc.CreateBranch(ctx, in.Name, in.From)
	})
	tool(s, "switch_branch", "Switch to another local branch; refused if local changes would be lost.", func(ctx context.Context, in struct {
		Name string `json:"name"`
	}) (done, error) {
		return done{true}, svc.Switch(ctx, in.Name)
	})
	tool(s, "delete_branch", "Delete a local branch, and with remote its branch on the remote too. Refused for the current branch, a branch the machines deploy (main, or the main branch their comin follows), and a testing-<host> branch a trial is on (end_trial first); until the working copy is evaluated, which branches the machines deploy is not known, so it is refused then too (try again once fleet_overview answers). Refused for a branch with commits no deploy branch has, here or on the remote, unless discard_unmerged; a branch squashed in with merge_branch has such commits too. dropped lists them (the first 20; more counts the rest), and commit is the branch's last commit: create_branch with from brings it back while git keeps it.", func(ctx context.Context, in struct {
		Name            string `json:"name"`
		Remote          bool   `json:"remote,omitempty" jsonschema:"also delete the branch on the remote, when it has one"`
		DiscardUnmerged bool   `json:"discard_unmerged,omitempty" jsonschema:"delete it even though it has commits no deploy branch has"`
	}) (core.BranchDeleted, error) {
		return svc.DeleteBranch(ctx, in.Name, in.Remote, in.DiscardUnmerged)
	})
	tool(s, "revert_commit", "Stage the inverse of a commit (nothing is committed): run_check, then commit, like any change. With since, the inverse of every commit after since up to rev, as one change: deployments names them as culprits for a machine whose deployment failed, to bring it back to what it last deployed. Refused if there are local changes, the commits are not on the current branch (pull first), the range has a merge, or it would conflict.", func(ctx context.Context, in struct {
		Rev   string `json:"rev"`
		Since string `json:"since,omitempty" jsonschema:"optional: revert every commit after this one, up to rev"`
	}) (done, error) {
		return done{true}, svc.Revert(ctx, in.Rev, in.Since)
	})
	tool(s, "merge_branch", "Stage another branch (e.g. testing-<host>) squashed into the current one and return a suggested commit message; run_check, then commit.", func(ctx context.Context, in struct {
		Branch string `json:"branch"`
	}) (map[string]string, error) {
		msg, err := svc.Merge(ctx, in.Branch)
		return map[string]string{"message": msg}, err
	})
	tool(s, "push", "Push the current branch to the remote. Refused until the commit being pushed has passed run_check, which evaluated and dry-built every machine the push changes, or built them when the server sets checks.build = true (e.g. after a pull rebased local commits: run_check, then push). In light mode it needs no check: each machine builds the commit before it switches and reports to deployments.", func(ctx context.Context, _ struct{}) (map[string]string, error) {
		out, err := svc.Push(ctx, false)
		return map[string]string{"output": out}, err
	})
	tool(s, "try_on_machine", "Try changes on one machine before main: the staged changes (or, with nothing staged, the commits not pushed yet) are committed on the testing branch its comin follows (testing-<host> by default), on top of the main branch, and pushed. comin deploys that branch on this machine only, with switch-to-configuration test, so a reboot brings back what main gave it. Needs the main branch checked out and up to date with the remote (pull first), and a run_check that evaluated this machine (or built it, with checks.build = true). The working copy then stays on the testing branch: commit and push there to try more, and watch the machine with deployments. To promote: switch_branch to the main branch, merge_branch the testing branch, run_check, commit, push. To stop: end_trial. Refused when the testing branch holds an earlier trial the main branch does not have, unless replace.", func(ctx context.Context, in struct {
		Host    string `json:"host"`
		Message string `json:"message,omitempty" jsonschema:"the commit message for the staged changes"`
		Replace bool   `json:"replace,omitempty" jsonschema:"drop an earlier trial on the testing branch that the main branch does not have"`
	}) (core.Trial, error) {
		return svc.TryOn(ctx, in.Host, in.Message, in.Replace)
	})
	tool(s, "end_trial", "Send a machine back to its main branch after a trial: its testing branch on the remote is pointed at the main branch's last commit, which comin then deploys there. A working copy on the testing branch goes back to the main branch (a push from the testing branch would put the trial back); the trial's commits stay on the local testing branch. When its uncommitted changes conflict with the main branch, it stays and the reply says so.", func(ctx context.Context, in struct {
		Host string `json:"host"`
	}) (map[string]string, error) {
		msg, err := svc.EndTrial(ctx, in.Host)
		return map[string]string{"message": msg}, err
	})
	tool(s, "pull", "Bring the current branch up to date with the remote (fast-forward, or rebase local commits; nothing changes on conflict).", func(ctx context.Context, _ struct{}) (map[string]string, error) {
		out, err := svc.Pull(ctx)
		return map[string]string{"output": out}, err
	})

	working := func(ctx context.Context, until time.Time, tool string) (*core.Model, any, error) {
		return ready(ctx, until, tool, func() (*core.Model, *core.Job, error) { return svc.Jobs.Model(ctx, "working") })
	}
	// evaluated waits for the working copy's evaluation that tool needs: an
	// answer other than nil, nil is the tool's while the evaluation runs.
	evaluated := func(ctx context.Context, wait *int, tool string) (any, error) {
		_, p, err := working(ctx, s.until(wait), tool)
		return p, err
	}
	type hostSummary struct {
		Name        string   `json:"name"`
		System      string   `json:"system"`
		Release     string   `json:"release"`
		ManagedFile *string  `json:"managedFile"`
		Packages    int      `json:"packages"`
		Features    []string `json:"features"`
		Users       []string `json:"users"`
		Error       string   `json:"error,omitempty"`
	}
	tool(s, "fleet_overview", "Summarise every machine of the flake as Nix evaluates the working copy: system, NixOS release, package count, enabled services/programs, users, evaluation errors, and the flake inputs."+waits, func(ctx context.Context, in waitIn) (any, error) {
		m, p, err := working(ctx, s.until(in.Wait), "fleet_overview")
		if p != nil || err != nil {
			return p, err
		}
		hosts := []hostSummary{}
		for _, h := range m.Hosts {
			sum := hostSummary{Name: h.Name, System: h.System, Release: h.Release, ManagedFile: h.ManagedFile, Packages: len(h.Packages), Features: []string{}, Users: []string{}, Error: h.Error}
			for _, f := range h.Features {
				sum.Features = append(sum.Features, f.Group+"."+f.Name)
			}
			for _, u := range h.Users {
				sum.Users = append(sum.Users, u.Name)
			}
			hosts = append(hosts, sum)
		}
		out := map[string]any{"hosts": hosts, "homes": m.Homes, "inputs": m.Inputs}
		if m.Error != "" {
			out["error"] = m.Error
		}
		return out, nil
	})
	tool(s, "fleet_insights", "Health and consistency findings for the fleet (evaluation errors, firewall, SSH hardening, garbage collection, outdated flake inputs, packages missing on one machine, failed, lagging or silent deployments, the deployed branch's last commit when it has not passed a check: fix.check is that commit, for run_check; and server-disk-low when this server's own disk is nearly full, which refuses every Nix job), each with a suggested fix. noSshKey lists machines where no user has an SSH key: do not apply an SSH fix there before adding one, or nobody can log in."+waits, func(ctx context.Context, in waitIn) (any, error) {
		m, p, err := working(ctx, s.until(in.Wait), "fleet_insights")
		if errors.Is(err, core.ErrDiskLow) { // nothing evaluates: say why
			return map[string][]core.Insight{"insights": svc.Jobs.DiskInsights()}, nil
		}
		if p != nil || err != nil {
			return p, err
		}
		ov, _ := svc.Deploys.Overview(ctx, m, time.Now()) // deployment findings are extra
		found := core.Insights(m, ov.Machines, svc.Addresses(ctx), svc.TipCheck(ctx, ov.Branch), time.Now())
		return map[string][]core.Insight{"insights": append(found, svc.Jobs.DiskInsights()...)}, nil
	})
	tool(s, "deployments", "What each machine runs, as comin reports it after deploying: the last commit it deployed (or built and found unchanged) and when, a failure (phase eval, build or deploy) with what Nix said and comin's error, and how many commits it is behind the branch its comin follows (the main branch set in services.comin.remotes, or its testing branch, testing-<host> by default, when that is on top). A failed report that comin cancelled for a newer commit (its error ends in context canceled, with no error from Nix) has status superseded and is no failure. States: current, behind, stalled (it sends heartbeats but has reported nothing about its branch's last commit, target, for stalledAfter hours: comin dropped it; restart comin there or push a new commit), failed, unknown (its commit is not in this working copy: pull first), never (has not reported a deployment: the token or the url in modules/common.nix is missing, unless lastSeen shows its heartbeats). progress is the deployment under way there: its commit, its step (eval, build or deploy), an estimated percent, and how many derivations it has started of those to build and paths of those to fetch; none for a machine that deploys nothing now, or whose report module does not send it (sendsProgress). silent, whatever the state: no report or heartbeat for more than silentAfter hours (0: never flagged; 168 and behind for machines without heartbeats). system is what it last said it runs, boots, boots next (the boot loader's default) and comin last switched to on its main branch (switched), and whether a reboot is pending; expected is what its commit builds, as comin evaluates it, and drift is manual (it runs a system no deployment made: nixos-rebuild by hand or a rollback), restart (the deployment worked, and its system runs from the next boot: comin's operation there is boot, or another boot entry was picked) or unfinished (a switch that failed partway). branch is the main branch most machines follow and commits are its newest. Each machine also names its main and testing branch (try_on_machine pushes to the latest). culprits, for a machine whose deployment failed on its main branch, are the commits since the last one it deployed, newest first: revert_commit with rev the newest culprit and since the machine's commit stages their inverse, which rolls it back. A push is a deploy: call this after pushing to watch the machines catch up. reports are each machine's last history reports, newest first; failure keeps the last 40 lines of what Nix and comin said, and an older report's error only its last line.", func(ctx context.Context, in struct {
		Host    string `json:"host,omitempty" jsonschema:"only this machine"`
		History int    `json:"history,omitempty" jsonschema:"how many of each machine's last reports to list (default 3, at most 20)"`
	}) (core.DeployOverview, error) {
		ov, err := svc.Deployments(ctx)
		if err != nil {
			return ov, err
		}
		if in.Host != "" {
			ov.Machines = slices.DeleteFunc(ov.Machines, func(d core.MachineDeployment) bool { return d.Host != in.Host })
			if len(ov.Machines) == 0 {
				return ov, &core.Error{Kind: core.ErrNotFound, Msg: "no machine named " + in.Host + " in the flake or the reports"}
			}
		}
		history := limit(in.History, 3, 20)
		for i := range ov.Machines {
			d := &ov.Machines[i]
			if d.Failure != nil { // first: it points at its report
				f := *d.Failure
				f.Error = lastLines(f.Error, 40)
				d.Failure = &f
			}
			d.Reports = d.Reports[:min(len(d.Reports), history)]
			for j := range d.Reports {
				d.Reports[j].Error = lastLines(d.Reports[j].Error, 1)
			}
		}
		return ov, nil
	})
	tool(s, "machine_dependencies", "What one machine has installed, as it reported it: the closure of the system it runs, every store path with its version and size and what it references (needs the report module from the starter fleet that sends closures). Without name: the state and totals. state is ready, none (the machine does not report), shared (it reports with the shared fleet token, which cannot send closures: give it its own), old (its report module sends no closures: copy report-deployment.sh and report-deployments.nix from the starter fleet), waiting (asked; it arrives with its next report, within 15 minutes), refused or error (message says why). current is what it runs now; system, what the closure is of. With name: up to limit entries whose name contains it, exact names first, each with uses and usedBy (at most 100 each) and why, a shortest chain from the system to it; more counts the matches left out.", func(ctx context.Context, in struct {
		Host  string `json:"host"`
		Name  string `json:"name,omitempty"`
		Limit int    `json:"limit,omitempty" jsonschema:"how many entries (default 10, at most 25)"`
	}) (map[string]any, error) {
		md, err := svc.Deploys.MachineDependencies(in.Host)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"host": md.Host, "state": md.State, "message": md.Message, "system": md.System, "current": md.Current, "at": md.At, "size": md.Size, "count": len(md.Nodes)}
		if in.Name != "" {
			out["matches"], out["more"] = md.Lookup(in.Name, limit(in.Limit, 10, 25))
		}
		return out, nil
	})
	tool(s, "fleet_dependencies", "Which dependencies are installed on which machines, from the closures the machines report (see machine_dependencies): one row per name with a version (store paths without one, like unit files, are left out), with each machine's versions in hosts order (empty: not there). differs: the machines that have it disagree on its versions. Filter by a part of the name, and with differs only those rows. At most limit rows; total counts every row that matched.", func(ctx context.Context, in struct {
		Name    string `json:"name,omitempty"`
		Differs bool   `json:"differs,omitempty"`
		Limit   int    `json:"limit,omitempty" jsonschema:"how many rows (default 100, at most 300)"`
	}) (map[string]any, error) {
		f := svc.Deploys.FleetDependencies(svc.Jobs.FleetModel(ctx))
		q := strings.ToLower(in.Name)
		rows := slices.DeleteFunc(f.Rows, func(r core.DepRow) bool {
			return in.Differs && !r.Differs || !strings.Contains(strings.ToLower(r.Name), q)
		})
		return map[string]any{"hosts": f.Hosts, "rows": rows[:min(len(rows), limit(in.Limit, 100, 300))], "total": len(rows)}, nil
	})
	tool(s, "compare_option", "The effective value of NixOS options on every machine (or the given ones, where home:<name> is a standalone home and its home-manager options), with the files that set each value. Names are full option names such as services.openssh.settings.PermitRootLogin; quote segments containing dots."+waits, func(ctx context.Context, in struct {
		Names []string `json:"names"`
		Hosts []string `json:"hosts,omitempty"`
		waitIn
	}) (any, error) {
		res, p, err := ready(ctx, s.until(in.Wait), "compare_option", func() ([]core.OptionValues, *core.Job, error) { return svc.Jobs.OptionValues(ctx, in.Names, in.Hosts) })
		if p != nil || err != nil {
			return p, err
		}
		return map[string][]core.OptionValues{"values": res}, nil
	})
	tool(s, "create_machine", "Add a machine: hosts/<name>/ with default.nix for its platform (and, for a machine installed by hand, its boot loader), hardware-configuration.nix (the pasted nixos-generate-config output, or a placeholder; none for a Proxmox LXC) and a managed.json preset for the role, with the first user when given (the server role allows SSH keys only, so give it a key). With a disk layout, also disk-config.nix for disko, and nixos-anywhere writes the hardware file when a person installs the machine from its page (this tool installs nothing). Says whether the flake picks it up by itself or which line to add, and the disko input when flake.nix lacks it.", func(ctx context.Context, in core.MachineSpec) (core.MachineCreated, error) {
		return svc.CreateMachine(in)
	})
	tool(s, "host_details", "Everything the fleet model knows about one machine: packages with the files that add them, enabled features, users and home-manager, ports, file systems, files, and whether it has a managed.json. With package, only the packages (and removed packages) whose name contains it."+waits, func(ctx context.Context, in struct {
		Host    string `json:"host"`
		Package string `json:"package,omitempty" jsonschema:"list only the packages whose name contains this"`
		waitIn
	}) (any, error) {
		m, p, err := working(ctx, s.until(in.Wait), "host_details")
		if p != nil || err != nil {
			return p, err
		}
		for _, h := range m.Hosts {
			if h.Name == in.Host {
				other := func(p core.Package) bool { return !strings.Contains(p.Name, in.Package) }
				h.Packages, h.RemovedPackages = slices.DeleteFunc(slices.Clone(h.Packages), other), slices.DeleteFunc(slices.Clone(h.RemovedPackages), other)
				return h, nil
			}
		}
		return nil, &core.Error{Kind: core.ErrNotFound, Msg: "no machine named " + in.Host}
	})
	tool(s, "model_diff", "What the uncommitted changes do to each machine, compared with the last commit: packages, services/programs, users and ports added or removed, package and kernel versions. status is changed whenever the machine's system derivation changes; changed with none of those lists means another setting (a sysctl, a file outside /etc...). reboot: the kernel, its modules, the initrd or the kernel parameters change, which only a reboot applies. units: what switching does to each changed systemd unit if it runs (restart, reload, stop, keep: it runs the old version until restarted), or start for a new unit, started if a running target wants it. etc: the /etc files added, removed or changed. closure, only when this server has built both systems (a check builds them only when the server sets checks.build = true): every dependency whose version or size changes (delta in bytes) and the closure size before and after. After a nixpkgs update, ask for one host at a time."+waits, func(ctx context.Context, in struct {
		Host string `json:"host,omitempty" jsonschema:"only this machine"`
		waitIn
	}) (any, error) {
		until := s.until(in.Wait)
		head, p, err := ready(ctx, until, "model_diff", func() (*core.Model, *core.Job, error) { return svc.Jobs.Model(ctx, "head") })
		if p != nil || err != nil {
			return p, err
		}
		work, p, err := working(ctx, until, "model_diff")
		if p != nil || err != nil {
			return p, err
		}
		hosts := core.DiffModels(head, work)
		if in.Host != "" {
			hosts = slices.DeleteFunc(hosts, func(d core.HostDiff) bool { return d.Host != in.Host })
		}
		svc.Jobs.AddClosures(ctx, head, work, hosts)
		return map[string]any{"hosts": hosts}, nil
	})
	tool(s, "search_packages", "Search the packages of the nixpkgs the flake locks, from the package list its NixOS channel release published (nothing is evaluated). The first search downloads it, in seconds. A nixpkgs revision no channel released (pinned by hand) has no index: the error says so."+waits, func(ctx context.Context, in struct {
		Query string `json:"query"`
		Limit int    `json:"limit,omitempty"`
		waitIn
	}) (any, error) {
		res, p, err := ready(ctx, s.until(in.Wait), "search_packages", func() ([]core.PackageResult, *core.Job, error) {
			return svc.Jobs.SearchPackages(ctx, in.Query, in.Limit)
		})
		if p != nil || err != nil {
			return p, err
		}
		return map[string][]core.PackageResult{"results": res}, nil
	})
	tool(s, "search_options", "Search the documented NixOS options of a machine (name, type, description, default, example), or with host home:<name> the home-manager options of a standalone home (homeConfigurations.<name>). A prefix such as services.openssh lists that module's options, enable first."+waits, func(ctx context.Context, in struct {
		Host  string `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or home:<name> for a standalone home"`
		Query string `json:"query"`
		Limit int    `json:"limit,omitempty" jsonschema:"how many (default 20, at most 200)"`
		waitIn
	}) (any, error) {
		res, p, err := ready(ctx, s.until(in.Wait), "search_options", func() ([]core.OptionDoc, *core.Job, error) {
			return svc.Jobs.SearchOptions(ctx, in.Host, in.Query, cmp.Or(in.Limit, 20))
		})
		if p != nil || err != nil {
			return p, err
		}
		return map[string][]core.OptionDoc{"results": res}, nil
	})

	type hostPackages struct {
		Host     string   `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for every machine: modules/managed.json, which applies below each machine's own managed.json where its managed.nix is version 3; or home:<name> for a standalone home (homeConfigurations.<name>) that loads modules/managed-home.nix, whose file is homes/<name>/managed.json; or module:<name> for a fleet module (list_modules), whose packages and settings apply where a machine turns it on"`
		Packages []string `json:"packages" jsonschema:"nixpkgs attribute names, e.g. htop or python3Packages.requests"`
	}
	type hostPath struct {
		Host string   `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for every machine: modules/managed.json, which applies below each machine's own managed.json where its managed.nix is version 3; or home:<name> for a standalone home (homeConfigurations.<name>) that loads modules/managed-home.nix, whose file is homes/<name>/managed.json; or module:<name> for a fleet module (list_modules), whose packages and settings apply where a machine turns it on"`
		Path []string `json:"path" jsonschema:"option path as separate parts, e.g. [\"services\", \"openssh\", \"enable\"]"`
	}
	tool(s, "add_packages", "Install nixpkgs packages on a machine, through its managed.json (hosts/<host>/managed.json).", func(ctx context.Context, in hostPackages) (core.ManagedView, error) {
		return svc.AddPackages(in.Host, in.Packages)
	})
	tool(s, "remove_packages", "Remove packages from a machine's managed.json. Packages added in hand-written Nix files must be edited there.", func(ctx context.Context, in hostPackages) (core.ManagedView, error) {
		return svc.RemovePackages(in.Host, in.Packages)
	})
	tool(s, "edit_packages", "Change a machine's packages through its managed.json, or with user a home-manager user's home.packages: add and remove attributes of managed.json's own list, and exclude package names (as host_details lists them) wherever they are added, NixOS defaults and hand-written Nix included; restore gives an excluded name back. With host *, for every machine: a name a machine excludes takes a shared package out of it, a shared exclusion never takes out what either file adds, and a user's shared home packages apply where that machine's managed.json has the user's home. host_details lists excluded ones as removedPackages, and corePackages that a working system needs.", func(ctx context.Context, in struct {
		Host string `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for every machine: modules/managed.json, which applies below each machine's own managed.json where its managed.nix is version 3; or home:<name> for a standalone home (homeConfigurations.<name>) that loads modules/managed-home.nix, whose file is homes/<name>/managed.json; or module:<name> for a fleet module (list_modules), whose packages and settings apply where a machine turns it on"`
		core.PackageEdit
	}) (core.ManagedView, error) {
		return svc.EditPackages(in.Host, in.PackageEdit)
	})
	tool(s, "set_package_override", "Change how a package (by nixpkgs attribute) is built on a machine, for everything there that uses it: from, a flake input that is another nixpkgs (e.g. nixpkgs-unstable, added to flake.nix's inputs and locked with flake_lock) to take it from instead, arguments for .override, attributes for .overrideAttrs, a version with its source (a URL or a GitHub repository at a revision), and patches (a URL or a file in the machine's folder). An empty hash makes run_check fail and print the right one. Without override, the package is put back as nixpkgs has it. For anything else, write hosts/<host>/packages/<attribute>.nix with write_file: { pkgs, prev, lib, ... }: pkg: <package>.", func(ctx context.Context, in struct {
		Host     string                `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for every machine: modules/managed.json, which applies below each machine's own managed.json where its managed.nix is version 3"`
		Attr     string                `json:"attr" jsonschema:"nixpkgs attribute, e.g. htop"`
		Override *core.PackageOverride `json:"override,omitempty"`
	}) (core.ManagedView, error) {
		return svc.SetPackageOverride(in.Host, in.Attr, in.Override, nil)
	})
	tool(s, "set_home_manager", "Turn home-manager on (with stateVersion for a user without it yet, e.g. the machine's release 26.05) or off for a user of a machine, through its managed.json. Then edit_packages with user, and set_option on home-manager.users.<user>.… (search_options with that prefix). Dotfiles are files in hosts/<host>/home/<user>/files/ (linked at ~/, copied to the Nix store: never a secret; see link_home_secret), and hosts/<host>/home/<user>/custom.nix is a home-manager module of your own. Needs home-manager's NixOS module in the machine's flake modules.", func(ctx context.Context, in struct {
		Host string `json:"host" jsonschema:"machine name (nixosConfigurations attribute)"`
		core.HomeEdit
	}) (core.ManagedView, error) {
		return svc.SetHome(in.Host, in.HomeEdit)
	})
	tool(s, "link_home_secret", "Link a secret the machine gets (host_details' secrets, from set_secret or Nix by hand) as a whole file in a user's home, e.g. ~/.netrc, through managed.json's home.<user>.secrets: the secret becomes the user's, and the file a link into /run/secrets, so its value never reaches the Nix store. Without secret, the link at path goes. For a file mixing text and secrets, write hosts/<host>/home/<user>/templates/<path> with write_file: it is linked at ~/<path>, with every @secret:<name>@ in it replaced by that secret on the machine. Both need managed.nix 5 (update_managed_module) and sops-nix (modules/secrets.nix).", func(ctx context.Context, in struct {
		Host string `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for every machine whose managed.json has the user's home (modules/managed.json)"`
		core.HomeSecretEdit
	}) (core.ManagedView, error) {
		return svc.LinkHomeSecret(in.Host, in.HomeSecretEdit)
	})
	tool(s, "set_home_config", "Add an app's settings file in a user's home to managed.json's home.<user>.configs, or change how it is written, keeping its keys: for an app that rewrites its own settings (Supersonic's .config/supersonic/config.toml, Vesktop's settings.json, Claude Code's .claude/settings.json), where a file linked by home-manager would break it. On the machine, at every home-manager activation and login, mode merge writes the declared keys and keeps every other key the app wrote, and mode seed writes the whole file only when there is none. The file is rewritten only when it changes, keeps its mode (0600 once it holds a secret), and is left as it is, with a line in the activation log, when it does not parse. Set process for an app that keeps its settings in memory and writes them whole on exit, and lock for one that takes a lock folder. Then add keys with set_home_config_key. With remove, the file is no longer written; it stays on the machine. Logins an app keeps in its own databases or rotating tokens stay in the app. Needs managed.nix 6 (update_managed_module; host_details' managedVersion). The result is the managed file, which names secrets and never holds a value.", func(ctx context.Context, in struct {
		Host string `json:"host" jsonschema:"machine name (nixosConfigurations attribute), * for every machine whose managed.json has the user's home (modules/managed.json; the machine's own config at a path wins), or home:<name> for a standalone home, without user and without secrets"`
		core.HomeConfigEdit
	}) (core.ManagedView, error) {
		return svc.SetHomeConfig(in.Host, in.HomeConfigEdit)
	})
	type configKeyIn struct {
		Host string   `json:"host" jsonschema:"machine name (nixosConfigurations attribute), * for every machine whose managed.json has the user's home (modules/managed.json; the machine's own config at a path wins), or home:<name> for a standalone home, without user and without secrets"`
		User string   `json:"user,omitempty" jsonschema:"a home-manager user of the machine; none for a standalone home"`
		Path string   `json:"path" jsonschema:"the config's file in ~, added with set_home_config"`
		Key  []string `json:"key" jsonschema:"the key's path in the file, part by part: [\"Application\", \"EnableSystemTray\"]; [\"Servers[ID=8f2c…]\", \"Hostname\"] is the key Hostname of the item of the list Servers whose ID is 8f2c…, added when missing; an INI key is [section, key], a properties key is one part, dots included"`
	}
	tool(s, "set_home_config_key", "Set one key of an app config in a user's home (set_home_config) to a value, or to one of the machine's secrets (host_details' secrets, from set_secret). A value is copied to the Nix store, which every user of the machine can read: put passwords and tokens in secret. A secret's value is read on the machine, as the user, from /run/secrets, and written into the file there: managed.json, the Nix store and this tool's result hold its name, never its value. A list value replaces the app's list whole; to set one item of a list, name it Name[Field=Value] in key.", func(ctx context.Context, in struct {
		configKeyIn
		Value  any    `json:"value,omitempty" jsonschema:"the value: boolean, number, string, list or object"`
		Secret string `json:"secret,omitempty" jsonschema:"instead of value, a secret of the machine"`
	}) (core.ManagedView, error) {
		return svc.EditHomeConfigKey(in.Host, core.HomeConfigKeyEdit{User: in.User, Path: in.Path, Key: in.Key, Value: in.Value, Secret: in.Secret})
	})
	tool(s, "remove_home_config_key", "Take a key (a value or a secret) out of an app config in a user's home, so it is no longer written. The file on the machine keeps what it has; the app's own value stays. The result names secrets and never holds a value.", func(ctx context.Context, in configKeyIn) (core.ManagedView, error) {
		return svc.EditHomeConfigKey(in.Host, core.HomeConfigKeyEdit{User: in.User, Path: in.Path, Key: in.Key, Unset: true})
	})
	tool(s, "set_keyring_entry", "Store one of the machine's secrets in a user's keyring (Secret Service: GNOME Keyring) once their graphical session starts, for an app that reads its password there, such as Supersonic (go-keyring: attributes service=supersonic and username=<the server's ID>, in the login collection). It goes in managed.json's home.<user>.keyring; an entry with the same attributes (or those in was) is replaced. On the machine a user service stores it in the login collection, else the default one, only when it is missing or different, and never logs it. Never use it for a key an app made for itself (Brave Safe Storage, an app's store key): a new value breaks what that key encrypts. Needs managed.nix 6. The result names the secret and never holds its value.", func(ctx context.Context, in struct {
		Host string `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for every machine whose managed.json has the user's home"`
		core.KeyringEdit
	}) (core.ManagedView, error) {
		in.Remove = false
		return svc.EditKeyring(in.Host, in.KeyringEdit)
	})
	tool(s, "remove_keyring_entry", "Take the keyring entry with these attributes out of a user's home in managed.json. The item already stored in the machine's keyring stays there. The result never holds a secret's value.", func(ctx context.Context, in struct {
		Host       string            `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for modules/managed.json"`
		User       string            `json:"user" jsonschema:"a home-manager user of the machine"`
		Attributes map[string]string `json:"attributes" jsonschema:"the entry's attributes"`
	}) (core.ManagedView, error) {
		return svc.EditKeyring(in.Host, core.KeyringEdit{User: in.User, KeyringEntry: core.KeyringEntry{Attributes: in.Attributes}, Remove: true})
	})
	tool(s, "copy_to_machines", "Copy, from one machine to others, how a package is changed (packageOverride) or a user's home (home), as that machine's managed.json and folder have it. A machine that already has another value for something copied is refused whole and listed with its conflicts; nothing is overwritten. Home package lists are joined; home.stateVersion is not copied, so a machine where the user has no home yet also needs set_home_manager with its stateVersion.", func(ctx context.Context, in struct {
		Host string `json:"host" jsonschema:"the machine to copy from"`
		core.CopyRequest
	}) (copyOut, error) {
		r, err := svc.Copy(in.Host, in.CopyRequest)
		return copyOut{r}, err
	})
	tool(s, "update_managed_module", "Replace modules/managed.nix with this server's version, and write modules/managed-configs.py next to it, which it runs on the machines. host_details' managedVersion 7 is needed for fleet modules (list_modules), 6 for set_home_config and set_keyring_entry, 5 for link_home_secret and home templates, 4 for an override's from, 3 for host * (modules/managed.json), and 2 for removed packages, overrides, home-manager and the files next to managed.json. With home, write modules/managed-home.nix instead, which applies a standalone home's homes/<name>/managed.json (host home:<name>; packages, removed packages and settings, plus custom.nix and files/<path> linked at ~/<path> next to it) once the home's modules in flake.nix have (import ./modules/managed-home.nix ./homes/<name>/managed.json), or (./homes + \"/<name>/managed.json\") for a name a Nix path cannot hold such as pablo@laptop; fleet_overview's homes show managedFile once it does. Pass base_hash from read_file, empty when the file does not exist.", func(ctx context.Context, in struct {
		BaseHash string `json:"base_hash,omitempty"`
		Home     bool   `json:"home,omitempty" jsonschema:"write modules/managed-home.nix, for standalone homes"`
	}) (map[string]string, error) {
		h, err := svc.UpdateManagedModule(in.BaseHash, in.Home)
		return map[string]string{"hash": h}, err
	})
	tool(s, "update_report_module", "Set up deployment reports on every machine comin deploys: write this server's report module (modules/report-deployment.sh and modules/report-deployments.nix), which tells deployments what each machine runs and why a deployment failed; have every machine that does not load it load it, from a new custom.nix next to its managed.json; and give every machine that loads it without an address the one most of the fleet reports to (else url) as fleet.deployReport.url in its managed.json. fleet_insights' report-module-old, report-module-missing and report-no-url name the machines that need it. byHand lists machines it could not set up without editing a file of yours (a custom.nix of their own, no managed.nix that loads one, or a managed.json elsewhere than hosts/<name>/): add an import of modules/report-deployments.nix, or the address, by hand. notEvaluated did not evaluate. Refused when the repository's module is newer than this server's. Then run_check (unless in light mode), commit and push."+waits, func(ctx context.Context, in struct {
		URL string `json:"url,omitempty" jsonschema:"the address the machines reach this server at (e.g. http://nixos-manager.home.lan:8080), used when no machine reports yet"`
		waitIn
	}) (any, error) {
		if p, err := evaluated(ctx, in.Wait, "update_report_module"); p != nil || err != nil {
			return p, err
		}
		return svc.UpdateReportModule(ctx, in.URL)
	})
	tool(s, "set_option", "Set a NixOS option on a machine through its managed.json, e.g. path [\"services\",\"openssh\",\"enable\"] with value true. Use search_options to find options and their types. A fleet module is turned on with path [\"fleet\",\"modules\",\"<name>\",\"enable\"] and value true, and its options set per machine at [\"fleet\",\"modules\",\"<name>\",\"<option>\"]; with host module:<name>, the path is a setting of the module itself, where a string \"@option:<option>@\" stands for that option's value on each machine.", func(ctx context.Context, in struct {
		Host  string   `json:"host" jsonschema:"machine name (nixosConfigurations attribute), or * for every machine: modules/managed.json, which applies below each machine's own managed.json where its managed.nix is version 3; or home:<name> for a standalone home (homeConfigurations.<name>) that loads modules/managed-home.nix, whose file is homes/<name>/managed.json; or module:<name> for a fleet module (list_modules), whose packages and settings apply where a machine turns it on"`
		Path  []string `json:"path"`
		Value any      `json:"value" jsonschema:"the JSON value: boolean, number, string, list or object"`
	}) (core.ManagedView, error) {
		return svc.SetOption(in.Host, in.Path, in.Value, nil)
	})
	tool(s, "unset_option", "Remove an option setting from a machine's managed.json.", func(ctx context.Context, in hostPath) (core.ManagedView, error) {
		return svc.UnsetOption(in.Host, in.Path, nil)
	})
	tool(s, "list_modules", "The fleet modules: modules/fleet/<name>/managed.json, each a NixOS module that bundles packages and settings, which a machine turns on with the option fleet.modules.<name>.enable (managed.nix 7). Each has its description, the options it declares (fleet.modules.<name>.<option>, with type, default and description), its packages and settings, and custom.nix when it has a NixOS module of its own next to it. host_details' modules say where each is on, and each option's value there.", func(ctx context.Context, _ struct{}) (modulesOut, error) {
		ms, err := svc.ListModules()
		return modulesOut{ms}, err
	})
	tool(s, "create_module", "Create an empty fleet module, modules/fleet/<name>/managed.json, on no machine yet. Then add packages (add_packages) and settings (set_option) with host module:<name>, which edits only a module that exists, declare options with edit_module, and turn it on per machine with set_option [\"fleet\",\"modules\",\"<name>\",\"enable\"] true (host * for every machine).", func(ctx context.Context, in struct {
		Name        string `json:"name" jsonschema:"letters, digits, _ and -, starting with a letter or _: the folder and fleet.modules.<name>"`
		Description string `json:"description,omitempty"`
	}) (core.FleetModule, error) {
		return svc.CreateModule(in.Name, in.Description)
	})
	tool(s, "edit_module", "Change a fleet module's description, and add, replace or remove (null) the options it declares: fleet.modules.<name>.<option>, which machines set like any option and the module's settings use as \"@option:<option>@\". An option without a default must be set on each machine that turns the module on. Removing an option also removes the values machines and other modules set for it in managed.json files; one the settings still use is refused.", func(ctx context.Context, in struct {
		Name string `json:"name"`
		core.ModuleEdit
	}) (core.FleetModule, error) {
		return svc.EditModule(in.Name, in.ModuleEdit)
	})
	tool(s, "delete_module", "Delete a fleet module's folder, and its fleet.modules.<name> settings from every managed.json (each machine's, modules/managed.json and the other modules'), so nothing turns it on there any more. Hand-written Nix that still sets them fails the next check, which names the file.", func(ctx context.Context, in struct {
		Name string `json:"name"`
	}) (core.ModuleDeleted, error) {
		return svc.DeleteModule(ctx, in.Name)
	})

	if svc.Secrets != nil {
		// A fleet module's secrets go to the machines its evaluation turns it on.
		moduleEvaluated := func(ctx context.Context, in secretIn, wait *int, tool string) (any, error) {
			if in.Module == "" || svc.Secrets.ModulesOn == nil {
				return nil, nil
			}
			return evaluated(ctx, wait, tool)
		}
		tool(s, "list_secrets", "The fleet's secrets, kept with sops-nix: this server's age key, each machine's approved key (from its SSH host key; a machine without one gets no secrets; a person approves keys in Settings → Secrets, and proposed lists keys in secrets/hosts/ waiting for that), and the names in secrets/common.json (every machine with a key), secrets/hosts/<machine>.json and secrets/modules/<module>.json (the machines that turn that fleet module on), never a value. Each file has machines, the approved machines that can open it; a module's file also has enabledOn, the approved machines that turn the module on, and unknown, those that did not evaluate and keep what they had (both null while the working copy is evaluated, or when it does not evaluate). stale: re-encrypting is needed (reencrypt_secrets), e.g. after a machine turned a module on or off.", func(ctx context.Context, in struct {
			Module string `json:"module,omitempty" jsonschema:"only this fleet module's file"`
		}) (core.SecretsStatus, error) {
			st, err := svc.Secrets.Status(ctx)
			if in.Module != "" {
				st.Files = slices.DeleteFunc(st.Files, func(f core.SecretFile) bool { return f.Module != in.Module })
			}
			return st, err
		})
		tool(s, "set_secret", "Add or replace a secret, encrypted before it is written: for every machine with a key (no host or module), one machine (host), or the machines that turn a fleet module on (module: secrets/modules/<module>.json, after the working copy's evaluation, refused while it does not evaluate; a name belongs to one module, and a machine's own value, then a module's, wins over common.json's). It is a change in the working copy, like any other: run_check, commit and push deploy it. Values are never shown back over MCP. With module, it waits at most wait seconds for the evaluation, as tools that answer {id, kind, state, next} do.", func(ctx context.Context, in struct {
			secretIn
			Value string `json:"value" jsonschema:"the value, text up to 64 KiB"`
			waitIn
		}) (any, error) {
			host, err := in.target()
			if err != nil {
				return nil, err
			}
			if p, err := moduleEvaluated(ctx, in.secretIn, in.Wait, "set_secret"); p != nil || err != nil {
				return p, err
			}
			return done{true}, svc.Secrets.Set(ctx, host, in.Name, in.Value)
		})
		tool(s, "delete_secret", "Remove a secret (for every machine with no host or module, from one machine's file, or from a fleet module's, which waits for the evaluation like set_secret).", func(ctx context.Context, in struct {
			secretIn
			waitIn
		}) (any, error) {
			host, err := in.target()
			if err != nil {
				return nil, err
			}
			if p, err := moduleEvaluated(ctx, in.secretIn, in.Wait, "delete_secret"); p != nil || err != nil {
				return p, err
			}
			return done{true}, svc.Secrets.Delete(ctx, host, in.Name)
		})
		tool(s, "reencrypt_secrets", "Encrypt every secrets file again for exactly the keys it should have, and write .sops.yaml: after list_secrets says stale, e.g. once a machine turned a fleet module on (set_option fleet.modules.<name>.enable) and the working copy was evaluated. Then run_check, commit and push."+waits, func(ctx context.Context, in waitIn) (any, error) {
			if svc.Secrets.ModulesOn != nil {
				if p, err := evaluated(ctx, in.Wait, "reencrypt_secrets"); p != nil || err != nil {
					return p, err
				}
			}
			return done{true}, svc.Secrets.Reencrypt(ctx)
		})
	}

	tool(s, "list_targets", "List the NixOS, home-manager and nix-darwin configurations in the staged flake, with the attribute to pass to run_check for an extra dry build.", func(ctx context.Context, _ struct{}) (map[string][]core.Target, error) {
		t, err := svc.Jobs.Targets(ctx)
		return map[string][]core.Target{"targets": t}, err
	})
	tool(s, "run_check", "Validate the staged changes: nix flake check, then a dry build of every machine whose system they change compared with the newest pushed commit that passed a check (every machine when none has), then a dry build of each extra target. The changed machines are listed in summary.evaluatedOnly: each builds itself when comin deploys, and a wrong fixed-output hash only fails there. When the server sets checks.build = true, nix flake check also builds the flake's checks, and the changed machines get a real build instead and are listed in summary.built. Commit and push need it to pass, except in light mode, where it is optional. With commit, check that commit instead, compared with the newest commit before it that passed a check (for a commit pushed without one)."+jobWaits, func(ctx context.Context, in struct {
		Targets []string `json:"targets,omitempty" jsonschema:"extra attributes from list_targets to dry-build (evaluate only); the changed machines are always dry-built, or built with checks.build = true"`
		Commit  string   `json:"commit,omitempty" jsonschema:"a full commit SHA to check instead of the staged changes; takes no targets"`
		waitIn
	}) (jobOut, error) {
		j, err := svc.Jobs.Submit(ctx, core.JobRequest{Kind: "check", Targets: in.Targets, Commit: in.Commit})
		if err != nil {
			return jobOut{}, err
		}
		return waitJob(ctx, j, s.until(in.Wait)), nil
	})
	tool(s, "flake_lock", "Run nix flake lock in the working copy (after adding an input); result.inputs lists what it changed in flake.lock."+jobWaits, func(ctx context.Context, in waitIn) (jobOut, error) {
		j, err := svc.Jobs.Submit(ctx, core.JobRequest{Kind: "lock"})
		if err != nil {
			return jobOut{}, err
		}
		return waitJob(ctx, j, s.until(in.Wait)), nil
	})
	tool(s, "flake_update", "Run nix flake update for the given inputs (all when empty) in the working copy; result.inputs lists what it changed in flake.lock."+jobWaits, func(ctx context.Context, in struct {
		Inputs []string `json:"inputs,omitempty"`
		waitIn
	}) (jobOut, error) {
		j, err := svc.Jobs.Submit(ctx, core.JobRequest{Kind: "update", Inputs: in.Inputs})
		if err != nil {
			return jobOut{}, err
		}
		return waitJob(ctx, j, s.until(in.Wait)), nil
	})
	tool(s, "get_job", "Where a job stands: its state (queued, running, passed, failed or cancelled), a check's summary, the machines an evaluation of the fleet could not evaluate (failed; it passes with the others), what a lock or update changed (result.inputs), and the end of its output. Waits at most wait seconds for a queued or running job to end. Once the job has ended, call again a tool that answered {id, kind, state, next}: it answers at once. The server keeps its last jobs, none from before a restart.", func(ctx context.Context, in struct {
		ID string `json:"id"`
		waitIn
	}) (jobOut, error) {
		j, err := svc.Jobs.Lookup(in.ID)
		if err != nil {
			return jobOut{}, err
		}
		return waitJob(ctx, j, s.until(in.Wait)), nil
	})
	tool(s, "cancel_job", "Stop a queued or running job (run_check, flake_lock, flake_update, an evaluation, a search index, option values, an installer ISO): its Nix processes are killed, and it ends cancelled. A cancelled check does not count as passed; a cancelled evaluation or index is not kept, so the next request starts it again. Waits at most wait seconds for it to end.", func(ctx context.Context, in struct {
		ID string `json:"id"`
		waitIn
	}) (jobOut, error) {
		j, err := svc.Jobs.Cancel(in.ID)
		if err != nil {
			return jobOut{}, err
		}
		return waitJob(ctx, j, s.until(in.Wait)), nil
	})
	return s.Server
}

// Handler serves MCP over Streamable HTTP, with the tools of the request
// token's scope. Callers must check the token first (mcpauth.RequireBearerToken);
// DNS-rebinding protection is off because a reverse proxy (e.g. tailscale
// serve) forwards from localhost and the bearer token already blocks browsers.
func Handler(svc *core.Service, version string, maxWait time.Duration) http.Handler {
	servers := map[string]*mcp.Server{}
	for _, sc := range []auth.Scope{auth.ScopeRead, auth.ScopeEdit, auth.ScopeFull} {
		servers[string(sc)] = New(svc, version, sc, maxWait)
	}
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		if ti := mcpauth.TokenInfoFromContext(r.Context()); ti != nil && len(ti.Scopes) == 1 {
			return servers[ti.Scopes[0]]
		}
		return nil // no token: refused
	}, &mcp.StreamableHTTPOptions{DisableLocalhostProtection: true})
}
