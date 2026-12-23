package machine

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

type users struct {
	*page
	q    answers
	busy string // the edit under way: a user and what of it
}

const passwordLogins = "services.openssh.settings.PasswordAuthentication"

func userPath(user string, rest ...string) []string {
	return append([]string{"users", "users", user}, rest...)
}
func keysPath(user string) []string   { return userPath(user, "openssh", "authorizedKeys", "keys") }
func groupsPath(user string) []string { return userPath(user, "extraGroups") }

// created are the users made here that the evaluation does not show yet.
func (v *users) created(h *core.Host) []core.User {
	value, _ := v.ManagedValue(h.Name, []string{"users", "users"})
	all, _ := value.(map[string]any)
	var out []core.User
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if u, _ := all[name].(map[string]any); u["isNormalUser"] == true && !evaluated(h, name) {
			about, _ := u["description"].(string)
			out = append(out, core.User{Name: name, Description: about})
		}
	}
	return out
}

func evaluated(h *core.Host, user string) bool {
	return slices.ContainsFunc(h.Users, func(u core.User) bool { return u.Name == user })
}

func (v *users) all(h *core.Host) []core.User { return append(slices.Clone(h.Users), v.created(h)...) }

func (v *users) createdHere(h *core.Host, user string) bool {
	on, _ := v.ManagedValue(h.Name, userPath(user, "isNormalUser"))
	return on == true
}

// list is a user's groups or keys to edit; false while they are not known:
// still being read, the read failed, or past the 40 options of a question.
func (v *users) list(h *core.Host, user string, path []string) ([]string, bool) {
	return logic.EditableList(v.effective(&v.q, path), !evaluated(h, user))
}

// groups are what to show: the list to edit, else the last evaluation's.
func (v *users) groups(h *core.Host, u core.User) []string {
	if now, ok := v.list(h, u.Name, groupsPath(u.Name)); ok {
		return now
	}
	return u.Groups
}

func (v *users) passwordsOff(h *core.Host) bool {
	if e := v.effective(&v.q, strings.Split(passwordLogins, ".")); e != nil && e.State == "value" {
		return e.Value == false
	}
	on := h.Checks.SSHPasswordAuthentication
	return on != nil && !*on
}

// lastAdmin says whether nobody else could use sudo.
func (v *users) lastAdmin(h *core.Host, user string) bool {
	var admins []string
	for _, u := range v.all(h) {
		if slices.Contains(v.groups(h, u), "wheel") {
			admins = append(admins, u.Name)
		}
	}
	return len(admins) == 1 && admins[0] == user
}

func (v *users) Draw(d *ui.Doc) {
	h := v.host()
	names := []string{passwordLogins}
	for _, u := range h.Users {
		names = append(names, logic.PathName(keysPath(u.Name)), logic.PathName(groupsPath(u.Name)))
	}
	v.q.ask(v.page, names)
	switch {
	case v.editable(h):
		d.Text(ui.Muted("Users and their SSH keys. Changes are kept in "), ui.Code(*h.ManagedFile), ui.Muted(" and win over hand-written Nix; groups and keys are written as whole lists."))
		d.Flow(ui.ButtonAs(ui.Primary, "Add user", func() { v.add(h) }))
	case h.ManagedFile != nil:
		d.Busy(ui.Muted("Reading " + *h.ManagedFile + "…"))
	default:
		d.Text(ui.Muted("Users of " + h.Name + ", as evaluated. " + h.Name + " is Code only: change users in its Nix files, or turn on editing."))
		d.Flow(v.turnOn("Turn on editing", h))
	}
	d.Gap()
	all := v.all(h)
	if len(all) == 0 {
		d.Text(ui.Muted("No normal users are defined on " + h.Name + "."))
	}
	d.Grid(52, len(all), func(i int, d *ui.Doc) {
		d.In("user:"+all[i].Name, func() { v.user(d, h, all[i]) })
		d.Gap()
	})
}

const labels = 10 // the names of a user's parts

