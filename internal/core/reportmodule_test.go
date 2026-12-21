package core

import (
	"context"
	"io/fs"
	"slices"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/templates"
)

// reportNix plays nix for the fleet's model: each machine's checks say whether
// comin deploys it, which report module it loads and where it reports, as
// real Nix can: a machine without the module has no address. web and own load
// none; old has a managed.nix too old for custom.nix; quiet loads it without
// an address; current reports to the fleet's address; lab loads it without
// one, its managed.json elsewhere; nocomin is not deployed by comin; broken does
// not evaluate. $REPORT_MODULE_CURRENT replaces current's module version.
const reportNix = `#!/bin/sh
host=$(printf '%s\n' "$*" | sed -n 's/.* host = "\([^"]*\)";.*/\1/p')
case "$*" in
  *" hash path "*) echo sha256-fake ;;
  *"nixmgr:discover"*) echo '{"nixos":["web","own","old","quiet","current","lab","nocomin","broken"],"home":[],"darwin":[]}' ;;
  *"nixmgr:host"*)
    comin=true; module=0; version=7; url=""; managed="hosts/$host/managed.json"
    case $host in
      old) version=1 ;;
      quiet) module=3 ;;
      current) module=${REPORT_MODULE_CURRENT:-3}; url=http://manager:8080 ;;
      lab) module=3; managed="machines/lab/managed.json" ;;
      nocomin) comin=false ;;
      broken) echo "error: infinite recursion encountered" >&2; exit 1 ;;
    esac
    printf '{"toplevel":"/nix/store/%s.drv","managedFile":"%s","managedVersion":%s,"checks":{"comin":%s,"reportModule":%s,"reportUrl":"%s"}}\n' "$host" "$managed" "$version" "$comin" "$module" "$url" ;;
  *"eval --json"*) echo '{}' ;;
esac
`

// Every machine comin deploys ends up loading this release's module with the
// address the fleet reports to, unless that needs a file of the user's.
func TestUpdateReportModule(t *testing.T) {
	ctx := context.Background()
	s := NewService(newRepo(t))
	s.Jobs.Nix = script(t, "nix", reportNix)
	write(t, s.Repo, "modules/report-deployment.sh", "# an older copy\n")
	write(t, s.Repo, "hosts/own/custom.nix", "{ }\n")

	_, err := s.UpdateReportModule(ctx, "http://evil\" + builtins.readFile /etc/shadow + \"")
	isErr(t, err, ErrInvalid)
	u := must[ReportModuleUpdate](t)(s.UpdateReportModule(ctx, "http://asked:9090/"))
	if !slices.Equal(u.Files, reportModuleFiles) || !slices.Equal(u.Machines, []string{"web"}) || u.URL != "http://manager:8080" ||
		!slices.Equal(u.Addressed, []string{"quiet", "web"}) || !slices.Equal(u.ByHand, []string{"lab", "old", "own"}) || !slices.Equal(u.NotEvaluated, []string{"broken"}) {
		t.Fatalf("update: %+v", u)
	}
	for _, p := range reportModuleFiles {
		want := must[[]byte](t)(fs.ReadFile(templates.Fleet, p))
		if got, _, _ := s.Repo.Read(p); got != string(want) {
			t.Errorf("%s is not this release's", p)
		}
	}
	custom, _, err := s.Repo.Read("hosts/web/custom.nix")
	ok(t, err)
	if want := "# Loads the deployment report module, which this machine's configuration does\n# not import. nixos-manager wrote it; modules/managed.nix loads this file.\n{\n  imports = [ ../../modules/report-deployments.nix ];\n}\n"; custom != want {
		t.Fatalf("hosts/web/custom.nix:\n%s", custom)
	}
	for _, h := range []string{"web", "quiet"} {
		v := must[ManagedView](t)(s.ManagedView(h))
		if url := v.Settings["fleet"].(map[string]any)["deployReport"].(map[string]any)["url"]; url != "http://manager:8080" {
			t.Errorf("%s reports to %v", h, url)
		}
	}
	if c, _, _ := s.Repo.Read("hosts/own/custom.nix"); c != "{ }\n" {
		t.Fatalf("own's custom.nix was rewritten: %q", c)
	}
	for _, h := range []string{"own", "old", "current", "lab", "nocomin"} {
		if _, _, err := s.Repo.Read("hosts/" + h + "/managed.json"); err == nil {
			t.Errorf("%s got a managed.json", h)
		}
	}
	for _, h := range []string{"current", "nocomin", "old", "quiet", "lab"} {
		if _, _, err := s.Repo.Read("hosts/" + h + "/custom.nix"); err == nil {
			t.Errorf("%s got a custom.nix", h)
		}
	}

	// A repository whose module is newer than this server's is not downgraded.
	t.Setenv("REPORT_MODULE_CURRENT", "4")
	write(t, s.Repo, "modules/report-deployment.sh", "# a newer copy\n")
	_, err = s.UpdateReportModule(ctx, "")
	isErr(t, err, ErrConflict)
	if c, _, _ := s.Repo.Read("modules/report-deployment.sh"); c != "# a newer copy\n" {
		t.Fatal("the newer module was replaced")
	}
}

// No machine reports yet: the address asked for is the one they get.
func TestUpdateReportModuleWithTheAddressAskedFor(t *testing.T) {
	s := NewService(newRepo(t))
	s.Jobs.Nix = script(t, "nix", `#!/bin/sh
case "$*" in
  *" hash path "*) echo sha256-fake ;;
  *"nixmgr:discover"*) echo '{"nixos":["pi"],"home":[],"darwin":[]}' ;;
  *"nixmgr:host"*) echo '{"toplevel":"/nix/store/pi.drv","managedFile":"hosts/pi/managed.json","managedVersion":7,"checks":{"comin":true,"reportModule":2,"reportUrl":""}}' ;;
  *"eval --json"*) echo '{}' ;;
esac
`)
	if u := must[ReportModuleUpdate](t)(s.UpdateReportModule(context.Background(), "")); u.URL != "" || len(u.Addressed) != 0 {
		t.Fatalf("without an address: %+v", u)
	}
	if u := must[ReportModuleUpdate](t)(s.UpdateReportModule(context.Background(), "https://manager.tail.ts.net/")); u.URL != "https://manager.tail.ts.net" || !slices.Equal(u.Addressed, []string{"pi"}) {
		t.Fatalf("with an address: %+v", u)
	}
}

// Health names the machines comin deploys with an older report module, none,
// or one without an address, once some machine reports; machines without
// comin are left out.
func TestReportModuleInsights(t *testing.T) {
	host := func(name string, comin bool, module int, url string) Host {
		return Host{Name: name, Checks: Checks{Comin: comin, ReportModule: module, ReportURL: url}}
	}
	ids := func(in []Insight) map[string][]string {
		out := map[string][]string{}
		for _, i := range in {
			out[i.ID] = i.Hosts
		}
		return out
	}
	const at = "http://manager:8080"
	got := ids(reportInsights([]Host{host("a", true, reportModuleVersion, at), host("b", true, 2, at), host("c", true, 0, ""), host("d", false, 0, ""), host("e", true, reportModuleVersion, "")}))
	if len(got) != 3 || !slices.Equal(got["report-module-old"], []string{"b"}) || !slices.Equal(got["report-module-missing"], []string{"c"}) || !slices.Equal(got["report-no-url"], []string{"e"}) {
		t.Fatalf("insights %v", got)
	}
	if got := reportInsights([]Host{host("b", true, 1, ""), host("c", true, 0, "")}); len(got) != 0 {
		t.Fatalf("a fleet that does not report: %+v", got)
	}
}
