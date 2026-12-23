package logic

import (
	"cmp"
	"strings"
	"unicode"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// NtfyForm is the ntfy part of the notifications form.
type NtfyForm struct {
	On         bool
	URL, Token string
	HasToken   bool
}

// WebhookForm is the webhook part.
type WebhookForm struct {
	On  bool
	URL string
}

// EmailForm is the email part; To is the addresses in one field.
type EmailForm struct {
	On                 bool
	Host               string
	Port               int
	Security           string // starttls, tls or none
	Username, Password string
	HasPassword        bool
	From, To           string
}

// NotifyForm is Settings → Notifications as typed.
type NotifyForm struct {
	ConsoleURL string
	Ntfy       NtfyForm
	Webhook    WebhookForm
	Email      EmailForm
}

// DefaultPort is each security's usual SMTP port.
var DefaultPort = map[string]int{"starttls": 587, "tls": 465, "none": 25}

// FormOf is the form for saved settings; the console address defaults to origin.
func FormOf(s core.NotifySettings, origin string) NotifyForm {
	f := NotifyForm{ConsoleURL: cmp.Or(s.ConsoleURL, origin), Email: EmailForm{Port: DefaultPort["starttls"], Security: "starttls"}}
	if n := s.Ntfy; n != nil {
		f.Ntfy = NtfyForm{On: true, URL: n.URL, HasToken: n.HasToken}
	}
	if w := s.Webhook; w != nil {
		f.Webhook = WebhookForm{On: true, URL: w.URL}
	}
	if e := s.Email; e != nil {
		f.Email = EmailForm{On: true, Host: e.Host, Port: e.Port, Security: cmp.Or(e.Security, "starttls"), Username: e.Username, HasPassword: e.HasPassword, From: e.From, To: strings.Join(e.To, ", ")}
	}
	return f
}

// SettingsOf is the settings a form saves: only the channels turned on, keeping
// saved secrets that were not retyped.
func SettingsOf(f NotifyForm) core.NotifySettings {
	out := core.NotifySettings{ConsoleURL: strings.TrimSpace(f.ConsoleURL)}
	if f.Ntfy.On {
		out.Ntfy = &core.NtfyChannel{URL: strings.TrimSpace(f.Ntfy.URL), Token: strings.TrimSpace(f.Ntfy.Token), HasToken: f.Ntfy.HasToken}
	}
	if f.Webhook.On {
		out.Webhook = &core.WebhookChannel{URL: strings.TrimSpace(f.Webhook.URL)}
	}
	if e := f.Email; e.On {
		out.Email = &core.EmailChannel{
			Host:        strings.TrimSpace(e.Host),
			Port:        e.Port,
			Security:    e.Security,
			Username:    strings.TrimSpace(e.Username),
			Password:    e.Password,
			HasPassword: e.HasPassword,
			From:        strings.TrimSpace(e.From),
			To:          strings.FieldsFunc(e.To, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }),
		}
	}
	return out
}
