package options

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// Browser searches a target's options and edits the one picked. Keep it
// between draws; make a new one for another target.
type Browser struct {
	*app.App
	Host     string // the edit target
	Query    *ui.Input
	Selected string // the picked option, by its name
	Enable   bool   // only ….enable switches, turned on directly
	Stacked  bool   // the option instead of the results, not beside them
	Scope    *Scope

	sought  string  // the search last asked for
	seq     int     // counts them
	groups  []group // what it found, by their first two segments
	found   bool    // there are results, maybe none
	loading bool
	index   string // the job that builds the index
	err     string

	asked   string // the option last looked up
	form    *form
	missing string // it does not exist

	enabling string
	enabled  string // the last one turned on
}

// Scope keeps a browser to the options under a prefix with placeholders
// (home-manager.users.<name>.), filled with Names and shown without it.
type Scope struct {
	Prefix string
	Names  []string
}

type group struct {
	name    string
	options []core.OptionDoc
}

const most = 200 // results of a search

// NewBrowser is a browser of a target's options that opens with a search.
func NewBrowser(a *app.App, host, query string) *Browser {
	return &Browser{App: a, Host: host, Query: ui.NewInput(query)}
}

// path is the concrete path the scope stands for: home-manager.users.pablo.
func (b *Browser) path() []string {
	if b.Scope == nil {
		return nil
	}
	p := logic.FillPath(logic.OptionSegments(b.Scope.Prefix+"x"), b.Scope.Names)
	return p[:len(p)-1]
}

// prefix is it as the start of an option's name, "" without a scope. The options
// a home's own modules declare are indexed by it.
func (b *Browser) prefix() string {
	if b.Scope == nil {
		return ""
	}
	return logic.PathName(b.path()) + "."
}

func (b *Browser) names() []string {
	if b.Scope == nil {
		return nil
	}
	return b.Scope.Names
}

// short is an option's name without the scope.
func (b *Browser) short(name string) string {
	if b.Scope == nil {
		return name
	}
	if s, ok := strings.CutPrefix(name, b.Scope.Prefix); ok {
		return s
	}
	return strings.TrimPrefix(name, b.prefix())
}

// search runs the search in the field, once it rests.
func (b *Browser) search(rest time.Duration) {
	b.seq++
	mine := b.seq
	if rest > 0 {
		b.Wait(func() { time.Sleep(rest) })
	}
	if mine != b.seq {
		return
	}
	q := b.Query.Trim()
	b.sought, b.err = q, ""
	if q == "" {
		b.groups, b.found, b.loading, b.index = nil, false, false, ""
		return
	}
	b.loading = true
	hits, ok, err := b.hits(q, func() bool { return mine == b.seq })
	if mine != b.seq {
		return
	}
	switch b.loading = false; {
	case err != nil:
		b.err = err.Error()
	case ok:
		b.groups, b.found, b.index = b.group(hits), true, ""
	}
}

func (b *Browser) hits(q string, alive func() bool) ([]core.OptionDoc, bool, error) {
	concrete := b.prefix()
	if s := b.Scope; s != nil && !strings.HasPrefix(q, s.Prefix) && !strings.HasPrefix(q, concrete) {
		q = s.Prefix + q
	}
	hits, ok, err := app.Search(b.App, func() (api.Found[core.OptionDoc], error) { return b.API.SearchOptions(b.Host, q, most, false) }, func(job string) {
		if alive() {
			b.index = job
		}
	}, alive)
	if err != nil || !ok {
		return nil, false, err
	}
	if s := b.Scope; s != nil {
		hits = slices.DeleteFunc(hits, func(o core.OptionDoc) bool {
			return !strings.HasPrefix(o.Name, s.Prefix) && !strings.HasPrefix(o.Name, concrete)
		})
		if rest, ok := strings.CutPrefix(q, s.Prefix); ok { // and what the user's own modules declare
			own, err := b.API.SearchOptions(b.Host, concrete+rest, most, false)
			if err != nil {
				return nil, false, err
			}
			for _, o := range own.Results {
				if strings.HasPrefix(o.Name, concrete) && !slices.ContainsFunc(hits, func(h core.OptionDoc) bool { return h.Name == o.Name }) {
					hits = append(hits, o)
				}
			}
		}
	}
	if b.Enable {
		hits = slices.DeleteFunc(hits, func(o core.OptionDoc) bool {
			return !strings.HasSuffix(o.Name, ".enable") || o.ReadOnly || slices.ContainsFunc(logic.OptionSegments(o.Name), func(s logic.Seg) bool { return s.Kind != "attr" })
		})
	}
	return hits, true, nil
}

