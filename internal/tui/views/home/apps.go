package home

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// apps is what is being typed about a user's apps.
type apps struct {
	adding map[string]*newKey // to each settings file
	fields map[string]*field  // of the keys that are set
}

// field is the text of a key that is set. was is the value the server has.
type field struct {
	in  *ui.Input
	was string
}

// typing is the field of a key; a new value on the server replaces what is typed.
func (a *apps) typing(id, value string) *ui.Input {
	f := a.fields[id]
	if f == nil {
		f = &field{in: ui.NewInput(value), was: value}
		a.fields[id] = f
	}
	if f.was != value {
		f.in.Set(value)
		f.was = value
	}
	return f.in
}

// newKey is the form that adds a key to a settings file.
type newKey struct {
	key, text *ui.Input
	kind      string // as logic.KindOf, or secret
	secret    string
	yes       bool
}

// read is the key and what it is set to, or why it cannot be set; neither while
// no key is typed.
func (k *newKey) read(format string) (e core.HomeConfigKeyEdit, why string) {
	if k.key.Trim() == "" {
		return e, ""
	}
	if e.Key, why = logic.ParseKey(k.key.Text(), format); why != "" {
		return e, why
	}
	switch k.kind {
	case "secret":
		if e.Secret = k.secret; k.secret == "" {
			why = "Pick a secret."
		}
	case "boolean":
		e.Value = k.yes
	default:
		e.Value, why = logic.ParseAppValue(k.kind, k.text.Text())
	}
	return e, why
}

func keyExample(format string) string {
	switch format {
	case "ini":
		return "Section.key"
	case "properties":
		return "some.key"
	case "toml":
		return "Servers[ID=…].Hostname"
	}
	return "section.key"
}

// secretsIn are the secrets a settings file uses.
func secretsIn(nodes []logic.ConfigNode) []string {
	var out []string
	for _, n := range nodes {
		if n.Secret != "" {
			out = append(out, n.Secret)
		}
		out = append(out, secretsIn(n.Children)...)
	}
	return out
}

// appsSection has the settings files the apps also write (managed.json's
// home.<user>.configs), keyring entries, and what known apps keep to themselves.
func (v *tab) appsSection(d *ui.Doc, t theirs, taken []string) {
	var mine core.HomeManaged
	if t.mine != nil {
		mine = *t.mine
	}
	st := v.apps[t.user]
	if st == nil {
		st = &apps{map[string]*newKey{}, map[string]*field{}}
		v.apps[t.user] = st
	}
	can := t.full && logic.ManagesApps(t.Host)
	paths := slices.Sorted(maps.Keys(mine.Configs))
	var installed []string
	for _, p := range t.Packages {
		installed = append(installed, p.Name)
	}
	if t.info != nil {
		installed = append(installed, t.info.Packages...)
	}
	known := logic.AppsIn(installed, paths)

	d.Section("Apps", ui.Muted(fmt.Sprint(len(paths)+len(mine.Keyring))))
	d.Text(ui.Muted("Settings of apps that also write their own files, where a linked file would break them. At every switch and login, the keys set here are written into " + t.user +
		"'s file and the app's other keys stay; a key changed in the app comes back to the value set here. A value is copied to the Nix store, which every user of " + t.Name +
		" can read: put passwords and tokens in a secret, read on the machine."))
	if t.full && !can {
		d.Text(ui.Muted("This needs a newer modules/managed.nix: "), ui.Strong("Update managed.nix"), ui.Muted(" above."))
	}
	var used []string
	for _, p := range paths {
		c := mine.Configs[p]
		nodes := logic.ConfigTree(c.Settings, c.Secrets, nil)
		used = append(used, secretsIn(nodes)...)
		d.In("file:"+p, func() { v.config(d, t, st, p, c, nodes, can) })
	}
	v.missing(d, t, used)
	if can {
		taken = append(slices.Clone(taken), paths...)
		d.Gap()
		d.Flow(ui.Button("Add file…", func() { v.writing(t, "", core.HomeConfig{Format: "json"}, true, "", taken) }).Name("add-file").Hint("Set keys of an app's settings file here"))
		first := "Known:"
		for _, a := range known {
			for _, f := range a.Files {
				if slices.Contains(paths, f.Path) {
					continue
				}
				if first != "" {
					d.Line(ui.Muted(first))
				}
				first = ""
				d.Row(ui.Row{
					Key: "known:" + f.Path, Text: ui.L("  ", ui.Paint(ui.Accent, a.Name+": ~/"+f.Path), "  ", ui.Muted(f.Note)), Hint: "Add ~/" + f.Path,
					Do: func() {
						v.writing(t, f.Path, core.HomeConfig{Format: f.Format, Process: f.Process, Lock: f.Lock}, true, f.Note, taken)
					},
				})
			}
		}
	}
	v.keyring(d, t, mine.Keyring, known, can)
	if len(known) == 0 {
		return
	}
	d.Gap()
	d.Line(ui.Strong("Kept in the app only"))
	d.Text(ui.Muted("What these apps keep to themselves: logins in their own databases, tokens that rotate, keys they made. Writing them from outside breaks the login or gets refused, so they are not managed here."))
	for _, a := range known {
		d.Line(ui.Strong(a.Name))
		d.Indent(2, func(d *ui.Doc) {
			for _, what := range a.InApp {
				d.Hang(ui.Faint("·"), what)
			}
			if a.Note != "" {
				d.Text(ui.Muted(a.Note))
			}
		})
	}
}

