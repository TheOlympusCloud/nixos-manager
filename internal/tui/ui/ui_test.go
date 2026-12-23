package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"unicode/utf8"
)

func plain(lines []Line) string {
	var out []string
	for _, l := range lines {
		out = append(out, strings.TrimRight(l.String(), " "))
	}
	return strings.Join(out, "\n")
}

func draw(l *Layer, w, h int, fn func(*Doc)) string {
	return plain(l.Draw(w, h, false, &Pen{Still: true}, fn))
}

func TestCleanLeavesNoControlCharacters(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                      "plain",
		"\x1b[31mred\x1b[0m":         "red",
		"\x1b]52;c;ZXZpbA==\x07copy": "copy", // writes the clipboard
		"\x1b]0;title\x1b\\x":        "x",
		"a\tb":                       "a  b",
		"back\b\rspace":              "backspace",
		"\u009b31mC1":                "31mC1",
		"abc\u202egnp.exe":           "abcgnp.exe", // right-to-left override
		"é 世界 ◐":                     "é 世界 ◐",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
	screen := Screen([]Line{L("log: \x1b[2J\x1b]52;c;eA==\x07end")}, 20, Night)
	if strings.Contains(screen, "[2J") || strings.Contains(screen, "]52") {
		t.Errorf("an escape sequence reached the screen: %q", screen)
	}
}

func TestLineFitsItsCells(t *testing.T) {
	l := L("ab", Strong("世界"), "cd")
	if got := l.Cut(5).String(); got != "ab世…" {
		t.Errorf("Cut(5) = %q", got)
	}
	for w := range 10 {
		if got := l.Pad(w).Width(); got != w {
			t.Errorf("Pad(%d) is %d cells wide", w, got)
		}
		if got := l.take(w, Style{}).Width(); got != w {
			t.Errorf("take(%d) is %d cells wide", w, got)
		}
	}
	if got := l.Skip(3).String(); got != " 界cd" { // half of 世 is a space
		t.Errorf("Skip(3) = %q", got)
	}
}

