package repo

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
)

// patch writes a patch as text: @first line, then the lines with their marks.
func patch(f logic.PatchFile) string {
	marks := map[string]string{"ctx": " ", "add": "+", "del": "-"}
	var out []string
	for _, h := range f.Hunks {
		out = append(out, fmt.Sprintf("@%d", h.Start))
		for _, l := range h.Lines {
			out = append(out, marks[l.Kind]+l.Text)
		}
	}
	return strings.Join(out, "|")
}

func TestCompareTexts(t *testing.T) {
	long := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n17\n18\n19\n20\n"
	swap := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(long) }
	for _, c := range []struct{ name, old, now, want string }{
		{"the same", long, long, ""},
		{"both empty", "", "", ""},
		{"a new file", "", "a\nb\n", "@1|+a|+b"},
		{"an emptied file", "a\nb\n", "", "@1|-a|-b"},
		{"the last line", "a\nb\n", "a\nc\n", "@1| a|-b|+c"},
		{"in the middle", long, swap("\n10\n", "\nten\n"), "@7| 7| 8| 9|-10|+ten| 11| 12| 13"},
		{"two near changes in one part", long, swap("\n5\n", "\n", "\n11\n", "\n11\n11b\n"), "@2| 2| 3| 4|-5| 6| 7| 8| 9| 10| 11|+11b| 12| 13| 14"},
		{"two far changes in two parts", long, swap("1\n2\n", "2\n", "\n15\n", "\nx\n"), "@1|-1| 2| 3| 4|@11| 12| 13| 14|-15|+x| 16| 17| 18"},
		{"moved lines", "a\nb\nc\nd\n", "c\nd\na\nb\n", "@1|-a|-b| c| d|+a|+b"},
	} {
		if got := patch(compareTexts("x", c.old, c.now)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	f := compareTexts("x", "a\nb\nc\n", "a\nc\nd\ne\n")
	if f.Adds != 2 || f.Dels != 1 {
		t.Errorf("+%d −%d", f.Adds, f.Dels)
	}

	// Too much to compare line by line: replaced as a whole.
	big := func(s string) string { return "same\n" + strings.Repeat(s+"\n", 5000) }
	if f := compareTexts("x", big("a"), big("b")); f.Adds != 5000 || f.Dels != 5000 || len(f.Hunks) != 1 {
		t.Errorf("a big change: +%d −%d in %d parts", f.Adds, f.Dels, len(f.Hunks))
	}
}

func TestNumber(t *testing.T) {
	text := strings.Repeat("x\n", 8) + "\tlong words here\nlast"
	rows := number(text, 14)
	var got []string
	for _, r := range rows[8:] {
		got = append(got, strings.TrimRight(r.String(), " "))
	}
	if strings.Join(got, "|") != " 9    long|    words here|10  last" {
		t.Errorf("%q", got)
	}
}

func TestNeed(t *testing.T) {
	for _, c := range []struct {
		staged                  int
		checked, light, message bool
		want                    string
	}{
		{0, true, true, true, "Tick the files to commit."},
		{1, false, false, true, "The staged files need a passing check."},
		{1, true, false, false, "Write a commit message."},
		{1, false, true, false, "Write a commit message."},
		{1, false, true, true, ""},
		{2, true, false, true, ""},
	} {
		if got := need(c.staged, c.checked, c.light, c.message); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestBothParts(t *testing.T) {
	diff := func(paths ...string) string {
		out := ""
		for _, p := range paths {
			out += "diff --git a/" + p + " b/" + p + "\n--- a/" + p + "\n+++ b/" + p + "\n@@ -1 +1 @@\n-a\n+b\n"
		}
		return out
	}
	var got []string
	for _, f := range bothParts(diff("c", "b"), diff("b", "a")) {
		got = append(got, f.Path+":"+f.Tag)
	}
	if strings.Join(got, " ") != "a: b:Staged part b:Unstaged part c:" {
		t.Error(got)
	}
}
