package templates

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// reporter writes the command report-deployments.nix builds: writeShellApplication's
// strict mode, the settings, then the script from the starter fleet. root
// stands for / when the script looks at what the machine runs.
func reporter(t *testing.T, url, tokenFile, stateDir, root string) string {
	t.Helper()
	for _, tool := range []string{"bash", "curl", "jq", "flock"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("needs %s", tool)
		}
	}
	body, err := fs.ReadFile(Fleet, "modules/report-deployment.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/usr/bin/env bash\nset -o errexit\nset -o nounset\nset -o pipefail\n" +
		"url='" + url + "'\ntoken_file='" + tokenFile + "'\nhost='pi'\nstate_dir='" + stateDir + "'\nsilent_after=2\nstalled_after=5\nroot='" + root + "'\n" +
		// Never this computer's failed units: the ones a test gives, if any.
		"systemctl() { if [[ $* == 'list-units --failed --plain --no-legend --full' ]] && type -P failed-units >/dev/null; then failed-units; fi; }\n" + string(body)
	p := filepath.Join(t.TempDir(), "report-deployment")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

type seen struct {
	auth, contentType string
	body              map[string]any
}

// fakeManager answers reports with the status in code and passes each on.
func fakeManager(t *testing.T) (*httptest.Server, chan seen, *atomic.Int32) {
	got := make(chan seen, 10)
	var code atomic.Int32
	code.Store(http.StatusNoContent)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/deployments/report" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var s seen
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &s.body); err != nil {
			t.Errorf("body %s: %v", b, err)
		}
		s.auth, s.contentType = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		got <- s
		w.WriteHeader(int(code.Load()))
	}))
	t.Cleanup(srv.Close)
	return srv, got, &code
}

