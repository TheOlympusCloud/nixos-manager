package logic

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// Fleet graph: nodes and edges from the evaluated model, before layout.

// Layers says what the graph shows besides the machines.
type Layers struct{ Features, Files, Packages, Users, Inputs bool }

// DefaultLayers is what the graph opens with.
var DefaultLayers = Layers{Features: true}

// NodeHost is a machine that has what a node stands for, with what it has of it.
type NodeHost struct {
	Host    string
	Files   []string   // feature, package
	Version string     // package
	User    *core.User // user
}

// GNode is a node; Kind is machine, feature, file, pkgs, package, user, home or
// input, and says which of the other fields are set.
type GNode struct {
	ID, Label, Kind string
	Host            *core.Host     // machine
	Chips           []core.Feature // machine: features only it has, shown on its card
	Group           string         // feature
	Name            string         // feature, package, user
	Description     string         // feature
	Path            string         // file
	Hosts           []NodeHost     // feature, file, package, user
	Of              string         // pkgs: the machine
	Count           int            // pkgs
	Preview         string         // pkgs
	Expanded        bool           // pkgs
	Home            *core.Home     // home
	Input           *core.Input    // input
}

// GEdge joins two nodes; Group is the feature group it leads to, or "".
type GEdge struct{ ID, Source, Target, Group string }

// Graph is the nodes and edges; Solo are the features shown as chips, which the
// details panel can still show.
type Graph struct {
	Nodes []GNode
	Edges []GEdge
	Solo  map[string]GNode
}

// FeatureKey is "services.openssh".
func FeatureKey(group, name string) string { return group + "." + name }

// IsRepoFile says whether f is a repo path: "nixos" marks what NixOS or an input sets by default.
func IsRepoFile(f string) bool { return f != "nixos" }

var groupRank = map[string]int{"services": 0, "programs": 1, "virtualisation": 2, "hardware": 3}

func chipRank(group string) int {
	if r, ok := groupRank[group]; ok {
		return r
	}
	return 9
}

