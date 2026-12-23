package app_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

func TestMain(m *testing.M) { tuitest.Main(m) }

// start is a console of a server that nobody logged in to yet.
func start(t *testing.T, c *tuitest.Console, address string) {
	t.Helper()
	a, err := tui.New(address, c.State)
	if err != nil {
		t.Fatal(err)
	}
	c.Driver = app.Drive(a, 140, 50, func(string) error { return nil })
	t.Cleanup(a.Close)
}

func TestLogin(t *testing.T) {
	t.Parallel()
	c := tuitest.Serve(t)
	start(t, c, c.URL)
	c.Wait("Password ›")
	c.Type("not it")
	c.Lacks("not it")
	c.Press("enter")
	c.Has("Wrong password.")
	for range "not it" {
		c.Press("backspace")
	}
	c.Type(tuitest.Password)
	c.Press("enter")
	c.Wait("3/4 OK")

	// The next start does not ask again; the state folder does not hold the password.
	start(t, c, c.URL)
	c.Wait("3/4 OK")
	if b, _ := os.ReadFile(filepath.Join(c.State, "session.json")); len(b) == 0 || strings.Contains(string(b), `"`+tuitest.Password+`"`) {
		t.Errorf("kept %s", b)
	}

	// A session the server ended leads back to the login, and after it to the same view.
	c.Go("health")
	c.Do(func(a *app.App) { a.API.Logout(); a.RefreshStatus() })
	c.Wait("Password ›")
	c.Type(tuitest.Password)
	c.Press("enter")
	c.Wait("NEEDS ATTENTION")

	c.Do((*app.App).LogOut)
	c.Has("Password ›")
	start(t, c, c.URL)
	c.Wait("Password ›")
}