// group sorts options under their first two segments: services.openssh, programs.steam.
func (b *Browser) group(hits []core.OptionDoc) []group {
	var out []group
	for _, o := range hits {
		segs := logic.OptionSegments(b.short(o.Name))
		name := segs[0].Text
		if len(segs) > 2 {
			name += "." + segs[1].Text
		}
		i := slices.IndexFunc(out, func(g group) bool { return g.name == name })
		if i < 0 {
			i = len(out)
			out = append(out, group{name: name})
		}
		out[i].options = append(out[i].options, o)
	}
	return out
}

// open shows the selected option, asking for it when it is not among the results.
func (b *Browser) open() {
	name := b.Selected
	b.missing = ""
	if name == "" {
		b.form = nil
		return
	}
	for _, g := range b.groups {
		for _, o := range g.options {
			if o.Name == name {
				b.show(o, b.names())
				return
			}
		}
	}
	o, names, ok := b.look(name, func() bool { return b.Selected == name })
	switch {
	case b.Selected != name:
	case ok:
		b.index = ""
		b.show(o, names)
	default:
		b.form, b.missing = nil, name
	}
}

func (b *Browser) show(o core.OptionDoc, names []string) {
	b.missing, b.form = "", newForm(b.App, b.Host, o, names)
}

// look finds an option by its name, or the one that declares a concrete name,
// with what fills its placeholders: users.users.<name>.shell for
// users.users.pablo.shell, and nix.settings for an attribute inside of it.
func (b *Browser) look(name string, alive func() bool) (o core.OptionDoc, names []string, ok bool) {
	exact, ok, err := app.Search(b.App, func() (api.Found[core.OptionDoc], error) { return b.API.SearchOptions(b.Host, name, 1, true) }, func(job string) {
		if alive() {
			b.index = job
		}
	}, alive)
	if ok && len(exact) > 0 {
		return exact[0], b.names(), true
	}
	if err != nil && !api.Is(err, http.StatusNotFound) {
		return o, nil, false
	}
	path := logic.FillPath(logic.OptionSegments(name), nil)
	queries := []string{strings.Join(path[max(0, len(path)-2):], ".")}
	for i := len(path) - 1; i > 0; i-- {
		queries = append(queries, logic.PathName(path[:i])+".")
	}
	for _, q := range queries {
		if !alive() {
			return o, nil, false
		}
		near, err := b.API.SearchOptions(b.Host, q, most, false)
		if err != nil {
			return o, nil, false
		}
		for n := len(path); n > 0; n-- {
			for _, o := range near.Results {
				if names, ok := logic.MatchOption(o.Name, path[:n]); ok && (n == len(path) || logic.ControlFor(o.Type).Kind == "tree") {
					return o, names, true
				}
			}
		}
	}
	return o, nil, false
}

// turnOn enables a service or program from the list.
func (b *Browser) turnOn(o core.OptionDoc) {
	if b.enabling != "" {
		return
	}
	b.enabling = o.Name
	path := logic.FillPath(logic.OptionSegments(o.Name), nil)
	if b.SetOption(b.Host, path, true, "Enabled "+strings.Join(path[1:len(path)-1], ".")+" on "+app.TargetName(b.Host)) {
		b.enabled = o.Name
	}
	b.enabling = ""
}

// isOn says whether a switch is on: set here, or a feature of the evaluated machine.
func (b *Browser) isOn(o core.OptionDoc) bool {
	path := logic.FillPath(logic.OptionSegments(o.Name), b.names())
	if v, _ := b.ManagedValue(b.Host, path); v == true {
		return true
	}
	h := b.App.Host(b.Host)
	return h != nil && slices.ContainsFunc(h.Features, func(f core.Feature) bool {
		return f.Group == path[0] && f.Name == strings.Join(path[1:len(path)-1], ".")
	})
}

// setHere are the options in the target's managed file, within the scope.
func (b *Browser) setHere() []logic.ManagedOption {
	m := b.ManagedOf(b.Host)
	if m == nil {
		return nil
	}
	scope := b.path()
	return slices.DeleteFunc(logic.ManagedOptions(m.Settings), func(o logic.ManagedOption) bool {
		return len(o.Path) < len(scope) || !slices.Equal(o.Path[:len(scope)], scope)
	})
}

const beside = 96 // from this width on the option stands beside the results

// Draw lays the browser out.
func (b *Browser) Draw(d *ui.Doc) {
	b.ManagedOf(b.Host)
	if b.Query.Trim() != b.sought {
		b.sought = b.Query.Trim()
		b.Later(func() { b.search(200 * time.Millisecond) })
	}
	if b.Selected != b.asked {
		b.asked = b.Selected
		b.Later(b.open)
	}
	h := d.Left(12)
	switch {
	case b.Enable:
		b.list(d, h)
	case b.Stacked || d.W < beside:
		if b.form == nil && b.missing == "" {
			b.list(d, h)
			return
		}
		d.Flow(ui.Button("‹ Back to results", func() { b.Selected = "" }).Name("back"))
		d.Gap()
		b.option(d)
	default:
		d.Columns(0,
			ui.Col{W: min(50, d.W*2/5), Draw: func(d *ui.Doc) {
				d.Frame(ui.Frame{H: h}, func(d *ui.Doc) { b.list(d, h-2) })
			}},
			ui.Col{Share: 1, Draw: func(d *ui.Doc) { d.Scroll("option", h, false, b.option) }})
	}
}

