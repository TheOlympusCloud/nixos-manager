package app

import (
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// Driver uses the console without a terminal, for the tests of the views.
type Driver struct {
	App    *App
	Copied string // the last text put on the clipboard
}

// Drive starts a console w by h cells. editor is what $EDITOR does to a file:
// it gets the path of the file it is to change.
func Drive(a *App, w, h int, editor func(file string) error) *Driver {
	d := &Driver{App: a}
	a.Still()
	a.toasts.stay = true
	a.send = func(msg tea.Msg) {
		switch m := msg.(type) {
		case clipMsg:
			d.Copied = string(m)
		case redrawMsg: // as a terminal: what changes within a frame is drawn once
			time.Sleep(10 * time.Millisecond)
		}
		a.Update(msg)
	}
	a.exec = func(cmd *exec.Cmd) error { return editor(cmd.Args[len(cmd.Args)-1]) }
	a.Update(tea.WindowSizeMsg{Width: w, Height: h})
	a.Init()()
	return d
}

// Do runs fn as an action and waits until everything it started has settled.
func (d *Driver) Do(fn func(a *App)) {
	d.App.mu.Lock()
	d.App.Go(func() { fn(d.App) })
	d.App.mu.Unlock()
	d.Settle()
}

// Settle waits until no action works any more; it says whether that happened.
func (d *Driver) Settle() bool {
	quiet := 0
	for range 6000 { // a minute: tests share the machine
		d.App.mu.Lock() // not while it draws, which may start something
		idle := d.App.busy.Load() == 0 && !d.App.dirty.Load()
		d.App.mu.Unlock()
		if idle {
			if quiet++; quiet > 3 {
				return true
			}
		} else {
			quiet = 0
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// Press presses keys, by their names: enter, ctrl+k, g.
func (d *Driver) Press(keys ...string) {
	for _, k := range keys {
		text := ""
		if len([]rune(k)) == 1 {
			text = k
		} else if k == "space" {
			text = " "
		}
		d.App.mu.Lock()
		d.App.key(k, text)
		d.App.paint()
		d.App.mu.Unlock()
		d.Settle()
	}
}

// Type types text into the focused field.
func (d *Driver) Type(text string) {
	d.App.Update(tea.PasteMsg{Content: text})
	d.Settle()
}

// Screen is what the console shows, without its colours.
func (d *Driver) Screen() string { return d.With(func(*App) {}) }

// With is the screen with a state that takes hours to come about: fn makes it,
// and no poll can take it away before it is drawn.
func (d *Driver) With(fn func(a *App)) string {
	d.App.mu.Lock()
	defer d.App.mu.Unlock()
	fn(d.App)
	d.App.paint()
	return ansi.Strip(ui.Screen(d.App.lines, d.App.size[0], d.App.theme))
}

// Colours is the screen as it goes to the terminal.
func (d *Driver) Colours() string {
	return d.App.View().Content
}

// Click clicks the nth place (from 0) on the screen that shows text; false when there is none.
func (d *Driver) Click(text string, nth int) bool {
	for y, line := range strings.Split(d.Screen(), "\n") {
		for from := 0; ; {
			i := strings.Index(line[from:], text)
			if i < 0 {
				break
			}
			if nth == 0 {
				d.App.Update(tea.MouseClickMsg{X: ansi.StringWidth(line[:from+i]) + min(1, len(text)-1), Y: y, Button: tea.MouseLeft})
				d.Settle()
				return true
			}
			nth--
			from += i + len(text)
		}
	}
	return false
}
