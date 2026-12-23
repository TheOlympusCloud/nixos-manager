package logic

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// matrixHosts are two machines that share a package and a service.
func matrixHosts() []core.Host {
	const common = "modules/common.nix"
	ssh := core.Feature{Group: "services", Name: "openssh", Files: []string{common}, Description: "ssh"}
	a := pkgHost("a", func(h *core.Host) {
		h.Packages = []core.Package{pkg("git", "2.51.0", common), pkg("htop", "3.4.1", common), pkg("vlc", "3.0.21", "hosts/a/default.nix"), pkg("vscode", "1.105.1", "hosts/a/managed.json"), pkg("nano", "8.6", "nixos")}
		h.Features = []core.Feature{ssh, {Group: "programs", Name: "steam", Files: []string{"hosts/a/managed.json"}, Description: "steam"}}
	})
	b := pkgHost("b", func(h *core.Host) {
		h.ManagedFile = nil
		h.Packages = []core.Package{pkg("git", "2.51.0", common), pkg("nano", "8.6", "nixos")}
		h.Features = []core.Feature{ssh, {Group: "services", Name: "home-assistant", Files: []string{"hosts/b/default.nix"}, Description: "ha"}}
	})
	return []core.Host{a, b}
}

func matrixRow(rows []*PkgRow, name string) *PkgRow {
	for _, r := range rows {
		if r.Name == name {
			return r
		}
	}
	return nil
}

func TestPackageMatrix(t *testing.T) {
	rows := PackageMatrix(matrixHosts())
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	eq(t, names, []string{"git", "htop", "nano", "vlc", "vscode"})
	git := rows[0]
	eq(t, git.Count, 2)
	eq(t, []string{git.Cells[0].Version, git.Cells[1].Version}, []string{"2.51.0", "2.51.0"})
	eq(t, matrixRow(rows, "htop").Cells[1], (*PkgCell)(nil))
}

func TestPackageMatrixMarks(t *testing.T) {
	rows := PackageMatrix(matrixHosts())
	var nixos []string
	for _, r := range rows {
		if r.NixOS {
			nixos = append(nixos, r.Name)
		}
	}
	eq(t, nixos, []string{"nano"})
	eq(t, matrixRow(rows, "vscode").Cells[0].Managed, true)
	eq(t, matrixRow(rows, "git").Cells[0].Managed, false)
}

func TestPackageMatrixShared(t *testing.T) {
	shared := matrixHosts()[0]
	shared.Packages = []core.Package{pkg("jq", "1.8", "modules/managed.json")}
	c := PackageMatrix([]core.Host{shared})[0].Cells[0]
	eq(t, []bool{c.Shared, c.Managed}, []bool{true, false})
}

func TestFeatureMatrix(t *testing.T) {
	rows := FeatureMatrix(matrixHosts())
	var keys []string
	for _, r := range rows {
		keys = append(keys, r.Key)
	}
	eq(t, keys, []string{"services.home-assistant", "services.openssh", "programs.steam"})
	eq(t, []bool{rows[1].Cells[0] != nil, rows[1].Cells[1] != nil}, []bool{true, true})
	eq(t, rows[1].Count, 2)
	eq(t, rows[2].Cells[0].Managed, true)
	eq(t, rows[0].Cells[0], (*FeatCell)(nil))
}