func (v *users) user(d *ui.Doc, h *core.Host, u core.User) {
	pending := !evaluated(h, u.Name)
	f := ui.Frame{Title: u.Name}
	switch {
	case pending:
		f.Kind, f.Tag = ui.Dash, "Pending evaluation"
	case v.createdHere(h, u.Name):
		f.Tag = "Created here"
	}
	d.Frame(f, func(d *ui.Doc) {
		if u.Description != "" {
			d.Text(ui.Muted(u.Description))
			d.Gap()
		}
		labelled(d, "Groups", labels, func(d *ui.Doc) { v.groupList(d, h, u) })
		d.Gap()
		labelled(d, "SSH keys", labels, func(d *ui.Doc) { v.keyList(d, h, u.Name, pending) })
		d.Gap()
		if u.Home != nil {
			labelled(d, "Programs", labels, func(d *ui.Doc) { d.Text(words(ui.GPrograms, u.Home.Programs)) })
			labelled(d, "Packages", labels, func(d *ui.Doc) { d.Text(words(ui.FgStrong, u.Home.Packages)) })
			d.Gap()
			d.Text(ui.Muted("home-manager: " + logic.Plural(len(u.Home.Programs), "program") + ", " + logic.Plural(len(u.Home.Packages), "package")))
		} else if !pending {
			d.Text(ui.Muted("No home-manager configuration."))
		}
		if v.editable(h) && v.createdHere(h, u.Name) {
			d.Gap()
			d.Flow(ui.ButtonAs(ui.Danger, "Remove user", func() { v.remove(h, u.Name) }).Off(v.busy == u.Name+":remove"))
		}
	})
}

func (v *users) groupList(d *ui.Doc, h *core.Host, u core.User) {
	_, known := v.list(h, u.Name, groupsPath(u.Name))
	can, busy := known && v.editable(h), v.busy == u.Name+":groups"
	groups := v.groups(h, u)
	var chips []any
	for _, g := range groups {
		c := ui.FgStrong
		if g == "wheel" {
			c = ui.Yellow
		}
		if !can {
			chips = append(chips, ui.L(ui.Paint(c, g), " "))
			continue
		}
		note := ""
		if i := slices.IndexFunc(logic.CommonGroups, func(x logic.UserGroup) bool { return x.Name == g }); i >= 0 {
			note = " (" + logic.CommonGroups[i].Note + ")"
		}
		chips = append(chips, ui.LinkOn(ui.L(ui.Paint(c, g), ui.Muted(" ×"), " "), func() { v.leave(h, u, g) }).Name("group:"+g).Off(busy).Hint("Remove "+u.Name+" from "+g+note))
	}
	if len(groups) == 0 {
		chips = append(chips, ui.Muted("none "))
	}
	if can {
		chips = append(chips, ui.Link("+ Group", func() { v.join(h, u) }).Off(busy).Hint("Add a group to "+u.Name))
	}
	d.Flow(chips...)
	v.source(d, groupsPath(u.Name))
}

func (v *users) source(d *ui.Doc, path []string) {
	if e := v.effective(&v.q, path); e != nil && e.State == "value" {
		d.Flow(v.SourceTag(e.Source, e.Pending))
	}
}

func (v *users) keyList(d *ui.Doc, h *core.Host, user string, pending bool) {
	if v.q.last == nil && v.q.err == "" && !pending {
		d.Busy(ui.Muted("Reading the keys…"))
		return
	}
	keys, known := v.list(h, user, keysPath(user))
	can, busy := known && v.editable(h), v.busy == user+":keys"
	for i, k := range keys {
		s := logic.KeySummary(k)
		if s.Comment == "" {
			s.Comment = "no comment"
		}
		var remove *ui.Ctl
		if can {
			remove = ui.LinkOn(ui.L(ui.Muted("×")), func() { v.removeKey(h, user, k) }).Name("remove").Off(busy).Hint("Remove this key: " + k)
		}
		d.Row(ui.Row{Key: fmt.Sprint("key:", i), Text: ui.L(ui.Paint(ui.Accent, "¤ "), ui.Code(s.Type), " ", s.Comment), Items: []any{ui.Faint("…" + s.Tail), remove}})
	}
	switch {
	case len(keys) > 0:
	case known && v.passwordsOff(h):
		d.Note(ui.Warn, "No key, and password logins are off: this user cannot log in over SSH.")
	case known:
		d.Text(ui.Muted("No authorized keys."))
	case v.q.err != "":
		d.Text(ui.Muted("Could not read the keys (" + v.q.err + "), so they cannot be changed here."))
		d.Flow(ui.Link("Try again", v.RetryValues))
	default:
		d.Text(ui.Muted("The keys are not known yet, so they cannot be changed here."))
	}
	if can {
		d.Flow(ui.Link("+ Add key", func() { v.addKey(h, user) }).Off(busy))
	}
	v.source(d, keysPath(user))
}

// run makes one edit; key names it while it is under way.
func (v *users) run(key string, edit func() bool) bool {
	v.busy = key
	defer func() { v.busy = "" }()
	return edit()
}

// ---- groups ----

var groupName = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)

