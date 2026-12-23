package repo_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func TestStageUnstageAndDiscard(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("changes")
	c.Has("1 changed file, 0 staged · +1 −1 lines", "Nothing staged yet.", "Tick the files to commit.", "┆ Run checks ┆",
		"[ ] common.nix modules", "The changed files do not change what any machine runs.", `−   time.timeZone = "Europe/Madrid";`)

	c.TapNth("[ ]", 1) // the file's own box
	if got := files(c); got != common+":M/" {
		t.Fatalf("staged: %q", got)
	}
	c.Has("1 changed file, 1 staged", "The staged files need a passing check.", "┆ Discard all… ┆")
	c.TapNth("[x]", 1)
	c.Has("1 changed file, 0 staged")

	// A file with a staged and an unstaged change has two parts.
	c.Tap("[ ] Files")
	write(c, common, "{ }\n")
	write(c, "new.nix", "{ }\n")
	c.Tap("[ Refresh ]")
	c.Has("[-] common.nix", "[ ] new.nix", "[-] Files 2 · 1 staged", "Staged part", "Unstaged part")

	c.Tap("↶") // the first file's
	c.Has("Discard the unstaged changes in "+common+"? New files are", "deleted. This cannot be undone.")
	c.Press("enter") // Cancel has the focus
	if c.File(common) != "{ }\n" {
		t.Fatal("discarded without a yes")
	}
	c.Tap("↶")
	c.Tap("[! Discard ]")
	if got := c.File(common); !strings.Contains(got, "London") {
		t.Fatalf("what is staged is gone too: %s", got)
	}
	c.Has("[x] common.nix", "[ ] new.nix")

	c.Tap("[-] Files") // stages the rest
	c.Has("[x] Files 2 · 2 staged")
	c.Tap("[x] Files")
	c.Has("[ ] Files 2 · 0 staged")
	c.Tap("[ Discard all… ]")
	c.Has("all 2 files with unstaged changes")
	c.Tap("[! Discard ]")
	c.Has("The working copy matches the last commit.", "No machine changes.", "No file differs from the last commit.",
		"Nothing to commit: the working copy", "Last commit: Install rclone on homeserver")
	if files(c) != "" || c.File("new.nix") != "" {
		t.Error("something is left in the working copy")
	}
	c.Tap("Install rclone on homeserver")
	c.Has("λ History", "[! Revert this commit ]")
}

func TestPickingAFileGoesToItsChanges(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 140, 40)
	c.Go("changes")
	write(c, "a.nix", strings.Repeat("1\n", 120))
	c.Tap("[ Refresh ]")
	c.Lacks("Europe/London")
	c.Tap("common.nix modules")
	c.Has("Europe/London", "Fold or unfold "+common)
	c.Press("up") // the text between two files is scrolled through, not jumped over
	c.Has("Fold or unfold " + common)
	c.Press("enter")
	c.Has("lines folded")
	c.Press("enter")

	write(c, common, "{ later = 1; }\n")
	c.Tap("[ Refresh ]")
	c.Tap("common.nix modules")
	c.Has("+ { later = 1; }")
	c.Lacks("Europe/London")
	c.App.Update(tea.WindowSizeMsg{Width: 110, Height: 40}) // one column, laid out again
	c.Tap("common.nix modules")
	c.Has("+ { later = 1; }")
	for _, l := range strings.Split(c.Screen(), "\n") {
		if n := ansi.StringWidth(l); n > 110 {
			t.Fatalf("a row is %d cells wide: %s", n, l)
		}
	}
}

