package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// github answers the compare API with code and body, and counts the requests.
func github(t *testing.T, code int, body string) (url string, asked *[]string) {
	t.Helper()
	asked = &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.URL.Path)
		w.WriteHeader(code)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/compare/", asked
}

func TestSelfUpdateTellsHowFarBehind(t *testing.T) {
	ctx := context.Background()
	url, asked := github(t, 200, `{"status":"ahead","ahead_by":3,"html_url":"https://github.com/o/r/compare/5345632...main","commits":[]}`)
	u := &SelfUpdate{Version: "5345632", API: url}
	for range 2 { // the second answer comes from memory
		if st := u.Status(ctx, false); st.Behind != 3 || st.Error != "" || st.URL != "https://github.com/o/r/compare/5345632...main" || st.Version != "5345632" || st.Installs || st.Run != nil {
			t.Fatalf("%+v", st)
		}
	}
	if len(*asked) != 1 || (*asked)[0] != "/compare/5345632...main" {
		t.Fatalf("asked %q", *asked)
	}
	if u.Status(ctx, true); len(*asked) != 2 {
		t.Fatalf("Check now asked %d times", len(*asked))
	}

	// A server ahead of main (a build of a branch) is not behind.
	url, _ = github(t, 200, `{"status":"behind","ahead_by":0,"behind_by":2}`)
	if st := (&SelfUpdate{Version: "5345632", API: url}).Status(ctx, false); st.Behind != 0 || st.Error != "" {
		t.Fatalf("ahead of main: %+v", st)
	}
}

// Not knowing is said, never taken for being up to date.
func TestSelfUpdateSaysWhenItCannotTell(t *testing.T) {
	ctx := context.Background()
	url, asked := github(t, 404, `{"message":"Not Found"}`)
	for _, version := range []string{"dev", "5345632-dirty", "../../x"} {
		if st := (&SelfUpdate{Version: version, API: url}).Status(ctx, false); !strings.Contains(st.Error, version) || len(*asked) != 0 {
			t.Fatalf("%s: %+v, asked %q", version, st, *asked)
		}
	}
	u := &SelfUpdate{Version: "5345632", API: url}
	if st := u.Status(ctx, false); !strings.Contains(st.Error, "does not know") {
		t.Fatalf("%+v", st)
	}
	url, _ = github(t, 403, `{"message":"API rate limit exceeded"}`)
	u.API = url
	if st := u.Status(ctx, true); !strings.Contains(st.Error, "403") {
		t.Fatalf("%+v", st)
	}
	// The tab that asked is gone: the answer is still worth having for the next one.
	url, _ = github(t, 200, `{"ahead_by":1}`)
	u.API = url
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if st := u.Status(gone, true); st.Behind != 1 || st.Error != "" {
		t.Fatalf("%+v", st)
	}
}

func TestSelfUpdateAsksTheHost(t *testing.T) {
	ctx := context.Background()
	url, _ := github(t, 200, `{"ahead_by":1}`)
	js := newJobs(nil)
	js.DiskPaths, js.MinFree = nil, 0
	data := t.TempDir()
	u := &SelfUpdate{Version: "5345632", API: url, Request: filepath.Join(data, "update-request"), Jobs: js}
	if err := u.Start(ctx); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a host that installs nothing: %v", err)
	}
	u.Dir = t.TempDir()
	write := func(name, text string, at time.Time) {
		t.Helper()
		p := filepath.Join(u.Dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, at, at)
	}
	state := func() string {
		t.Helper()
		st := u.Status(ctx, false)
		if !st.Installs {
			t.Fatal("no button")
		}
		if st.Run == nil {
			return ""
		}
		return st.Run.State
	}
	if s := state(); s != "" {
		t.Fatalf("before any update: %q", s)
	}

	// The end of an earlier update says nothing about the one just asked for.
	write("state", "failed\n", time.Now().Add(-time.Hour))
	write("log", "error: old\n", time.Now().Add(-time.Hour))
	if err := u.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(u.Request); err != nil {
		t.Fatal(err)
	}
	if run := u.Status(ctx, false).Run; run.State != "requested" || run.Log != "" {
		t.Fatalf("%+v", run)
	}
	if err := u.Start(ctx); !errors.Is(err, ErrConflict) {
		t.Fatalf("a second click: %v", err)
	}
	write("state", "building\n", time.Now().Add(time.Second))
	write("log", "building '/nix/store/a.drv'...\n", time.Now())
	if run := u.Status(ctx, false).Run; run.State != "building" || run.Log != "building '/nix/store/a.drv'..." {
		t.Fatalf("%+v", run)
	}
	if err := u.Start(ctx); !errors.Is(err, ErrConflict) {
		t.Fatalf("while it builds: %v", err)
	}
	write("state", "failed\n", time.Now().Add(time.Second))
	if err := u.Start(ctx); err != nil {
		t.Fatalf("again after a failure: %v", err)
	}

	// Nothing on the host picked the request up.
	write("state", "done\n", time.Now().Add(-time.Hour))
	u.requested = time.Now().Add(-selfStartGrace - time.Second)
	if run := u.Status(ctx, false).Run; run.State != "failed" || !strings.Contains(run.Log, "nixos-manager-update.path") {
		t.Fatalf("%+v", run)
	}

	js.DiskPaths, js.MinFree = []string{data}, 1<<62
	if err := u.Start(ctx); !errors.Is(err, ErrDiskLow) {
		t.Fatalf("on a full disk: %v", err)
	}
}
