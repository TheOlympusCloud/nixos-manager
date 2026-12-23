package settings

import (
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// secrets is this server's age key, the machines' keys, and the secrets' names;
// values only on request.
type secrets struct {
	*app.App
	st    app.Res[core.SecretsStatus]
	busy  string // the change under way: key, approve, remove, reencrypt, secret, comin, report, or a secret's <host>/<name>
	err   string
	errAt string // the change it is about, shown where that was asked for

	keyFor string // the machine whose key is being added or changed
	key    ui.Input
	target string // who gets the secret being written: "" every machine with a key, a machine, or module:<name>
	name   ui.Input
	value  ui.Input
	comin  ui.Input
	shown  map[string]string // values shown on request, by <host>/<name>
}

func newSecrets(a *app.App) *secrets {
	return &secrets{App: a, key: ui.Input{Multi: true}, value: ui.Input{Multi: true}, comin: ui.Input{Secret: true}, shown: map[string]string{}}
}

func (v *secrets) load() (core.SecretsStatus, error) {
	if v.Modules == nil {
		v.Go(v.LoadModules)
	}
	return v.API.Secrets()
}

func (v *secrets) fail(at string, err error) {
	v.err, v.errAt = "", at
	if err != nil {
		v.err = err.Error()
	}
}

// run makes a change, then shows it as a change of the working copy.
func (v *secrets) run(what string, change func() error, done string) bool {
	if v.busy != "" {
		return false
	}
	v.busy = what
	v.fail(what, nil)
	err := change()
	if err == nil {
		v.Toast(app.Toast{Kind: app.ToastOK, Text: done, Actions: v.ViewChanges()})
		v.All(func() {
			if st, err := v.API.Secrets(); err != nil {
				v.fail(what, err)
			} else {
				v.st.Set(st)
			}
		}, v.Refresh)
	} else {
		v.fail(what, err)
	}
	v.busy = ""
	return err == nil
}

func (v *secrets) keyed(host string) bool {
	return slices.ContainsFunc(v.st.Val.Machines, func(m core.SecretMachine) bool { return m.Name == host })
}

func (v *secrets) namesOf(host string) []string {
	for _, f := range v.st.Val.Files {
		if f.Host == host {
			return f.Names
		}
	}
	return nil
}

func (v *secrets) editKey(host string) {
	v.keyFor = host
	v.key.Set("")
	v.Focus("secrets/key", "text")
}

func (v *secrets) saveKey() {
	host := v.keyFor
	if v.run("key", func() error { _, err := v.API.SetMachineKey(host, v.key.Text()); return err }, host+" gets its secrets once this is committed and pushed") {
		v.keyFor = ""
		v.key.Set("")
	}
}

func (v *secrets) approve(m core.SecretMachine) {
	replaces := ""
	if v.keyed(m.Name) {
		replaces = " It replaces the key approved for " + m.Name + " now."
	}
	if v.Confirm(app.Spec{
		Title: "Approve " + m.Name + "'s key", OK: "Approve",
		Message: m.Fingerprint + ": is this " + m.Name + "'s SSH host key? Compare it with ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub on the machine. Whoever holds this key can read every secret " + m.Name + " gets." + replaces,
	}) {
		v.run("approve", func() error { _, err := v.API.SetMachineKey(m.Name, m.Key); return err }, "Approved "+m.Name+"'s key")
	}
}

func (v *secrets) removeKey(host string) {
	own := ""
	if n := len(v.namesOf(host)); n > 0 {
		own = ", and its " + logic.Plural(n, "own secret is", "own secrets are") + " deleted"
	}
	if v.Confirm(app.Spec{
		Title: "Remove " + host + "'s key", OK: "Remove", Danger: true,
		Message: host + " no longer gets secrets" + own + ". The secrets of every machine are encrypted again without it, with a new key, so it cannot open what is added later. Change the values it knew if it is not to be trusted. Settings of " + host + " that use a secret (an option set to its path) fail its check until you remove them.",
	}) {
		v.run("remove", func() error { return v.API.RemoveMachineKey(host) }, "Removed "+host+"'s key")
	}
}

// forWhom says who gets the secrets kept for host.
func forWhom(host string) string {
	switch module, ok := strings.CutPrefix(host, logic.Module); {
	case ok:
		return "for the machines with " + module + " on"
	case host != "":
		return "for " + host
	}
	return "for every machine with a key"
}

func (v *secrets) canSave() bool {
	n := v.name.Trim()
	return n != "" && logic.SecretNameProblem(n) == "" && v.value.Text() != "" && v.busy == ""
}

func (v *secrets) saveSecret() {
	host, n := v.target, v.name.Trim()
	if v.run("secret", func() error { return v.API.SetSecret(host, n, v.value.Text()) }, "Saved "+n+", encrypted, "+forWhom(host)) {
		v.name.Set("")
		v.value.Set("")
		delete(v.shown, host+"/"+n)
	}
}

func (v *secrets) deleteSecret(f core.SecretFile, n string) {
	k := f.Host + "/" + n
	if v.Confirm(app.Spec{
		Title: "Delete " + n, OK: "Delete", Danger: true,
		Message: "Delete " + n + " from " + f.Path + "? Machines lose /run/secrets/" + n + " with the next deployment.",
	}) && v.run(k, func() error { return v.API.DeleteSecret(f.Host, n) }, "Deleted "+n) {
		delete(v.shown, k)
	}
}

func (v *secrets) reveal(host, n string) {
	k := host + "/" + n
	value, err := v.API.RevealSecret(host, n)
	v.fail(k, err)
	if err == nil {
		v.shown[k] = value
	}
}

func (v *secrets) change(host, n string) {
	v.target = host
	v.name.Set(n)
	v.value.Set("")
	v.Focus("secrets/new", "value")
}

func (v *secrets) saveComin() {
	if v.comin.Trim() != "" && v.run("comin", func() error { return v.API.SetSecret("", logic.CominSecret, v.comin.Trim()) }, "Saved comin’s pull token, encrypted for every machine with a key") {
		v.comin.Set("")
	}
}

func (v *secrets) storeReports() {
	v.run("report", func() error { _, err := v.API.StoreReportTokens(nil); return err }, "Stored each machine’s report token as its secret")
}

// problem says why the change asked for here failed.
func (v *secrets) problem(d *ui.Doc, at ...string) {
	if slices.Contains(at, v.errAt) {
		failed(d, v.err)
	}
}

func (v *secrets) draw(d *ui.Doc) {
	v.st.Load(v.App, "", v.load)
	d.Text(ui.Muted("Passwords, tokens and keys for the machines, kept with sops-nix in the repository's "), ui.Code("secrets/"), ui.Muted(", encrypted for this server and the machines that get them. Each machine decrypts its own with its SSH host key into "), ui.Code("/run/secrets/<name>"), ui.Muted(". A change here is a change of the working copy: check, commit and push it as usual."))
	d.Gap()
	st := v.st.Val
	switch {
	case !v.st.Ready && v.st.Err != nil:
		failed(d, v.st.Err.Error())
		d.Flow(ui.Button("Try again", v.st.Again))
		return
	case !v.st.Ready:
		d.Busy("Loading…")
		return
	case len(st.Missing) > 0:
		d.Note(ui.Err, "Not found on the server: ", ui.Code(strings.Join(st.Missing, ", ")), ". The Nix package and the Docker image bring sops, age and ssh-to-age; a server run otherwise needs them on its PATH.")
		return
	}
	d.Pairs(ui.P("This server's key", fold(d.W-len("This server's key")-2, ui.Code(st.Recipient))...))
	d.Text(ui.Muted("Back up "), ui.Code(st.KeyFile), ui.Muted(": without it nobody can change these secrets (the machines keep theirs). Never put it in the repository."))
	if st.Stale {
		d.Gap()
		d.Note(ui.Warn, "Some secrets are not encrypted for exactly the machines' keys (a key or a file changed outside Settings, or a machine turned a module on or off).")
		label := "Re-encrypt"
		if v.busy == "reencrypt" {
			label = "Re-encrypting…"
		}
		d.Flow(ui.Button(label, func() {
			v.run("reencrypt", v.API.ReencryptSecrets, "Encrypted the secrets again for the machines’ keys")
		}).Name("reencrypt").Off(v.busy != ""))
	}
	v.problem(d, "reencrypt")
	d.Section("Machine keys")
	v.machineKeys(d, st)
	d.Section("Secrets")
	v.files(d, st)
	d.Section("Setup")
	v.setup(d, st)
}

func (v *secrets) machineKeys(d *ui.Doc, st core.SecretsStatus) {
	inFlake := map[string]bool{}
	for _, h := range v.Hosts() {
		inFlake[h.Name] = true
	}
	var rows []ui.Cells
	add := func(name string, note, key ui.Line, items ...any) {
		rows = append(rows, ui.Cells{Row: ui.Row{Key: "machine:" + name, Items: items}, Cells: []ui.Line{ui.L(ui.Strong(name), note), key}})
	}
	for _, m := range st.Machines {
		var note ui.Line
		remove := "Take its key away: it no longer gets secrets"
		if v.Model != nil && !inFlake[m.Name] {
			note = ui.L("  ", app.Badge(ui.Err, "not in the flake"))
			remove = "Remove its key so it no longer opens the shared secrets"
		}
		key := ui.L(ui.Code(m.Fingerprint))
		if m.Error != "" {
			key = ui.L(ui.Paint(ui.Red, "✖ "+m.Error))
		}
		add(m.Name, note, key,
			ui.Button("Change", func() { v.editKey(m.Name) }).Hint("Now "+m.Key),
			ui.Link("Remove", func() { v.removeKey(m.Name) }).Off(v.busy != "").Hint(remove))
	}
	var without []string
	for h := range inFlake {
		if !v.keyed(h) {
			without = append(without, h)
		}
	}
	slices.Sort(without)
	for _, h := range without {
		add(h, nil, ui.L(ui.Paint(ui.Yellow, "▲ No key: gets no secrets")), ui.Button("Add key", func() { v.editKey(h) }))
	}
	switch {
	case len(rows) == 0:
		d.Text(ui.Muted("No machines yet."))
	case d.W >= 108:
		d.Table([]ui.Head{{Text: "Machine"}, {Text: "SSH host key", Grow: true}}, rows)
	default: // a fingerprint has to be read whole
		for _, r := range rows {
			r.Text = r.Cells[0]
			d.Row(r.Row)
			d.Indent(2, func(d *ui.Doc) { d.Text(r.Cells[1]) })
		}
	}
	v.problem(d, "remove")
	if len(st.Proposed) > 0 {
		d.Gap()
		d.Frame(ui.Frame{Tone: ui.Warn, Title: "Keys waiting for approval"}, func(d *ui.Doc) { v.proposed(d, st) })
	}
	if v.keyFor != "" {
		d.Gap()
		d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) { d.In("key", func() { v.keyForm(d) }) })
	}
}

