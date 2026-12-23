package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func client(t *testing.T, base, state string) *Client {
	t.Helper()
	c, err := New(base, state)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func login(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/login" {
		return false
	}
	var in struct{ Password string }
	json.NewDecoder(r.Body).Decode(&in)
	if in.Password != "correct horse" {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":"wrong password"}`)
		return true
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "s3ss10n"})
	http.SetCookie(w, &http.Cookie{Name: "tracking", Value: "no"})
	w.WriteHeader(http.StatusNoContent)
	return true
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"manager.lan:8080":           "http://manager.lan:8080",
		"https://manager.lan/":       "https://manager.lan",
		"ftp://manager.lan":          "",
		"http://":                    "",
		"http://me:pw@manager.lan":   "",
		"http://manager.lan/#/fleet": "http://manager.lan", // copied from the browser
		"http://manager.lan/app?x=1": "",
	} {
		c, err := New(in, t.TempDir())
		if want == "" {
			if err == nil {
				t.Errorf("%s: taken as %s", in, c.Base)
			}
		} else if err != nil || c.Base != want {
			t.Errorf("%s: %v %v, want %s", in, c, err, want)
		}
	}
}

func TestSession(t *testing.T) {
	got := ""
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if login(w, r) {
			return
		}
		got = r.Header.Get("Cookie")
		if r.URL.Path == "/api/logout" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		fmt.Fprint(w, `{"n": 12345678901234567890}`)
	})
	state := filepath.Join(t.TempDir(), "nixos-manager-tui")
	c := client(t, srv.URL, state)
	if err := c.Login("wrong"); !Is(err, http.StatusUnauthorized) || err.Error() != "wrong password" {
		t.Fatalf("a wrong password: %v", err)
	}
	if err := c.Login("correct horse"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(state, "session.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "correct horse") || strings.Contains(string(b), "tracking") || !strings.Contains(string(b), "s3ss10n") {
		t.Errorf("kept %s", b)
	}
	for path, want := range map[string]os.FileMode{file: 0o600, state: 0o700} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s is %v %v, want %v", path, st.Mode(), err, want)
		}
	}

	// The next start has the session, and an option's number comes as it is.
	c = client(t, srv.URL, state)
	var out struct{ N any }
	if err := c.do(http.MethodGet, "/api/x", nil, &out); err != nil || !c.HasSession() || got != sessionCookie+"=s3ss10n" {
		t.Fatalf("%v, sent %q", err, got)
	}
	if out.N != json.Number("12345678901234567890") {
		t.Errorf("read %v", out.N)
	}

	// Another server never gets it.
	other := serve(t, func(w http.ResponseWriter, r *http.Request) { got = r.Header.Get("Cookie"); fmt.Fprint(w, `{}`) })
	if err := client(t, other.URL, state).do(http.MethodGet, "/api/x", nil, nil); err != nil || got != "" {
		t.Errorf("another server got %q (%v)", got, err)
	}

	if err := c.Logout(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), "s3ss10n") || client(t, srv.URL, state).HasSession() {
		t.Errorf("after logging out it keeps %s", b)
	}
}

// A server that takes the request and never answers does not hold the console.
func TestNoAnswer(t *testing.T) {
	srv := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	c := client(t, srv.URL, t.TempDir())
	c.limit = 50 * time.Millisecond
	want := "Cannot reach " + srv.URL + ": no answer"
	if err := c.Login("correct horse"); err == nil || err.Error() != want {
		t.Errorf("login: %v", err)
	}
	if err := c.do(http.MethodGet, "/api/x", nil, nil); err == nil || err.Error() != want {
		t.Errorf("a read: %v", err)
	}
}

// Neither the password nor the session follows a redirect.
func TestRedirect(t *testing.T) {
	elsewhere := serve(t, func(w http.ResponseWriter, r *http.Request) { t.Errorf("%s %s went elsewhere", r.Method, r.URL) })
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	})
	c := client(t, srv.URL, t.TempDir())
	if err := c.Login("correct horse"); err == nil || !strings.Contains(err.Error(), elsewhere.URL+": use that one") {
		t.Errorf("login: %v", err)
	}
}

func TestErrors(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"error":"the file changed","hash":"abc"}`)
		case "/proxy":
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, `<html>Bad gateway</html>`)
		case "/expired":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":"not logged in"}`)
		case "/page":
			fmt.Fprint(w, `<html>`)
		}
	})
	c := client(t, srv.URL, t.TempDir())
	out := 0
	c.LoggedOut = func() { out++ }
	var e *Error
	if err := c.do(http.MethodGet, "/json", nil, nil); !Is(err, http.StatusConflict) || err.Error() != "the file changed" {
		t.Errorf("json: %v", err)
	}
	if err := c.do(http.MethodGet, "/proxy", nil, nil); err == nil || err.Error() != "502 Bad Gateway" {
		t.Errorf("proxy: %v", err)
	}
	if err := c.do(http.MethodGet, "/page", nil, &e); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("page: %v", err)
	}
	if err := c.do(http.MethodGet, "/expired", nil, nil); err == nil || out != 1 {
		t.Errorf("expired: %v, told %d times", err, out)
	}
	srv.Close()
	if err := c.do(http.MethodGet, "/json", nil, nil); !Is(err, 0) || !strings.HasPrefix(err.Error(), "Cannot reach "+srv.URL) {
		t.Errorf("gone: %v", err)
	}
	if err := c.Login("correct horse"); !Is(err, 0) {
		t.Errorf("login on a server that is gone: %v", err)
	}
}

// A stream that breaks starts again, with the log from its start.
func TestFollow(t *testing.T) {
	tries := 0
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		tries++
		fmt.Fprint(w, "event: output\ndata: \"building\\n\"\n\n")
		if tries > 1 {
			fmt.Fprint(w, ": keep-alive\n\nevent: output\ndata: \"done\\n\"\n\nevent: done\ndata: {\"state\":\"passed\"}\n\n")
		}
	})
	log := ""
	state := client(t, srv.URL, t.TempDir()).Follow(context.Background(), "a/b", func() { log = "" }, func(s string) { log += s })
	if state != "passed" || log != "building\ndone\n" || tries != 2 {
		t.Errorf("state %q, log %q, %d tries", state, log, tries)
	}
}
