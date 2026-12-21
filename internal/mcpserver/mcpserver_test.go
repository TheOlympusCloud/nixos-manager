package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/fakesops"
)

func TestMain(m *testing.M) {
	fakesops.Main() // when a test runs this binary as sops, age-keygen or ssh-to-age
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Unsetenv("GIT_CONFIG_COUNT")
	os.Exit(m.Run())
}

func session(t *testing.T) (*mcp.ClientSession, *core.Service) {
	t.Helper()
	repo, err := core.OpenRepo(filepath.Join(t.TempDir(), "repo"), "", "Test User", "test@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	svc := core.NewService(repo)
	svc.Secrets = core.OpenSecrets(t.TempDir(), repo) // its tools run only when a secret tool is called
	nix := filepath.Join(t.TempDir(), "nix")
	// Evaluations answer a flake without machines, so a check builds nothing; the rest echoes.
	os.WriteFile(nix, []byte("#!/bin/sh\ncase \"$*\" in *\" hash path \"*) echo sha256-fake; exit ;; esac\ncase \"$*\" in *\"eval --json\"*) echo '{\"nixos\":[],\"home\":[],\"darwin\":[]}'; exit ;; esac\necho \"nix $*\"\n"), 0o755)
	svc.Jobs.Nix = nix
	return connect(t, svc, auth.ScopeFull), svc
}

// connect is a client session with the tools of scope.
func connect(t *testing.T, svc *core.Service, scope auth.Scope) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	if _, err := New(svc, "test", scope, 0).Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// call runs a tool and decodes its structured result into out (if not nil).
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if out != nil && !res.IsError {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s result: %v", name, err)
		}
	}
	return res
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestToolsList(t *testing.T) {
	cs, _ := session(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, tl := range res.Tools {
		have[tl.Name] = true
	}
	for _, want := range []string{"list_files", "read_file", "write_file", "create_folder", "move_path", "delete_path", "format_nix",
		"status", "diff", "stage", "unstage", "discard", "commit", "log", "show_commit", "read_file_at", "restore_file",
		"list_branches", "create_branch", "switch_branch", "push", "pull", "list_targets", "run_check", "flake_lock", "flake_update",
		"fleet_overview", "host_details", "model_diff", "add_packages", "remove_packages", "set_option", "unset_option",
		"search_packages", "search_options", "fleet_insights", "compare_option", "create_machine",
		"revert_commit", "merge_branch", "deployments", "try_on_machine", "end_trial", "machine_dependencies", "fleet_dependencies"} {
		if !have[want] {
			t.Errorf("missing tool %s", want)
		}
	}
}

// fleetSession is a session whose nix is scripts/dev/fake-nix serving the fixture fleet.
func fleetSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	cs, _ := fleetService(t)
	return cs
}

// fleetService is a session on the fixture fleet, through scripts/dev/fake-nix.
func fleetService(t *testing.T) (*mcp.ClientSession, *core.Service) {
	t.Helper()
	cs, svc := session(t)
	nix, _ := filepath.Abs("../../scripts/dev/fake-nix")
	fixtures, _ := filepath.Abs("../core/testdata/fleet")
	t.Setenv("NIXMGR_FAKE_FIXTURES", fixtures)
	svc.Jobs.Nix = nix
	releases := httptest.NewServer(http.FileServer(http.Dir("../core/testdata/releases"))) // the package lists of NixOS releases
	t.Cleanup(releases.Close)
	svc.Jobs.Releases = releases.URL
	lock, _ := os.ReadFile("../core/testdata/fleet/flake.lock")
	if _, err := svc.Write("flake.lock", string(lock), ""); err != nil {
		t.Fatal(err)
	}
	return cs, svc
}

// haveBrotli says whether brotli, with which package search reads a release's
// package list, is on PATH, as the package and the Docker image put it. CI
// must have it; elsewhere the package search is left untested.
func haveBrotli(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("brotli"); err == nil {
		return true
	}
	if os.Getenv("CI") != "" {
		t.Fatal("brotli is not on PATH")
	}
	t.Log("brotli is not on PATH: the package search is not tested")
	return false
}

