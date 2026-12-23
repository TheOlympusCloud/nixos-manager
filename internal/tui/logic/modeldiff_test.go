package logic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
)

// fileServer answers the two file routes: rev with status and before, the working copy with after.
func fileServer(t *testing.T, status int, before, after string) *api.Client {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := after
		if r.URL.Path == "/api/file-at" {
			if status != 0 {
				w.WriteHeader(status)
				return
			}
			content = before
		}
		json.NewEncoder(w).Encode(map[string]string{"content": content})
	}))
	t.Cleanup(s.Close)
	c, err := api.New(s.URL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestManagedSettings(t *testing.T) {
	paths := []string{"hosts/pi/managed.json"}
	utc := `{"settings":{"time":{"timeZone":"UTC"}}}`
	t.Run("compares the settings of each side", func(t *testing.T) {
		c := fileServer(t, 0, `{"settings":{"services":{"openssh":{"enable":true}}}}`, `{"settings":{"services":{"openssh":{"enable":false}}}}`)
		got := ManagedSettings(c, paths, "HEAD", "")
		eq(t, []int{len(got), len(got["pi"])}, []int{1, 1})
	})
	t.Run("names the package changes next to the settings", func(t *testing.T) {
		c := fileServer(t, 0, `{"settings":{},"removedPackages":["perl"]}`,
			`{"settings":{},"removedPackages":["perl","nano"],"packageOverrides":{"htop":{"override":{"withVimKeys":true}}},"home":{"pablo":{"packages":["fd"]}}}`)
		eq(t, pluck(ManagedSettings(c, paths, "HEAD", "")["pi"], settingPath), []string{"home.pablo.packages", "packageOverrides.htop.override.withVimKeys", "removedPackages"})
	})
	t.Run("takes a file that is not there (404) as empty", func(t *testing.T) {
		c := fileServer(t, http.StatusNotFound, "", utc)
		eq(t, len(ManagedSettings(c, paths, "HEAD", "")["pi"]), 1)
	})
	t.Run("shows no settings for a file it could not read, rather than every setting as added or removed", func(t *testing.T) {
		eq(t, len(ManagedSettings(fileServer(t, http.StatusInternalServerError, "", utc), paths, "HEAD", "")), 0)
		eq(t, len(ManagedSettings(fileServer(t, 0, `{ "settings": `, utc), paths, "HEAD", "")), 0) // saved half way
	})
}
