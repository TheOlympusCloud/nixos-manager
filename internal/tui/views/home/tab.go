package home

import (
	"maps"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/views/options"
)

// tab is each user's home-manager configuration on a machine, as home-manager's
// NixOS module builds it.
type tab struct {
	base
	host       string
	user       string
	everywhere bool // packages change in modules/managed.json
	secretFile *ui.Input
	secretFrom string           // the secret to link; "" for a file with secrets in it
	apps       map[string]*apps // by user
}

// Tab is Home on a machine's page.
func Tab(a *app.App, host string) app.View {
	return &tab{base: newBase(a), host: host, secretFile: &ui.Input{}, apps: map[string]*apps{}}
}

// theirs is a user's home on the machine, as the evaluation and managed.json have it.
type theirs struct {
	core.Host
	user    string
	info    *core.HomeInfo // nil: not in the evaluation
	managed *core.ManagedView
	mine    *core.HomeManaged // nil: not in managed.json
	full    bool              // it can be changed here
	shared  *core.ManagedView // what is set for every machine, where this home takes it
}

// now is called while drawing: it asks for the managed files.
func (v *tab) now(h core.Host) theirs {
	t := theirs{Host: h, user: v.user}
	if i := slices.IndexFunc(h.Users, func(u core.User) bool { return u.Name == v.user }); i >= 0 {
		t.info = h.Users[i].Home
	}
	if h.ManagedFile == nil {
		return t
	}
	if t.managed = v.ManagedOf(h.Name); t.managed == nil {
		return t
	}
	if mine, ok := t.managed.Home[v.user]; ok {
		t.mine = &mine
	}
	t.full = h.ManagedVersion >= 2
	if t.full && t.mine != nil && logic.AppliesShared(h) {
		t.shared = v.ManagedOf(logic.Shared)
	}
	return t
}

func (t theirs) home() string { return t.user + "'s home" }

func (v *tab) Draw(d *ui.Doc) {
	h := v.Host(v.host)
	switch {
	case h == nil:
		return
	case !h.HomeManager:
		d.Frame(ui.Frame{Kind: ui.Dash, Title: "home-manager is not loaded on " + h.Name}, func(d *ui.Doc) {
			d.Text("Users get a home-manager configuration through home-manager's NixOS module, as the starter flake loads it for every machine. Add it to "+h.Name+"'s modules in ",
				ui.Code("flake.nix"), ", with the ", ui.Code("home-manager"), " input, then run Lock:")
			d.Gap()
			d.Pre("inputs.home-manager.nixosModules.home-manager", ui.FgStrong)
			d.Gap()
			d.Flow(ui.ButtonAs(ui.Primary, "Open flake.nix", func() { v.Open(app.CodeLink("flake.nix")) }))
		})
		return
	case len(h.Users) == 0:
		d.Frame(ui.Frame{Kind: ui.Dash, Title: "No users on " + h.Name}, func(d *ui.Doc) {
			prose(d, "A home belongs to a normal user: add one in", ui.Link("Users", func() { v.Open(app.MachineLink(h.Name, "users")) }), "first.")
		})
		return
	}
	names := make([]string, len(h.Users))
	for i, u := range h.Users {
		names[i] = u.Name
	}
	if v.user == "" {
		v.user = names[max(0, slices.IndexFunc(h.Users, func(u core.User) bool { return u.Home != nil }))]
	}
	t := v.now(*h)
	v.ManagedNotice(d, *h)
	d.Gap()
	d.In("user", func() {
		row := ui.Segments(names, slices.Index(names, v.user), func(i int) { v.user = names[i] })
		if t.full && (t.info != nil || t.mine != nil) {
			row = append(row, v.nix(logic.HomeNixFile(t.Host, t.user), logic.HomeNixTemplate(t.user, t.Name), "Nix for "+t.user, t.user),
				ui.Button("Options", func() { v.browse(t, "", "") }).Hint("Search every home-manager option"))
		}
		d.Flow(row...)
	})
	d.Gap()
	if t.info == nil && t.mine == nil {
		v.none(d, t)
		return
	}
	d.In(t.user, func() {
		v.state(d, t)
		v.packages(d, t)
		v.options(d, t)
		taken := v.files(d, t)
		v.appsSection(d, t, taken)
	})
}