// fakeSystem lays out what a NixOS machine has under root: the running and the
// booted system with a kernel each, and the system profile.
func fakeSystem(t *testing.T, root string, current, booted string) {
	t.Helper()
	store := filepath.Join(root, "nix", "store")
	for _, sys := range []string{current, booted} {
		os.MkdirAll(filepath.Join(store, sys), 0o755)
		os.MkdirAll(filepath.Join(store, "k-"+sys), 0o755)
		os.Remove(filepath.Join(store, sys, "kernel"))
		if err := os.Symlink(filepath.Join(store, "k-"+sys), filepath.Join(store, sys, "kernel")); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(root, "run"), 0o755)
	os.MkdirAll(filepath.Join(root, "nix", "var", "nix", "profiles"), 0o755)
	for link, to := range map[string]string{"run/current-system": current, "run/booted-system": booted, "nix/var/nix/profiles/system": current} {
		os.Remove(filepath.Join(root, link))
		if err := os.Symlink(filepath.Join(store, to), filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReportDeploymentScript(t *testing.T) {
	srv, got, code := fakeManager(t)
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	os.WriteFile(tokenFile, []byte("nxh_secret\n"), 0o600)
	root := filepath.Join(dir, "root")
	sys := strings.Repeat("a", 32) + "-nixos-system-pi-26.05"
	fakeSystem(t, root, sys, sys)
	script := reporter(t, srv.URL+"/", tokenFile, filepath.Join(dir, "state"), root)
	sha := strings.Repeat("a", 40)

	run := func(env ...string) string {
		t.Helper()
		cmd := exec.Command(script)
		if len(env) == 1 && env[0] == "heartbeat" { // what the timer runs
			cmd, env = exec.Command(script, "heartbeat"), nil
		}
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v exited with %v: %s", env, err, out)
		}
		return string(out)
	}
	none := func(what string) {
		t.Helper()
		select {
		case s := <-got:
			t.Errorf("%s: reported %+v", what, s)
		default:
		}
	}

	run("COMIN_GIT_SHA="+sha, "COMIN_STATUS=failed", "COMIN_GIT_REF=origin/main", "COMIN_GENERATION=5f1c",
		"COMIN_ERROR_MSG=error: \"quoted\"\nsecond line")
	s := <-got
	if at, _ := s.body["at"].(float64); math.Abs(time.Since(time.Unix(int64(at), 0)).Seconds()) > 60 {
		t.Errorf("happened at %v", s.body["at"])
	}
	delete(s.body, "at")
	want := map[string]any{"host": "pi", "commit": sha, "phase": "deploy", "status": "failed", "ref": "origin/main",
		"generation": "5f1c", "error": "error: \"quoted\"\nsecond line",
		"current": "/nix/store/" + sys, "booted": "/nix/store/" + sys, "profile": "", "switched": "", "reboot": false, "sendsClosure": true} // no boot loader under root
	if s.auth != "Bearer nxh_secret" || s.contentType != "application/json" || len(s.body) != len(want) {
		t.Fatalf("request: %+v", s)
	}
	for k, v := range want {
		if s.body[k] != v {
			t.Errorf("%s = %#v, want %#v", k, s.body[k], v)
		}
	}

	run("COMIN_PHASE=build", "COMIN_STATUS=already built", "COMIN_GIT_SHA="+sha)
	if s := <-got; s.body["phase"] != "build" || s.body["status"] != "already built" || s.body["error"] != "" {
		t.Errorf("build report: %+v", s.body)
	}

	// The new system has another kernel than the booted one: a reboot is needed.
	next := strings.Repeat("b", 32) + "-nixos-system-pi-26.05"
	fakeSystem(t, root, next, sys)
	run("heartbeat")
	if s := <-got; s.body["phase"] != "heartbeat" || s.body["current"] != "/nix/store/"+next || s.body["booted"] != "/nix/store/"+sys ||
		s.body["reboot"] != true || s.body["silentAfter"] != float64(2) || s.body["stalledAfter"] != float64(5) || s.body["commit"] != nil || s.body["sendsClosure"] != true || s.body["sendsProgress"] != true || len(s.body) != 11 {
		t.Errorf("heartbeat: %+v", s.body)
	}

	run("COMIN_STATUS=running", "COMIN_GIT_SHA="+sha)
	none("a running deployment")
	run("COMIN_PHASE=build", "COMIN_STATUS=done", "COMIN_GIT_SHA="+sha)
	none("an unknown build status")
	run("COMIN_STATUS=done", "COMIN_GIT_SHA=HEAD")
	none("a commit that is not a SHA")
	run() // comin without any variable
	none("no variables")

	code.Store(http.StatusUnauthorized)
	if out := run("COMIN_STATUS=done", "COMIN_GIT_SHA="+sha); !strings.Contains(out, "could not report") {
		t.Errorf("a refused report says nothing: %q", out)
	}
	<-got

	os.Remove(tokenFile)
	run("COMIN_STATUS=done", "COMIN_GIT_SHA="+sha)
	run("heartbeat")
	none("no token file")
	srv.Close()
	os.WriteFile(tokenFile, []byte("nxh_secret"), 0o600)
	if out := run("COMIN_STATUS=done", "COMIN_GIT_SHA="+sha); !strings.Contains(out, "could not report") {
		t.Errorf("an unreachable manager says nothing: %q", out)
	}
	if out := run("heartbeat"); !strings.Contains(out, "could not report") {
		t.Errorf("an unreachable manager says nothing to a heartbeat: %q", out)
	}
}

// put writes a file under root, with its folders.
func put(t *testing.T, root, path, content string) {
	t.Helper()
	p := filepath.Join(root, path)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// profileLink points a profile under root at a system.
func profileLink(t *testing.T, root, profile, system string) {
	t.Helper()
	p := filepath.Join(root, "nix", "var", "nix", "profiles", profile)
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.Remove(p)
	if err := os.Symlink(filepath.Join(root, "nix", "store", system), p); err != nil {
		t.Fatal(err)
	}
}

// efiVar is an EFI variable as the kernel shows it: 4 bytes of attributes,
// then the value, here a UTF-16LE string ending in NUL.
func efiVar(s string) string {
	b := []byte{7, 0, 0, 0}
	for _, c := range []byte(s + "\x00") {
		b = append(b, c, 0)
	}
	return string(b)
}

const efiVars = "sys/firmware/efi/efivars/"

// sdEntry is a systemd-boot entry as NixOS writes it.
func sdEntry(system string) string {
	return "title NixOS\nversion Generation 12 NixOS 26.11, Linux Kernel 6.12\nlinux /EFI/nixos/k-linux-6.12-bzImage.efi\n" +
		"initrd /EFI/nixos/k-initrd-linux-6.12-initrd.efi\noptions init=/nix/store/" + system + "/init loglevel=4\nmachine-id 0123\n"
}

// grubCfg is the start of a grub.cfg as NixOS writes it, with default as its default entry.
func grubCfg(def, first, other string) string {
	return "# Automatically generated.  DO NOT EDIT THIS FILE!\nset timeout=5\nif [ -s $prefix/grubenv ]; then\n  load_env\nfi\n" +
		"if [ \"${next_entry}\" ]; then\n  set default=\"${next_entry}\"\n  set next_entry=\n  save_env next_entry\n  set timeout=1\nelse\n  set default=" + def + "\nfi\n" +
		"menuentry \"NixOS - Default\" --class nixos --unrestricted {\nsearch --set=drive1 --fs-uuid 0123\n  linux ($drive1)/nix/store/k-linux-6.12/bzImage init=/nix/store/" + first + "/init loglevel=4\n}\n" +
		"submenu \"NixOS - All configurations\" --class submenu {\nmenuentry \"NixOS - Configuration 3\" --class nixos {\n  linux ($drive1)/nix/store/k-linux-6.6/bzImage init=/nix/store/" + other + "/init\n}\n}\n"
}

// What a machine boots next is what its boot loader starts by default, read
// from the boot loader: systemd-boot (an entry set with bootctl set-oneshot or
// set-default, else loader.conf's), GRUB's first entry when that is its
// default, extlinux's DEFAULT label, or a container's /sbin/init. Nothing
// when it cannot tell. Each report also says which system comin last switched
// to: its profile, system-profiles/comin.
func TestReportReadsTheBootDefault(t *testing.T) {
	srv, got, _ := fakeManager(t)
	cominSys := strings.Repeat("b", 32) + "-nixos-system-ares-26.11"
	older := strings.Repeat("a", 32) + "-nixos-system-ares-26.05"
	sdboot := func(esp string) map[string]string {
		return map[string]string{esp + "/loader/loader.conf": "timeout 5\ndefault nixos-comin-generation-12.conf\nconsole-mode keep\n",
			esp + "/loader/entries/nixos-comin-generation-12.conf": sdEntry(cominSys), esp + "/loader/entries/nixos-generation-3.conf": sdEntry(older)}
	}
	with := func(m map[string]string, kv ...string) map[string]string {
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	extlinux := "# Generated file, all changes will be lost on nixos-rebuild!\nDEFAULT nixos-default\nTIMEOUT 50\n\n" +
		"LABEL nixos-3\n  MENU LABEL NixOS - Configuration 3\n  APPEND init=/nix/store/" + older + "/init\n\n" +
		"LABEL nixos-default\n  MENU LABEL NixOS - Default\n  LINUX ../nixos/k-Image\n  APPEND init=/nix/store/" + cominSys + "/init loglevel=4\n"
	for _, c := range []struct {
		name  string
		files map[string]string
		lxc   string // /sbin/init's target
		want  string
	}{
		{"systemd-boot", sdboot("boot"), "", cominSys},
		{"ESP on /efi", sdboot("efi"), "", cominSys},
		{"bootctl set-default", with(sdboot("boot"), efiVars+"LoaderEntryDefault-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f", efiVar("nixos-generation-3.conf")), "", older},
		{"bootctl set-oneshot", with(sdboot("boot"), efiVars+"LoaderEntryOneShot-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f", efiVar("nixos-generation-3.conf"),
			efiVars+"LoaderEntryDefault-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f", efiVar("nixos-comin-generation-12.conf")), "", older},
		{"an entry that is gone", with(sdboot("boot"), "boot/loader/loader.conf", "default nixos-generation-9.conf\n"), "", ""},
		{"systemd-boot without a default, an old grub.cfg", with(sdboot("boot"), "boot/loader/loader.conf", "timeout 5\n", "boot/grub/grub.cfg", grubCfg("0", older, older)), "", ""},
		{"GRUB", map[string]string{"boot/grub/grub.cfg": grubCfg("0", cominSys, older)}, "", cominSys},
		{"GRUB, quoted", map[string]string{"boot/grub/grub.cfg": grubCfg(`"0"`, cominSys, older)}, "", cominSys},
		{"GRUB, a saved entry", map[string]string{"boot/grub/grub.cfg": grubCfg(`"${saved_entry}"`, cominSys, older)}, "", ""},
		{"grub-reboot", map[string]string{"boot/grub/grub.cfg": grubCfg("0", cominSys, older), "boot/grub/grubenv": "# GRUB Environment Block\nnext_entry=1\n####\n"}, "", ""},
		{"extlinux", map[string]string{"boot/extlinux/extlinux.conf": extlinux}, "", cominSys},
		{"a container", nil, "/nix/store/" + cominSys + "/init", cominSys},
		{"no boot loader", nil, "", ""},
		{"not a store path", map[string]string{"boot/loader/loader.conf": "default x.conf\n", "boot/loader/entries/x.conf": "options init=/nix/store/short/init\n"}, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			tokenFile := filepath.Join(dir, "token")
			os.WriteFile(tokenFile, []byte("nxh_secret"), 0o600)
			root := filepath.Join(dir, "root")
			fakeSystem(t, root, cominSys, cominSys)
			// The system profile was set last: the boot loader's default decides all the same.
			profileLink(t, root, "system-profiles/comin", cominSys)
			profileLink(t, root, "system", older)
			for p, content := range c.files {
				put(t, root, p, content)
			}
			if c.lxc != "" {
				os.MkdirAll(filepath.Join(root, "sbin"), 0o755)
				os.Symlink(c.lxc, filepath.Join(root, "sbin", "init"))
			}
			script := reporter(t, srv.URL, tokenFile, filepath.Join(dir, "state"), root)
			if out, err := exec.Command(script, "heartbeat").CombinedOutput(); err != nil {
				t.Fatalf("heartbeat: %v %s", err, out)
			}
			s := <-got
			want := ""
			if c.want != "" {
				want = "/nix/store/" + c.want
			}
			if s.body["profile"] != want || s.body["switched"] != "/nix/store/"+cominSys {
				t.Errorf("profile %q, switched %q; want %q", s.body["profile"], s.body["switched"], want)
			}
		})
	}
}

// Reports that cannot be delivered wait, in order, and every later run sends
// them first: the next heartbeat, or the next comin report. A heartbeat sent
// while one still waits says nothing about the system, and a report the
// manager refuses is dropped.
func TestUndeliveredReportsWaitInOrder(t *testing.T) {
	srv, got, code := fakeManager(t)
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	os.WriteFile(tokenFile, []byte("nxh_secret"), 0o600)
	state, root := filepath.Join(dir, "state"), filepath.Join(dir, "root")
	sys := strings.Repeat("a", 32) + "-nixos-system-pi-26.05"
	fakeSystem(t, root, sys, sys)
	script := reporter(t, srv.URL, tokenFile, state, root)
	pending := filepath.Join(state, "pending.jsonl")
	run := func(env ...string) string {
		t.Helper()
		cmd := exec.Command(script)
		if len(env) == 1 && env[0] == "heartbeat" { // what the timer runs
			cmd, env = exec.Command(script, "heartbeat"), nil
		}
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v exited with %v: %s", env, err, out)
		}
		return string(out)
	}
	report := func(c byte, phase, status string) string {
		return run("COMIN_PHASE="+phase, "COMIN_STATUS="+status, "COMIN_GIT_SHA="+strings.Repeat(string(c), 40))
	}
	// received says what the manager got, in order: a commit's first letter, or "beat"
	// for a heartbeat, "beat-" for one without a system.
	received := func(n int) string {
		t.Helper()
		var out []string
		for range n {
			s := <-got
			switch c, _ := s.body["commit"].(string); {
			case s.body["phase"] == "heartbeat" && s.body["current"] == "":
				out = append(out, "beat-")
			case s.body["phase"] == "heartbeat":
				out = append(out, "beat")
			default:
				out = append(out, c[:1])
			}
		}
		select {
		case s := <-got:
			t.Fatalf("one more report: %+v", s.body)
		default:
		}
		return strings.Join(out, " ")
	}
	waiting := func() string {
		b, err := os.ReadFile(pending)
		if os.IsNotExist(err) {
			return ""
		}
		var out []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var r map[string]any
			if err := json.Unmarshal([]byte(l), &r); err != nil {
				t.Fatalf("pending line %q: %v", l, err)
			}
			out = append(out, r["commit"].(string)[:1])
		}
		return strings.Join(out, " ")
	}

	// Not delivered, and not a status curl retries by itself (5xx would be sent twice).
	code.Store(http.StatusNotFound)
	if out := report('a', "deploy", "done"); !strings.Contains(out, "the next heartbeat sends it") {
		t.Errorf("output: %q", out)
	}
	if fi, err := os.Stat(pending); err != nil || fi.Mode().Perm() != 0o600 || received(1) != "a" || waiting() != "a" {
		t.Fatalf("pending report: %v %v %q", fi, err, waiting())
	}
	if fi, err := os.Stat(state); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("state folder: %v %v", fi, err)
	}
	// The manager is still down when comin's next build fails: both wait, in order.
	report('b', "build", "failed")
	if r, w := received(1), waiting(); r != "a" || w != "a b" {
		t.Fatalf("after the failed build: received %q, waiting %q", r, w)
	}
	// While reports wait, a heartbeat tells that the machine is up, not what it runs.
	run("heartbeat")
	if r, w := received(2), waiting(); r != "a beat-" || w != "a b" {
		t.Fatalf("heartbeat while waiting: received %q, waiting %q", r, w)
	}
	code.Store(http.StatusNoContent)
	run("heartbeat")
	if r, w := received(3), waiting(); r != "a b beat" || w != "" {
		t.Fatalf("heartbeat once the manager is back: received %q, waiting %q", r, w)
	}

	// A comin report sends the waiting ones first, so a build report never
	// overtakes the deployment that tells what runs.
	code.Store(http.StatusUnauthorized)
	report('c', "deploy", "done")
	received(1)
	code.Store(http.StatusNoContent)
	report('d', "build", "failed")
	if r, w := received(2), waiting(); r != "c d" || w != "" {
		t.Fatalf("a later report: received %q, waiting %q", r, w)
	}

	// Refused: sending it again cannot help, so it is dropped.
	code.Store(http.StatusNotFound)
	report('e', "deploy", "done")
	received(1)
	code.Store(http.StatusBadRequest)
	run("heartbeat")
	if r, w := received(2), waiting(); r != "e beat" || w != "" {
		t.Fatalf("a refused report: received %q, waiting %q", r, w)
	}

	// At most the newest 20 wait.
	code.Store(http.StatusNotFound)
	for i := range 25 {
		run("COMIN_STATUS=done", fmt.Sprintf("COMIN_GIT_SHA=%040x", i))
		received(1)
	}
	b, _ := os.ReadFile(pending)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 20 || !strings.Contains(lines[0], fmt.Sprintf("%040x", 5)) || !strings.Contains(lines[19], fmt.Sprintf("%040x", 24)) {
		t.Fatalf("%d waiting, first %.80s", len(lines), lines[0])
	}
}

