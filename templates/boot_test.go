package templates_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/templates"
)

// From the machine to Health: when the boot loader's default is not the system
// comin last switched to on its main branch, the machine will boot an older
// system, and Health says so; when they match, it says nothing.
func TestBootDefaultReachesHealth(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	repo, err := core.OpenRepo(filepath.Join(dir, "repo"), "", "Test", "test@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "data"), 0o700)
	d, err := core.OpenDeployments(filepath.Join(dir, "data"), repo)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in core.ReportIn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("body: %v", err)
		}
		if err := d.Record(in, time.Now()); err != nil {
			t.Errorf("record: %v", err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	tokenFile := filepath.Join(dir, "token")
	os.WriteFile(tokenFile, []byte("nxh_secret"), 0o600)
	root := filepath.Join(dir, "root")
	cominSys := strings.Repeat("b", 32) + "-nixos-system-pi-26.11"
	older := strings.Repeat("a", 32) + "-nixos-system-pi-26.05"
	templates.FakeSystem(t, root, cominSys, cominSys)
	script := templates.Reporter(t, srv.URL, tokenFile, filepath.Join(dir, "state"), root)
	model := &core.Model{Hosts: []core.Host{{Name: "pi"}}}
	health := func() core.Insight {
		t.Helper()
		if out, err := exec.Command(script, "heartbeat").CombinedOutput(); err != nil {
			t.Fatalf("heartbeat: %v %s", err, out)
		}
		ov, err := d.Overview(ctx, model, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range core.Insights(model, ov.Machines, nil, nil, time.Now()) {
			if in.ID == "boot-older" {
				return in
			}
		}
		return core.Insight{}
	}

	templates.ProfileLink(t, root, "system", older)
	templates.ProfileLink(t, root, "system-profiles/comin", cominSys)
	templates.Put(t, root, "boot/loader/loader.conf", "default nixos-comin-generation-12.conf\n")
	templates.Put(t, root, "boot/loader/entries/nixos-comin-generation-12.conf", templates.SdEntry(cominSys))
	templates.Put(t, root, "boot/loader/entries/nixos-generation-3.conf", templates.SdEntry(older))
	if in := health(); in.ID != "" {
		t.Errorf("pi boots what comin switched to: %+v", in)
	}
	// bootctl set-default nixos-generation-3.conf, say.
	templates.Put(t, root, "sys/firmware/efi/efivars/LoaderEntryDefault-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f", templates.EfiVar("nixos-generation-3.conf"))
	if in := health(); in.Title != "pi will boot an older system" || strings.Join(in.Hosts, ",") != "pi" || !strings.Contains(in.Detail, older) {
		t.Errorf("pi boots an older system next: %+v", in)
	}
}
