package repo_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

const common = "modules/common.nix" // it has a change that is not staged

// healthy leaves oldbox, which does not evaluate, out of the flake: checks pass.
func healthy(t *testing.T) {
	t.Helper()
	from := "../../../core/testdata/fleet"
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "discover.json")
	b, err := os.ReadFile(file)
	if err == nil {
		err = os.WriteFile(file, []byte(strings.Replace(string(b), `"oldbox", `, "", 1)), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NIXMGR_FAKE_FIXTURES", dir)
}

// status is the state of the server's working copy.
func status(c *tuitest.Console) core.Status {
	c.T.Helper()
	st, err := c.Svc.Status(c.T.Context())
	if err != nil {
		c.T.Fatal(err)
	}
	return st
}

// files says which files differ from the last commit, with git's letters for
// what is staged and what is not.
func files(c *tuitest.Console) string {
	c.T.Helper()
	var out []string
	for _, f := range status(c).Files {
		out = append(out, fmt.Sprintf("%s:%s/%s", f.Path, f.Staged, f.Unstaged))
	}
	return strings.Join(out, " ")
}

// head is the last commit.
func head(c *tuitest.Console) core.CommitInfo {
	c.T.Helper()
	info, err := c.Svc.CommitInfo(c.T.Context(), "HEAD")
	if err != nil {
		c.T.Fatal(err)
	}
	return info
}

// write changes a file of the working copy behind the console's back.
func write(c *tuitest.Console, path, text string) {
	c.T.Helper()
	_, hash, err := c.Svc.Read(path)
	if err != nil {
		hash = ""
	}
	if _, err := c.Svc.Write(path, text, hash); err != nil {
		c.T.Fatal(err)
	}
}
