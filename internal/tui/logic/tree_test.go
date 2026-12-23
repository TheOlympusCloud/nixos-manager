package logic

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func nodeNames(nodes []*TreeNode) (out []string) {
	for _, n := range nodes {
		out = append(out, n.Name)
	}
	return
}

func nodeNamed(nodes []*TreeNode, name string) *TreeNode {
	for _, n := range nodes {
		if n.Name == name {
			return n
		}
	}
	return nil
}

var treeEntries = []core.Entry{
	{Path: "flake.nix"},
	{Path: "hosts", Dir: true},
	{Path: "hosts/web", Dir: true},
	{Path: "hosts/web/default.nix"},
	{Path: "hosts/empty", Dir: true},
	{Path: "README.md"},
	{Path: "home", Dir: true},
}

func TestBuildTreeNests(t *testing.T) {
	tree := BuildTree(treeEntries, nil)
	eq(t, nodeNames(tree), []string{"home", "hosts", "README.md", "flake.nix"})
	hosts := tree[1]
	eq(t, nodeNames(hosts.Children), []string{"empty", "web"})
	eq(t, hosts.Children[1].Children[0], &TreeNode{Name: "default.nix", Path: "hosts/web/default.nix"})
	eq(t, len(hosts.Children[0].Children), 0)
}

func TestBuildTreeParents(t *testing.T) {
	tree := BuildTree([]core.Entry{{Path: "a/b/c.nix"}}, nil)
	eq(t, []any{tree[0].Name, tree[0].Dir}, []any{"a", true})
	b := tree[0].Children[0]
	eq(t, []any{b.Name, b.Path, b.Dir}, []any{"b", "a/b", true})
}

func TestBuildTreeBadges(t *testing.T) {
	tree := BuildTree(treeEntries, []core.FileStatus{
		{Path: "hosts/web/default.nix", Unstaged: "M"},
		{Path: "hosts/old.nix", Staged: "D"},
		{Path: "hosts/empty/", Unstaged: "?"},
		{Path: "flake.nix"},
	})
	hosts := nodeNamed(tree, "hosts")
	eq(t, hosts.Changed, true)
	eq(t, nodeNames(hosts.Children), []string{"empty", "web", "old.nix"})
	eq(t, hosts.Children[0].Badge, "?")
	eq(t, hosts.Children[1].Children[0].Badge, "M")
	eq(t, []any{hosts.Children[2].Badge, hosts.Children[2].Deleted}, []any{"D", true})
	eq(t, nodeNamed(tree, "flake.nix").Badge, "")
	eq(t, nodeNamed(tree, "home").Changed, false)
}

func TestBuildTreeIgnoresMissing(t *testing.T) {
	eq(t, len(BuildTree(nil, []core.FileStatus{{Path: "ghost.nix", Unstaged: "M"}})), 0)
}

func TestBadgeFor(t *testing.T) {
	for _, c := range [][3]string{{"A", "M", "A"}, {"M", "M", "M"}, {"R", "", "R"}, {"", "?", "?"}, {"", "", ""}} {
		eq(t, BadgeFor(core.FileStatus{Path: "a", Staged: c[0], Unstaged: c[1]}), c[2])
	}
}
