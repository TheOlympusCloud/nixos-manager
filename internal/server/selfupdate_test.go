package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func TestSelfUpdateOverHTTP(t *testing.T) {
	e := newEnv(t)
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"ahead_by":2,"html_url":"https://github.com/o/r/compare/5345632...main"}`))
	}))
	t.Cleanup(github.Close)
	e.svc.Jobs.DiskPaths = nil
	request := filepath.Join(t.TempDir(), "update-request")
	e.s.SelfUpdate = &core.SelfUpdate{Version: "5345632", API: github.URL + "/", Request: request, Dir: t.TempDir(), Jobs: e.svc.Jobs}
	srv := httptest.NewServer(e.s.Handler()) // newEnv's was made without it
	t.Cleanup(srv.Close)
	e.srv = srv

	if code := e.do(t, "GET", "/api/self-update", nil, nil); code != 401 {
		t.Fatalf("without login: %d", code)
	}
	e.login(t)
	var st core.SelfUpdateStatus
	if code := e.do(t, "GET", "/api/self-update", nil, &st); code != 200 || st.Behind != 2 || !st.Installs || st.Run != nil {
		t.Fatalf("%d %+v", code, st)
	}
	// It changes the host as root: not even a full token starts it.
	full := e.createToken(t, "deployer", "full", nil)
	for _, method := range []string{"GET", "POST"} {
		if code := e.bearer(t, full.Token, method, "/api/self-update", map[string]any{}, nil); code != 403 {
			t.Fatalf("%s with a full token: %d", method, code)
		}
	}
	if _, err := os.Stat(request); err == nil {
		t.Fatal("the update was asked for already")
	}
	if code := e.do(t, "POST", "/api/self-update", map[string]any{}, &st); code != 200 || st.Run == nil || st.Run.State != "requested" {
		t.Fatalf("%d %+v", code, st)
	}
	if _, err := os.Stat(request); err != nil {
		t.Fatal(err)
	}
	if code := e.do(t, "POST", "/api/self-update", map[string]any{}, nil); code != 409 {
		t.Fatalf("a second click: %d", code)
	}
}