// BuildGraph draws the model; expanded are the machines whose packages are open.
func BuildGraph(model *core.Model, layers Layers, expanded ...string) Graph {
	g := Graph{Solo: map[string]GNode{}}
	at := map[string]int{}
	// node returns the node with n's id, adding it when it is new.
	node := func(n GNode) *GNode {
		i, ok := at[n.ID]
		if !ok {
			i = len(g.Nodes)
			at[n.ID] = i
			g.Nodes = append(g.Nodes, n)
		}
		return &g.Nodes[i]
	}
	seen := map[string]bool{}
	edge := func(source, target, group string) {
		id := source + "->" + target
		if !seen[id] {
			seen[id] = true
			g.Edges = append(g.Edges, GEdge{id, source, target, group})
		}
	}
	var ok []*core.Host
	for i := range model.Hosts {
		if model.Hosts[i].Error == "" {
			ok = append(ok, &model.Hosts[i])
		}
	}

	// A file is shared when two or more machines are configured by it; only those become nodes.
	users := map[string]int{}
	for _, h := range ok {
		files := slices.Clone(h.Files)
		slices.Sort(files)
		for _, f := range slices.Compact(files) {
			if IsRepoFile(f) {
				users[f]++
			}
		}
	}
	shared := func(f string) bool { return layers.Files && users[f] > 1 }

	// A feature only one machine has is a chip in that machine's card, not a node (with two or more machines).
	featureUsers := map[string]int{}
	for _, h := range ok {
		for _, f := range h.Features {
			featureUsers[FeatureKey(f.Group, f.Name)]++
		}
	}
	isSolo := func(f core.Feature) bool {
		return layers.Features && len(ok) > 1 && featureUsers[FeatureKey(f.Group, f.Name)] == 1
	}

	for i := range model.Hosts {
		h := &model.Hosts[i]
		var chips []core.Feature
		if h.Error == "" {
			for _, f := range h.Features {
				if !isSolo(f) {
					continue
				}
				chips = append(chips, f)
				id := "f:" + FeatureKey(f.Group, f.Name)
				g.Solo[id] = GNode{ID: id, Kind: "feature", Label: f.Name, Group: f.Group, Name: f.Name, Description: f.Description, Hosts: []NodeHost{{Host: h.Name, Files: f.Files}}}
			}
		}
		slices.SortStableFunc(chips, func(a, b core.Feature) int {
			return cmp.Or(chipRank(a.Group)-chipRank(b.Group), localeCompare(a.Name, b.Name))
		})
		node(GNode{ID: "m:" + h.Name, Kind: "machine", Label: h.Name, Host: h, Chips: chips})
	}

	for _, h := range ok {
		m := "m:" + h.Name
		for _, f := range h.Files {
			if !shared(f) {
				continue
			}
			id := "file:" + f
			n := node(GNode{ID: id, Kind: "file", Label: f, Path: f})
			n.Hosts = append(n.Hosts, NodeHost{Host: h.Name})
			edge(m, id, "")
		}

		if layers.Features {
			for _, ft := range h.Features {
				if isSolo(ft) {
					continue
				}
				id := "f:" + FeatureKey(ft.Group, ft.Name)
				n := node(GNode{ID: id, Kind: "feature", Label: ft.Name, Group: ft.Group, Name: ft.Name, Description: ft.Description})
				n.Hosts = append(n.Hosts, NodeHost{Host: h.Name, Files: ft.Files})
				via := false
				for _, f := range ft.Files {
					if shared(f) {
						via = true
						edge("file:"+f, id, ft.Group)
					}
				}
				if !via {
					edge(m, id, ft.Group)
				}
			}
		}

		if layers.Packages && len(h.Packages) > 0 {
			id := "pg:" + h.Name
			var names, defaults []string
			for _, p := range h.Packages {
				if slices.ContainsFunc(p.Files, IsRepoFile) {
					names = append(names, p.Name)
				} else {
					defaults = append(defaults, p.Name)
				}
			}
			names = append(names, defaults...)
			preview := strings.Join(names[:min(3, len(names))], ", ")
			if len(names) > 3 {
				preview += fmt.Sprintf(" + %d more", len(names)-3)
			}
			open := slices.Contains(expanded, h.Name)
			node(GNode{ID: id, Kind: "pkgs", Label: fmt.Sprintf("%d packages", len(h.Packages)), Of: h.Name, Count: len(h.Packages), Preview: preview, Expanded: open})
			edge(m, id, "")
			if open {
				for _, p := range h.Packages {
					pid := "p:" + p.Name
					n := node(GNode{ID: pid, Kind: "package", Label: p.Name, Name: p.Name})
					n.Hosts = append(n.Hosts, NodeHost{Host: h.Name, Version: p.Version, Files: p.Files})
					edge(id, pid, "")
				}
			}
		}

		if layers.Users {
			for i := range h.Users {
				u := &h.Users[i]
				id := "u:" + u.Name
				n := node(GNode{ID: id, Kind: "user", Label: u.Name, Name: u.Name})
				n.Hosts = append(n.Hosts, NodeHost{Host: h.Name, User: u})
				edge(m, id, "")
			}
		}
	}

	if layers.Users {
		for i := range model.Homes {
			home := &model.Homes[i]
			node(GNode{ID: "h:" + home.Name, Kind: "home", Label: home.Name, Home: home})
		}
	}

	if layers.Inputs {
		for i := range model.Inputs {
			input := &model.Inputs[i]
			id := "i:" + input.Name
			node(GNode{ID: id, Kind: "input", Label: input.Name, Input: input})
			for _, h := range model.Hosts {
				edge(id, "m:"+h.Name, "")
			}
		}
	}
	return g
}

// Related is what to light up when a node is hovered or selected: everything
// upstream and downstream of it, without passing through another machine (so a
// shared feature lights its machines, and a machine lights what it runs, not the
// whole fleet).
func Related(edges []GEdge, id string) (nodes, hit map[string]bool) {
	nodes, hit = map[string]bool{id: true}, map[string]bool{}
	walk := func(down bool) {
		queue := []string{id}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if cur != id && strings.HasPrefix(cur, "m:") {
				continue
			}
			for _, e := range edges {
				a, b := e.Source, e.Target
				if !down {
					a, b = b, a
				}
				if a != cur {
					continue
				}
				hit[e.ID] = true
				if !nodes[b] {
					nodes[b] = true
					queue = append(queue, b)
				}
			}
		}
	}
	walk(true)
	walk(false)
	return nodes, hit
}

// Hit is a search result anywhere in the model. Select is what the details panel
// shows, At the node to center on; Layer (the name of a Layers field, lower
// case, or "") and Expand say what must be drawn first.
type Hit struct {
	Select, At, Label, Kind, Sub, Layer string
	Expand                              []string
}

var hitKinds = []string{"Machine", "Feature", "Package", "File", "User", "Home", "Input"}

func machinesText(hosts []string) string {
	if len(hosts) > 2 {
		return fmt.Sprintf("%d machines", len(hosts))
	}
	return strings.Join(hosts, ", ")
}

type found[T any] struct {
	key   string
	item  T
	hosts []string
}

