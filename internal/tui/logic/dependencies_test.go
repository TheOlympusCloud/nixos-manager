package logic

import (
	"slices"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func depNode(c, name, version string, refs []int, via int) core.DepNode {
	path := "/nix/store/" + strings.Repeat(c, 32) + "-" + name
	if version != "" {
		path += "-" + version
	}
	return core.DepNode{Path: path, Name: name, Version: version, NarSize: 1, Refs: refs, Via: via}
}

// system → hello, bash; bash → glibc; hello → glibc, openssl
var testDeps = core.MachineDeps{Host: "pi", State: "ready", Nodes: []core.DepNode{
	depNode("a", "nixos-system-pi", "", []int{2, 1}, -1),
	depNode("b", "hello", "2.12.2", []int{3, 4}, 0),
	depNode("c", "bash", "5.2p37", []int{3}, 0),
	depNode("d", "glibc", "2.40-66", nil, 2),
	depNode("f", "openssl", "3.0.15", nil, 1),
}}

func TestDependencyTree(t *testing.T) {
	d := testDeps
	t.Run("names an entry without the store and the hash", func(t *testing.T) {
		eq(t, Label(d.Nodes[3]), "glibc-2.40-66")
		eq(t, Label(d.Nodes[0]), "nixos-system-pi")
	})
	t.Run("lists what an entry uses, by name", func(t *testing.T) {
		eq(t, Children(d, 0), []int{2, 1})
		eq(t, Children(d, 1), []int{3, 4})
		eq(t, len(Children(d, 3)), 0)
	})
	t.Run("lists what uses each entry", func(t *testing.T) {
		by := UsedBy(d)
		eq(t, by[3], []int{2, 1})
		eq(t, len(by[0]), 0)
	})
	t.Run("explains why an entry is there with a chain from the system", func(t *testing.T) {
		eq(t, Why(d, 3), []int{0, 2, 3})
		eq(t, Why(d, 0), []int{0})
	})
	t.Run("finds entries by name, exact names first", func(t *testing.T) {
		big := d
		big.Nodes = append(slices.Clone(d.Nodes), depNode("g", "glibc-locales", "2.40-66", nil, 3))
		eq(t, FindNodes(big, "GLIBC"), []int{3, 5})
		eq(t, FindNodes(big, "glibc", 1), []int{3})
		eq(t, len(FindNodes(big, "")), 0)
	})
}

func TestFleetTable(t *testing.T) {
	rows := []core.DepRow{
		{Name: "bash", Versions: [][]string{{"5.2p37"}, {"5.3p3"}}, Differs: true},
		{Name: "glibc", Versions: [][]string{{"2.40-66"}, {"2.40-66"}}},
	}
	names := func(r []core.DepRow) []string { return pluck(r, func(r core.DepRow) string { return r.Name }) }
	eq(t, len(FilterRows(rows, "", false)), 2)
	eq(t, names(FilterRows(rows, "GLI", false)), []string{"glibc"})
	eq(t, names(FilterRows(rows, "", true)), []string{"bash"})
}

func TestStateMessage(t *testing.T) {
	eq(t, StateMessage("ready", "", "pi"), "")
	has(t, StateMessage("none", "", "pi"), "Deployments")
	has(t, StateMessage("shared", "", "pi"), "own token")
	has(t, StateMessage("old", "", "pi"), "report-deployments.nix")
	has(t, StateMessage("waiting", "", "pi"), "15 minutes")
	has(t, StateMessage("refused", "it has more than 100000 paths", "pi"), "it has more than 100000 paths")
	has(t, StateMessage("error", "", "pi"), "could not read")
}