func (v *users) join(h *core.Host, u core.User) {
	path := groupsPath(u.Name)
	q := question{title: "Add a group to " + u.Name, label: "Group to add", hint: "networkmanager", ok: "Add", busy: "Adding…", need: true}
	for _, g := range logic.CommonGroups {
		if !slices.Contains(v.groups(h, u), g.Name) {
			q.offers = append(q.offers, offer{g.Name, g.Note})
		}
	}
	q.problem = func(g string) string {
		if !groupName.MatchString(g) {
			return "Lowercase letters, digits, - and _, starting with a letter or _."
		}
		if slices.Contains(v.groups(h, u), g) {
			return u.Name + " is already in " + g + "."
		}
		return ""
	}
	q.save = func(g string) bool {
		now, ok := v.list(h, u.Name, path)
		return ok && v.run(u.Name+":groups", func() bool {
			return v.SetOption(h.Name, path, append(slices.Clone(now), g), "Added "+u.Name+" to "+g+" on "+h.Name)
		})
	}
	v.ask(q)
}

func (v *users) leave(h *core.Host, u core.User, group string) {
	if group == "wheel" && v.lastAdmin(h, u.Name) && !v.Confirm(app.Spec{
		Title: "Remove " + u.Name + " from wheel?", OK: "Remove from wheel", Danger: true,
		Message: u.Name + " is the only administrator on " + h.Name + ". Without wheel, nobody can use sudo there once this is deployed.",
	}) {
		return
	}
	now, ok := v.list(h, u.Name, groupsPath(u.Name))
	if !ok {
		return
	}
	v.run(u.Name+":groups", func() bool {
		return v.SetOption(h.Name, groupsPath(u.Name), without(now, group), "Removed "+u.Name+" from "+group+" on "+h.Name)
	})
}

func without(xs []string, x string) []string {
	return slices.DeleteFunc(slices.Clone(xs), func(y string) bool { return y == x })
}

// ---- SSH keys ----

func keyOrA(key string) string {
	if c := logic.KeySummary(key).Comment; c != "" {
		return c
	}
	return "a key"
}

// keysToAdd reads pasted keys, or says why they cannot be added to those there are; both are empty for no text.
func keysToAdd(text string, now []string) (keys []string, problem string) {
	if strings.TrimSpace(text) == "" {
		return nil, ""
	}
	if keys, problem = logic.ParseSSHKeys(text); problem != "" {
		return nil, problem
	}
	data := func(k string) string { return strings.Fields(k + " - -")[1] }
	for _, k := range keys {
		if slices.ContainsFunc(now, func(x string) bool { return data(x) == data(k) }) {
			return nil, "This key is already there."
		}
	}
	return keys, ""
}

func (v *users) addKey(h *core.Host, user string) {
	in := &ui.Input{Multi: true}
	dlg := &app.Dialog{Title: "Add a key to " + user, W: 90}
	add := func() {
		now, known := v.list(h, user, keysPath(user))
		keys, _ := keysToAdd(in.Text(), now)
		if !known || len(keys) == 0 || v.busy != "" {
			return
		}
		what := keyOrA(keys[0])
		if len(keys) > 1 {
			what = fmt.Sprint(len(keys), " keys")
		}
		if v.run(user+":keys", func() bool {
			return v.SetOption(h.Name, keysPath(user), append(slices.Clone(now), keys...), "Added "+what+" to "+user+" on "+h.Name)
		}) {
			dlg.Close()
		}
	}
	dlg.Draw = func(d *ui.Doc) {
		now, _ := v.list(h, user, keysPath(user))
		keys, problem := keysToAdd(in.Text(), now)
		d.Text(ui.Muted("Public key for " + user))
		d.Flow(ui.Field{In: in, Name: "key", W: d.W, Rows: 4, Hint: "ssh-ed25519 AAAA… " + user + "@laptop", Explain: "One key per line; Tab goes on to the button"}.Ctl().Auto())
		if problem != "" {
			d.Note(ui.Err, ui.Paint(ui.Red, problem))
		}
		d.Gap()
		d.Flow(ui.ButtonAs(ui.Primary, "Add key", add).Off(len(keys) == 0 || v.busy != ""), ui.Button("Cancel", dlg.Close))
	}
	v.Show(dlg)
}