func (v *secrets) proposed(d *ui.Doc, st core.SecretsStatus) {
	d.Text(ui.Muted("In "), ui.Code("secrets/hosts/"), ui.Muted(" but not approved here (they came with a pull or an edit): nothing is encrypted for them until you approve one, and Re-encrypt writes back the approved key of a machine that has one."))
	d.Gap()
	for _, m := range st.Proposed {
		var differs any
		if v.keyed(m.Name) {
			differs = app.Badge(ui.Warn, "differs from its approved key")
		}
		if m.Error != "" {
			d.Flow(ui.Strong(m.Name), differs)
			failed(d, m.Error)
			continue
		}
		d.In("proposed:"+m.Name, func() {
			d.Flow(append(append([]any{ui.Strong(m.Name)}, fold(d.W, ui.Code(m.Fingerprint))...), differs, ui.Button("Approve", func() { v.approve(m) }).Off(v.busy != ""))...)
		})
	}
	v.problem(d, "approve")
}

func (v *secrets) keyForm(d *ui.Doc) {
	d.Ask("SSH host key of "+v.keyFor, ui.Field{In: &v.key, Name: "text", W: d.W, Rows: 2, Hint: "ssh-ed25519 AAAA… root@" + v.keyFor, Explain: "SSH host key of " + v.keyFor}.Ctl())
	d.Text(ui.Muted("On the machine: "), ui.Code("cat /etc/ssh/ssh_host_ed25519_key.pub"), ui.Muted(". From here, "), ui.Code("ssh-keyscan -t ed25519 "+v.keyFor), ui.Muted(" works too, but compare its fingerprint with the machine's ("),
		ui.Code("ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"), ui.Muted("): whoever holds this key gets the secrets."))
	v.problem(d, "key")
	d.Gap()
	label := "Save key"
	if v.busy == "key" {
		label = "Saving…"
	}
	d.Flow(ui.ButtonAs(ui.Primary, label, v.saveKey).Name("save").Off(v.key.Trim() == "" || v.busy != ""), ui.Link("Cancel", func() { v.keyFor = "" }))
}

