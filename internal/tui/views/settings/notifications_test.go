package settings_test

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func saved(c *tuitest.Console) (s core.NotifySettings) {
	c.Do(func(a *app.App) { s, _, _ = a.API.Notifications() })
	return s
}

func TestNotifications(t *testing.T) {
	var got atomic.Value // the last token ntfy got
	var answer atomic.Int32
	answer.Store(http.StatusOK)
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.URL.Path + " " + r.Header.Get("Authorization"))
		w.WriteHeader(int(answer.Load()))
	}))
	t.Cleanup(ntfy.Close)

	c := open(t, "notifications")
	c.Has("Console address  "+c.URL, "[ ] ntfy", "[ ] Webhook", "[ ] Email", "┆ Save ┆", "┆ Send a test message ┆")
	c.Lacks("Save first")
	c.Tap("[ ] ntfy")
	c.Has("Save first: the test uses the saved channels")
	c.Tap("https://ntfy.sh/my-fleet")
	c.Type("my fleet")
	c.Press("enter")
	c.Has("want an http(s) address with the topic")
	eq(t, saved(c).Ntfy == nil, true)
	c.Press("ctrl+u")
	c.Type(ntfy.URL + "/fleet")
	c.Tap("for a protected topic (optional)")
	c.Type("tk_secret")
	c.Lacks("tk_secret")
	c.Tap("▐ Save ▌")
	c.Has("● Saved.", "saved: type to replace", "[ Send a test message ]")
	c.Lacks("want an http(s) address", "Save first")
	if s := saved(c); s.Ntfy == nil || s.Ntfy.URL != ntfy.URL+"/fleet" || !s.Ntfy.HasToken || s.ConsoleURL != c.URL {
		t.Fatalf("saved %+v", s)
	}

	c.Tap("[ Send a test message ]")
	c.Has("Test message sent: check that it arrived.", "Last message sent just now.")
	eq(t, got.Load().(string), "/fleet Bearer tk_secret")
	answer.Store(http.StatusForbidden)
	c.Press("enter")
	c.Has("The last send failed just now:", "403 Forbidden", "It is tried again")
	c.Lacks("Test message sent")

	c.Tap("Remove")
	c.Has("for a protected topic (optional)")
	c.Tap("Save")
	eq(t, saved(c).Ntfy.HasToken, false)

	// Turned off, a channel keeps what was typed until it is saved.
	c.Tap("[x] ntfy")
	c.Lacks("Topic address")
	c.Tap("[ ] Webhook")
	c.Tap("https://home.lan/api/webhook/fleet")
	c.Type("http://hook.invalid/fleet")
	c.Press("enter")
	if s := saved(c); s.Ntfy != nil || s.Webhook == nil || s.Webhook.URL != "http://hook.invalid/fleet" {
		t.Fatalf("saved %+v", s)
	}
}

func TestEmail(t *testing.T) {
	c := open(t, "notifications")
	c.Tap("[ ] Email")
	c.Tap("smtp.example.org")
	c.Type("mail.example.org")
	for _, port := range []struct{ security, want string }{{"TLS", "465"}, {"None (local relay)", "25"}, {"STARTTLS", "587"}} {
		tapAfter(c, "Security  ", " ▾")
		tapAfter(c, "─ Security", "  "+port.security)
		c.Has(port.security+" ▾", "Port             "+port.want)
	}
	c.Tap("587")
	c.Press("ctrl+u")
	c.Type("nope")
	c.Tap("optional")
	c.Type("fleet")
	c.Press("tab")
	c.Type("hunter2")
	c.Lacks("hunter2")
	c.Tap("nixos-manager <fleet@example.org>")
	c.Type("Fleet <fleet@example.org>")
	c.Tap("you@example.org, other@example.org")
	c.Type("a@example.org, b@example.org")
	c.Press("enter")
	c.Has("the port must be 1 to 65535")
	c.Tap("nope")
	c.Press("ctrl+u")
	c.Type("2525")
	tapAfter(c, "Security  ", " ▾")
	tapAfter(c, "─ Security", "  TLS")
	c.Has("Port             2525") // not a usual one, so it stays
	c.Tap("▐ Save ▌")
	c.Has("● Saved.")
	e := saved(c).Email
	if e == nil || e.Host != "mail.example.org" || strconv.Itoa(e.Port) != "2525" || e.Security != "tls" || e.Username != "fleet" || !e.HasPassword || e.From != `"Fleet" <fleet@example.org>` || len(e.To) != 2 {
		t.Fatalf("saved %+v", e)
	}
	c.Has("saved: type to replace", `"Fleet" <fleet@example.org>`, "a@example.org, b@example.org")
}
