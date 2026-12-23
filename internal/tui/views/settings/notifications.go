package settings

import (
	"slices"
	"strconv"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// notify is where nixos-manager tells about failed, stuck and silent machines.
type notify struct {
	*app.App
	status app.Res[[]core.ChannelStatus]
	form   logic.NotifyForm // the switches; what is typed is in the inputs
	saved  logic.NotifyForm // as last saved, to know when it changed
	busy   string           // save or test
	err    string
	done   string

	console, topic, token, hook                  ui.Input
	host, port, username, password, sender, rcpt ui.Input
}

func newNotify(a *app.App) *notify {
	return &notify{App: a, token: ui.Input{Secret: true}, password: ui.Input{Secret: true}}
}

func (v *notify) fill(f logic.NotifyForm) {
	v.form, v.saved = f, f
	v.console.Set(f.ConsoleURL)
	v.topic.Set(f.Ntfy.URL)
	v.token.Set(f.Ntfy.Token)
	v.hook.Set(f.Webhook.URL)
	v.host.Set(f.Email.Host)
	v.port.Set(strconv.Itoa(f.Email.Port))
	v.username.Set(f.Email.Username)
	v.password.Set(f.Email.Password)
	v.sender.Set(f.Email.From)
	v.rcpt.Set(f.Email.To)
}

// typed is the form as it is now.
func (v *notify) typed() logic.NotifyForm {
	f := v.form
	f.ConsoleURL = v.console.Text()
	f.Ntfy.URL, f.Ntfy.Token = v.topic.Text(), v.token.Text()
	f.Webhook.URL = v.hook.Text()
	f.Email.Port, _ = strconv.Atoi(v.port.Trim()) // the server refuses 0, and says why
	f.Email.Host, f.Email.Username, f.Email.Password = v.host.Text(), v.username.Text(), v.password.Text()
	f.Email.From, f.Email.To = v.sender.Text(), v.rcpt.Text()
	return f
}

func (v *notify) load() ([]core.ChannelStatus, error) {
	s, status, err := v.API.Notifications()
	if err == nil {
		v.fill(logic.FormOf(s, v.API.Base))
	}
	return status, err
}

func (v *notify) save() {
	if v.busy != "" || v.typed() == v.saved {
		return
	}
	v.busy, v.err, v.done = "save", "", ""
	s, err := v.API.SaveNotifications(logic.SettingsOf(v.typed()))
	if err == nil {
		v.fill(logic.FormOf(s, v.API.Base))
		var status []core.ChannelStatus
		if _, status, err = v.API.Notifications(); err == nil {
			v.status.Set(status)
			v.done = "Saved."
		}
	}
	v.busy = ""
	if err != nil {
		v.err = err.Error()
	}
}

func (v *notify) test() {
	v.busy, v.err, v.done = "test", "", ""
	status, err := v.API.TestNotifications()
	v.busy = ""
	if err != nil {
		v.err = err.Error()
		return
	}
	v.status.Set(status)
	if !slices.ContainsFunc(status, func(s core.ChannelStatus) bool { return !s.OK }) {
		v.done = "Test message sent: check that it arrived."
	}
}

var securities, securityLabels = []string{"starttls", "tls", "none"}, []string{"STARTTLS", "TLS", "None (local relay)"}

func (v *notify) pickSecurity() {
	i := v.Pick("Security", securityLabels, slices.Index(securities, v.form.Email.Security))
	if i < 0 {
		return
	}
	if v.port.Trim() == strconv.Itoa(logic.DefaultPort[v.form.Email.Security]) {
		v.port.Set(strconv.Itoa(logic.DefaultPort[securities[i]]))
	}
	v.form.Email.Security = securities[i]
}

func (v *notify) draw(d *ui.Doc) {
	v.status.Load(v.App, "", v.load)
	d.Text(ui.Muted("Get a message when a deployment fails or a machine is stuck behind for over an hour, when a machine stops reporting, when the branch comin deploys does not evaluate, when a NixOS release or a flake input reaches its end of life, and when a scheduled update of the inputs is ready to merge or fails. Each event is sent once per channel; it is sent again only if it ends and comes back. A channel only gets what starts after it was set up: Health shows what is already wrong."))
	d.Gap()
	if !v.status.Ready {
		if v.status.Err != nil {
			failed(d, v.status.Err.Error())
			d.Flow(ui.Button("Try again", v.status.Again))
		} else {
			d.Busy("Loading…")
		}
		return
	}
	v.field(d, "Console address", ui.Field{In: &v.console, Hint: "http://nixos-manager.home.lan:8080"})
	hint(d, "Messages link here; use the address you open the console at.")
	d.Gap()

	f := &v.form
	channel := func(name, what string, on *bool, draw func(d *ui.Doc)) {
		d.Flow(ui.Check(name, *on, func() { *on = !*on }), ui.Muted(" "+what))
		if *on {
			d.Indent(4, draw)
			d.Gap()
		}
	}
	channel("ntfy", "push to your phone", &f.Ntfy.On, func(d *ui.Doc) {
		v.field(d, "Topic address", ui.Field{In: &v.topic, Hint: "https://ntfy.sh/my-fleet-8f3k"})
		hint(d, "On ntfy.sh anyone who knows the topic can read it: pick a name nobody guesses, or a server of your own.")
		token, remove := "for a protected topic (optional)", (*ui.Ctl)(nil)
		if f.Ntfy.HasToken {
			token = "saved: type to replace"
			if v.token.Text() == "" {
				remove = ui.Link("Remove", func() { f.Ntfy.HasToken = false }).Name("remove-token")
			}
		}
		v.field(d, "Access token", ui.Field{In: &v.token, Hint: token}, remove)
		v.last(d, "ntfy")
	})
	channel("Webhook", "a JSON POST, for Home Assistant, n8n, chat bots", &f.Webhook.On, func(d *ui.Doc) {
		v.field(d, "Address", ui.Field{In: &v.hook, Hint: "https://home.lan/api/webhook/fleet"})
		hint(d, "Gets key, kind, severity, title, message, hosts, url, at.")
		v.last(d, "webhook")
	})
	channel("Email", "over SMTP", &f.Email.On, func(d *ui.Doc) {
		password := ""
		if f.Email.HasPassword {
			password = "saved: type to replace"
		}
		v.field(d, "SMTP server", ui.Field{In: &v.host, Hint: "smtp.example.org"})
		v.field(d, "Port", ui.Field{In: &v.port, W: 8})
		labelled(d, "Security", ui.Choice("security", securityLabels[max(0, slices.Index(securities, f.Email.Security))], v.pickSecurity))
		v.field(d, "User name", ui.Field{In: &v.username, Hint: "optional"})
		v.field(d, "Password", ui.Field{In: &v.password, Hint: password})
		v.field(d, "From", ui.Field{In: &v.sender, Hint: "nixos-manager <fleet@example.org>"})
		v.field(d, "To", ui.Field{In: &v.rcpt, Hint: "you@example.org, other@example.org"})
		v.last(d, "email")
	})
	d.Gap()
	failed(d, v.err)
	if v.done != "" && v.err == "" {
		d.Note(ui.OK, v.done)
	}
	dirty, on := v.typed() != v.saved, f.Ntfy.On || f.Webhook.On || f.Email.On
	save, test, why := "Save", "Send a test message", ""
	switch {
	case v.busy == "save":
		save = "Saving…"
	case v.busy == "test":
		test = "Sending…"
	case dirty:
		why = "Save first: the test uses the saved channels"
	}
	d.Flow(
		ui.ButtonAs(ui.Primary, save, v.save).Name("save").Off(v.busy != "" || !dirty),
		ui.Button(test, v.test).Name("test").Off(v.busy != "" || dirty || !on),
		ui.Muted(why))
}

const labelW = 16 // the width of a form's labels

func labelled(d *ui.Doc, name string, items ...any) {
	d.Flow(append([]any{ui.L(ui.Muted(name)).Pad(labelW)}, items...)...)
}

func hint(d *ui.Doc, text string) {
	d.Indent(labelW+1, func(d *ui.Doc) { d.Text(ui.Muted(text)) })
}

// field is a labelled text field; Enter in it saves the form.
func (v *notify) field(d *ui.Doc, name string, f ui.Field, more ...any) {
	if f.W == 0 {
		f.W = min(60, d.W-labelW-1)
	}
	f.Name, f.Enter = name, v.save
	labelled(d, name, append([]any{f.Ctl()}, more...)...)
}

// last says how the last send through a channel went.
func (v *notify) last(d *ui.Doc, channel string) {
	for _, s := range v.status.Val {
		if s.Channel != channel {
			continue
		}
		if s.OK {
			d.Note(ui.OK, ui.Muted("Last message sent "+logic.Ago(s.At, v.Now())+"."))
		} else {
			d.Note(ui.Err, ui.Paint(ui.Red, "The last send failed "+logic.Ago(s.At, v.Now())+": "+s.Error+". It is tried again, waiting longer each time."))
		}
	}
}
