package logic

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func nodeIDs(ns []GNode) []string {
	out := pluck(ns, func(n GNode) string { return n.ID })
	slices.Sort(out)
	return out
}

func edgeIDs(es []GEdge) []string {
	out := pluck(es, func(e GEdge) string { return e.ID })
	slices.Sort(out)
	return out
}

func findNode(t *testing.T, ns []GNode, id string) GNode {
	t.Helper()
	i := slices.IndexFunc(ns, func(n GNode) bool { return n.ID == id })
	if i < 0 {
		t.Fatalf("no node %s", id)
	}
	return ns[i]
}

func nodeHost(h NodeHost) string { return h.Host }

func withPrefix(ids []string, p string) []string {
	return slices.DeleteFunc(ids, func(s string) bool { return !strings.HasPrefix(s, p) })
}

func edgesInto(es []GEdge, target string) (out []string) {
	for _, e := range es {
		if e.Target == target {
			out = append(out, e.Source)
		}
	}
	return out
}

func edgesFrom(es []GEdge, source string) (out []string) {
	for _, e := range es {
		if e.Source == source {
			out = append(out, e.Target)
		}
	}
	return out
}

func TestBuildGraph(t *testing.T) {
	ss := strings.Fields
	t.Run("draws machines, one node per shared feature, and single-machine features as chips", func(t *testing.T) {
		g := BuildGraph(testModel(), DefaultLayers)
		eq(t, nodeIDs(g.Nodes), ss("f:services.openssh m:a m:b m:broken"))
		eq(t, edgeIDs(g.Edges), ss("m:a->f:services.openssh m:b->f:services.openssh"))
		ssh := findNode(t, g.Nodes, "f:services.openssh")
		eq(t, ssh.Kind, "feature")
		eq(t, pluck(ssh.Hosts, nodeHost), ss("a b"))
		eq(t, g.Edges[0].Group, "services")
		a := findNode(t, g.Nodes, "m:a")
		eq(t, a.Kind, "machine")
		eq(t, len(a.Chips), 1)
		eq(t, a.Chips[0].Name, "steam")
		// Not drawn, but the details panel can still show them.
		eq(t, slices.Sorted(maps.Keys(g.Solo)), ss("f:programs.steam f:services.home-assistant"))
	})
	t.Run("keeps every feature a node with a single healthy machine, and no chips without the layer", func(t *testing.T) {
		one := testModel()
		one.Hosts = slices.Delete(one.Hosts, 1, 2)
		eq(t, nodeIDs(BuildGraph(one, DefaultLayers).Nodes), ss("f:programs.steam f:services.openssh m:a m:broken"))
		off := DefaultLayers
		off.Features = false
		for _, n := range BuildGraph(testModel(), off).Nodes {
			eq(t, len(n.Chips), 0)
		}
	})
	t.Run("keeps a machine that does not evaluate, without anything attached", func(t *testing.T) {
		g := BuildGraph(testModel(), Layers{Features: true, Files: true, Packages: true, Users: true})
		eq(t, slices.ContainsFunc(g.Edges, func(e GEdge) bool { return e.Source == "m:broken" || e.Target == "m:broken" }), false)
		eq(t, findNode(t, g.Nodes, "m:broken").Kind, "machine")
	})
	t.Run("routes features through shared files when the files layer is on", func(t *testing.T) {
		g := BuildGraph(testModel(), Layers{Features: true, Files: true})
		// Shared by a and b: flake.nix and modules/common.nix. Single-machine files stay off the graph.
		eq(t, withPrefix(nodeIDs(g.Nodes), "file:"), ss("file:flake.nix file:modules/common.nix"))
		eq(t, edgeIDs(g.Edges), ss("file:modules/common.nix->f:services.openssh m:a->file:flake.nix m:a->file:modules/common.nix m:b->file:flake.nix m:b->file:modules/common.nix"))
	})
	t.Run("groups packages per machine and shares expanded packages between machines", func(t *testing.T) {
		layers := Layers{Packages: true}
		g := BuildGraph(testModel(), layers)
		eq(t, nodeIDs(g.Nodes), ss("m:a m:b m:broken pg:a pg:b"))
		pa := findNode(t, g.Nodes, "pg:a")
		// Repo packages come first in the preview, NixOS defaults last.
		eq(t, []any{pa.Kind, pa.Count, pa.Preview}, []any{"pkgs", 5, "git, htop, vlc + 2 more"})

		open := BuildGraph(testModel(), layers, "a", "b")
		eq(t, withPrefix(nodeIDs(open.Nodes), "p:"), ss("p:git p:htop p:nano p:vlc p:vscode"))
		git := findNode(t, open.Nodes, "p:git")
		eq(t, git.Kind, "package")
		eq(t, pluck(git.Hosts, nodeHost), ss("a b"))
		eq(t, edgesInto(open.Edges, "p:git"), ss("pg:a pg:b"))
		only := BuildGraph(testModel(), layers, "b")
		eq(t, withPrefix(nodeIDs(only.Nodes), "p:"), ss("p:git p:nano"))
	})
	t.Run("adds users, standalone homes and inputs feeding every machine", func(t *testing.T) {
		g := BuildGraph(testModel(), Layers{Users: true, Inputs: true})
		eq(t, nodeIDs(g.Nodes), ss("h:pablo@laptop i:comin i:nixpkgs m:a m:b m:broken u:pablo"))
		pablo := findNode(t, g.Nodes, "u:pablo")
		eq(t, pablo.Kind, "user")
		eq(t, pluck(pablo.Hosts, nodeHost), ss("a b"))
		eq(t, pluck(pablo.Hosts, func(h NodeHost) int { return len(h.User.Groups) }), []int{1, 2})
		eq(t, edgesFrom(g.Edges, "i:nixpkgs"), ss("m:a m:b m:broken"))
	})
}