// option is the picked option, or how to pick one.
func (b *Browser) option(d *ui.Doc) {
	target := app.TargetName(b.Host)
	switch {
	case b.missing != "":
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Text(ui.Paint(ui.Accent, "⌕ "), target+" has no option called ", ui.Code(b.missing), ". A module it does not import may declare it.")
		})
	case b.form != nil:
		d.In(b.form.option.Name, func() { b.form.Draw(d) })
	default:
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) {
			d.Text(ui.Paint(ui.Accent, "≡ "), ui.Muted("Pick an option to read its documentation and set it on "+target+"."))
		})
	}
}

// list is the search with its results, in h rows.
func (b *Browser) list(d *ui.Doc, h int) {
	hint := "Search options, e.g. services.openssh"
	switch {
	case b.Enable:
		hint = "Search services and programs, e.g. jellyfin"
	case b.Scope != nil:
		hint = "Search home-manager options, e.g. programs.git"
	}
	field := ui.Field{In: b.Query, Name: "search", W: d.W - 4, Search: true, Hint: hint, Enter: func() { b.search(0) }}.Ctl()
	if b.Stacked { // in a dialog, typing goes on in the search
		field.Auto()
	}
	d.Flow(ui.Paint(ui.Accent, "λ ›"), field)
	d.Gap()
	d.Scroll("results", max(3, h-2), false, b.results)
}

func (b *Browser) results(d *ui.Doc) {
	target := app.TargetName(b.Host)
	switch {
	case b.err != "":
		d.Note(ui.Err, ui.Paint(ui.Red, b.err))
		if b.index != "" {
			b.JobLog(d, b.index, 10, true)
		}
	case b.index != "":
		d.Busy(ui.Strong("Indexing the options of " + target + "…"))
		d.Text("This reads every option of the machine once; with real Nix it takes a minute or two.")
		d.Gap()
		b.JobLog(d, b.index, 10, true)
	case b.loading && !b.found:
		d.Busy(ui.Muted("Searching…"))
	case !b.found && b.Enable:
		d.Text(ui.Muted("Search the services and programs " + target + " can turn on, by name or by what they do."))
		d.Gap()
		var chips []any
		for _, q := range suggestions {
			chips = append(chips, ui.LinkOn(ui.L(ui.Paint(ui.GServices, q), " "), func() { b.Query.Set(q) }).Name(q).Hint("Search for "+q))
		}
		d.Flow(chips...)
	case !b.found:
		b.landing(d)
	case len(b.groups) == 0 && b.Enable:
		d.Text(ui.Muted("No service or program matches “" + b.sought + "”."))
	case len(b.groups) == 0:
		d.Text(ui.Muted("No option matches “" + b.sought + "”."))
	case b.Enable:
		for _, g := range b.groups {
			for _, o := range g.options {
				b.toEnable(d, o)
			}
		}
	default:
		set, exact := b.setHere(), map[string]bool{}
		for _, o := range set {
			exact[o.Name] = true
		}
		here := func(o core.OptionDoc) bool {
			if !strings.Contains(o.Name, "<") {
				return exact[o.Name]
			}
			return slices.ContainsFunc(set, func(s logic.ManagedOption) bool { _, ok := logic.MatchOption(o.Name, s.Path); return ok })
		}
		for i, g := range b.groups {
			if i > 0 {
				d.Gap()
			}
			d.Line(ui.Muted(g.name))
			for _, o := range g.options {
				b.result(d, g.name, o, here(o))
			}
		}
	}
}

func (b *Browser) result(d *ui.Doc, group string, o core.OptionDoc, here bool) {
	text := ui.L(" ", ui.Paint(ui.Accent, strings.TrimPrefix(b.short(o.Name), group+".")))
	switch {
	case here:
		text = append(text, ui.Paint(ui.Green, "  ✎ Set here"))
	case strings.HasSuffix(o.Name, ".enable") && b.isOn(o):
		text = append(text, ui.Paint(ui.Green, "  ● On"))
	}
	d.Row(ui.Row{
		Key: o.Name, Text: append(text, ui.Muted("  "+o.Type)), Hint: b.short(o.Name) + " · " + o.Type,
		Selected: b.form != nil && b.form.option.Name == o.Name, Do: func() { b.Selected = o.Name },
	})
}