// none is a user without a home here.
func (v *tab) none(d *ui.Doc, t theirs) {
	from := "managed.json"
	if t.ManagedFile != nil {
		from = *t.ManagedFile
	}
	d.Frame(ui.Frame{Kind: ui.Dash, Title: t.user + " has no home here"}, func(d *ui.Doc) {
		d.Text("home-manager can manage " + t.user + "'s packages, programs and dotfiles on " + t.Name + ", from " + from + " and the files next to it.")
		d.Gap()
		switch {
		case t.full:
			release := logic.HomeStateVersion(t.Host)
			d.Flow(ui.ButtonAs(ui.Primary, "Turn on home-manager for "+t.user, func() {
				v.run("on", func() { v.SetHome(t.Name, t.user, true, release) })
			}))
			d.Text(ui.Muted("It starts at release "+release+" ("), ui.Code("home.stateVersion"), ui.Muted(")."))
		case t.ManagedFile == nil:
			prose(d, t.Name+" is Code only:", ui.Link("turn on editing", func() { TurnOnEditing(v.App, t.Name, false) }), "first.")
		}
	})
}

// state says who writes the home, and what can be done with all of it.
func (v *tab) state(d *ui.Doc, t theirs) {
	var row []any
	switch {
	case t.mine != nil:
		row = append(row, ui.Paint(ui.Accent, "✎ Managed here"), ui.Muted("· "+*t.ManagedFile))
	default:
		row = append(row, ui.Paint(ui.Purple, "λ Written by hand"))
	}
	if t.info == nil && v.Computing {
		row = append(row, ui.L(d.Spin(), " Evaluating…"))
	} else if t.info == nil {
		row = append(row, ui.L(ui.Paint(ui.Accent, "◐"), " Not in the evaluation yet"))
	}
	if t.mine != nil && t.full {
		row = append(row, ui.Faint("·"), ui.Link("Stop managing here", func() { v.turnOff(t) }), v.CopyTo(
			"Give "+t.user+" on these machines the home "+t.user+" has on "+t.Name+":",
			"Each machine gets "+t.user+"'s packages and removed packages, joined with its own; the options set here, except home.stateVersion; custom.nix, and the files and secrets in ~ (a machine without those secrets fails its check until it gets them). A machine that already has another value for any of them is left as it is. Home-manager configuration written by hand elsewhere is not copied.",
			v.copyTargets(t), func(to []string) { v.copyHome(t.Name, t.user, to) }))
	}
	d.Flow(row...)
}

func (v *tab) turnOff(t theirs) {
	byHand := ""
	if t.info != nil {
		byHand = " A home-manager configuration written by hand for " + t.user + " stays."
	}
	if v.Confirm(app.Spec{
		Title: "Stop managing " + t.home() + " here?", OK: "Stop managing", Danger: true,
		Message: "What is set here for " + t.user + " on " + t.Name + " goes: packages, removed packages and options." + byHand +
			" The files in " + logic.DotfilesDir(t.Host, t.user) + " and " + logic.HomeNixFile(t.Host, t.user) + " stay in the repository, unused: delete them in Code.",
	}) {
		v.run("on", func() { v.SetHome(t.Name, t.user, false, "") })
	}
}

// ---- Copy to… ----

func homeOn(h core.Host, user string) bool {
	return slices.ContainsFunc(h.Users, func(u core.User) bool { return u.Name == user && u.Home != nil })
}

func (v *tab) managedOn(host, user string) bool {
	m := v.Managed[host]
	if m == nil {
		return false
	}
	_, ok := m.Home[user]
	return ok
}

// copyTargets are the machines the home can go to; one with secrets in ~ only
// where managed.nix applies them.
func (v *tab) copyTargets(t theirs) []app.CopyTarget {
	secrets := len(t.mine.Secrets) > 0 || len(v.filesIn(logic.SecretTemplatesDir(t.Host, t.user))) > 0
	var out []app.CopyTarget
	for _, h := range logic.CopyTargets(v.Hosts(), t.Name, t.user) {
		if secrets && !logic.LinksSecrets(h) {
			continue
		}
		note := ""
		if !homeOn(h, t.user) && !v.managedOn(h.Name, t.user) {
			note = "turns home-manager on (" + logic.HomeStateVersion(h) + ")"
		}
		out = append(out, app.CopyTarget{Name: h.Name, Note: note})
	}
	return out
}

