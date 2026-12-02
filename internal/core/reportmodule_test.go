package core

import (
	"context"
	"io/fs"
	"slices"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/templates"
)

// reportNix plays nix for the fleet's model: each machine's checks say whether
// comin deploys it and which report module it loads, as named in the case.
const reportNix = `#!/bin/sh
host=$(printf '%s\n' "$*" | sed -n 's/.* host = "\([^"]*\)";.*/\1/p')
case "$*" in
  *" hash path "*) echo sha256-fake ;;
  *"nixmgr:discover"*) echo '{"nixos":["web","own","old","current","nocomin"],"home":[],"darwin":[]}' ;;
  *"nixmgr:host"*)
    comin=true; module=0; version=7
    case $host in
      old) version=1 ;;
      current) module=2 ;;
      nocomin) comin=false ;;
    esac
    printf '{"toplevel":"/nix/store/%s.drv","managedFile":"hosts/%s/managed.json","managedVersion":%s,"checks":{"comin":%s,"reportModule":%s,"reportUrl":true}}\n' "$host" "$host" "$version" "$comin" "$module" ;;
  *"eval --json"*) echo '{}' ;;
esac
`

// The module files are this release's; a machine comin deploys without the
// module loads it from a new custom.nix, unless it has one of its own or no
// managed.nix that loads it. Machines with it, or without comin, are left alone.
func TestUpdateReportModule(t *testing.T) {
	ctx := context.Background()
	s := NewService(newRepo(t))
	s.Jobs.Nix = script(t, "nix", reportNix)
	write(t, s.Repo, "modules/report-deployment.sh", "# an older copy\n")
	write(t, s.Repo, "hosts/own/custom.nix", "{ }\n")

	u := must[ReportModuleUpdate](t)(s.UpdateReportModule(ctx))
	if !slices.Equal(u.Files, reportModuleFiles) || !slices.Equal(u.Machines, []string{"web"}) || !slices.Equal(u.ByHand, []string{"old", "own"}) {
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
	if c, _, _ := s.Repo.Read("hosts/own/custom.nix"); c != "{ }\n" {
		t.Fatalf("own's custom.nix was rewritten: %q", c)
	}
	for _, h := range []string{"current", "nocomin", "old"} {
		if _, _, err := s.Repo.Read("hosts/" + h + "/custom.nix"); err == nil {
			t.Errorf("%s got a custom.nix", h)
		}
	}

	// Again: the files are current, and web's custom.nix is its own now.
	if u := must[ReportModuleUpdate](t)(s.UpdateReportModule(ctx)); len(u.Files) != 0 || len(u.Machines) != 0 {
		t.Fatalf("second update: %+v", u)
	}
}

// Health names the machines comin deploys with an older report module or
// none, once some machine reports; machines without comin are left out.
func TestReportModuleInsights(t *testing.T) {
	host := func(name string, comin bool, module int, url bool) Host {
		return Host{Name: name, Checks: Checks{Comin: comin, ReportModule: module, ReportURL: url}}
	}
	ids := func(in []Insight) map[string][]string {
		out := map[string][]string{}
		for _, i := range in {
			out[i.ID] = i.Hosts
		}
		return out
	}
	got := ids(reportInsights([]Host{host("a", true, 2, true), host("b", true, 1, true), host("c", true, 0, false), host("d", false, 0, false)}))
	if len(got) != 2 || !slices.Equal(got["report-module-old"], []string{"b"}) || !slices.Equal(got["report-module-missing"], []string{"c"}) {
		t.Fatalf("insights %v", got)
	}
	if got := reportInsights([]Host{host("b", true, 1, false), host("c", true, 0, false)}); len(got) != 0 {
		t.Fatalf("a fleet that does not report: %+v", got)
	}
}
