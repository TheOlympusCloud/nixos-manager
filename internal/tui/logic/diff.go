package logic

import "strings"

// DiffKind is what a line of a unified diff is.
type DiffKind string

// The kinds of diff lines.
const (
	DiffFile DiffKind = "file"
	DiffMeta DiffKind = "meta"
	DiffHunk DiffKind = "hunk"
	DiffAdd  DiffKind = "add"
	DiffDel  DiffKind = "del"
	DiffCtx  DiffKind = "ctx"
)

// DiffLine is a line with its kind.
type DiffLine struct {
	Kind DiffKind
	Text string
}

// ClassifyDiff classifies unified-diff lines for coloring. Header lines
// ("--- a/x") only count as headers outside a hunk, so a removed line that
// starts with "--" stays a removal.
func ClassifyDiff(text string) []DiffLine {
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	inHunk := false
	out := make([]DiffLine, len(lines))
	for i, line := range lines {
		var kind DiffKind
		switch {
		case strings.HasPrefix(line, "diff "):
			kind, inHunk = DiffFile, false
		case strings.HasPrefix(line, "@@"):
			kind, inHunk = DiffHunk, true
		case !inHunk:
			kind = DiffMeta
		case strings.HasPrefix(line, "+"):
			kind = DiffAdd
		case strings.HasPrefix(line, "-"):
			kind = DiffDel
		case strings.HasPrefix(line, " ") || line == "":
			kind = DiffCtx
		default:
			kind = DiffMeta // "\ No newline at end of file"
		}
		out[i] = DiffLine{kind, line}
	}
	return out
}
