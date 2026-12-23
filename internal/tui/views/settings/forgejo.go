package settings

import (
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// forgejo is the remote, the deploy key, the connection test and the push
// webhook, as numbered steps.
type forgejo struct {
	*app.App
	st     app.Res[core.ForgejoState]
	tested bool // once by itself, when the page opens
	check  *core.Check
	busy   string // remote, test, key, adopt, web, other or status

	url, web, other, token             ui.Input
	urlErr, webErr, otherErr, tokenErr string
	editWeb, editOther                 bool
	showSecret                         bool
}

func newForgejo(a *app.App) *forgejo {
	return &forgejo{App: a, other: ui.Input{Multi: true}, token: ui.Input{Secret: true}}
}

func (v *forgejo) load() (core.ForgejoState, error) {
	st, err := v.API.Forgejo()
	if err == nil {
		if v.url.Text() == "" {
			v.url.Set(st.Remote)
		}
		if !v.tested && st.Remote != "" {
			v.Go(v.test)
		}
		v.tested = true
	}
	return st, err
}

func (v *forgejo) test() {
	v.busy = "test"
	c, err := v.API.TestForgejo()
	v.busy = ""
	if err != nil {
		v.Report(err, "Test failed")
	} else {
		v.check = &c
		if c.HostKey != "" {
			v.st.Val.HostKey = c.HostKey
		}
	}
	v.Refresh() // the test fetches: ahead and behind may have moved
}

// save runs an edit of these settings; why it was refused goes to problem.
func (v *forgejo) save(what string, problem *string, edit func() (core.ForgejoState, error)) bool {
	if v.busy != "" {
		return false
	}
	v.busy, *problem = what, ""
	st, err := edit()
	if err == nil {
		v.st.Set(st)
		if what == "remote" || what == "web" { // other views link to them
			err = v.readInfo()
		}
	}
	v.busy = ""
	if err != nil {
		*problem = err.Error()
	}
	return err == nil
}

// readInfo reads the remote and its web address again.
func (v *forgejo) readInfo() error {
	info, err := v.API.Info()
	if err == nil {
		v.Info = &info
	}
	return err
}

func (v *forgejo) canSaveRemote() bool {
	return v.url.Trim() != "" && v.url.Trim() != v.st.Val.Remote && v.busy == ""
}

func (v *forgejo) saveRemote() {
	if v.canSaveRemote() && v.save("remote", &v.urlErr, func() (core.ForgejoState, error) { return v.API.SetForgejoRemote(v.url.Trim()) }) {
		v.url.Set(v.st.Val.Remote)
		v.check = nil
		v.test()
	}
}

func (v *forgejo) createKey() {
	v.busy = "key"
	st, err := v.API.CreateForgejoKey()
	v.busy = ""
	if err != nil {
		v.Report(err, "Cannot create the key")
		return
	}
	v.st.Set(st)
}

func (v *forgejo) adopt() {
	if !v.Confirm(app.Spec{
		Title:   "Use the Forgejo repository?",
		Message: "The starter files in this working copy are replaced by the repository on Forgejo. Nothing was committed here, so no history is lost; the replaced files are kept in git (refs/nixmgr/starter-backup) in case you need them.",
		OK:      "Use the Forgejo repository",
	}) {
		return
	}
	v.busy = "adopt"
	out, err := v.API.AdoptForgejo()
	if err != nil {
		v.Alert(app.Spec{Title: "Nothing was replaced", Message: err.Error()})
	} else {
		v.Toast(app.Toast{Kind: app.ToastOK, Title: "Connected to Forgejo", Text: out})
	}
	v.busy = ""
	v.readInfo() // when it fails the last one stays
	v.Refresh()
	v.LogVersion++
	v.test()
}

func (v *forgejo) push() {
	v.PullOrPush("push")
	v.test()
}

func (v *forgejo) saveWeb() {
	if v.save("web", &v.webErr, func() (core.ForgejoState, error) { return v.API.SetForgejoWeb(v.web.Trim()) }) {
		v.editWeb = false
	}
}

func (v *forgejo) saveOther() {
	if v.save("other", &v.otherErr, func() (core.ForgejoState, error) {
		return v.API.SetForgejoOther(strings.Split(v.other.Text(), "\n"))
	}) {
		v.editOther = false
	}
}

// saveToken keeps the token for commit statuses, or with "" removes it; the
// links in Forgejo open the address this console uses.
func (v *forgejo) saveToken(token string) {
	console := ""
	if token != "" {
		console = v.API.Base
	}
	if v.save("status", &v.tokenErr, func() (core.ForgejoState, error) { return v.API.SetForgejoStatus(token, console) }) {
		v.token.Set("")
	}
}

func (v *forgejo) draw(d *ui.Doc) {
	v.st.Load(v.App, "", v.load)
	st := v.st.Val
	tone, title := ui.Off, ""
	if v.check != nil {
		label := logic.CheckTitle[v.check.Result]
		tone, title = app.ToneOf(label.Tone), label.Title
		if v.check.Next == "unrelated" {
			tone, title = ui.Warn, "Connected · unrelated history"
		}
	}
	head := []any{}
	switch {
	case v.busy == "test":
		head = append(head, d.Spin(), "Testing…")
	case v.check != nil:
		head = append(head, app.Badge(tone, title))
	}
	if st.Web != "" {
		head = append(head, ui.Button("Open in Forgejo ↗", func() { v.OpenURL(st.Web) }))
	}
	d.Flow(head...)
	d.Text(ui.Muted("nixos-manager clones, commits and pushes to this repository, and every machine's comin pulls from it: a push here is a deploy."))
	if v.st.Err != nil {
		failed(d, v.st.Err.Error())
		d.Flow(ui.Button("Try again", v.st.Again))
	}
	if !v.st.Ready {
		if v.st.Err == nil {
			d.Busy("Loading…")
		}
		return
	}
	optional := ui.Faint("optional")
	d.Section("1 Repository")
	v.repository(d, st)
	d.Section("2 Deploy key")
	v.deployKey(d, st)
	d.Section("3 Connection")
	v.connection(d, st, tone, title)
	d.Section("4 Push webhook", optional)
	v.webhook(d, st)
	d.Section("5 Web address")
	v.webAddress(d, st)
	d.Section("6 Other addresses of this repository", optional)
	v.others(d, st)
	d.Section("7 Commit statuses", optional)
	v.statuses(d, st)
}

func (v *forgejo) repository(d *ui.Doc, st core.ForgejoState) {
	label := "Save"
	switch {
	case v.busy == "remote":
		label = "Saving…"
	case st.Remote != "":
		label = "Change"
	}
	d.Flow(
		ui.Field{In: &v.url, Name: "url", W: min(80, d.W), Hint: "ssh://git@forgejo.lan:2222/you/nixos-config.git", Explain: "Repository URL", Enter: v.saveRemote}.Ctl(),
		ui.Button(label, v.saveRemote).Name("save-url").Off(!v.canSaveRemote()))
	failed(d, v.urlErr)
	d.Text(ui.Muted("SSH, recommended: "), ui.Code("ssh://git@host:2222/owner/repo.git"), ui.Muted(" or "), ui.Code("git@host:owner/repo.git"), ui.Muted(". HTTPS: "),
		ui.Code("https://host/owner/repo.git"), ui.Muted(", with the token in a git credential helper, never in the URL."))
	if st.EnvRemote {
		d.Note(ui.Info, ui.Code("NIXMGR_REMOTE"), " sets the remote at every start. Change it there as well, or a change made here lasts until the next restart.")
	}
}

func (v *forgejo) deployKey(d *ui.Doc, st core.ForgejoState) {
	switch {
	case st.Kind == "local":
		d.Text(ui.Muted("This remote is a folder on this server, so git needs no key."))
	case st.Kind != "ssh" && (st.Remote != "" || st.Kind != ""):
		d.Text(ui.Muted("This remote does not use SSH: git takes the credentials from its credential helper (see the README). The deploy key is for SSH remotes."))
	case st.SSH == "env":
		d.Text(ui.Code("GIT_SSH_COMMAND"), ui.Muted(" is set on the server, so git uses that command and its key; a deploy key managed here would not be used."))
	case st.SSH == "home" && st.Key == nil:
		d.Text(ui.Muted("git uses the SSH key in "), ui.Code("~/.ssh"), ui.Muted(" on this server. To manage the key here instead:"))
		label := "Create a deploy key"
		if v.busy == "key" {
			label = "Creating…"
		}
		d.Flow(ui.Button(label, v.createKey).Name("create-key").Off(v.busy != ""))
	case st.Key != nil:
		d.Text(ui.Code(st.Key.Public))
		d.Flow(ui.Button("Copy", func() { v.Copy(st.Key.Public, "the public key") }).Name("copy-key"))
		d.Text(ui.Muted("Fingerprint "), ui.Code(st.Key.Fingerprint), ui.Muted(". Only this public half leaves the server."))
		numbered(d,
			ui.L("In Forgejo, open the repository → ", ui.Strong("Settings"), " → ", ui.Strong("Deploy keys"), " → ", ui.Strong("Add deploy key"), "."),
			ui.L("Paste the key, name it nixos-manager, tick ", ui.Strong("Enable write access"), ", and add it."))
	}
}

func (v *forgejo) connection(d *ui.Doc, st core.ForgejoState, tone ui.Tone, title string) {
	label, why := "Test connection", ""
	if v.busy == "test" {
		label = "Testing…"
	}
	if st.Remote == "" {
		why = "Save the repository URL first."
	}
	d.Flow(ui.Button(label, v.test).Name("test").Off(st.Remote == "" || v.busy != ""), ui.Muted(why))
	if c := v.check; c != nil && v.busy != "test" {
		d.Frame(ui.Frame{Tone: tone, Title: title}, func(d *ui.Doc) { v.result(d, st, *c) })
	}
	if st.HostKey != "" {
		d.Text(ui.Muted("Host key recorded on first contact: "), ui.Code(st.HostKey))
	}
}

func (v *forgejo) result(d *ui.Doc, st core.ForgejoState, c core.Check) {
	d.Text(c.Message)
	if len(c.Branches) > 0 {
		items := []any{ui.Muted("Branches")}
		for _, b := range c.Branches {
			items = append(items, ui.L(ui.Paint(ui.Accent, "⎇ "), ui.Code(b)))
		}
		d.Flow(items...)
	}
	if c.Result == "host_key_changed" {
		if forget := logic.ForgetHostKey(st.Remote, st.KnownHosts); forget != "" {
			d.Text(ui.Code(forget))
			d.Flow(ui.Button("Copy", func() { v.Copy(forget, "the command") }).Name("copy-forget"))
		}
	}
	switch c.Next {
	case "adopt":
		label := "Use the Forgejo repository"
		if v.busy == "adopt" {
			label = "Replacing…"
		}
		d.Flow(ui.ButtonAs(ui.Primary, label, v.adopt).Name("adopt").Off(v.busy != ""), ui.Muted("Replaces the starter files; they stay in git as a backup."))
	case "push":
		label := "Push"
		if v.Busy == "push" {
			label = "Pushing…"
		}
		d.Flow(ui.ButtonAs(ui.Primary, label, v.push).Name("push").Off(v.Busy != "" || v.busy != ""), ui.Link("Commit first in Changes", func() { v.Open("changes") }))
	}
	if c.Detail != "" {
		folded := v.Folded("forgejo:git", true)
		d.Flow(ui.LinkOn(ui.L(app.Chevron(folded), " What git said"), func() { v.Fold("forgejo:git", !folded) }).Name("git"))
		if !folded {
			output(d, "git-said", c.Detail, 12, false)
		}
	}
}

func (v *forgejo) webhook(d *ui.Doc, st core.ForgejoState) {
	d.Text(ui.Muted("Forgejo tells this console about every push, so a commit pushed from a laptop or Forgejo's web editor shows here within seconds instead of at the next Pull, and is checked: every machine it changes is evaluated and dry-built (built, with "),
		ui.Code("checks.build = true"), ui.Muted("). Its result shows in Changes → Checks, in Health, and with the step below, in Forgejo."))
	d.Gap()
	hook, warning := logic.HookTarget(v.API.Base)
	secret, show := ui.Muted(strings.Repeat("•", 24)), "Show"
	if v.showSecret {
		secret, show = ui.Code(st.HookSecret), "Hide"
	}
	w := d.W - len("Target URL") - 2
	d.Pairs(
		ui.P("Target URL", append(fold(w, ui.Code(hook)), ui.Button("Copy", func() { v.Copy(hook, "the webhook URL") }))...),
		ui.P("Secret", append(fold(w, secret), ui.Button(show, func() { v.showSecret = !v.showSecret }).Name("show"), ui.Button("Copy", func() { v.Copy(st.HookSecret, "the secret") }))...))
	if warning != "" {
		d.Note(ui.Warn, warning)
	}
	d.Gap()
	numbered(d,
		ui.L("In Forgejo, open the repository → ", ui.Strong("Settings"), " → ", ui.Strong("Webhooks"), " → ", ui.Strong("Add webhook"), " → ", ui.Strong("Forgejo"), "."),
		ui.L("Target URL and Secret: the two above. HTTP method ", ui.Strong("POST"), ", POST content type ", ui.Strong("application/json"), "."),
		ui.L("Trigger on ", ui.Strong("Push events"), ", keep it active, and add the webhook. Its Test delivery button sends one now."))
	d.Gap()
	if l := st.LastDelivery; l != nil {
		v.last(d, "Last delivery", l.Time, l.OK, l.Result)
	} else {
		d.Note(ui.Off, ui.Muted("No delivery since the server started. If Forgejo's delivery log shows 401, its secret differs from the one above."))
	}
	d.Flow(ui.Link("Refresh", v.st.Again).Name("refresh-delivery"))
}

// last says how the last delivery or status went, and when.
func (v *forgejo) last(d *ui.Doc, what string, at time.Time, ok bool, result string) {
	tone := ui.OK
	if !ok {
		tone = ui.Err
	}
	d.Note(tone, ui.Strong(what+" "+logic.Ago(at, v.Now())), ui.Faint(at.Local().Format(" (2 Jan 15:04:05)")), " · "+result)
}

func (v *forgejo) webAddress(d *ui.Doc, st core.ForgejoState) {
	if v.editWeb {
		d.Flow(
			ui.Field{In: &v.web, Name: "web", W: min(60, d.W), Hint: "https://forgejo.lan", Explain: "Forgejo web address", Enter: v.saveWeb}.Ctl(),
			ui.Button("Save", v.saveWeb).Name("save-web").Off(v.busy != ""),
			ui.Link("Cancel", func() { v.editWeb, v.webErr = false, ""; v.Focus("forgejo", "change-web") }).Name("cancel-web"))
		failed(d, v.webErr)
		d.Text(ui.Muted("Where you open Forgejo in a browser, if it is not https on the SSH host: another host, a port like "), ui.Code(":3000"), ui.Muted(", or http. Leave empty to derive it from the remote."))
		return
	}
	change := ui.Link("Change", func() { v.web.Set(st.WebBase); v.editWeb = true; v.Focus("forgejo", "web") }).Name("change-web")
	from := "· derived from the remote ·"
	if st.WebBase != "" {
		from = "· set here ·"
	}
	if st.Web != "" {
		d.Flow(ui.Link(st.Web, func() { v.OpenURL(st.Web) }).Name("open-web"), ui.Muted(from), change)
	} else {
		d.Flow(ui.Muted("None: the remote has no web page."), ui.Muted(from), change)
	}
	d.Text(ui.Muted("Commits in History and files in Code link to Forgejo through this address."))
}

func (v *forgejo) others(d *ui.Doc, st core.ForgejoState) {
	if v.editOther {
		d.Flow(ui.Field{In: &v.other, Name: "other", W: min(80, d.W), Rows: 3, Hint: "https://forgejo.lan/owner/repo.git", Explain: "Other addresses of this repository, one per line"}.Ctl())
		d.Flow(
			ui.Button("Save", v.saveOther).Name("save-other").Off(v.busy != ""),
			ui.Link("Cancel", func() { v.editOther, v.otherErr = false, ""; v.Focus("forgejo", "change-other") }).Name("cancel-other"))
		failed(d, v.otherErr)
	} else {
		if len(st.OtherAddresses) == 0 {
			d.Text(ui.Muted("None"))
		}
		for _, a := range st.OtherAddresses {
			d.Text(ui.Code(a))
		}
		d.Flow(ui.Link("Change", func() {
			v.other.Set(strings.Join(st.OtherAddresses, "\n"))
			v.editOther = true
			v.Focus("forgejo", "other")
		}).Name("change-other"))
	}
	d.Text(ui.Muted("The same repository as the remote above, as the machines' comin may pull it: by name instead of an IP, over HTTPS instead of SSH. One per line. Health then knows those machines deploy what is pushed here; without it, it learns that once they deploy a commit pushed from here."))
}

func (v *forgejo) statuses(d *ui.Doc, st core.ForgejoState) {
	d.Text(ui.Muted("The check of each pushed commit shows next to it in Forgejo, on branches and pull requests, with a link to its log here. It needs the push webhook."))
	if st.StatusAPI == "" {
		d.Text(ui.Muted("The remote needs a Forgejo web address first."))
		return
	}
	d.Gap()
	hint := "Access token"
	if st.StatusToken {
		hint = "Paste a new token to replace it"
		links := "no links"
		if st.StatusConsole != "" {
			links = "links open " + st.StatusConsole
		}
		d.Flow(ui.Paint(ui.Green, "✓ Token saved"), ui.Muted(links), ui.Link("Remove", func() { v.saveToken("") }).Name("remove-token").Off(v.busy != ""))
	}
	label := "Save"
	if v.busy == "status" {
		label = "Trying…"
	}
	save := func() {
		if v.token.Trim() != "" {
			v.saveToken(v.token.Trim())
		}
	}
	d.Flow(
		ui.Field{In: &v.token, Name: "token", W: min(60, d.W), Hint: hint, Explain: "Forgejo access token for commit statuses", Enter: save}.Ctl(),
		ui.Button(label, save).Name("save-token").Off(v.token.Trim() == "" || v.busy != ""))
	failed(d, v.tokenErr)
	numbered(d,
		ui.L("In Forgejo, as a user who can write to the repository: ", ui.Strong("Settings"), " → ", ui.Strong("Applications"), " → ", ui.Strong("Generate new token"), "."),
		ui.L("Give it the ", ui.Strong("repository"), " permission ", ui.Strong("Read and write"), ", generate it, and paste it here. It is tried on the repository, then kept on this server only."))
	d.Gap()
	if l := st.LastStatus; l != nil {
		v.last(d, "Last status", l.Time, l.OK, l.Result)
	} else {
		d.Note(ui.Off, ui.Muted("No status sent since the server started."))
	}
	d.Flow(ui.Link("Refresh", v.st.Again).Name("refresh-status"))
}
