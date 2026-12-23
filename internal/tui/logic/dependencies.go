package logic

import (
	"cmp"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

var storeHash = regexp.MustCompile(`^[0-9a-z]{32}-`)

// Label is a store path's name without the store and the hash: glibc-2.40-66.
func Label(n core.DepNode) string { return storeHash.ReplaceAllString(Base(n.Path), "") }

func byDepName(d core.MachineDeps) func(a, b int) int {
	return func(a, b int) int {
		if by := localeCompare(d.Nodes[a].Name, d.Nodes[b].Name); by != 0 {
			return by // Label is slow, and a system has thousands of entries
		}
		return localeCompare(Label(d.Nodes[a]), Label(d.Nodes[b]))
	}
}

// Children is what entry i uses, by name.
func Children(d core.MachineDeps, i int) []int {
	refs := slices.Clone(d.Nodes[i].Refs)
	slices.Sort(refs)
	refs = slices.Compact(refs)
	slices.SortStableFunc(refs, byDepName(d))
	return refs
}

// UsedBy is, for every entry, what uses it, by name.
func UsedBy(d core.MachineDeps) [][]int {
	out := make([][]int, len(d.Nodes))
	for i, n := range d.Nodes {
		for _, r := range n.Refs {
			out[r] = append(out[r], i)
		}
	}
	for _, l := range out {
		slices.SortStableFunc(l, byDepName(d))
	}
	return out
}

// Why is a shortest chain from the system down to entry i, the system first.
func Why(d core.MachineDeps, i int) []int {
	var out []int
	for j := i; j >= 0 && len(out) <= len(d.Nodes); j = d.Nodes[j].Via {
		out = append(out, j)
	}
	slices.Reverse(out)
	return out
}

// FindNodes is the entries whose name contains q, in any case: exact names
// first, then by name; none for an empty q. At most limit (50).
func FindNodes(d core.MachineDeps, q string, limit ...int) []int {
	want := strings.ToLower(strings.TrimSpace(q))
	if want == "" {
		return nil
	}
	var out []int
	for i, n := range d.Nodes {
		if strings.Contains(strings.ToLower(n.Name), want) {
			out = append(out, i)
		}
	}
	other := func(i int) int {
		if strings.ToLower(d.Nodes[i].Name) == want {
			return 0
		}
		return 1
	}
	by := byDepName(d)
	slices.SortStableFunc(out, func(a, b int) int { return cmp.Or(other(a)-other(b), by(a, b)) })
	most := 50
	if len(limit) > 0 {
		most = limit[0]
	}
	return out[:min(most, len(out))]
}

// FilterRows is the fleet table's rows whose name contains q, and with differs
// only those whose machines disagree on the versions.
func FilterRows(rows []core.DepRow, q string, differs bool) []core.DepRow {
	want := strings.ToLower(strings.TrimSpace(q))
	var out []core.DepRow
	for _, r := range rows {
		if (!differs || r.Differs) && strings.Contains(strings.ToLower(r.Name), want) {
			out = append(out, r)
		}
	}
	return out
}

// StateMessage is why a machine has no tree here, and what to do about it; ""
// when it has one. state and message are those of its MachineDeps or FleetDepsHost.
func StateMessage(state, message, host string) string {
	switch state {
	case "none":
		return host + " does not report to this console. Give it its report token (Deployments → Setup): what it has installed arrives with its first report."
	case "shared":
		return host + " reports with the shared fleet token, which cannot send what it has installed. Give it its own token (Deployments → Setup)."
	case "old":
		return host + "'s report module is older and does not send what it has installed. Copy report-deployment.sh and report-deployments.nix from the starter fleet's modules into the repository's modules; the tree arrives with the first report after " + host + " deploys them."
	case "waiting":
		return "This console asked " + host + " for what it has installed: it arrives with " + host + "'s next report, within 15 minutes."
	case "refused":
		return "This console refused what " + host + " sent: " + cmp.Or(message, "it was not valid") + ". It asks again once " + host + " runs another system."
	case "error":
		return host + " could not read what it has installed; it tries again with its next report."
	}
	return ""
}