func TestFleetTools(t *testing.T) {
	cs := fleetSession(t)
	var overview struct {
		Hosts []struct {
			Name     string
			Packages int
			Features []string
			Error    string
		}
		Inputs []core.Input
	}
	call(t, cs, "fleet_overview", nil, &overview)
	if len(overview.Hosts) != 4 || overview.Hosts[3].Name != "workstation" || overview.Hosts[3].Packages < 20 || overview.Hosts[1].Error == "" || len(overview.Inputs) != 3 {
		t.Fatalf("overview %+v", overview)
	}
	var h core.Host
	call(t, cs, "host_details", map[string]any{"host": "pi"}, &h)
	if h.System != "aarch64-linux" || len(h.Features) == 0 {
		t.Fatalf("host details %+v", h)
	}
	if res := call(t, cs, "host_details", map[string]any{"host": "nope"}, nil); !res.IsError {
		t.Fatal("unknown host accepted")
	}
	var diff struct{ Hosts []core.HostDiff }
	call(t, cs, "model_diff", nil, &diff)
	if len(diff.Hosts) != 4 || diff.Hosts[0].Status != "added" {
		t.Fatalf("diff %+v", diff)
	}
	var health struct{ Insights []core.Insight }
	call(t, cs, "fleet_insights", nil, &health)
	if len(health.Insights) == 0 || health.Insights[0].Severity != "error" {
		t.Fatalf("fleet insights %+v", health)
	}
	var cmp struct{ Values []core.OptionValues }
	call(t, cs, "compare_option", map[string]any{"names": []string{"services.openssh.settings.PermitRootLogin"}}, &cmp)
	if len(cmp.Values) != 1 || len(cmp.Values[0].Hosts) != 4 {
		t.Fatalf("compare option %+v", cmp)
	}
	var pk struct{ Results []core.PackageResult }
	if haveBrotli(t) {
		call(t, cs, "search_packages", map[string]any{"query": "btop"}, &pk)
		if len(pk.Results) != 1 || pk.Results[0].Attr != "btop" {
			t.Fatalf("package search %+v", pk)
		}
	}
	var op struct{ Results []core.OptionDoc }
	call(t, cs, "search_options", map[string]any{"host": "workstation", "query": "jellyfin"}, &op)
	if len(op.Results) != 2 || op.Results[0].Name != "services.jellyfin.enable" {
		t.Fatalf("option search %+v", op)
	}
}

func TestManagedTools(t *testing.T) {
	cs, svc := session(t)
	var v core.ManagedView
	call(t, cs, "add_packages", map[string]any{"host": "web", "packages": []string{"htop", "git"}}, &v)
	call(t, cs, "set_option", map[string]any{"host": "web", "path": []string{"services", "openssh", "enable"}, "value": true}, &v)
	call(t, cs, "remove_packages", map[string]any{"host": "web", "packages": []string{"htop"}}, &v)
	call(t, cs, "unset_option", map[string]any{"host": "web", "path": []string{"services", "openssh", "enable"}}, &v)
	call(t, cs, "set_option", map[string]any{"host": "web", "path": []string{"time", "timeZone"}, "value": "Europe/Madrid"}, &v)
	got, err := svc.ManagedView("web")
	if err != nil || len(got.Packages) != 1 || got.Packages[0] != "git" || got.Settings["time"] == nil {
		t.Fatalf("managed file after MCP edits %+v %v", got, err)
	}
	if res := call(t, cs, "add_packages", map[string]any{"host": "web", "packages": []string{"$(evil)"}}, nil); !res.IsError {
		t.Fatal("invalid package accepted over MCP")
	}
}

