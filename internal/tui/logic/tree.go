package logic

import (
	"cmp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// TreeNode is a file or folder of the repository's tree.
type TreeNode struct {
	Name, Path string
	Dir        bool
	Children   []*TreeNode
	// Badge is the git status letter shown next to the entry ("" when clean).
	Badge string
	// Deleted in git but still listed so the deletion is visible.
	Deleted bool
	// Changed: a folder containing changed files.
	Changed bool
}

// BadgeFor is one letter per file; untracked/added/deleted/renamed say more than "modified".
func BadgeFor(f core.FileStatus) string {
	for _, l := range []string{"?", "A", "D", "R", "M"} {
		if f.Staged == l || f.Unstaged == l {
			return l
		}
	}
	return ""
}

// BuildTree turns the flat, recursive entry list into nested nodes (folders first, then by name).
func BuildTree(entries []core.Entry, files []core.FileStatus) []*TreeNode {
	root := &TreeNode{Dir: true}
	nodes := map[string]*TreeNode{"": root}
	var add func(path string, dir bool) *TreeNode
	add = func(path string, dir bool) *TreeNode {
		if found := nodes[path]; found != nil {
			return found
		}
		parent := add(Dir(path), true)
		node := &TreeNode{Name: Base(path), Path: path, Dir: dir}
		nodes[path] = node
		parent.Children = append(parent.Children, node)
		return node
	}
	for _, e := range entries {
		if e.Path != "" {
			add(e.Path, e.Dir)
		}
	}

	for _, f := range files {
		badge := BadgeFor(f)
		path := strings.TrimRight(f.Path, "/") // git reports untracked folders as "dir/"
		if badge == "" || path == "" {
			continue
		}
		node := nodes[path]
		if node == nil {
			if badge != "D" {
				continue
			}
			node = add(path, false)
			node.Deleted = true
		}
		node.Badge = badge
		for p := Dir(path); p != ""; p = Dir(p) {
			if parent := nodes[p]; parent != nil {
				parent.Changed = true
			}
		}
	}

	var sortNodes func(list []*TreeNode)
	sortNodes = func(list []*TreeNode) {
		slices.SortStableFunc(list, func(a, b *TreeNode) int {
			if a.Dir != b.Dir {
				if a.Dir {
					return -1
				}
				return 1
			}
			return cmp.Compare(a.Name, b.Name)
		})
		for _, n := range list {
			sortNodes(n.Children)
		}
	}
	sortNodes(root.Children)
	return root.Children
}
