package templates

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	commitA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	commitB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// own is a line comin logs itself.
func own(msg string) string { return `time="2026-12-02T10:00:00Z" level=info msg="` + msg + `"` + "\n" }

// nixSays is a line of Nix's output in comin's journal: wrapped since 0.15, as it came before.
func nixSays(wrapped bool, line string) string {
	if wrapped {
		return own("logs: " + line)
	}
	return line + "\n"
}

func storePath(name string) string { return "/nix/store/" + strings.Repeat("a", 32) + "-" + name }

// follower runs "report-deployment progress" with a journalctl that prints
// what the test sends it and stays open like --follow, and a comin whose
// status says whether it works. exited gets the script's exit.
type follower struct {
	say    func(lines ...string)
	works  func(bool)
	end    func()
	exited chan error
}

func follow(t *testing.T, script string) follower {
	t.Helper()
	dir := t.TempDir()
	journal, state := filepath.Join(dir, "journal"), filepath.Join(dir, "state")
	if out, err := exec.Command("mkfifo", journal).CombinedOutput(); err != nil {
		t.Fatalf("mkfifo: %v %s", err, out)
	}
	for name, body := range map[string]string{
		"journalctl": `[ "$*" = "--unit=comin.service --since=-6h --no-tail --follow --output=cat" ] || echo "journalctl $*" >&2; exec cat '` + journal + `'`,
		"comin":      `[ "$*" = "status --json" ] && cat '` + state + `'`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The script repeats what it knows every 20 seconds; not that slowly here.
	b, _ := os.ReadFile(script)
	if !strings.Contains(string(b), "\nprogress_beat=20 ") {
		t.Fatal("the script sets no progress_beat=20")
	}
	os.WriteFile(script, []byte(strings.Replace(string(b), "\nprogress_beat=20 ", "\nprogress_beat=1 ", 1)), 0o755)

	cmd := exec.Command(script, "progress")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w, err := os.OpenFile(journal, os.O_WRONLY, 0) // waits for journalctl
	if err != nil {
		t.Fatal(err)
	}
	f := follower{exited: make(chan error, 1), end: func() { w.Close() }}
	f.say = func(lines ...string) {
		t.Helper()
		if _, err := w.WriteString(strings.Join(lines, "")); err != nil {
			t.Fatal(err)
		}
	}
	f.works = func(b bool) {
		os.WriteFile(state, fmt.Appendf(nil, `{"builder":{"is_evaluating":false,"is_building":%v},"deployer":{"is_deploying":null}}`, b), 0o644)
	}
	f.works(true)
	go func() { f.exited <- cmd.Wait() }()
	t.Cleanup(func() { w.Close(); cmd.Process.Kill() })
	return f
}

// next is the next progress report, as "commit's letter step built/toBuild fetched/toFetch item".
func next(t *testing.T, got chan seen) string {
	t.Helper()
	select {
	case s := <-got:
		p, _ := s.body["progress"].(map[string]any)
		if s.body["phase"] != "progress" || s.body["host"] != "pi" || p == nil || len(s.body) != 6 || s.auth != "Bearer nxh_secret" {
			t.Fatalf("not a progress report: %+v", s)
		}
		return fmt.Sprintf("%.1s %s %v/%v %v/%v %v", s.body["commit"], s.body["status"], p["built"], p["toBuild"], p["fetched"], p["toFetch"], p["item"])
	case <-time.After(15 * time.Second):
		t.Fatal("no progress report")
		return ""
	}
}

func quiet(t *testing.T, got chan seen, d time.Duration) {
	t.Helper()
	select {
	case s := <-got:
		t.Fatalf("one more report: %+v", s.body)
	case <-time.After(d):
	}
}

func progressScript(t *testing.T) (string, chan seen, func(int)) {
	t.Helper()
	srv, got, code := fakeManager(t)
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte("nxh_secret\n"), 0o600)
	return reporter(t, srv.URL, tokenFile, filepath.Join(t.TempDir(), "state"), ""), got, func(c int) { code.Store(int32(c)) }
}

// repeats skips the reports that say again what was said.
func repeats(t *testing.T, got chan seen, said string) string {
	t.Helper()
	for range 10 {
		if s := next(t, got); s != said {
			return s
		}
	}
	t.Fatalf("nothing but %q", said)
	return ""
}