// copyHome copies the home. home.stateVersion stays each machine's own, so where
// the user has no home yet it is turned on afterwards with that machine's release.
func (v *tab) copyHome(from, user string, to []string) {
	var read []func()
	for _, name := range to {
		if v.Managed[name] == nil {
			read = append(read, func() { v.LoadManaged(name) })
		}
	}
	v.All(read...)
	release := map[string]string{} // of the machines that get their first home
	for _, name := range to {
		h := v.Host(name)
		if _, set := v.ManagedValue(name, []string{"home-manager", "users", user, "home", "stateVersion"}); h != nil && !set && !homeOn(*h, user) && !v.managedOn(name, user) {
			release[name] = logic.HomeStateVersion(*h)
		}
	}
	done := v.CopyToMachines(from, core.CopyRequest{Home: user, To: to}, user+"'s home")
	v.Quietly(func() {
		for _, name := range done {
			if release[name] != "" {
				v.SetHome(name, user, true, release[name])
			}
		}
	})
}

// ---- packages and options ----

func (v *tab) packages(d *ui.Doc, t theirs) {
	target, edited := t.Name, t.mine
	if v.everywhere && t.shared != nil {
		target, edited = logic.Shared, nil
		if all, ok := t.shared.Home[t.user]; ok {
			edited = &all
		}
	}
	rows := logic.HomeRows(t.Host, t.user, t.managed, t.shared)
	tools := []any{installed(rows)}
	if t.full && t.mine != nil && logic.AppliesShared(t.Host) {
		at := 0
		if target == logic.Shared {
			at = 1
		}
		where := ui.Segments([]string{t.Name, "Every machine"}, at, func(i int) { v.everywhere = i == 1 })
		where[0].(*ui.Ctl).Name("only-here").Hint("Changes go to " + *t.ManagedFile)
		where[1].(*ui.Ctl).Name("everywhere").Hint("Changes go to " + logic.SharedFile).Off(t.shared == nil)
		tools = append(tools, where...)
	}
	if t.full {
		tools = append(tools, ui.ButtonAs(ui.Primary, "Add packages", func() {
			v.drawer("Add packages to "+t.home()+" on "+app.TargetName(target), 90, v.picker(target, t.user).Draw)
		}))
	}
	d.Section("Packages", tools...)
	if target == logic.Shared {
		prose(d, "Changes go to", ui.LinkOn(ui.L(ui.Paint(ui.Accent, logic.SharedFile), ui.Muted(",")), func() { v.Open(app.CodeLink(logic.SharedFile)) }),
			"for "+t.home()+" on every machine whose managed.json has it; a machine's own wins where both set something.")
	}
	v.base.packages(d, rows, "No packages in "+t.home()+".", func(p logic.PackageRow) *ui.Ctl {
		switch {
		case !t.full:
			return nil
		case p.Removed:
			return ui.Button("Restore", func() {
				v.run(p.Name, func() { v.RestorePackages(target, t.user, []string{p.Name}) })
			}).Off(edited == nil || !slices.Contains(edited.RemovedPackages, p.Name))
		}
		return ui.Link("Remove", func() { v.remove(t, target, p) }).Hint("Remove " + p.Name + " from " + t.home() + " (you can undo)")
	})
}

func (v *tab) remove(t theirs, target string, p logic.PackageRow) {
	attr, everywhere, in := p.Attr, "", *t.ManagedFile+"."
	if target == logic.Shared {
		attr, everywhere = p.SharedAttr, " on every machine"
		in = logic.SharedFile + ", on every machine whose managed.json has " + t.home() + "."
		if p.Attr != "" {
			in += " " + t.Name + " adds it itself, so it stays there."
		}
	}
	if attr != "" {
		v.run(p.Name, func() { v.RemovePackages(target, t.user, []string{attr}) })
		return
	}
	from := t.user + "'s home-manager configuration (a module or a program)"
	if p.SharedAttr != "" {
		from = logic.SharedFile
	}
	if v.Confirm(app.Spec{
		Title: "Remove " + p.Name + " from " + t.home() + everywhere + "?", OK: "Remove",
		Message: p.Name + " comes from " + from + ", which stays as it is: it is taken out of " + t.user + "'s packages by name, in " + in + " Restore puts it back.",
	}) {
		v.run(p.Name, func() { v.ExcludePackages(target, t.user, []string{p.Name}) })
	}
}