// ---- settings files ----

// config is one settings file with the keys set in it.
func (v *tab) config(d *ui.Doc, t theirs, st *apps, p string, c core.HomeConfig, nodes []logic.ConfigNode, can bool) {
	d.Gap()
	d.Frame(ui.Frame{Title: "~/" + p}, func(d *ui.Doc) {
		var about []any
		note := ""
		for _, a := range logic.KnownApps {
			for _, f := range a.Files {
				if f.Path == p {
					about, note = append(about, ui.Strong(a.Name), ui.Faint("·")), ": "+f.Note
				}
			}
		}
		mode, means := "merged", "The keys below are written at every switch and login; the app keeps its others"
		if c.Mode == "seed" {
			mode, means = "when missing", "Written whole only when the file is missing"
		}
		about = append(about, c.Format, ui.Faint("·"), mode)
		if c.Process != "" {
			about = append(about, ui.Faint("·"), ui.L(ui.Muted("waits while "), ui.Code(c.Process), ui.Muted(" runs")))
		}
		if c.Lock != "" {
			about = append(about, ui.Faint("·"), ui.L(ui.Muted("takes "), ui.Code("~/"+c.Lock)))
		}
		if can {
			about = append(about, ui.Faint("·"), ui.Link("How it is written", func() { v.writing(t, p, c, false, "", nil) }).Hint(means),
				ui.Faint("·"), ui.Link("Stop writing it", func() { v.stopWriting(t, p, logic.CountKeys(nodes)) }).Hint("Stop writing it (the file stays)"))
		}
		d.Flow(about...)
		d.Gap()
		if len(nodes) == 0 {
			d.Text(ui.Muted("No keys set yet" + note + "."))
		}
		v.tree(d, t, st, p, c.Format, nodes, can)
		if can {
			v.addKey(d, t, st, p, c.Format)
		}
	})
}

func (v *tab) stopWriting(t theirs, p string, keys int) {
	if v.Confirm(app.Spec{
		Title: "Stop writing ~/" + p + "?", OK: "Stop writing it",
		Message: "Its " + fmt.Sprint(keys) + " keys are taken out of " + *t.ManagedFile + ". The file stays on " + t.Name + " as it is, with the values it has, until the app changes them.",
	}) {
		v.run("file:"+p, func() { v.RemoveHomeConfig(t.Name, t.user, p) })
	}
}

// tree draws the keys set in a file, nested as in it.
func (v *tab) tree(d *ui.Doc, t theirs, st *apps, p, format string, nodes []logic.ConfigNode, can bool) {
	w := 0
	for _, n := range nodes {
		if n.Children == nil {
			w = max(w, ui.Width(n.Key))
			continue
		}
		d.Line(ui.Strong(n.Key))
		d.In(n.Key, func() {
			d.Indent(2, func(d *ui.Doc) { v.tree(d, t, st, p, format, n.Children, can) })
		})
	}
	var leaves []ui.Pair
	for _, n := range nodes {
		if n.Children == nil {
			leaves = append(leaves, ui.P(n.Key, v.leaf(d.W-min(w, d.W/2)-2, t, st, p, format, n, can)...))
		}
	}
	d.Pairs(leaves...)
}