func (v *users) removeKey(h *core.Host, user, key string) {
	now, _ := v.list(h, user, keysPath(user))
	if len(without(now, key)) == 0 && v.passwordsOff(h) && !v.Confirm(app.Spec{
		Title: "Remove " + user + "'s only key?", OK: "Remove the key", Danger: true,
		Message: "Password logins are off on " + h.Name + ", so " + user + " cannot log in over SSH without a key.",
	}) {
		return
	}
	now, ok := v.list(h, user, keysPath(user))
	if !ok {
		return
	}
	v.run(user+":keys", func() bool {
		return v.SetOption(h.Name, keysPath(user), without(now, key), "Removed "+keyOrA(key)+" from "+user+" on "+h.Name)
	})
}

// ---- add and remove users ----

func (v *users) add(h *core.Host) {
	name, about, keys := &ui.Input{}, &ui.Input{}, &ui.Input{Multi: true}
	groups := []string{"wheel"}
	dlg := &app.Dialog{Title: "New user on " + h.Name, Kind: ui.Heavy, W: 90}
	check := func() (parsed []string, badName, badKeys string) {
		var taken []string
		for _, u := range v.all(h) {
			taken = append(taken, u.Name)
		}
		parsed, badKeys = keysToAdd(keys.Text(), nil)
		return parsed, logic.UserNameProblem(name.Trim(), taken), badKeys
	}
	add := func() {
		parsed, badName, badKeys := check()
		if name.Trim() == "" || badName != "" || badKeys != "" || v.busy != "" {
			return
		}
		user := map[string]any{"isNormalUser": true, "extraGroups": groups}
		if about.Trim() != "" {
			user["description"] = about.Trim()
		}
		if len(parsed) > 0 {
			user["openssh"] = map[string]any{"authorizedKeys": map[string]any{"keys": parsed}}
		}
		if v.run("add", func() bool {
			return v.SetOption(h.Name, userPath(name.Trim()), user, "Added user "+name.Trim()+" to "+h.Name)
		}) {
			dlg.Close()
		}
	}
	dlg.Draw = func(d *ui.Doc) {
		parsed, badName, badKeys := check()
		wrong := func(problem string) {
			if problem != "" {
				d.Note(ui.Err, ui.Paint(ui.Red, problem))
			}
		}
		d.Ask("User name", ui.Field{In: name, Name: "name", W: min(34, d.W), Hint: "alice", Enter: add}.Ctl().Auto())
		wrong(badName)
		d.Gap()
		d.Ask("Full name (optional)", ui.Field{In: about, Name: "description", W: min(34, d.W), Hint: "Alice Example", Enter: add}.Ctl())
		d.Gap()
		var picks []any
		for _, g := range logic.CommonGroups {
			on := slices.Contains(groups, g.Name)
			picks = append(picks, ui.Check(g.Name, on, func() {
				if on {
					groups = without(groups, g.Name)
				} else {
					groups = append(groups, g.Name)
				}
			}).Hint(g.Note), " ")
		}
		d.Ask("Groups", picks...)
		if slices.Contains(groups, "wheel") {
			d.Text(ui.Muted("wheel makes the user an administrator (sudo)."))
		} else {
			d.Text(ui.Muted("Not in wheel: no sudo."))
		}
		d.Gap()
		d.Ask("Authorized SSH keys (one per line)", ui.Field{In: keys, Name: "keys", W: d.W, Rows: 3, Hint: "ssh-ed25519 AAAA… alice@laptop"}.Ctl())
		switch {
		case badKeys != "":
			wrong(badKeys)
		case len(parsed) > 0:
			d.Text(ui.Muted(logic.Plural(len(parsed), "key")))
		default:
			hint := "No key: the user logs in with a password set on the machine (passwd)."
			if v.passwordsOff(h) {
				hint += " Password logins over SSH are off on this machine."
			}
			d.Text(ui.Muted(hint))
		}
		d.Gap()
		label := "Add user"
		if v.busy == "add" {
			label = "Adding…"
		}
		d.Flow(ui.ButtonAs(ui.Primary, label, add).Name("add").Off(name.Trim() == "" || badName != "" || badKeys != "" || v.busy != ""), ui.Button("Cancel", dlg.Close))
	}
	v.Show(dlg)
}

func (v *users) remove(h *core.Host, user string) {
	message := "The account goes with the next deploy; its home folder stays on the disk."
	if v.lastAdmin(h, user) {
		message = user + " is the only administrator (wheel) on " + h.Name + ": after this, nobody can use sudo there. " + message
	}
	if v.Confirm(app.Spec{Title: "Remove " + user + " from " + h.Name + "?", Message: message, OK: "Remove user", Danger: true}) {
		v.run(user+":remove", func() bool {
			return v.UnsetOption(h.Name, userPath(user), "Removed user "+user+" from "+h.Name)
		})
	}
}