func TestCommitWithoutChecks(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go("changes")
	c.Tap("[ ] Files")
	c.Has("▲ Not checked yet: run the checks before", "┆ Commit 1 file ┆")
	c.Lacks("Commit without checks…")
	c.Tap("What changes, and why")
	c.Type("Move to London\n\nThe server moved.")
	c.Press("ctrl+s") // a check is missing
	if c.Called("POST /api/commit") != 0 {
		t.Fatal("committed without a check")
	}
	c.Tap("Commit without checks…")
	c.Has("Commit without checks?")
	c.Press("enter") // the harmless answer has the focus
	if c.Called("POST /api/commit") != 0 {
		t.Fatal("committed after Cancel")
	}
	c.Tap("Commit without checks…")
	c.Tap("[! Commit without checks ]")
	if got := head(c).Message; !strings.HasPrefix(got, "Move to London\n\nThe server moved.\n") {
		t.Fatalf("committed as %q", got)
	}
	c.Has("Committed", " · Move to London", "The working copy matches the last commit.", "What changes, and why")
	c.Tap("[ View in History ]")
	c.Has("λ History", "The server moved.")
}

func TestChecksThenCommit(t *testing.T) {
	healthy(t)
	c := tuitest.New(t)
	c.Go("changes")
	c.Tap("[ ] Files")
	c.Tap(" Checks ")
	c.Has("is not checked.", "Also dry-build", "[ ] nixos  homeserver", "[ ] home   pablo@laptop", "No jobs yet.")
	c.Tap("[ All ]")
	c.Has("[x] nixos  homeserver", "[x] home   pablo@laptop", "4 more configuration(s)")
	c.Tap("[ None ]")
	c.Lacks("[x]", "more configuration(s)")
	c.Tap("[ ] nixos  pi")
	c.Tap("Check staged changes")
	c.Wait("● passed    Checks")
	c.Has("[ ‹ Back to the changes ]", "also dry-built:", "nixosConfigurations.pi", "Evaluated only, not built here", "Staged tree", "check, and evaluated every machine")
	c.Tap("Back to the changes")
	c.Has("▌ ON THE MACHINES")
	c.Tap("● passed    Checks") // the list opens it again
	c.Has("Back to the changes")
	c.Tap("Back to the changes")

	c.Tap(" Commit 1 ")
	c.Has("✓ Checks passed: evaluated every machine", "Write a commit message.")
	c.Tap("What changes, and why")
	c.Type("Move to London")
	c.Press("ctrl+s")
	if got := head(c).Message; !strings.HasPrefix(got, "Move to London\n") {
		t.Fatalf("the last commit is %q", got)
	}
	var kept []string
	c.App.Pref("targets", &kept)
	if len(kept) != 1 || !strings.Contains(kept[0], "pi") {
		t.Errorf("kept targets: %q", kept)
	}
}

func TestAFailedCheckAndALinkToACommitsCheck(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t) // oldbox does not evaluate
	c.Go("changes")
	c.Tap("[ ] Files")
	c.Tap("[ Run checks ]")
	c.Wait("✖ failed    Checks")
	c.Has("Failed: oldbox")
	c.Tap("Back to the changes")
	c.Tap(" Commit 1 ")
	c.Has("✖ The checks failed.")
	c.Tap("Show the log")
	c.Has("Failed: oldbox")

	sha := head(c).SHA
	c.Go("changes?check=" + sha) // none of it yet: the list
	c.Has("Recent jobs")
	id := ""
	c.Do(func(a *app.App) { id = a.StartJob(core.JobRequest{Kind: "check", Commit: sha}) })
	c.Wait("commit " + sha[:12])
	c.Has("· "+id, "Commit "+sha[:7])
	if got := c.App.Route.String(); got != "changes" {
		t.Errorf("the route is still %s", got)
	}
}