func TestProgressFollowsADeployment(t *testing.T) {
	for _, wrapped := range []bool{true, false} {
		t.Run(fmt.Sprintf("wrapped=%v", wrapped), func(t *testing.T) {
			t.Parallel()
			script, got, _ := progressScript(t)
			f := follow(t, script)
			n := func(line string) string { return nixSays(wrapped, line) }
			// What the journal already holds: a whole deployment, and one under way. Only where it is now is told.
			f.say(own("manager: a generation is evaluating for commit "+commitA), own("builder: build of generation 5f1c is starting"),
				n("this derivation will be built:"), n("  "+storePath("old.drv")), n("building '"+storePath("old.drv")+"'..."),
				own("manager: a generation is available for deployment with commit "+commitA), own("deployer: deploying generation 5f1c with the submitted operation switch"),
				own("nix: deployment ended"),
				own("manager: a generation is evaluating for commit "+commitB))
			if s := next(t, got); s != "b eval 0/0 0/0 " {
				t.Fatalf("after the replay: %q", s)
			}
			f.say(own("builder: build of generation 77d0 is starting"),
				n("these 3 derivations will be built:"), n("  "+storePath("psysonic-1.2.drv")),
				n("these 12 paths will be fetched (1.50 MiB download, 6.00 MiB unpacked):"), n("  "+storePath("hello-2.12")),
				n("copying path '"+storePath("hello-2.12")+"' from 'https://cache.nixos.org'..."),
				n("copying path '"+storePath("zlib-1.3")+"' from 'https://cache.nixos.org'..."),
				n("building '"+storePath("psysonic-1.2.drv")+"'..."),
				n("psysonic> building 'src/main.rs'"), n("psysonic> these 9 derivations will be built: \\\"no\\\""))
			if s := repeats(t, got, "b eval 0/0 0/0 "); s != "b build 1/3 2/12 psysonic-1.2" {
				t.Fatalf("while it builds: %q", s)
			}
			if s := next(t, got); s != "b build 1/3 2/12 psysonic-1.2" { // no new line, and comin still builds
				t.Fatalf("the same again: %q", s)
			}
			f.say(own("manager: a generation is available for deployment with commit "+commitB), own("deployer: deploying generation 77d0 with the submitted operation switch"))
			if s := repeats(t, got, "b build 1/3 2/12 psysonic-1.2"); s != "b deploy 1/3 2/12 psysonic-1.2" {
				t.Fatalf("while it switches: %q", s)
			}
			f.say(own("nix: deployment ended"), own("deployer: deploying generation 77d0, post deployment command [/x] failed exit status 1"))
			time.Sleep(500 * time.Millisecond) // one may be on its way
			for len(got) > 0 {
				<-got
			}
			quiet(t, got, 3*time.Second)
		})
	}
}

// A build that fails logs nothing that says so: comin's status does.
func TestProgressStopsWhenCominDoes(t *testing.T) {
	t.Parallel()
	script, got, _ := progressScript(t)
	f := follow(t, script)
	f.works(false) // the build in the journal failed before a reboot
	f.say(own("manager: a generation is evaluating for commit "+commitA), own("builder: build of generation 5f1c is starting"), own("logs: these 3 derivations will be built:"))
	quiet(t, got, 4*time.Second)
	f.say(own("builder: build of generation 5f1c is starting")) // comin tries again
	if s := next(t, got); s != "a build 0/0 0/0 " {
		t.Fatal(s)
	}
	quiet(t, got, 4*time.Second) // and that failed too
}

// A newer commit's evaluation goes on while the one before it still switches.
func TestProgressOfANewerCommitDuringASwitch(t *testing.T) {
	t.Parallel()
	script, got, _ := progressScript(t)
	f := follow(t, script)
	f.say(own("manager: a generation is available for deployment with commit "+commitA), own("deployer: deploying generation 5f1c with the submitted operation switch"))
	if s := next(t, got); s != "a deploy 0/0 0/0 " {
		t.Fatal(s)
	}
	f.say(own("manager: a generation is evaluating for commit "+commitB), own("nix: deployment ended"))
	if s := repeats(t, got, "a deploy 0/0 0/0 "); s != "b eval 0/0 0/0 " {
		t.Fatal(s)
	}
	f.say(own("manager: a generation is available for deployment with commit "+commitB),
		own("deployer: skipping deployment of generation 77d0: out path /nix/store/x with operation switch has already been deployed"))
	time.Sleep(1500 * time.Millisecond)
	for len(got) > 0 {
		<-got
	}
	quiet(t, got, 3*time.Second)
}

// systemd starts it again: with the token of now, and a new journalctl.
func TestProgressExitsToStartAgain(t *testing.T) {
	t.Parallel()
	script, got, code := progressScript(t)
	f := follow(t, script)
	code(http.StatusUnauthorized)
	f.say(own("manager: a generation is evaluating for commit " + commitA))
	next(t, got)
	for name, f := range map[string]follower{"refused token": f, "journalctl ended": func() follower {
		s, _, _ := progressScript(t)
		f := follow(t, s)
		f.end()
		return f
	}()} {
		select {
		case err := <-f.exited:
			if err == nil {
				t.Errorf("%s: exited with 0", name)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: still runs", name)
		}
	}
}