// Defaults, overrides and homes go through the same managed.json over MCP.
func TestCustomisationTools(t *testing.T) {
	cs, svc := session(t)
	var v core.ManagedView
	call(t, cs, "edit_packages", map[string]any{"host": "web", "exclude": []string{"perl"}, "add": []string{"btop"}}, &v)
	call(t, cs, "set_package_override", map[string]any{"host": "web", "attr": "btop", "override": map[string]any{"overrideAttrs": map[string]any{"doCheck": false}}}, &v)
	call(t, cs, "set_home_manager", map[string]any{"host": "web", "user": "pablo", "enable": true, "stateVersion": "26.05"}, &v)
	call(t, cs, "edit_packages", map[string]any{"host": "web", "user": "pablo", "add": []string{"ripgrep"}}, &v)
	call(t, cs, "link_home_secret", map[string]any{"host": "web", "user": "pablo", "path": ".netrc", "secret": "netrc"}, &v)
	got, err := svc.ManagedView("web")
	if err != nil || got.RemovedPackages[0] != "perl" || got.PackageOverrides["btop"].OverrideAttrs["doCheck"] != false || got.Home["pablo"].Packages[0] != "ripgrep" ||
		got.Home["pablo"].Secrets[".netrc"] != "netrc" {
		t.Fatalf("managed file after MCP edits %+v %v", got, err)
	}
	if res := call(t, cs, "set_package_override", map[string]any{"host": "web", "attr": "btop", "override": map[string]any{"src": map[string]any{"url": "file:///etc/shadow"}}}, nil); !res.IsError {
		t.Fatal("a file:// source accepted over MCP")
	}
	var h struct{ Hash string }
	call(t, cs, "update_managed_module", map[string]any{}, &h)
	if h.Hash == "" {
		t.Fatal("no modules/managed.nix written")
	}
	call(t, cs, "update_managed_module", map[string]any{"home": true}, &h)
	call(t, cs, "edit_packages", map[string]any{"host": "home:pablo@laptop", "add": []string{"jq"}}, &v)
	if v.Path != "homes/pablo@laptop/managed.json" || v.Packages[0] != "jq" {
		t.Fatalf("standalone home over MCP %+v", v)
	}
	if _, _, err := svc.Read("modules/managed-home.nix"); err != nil {
		t.Fatalf("no modules/managed-home.nix written: %v", err)
	}
}

// App configs and keyring entries over MCP: a secret's name goes into managed.json
// and the results, never its value.
func TestHomeConfigTools(t *testing.T) {
	cs, svc := session(t)
	var v core.ManagedView
	p := ".config/supersonic/config.toml"
	call(t, cs, "set_home_config", map[string]any{"host": "web", "user": "pablo", "path": p, "format": "toml", "process": "supersonic"}, &v)
	call(t, cs, "set_home_config_key", map[string]any{"host": "web", "user": "pablo", "path": p, "key": []string{"Servers[ID=a1]", "Hostname"}, "value": "https://music.example"}, &v)
	call(t, cs, "set_home_config_key", map[string]any{"host": "web", "user": "pablo", "path": p, "key": []string{"Servers[ID=a1]", "Token"}, "secret": "music-token"}, &v)
	call(t, cs, "set_keyring_entry", map[string]any{"host": "web", "user": "pablo", "label": "pw", "attributes": map[string]string{"service": "supersonic", "username": "a1"}, "secret": "music"}, &v)
	got, err := svc.ManagedView("web")
	c := got.Home["pablo"].Configs[p]
	if err != nil || c.Process != "supersonic" || c.Settings["Servers[ID=a1]"] == nil || c.Secrets["Servers[ID=a1]"].(map[string]any)["Token"] != "music-token" ||
		len(got.Home["pablo"].Keyring) != 1 {
		t.Fatalf("managed file after MCP edits %+v %v", got.Home["pablo"], err)
	}
	call(t, cs, "remove_home_config_key", map[string]any{"host": "web", "user": "pablo", "path": p, "key": []string{"Servers[ID=a1]", "Token"}}, &v)
	call(t, cs, "remove_keyring_entry", map[string]any{"host": "web", "user": "pablo", "attributes": map[string]string{"service": "supersonic", "username": "a1"}}, &v)
	if c := v.Home["pablo"].Configs[p]; c.Secrets != nil || len(v.Home["pablo"].Keyring) != 0 {
		t.Fatalf("after removing %+v", v.Home["pablo"])
	}
	if res := call(t, cs, "set_home_config_key", map[string]any{"host": "web", "user": "pablo", "path": p, "key": []string{"a"}, "secret": "not a name"}, nil); !res.IsError {
		t.Fatal("a bad secret name accepted over MCP")
	}
}