func TestLightMode(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	if err := c.Svc.Jobs.SetLight(true); err != nil {
		t.Fatal(err)
	}
	c.Do(func(a *app.App) { a.Start() })
	write(c, common, "{ a = ; }\n") // it does not parse
	c.Go("changes")
	c.Tap("[ ] Files")
	c.Has("Light mode: not checked here. Each")
	c.Lacks("need a passing check")
	c.Tap("What changes, and why")
	c.Type("Break it")
	c.Lacks("Commit without checks…")
	c.Tap("Commit 1 file")
	c.Has("does not parse", "syntax error", "Commit without checks…")
	c.Lacks("Commit failed")
	write(c, common, "{ }\n")
	c.Tap("[ Refresh ]")
	c.Tap("[-] Files")
	c.Tap("Commit 1 file")
	c.Has("Committed")
	c.Lacks("does not parse")
}

func TestARollbackGoesOnToThePush(t *testing.T) {
	healthy(t)
	c := tuitest.New(t)
	c.Go("changes")
	c.Tap("[ ] Files")
	c.Tap("[ Run checks ]")
	c.Wait("● passed    Checks")
	c.Do(func(a *app.App) {
		a.Draft = app.Draft{Message: "Roll back", PushTree: a.Status.StagedTree}
		a.Shown = ""
	})
	c.Tap(" Commit 1 ")
	c.Has("Roll back") // an action's message is in the box
	c.Tap("Commit 1 file")
	c.Has("Push main?", "The machines deploy what is pushed.")
	c.Press("esc")
	if c.Called("POST /api/push") != 0 {
		t.Error("pushed after Cancel")
	}
}

func TestTryOnAMachine(t *testing.T) {
	healthy(t)
	c := tuitest.New(t)
	c.Go("changes")
	c.Tap("[ ] Files")
	c.Tap("[ Run checks ]")
	c.Wait("● passed    Checks")
	c.Do(func(a *app.App) { a.LoadDeployments() }) // with the testing branches, known since the evaluation
	c.Tap("Back to the changes")
	c.Tap(" Commit 1 ")
	c.Has("Or first", "┆ Try on it ┆") // no message yet
	c.Tap("What changes, and why")
	c.Type("Move to London")
	c.Tap("homeserver ▾")
	c.Has("Machine to try on")
	c.Press("down", "down", "enter")
	c.Tap("[ Try on it ]")
	c.Has("Try on workstation?", "This commits the staged changes on testing-workstation")
	c.Press("esc")
	if status(c).Branch != "main" {
		t.Fatal("tried after Cancel")
	}
	c.Tap("Try on it")
	c.Press("enter")
	if got := status(c).Branch; got != "testing-workstation" {
		t.Fatalf("on branch %s", got)
	}
	c.Has("▌ TRYING ON WORKSTATION", "What is pushed to testing-workstation deploys on", "Pending, 2 behind")

	c.Tap("[ End the trial ]")
	c.Has("End the trial on workstation?")
	c.Press("esc")
	write(c, "new.nix", "{ }\n")
	c.Tap("[ Refresh ]")
	c.Wait("The changed files do not change what any machine runs.")
	c.Do(func(a *app.App) { a.LoadDeployments() }) // the server knows the testing branches of an evaluated tree only
	c.Has("┆ Promote to main ┆", "Commit or discard the changes first.")
	c.Tap("[ Discard all… ]")
	c.Tap("[! Discard ]")
	c.Tap("▐ Promote to main ▌")
	c.Has("Promote the trial on workstation to main?")
	c.Press("enter")
	if status(c).Branch != "main" || files(c) != common+":M/" {
		t.Error("the trial is not staged on main")
	}
	c.Lacks("TRYING ON")
	c.Has("Merge staged")
}

func TestChangesSayWhatWentWrong(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Svc.Jobs.Nix = "/nowhere/nix"
	c.Go("changes")
	c.Tap(" Checks ")
	c.Has("[ Retry ]", "Nothing staged. Checks run on the staged", "No such file or")
	n := c.Called("GET /api/targets")
	c.Tap("[ Retry ]")
	if c.Called("GET /api/targets") != n+1 {
		t.Error("Retry does not ask again")
	}
	c.Tap("Lock and update flake inputs")
	c.Has("λ Inputs")
}
