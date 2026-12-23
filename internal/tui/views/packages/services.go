package packages

import (
	"slices"
	"strconv"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/options"
)

type servicesTab struct {
	*app.App
	name   string
	filter *ui.Input
	busy   string // the feature being changed
}

// ServicesTab is Services & programs on a machine's page.
func ServicesTab(a *app.App, host string) app.View {
	return &servicesTab{App: a, name: host, filter: &ui.Input{}}
}

// card is a service or program: an evaluated one, or a switch set here that
// the evaluation does not show (yet).
type card struct {
	core.Feature
	evaluated bool
}

func (c card) path() []string { return app.EnablePath(c.Group, c.Name) }

func (v *servicesTab) cards(h core.Host) []card {
	var out []card
	for _, f := range h.Features {
		out = append(out, card{f, true})
	}
	if m := v.Managed[h.Name]; m != nil {
		for _, f := range logic.ManagedFeatures(m.Settings) {
			if slices.ContainsFunc(h.Features, func(x core.Feature) bool { return x.Group == f.Group && x.Name == f.Name }) {
				continue
			}
			c := card{Feature: core.Feature{Group: f.Group, Name: f.Name}}
			if h.ManagedFile != nil {
				c.Files = []string{*h.ManagedFile}
			}
			out = append(out, c)
		}
	}
	return out
}

// byHand are the hand-written files that turn a card on.
func byHand(h core.Host, c card) []string {
	return slices.DeleteFunc(repoFiles(c.Files), func(f string) bool { return f == managedFile(h) })
}

// onlyHere says that it is evaluated as on only because of a value set here.
func onlyHere(h core.Host, c card) bool {
	return h.ManagedFile != nil && slices.Contains(c.Files, *h.ManagedFile) && len(byHand(h, c)) == 0
}

// on says how the switch stands: the value set here wins; one reset here goes
// off; otherwise it is the evaluation's.
func (v *servicesTab) on(h core.Host, c card) bool {
	if set, ok := v.ManagedValue(h.Name, c.path()); ok {
		if on, ok := set.(bool); ok {
			return on
		}
	}
	return c.evaluated && !(onlyHere(h, c) && v.Managed[h.Name] != nil)
}

func (v *servicesTab) Draw(d *ui.Doc) {
	host := v.Host(v.name)
	if host == nil || host.Error != "" { // the page says why
		return
	}
	h := *host
	editable := v.ManagedOf(h.Name) != nil && h.ManagedFile != nil
	cards := v.cards(h)
	q := strings.ToLower(v.filter.Trim())
	groups, shown, waits := map[string][]card{}, 0, false
	for _, c := range cards {
		waits = waits || v.on(h, c) != c.evaluated
		if strings.Contains(strings.ToLower(c.Name+" "+c.Description), q) {
			groups[c.Group] = append(groups[c.Group], c)
			shown++
		}
	}
	items := []any{ui.Paint(ui.Accent, "λ ›"), ui.Field{In: v.filter, Name: "filter", W: 32, Search: true, Hint: "Filter services and programs"}.Ctl()}
	if v.Computing && waits {
		items = append(items, ui.L(d.Spin(), " Re-evaluating "+h.Name))
	}
	if h.ManagedFile != nil {
		items = append(items, ui.ButtonAs(ui.Primary, "Add service or program", func() { v.browse("Add a service or program to "+h.Name, "", true) }).Off(!editable),
			ui.Button("Popular services", func() { v.catalog() }).Off(!editable))
	}
	d.Flow(items...)
	if h.ManagedFile == nil {
		d.Flow(append(append(words(h.Name+" is Code only:"), ui.Link("turn on editing", func() { v.Open(app.MachineLink(h.Name)) })), words("to switch services here.")...)...)
	}
	switch {
	case len(cards) == 0:
		how := "this app once editing is on"
		if h.ManagedFile != nil {
			how = "the Add button above"
		}
		d.Gap()
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Text(ui.Strong("No services or programs are enabled on " + h.Name + "."))
			d.Text(ui.Muted("Features show up here as soon as something turns them on: a hand-written module, a flake input, or " + how + "."))
		})
	case shown == 0:
		d.Gap()
		d.Text(ui.Muted("Nothing matches “" + v.filter.Text() + "”."))
	}
	for _, g := range logic.GroupOrder {
		cs := groups[g]
		if len(cs) == 0 {
			continue
		}
		d.Section(logic.GroupLabel[g], ui.Muted(strconv.Itoa(len(cs))))
		const low = 34
		d.Grid(low, max(len(cs), (d.W+2)/(low+2)), func(i int, d *ui.Doc) { // few cards are as wide as many
			if i < len(cs) {
				d.In(g+"."+cs[i].Name, func() { v.card(d, h, cs[i], editable) })
			}
		})
	}
}

