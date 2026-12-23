package settings

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/api"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/logic"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/ui"
)

// tokens is what scripts and MCP clients get in with.
type tokens struct {
	*app.App
	list     app.Res[[]auth.TokenInfo]
	name     ui.Input
	scope    int // of logic.Scopes
	lifetime int // of logic.Lifetimes
	created  *api.NewToken
	busy     bool
	err      string
}

func (v *tokens) create() {
	if v.name.Trim() == "" || v.busy {
		return
	}
	v.busy, v.err = true, ""
	t, err := v.API.CreateToken(v.name.Trim(), logic.Scopes[v.scope].Value, logic.ExpiresAt(logic.Lifetimes[v.lifetime].Days, v.Now()))
	v.busy = false
	if err != nil {
		v.err = err.Error()
		return
	}
	v.created = &t
	v.name.Set("")
	v.list.Again()
}

func (v *tokens) revoke(t auth.TokenInfo) {
	if !v.Confirm(app.Spec{Title: "Revoke token", Message: "Revoke \"" + t.Name + "\"? Clients using it stop working immediately.", OK: "Revoke", Danger: true}) {
		return
	}
	v.err = ""
	if err := v.API.RevokeToken(t.ID); err != nil {
		v.err = err.Error()
	} else if v.created != nil && v.created.ID == t.ID {
		v.created = nil
	}
	v.list.Again()
}

func scopeLabel(s auth.Scope) string {
	if i := slices.IndexFunc(logic.Scopes, func(c logic.ScopeChoice) bool { return c.Value == s }); i >= 0 {
		return logic.Scopes[i].Label
	}
	return string(s)
}

func (v *tokens) draw(d *ui.Doc) {
	v.list.Load(v.App, "", v.API.Tokens)
	d.Text(ui.Muted("Tokens let scripts and MCP clients use the MCP endpoint and the "), ui.Code("/api/"), ui.Muted(" routes ("), ui.Code("Authorization: Bearer <token>"), ui.Muted("). Give each the least access it needs: only a full token can push, which deploys. Commits made with a token name it in a "), ui.Code("Via:"), ui.Muted(" line."))
	d.Gap()
	var scopes, lifetimes []string
	for _, s := range logic.Scopes {
		scopes = append(scopes, s.Label)
	}
	for _, l := range logic.Lifetimes {
		lifetimes = append(lifetimes, l.Label)
	}
	pick := func(title string, options []string, at *int) func() {
		return func() {
			if i := v.Pick(title, options, *at); i >= 0 {
				*at = i
			}
		}
	}
	d.Flow(ui.Muted("New token name"),
		ui.Field{In: &v.name, Name: "name", W: min(32, d.W), Hint: "e.g. backup-script", Enter: v.create}.Ctl(),
		ui.Choice("access", scopes[v.scope], pick("Access", scopes, &v.scope)).Hint("What the token may do"),
		ui.Choice("expires", lifetimes[v.lifetime], pick("Expires", lifetimes, &v.lifetime)).Hint("How long it lasts"),
		ui.ButtonAs(ui.Primary, "Create", v.create).Off(v.name.Trim() == "" || v.busy))
	d.Text(ui.Muted(logic.Scopes[v.scope].Hint))
	failed(d, v.err)
	d.Gap()
	if t := v.created; t != nil {
		d.Frame(ui.Frame{Tone: ui.OK, Title: "New token"}, func(d *ui.Doc) {
			d.Text(ui.Strong("Token \""+t.Name+"\" created"), " ("+strings.ToLower(scopeLabel(t.Scope))+", expires "+logic.Expiry(t.Expires, v.Now())+"). Copy it now; it is not shown again.")
			d.Text(ui.Code(t.Token))
			d.Flow(ui.Button("Copy", func() { v.Copy(t.Token, "the token") }).Name("copy-token"), ui.Link("Done", func() { v.created = nil }))
		})
		d.Gap()
	}
	v.table(d)

	endpoint, secret := v.API.Base+"/mcp", "<token>"
	if v.created != nil {
		secret = v.created.Token
	}
	d.Section("MCP endpoint")
	d.Flow(append(fold(d.W, ui.Code(endpoint)), ui.Button("Copy", func() { v.Copy(endpoint, "the endpoint") }).Name("copy-endpoint"))...)
	d.Section("Client configuration")
	config := fmt.Sprintf(clientConfig, endpoint, "Bearer "+secret)
	d.Pre(config, ui.Fg)
	d.Flow(ui.Button("Copy configuration", func() { v.Copy(config, "the configuration") }))
}

const clientConfig = `{
  "mcpServers": {
    "nixos-manager": {
      "type": "http",
      "url": %q,
      "headers": {
        "Authorization": %q
      }
    }
  }
}`

func (v *tokens) table(d *ui.Doc) {
	if v.list.Err != nil {
		failed(d, v.list.Err.Error())
		d.Flow(ui.Button("Try again", v.list.Again))
	}
	switch {
	case !v.list.Ready:
		if v.list.Err == nil {
			d.Busy("Loading…")
		}
		return
	case len(v.list.Val) == 0:
		d.Text(ui.Muted("No tokens yet."))
		return
	}
	exact := func(t time.Time) string { return t.Local().Format("2 Jan 2006 15:04") }
	var rows []ui.Cells
	for _, t := range v.list.Val {
		expires, used := ui.L(logic.Expiry(t.Expires, v.Now())), "never"
		when := "Created " + exact(t.Created)
		if !t.Expires.IsZero() {
			when += " · expires " + exact(t.Expires)
		}
		if expires.String() == "expired" {
			expires = ui.L(ui.Paint(ui.Red, "✖ expired"))
		}
		if !t.LastUsed.IsZero() {
			used = logic.Ago(t.LastUsed, v.Now())
			when += " · last used " + exact(t.LastUsed)
		}
		rows = append(rows, ui.Cells{
			Row:   ui.Row{Key: "token:" + t.ID, Items: []any{ui.ButtonAs(ui.Danger, "Revoke", func() { v.revoke(t) }).Hint(when)}},
			Cells: []ui.Line{ui.L(ui.Strong(t.Name)), ui.L(scopeLabel(t.Scope)), ui.L(logic.Ago(t.Created, v.Now())), expires, ui.L(used)},
		})
	}
	d.Table([]ui.Head{{Text: "Name", Grow: true}, {Text: "Access"}, {Text: "Created"}, {Text: "Expires"}, {Text: "Last used"}}, rows)
}
