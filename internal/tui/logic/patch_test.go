package logic

import (
	"fmt"
	"testing"
)

const testPatch = `diff --git a/README.md b/README.md
new file mode 100644
index 0000000..e2c07b6
--- /dev/null
+++ b/README.md
@@ -0,0 +1,2 @@
+# Fleet
+
diff --git a/hosts/pi/default.nix b/hosts/pi/default.nix
index 1111111..2222222 100644
--- a/hosts/pi/default.nix
+++ b/hosts/pi/default.nix
@@ -10,4 +10,4 @@ in
 {
--- not a header
+  services.jellyfin.enable = true;
 }
\ No newline at end of file
diff --git a/old.nix b/new.nix
similarity index 90%
rename from old.nix
rename to new.nix
diff --git a/gone.nix b/gone.nix
deleted file mode 100644
index 3333333..0000000
--- a/gone.nix
+++ /dev/null
@@ -1 +0,0 @@
-x
diff --git a/logo.png b/logo.png
Binary files a/logo.png and b/logo.png differ
`

func TestParsePatch(t *testing.T) {
	files := ParsePatch(testPatch)
	t.Run("splits files and drops the plumbing lines", func(t *testing.T) {
		eq(t, pluck(files, func(f PatchFile) string { return fmt.Sprint(f.Path, " ", f.Status) }), []string{
			"README.md added", "hosts/pi/default.nix modified", "new.nix renamed", "gone.nix deleted", "logo.png modified",
		})
		eq(t, files[2].From, "old.nix")
		eq(t, files[4].Binary, true)
		eq(t, pluck(files[0].Hunks[0].Lines, func(l PatchLine) string { return l.Text }), []string{"# Fleet", ""})
	})
	t.Run("numbers lines and counts additions and removals", func(t *testing.T) {
		pi := files[1]
		eq(t, pi.Hunks[0].Start, 10)
		eq(t, pi.Hunks[0].Context, "in")
		eq(t, pi.Hunks[0].Lines, []PatchLine{
			{Kind: "ctx", Text: "{", Old: 10, New: 10},
			{Kind: "del", Text: "-- not a header", Old: 11},
			{Kind: "add", Text: "  services.jellyfin.enable = true;", New: 11},
			{Kind: "ctx", Text: "}", Old: 12, New: 12},
			{Kind: "note", Text: "No newline at end of file"},
		})
		eq(t, []int{pi.Adds, pi.Dels, PatchLines(pi)}, []int{1, 1, 5})
	})
	t.Run("handles empty input", func(t *testing.T) { eq(t, len(ParsePatch("")), 0) })
}