func TestReportDeploymentScriptPassesShellcheck(t *testing.T) {
	if _, err := exec.LookPath("shellcheck"); err != nil {
		t.Skip("needs shellcheck")
	}
	if out, err := exec.Command("shellcheck", reporter(t, "http://manager", "/run/token", "/var/lib/nixos-manager-report", "")).CombinedOutput(); err != nil {
		t.Fatalf("shellcheck: %v\n%s", err, out)
	}
}

// stubs puts commands that print what is given on PATH: journalctl prints
// comin's log, comin "status --json" its state. It returns the PATH to set.
func stubs(t *testing.T, cmds map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, out := range cmds {
		f := filepath.Join(dir, name+".out")
		if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\ncat '"+f+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return "PATH=" + dir + ":" + os.Getenv("PATH")
}

// cominLog is comin's journal as journalctl --output=cat prints it: logrus
// text, Nix's output as msg="logs: …" quoted Go-style. An older evaluation of
// another commit failed first; then generation 5f1c of commit aaaa… fails to
// build a package, which Nix follows with an error for each derivation that
// depended on it; then generation 77d0 fails to switch, printing no error line.
const cominLog = `time="2026-12-02T09:58:00Z" level=info msg="manager: a generation is evaluating for commit cccccccccccccccccccccccccccccccccccccccc"
time="2026-12-02T09:58:01Z" level=info msg="logs: error: an older failure"
time="2026-12-02T10:00:00Z" level=info msg="manager: a generation is evaluating for commit aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
time="2026-12-02T10:00:30Z" level=info msg="manager: the build of the generation 5f1c is submitted"
time="2026-12-02T10:01:00Z" level=info msg="builder: build of generation 5f1c is starting"
time="2026-12-02T10:01:00Z" level=info msg="nix: running 'nix build /nix/store/x-hello.drv^* -L --no-link'"
time="2026-12-02T10:02:00Z" level=info msg="logs: hello> make: \"hello.c\" not found"
time="2026-12-02T10:02:00Z" level=info msg="logs: hello> \tin src/"
time="2026-12-02T10:02:01Z" level=info msg="logs: error: builder for '/nix/store/x-hello.drv' failed with exit code 2;"
time="2026-12-02T10:02:01Z" level=info msg="logs:        For full logs, run 'nix log /nix/store/x-hello.drv'."
time="2026-12-02T10:02:01Z" level=info msg="logs: error: 1 dependencies of derivation '/nix/store/y-system-path.drv' failed to build"
time="2026-12-02T10:02:01Z" level=info msg="logs: error: 1 dependencies of derivation '/nix/store/z-nixos-system-pi-26.05.drv' failed to build"
time="2026-12-02T10:02:02Z" level=info msg="builder: build failed for generation 5f1c, scheduling retry in 30.000000s"
time="2026-12-02T10:10:00Z" level=info msg="deployer: deploying generation 77d0 with the submitted operation switch"
time="2026-12-02T10:10:01Z" level=info msg="logs: activating the configuration..."
time="2026-12-02T10:10:02Z" level=info msg="logs: warning: the following units failed: foo.service"
`

// A failure carries what Nix printed for that command, the last 40 lines
// after the line where comin began it, then comin's own message: never an
// older command's output, so nothing when that line is not in the log. A
// success carries no log.
func TestReportCarriesCominsLog(t *testing.T) {
	srv, got, _ := fakeManager(t)
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	os.WriteFile(tokenFile, []byte("nxh_secret"), 0o600)
	script := reporter(t, srv.URL, tokenFile, filepath.Join(dir, "state"), filepath.Join(dir, "root"))
	sha := strings.Repeat("a", 40)
	run := func(log string, env ...string) string {
		t.Helper()
		cmd := exec.Command(script)
		cmd.Env = append(append(os.Environ(), stubs(t, map[string]string{"journalctl": log})), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v %s", env, err, out)
		}
		e, _ := (<-got).body["error"].(string)
		return e
	}
	build := []string{"COMIN_PHASE=build", "COMIN_STATUS=failed", "COMIN_GIT_SHA=" + sha, "COMIN_GENERATION=5f1c", "COMIN_ERROR_MSG=command 'nix build' fails with exit status 1"}
	want := "hello> make: \"hello.c\" not found\nhello> \tin src/\n" +
		"error: builder for '/nix/store/x-hello.drv' failed with exit code 2;\n       For full logs, run 'nix log /nix/store/x-hello.drv'.\n" +
		"error: 1 dependencies of derivation '/nix/store/y-system-path.drv' failed to build\n" +
		"error: 1 dependencies of derivation '/nix/store/z-nixos-system-pi-26.05.drv' failed to build\n\ncommand 'nix build' fails with exit status 1"
	if e := run(cominLog[:strings.Index(cominLog, "time=\"2026-12-02T10:02:02Z\"")], build...); e != want {
		t.Fatalf("build failure:\n%s\nwant:\n%s", e, want)
	}

	if e := run(cominLog, "COMIN_STATUS=failed", "COMIN_GIT_SHA="+sha, "COMIN_GENERATION=77d0", "COMIN_ERROR_MSG=switch failed"); e != "activating the configuration...\nwarning: the following units failed: foo.service\n\nswitch failed" {
		t.Fatalf("switch failure: %q", e)
	}

	// Only the last 40 lines; nothing without the line where comin began the command.
	var long strings.Builder
	long.WriteString(cominLog[:strings.Index(cominLog, "time=\"2026-12-02T10:01:00Z\" level=info msg=\"nix:")])
	for i := range 50 {
		fmt.Fprintf(&long, "time=\"x\" level=info msg=\"logs: hello> line %d\"\n", i)
	}
	if e := run(long.String(), build...); !strings.HasPrefix(e, "hello> line 10\n") || strings.Contains(e, "line 9\n") {
		t.Fatalf("long build output: %q", e)
	}
	if e := run(cominLog, "COMIN_PHASE=build", "COMIN_STATUS=failed", "COMIN_GIT_SHA="+strings.Repeat("d", 40), "COMIN_GENERATION=9e9e", "COMIN_ERROR_MSG=boom"); e != "boom" {
		t.Fatalf("no line naming the generation: %q", e)
	}

	if e := run(cominLog, "COMIN_PHASE=build", "COMIN_STATUS=built", "COMIN_GIT_SHA="+sha, "COMIN_GENERATION=5f1c"); e != "" {
		t.Fatalf("a build that worked carries %q", e)
	}
}

// The error that matters is often far from the end: Nix lists everything that
// needed the package that failed, and a switch prints the status of each unit.
func TestReportKeepsTheFirstErrorAndTheFailedUnits(t *testing.T) {
	srv, got, _ := fakeManager(t)
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	os.WriteFile(tokenFile, []byte("nxh_secret"), 0o600)
	script := reporter(t, srv.URL, tokenFile, filepath.Join(dir, "state"), filepath.Join(dir, "root"))
	report := func(phase, begins, units string, lines ...string) string {
		t.Helper()
		log := own(begins)
		for _, l := range lines {
			log += own("logs: " + l)
		}
		cmd := exec.Command(script)
		cmd.Env = append(os.Environ(), stubs(t, map[string]string{"journalctl": log, "failed-units": units}), "COMIN_PHASE="+phase, "COMIN_STATUS=failed",
			"COMIN_GIT_SHA="+commitA, "COMIN_GENERATION=5f1c", "COMIN_ERROR_MSG=exit status 4")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		e, _ := (<-got).body["error"].(string)
		if len(e) > 8192 { // the manager refuses the report
			t.Fatalf("an error of %d bytes", len(e))
		}
		return e
	}
	many := func(n int, line string) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprintf(line, i))
		}
		return out
	}

	e := report("build", "builder: build of generation 5f1c is starting", "", slices.Concat(many(30, "other> compiling %d"),
		[]string{"wivrn> CMake Error: no OpenXR", `\x1b[31;1merror:\x1b[0m builder for '/nix/store/x-wivrn.drv' failed with exit code 1;`},
		many(80, "error: 1 dependencies of derivation '/nix/store/y-%d.drv' failed to build"))...)
	if !strings.Contains(e, "wivrn> CMake Error: no OpenXR\nerror: builder for '/nix/store/x-wivrn.drv' failed") || strings.Contains(e, "compiling 5\n") ||
		!strings.Contains(e, "\n[…]\n") || !strings.HasSuffix(e, "y-79.drv' failed to build\n\nexit status 4") {
		t.Errorf("a build error with 80 more after it:\n%s", e)
	}

	// Go quotes what comin logs its own way.
	if e := report("build", "builder: build of generation 5f1c is starting", "", `\a\x1b[1mred\x1b[0m \\x1b \"q\" \U000e0001é\tb`); e != "red \\x1b \"q\" é\tb\n\nexit status 4" {
		t.Errorf("a quoted line: %q", e)
	}

	e = report("deploy", "deployer: deploying generation 5f1c with the submitted operation switch", "",
		append([]string{"starting the following units: a.service", "warning: the following units failed: wivrn.service, sshd.service"}, many(100, "Dec 17 pi wivrn[%d]: status")...)...)
	if !strings.Contains(e, "the following units failed: wivrn.service, sshd.service\n") {
		t.Errorf("a switch with failed units:\n%s", e)
	}

	// comin runs the report as soon as the switch ends: its last lines may not be in the journal yet.
	e = report("deploy", "deployer: deploying generation 5f1c with the submitted operation switch", "wivrn.service loaded failed failed WiVRn\nsshd.service loaded failed failed SSH\n", "activating the configuration...")
	if e != "activating the configuration...\n\nfailed units on this machine: wivrn.service, sshd.service\n\nexit status 4" {
		t.Errorf("failed units that the log does not name: %q", e)
	}
	if e := report("build", "builder: build of generation 5f1c is starting", "wivrn.service loaded failed failed WiVRn\n", "error: x"); strings.Contains(e, "wivrn") {
		t.Errorf("a build does not start units: %q", e)
	}

	// Never more than the manager takes.
	report("deploy", "deployer: deploying generation 5f1c with the submitted operation switch", strings.Repeat("some-long-unit-name.service loaded failed failed x\n", 200),
		slices.Concat(many(20, "a"+strings.Repeat("é", 2000)+"%d"), []string{"error: x"}, many(90, strings.Repeat("ñ", 2000)+"%d"))...)
}