// leaf is the control of one key, in w cells, and what else can be done to it.
func (v *tab) leaf(w int, t theirs, st *apps, p, format string, n logic.ConfigNode, can bool) (out []any) {
	id, key := p+"\x00"+strings.Join(n.Path, "\x00"), logic.KeyText(n.Path, format)
	set := func(e core.HomeConfigKeyEdit) {
		e.User, e.Path, e.Key = t.user, p, n.Path
		v.run(id, func() { v.SetConfigKey(t.Name, e) })
	}
	kind := logic.KindOf(n.Value)
	switch {
	case n.Secret != "":
		if can {
			out = append(out, v.secret(t.Host, "value", n.Secret, "Secret for "+key, func(s string) { set(core.HomeConfigKeyEdit{Secret: s}) }))
		} else {
			out = append(out, ui.Code(n.Secret))
		}
		out = append(out, ui.Muted("¤ secret · /run/secrets/"+n.Secret))
		if lacks(t.Host, n.Secret) {
			out = append(out, ui.Paint(ui.Yellow, "▲ Not one of "+t.Name+"'s secrets"))
		}
	case kind == "boolean":
		on := n.Value == true
		word := "no"
		if on {
			word = "yes"
		}
		out = append(out, ui.Switch("value", on, func() { set(core.HomeConfigKeyEdit{Value: !on}) }).Hint(key).Off(!can), ui.Muted(word))
	default:
		text := ""
		switch x := n.Value.(type) {
		case nil:
		case string:
			text = x
		default:
			text = logic.JSON(x)
		}
		in := st.typing(id, text)
		value, why := logic.ParseAppValue(kind, in.Text())
		save := func() {
			switch {
			case why != "":
			case logic.Same(value, n.Value):
				in.Set(text)
			default:
				set(core.HomeConfigKeyEdit{Value: value})
			}
		}
		wide := 44
		if kind == "number" {
			wide = 14
		}
		out = append(out, ui.Field{In: in, Name: "value", W: max(8, min(wide, w-14)), Enter: save, Off: !can, Explain: key + ": Enter saves it"}.Ctl())
		if in.Text() != text {
			out = append(out, ui.Button("Save", save).Off(why != ""))
		}
		if why != "" {
			out = append(out, ui.Paint(ui.Red, "✖ "+why))
		}
		if kind == "list" {
			out = append(out, ui.Muted("a list, replaced whole"))
		}
	}
	if can {
		out = append(out, ui.Link("Stop setting", func() { set(core.HomeConfigKeyEdit{Unset: true}) }).Hint("Stop setting "+key+" (the file keeps its value)"))
	}
	return out
}

var kinds = []struct{ id, label string }{{"text", "Text"}, {"number", "Number"}, {"boolean", "Yes/no"}, {"list", "List (JSON)"}, {"secret", "Secret"}}

func (v *tab) addKey(d *ui.Doc, t theirs, st *apps, p, format string) {
	k := st.adding[p]
	if k == nil {
		k = &newKey{key: &ui.Input{}, text: &ui.Input{}, kind: "text"}
		st.adding[p] = k
	}
	e, why := k.read(format)
	add := func() {
		if e.Key == nil || why != "" {
			return
		}
		v.run("add:"+p, func() {
			e.User, e.Path = t.user, p
			if v.SetConfigKey(t.Name, e) {
				st.adding[p] = &newKey{key: &ui.Input{}, text: &ui.Input{}, kind: k.kind}
			}
		})
	}
	var labels []string
	at := 0
	for i, x := range kinds {
		if x.id == "secret" && t.Secrets == nil {
			continue
		}
		if labels = append(labels, x.label); x.id == k.kind {
			at = i
		}
	}
	value := ui.Col{Share: 1, Draw: func(d *ui.Doc) {
		switch k.kind {
		case "secret":
			d.Ask("Secret", v.secret(t.Host, "new-value", k.secret, "Secret for the new key", func(s string) { k.secret = s }))
		case "boolean":
			i := 0
			if k.yes {
				i = 1
			}
			d.Ask("Value", ui.Segments([]string{"No", "Yes"}, i, func(i int) { k.yes = i == 1 })...)
		default:
			hint := ""
			if k.kind == "list" {
				hint = `["a", "b"]`
			}
			d.Ask("Value", ui.Field{In: k.text, Name: "new-value", W: min(d.W, 44), Hint: hint, Enter: add}.Ctl())
		}
	}}
	form(d, 60, 7, ui.Button("Set", add).Off(e.Key == nil || why != ""),
		ask("Key", ui.Field{In: k.key, Name: "new-key", Hint: keyExample(format), Enter: add}),
		ui.Col{W: 15, Draw: func(d *ui.Doc) {
			d.Ask("Type", ui.Choice("type", labels[at], func() {
				if i := v.Pick("Type", labels, at); i >= 0 {
					k.kind = kinds[i].id
				}
			}))
		}}, value)
	problem(d, why)
}