func TestFleetModuleTools(t *testing.T) {
	cs, svc := session(t)
	var m core.FleetModule
	call(t, cs, "create_module", map[string]any{"name": "media", "description": "Jellyfin"}, &m)
	call(t, cs, "edit_module", map[string]any{"name": "media", "options": map[string]any{"port": map[string]any{"type": "port", "default": 8096}, "users": map[string]any{"type": "listOf str"}}}, &m)
	var v core.ManagedView
	call(t, cs, "add_packages", map[string]any{"host": "module:media", "packages": []string{"ffmpeg"}}, &v)
	call(t, cs, "set_option", map[string]any{"host": "module:media", "path": []string{"networking", "firewall", "allowedTCPPorts"}, "value": []string{"@option:port@"}}, &v)
	call(t, cs, "set_option", map[string]any{"host": "web", "path": []string{"fleet", "modules", "media", "users"}, "value": []string{"pablo"}}, &v)
	var list struct{ Modules []core.FleetModule }
	call(t, cs, "list_modules", map[string]any{}, &list)
	if len(list.Modules) != 1 || list.Modules[0].Packages[0] != "ffmpeg" || list.Modules[0].Options["port"].Type != "port" || len(list.Modules[0].Options) != 2 {
		t.Fatalf("listed %+v", list)
	}
	call(t, cs, "edit_module", map[string]any{"name": "media", "options": map[string]any{"users": nil}}, &m)
	if web, err := svc.ManagedView("web"); err != nil || len(web.Settings) != 0 {
		t.Fatalf("web still sets the removed option %+v %v", web.Settings, err)
	}
	if res := call(t, cs, "edit_module", map[string]any{"name": "media", "options": map[string]any{"port": nil}}, nil); !res.IsError || !strings.Contains(text(res), "@option:port@") {
		t.Fatalf("an option still in use removed: %s", text(res))
	}
	var d core.ModuleDeleted
	call(t, cs, "delete_module", map[string]any{"name": "media"}, &d)
	if d.Path != "modules/fleet/media/managed.json" {
		t.Fatalf("deleted %+v", d)
	}
}

// A fleet module's secrets over MCP: set_secret with module encrypts them for
// the machines that turn it on, list_secrets names those, and reencrypt_secrets
// follows another machine turning it on. No result holds the value.
func TestModuleSecretTools(t *testing.T) {
	cs, svc := session(t)
	tools := fakesops.Tools(t)
	sec := svc.Secrets
	sec.Sops, sec.AgeKeygen, sec.SSHToAge = tools.Sops, tools.AgeKeygen, tools.SSHToAge
	on := map[string][]string{"ares": {"bsc"}, "hades": {}}
	sec.ModulesOn = func(context.Context, bool) (map[string][]string, error) { return on, nil }
	for _, h := range []string{"ares", "hades"} {
		pub, _ := fakesops.HostKey(t)
		if _, err := sec.SetMachineKey(context.Background(), h, pub); err != nil {
			t.Fatal(err)
		}
	}
	call(t, cs, "create_module", map[string]any{"name": "bsc"}, nil)
	const value = "correct horse battery"
	if res := call(t, cs, "set_secret", map[string]any{"name": "bsc-password", "value": value, "module": "bsc"}, nil); res.IsError {
		t.Fatal(text(res))
	}
	list := func() (core.SecretsStatus, string) {
		var st core.SecretsStatus
		res := call(t, cs, "list_secrets", map[string]any{"module": "bsc"}, &st)
		return st, text(res)
	}
	st, raw := list()
	if len(st.Files) != 1 || st.Files[0].Path != "secrets/modules/bsc.json" || !slices.Equal(st.Files[0].Machines, []string{"ares"}) ||
		!slices.Equal(st.Files[0].EnabledOn, []string{"ares"}) || st.Stale || strings.Contains(raw, value) {
		t.Fatalf("listed %s", raw)
	}
	on = map[string][]string{"ares": {"bsc"}, "hades": {"bsc"}}
	if st, _ := list(); !st.Stale || !st.Files[0].Stale {
		t.Fatalf("not stale after hades turned bsc on: %+v", st)
	}
	if res := call(t, cs, "reencrypt_secrets", map[string]any{}, nil); res.IsError {
		t.Fatal(text(res))
	}
	if st, _ := list(); st.Stale || !slices.Equal(st.Files[0].Machines, []string{"ares", "hades"}) {
		t.Fatalf("after reencrypt_secrets: %+v", st)
	}
	if res := call(t, cs, "set_secret", map[string]any{"name": "x", "value": "v", "module": "bsc", "host": "ares"}, nil); !res.IsError {
		t.Fatal("host and module both accepted")
	}
	if res := call(t, cs, "delete_secret", map[string]any{"name": "bsc-password", "module": "bsc"}, nil); res.IsError {
		t.Fatal(text(res))
	}
	if st, _ := list(); len(st.Files) != 0 {
		t.Fatalf("after delete_secret: %+v", st.Files)
	}
}