// comin runs nothing after an evaluation: "eval" asks comin status and
// reports a failed evaluation once.
func TestReportEvaluationFailures(t *testing.T) {
	srv, got, _ := fakeManager(t)
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	os.WriteFile(tokenFile, []byte("nxh_secret"), 0o600)
	script := reporter(t, srv.URL, tokenFile, filepath.Join(dir, "state"), filepath.Join(dir, "root"))
	sha := strings.Repeat("b", 40)
	status := func(uuid, eval string) string {
		return `{"builder":{"is_evaluating":false,"generation":{"uuid":"` + uuid + `","source":{"git":{"selected_commit_id":"` + sha +
			`","selected_remote_name":"origin","selected_branch_name":"main"}},"eval_status":"` + eval +
			`","eval_err":"command 'nix derivation show' fails with exit status 1","build_status":"initialized"}}}`
	}
	// The evaluation is named by its commit only; another commit's output comes first.
	evalLog := `time="x" level=info msg="manager: a generation is evaluating for commit cccccccccccccccccccccccccccccccccccccccc"
time="x" level=info msg="logs: error: an older evaluation"
time="x" level=info msg="manager: a generation is evaluating for commit ` + sha + `"
time="x" level=info msg="nix: running 'nix derivation show'"
time="x" level=info msg="logs: error:"
time="x" level=info msg="logs:        … while evaluating the attribute 'config'"
time="x" level=info msg="logs:        error: undefined variable 'foo'"
time="x" level=info msg="logs:        at /nix/store/x-source/hosts/pi/default.nix:5:3:"
`
	run := func(cmds map[string]string) {
		t.Helper()
		cmd := exec.Command(script, "eval")
		cmd.Env = append(os.Environ(), stubs(t, cmds))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("eval: %v %s", err, out)
		}
	}
	none := func(what string) {
		t.Helper()
		select {
		case s := <-got:
			t.Fatalf("%s: reported %+v", what, s.body)
		default:
		}
	}

	run(map[string]string{"comin": status("3f1c-a", "evaluating"), "journalctl": evalLog})
	none("an evaluation under way")
	run(map[string]string{"comin": status("3f1c-a", "failed"), "journalctl": evalLog})
	s := <-got
	want := map[string]any{"host": "pi", "commit": sha, "phase": "eval", "status": "failed", "ref": "origin/main", "generation": "3f1c-a",
		"error": "error:\n       … while evaluating the attribute 'config'\n       error: undefined variable 'foo'\n       at /nix/store/x-source/hosts/pi/default.nix:5:3:\n\ncommand 'nix derivation show' fails with exit status 1"}
	for k, v := range want {
		if s.body[k] != v {
			t.Errorf("%s = %#v, want %#v", k, s.body[k], v)
		}
	}
	run(map[string]string{"comin": status("3f1c-a", "failed"), "journalctl": evalLog})
	none("the same evaluation again")
	run(map[string]string{"comin": status("77d0-b", "failed")})
	if s := <-got; s.body["generation"] != "77d0-b" || s.body["error"] != "command 'nix derivation show' fails with exit status 1" {
		t.Fatalf("the next failed evaluation: %+v", s.body)
	}
	run(map[string]string{"comin": "unknown flag: --json"}) // a comin without status --json
	none("an older comin")
}