func (v *secrets) files(d *ui.Doc, st core.SecretsStatus) {
	if len(st.Files) == 0 {
		d.Text(ui.Muted("No secrets yet."))
	}
	for _, f := range st.Files {
		d.In(f.Path, func() { v.file(d, f) })
		d.Gap()
	}
	d.Gap()
	d.Frame(ui.Frame{Kind: ui.Dash}, func(d *ui.Doc) { d.In("new", func() { v.form(d, st) }) })
}

func (v *secrets) file(d *ui.Doc, f core.SecretFile) {
	title := "Every machine with a key"
	switch {
	case f.Module != "":
		title = "Machines with module " + f.Module
	case f.Host != "":
		title = f.Host + " only"
	}
	head := []any{ui.Strong(title), ui.Muted(" " + f.Path)}
	if f.Module != "" {
		opened := "No machine opens it yet"
		if len(f.Machines) > 0 {
			opened = "Opened by " + strings.Join(f.Machines, ", ")
		}
		head = append(head, ui.Muted(" "+opened))
	}
	d.Flow(head...)
	if f.Locked {
		d.Note(ui.Err, ui.Paint(ui.Red, "This server cannot open it"), ui.Muted(": it was encrypted without this server's key. Restore the key it was made with."))
	}
	if f.Host != "" && f.Module == "" && !v.keyed(f.Host) {
		d.Note(ui.Off, "No key for "+f.Host, ui.Muted(": add its key, or delete the file."))
	}
	if note := logic.ModuleSecretsNote(f); note != "" {
		if f.Stale {
			note += ": Re-encrypt"
		}
		d.Note(ui.Warn, note+".")
	}
	failed(d, f.Error)
	for _, n := range f.Names {
		k := f.Host + "/" + n
		value, open := v.shown[k]
		items := []any{ui.Link("Show", func() { v.reveal(f.Host, n) }).Name("show").Off(f.Locked)}
		if open {
			items = []any{ui.Link("Copy", func() { v.Copy(value, n) }), " ", ui.Link("Hide", func() { delete(v.shown, k) }).Name("show")}
		}
		d.Row(ui.Row{Key: n, Text: ui.L("  ", ui.Code(n)), Items: append(items, " ",
			ui.Link("Change", func() { v.change(f.Host, n) }).Off(f.Locked), " ",
			ui.Link("Delete", func() { v.deleteSecret(f, n) }).Off(f.Locked || v.busy != ""))})
		if open {
			d.Indent(2, func(d *ui.Doc) { output(d, "value:"+n, value, 4, false) })
		}
		v.problem(d, k)
	}
}

