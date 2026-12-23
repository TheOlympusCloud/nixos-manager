package logic

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func TestNotifications(t *testing.T) {
	t.Run("fills the form from saved settings, secrets left out", func(t *testing.T) {
		f := FormOf(core.NotifySettings{
			Ntfy:  &core.NtfyChannel{URL: "https://ntfy.sh/fleet", HasToken: true},
			Email: &core.EmailChannel{Host: "smtp.example.org", Port: 465, Security: "tls", Username: "pablo", HasPassword: true, From: "fleet@example.org", To: []string{"a@example.org", "b@example.org"}},
		}, "http://manager.lan:8080")
		eq(t, f.ConsoleURL, "http://manager.lan:8080")
		eq(t, f.Ntfy, NtfyForm{On: true, URL: "https://ntfy.sh/fleet", HasToken: true})
		eq(t, f.Webhook.On, false)
		eq(t, f.Email, EmailForm{On: true, Host: "smtp.example.org", Port: 465, Security: "tls", Username: "pablo", HasPassword: true, From: "fleet@example.org", To: "a@example.org, b@example.org"})
		e := FormOf(core.NotifySettings{}, "http://x").Email
		eq(t, e, EmailForm{Port: 587, Security: "starttls"})
	})
	t.Run("saves the channels turned on, and keeps secrets that were not retyped", func(t *testing.T) {
		f := FormOf(core.NotifySettings{Ntfy: &core.NtfyChannel{URL: "https://ntfy.sh/fleet", HasToken: true}, Webhook: &core.WebhookChannel{URL: "https://hook"}}, "http://x")
		f.Webhook.On = false
		f.Email.On, f.Email.Host, f.Email.Username, f.Email.Password, f.Email.From, f.Email.To = true, " smtp ", "u", "p", "f@x", "a@x; b@x\nc@x, "
		eq(t, SettingsOf(f), core.NotifySettings{
			ConsoleURL: "http://x",
			Ntfy:       &core.NtfyChannel{URL: "https://ntfy.sh/fleet", HasToken: true},
			Email:      &core.EmailChannel{Host: "smtp", Port: 587, Security: "starttls", Username: "u", Password: "p", From: "f@x", To: []string{"a@x", "b@x", "c@x"}},
		})
		f.Ntfy.HasToken = false // removed
		eq(t, SettingsOf(f).Ntfy, &core.NtfyChannel{URL: "https://ntfy.sh/fleet"})
	})
}