func (b *Browser) toEnable(d *ui.Doc, o core.OptionDoc) {
	name := strings.TrimSuffix(o.Name, ".enable")
	var act any = app.Badge(ui.OK, "On")
	switch on := b.isOn(o); {
	case on && b.enabled == o.Name: // it keeps the focus, or the button of the next one would get it
		act = ui.LinkOn(app.Badge(ui.OK, "On"), func() {}).Name("enable")
	case !on:
		label := "Enable"
		if b.enabling == o.Name {
			label = "Enabling…"
		}
		act = ui.Button(label, func() { b.turnOn(o) }).Name("enable")
	}
	d.Row(ui.Row{Key: o.Name, Text: ui.L(ui.Paint(ui.Accent, name)), Items: []any{act}})
	if o.Description != nil {
		d.Line("  ", ui.Muted(logic.FirstLine(*o.Description)))
	}
}

// landing is what the list offers before a search.
func (b *Browser) landing(d *ui.Doc) {
	row := func(key string, text ui.Line, hint string, do func()) {
		d.Row(ui.Row{Key: key, Text: append(ui.L(" "), text...), Hint: hint, Do: do, Selected: key == b.Selected})
	}
	scope := len(b.path())
	if set := b.setHere(); len(set) > 0 {
		d.Line(ui.Muted("Set here on "+app.TargetName(b.Host)), "  ", ui.Strong(strconv.Itoa(len(set))))
		d.In("here", func() {
			for _, o := range set {
				name, value := logic.PathName(o.Path[scope:]), logic.ShowValue(o.Value)
				row(o.Name, ui.L(ui.Paint(ui.Accent, name), ui.Muted("  "+value)), name+" = "+value, func() { b.Selected = o.Name })
			}
		})
		d.Gap()
	}
	// a standalone home has home-manager's options at the top
	names, prefixes := popular, browse
	if b.Scope != nil || strings.HasPrefix(b.Host, logic.Home) {
		names, prefixes = homePopular, homeBrowse
	}
	d.Line(ui.Muted("Popular"))
	d.In("popular", func() {
		for _, name := range names {
			full := b.prefix() + name // home-manager's options are indexed by the concrete path
			row(full, ui.L(ui.Paint(ui.Accent, name)), name, func() { b.Selected = full })
		}
	})
	d.Gap()
	d.Line(ui.Muted("Browse"))
	w := 0
	for _, p := range prefixes {
		w = max(w, len(p[0])+3)
	}
	for _, p := range prefixes {
		row(p[0]+".", append(ui.L(ui.Paint(ui.Accent, p[0]+".")).Pad(w), ui.Muted(p[1])), p[1], func() { b.Query.Set(p[0] + ".") })
	}
}

var (
	popular = []string{
		"time.timeZone",
		"networking.hostName",
		"i18n.defaultLocale",
		"services.openssh.enable",
		"services.openssh.settings.PermitRootLogin",
		"networking.firewall.allowedTCPPorts",
		"networking.networkmanager.enable",
		"nix.gc.automatic",
		"nix.settings.experimental-features",
		"boot.loader.systemd-boot.enable",
		"virtualisation.docker.enable",
		"system.autoUpgrade.enable",
	}
	browse = [][2]string{
		{"services", "Daemons: SSH, web servers, media, databases"},
		{"programs", "Programs with system-wide setup: shells, Steam, git"},
		{"networking", "Host name, firewall, NetworkManager, interfaces"},
		{"boot", "Boot loader, kernel, initrd"},
		{"nix", "Garbage collection, substituters, experimental features"},
		{"users", "Accounts, groups, SSH keys"},
		{"hardware", "Bluetooth, graphics, firmware"},
		{"virtualisation", "Docker, Podman, libvirt, containers"},
		{"security", "sudo, polkit, PAM, AppArmor"},
		{"systemd", "Units, timers, journald"},
		{"environment", "System packages, variables, /etc files"},
		{"fonts", "Font packages and fontconfig"},
	}
	homePopular = []string{
		"programs.git.enable",
		"programs.bash.enable",
		"programs.zsh.enable",
		"programs.starship.enable",
		"programs.direnv.enable",
		"programs.neovim.enable",
		"home.sessionVariables",
		"home.shellAliases",
		"services.syncthing.enable",
	}
	homeBrowse = [][2]string{
		{"programs", "Shells, editors, git, terminals, browsers"},
		{"services", "User services: syncthing, gpg-agent, dunst"},
		{"home", "Packages, files, variables, aliases, pointer"},
		{"xdg", "XDG folders, config files, MIME types"},
		{"gtk", "GTK theme, icons and fonts"},
	}
	suggestions = []string{"jellyfin", "immich", "nextcloud", "home-assistant", "syncthing", "vaultwarden", "adguardhome", "grafana", "docker", "caddy"}
)