// targets are who a secret can be for, and how that reads.
func (v *secrets) targets(st core.SecretsStatus) (hosts, labels []string) {
	hosts, labels = []string{""}, []string{"Every machine with a key"}
	for _, m := range st.Machines {
		hosts, labels = append(hosts, m.Name), append(labels, m.Name+" only")
	}
	for _, m := range v.Modules {
		hosts, labels = append(hosts, logic.Module+m.Name), append(labels, "Machines with module "+m.Name)
	}
	return hosts, labels
}

func (v *secrets) form(d *ui.Doc, st core.SecretsStatus) {
	hosts, names := v.targets(st)
	at := slices.Index(hosts, v.target)
	who := v.target + " only" // a machine that lost its key
	if at >= 0 {
		who = names[at]
	}
	labelled(d, "For", ui.Choice("for", who, func() {
		if i := v.Pick("For", names, at); i >= 0 {
			v.target = hosts[i]
		}
	}))
	labelled(d, "Name", ui.Field{In: &v.name, Name: "name", W: min(60, d.W-labelW-1), Hint: "wifi-password", Enter: func() { v.Focus("secrets/new", "value") }}.Ctl())
	n := v.name.Trim()
	if why := logic.SecretNameProblem(n); why != "" {
		d.Indent(labelW+1, func(d *ui.Doc) { failed(d, why) })
	} else {
		if n == "" {
			n = "<name>"
		}
		hint(d, "On the machine: "+logic.SecretPath(n, false))
	}
	d.Ask("Value", ui.Field{In: &v.value, Name: "value", W: d.W, Rows: 2, Hint: "Encrypted before it is written; replaces the value of a secret with this name", Explain: "The secret's value"}.Ctl())
	v.problem(d, "secret")
	d.Gap()
	save := "Save secret"
	if v.busy == "secret" {
		save = "Saving…"
	}
	d.Flow(ui.ButtonAs(ui.Primary, save, v.saveSecret).Name("save").Off(!v.canSave()))
}