// A server that goes away is said once, and the console goes on when it is back.
func TestOffline(t *testing.T) {
	t.Parallel()
	c := tuitest.Serve(t)
	to, _ := url.Parse(c.URL)
	proxy := httputil.NewSingleHostReverseProxy(to)
	var gone atomic.Bool
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gone.Load() {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	gone.Store(true)
	start(t, c, front.URL)
	c.Wait("Cannot reach " + front.URL)
	gone.Store(false)
	c.Wait("Password ›")
	c.Type(tuitest.Password)
	c.Press("enter")
	c.Wait("3/4 OK")

	gone.Store(true)
	c.Do((*app.App).RefreshStatus)
	c.Do((*app.App).RefreshTree)
	c.Wait("Trying again…")
	if n := strings.Count(c.Screen(), "✖ Cannot reach"); n > 2 { // the bottom line, and one message
		t.Errorf("said %d times:\n%s", n, c.Screen())
	}
	gone.Store(false)
	for i := 0; strings.Contains(c.Screen(), "Cannot reach"); i++ {
		if i > 1000 {
			t.Fatalf("it did not come back:\n%s", c.Screen())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Log out leaves the looks, and nothing that names a machine or a file.
func TestLogOutForgetsTheFleet(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Do(func(a *app.App) {
		a.SetTheme(ui.Print.Name)
		a.Selected = []string{"pi"}
		for _, name := range []string{"targets", "recent", "pkgTargets"} {
			a.SetPref(name, []string{"pi"})
		}
		a.LogOut()
	})
	b, err := os.ReadFile(filepath.Join(c.State, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "pi") || !strings.Contains(s, ui.Print.Name) {
		t.Errorf("after logging out it keeps %s", s)
	}
	if len(c.App.Selected) > 0 {
		t.Errorf("still picked: %v", c.App.Selected)
	}
}

// The console goes on reading the server while the editor is open: what someone
// else does to the file then is not what the edit was made from.
func TestARefreshWhileTheEditorIsOpen(t *testing.T) {
	t.Parallel()
	const file = "modules/common.nix"
	const theirs, mine = "{ } # theirs\n", "{ } # mine\n"
	open := func(t *testing.T, meanwhile func(c *tuitest.Console, hash string) error, edit func(text string) string) (*tuitest.Console, *app.File) {
		c := tuitest.New(t)
		c.Editor = func(_, text string) string {
			_, hash, err := c.Svc.Repo.Read(file)
			if err == nil {
				err = meanwhile(c, hash)
			}
			if err != nil {
				t.Error(err)
			}
			c.Meanwhile((*app.App).Refresh)
			return edit(text)
		}
		c.Do(func(a *app.App) { a.EditFile(file) })
		return c, c.App.OpenedFile(file)
	}
	write := func(c *tuitest.Console, hash string) error {
		_, err := c.Svc.Repo.Write(file, theirs, hash)
		return err
	}
	remove := func(c *tuitest.Console, _ string) error { return c.Svc.Delete(file) }
	change := func(string) string { return mine }
	leave := func(text string) string { return text }

	t.Run("changed, edited", func(t *testing.T) {
		t.Parallel()
		c, f := open(t, write, change)
		if f == nil || !f.Conflict || !f.Dirty || f.Text != mine {
			t.Fatalf("the file is %+v", f)
		}
		if got := c.File(file); got != theirs {
			t.Errorf("their edit became %q", got)
		}
		c.Has(file+" changed on disk", "● unsaved")
	})
	t.Run("deleted, edited", func(t *testing.T) {
		t.Parallel()
		c, f := open(t, remove, change)
		if f == nil || !f.Conflict || !f.Dirty || f.Text != mine {
			t.Fatalf("the file is %+v", f)
		}
		if _, _, err := c.Svc.Read(file); err == nil {
			t.Error("the deleted file is back")
		}
		c.Do(func(a *app.App) { a.SaveFile(f, true) })
		if got := c.File(file); got != mine {
			t.Errorf("overwritten, the file is %q", got)
		}
	})
	t.Run("changed, left as it was", func(t *testing.T) {
		t.Parallel()
		c, f := open(t, write, leave)
		if f == nil || f.Conflict || f.Dirty || f.Text != theirs {
			t.Fatalf("the file is %+v", f)
		}
		if got := c.File(file); got != theirs {
			t.Errorf("their edit became %q", got)
		}
	})
	t.Run("deleted, left as it was", func(t *testing.T) {
		t.Parallel()
		if _, f := open(t, remove, leave); f != nil {
			t.Fatalf("the deleted file is still open: %+v", f)
		}
	})
}

// The answer to a read that began before a save says what was there before it.
func TestAReadThatEndsAfterASave(t *testing.T) {
	t.Parallel()
	const file, mine = "modules/common.nix", "{ } # mine\n"
	c := tuitest.New(t)
	c.Do(func(a *app.App) { a.OpenFile(file) })
	f := c.App.OpenedFile(file)
	c.Late("GET /api/file", func() {
		c.Meanwhile(func(a *app.App) {
			f.Text, f.Dirty = mine, true
			a.SaveFile(f, false)
		})
	})
	c.Do((*app.App).SyncFiles)
	if f.Text != mine || f.Dirty || f.Conflict {
		t.Fatalf("the file is %+v", f)
	}
	c.Do(func(a *app.App) {
		f.Text, f.Dirty = mine+"# more\n", true
		a.SaveFile(f, false)
	})
	if got := c.File(file); f.Conflict || got != mine+"# more\n" {
		t.Errorf("the next save left %q, %+v", got, f)
	}
}

// The session ends while a file is in the editor: the edit stays, and no way
// out of the login drops it without asking.
func TestTheSessionEndsDuringAnEdit(t *testing.T) {
	t.Parallel()
	const file, mine = "modules/common.nix", "{ } # mine\n"
	const question = "Discard unsaved changes in " + file + "?"
	for name, quit := range map[string]func(c *tuitest.Console){
		"Quit":   func(c *tuitest.Console) { c.Tap(" Quit ") },
		"Ctrl+C": func(c *tuitest.Console) { c.Press("ctrl+c") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := tuitest.New(t)
			c.Go("code/" + file)
			c.Editor = func(string, string) string {
				c.Meanwhile(func(a *app.App) { a.API.Logout() })
				return mine
			}
			c.Press("e")
			c.Has("Password ›", "Not saved yet: "+file)
			for _, no := range []string{"enter", "esc"} { // Cancel has the focus
				quit(c)
				c.Has(question)
				c.Press(no)
				c.Lacks(question)
				c.Has("Password ›")
			}
			if name == "Quit" { // which has the focus now
				c.Press("shift+tab")
			}
			c.Type(tuitest.Password)
			c.Press("enter")
			c.Lacks("Password ›")
			c.Has("● unsaved")
			c.Press("ctrl+s")
			if got := c.File(file); got != mine {
				t.Errorf("the file is %q", got)
			}
		})
	}
}

// What the palette opens is what was picked, whatever its name has in it.
func TestPaletteNames(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.With(func(a *app.App) {
		h := &a.Model.Hosts[slices.IndexFunc(a.Model.Hosts, func(h core.Host) bool { return h.Name == a.Healthy()[0].Name })]
		h.Packages = append(h.Packages, core.Package{Name: "gtk+3"})
		h.Features = append(h.Features, core.Feature{Group: "programs", Name: "a&b"})
	})
	for name, view := range map[string]string{"gtk+3": "packages", "a&b": "services"} {
		c.Press("ctrl+k")
		c.Type(name)
		c.Press("enter")
		if r := c.App.Route; r.View != view || r.Query.Get("q") != name {
			t.Errorf("%s opened %s", name, r)
		}
	}
}

// A name in the window's title cannot end the title and go on as a command.
func TestWindowTitle(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	c.Go(app.MachineLink("pi\x1b]52;c;aGk=\a\u009c"))
	if got := c.App.View().WindowTitle; got != "nixos-manager · Machines › pi" {
		t.Errorf("the title is %q", got)
	}
}

// An editor that ends with an error leaves what it saved before that.
func TestAnEditorThatFails(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	const file = "modules/common.nix"
	before := c.File(file)
	c.Fails = errors.New("exit status 1")
	c.Editor = func(_, text string) string { return text }
	c.Go("code/" + file)
	c.Press("e")
	c.Has("Editing "+file+" failed", "exit status 1")
	c.Lacks("● unsaved", "is kept")

	c.Editor = func(_, text string) string { return text + "# mine\n" }
	c.Press("e")
	c.Has("is kept, but not saved.", "● unsaved")
	if got := c.File(file); got != before {
		t.Errorf("saved all the same: %q", got)
	}
	c.Press("ctrl+s")
	if got := c.File(file); got != before+"# mine\n" {
		t.Errorf("the file is %q", got)
	}
}

// Edits made in the editor are never lost: not to somebody else's, not by quitting.
func TestEditConflict(t *testing.T) {
	t.Parallel()
	c := tuitest.New(t)
	const file = "modules/common.nix"
	c.Editor = func(name, text string) string {
		if name != "common.nix" {
			t.Errorf("the editor got %s", name)
		}
		_, hash, err := c.Svc.Repo.Read(file)
		if err != nil {
			t.Error(err)
		}
		if _, err := c.Svc.Repo.Write(file, "{ } # theirs\n", hash); err != nil { // meanwhile, elsewhere
			t.Error(err)
		}
		return text + "# mine\n"
	}
	c.Do(func(a *app.App) { a.EditFile(file) })
	f := c.App.OpenedFile(file)
	if f == nil || !f.Conflict || !f.Dirty || !strings.Contains(f.Text, "# mine") {
		t.Fatalf("after a conflict the file is %+v", f)
	}
	if got := c.File(file); got != "{ } # theirs\n" {
		t.Errorf("their edit became %q", got)
	}

	c.Go("health")
	c.Press("q")
	c.Has("Discard unsaved changes in " + file + "?")
	c.Press("enter") // the harmless answer has the focus
	c.Lacks("Discard unsaved changes")

	c.Do(func(a *app.App) { a.SaveFile(f, true) })
	if got := c.File(file); !strings.Contains(got, "# mine") || f.Dirty || f.Conflict {
		t.Errorf("overwritten, the file is %q, %+v", got, f)
	}
}

func TestKeys(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 140, 50)
	c.Press("g", "a")
	c.Has("λ Health")
	c.Press("ctrl+k")
	c.Has("Search machines, packages, options, files, actions…")
	c.Type("worksta")
	c.Press("enter")
	c.Has("λ Machines › workstation")
	c.Press("alt+left")
	c.Has("λ Health")
	c.Press("?")
	c.Has("Move to the next control that way")
	c.Press("esc")
	c.Lacks("Move to the next control that way")

	// Typing on the results goes on in the field.
	c.Press("ctrl+k")
	c.Type("heal")
	c.Press("down", "x")
	c.Has("› healx")
	c.Press("esc")

	c.Press("ctrl+b")
	c.Lacks("Deployments  ")
	c.App.Version = "0000000"
	c.Do(func(a *app.App) { a.LoadSelfUpdate(false) })
	c.Has("▲ this program is 0000000, the server abc1234")
}

// The banner of an update goes on in the next row, and Esc does not reach what
// is under the login.
func TestNarrow(t *testing.T) {
	t.Parallel()
	c := tuitest.NewSized(t, 90, 30)
	c.HasWith(func(a *app.App) {
		a.Updating.Status = &core.SelfUpdateStatus{Version: "5345632", Behind: 1, Installs: true, Run: &core.SelfUpdateRun{State: "building"}}
	}, "Updating nixos-manager:", "at the end.", "Log")
	for _, row := range strings.Split(c.With(func(a *app.App) {
		a.Updating.Status = nil
		a.Overview.Machines[0].Progress = &core.Progress{Percent: 20}
	}), "\n") {
		if rail, _, _ := strings.Cut(strings.TrimPrefix(row, "│"), "│"); strings.Contains(rail, "…") {
			t.Errorf("the rail is cut: %s", row)
		}
	}

	c.Press("?")
	c.Has("Move to the next control that way")
	c.Do(func(a *app.App) { a.NeedLogin = true })
	c.Press("esc")
	c.Do(func(a *app.App) { a.NeedLogin = false })
	c.Has("Move to the next control that way")
}
