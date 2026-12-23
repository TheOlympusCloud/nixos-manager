// Package options searches NixOS and home-manager options and edits them.
package options

import (
	"net/url"
	"slices"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

type page struct {
	*app.App
	browser *Browser
	route   string // as this page wants it
	seen    string // as it was last drawn
}

// Options is the page: a machine's options, options/<host>?q=…&o=….
func Options(a *app.App) app.View { return &page{App: a} }

func (v *page) Draw(d *ui.Doc) { v.Gate(d, func() { v.draw(d) }) }

func (v *page) draw(d *ui.Doc) {
	hosts := v.Healthy()
	at := max(0, slices.IndexFunc(hosts, func(h core.Host) bool { return h.Name == v.Route.Part(0) }))
	about := ui.Muted("Every NixOS option this machine can set, from its own evaluation (modules from its flake inputs included).")
	if len(hosts) == 0 {
		d.Text(about)
		return
	}
	host := hosts[at].Name
	// The route holds the machine, the search and the open option; a link into Options changes only that.
	q, now := v.Route.Query, v.Route.String()
	if v.browser == nil {
		v.browser = NewBrowser(v.App, host, q.Get("q"))
		v.browser.Selected = q.Get("o")
	} else if now != v.seen && now != v.route {
		if q.Get("q") != v.browser.Query.Trim() {
			v.browser.Query.Set(q.Get("q"))
		}
		v.browser.Selected = q.Get("o")
	}
	if b := v.browser; b.Host != host {
		v.browser = NewBrowser(v.App, host, b.Query.Text())
		v.browser.Selected = b.Selected
	}
	v.seen = now
	if v.route = v.link(host); v.route != now {
		v.Later(func() {
			if v.Route.String() == now { // still here
				v.Replace(v.route)
			}
		})
	}

	d.Flow(ui.Muted("Machine"), ui.Choice("machine", label(hosts[at]), func() {
		names := make([]string, len(hosts))
		for i, h := range hosts {
			names[i] = label(h)
		}
		if i := v.Pick("Machine", names, at); i >= 0 {
			v.Replace(v.link(hosts[i].Name))
		}
	}).Hint("The machine whose options these are"))
	d.Text(about)
	d.Gap()
	v.browser.Draw(d)
}

func label(h core.Host) string {
	if h.ManagedFile == nil {
		return h.Name + " · Code only"
	}
	return h.Name
}

func (v *page) link(host string) string {
	r := app.Route{View: "options", Parts: []string{host}, Query: url.Values{}}
	for k, s := range map[string]string{"q": v.browser.Query.Trim(), "o": v.browser.Selected} {
		if s != "" {
			r.Query.Set(k, s)
		}
	}
	return r.String()
}