// The module turns reporting on with a URL and hooks both of comin's commands.
func TestReportModuleWiresComin(t *testing.T) {
	if os.Getenv("NIXMGR_NIX_TESTS") == "" {
		t.Skip("needs real Nix and network access: set NIXMGR_NIX_TESTS=1")
	}
	nix := []string{"--extra-experimental-features", "nix-command flakes"}
	out, err := exec.Command("nix", append(nix, "eval", "--impure", "--json", "--file", "testdata/report-module.nix", "--apply", "x: removeAttrs x [\"script\"]")...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			t.Fatalf("nix eval: %v\n%s", err, ee.Stderr)
		}
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["deploy"] != true || got["off"] != true || (got["build"] != true && got["build"] != "absent") || got["heartbeat"] != true ||
		got["evalCheck"] != true || got["progress"] != true || got["version"] != float64(3) || fmt.Sprint(got["tools"]) != "[true true]" || fmt.Sprint(got["silentAfter"]) != "[true true]" {
		t.Fatalf("wiring: %v", got)
	}
	if out, err := exec.Command("nix", append(nix, "build", "--impure", "--no-link", "--file", "testdata/report-module.nix", "script")...).CombinedOutput(); err != nil {
		t.Fatalf("building the script: %v\n%s", err, out)
	}
}

// The binary cache module adds the fleet's cache next to cache.nixos.org,
// refuses a cache without its key, and writes a nix.conf Nix accepts.
func TestBinaryCacheModule(t *testing.T) {
	if os.Getenv("NIXMGR_NIX_TESTS") == "" {
		t.Skip("needs real Nix and network access: set NIXMGR_NIX_TESTS=1")
	}
	nix := []string{"--extra-experimental-features", "nix-command flakes"}
	out, err := exec.Command("nix", append(nix, "eval", "--impure", "--json", "--file", "testdata/binary-cache-module.nix", "--apply", "x: removeAttrs x [\"conf\"]")...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			t.Fatalf("nix eval: %v\n%s", err, ee.Stderr)
		}
		t.Fatal(err)
	}
	var got map[string]bool
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"substituters", "key", "timeout", "off", "noKey"} {
		if !got[k] {
			t.Errorf("%s: %v", k, got)
		}
	}
	if out, err := exec.Command("nix", append(nix, "build", "--impure", "--no-link", "--file", "testdata/binary-cache-module.nix", "conf")...).CombinedOutput(); err != nil {
		t.Fatalf("building nix.conf: %v\n%s", err, out)
	}
}