// writing asks how a settings file is written: the one at path, or a new one,
// which is none of taken. note says what the app keeps in it.
func (v *tab) writing(t theirs, path string, c core.HomeConfig, isNew bool, note string, taken []string) {
	title, ok := "How ~/"+path+" is written", "Save"
	if isNew {
		title, ok = "Add an app settings file", "Add file"
	}
	file, process, lock := ui.NewInput(path), ui.NewInput(c.Process), ui.NewInput(c.Lock)
	seed, format := c.Mode == "seed", c.Format
	dlg := &app.Dialog{Title: title, W: 84}
	save := func() {
		p := file.Trim()
		if p == "" || logic.ConfigPathProblem(p, taken) != "" {
			return
		}
		e := core.HomeConfigEdit{User: t.user, Path: p, Format: format, Mode: "merge", Process: process.Trim(), Lock: lock.Trim()}
		if seed {
			e.Mode = "seed"
		}
		v.run("writing", func() {
			if v.SetHomeConfig(t.Name, e) {
				dlg.Close()
			}
		})
	}
	dlg.Draw = func(d *ui.Doc) {
		why := logic.ConfigPathProblem(file.Text(), taken)
		first := ui.Choice("format", format, func() {
			if i := v.Pick("Format", logic.ConfigFormats, slices.Index(logic.ConfigFormats, format)); i >= 0 {
				format = logic.ConfigFormats[i]
			}
		})
		send := ui.ButtonAs(ui.Primary, ok, save).Name("save").Off(file.Trim() == "" || why != "")
		if isNew {
			at := ui.Field{In: file, Name: "path", W: d.W, Hint: ".config/app/settings.json", Enter: save}.Ctl()
			if path == "" {
				at.Auto()
			} else {
				send.Auto()
			}
			d.Ask("App settings file, relative to ~", at)
			problem(d, why)
			if note != "" {
				d.Text(ui.Muted(note))
			}
			d.Gap()
		} else {
			first.Auto()
		}
		d.Ask("Format", first)
		d.Gap()
		d.Ask("Mode", ui.Radio("Merge the keys", !seed, func() { seed = false }), " ", ui.Radio("Whole file, when missing", seed, func() { seed = true }))
		d.Gap()
		d.Ask("Wait while running", ui.Field{In: process, Name: "process", W: d.W, Hint: "text in its command line", Enter: save}.Ctl())
		d.Gap()
		d.Ask("Its lock, in ~", ui.Field{In: lock, Name: "lock", W: d.W, Hint: ".claude/settings.json.lock", Enter: save}.Ctl())
		d.Gap()
		d.Flow(send, ui.Button("Cancel", dlg.Close))
	}
	v.Show(dlg)
}

// ---- keyring ----