func TestRelated(t *testing.T) {
	layers := DefaultLayers
	layers.Files, layers.Inputs = true, true
	g := BuildGraph(testModel(), layers)
	lit := func(id string) []string {
		nodes, _ := Related(g.Edges, id)
		return slices.Sorted(maps.Keys(nodes))
	}
	t.Run("lights a shared feature, its file and every machine that has it, but not the inputs", func(t *testing.T) {
		eq(t, lit("f:services.openssh"), strings.Fields("f:services.openssh file:modules/common.nix m:a m:b"))
	})
	t.Run("lights what a machine runs and the inputs it uses, without crossing into other machines", func(t *testing.T) {
		nodes, edges := Related(g.Edges, "m:b")
		eq(t, []bool{nodes["f:services.openssh"], nodes["i:nixpkgs"], nodes["m:a"], edges["m:b->file:modules/common.nix"]}, []bool{true, true, false, true})
	})
	t.Run("stops an input at the machines", func(t *testing.T) {
		eq(t, lit("i:comin"), strings.Fields("i:comin m:a m:b m:broken"))
	})
}

func TestSearchModel(t *testing.T) {
	m := testModel()
	first := func(t *testing.T, q string) Hit {
		t.Helper()
		hits := SearchModel(m, q)
		if len(hits) == 0 {
			t.Fatalf("nothing for %q", q)
		}
		return hits[0]
	}
	t.Run("finds things in hidden layers and says what to turn on", func(t *testing.T) {
		vlc := first(t, "vlc")
		eq(t, []string{vlc.Select, vlc.At, vlc.Kind, vlc.Layer}, []string{"p:vlc", "p:vlc", "Package", "packages"})
		eq(t, vlc.Expand, []string{"a"})
		ha := first(t, "home-assist")
		// Only b has it: a chip in b's card, so the graph centers on b.
		eq(t, []string{ha.Select, ha.At, ha.Layer}, []string{"f:services.home-assistant", "m:b", "features"})
		ssh := first(t, "openssh")
		eq(t, []string{ssh.At, ssh.Sub}, []string{"f:services.openssh", "services · a, b"})
		comin := first(t, "comin")
		eq(t, []string{comin.Select, comin.Layer}, []string{"i:comin", "inputs"})
		home := first(t, "laptop")
		eq(t, []string{home.Select, home.Kind, home.Layer}, []string{"h:pablo@laptop", "Home", "users"})
	})
	t.Run("leads a single-machine file to its machine and a shared file to its node", func(t *testing.T) {
		own := first(t, "hosts/a/default")
		eq(t, []string{own.Select, own.Kind, own.Sub}, []string{"m:a", "File", "a"})
		common := first(t, "common.nix")
		eq(t, []string{common.Select, common.Layer}, []string{"file:modules/common.nix", "files"})
	})
	t.Run("ranks exact and prefix matches first and caps the list", func(t *testing.T) {
		eq(t, len(SearchModel(m, "a")) <= 8, true)
		a := first(t, "a")
		eq(t, []string{a.Select, a.Kind}, []string{"m:a", "Machine"})
		eq(t, pluck(SearchModel(m, "git"), func(h Hit) string { return h.Label }), []string{"git"})
		eq(t, len(SearchModel(m, "  ")), 0)
	})
}