// The short way of Width agrees with the long one.
func TestWidth(t *testing.T) {
	for r := '─'; r <= '▟'; r++ {
		if s := "a" + string(r) + "b"; Width(s) != ansi.StringWidth(s) {
			t.Errorf("%q is %d cells, not %d", s, ansi.StringWidth(s), Width(s))
		}
	}
	for s, want := range map[string]int{"": 0, "ab c": 4, "──╮": 3, "日本": 4, "─日": 3, "e\u0301─": 2, "\x1b[31m─": 1} {
		if got := Width(s); got != want {
			t.Errorf("Width(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestWrap(t *testing.T) {
	var got []string
	for _, r := range L("The machines deploy ", Code("nixos-configuration.nix"), " now").Wrap(12, "  ") {
		got = append(got, r.String())
		if r.Width() > 12 {
			t.Errorf("%q is wider than 12 cells", r.String())
		}
	}
	want := []string{"The machines", "  deploy", "  nixos-conf", "  iguration.", "  nix now"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFrameHoldsItsContent(t *testing.T) {
	got := draw(&Layer{}, 24, 6, func(d *Doc) {
		d.Frame(Frame{Title: "hades", Tag: "ok"}, func(d *Doc) { d.Line("up to date with main and more") })
	})
	want := "╭─ hades ─────── ok ─╮\n│ up to date with m… │\n╰────────────────────╯\n\n\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestFocusMovesAndActs(t *testing.T) {
	did := ""
	page := func(d *Doc) {
		d.Flow(Button("Pull", func() { did = "pull" }), Button("Push", func() { did = "push" }), Button("No", nil).Off(true))
		d.Columns(0,
			Col{Share: 1, Draw: func(d *Doc) { d.Row(Row{Key: "a", Text: L("a"), Do: func() { did = "a" }}) }},
			Col{Share: 1, Draw: func(d *Doc) { d.Row(Row{Key: "b", Text: L("b"), Do: func() { did = "b" }}) }})
	}
	l := &Layer{}
	press := func(keys ...string) string {
		did = ""
		for _, k := range keys {
			do, _ := l.Key(k, "")
			if do != nil {
				do()
			}
			draw(l, 40, 10, page)
		}
		return did
	}
	draw(l, 40, 10, page)
	for _, tt := range []struct {
		keys []string
		want string
	}{
		{[]string{"tab", "enter"}, "pull"},
		{[]string{"right", "enter"}, "push"},
		{[]string{"right", "enter"}, "b"}, // the disabled button is passed over
		{[]string{"left", "space"}, "a"},
		{[]string{"up", "enter"}, "pull"},
		{[]string{"shift+tab", "enter"}, "b"}, // round the end
	} {
		if got := press(tt.keys...); got != tt.want {
			t.Errorf("%v did %q, want %q (focus %s)", tt.keys, got, tt.want, l.Focus)
		}
	}
	if do := l.Click(2, 0); do == nil {
		t.Error("a click on Pull does nothing")
	} else if do(); did != "pull" {
		t.Errorf("a click on Pull did %q", did)
	}
}

func TestFocusStaysNearARowThatIsGone(t *testing.T) {
	rows := []string{"a", "b", "c"}
	page := func(d *Doc) {
		for _, r := range rows {
			d.Row(Row{Key: r, Text: L(r), Do: func() {}})
		}
	}
	l := &Layer{Focus: "/b"}
	draw(l, 20, 5, page)
	rows = []string{"a", "c"}
	draw(l, 20, 5, page)
	if l.Focus != "/c" {
		t.Errorf("the focus went to %q, want the row now in its place", l.Focus)
	}
}

// A button is off while it works; pressing it again must not press another one.
func TestFocusComesBack(t *testing.T) {
	busy := false
	page := func(d *Doc) {
		d.Flow(Button("Delete", func() {}), Button("Test", func() {}).Off(busy), Button("Other", func() {}))
	}
	work := func(l *Layer, during func()) string {
		busy = true
		draw(l, 40, 5, page)
		during()
		draw(l, 40, 5, page)
		busy = false
		draw(l, 40, 5, page)
		return l.Focus
	}
	l := &Layer{Focus: "/Test"}
	draw(l, 40, 5, page)
	if got := work(l, func() {}); got != "/Test" {
		t.Errorf("the focus stayed on %q", got)
	}
	if got := work(l, func() { l.Key("left", "") }); got == "/Test" {
		t.Error("the focus left the control the user moved it to")
	}
}

func TestLongPageScrollsToTheFocus(t *testing.T) {
	page := func(d *Doc) {
		d.Line("top")
		for i := range 50 {
			d.Row(Row{Key: itoa(i), Text: L("row " + itoa(i)), Do: func() {}})
		}
	}
	l := &Layer{Focus: "/0"}
	draw(l, 20, 10, page)
	for range 30 {
		l.Key("down", "")
		draw(l, 20, 10, page)
	}
	if s := draw(l, 20, 10, page); !strings.Contains(s, "row 30") || strings.Contains(s, "top") {
		t.Errorf("row 30 is not on screen:\n%s", s)
	}
	l.Key("end", "")
	if s := draw(l, 20, 10, page); !strings.Contains(s, "row 49") || l.Focus != "/40" {
		t.Errorf("end shows (focus %s)\n%s", l.Focus, s)
	}
}

func TestALogSticksToItsEnd(t *testing.T) {
	n := 20
	page := func(d *Doc) {
		d.Scroll("log", 5, true, func(d *Doc) {
			for i := range n {
				d.Line("line " + itoa(i))
			}
		})
	}
	l := &Layer{}
	if s := draw(l, 30, 10, page); !strings.Contains(s, "line 19") {
		t.Errorf("opens at\n%s", s)
	}
	n = 30
	if s := draw(l, 30, 10, page); !strings.Contains(s, "line 29") {
		t.Errorf("does not follow what is added:\n%s", s)
	}
	l.Key("tab", "")
	l.Key("up", "")
	draw(l, 30, 10, page)
	n = 40
	if s := draw(l, 30, 10, page); !strings.Contains(s, "line 24") || strings.Contains(s, "line 39") {
		t.Errorf("scrolled up, it moves away:\n%s", s)
	}
}

func TestInputEdits(t *testing.T) {
	in := NewInput("hello world")
	page := func(d *Doc) { d.Flow(Field{In: in, Name: "f", W: 8}.Ctl()) }
	l := &Layer{Focus: "/f"}
	draw(l, 20, 3, page)
	keys := func(ks ...string) {
		for _, k := range ks {
			text := k
			if k == "space" {
				text = " "
			} else if utf8.RuneCountInString(k) > 1 {
				text = ""
			}
			l.Key(k, text)
		}
	}
	keys("ctrl+w", "x", "space", "é", "left", "backspace", "home", "delete")
	if got := in.Text(); got != "ello xé" {
		t.Errorf("got %q", got)
	}
	l.Paste("two\nlines\x1b[31m")
	if got := in.Text(); strings.ContainsAny(got, "\n\x1b") {
		t.Errorf("a pasted line break or escape stayed in %q", got)
	}
	in.Set("secret")
	in.Secret = true
	if s := draw(l, 20, 3, page); strings.Contains(s, "s") || !strings.Contains(s, "••••••") {
		t.Errorf("a secret field shows %q", s)
	}
}

func TestLongTextField(t *testing.T) {
	in := &Input{Multi: true}
	page := func(d *Doc) { d.Flow(Field{In: in, Name: "m", W: 10, Rows: 3}.Ctl()) }
	l := &Layer{Focus: "/m"}
	draw(l, 20, 5, page)
	l.Paste("one\ntwo\nthree\nfour")
	if s := draw(l, 20, 5, page); strings.Contains(s, "one") || !strings.Contains(s, "four") {
		t.Errorf("the cursor's row is not shown:\n%s", s)
	}
	l.Key("up", "")
	l.Key("up", "")
	l.Key("x", "x")
	if got := in.Text(); got != "one\ntwox\nthree\nfour" {
		t.Errorf("got %q", got)
	}
}

func TestPixels(t *testing.T) {
	if got := strings.Join(Pixels("Hi"), "\n"); got != "█ █ ▀█▀ \n█▀█  █  \n▀ ▀ ▀▀▀ " {
		t.Errorf("got\n%s", got)
	}
}

func TestArrowsScrollThroughWhatIsBetweenControls(t *testing.T) {
	l := &Layer{}
	text := func(d *Doc) {
		d.Flow(Link("first", nil))
		for range 20 {
			d.Text("text")
		}
		d.Flow(Link("second", nil))
		for range 20 {
			d.Text("text")
		}
	}
	show := func() string {
		return draw(l, 20, 8, func(d *Doc) { d.Scroll("page", 8, false, text) })
	}
	show()
	l.Go("first")
	presses := 0
	for ; !strings.HasSuffix(l.Focus, "second") && presses < 20; presses++ {
		l.Key("down", "")
		show()
	}
	if presses < 4 || presses > 7 { // 14 rows, 3 at a time
		t.Errorf("the second control got the focus after %d presses", presses)
	}
	before := l.Off["/page"]
	l.Key("down", "") // there is no control below: the text there is read
	show()
	if l.Off["/page"] <= before || !strings.HasSuffix(l.Focus, "second") {
		t.Errorf("no way down: at %v, focus %s", l.Off, l.Focus)
	}
}

func TestNextWaitsForItsControl(t *testing.T) {
	l := &Layer{}
	there := false
	show := func() string {
		return draw(l, 20, 5, func(d *Doc) {
			d.Scroll("page", 5, false, func(d *Doc) {
				d.Flow(Link("top", nil))
				if there {
					for range 6 {
						d.Text("text")
					}
					d.Flow(Link("part", nil).Name("file:a"))
					for range 6 {
						d.Text("its text")
					}
				}
			})
		})
	}
	l.Next("file:a")
	show()
	there = true
	if got := show(); !strings.HasPrefix(got, "part ") || !strings.HasSuffix(l.Focus, "file:a") {
		t.Errorf("not at the top, focus %s:\n%s", l.Focus, got)
	}
	l.Key("up", "")
	if show(); strings.HasSuffix(l.Focus, "file:a") && l.Off["/page"] == 7 {
		t.Error("it holds the focus")
	}
}

func TestEnterStartsOnTheOpenTab(t *testing.T) {
	l := &Layer{}
	l.Enter("/page/", "")
	draw(l, 40, 10, func(d *Doc) {
		d.In("page", func() {
			d.Flow(Button("First", func() {}))
			d.Tabs([]Tab{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}, "b", func(string) {})
		})
	})
	if !strings.HasSuffix(l.Focus, "tab:b") {
		t.Errorf("starts on %s", l.Focus)
	}
}