func TestEditCheckCommitFlow(t *testing.T) {
	cs, svc := session(t)
	var w struct{ Hash string }
	call(t, cs, "write_file", map[string]any{"path": "hosts/web/default.nix", "content": "{ }\n"}, &w)
	if res := call(t, cs, "write_file", map[string]any{"path": "hosts/web/default.nix", "content": "x", "base_hash": "stale"}, nil); !res.IsError || !strings.Contains(text(res), "changed since") {
		t.Fatalf("stale write not refused: %s", text(res))
	}
	var r struct{ Content, Hash string }
	call(t, cs, "read_file", map[string]any{"path": "hosts/web/default.nix"}, &r)
	if r.Content != "{ }\n" || r.Hash != w.Hash {
		t.Fatalf("read %+v", r)
	}
	if res := call(t, cs, "read_file", map[string]any{"path": "../etc/passwd"}, nil); !res.IsError {
		t.Fatal("path escape not refused")
	}

	call(t, cs, "stage", map[string]any{}, nil)
	if res := call(t, cs, "commit", map[string]any{"message": "feat: add web"}, nil); !res.IsError || !strings.Contains(text(res), "run the checks first") {
		t.Fatalf("unchecked commit not refused: %s", text(res))
	}
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "commit", Arguments: map[string]any{"message": "x", "force": true}}); err == nil && !res.IsError {
		t.Fatal("an agent bypassed the check with force")
	}
	var job struct{ State, Output string }
	call(t, cs, "run_check", map[string]any{"targets": []string{"nixosConfigurations.web.config.system.build.toplevel"}}, &job)
	if job.State != "passed" || !strings.Contains(job.Output, "flake check") {
		t.Fatalf("check %+v", job)
	}
	var st core.Status
	call(t, cs, "status", nil, &st)
	if !st.StagedChecked {
		t.Fatal("status does not show the passed check")
	}
	var c struct{ SHA string }
	call(t, cs, "commit", map[string]any{"message": "feat: add web"}, &c)

	// The UI's service sees the same commit, made as the configured human.
	log, err := svc.Log(context.Background(), "hosts/web/default.nix", "", 5)
	if err != nil || len(log) != 1 || log[0].SHA != c.SHA || log[0].Author != "Test User" {
		t.Fatalf("log %+v %v", log, err)
	}
	var info core.CommitInfo
	call(t, cs, "show_commit", map[string]any{"rev": c.SHA}, &info)
	if !strings.Contains(info.Diff, "hosts/web/default.nix") {
		t.Fatalf("show_commit %+v", info)
	}

	// restore_file refuses to overwrite an edit it has not seen.
	call(t, cs, "write_file", map[string]any{"path": "hosts/web/default.nix", "content": "{ edited = true; }\n", "base_hash": r.Hash}, nil)
	if res := call(t, cs, "restore_file", map[string]any{"path": "hosts/web/default.nix", "rev": c.SHA, "base_hash": r.Hash}, nil); !res.IsError {
		t.Fatal("restore over an unseen edit was accepted")
	}
	call(t, cs, "read_file", map[string]any{"path": "hosts/web/default.nix"}, &r)
	if res := call(t, cs, "restore_file", map[string]any{"path": "hosts/web/default.nix", "rev": c.SHA, "base_hash": r.Hash}, nil); res.IsError {
		t.Fatalf("restore with the current hash: %s", text(res))
	}
}

// platform is optional: clients written before it existed still create physical machines.
func TestCreateMachinePlatform(t *testing.T) {
	cs, _ := session(t)
	var res core.MachineCreated
	call(t, cs, "create_machine", map[string]any{"name": "pc", "system": "x86_64-linux", "role": "minimal"}, &res)
	if len(res.Files) != 3 {
		t.Fatalf("without a platform: %+v", res)
	}
	call(t, cs, "create_machine", map[string]any{"name": "ct", "system": "x86_64-linux", "role": "server", "platform": "proxmox-lxc"}, &res)
	if strings.Join(res.Files, " ") != "hosts/ct/default.nix hosts/ct/managed.json" {
		t.Fatalf("container: %+v", res)
	}
	if r := call(t, cs, "create_machine", map[string]any{"name": "x", "system": "x86_64-linux", "role": "minimal", "platform": "xen"}, nil); !r.IsError {
		t.Fatal("an unknown platform was accepted")
	}
}

