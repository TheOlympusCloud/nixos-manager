package logic

import (
	"regexp"
	"strconv"
	"strings"
)

// A git diff split into files and hunks, without the plumbing lines (index, modes, ---/+++).

// FileStatus is what a patch does to a file: added, deleted, modified or renamed.
type FileStatus string

// PatchLine is a line of a hunk; Kind is add, del, ctx or note. Old and New are
// its line numbers, 0 where it has none.
type PatchLine struct {
	Kind, Text string
	Old, New   int
}

// Hunk is one changed stretch of a file.
type Hunk struct {
	Start   int
	Context string
	Lines   []PatchLine
}

// PatchFile is one file of a patch.
type PatchFile struct {
	Path, From string
	Status     FileStatus
	Binary     bool
	Hunks      []Hunk
	Adds, Dels int
}

// StatusWord names each status.
var StatusWord = map[FileStatus]string{"added": "New", "deleted": "Deleted", "modified": "Edited", "renamed": "Renamed"}

var (
	patchEscape = regexp.MustCompile(`\\(.)`)
	patchSide   = regexp.MustCompile(`^[ab]/`)
	patchName   = regexp.MustCompile(` b/(.*)$`)
	patchQuoted = regexp.MustCompile(` "b/(.*)"$`)
	patchRange  = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$`)
)

// patchPath turns `"a/x y"` or a/x into x (git quotes paths with unusual characters).
func patchPath(p string) string {
	s := strings.TrimSpace(p)
	if len(s) > 1 && strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		s = patchEscape.ReplaceAllString(s[1:len(s)-1], "$1")
	}
	return patchSide.ReplaceAllString(s, "")
}

// ParsePatch splits a git diff into its files.
func ParsePatch(text string) []PatchFile {
	var files []PatchFile
	var f *PatchFile
	var h *Hunk
	oldNo, newNo := 0, 0
	for line := range strings.SplitSeq(text, "\n") {
		if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
			path := rest
			if m := patchName.FindStringSubmatch(line); m != nil {
				path = patchPath(m[1])
			} else if m := patchQuoted.FindStringSubmatch(line); m != nil {
				path = patchPath(m[1])
			}
			files = append(files, PatchFile{Path: path, Status: "modified"})
			f, h = &files[len(files)-1], nil
			continue
		}
		if f == nil {
			continue
		}
		if h == nil || line == "" || !strings.ContainsRune(`-+ \`, rune(line[0])) {
			// Header lines of the file (before the first hunk, or between hunks).
			switch {
			case strings.HasPrefix(line, "new file mode"):
				f.Status = "added"
			case strings.HasPrefix(line, "deleted file mode"):
				f.Status = "deleted"
			case strings.HasPrefix(line, "rename from "):
				f.From, f.Status = patchPath(line[12:]), "renamed"
			case strings.HasPrefix(line, "rename to "):
				f.Path = patchPath(line[10:])
			case strings.HasPrefix(line, "+++ ") && line != "+++ /dev/null":
				f.Path = patchPath(line[4:])
			case strings.HasPrefix(line, "Binary files") || line == "GIT binary patch":
				f.Binary = true
			case strings.HasPrefix(line, "@@"):
				context := ""
				oldNo, newNo = 0, 0
				if m := patchRange.FindStringSubmatch(line); m != nil {
					oldNo, _ = strconv.Atoi(m[1])
					newNo, _ = strconv.Atoi(m[2])
					context = m[3]
				}
				f.Hunks = append(f.Hunks, Hunk{Start: newNo, Context: context})
				h = &f.Hunks[len(f.Hunks)-1]
			}
			continue
		}
		switch rest := line[1:]; line[0] {
		case '+':
			h.Lines = append(h.Lines, PatchLine{Kind: "add", Text: rest, New: newNo})
			newNo++
			f.Adds++
		case '-':
			h.Lines = append(h.Lines, PatchLine{Kind: "del", Text: rest, Old: oldNo})
			oldNo++
			f.Dels++
		case ' ':
			h.Lines = append(h.Lines, PatchLine{Kind: "ctx", Text: rest, Old: oldNo, New: newNo})
			oldNo++
			newNo++
		default:
			h.Lines = append(h.Lines, PatchLine{Kind: "note", Text: strings.TrimSpace(rest)})
		}
	}
	return files
}

// PatchLines counts the lines of a file's hunks.
func PatchLines(f PatchFile) int {
	n := 0
	for _, h := range f.Hunks {
		n += len(h.Lines)
	}
	return n
}