func (v *servicesTab) card(d *ui.Doc, h core.Host, c card, editable bool) {
	on, id := v.on(h, c), c.Group+"."+c.Name
	f := ui.Frame{Title: c.Name, Lift: true, H: 6}
	if on != c.evaluated {
		f.Kind = ui.Dash
	}
	d.Frame(f, func(d *ui.Doc) {
		var top []any
		if editable {
			top = append(top, ui.Switch("switch", on, func() { v.toggle(h, c, !on) }).Hint(c.Name+" on "+h.Name))
		}
		if v.busy == id {
			top = append(top, d.Spin())
		}
		if on != c.evaluated { // on here but not evaluated yet, or the reverse
			state := "Turning off"
			if on {
				state = "Turning on"
			}
			if v.Computing {
				top = append(top, ui.L(d.Spin(), " "+state+"…"))
			} else {
				top = append(top, ui.LinkOn(app.Badge(ui.Warn, state), func() { v.Open("changes") }).Name("pending").Hint("The last evaluation does not show this change; check Changes"))
			}
		}
		if c.evaluated {
			top = append(top, ui.Link("Configure", func() { v.browse("Configure "+c.Name+" on "+h.Name, id+".", false) }).Hint("The options of "+id))
		}
		d.Flow(top...)
		about := c.Description
		if about == "" && c.evaluated {
			about = "No description."
		} else if about == "" {
			about = "Turned on here; " + h.Name + " has not been evaluated with it yet."
		}
		rows := ui.L(ui.Muted(about)).Wrap(d.W, "")
		if len(rows) > 2 {
			rows = []ui.Line{rows[0], append(rows[1], ui.Muted(" "+rows[2].String())).Cut(d.W)}
		}
		d.Lines(rows)
		for len(rows) < 2 {
			d.Line()
			rows = append(rows, nil)
		}
		_, set := v.ManagedValue(h.Name, c.path())
		from := logic.SourceOf(c.Files, h.ManagedFile)
		if set {
			from = logic.Source{Kind: "here"}
		}
		var reset *ui.Ctl
		if hand := byHand(h, c); editable && set && c.evaluated && len(hand) > 0 {
			reset = ui.Link("Reset", func() { v.reset(h, c) }).Hint("Remove the value set here; " + hand[0] + " decides again")
		}
		d.Flow(v.SourceTag(from, false), reset)
	})
}

func (v *servicesTab) run(c card, fn func()) {
	if v.busy != "" {
		return
	}
	v.busy = c.Group + "." + c.Name
	defer func() { v.busy = "" }()
	fn()
}

func (v *servicesTab) toggle(h core.Host, c card, on bool) {
	v.run(c, func() {
		switch {
		case on:
			v.SetOption(h.Name, c.path(), true, "Enabled "+c.Name+" on "+h.Name)
		case c.evaluated && !onlyHere(h, c): // hand-written, or a default: an explicit false here wins over it
			v.SetOption(h.Name, c.path(), false, "Disabled "+c.Name+" on "+h.Name)
		default:
			v.UnsetOption(h.Name, c.path(), "Disabled "+c.Name+" on "+h.Name)
		}
	})
}

func (v *servicesTab) reset(h core.Host, c card) {
	v.run(c, func() {
		v.UnsetOption(h.Name, c.path(), c.Name+" on "+h.Name+" follows "+byHand(h, c)[0]+" again")
	})
}

// browse opens the machine's options over the page: all that can be enabled, or those of one service.
func (v *servicesTab) browse(title, query string, enable bool) {
	b := options.NewBrowser(v.App, v.name, query)
	b.Enable, b.Stacked = enable, true
	v.Show(&app.Dialog{Title: title, Kind: ui.Heavy, W: 100, Draw: b.Draw})
}