// The first user, through MCP: the machine can be logged into once deployed.
func TestCreateMachineWithAUser(t *testing.T) {
	cs, svc := session(t)
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl pablo@laptop"
	user := map[string]any{"name": "pablo", "keys": []string{key}, "wheel": true, "home": true}
	call(t, cs, "create_machine", map[string]any{"name": "nas", "system": "x86_64-linux", "role": "server", "user": user}, nil)
	v, err := svc.ManagedView("nas")
	if err != nil || v.Home["pablo"].Packages == nil || !strings.Contains(fmt.Sprint(v.Settings["users"]), key) {
		t.Fatalf("%v %+v", err, v)
	}
	if r := call(t, cs, "create_machine", map[string]any{"name": "x", "system": "x86_64-linux", "role": "server", "user": map[string]any{"name": "Root!"}}, nil); !r.IsError {
		t.Fatal("a bad user name was accepted")
	}
}

// Every tool has a deliberate scope, and the table names no tool that is gone.
func TestEveryToolHasAScope(t *testing.T) {
	cs, _ := session(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tl := range res.Tools {
		seen[tl.Name] = true
		if _, ok := toolScope[tl.Name]; !ok {
			t.Errorf("%s has no scope", tl.Name)
		}
	}
	for name := range toolScope {
		if !seen[name] {
			t.Errorf("toolScope names %s, which does not exist", name)
		}
	}
}

// run_check takes a commit, for the deployed commit Health says is unchecked.
func TestRunCheckOfACommit(t *testing.T) {
	cs, svc := session(t)
	ctx := context.Background()
	call(t, cs, "write_file", map[string]any{"path": "hosts/web/default.nix", "content": "{ }\n"}, nil)
	call(t, cs, "stage", map[string]any{}, nil)
	sha, err := svc.Commit(ctx, "pushed without a check", true)
	if err != nil {
		t.Fatal(err)
	}
	var health struct{ Insights []core.Insight }
	call(t, cs, "fleet_insights", nil, &health)
	if !slices.ContainsFunc(health.Insights, func(in core.Insight) bool { return in.ID == "unchecked-commit" && in.Fix != nil && in.Fix.Check == sha }) {
		t.Fatalf("insights %+v", health.Insights)
	}
	var job struct{ State, Output string }
	call(t, cs, "run_check", map[string]any{"commit": sha}, &job)
	if job.State != "passed" || !strings.Contains(job.Output, "Checking commit "+sha[:12]) {
		t.Fatalf("check %+v", job)
	}
	if res := call(t, cs, "run_check", map[string]any{"commit": sha}, nil); !res.IsError || !strings.Contains(text(res), "already passed") {
		t.Fatalf("second check: %s", text(res))
	}
}

// status tells this server's free disk and memory; fleet_insights warns when
// the disk is nearly full, and says so alone when nothing can be evaluated.
func TestServerUse(t *testing.T) {
	cs, svc := fleetService(t)
	svc.Jobs.DiskPaths = []string{t.TempDir()}
	svc.Jobs.MinFree = 1
	var st struct {
		Branch string
		Server core.ServerUse
	}
	call(t, cs, "status", nil, &st)
	if d := st.Server.Disks; st.Branch == "" || len(d) != 1 || d[0].Free == 0 || d[0].Total < d[0].Free || st.Server.MinFree != 1 || st.Server.Memory == 0 {
		t.Fatalf("status %+v", st)
	}
	lowDisk := func(in []core.Insight) bool {
		return slices.ContainsFunc(in, func(i core.Insight) bool { return i.ID == "server-disk-low" && i.Severity == "warning" })
	}
	var health struct{ Insights []core.Insight }
	call(t, cs, "fleet_insights", nil, &health)
	if lowDisk(health.Insights) {
		t.Fatalf("plenty of room: %+v", health.Insights)
	}
	svc.Jobs.MinFree = 1 << 62 // more than any disk has
	call(t, cs, "fleet_insights", nil, &health)
	if !lowDisk(health.Insights) || len(health.Insights) < 2 {
		t.Fatalf("an evaluated fleet on a full disk: %+v", health.Insights)
	}
	if _, err := svc.Write("hosts/new.nix", "{ }\n", ""); err != nil { // a tree not evaluated yet
		t.Fatal(err)
	}
	call(t, cs, "fleet_insights", nil, &health)
	if len(health.Insights) != 1 || !lowDisk(health.Insights) {
		t.Fatalf("nothing can be evaluated: %+v", health.Insights)
	}
}