func (v *tab) keyring(d *ui.Doc, t theirs, entries []core.KeyringEntry, known []logic.KnownApp, can bool) {
	d.Gap()
	d.Line(ui.Strong("Keyring"))
	d.Text(ui.Muted("Passwords apps read from " + t.user + "'s keyring (GNOME Keyring), stored once the graphical session starts, in the login collection, only when missing or different. Never use it for a key an app made for itself (Brave Safe Storage): a new one breaks what it encrypts."))
	var rows []ui.Cells
	var used []string
	for _, e := range entries {
		used = append(used, e.Secret)
		secret := ui.L(ui.Code(e.Secret))
		if lacks(t.Host, e.Secret) {
			secret = append(secret, ui.Paint(ui.Yellow, " ▲ missing"))
		}
		r := ui.Row{Key: "entry:" + logic.AttributesText(e.Attributes)}
		if can {
			r.Items = []any{
				ui.Link("Edit", func() { v.entry(t, &e, e) }).Hint("Edit “" + e.Label + "”"), " ",
				ui.Link("Remove", func() { v.run(r.Key, func() { v.RemoveKeyringEntry(t.Name, t.user, e) }) }).Hint("Remove “" + e.Label + "” (the item already in the keyring stays)"),
			}
		}
		rows = append(rows, ui.Cells{Row: r, Cells: []ui.Line{ui.L(e.Label), ui.L(ui.Code(strings.ReplaceAll(logic.AttributesText(e.Attributes), "\n", " "))), secret}})
	}
	if len(rows) > 0 {
		d.Gap()
		d.Table([]ui.Head{{Text: "Label", Max: max(16, d.W/3)}, {Text: "Attributes", Grow: true}, {Text: "Secret", Max: 32}}, rows)
		v.missing(d, t, used)
	}
	switch {
	case can && t.Secrets != nil:
		items := []any{ui.Button("Add entry…", func() { v.entry(t, nil, core.KeyringEntry{}) }).Name("add-entry")}
		for _, a := range known {
			if a.Keyring != nil {
				items = append(items, ui.Link(a.Name+"'s password", func() { v.entry(t, nil, a.Keyring.KeyringEntry) }).Hint(a.Keyring.Note))
			}
		}
		d.Gap()
		d.Flow(items...)
	case can:
		d.Text(ui.Muted(t.Name + " has no sops-nix: keyring entries need its secrets (Settings → Secrets)."))
	}
}

var placeholder = regexp.MustCompile(`<[^>]+>`)

// entryProblem says why an entry cannot be saved, "" also while nothing is
// typed. others are the attributes of the user's other entries, as text.
func entryProblem(label, attrs, secret string, others []string) string {
	label, attrs = strings.TrimSpace(label), strings.TrimSpace(attrs)
	if label == "" && attrs == "" {
		return ""
	}
	if label == "" {
		return "Give it a label."
	}
	parsed, why := logic.ParseAttributes(attrs)
	switch {
	case why != "":
		return why
	case placeholder.MatchString(label + attrs):
		return "Replace each <…> with the real value, such as the server ID from Supersonic’s config.toml."
	case slices.Contains(others, logic.AttributesText(parsed)):
		return "Another entry has the same attributes."
	case secret == "":
		return "Pick the secret it stores."
	}
	return ""
}

// entry asks for a keyring entry, from what is known of it; was is the one it replaces.
func (v *tab) entry(t theirs, was *core.KeyringEntry, from core.KeyringEntry) {
	title, ok, old := "New keyring entry", "Add entry", map[string]string(nil)
	if was != nil {
		title, ok, old = "Edit “"+was.Label+"”", "Save", was.Attributes
	}
	label, attrs, secret := ui.NewInput(from.Label), ui.NewInput(logic.AttributesText(from.Attributes)), from.Secret
	attrs.Multi = true
	dlg := &app.Dialog{Title: title, W: 84}
	why := func() string {
		var others []string
		if m := v.Managed[t.Name]; m != nil {
			for _, e := range m.Home[t.user].Keyring {
				if was == nil || !maps.Equal(e.Attributes, old) {
					others = append(others, logic.AttributesText(e.Attributes))
				}
			}
		}
		return entryProblem(label.Text(), attrs.Text(), secret, others)
	}
	save := func() {
		parsed, _ := logic.ParseAttributes(attrs.Text())
		if label.Trim() == "" || why() != "" {
			return
		}
		v.run("entry", func() {
			if v.SetKeyringEntry(t.Name, t.user, core.KeyringEntry{Label: label.Trim(), Attributes: parsed, Secret: secret}, old) {
				dlg.Close()
			}
		})
	}
	dlg.Draw = func(d *ui.Doc) {
		d.Ask("Label", ui.Field{In: label, Name: "label", W: d.W, Hint: "Password for '…' on 'app'", Enter: save}.Ctl().Auto())
		d.Gap()
		d.Ask("Attributes, one key=value a line", ui.Field{In: attrs, Name: "attributes", W: d.W, Rows: 3, Hint: "service=supersonic ⏎ username=<server ID>"}.Ctl())
		d.Gap()
		d.Ask("Secret", v.secret(t.Host, "secret", secret, "Secret the entry stores", func(s string) { secret = s }))
		d.Gap()
		problem(d, why())
		d.Gap()
		d.Flow(ui.ButtonAs(ui.Primary, ok, save).Name("save").Off(label.Trim() == "" || why() != ""), ui.Button("Cancel", dlg.Close))
	}
	v.Show(dlg)
}
