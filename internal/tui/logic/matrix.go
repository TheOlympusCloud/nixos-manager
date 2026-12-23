package logic

import (
	"cmp"
	"slices"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// PkgCell is a package on a machine; Managed: set in the machine's managed.json;
// Shared: in modules/managed.json, for every machine.
type PkgCell struct {
	Version         string
	Files           []string
	Managed, Shared bool
}

type PkgRow struct {
	Name  string
	Cells []*PkgCell
	Count int
	NixOS bool
}

// PackageMatrix is one row per package name, one cell per machine (in the order given).
func PackageMatrix(hosts []core.Host) []*PkgRow {
	rows := map[string]*PkgRow{}
	var out []*PkgRow
	for i, h := range hosts {
		for _, p := range h.Packages {
			row := rows[p.Name]
			if row == nil {
				row = &PkgRow{Name: p.Name, Cells: make([]*PkgCell, len(hosts)), NixOS: true}
				rows[p.Name] = row
				out = append(out, row)
			}
			file := managedFileOf(h)
			row.Cells[i] = &PkgCell{p.Version, p.Files, file != "" && slices.Contains(p.Files, file), slices.Contains(p.Files, SharedFile)}
			row.Count++
			if slices.ContainsFunc(p.Files, IsRepoFile) {
				row.NixOS = false
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *PkgRow) int { return compareText(a.Name, b.Name) })
	return out
}

var GroupOrder = []string{"services", "programs", "virtualisation", "hardware"}

var GroupLabel = map[string]string{"services": "Services", "programs": "Programs", "virtualisation": "Virtualisation", "hardware": "Hardware"}

// FeatCell is a feature on a machine.
type FeatCell struct {
	core.Feature
	Managed bool
}

type FeatRow struct {
	Key, Group, Name, Description string
	Cells                         []*FeatCell
	Count                         int
}

// FeatureMatrix is one row per feature (`group.name`), sorted by group then name; one cell per machine.
func FeatureMatrix(hosts []core.Host) []*FeatRow {
	rows := map[string]*FeatRow{}
	var out []*FeatRow
	for i, h := range hosts {
		for _, f := range h.Features {
			key := f.Group + "." + f.Name
			row := rows[key]
			if row == nil {
				row = &FeatRow{Key: key, Group: f.Group, Name: f.Name, Description: f.Description, Cells: make([]*FeatCell, len(hosts))}
				rows[key] = row
				out = append(out, row)
			}
			file := managedFileOf(h)
			row.Cells[i] = &FeatCell{f, file != "" && slices.Contains(f.Files, file)}
			row.Count++
		}
	}
	rank := func(g string) int { return (slices.Index(GroupOrder, g) + 5) % 5 } // unknown groups last
	slices.SortStableFunc(out, func(a, b *FeatRow) int {
		return cmp.Or(cmp.Compare(rank(a.Group), rank(b.Group)), compareText(a.Name, b.Name))
	})
	return out
}
