package repo

import (
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// number is a text's lines, each after its number, w cells wide.
func number(text string, w int) []ui.Line {
	lines := splitLines(text)
	n := len(strconv.Itoa(len(lines)))
	var out []ui.Line
	for i, l := range lines {
		no := strconv.Itoa(i + 1)
		row := ui.L(ui.Faint(strings.Repeat(" ", n-len(no))+no+"  "), strings.ReplaceAll(l, "\t", "  "))
		out = append(out, row.Wrap(w, strings.Repeat(" ", n+2))...)
	}
	return out
}

const around = 3 // unchanged lines shown before and after a change

// compareTexts is how a file's text now differs from an older one, as a patch.
func compareTexts(path, old, now string) logic.PatchFile {
	f := logic.PatchFile{Path: path, Status: "modified"}
	var all []logic.PatchLine
	for _, l := range lineDiff(splitLines(old), splitLines(now)) {
		all = append(all, l)
		switch l.Kind {
		case "add":
			f.Adds++
		case "del":
			f.Dels++
		}
	}
	to := 0 // where the last hunk ended
	for i, l := range all {
		if l.Kind == "ctx" || i < to {
			continue
		}
		from, last := max(to, i-around), i
		for j := i; j < len(all) && j <= last+2*around+1; j++ {
			if all[j].Kind != "ctx" {
				last = j
			}
		}
		to = min(len(all), last+around+1)
		h := logic.Hunk{Lines: all[from:to]}
		for _, l := range h.Lines { // the first line that is there now
			if h.Start == 0 {
				h.Start = l.New
			}
		}
		if h.Start == 0 {
			h.Start = h.Lines[0].Old
		}
		f.Hunks = append(f.Hunks, h)
	}
	return f
}

// lineDiff is a and b in one list, by the longest common subsequence of what is
// between their equal starts and ends.
func lineDiff(a, b []string) []logic.PatchLine {
	head, tail := 0, 0
	for head < min(len(a), len(b)) && a[head] == b[head] {
		head++
	}
	for tail < min(len(a), len(b))-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	x, y := a[head:len(a)-tail], b[head:len(b)-tail]
	// shortcut: a middle of more than 16 million pairs of lines counts as replaced as a whole; a linear-space diff when files get that long.
	common := make([][]int32, len(x)+1)
	if len(x)*len(y) > 16<<20 {
		common = nil
	}
	for i := range common {
		common[i] = make([]int32, len(y)+1)
	}
	for i := len(x) - 1; i >= 0 && common != nil; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var out []logic.PatchLine
	i, j := 0, 0 // the next line of a and b
	same := func(n int) {
		for range n {
			out = append(out, logic.PatchLine{Kind: "ctx", Text: b[j], Old: i + 1, New: j + 1})
			i, j = i+1, j+1
		}
	}
	same(head)
	for i < len(a)-tail || j < len(b)-tail {
		m, n := i-head, j-head
		switch {
		case common != nil && m < len(x) && n < len(y) && x[m] == y[n]:
			same(1)
		case m < len(x) && (n == len(y) || common == nil || common[m+1][n] >= common[m][n+1]):
			out = append(out, logic.PatchLine{Kind: "del", Text: a[i], Old: i + 1})
			i++
		default:
			out = append(out, logic.PatchLine{Kind: "add", Text: b[j], New: j + 1})
			j++
		}
	}
	same(tail)
	return out
}