func (v *secrets) setup(d *ui.Doc, st core.SecretsStatus) {
	set, paste := "not set", "Forgejo access token"
	if slices.Contains(v.namesOf(""), logic.CominSecret) {
		set, paste = "saved", "saved: paste a new token to replace it"
	}
	d.Line(ui.Strong("Private repository"))
	d.Text(ui.Muted("comin on each machine pulls with a read-only Forgejo token, kept as "), ui.Code(logic.CominSecret), ui.Muted(" for every machine with a key ("+set+"). In Forgejo: "), ui.Strong("Settings → Applications → Generate new token"),
		ui.Muted(", as a user who can read the repository, with the "), ui.Strong("repository"), ui.Muted(" permission "), ui.Strong("Read"), ui.Muted(". The starter fleet's "), ui.Code("modules/common.nix"), ui.Muted(" points comin at it; a machine needs it before its first pull of a private repository."))
	save, store := "Save token", "Store every machine’s token"
	switch v.busy {
	case "comin":
		save = "Saving…"
	case "report":
		store = "Storing…"
	}
	d.Flow(
		ui.Field{In: &v.comin, Name: "comin", W: min(60, d.W), Hint: paste, Explain: "comin's pull token", Enter: v.saveComin}.Ctl(),
		ui.Button(save, v.saveComin).Name("save-comin").Off(v.comin.Trim() == "" || v.busy != ""))
	v.problem(d, "comin")
	d.Gap()

	d.Line(ui.Strong("Report tokens"))
	stored := ""
	if len(st.Machines) > 0 {
		var have []string
		for _, m := range st.Machines {
			if slices.Contains(v.namesOf(m.Name), logic.ReportSecret) {
				have = append(have, m.Name)
			}
		}
		if stored = " Stored for: none yet."; len(have) > 0 {
			stored = " Stored for: " + strings.Join(have, ", ") + "."
		}
	}
	d.Text(ui.Muted("Each machine's own report token (Deployments) as its secret "), ui.Code(logic.ReportSecret), ui.Muted(", instead of copying it over SSH; the starter fleet's "), ui.Code("modules/secrets.nix"), ui.Muted(" points the report hook at it. "),
		ui.Strong("New tokens for every machine"), ui.Muted(" stores the new ones again for the machines that have theirs here."+stored))
	d.Flow(ui.Button(store, v.storeReports).Name("store").Off(len(st.Machines) == 0 || v.busy != ""))
	v.problem(d, "report")
}