// searchHosts is the things of the machines whose key contains q, in the order met.
func searchHosts[T any](hosts []core.Host, q string, get func(core.Host) []T, key func(T) string) []*found[T] {
	var out []*found[T]
	at := map[string]*found[T]{}
	for _, h := range hosts {
		if h.Error != "" {
			continue
		}
		for _, x := range get(h) {
			k := key(x)
			if !strings.Contains(strings.ToLower(k), q) {
				continue
			}
			if e := at[k]; e != nil {
				e.hosts = append(e.hosts, h.Name)
				continue
			}
			at[k] = &found[T]{k, x, []string{h.Name}}
			out = append(out, at[k])
		}
	}
	return out
}

// SearchModel searches machines, features, packages, files, users, homes and
// inputs, whatever layers are on. At most limit (8).
func SearchModel(model *core.Model, query string, limit ...int) []Hit {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	healthy := 0
	var hits []Hit
	for _, h := range model.Hosts {
		if h.Error == "" {
			healthy++
		}
		if has(h.Name) {
			sub := ""
			if h.Error != "" {
				sub = "does not evaluate"
			}
			hits = append(hits, Hit{Select: "m:" + h.Name, At: "m:" + h.Name, Label: h.Name, Kind: "Machine", Sub: sub})
		}
	}
	for _, e := range searchHosts(model.Hosts, q, func(h core.Host) []core.Feature { return h.Features }, func(f core.Feature) string { return FeatureKey(f.Group, f.Name) }) {
		// A feature on one machine is a chip in its card: center on the machine.
		at := "f:" + e.key
		if len(e.hosts) == 1 && healthy > 1 {
			at = "m:" + e.hosts[0]
		}
		hits = append(hits, Hit{Select: "f:" + e.key, At: at, Label: e.item.Name, Kind: "Feature", Sub: e.item.Group + " · " + machinesText(e.hosts), Layer: "features"})
	}
	for _, e := range searchHosts(model.Hosts, q, func(h core.Host) []core.Package { return h.Packages }, func(p core.Package) string { return p.Name }) {
		hits = append(hits, Hit{Select: "p:" + e.key, At: "p:" + e.key, Label: e.key, Kind: "Package", Sub: machinesText(e.hosts), Layer: "packages", Expand: e.hosts})
	}
	repoFiles := func(h core.Host) []string {
		return slices.DeleteFunc(slices.Clone(h.Files), func(f string) bool { return !IsRepoFile(f) })
	}
	for _, e := range searchHosts(model.Hosts, q, repoFiles, func(f string) string { return f }) {
		// Only files shared by two or more machines are drawn; a machine's own file leads to the machine.
		if len(e.hosts) > 1 {
			hits = append(hits, Hit{Select: "file:" + e.key, At: "file:" + e.key, Label: e.key, Kind: "File", Sub: machinesText(e.hosts), Layer: "files"})
		} else {
			hits = append(hits, Hit{Select: "m:" + e.hosts[0], At: "m:" + e.hosts[0], Label: e.key, Kind: "File", Sub: e.hosts[0]})
		}
	}
	for _, e := range searchHosts(model.Hosts, q, func(h core.Host) []core.User { return h.Users }, func(u core.User) string { return u.Name }) {
		hits = append(hits, Hit{Select: "u:" + e.key, At: "u:" + e.key, Label: e.key, Kind: "User", Sub: machinesText(e.hosts), Layer: "users"})
	}
	for _, home := range model.Homes {
		if has(home.Name) {
			hits = append(hits, Hit{Select: "h:" + home.Name, At: "h:" + home.Name, Label: home.Name, Kind: "Home", Sub: "home-manager", Layer: "users"})
		}
	}
	for _, in := range model.Inputs {
		if has(in.Name) {
			hits = append(hits, Hit{Select: "i:" + in.Name, At: "i:" + in.Name, Label: in.Name, Kind: "Input", Sub: in.URL, Layer: "inputs"})
		}
	}

	// Exact names first, then names that start with the query, then by kind and name.
	rank := func(h Hit) int {
		l := strings.ToLower(h.Label)
		base := Base(l)
		switch {
		case l == q || base == q:
			return 0
		case strings.HasPrefix(l, q) || strings.HasPrefix(base, q):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(hits, func(a, b Hit) int {
		return cmp.Or(rank(a)-rank(b), slices.Index(hitKinds, a.Kind)-slices.Index(hitKinds, b.Kind), localeCompare(a.Label, b.Label))
	})
	most := 8
	if len(limit) > 0 {
		most = limit[0]
	}
	return hits[:min(most, len(hits))]
}