func (v *tab) options(d *ui.Doc, t theirs) {
	var programs []string
	if t.info != nil {
		programs = t.info.Programs
	}
	var set []logic.ManagedOption
	if t.managed != nil {
		for _, o := range logic.ManagedOptions(t.managed.Settings) {
			if p := o.Path; len(p) > 3 && p[0] == "home-manager" && p[1] == "users" && p[2] == t.user {
				set = append(set, o)
			}
		}
	}
	none := ""
	if t.full {
		none = "Nothing set here for " + t.user + " yet"
	}
	v.base.options(d, programs, set, 3, none, func(query, selected string) { v.browse(t, query, selected) })
}

func (v *tab) browse(t theirs, query, selected string) {
	v.drawer(t.user+"'s home-manager options on "+t.Name, 110, v.browser(t.Name, query, selected, scope(t.user)).Draw)
}

func scope(user string) *options.Scope {
	return &options.Scope{Prefix: "home-manager.users.<name>.", Names: []string{user}}
}

// ---- files and secrets in ~ ----

// link is a secret that is a whole file in ~, set for the machine or for every one.
type link struct{ path, secret, where string }

func links(t theirs) []link {
	var out []link
	if t.mine != nil {
		for _, p := range slices.Sorted(maps.Keys(t.mine.Secrets)) {
			out = append(out, link{p, t.mine.Secrets[p], t.Name})
		}
	}
	if t.shared != nil {
		all := t.shared.Home[t.user].Secrets
		for _, p := range slices.Sorted(maps.Keys(all)) {
			if _, own := t.mine.Secrets[p]; !own {
				out = append(out, link{p, all[p], logic.Shared})
			}
		}
	}
	return out
}

// files draws Files in ~ and Secrets in ~, and returns every path in ~ set in
// them: a second one for the same path fails the check.
func (v *tab) files(d *ui.Doc, t theirs) (taken []string) {
	dir, templates := logic.DotfilesDir(t.Host, t.user), logic.SecretTemplatesDir(t.Host, t.user)
	own, filled, ls := v.filesIn(dir), v.filesIn(templates), links(t)
	taken = append(append(taken, own...), filled...)
	for _, l := range ls {
		taken = append(taken, l.path)
	}
	d.Section("Files in ~")
	d.Text(ui.Muted("Kept in "), ui.Code(dir), ui.Muted(" and linked into "+t.home()+" ("), ui.Code("home.file"), ui.Muted("; "), ui.Code(".config/…"), ui.Muted(" is "), ui.Code("xdg.configFile"),
		ui.Muted("). They are copied to the Nix store, which every user of the machine can read: never keep a token or password here ("), ui.Code(".netrc"), ui.Muted(", "), ui.Code(".config/gh/hosts.yml"), ui.Muted("…): see Secrets in ~ below."))
	d.Gap()
	for _, f := range own {
		v.file(d, dir, f, "", t.home(), t.full)
	}
	if t.info != nil {
		linked(d, t.info.Files, taken)
	}
	if t.full {
		v.addFile(d, taken, func(f string) bool { return v.makeHome(t) && v.OpenOrCreate(dir+f, "") })
	}
	v.secrets(d, t, ls, filled, taken)
	return taken
}

// makeHome puts the user in managed.json's home, for the files next to it to apply.
func (v *tab) makeHome(t theirs) bool {
	return v.managedOn(t.Name, t.user) || v.SetHome(t.Name, t.user, true, "")
}

