package logic

import (
	"strings"
	"testing"
)

func TestClassifyDiff(t *testing.T) {
	text := strings.Join([]string{
		"diff --git a/hosts/web.nix b/hosts/web.nix",
		"index 1111111..2222222 100644",
		"--- a/hosts/web.nix",
		"+++ b/hosts/web.nix",
		"@@ -1,4 +1,4 @@",
		" {",
		"-  services.nginx.enable = false;",
		"+  services.nginx.enable = true;",
		"--- not a header, a removed line",
		"+++ not a header, an added line",
		"",
		`\ No newline at end of file`,
		"diff --git a/new.nix b/new.nix",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/new.nix",
		"@@ -0,0 +1 @@",
		"+{ }",
		"",
	}, "\n")
	eq(t, pluck(ClassifyDiff(text), func(l DiffLine) string { return string(l.Kind) }), strings.Fields("file meta meta meta hunk ctx del add del add ctx meta file meta meta meta hunk add"))
	eq(t, len(ClassifyDiff("")), 0)
}