func (v *tab) secrets(d *ui.Doc, t theirs, ls []link, filled, taken []string) {
	dir := logic.SecretTemplatesDir(t.Host, t.user)
	d.Section("Secrets in ~")
	d.Text(ui.Muted("A secret of "+t.Name+" as a whole file, which becomes "+t.user+"'s, or a file in "), ui.Code(dir), ui.Muted(" where each "), ui.Code("@secret:<name>@"),
		ui.Muted(" is that secret and the rest is plain text. sops-nix writes them on the machine, and "+t.home()+" links to them in "), ui.Code("/run/secrets"), ui.Muted(": no value reaches the Nix store."))
	d.Gap()
	var used []string
	for _, l := range ls {
		used = append(used, l.secret)
		text := ui.L(ui.Strong("~/"+l.path), ui.Muted(" = the secret "), ui.Code(l.secret))
		if l.where == logic.Shared {
			text = append(text, ui.Paint(ui.Accent, "  ⇉ Every machine"))
		}
		if lacks(t.Host, l.secret) {
			text = append(text, ui.Paint(ui.Yellow, "  ▲ Not one of "+t.Name+"'s secrets"))
		}
		var unlink *ui.Ctl
		if t.full {
			unlink = ui.Link("Unlink", func() { v.unlink(t, l) }).Hint("Unlink ~/" + l.path + " (the secret stays)")
		}
		d.Row(ui.Row{Key: "link:" + l.path, Text: text, Items: []any{unlink}})
	}
	for _, f := range filled {
		v.file(d, dir, f, " · text with secrets", t.home(), t.full)
	}
	v.missing(d, t, used)
	names := secretNames(t.Host)
	settings := ui.Link("Settings → Secrets", func() { v.Open("settings/secrets") }).Name("settings")
	switch {
	case !t.full:
	case t.Secrets == nil:
		prose(d, t.Name+" has no sops-nix: secrets need modules/secrets.nix, as", settings, "explains.")
	case !logic.LinksSecrets(t.Host):
		d.Text(ui.Muted("This needs a newer modules/managed.nix: "), ui.Strong("Update managed.nix"), ui.Muted(" above."))
	default:
		v.addSecret(d, t, names, taken)
		have := "no secrets yet"
		if len(names) > 0 {
			have = strings.Join(names, ", ")
		}
		prose(d, t.Name+" gets "+have+". Add more in", settings)
	}
}

func (v *tab) addSecret(d *ui.Doc, t theirs, names, taken []string) {
	why := logic.HomePathProblem(v.secretFile.Text(), taken)
	label, content := "Create and edit", "Text with secrets, edited in Code"
	if v.secretFrom != "" {
		label, content = "Link", "The secret "+v.secretFrom
	}
	add := func() {
		f := v.secretFile.Trim()
		if f == "" || why != "" {
			return
		}
		v.run("new-secret", func() {
			done := false
			if v.secretFrom != "" {
				done = v.LinkHomeSecret(t.Name, t.user, f, v.secretFrom)
			} else {
				done = v.makeHome(t) && v.OpenOrCreate(logic.SecretTemplatesDir(t.Host, t.user)+f, "")
			}
			if done {
				v.secretFile.Set("")
			}
		})
	}
	form(d, 80, 19, ui.Button(label, add).Name("add-secret").Off(v.secretFile.Trim() == "" || why != ""),
		ask("File, relative to ~", ui.Field{In: v.secretFile, Name: "secret-file", Hint: ".netrc", Enter: add}),
		ui.Col{Share: 1, Draw: func(d *ui.Doc) {
			d.Ask("Content", ui.Choice("content", content, func() {
				choices := []string{"Text with secrets, edited in Code"}
				for _, n := range names {
					choices = append(choices, "The secret "+n)
				}
				switch i := v.Pick("Content", choices, slices.Index(names, v.secretFrom)+1); {
				case i == 0:
					v.secretFrom = ""
				case i > 0:
					v.secretFrom = names[i-1]
				}
			}))
		}})
	problem(d, why)
}

func (v *tab) unlink(t theirs, l link) {
	if l.where == logic.Shared && !v.Confirm(app.Spec{
		Title: "Unlink ~/" + l.path + " on every machine?", OK: "Unlink",
		Message: "The link is in " + logic.SharedFile + ", so " + t.home() + " loses ~/" + l.path + " on every machine whose managed.json has it, not only on " + t.Name + ". The secret " + l.secret + " stays. Undo puts the link back.",
	}) {
		return
	}
	v.run("link:"+l.path, func() { v.UnlinkHomeSecret(l.where, t.user, l.path, l.secret) })
}
