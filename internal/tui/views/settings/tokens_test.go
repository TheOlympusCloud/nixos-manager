package settings_test

import (
	"strings"
	"testing"
	"time"

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/app"
	"github.com/TheOlympusCloud/nixos-manager/internal/tui/tuitest"
)

func tokensOf(c *tuitest.Console) (list []auth.TokenInfo) {
	c.Do(func(a *app.App) { list, _ = a.API.Tokens() })
	return list
}

func TestTokens(t *testing.T) {
	c := open(t, "tokens")
	c.Has("No tokens yet.", "┆ Create ┆", "Bearer <token>", c.URL+"/mcp")
	c.Tap("e.g. backup-script")
	c.Type("ci")
	c.Tap("Read only")
	c.Tap("Edit, no push")
	c.Has("Also edit files, run checks")
	c.Tap("Never expires")
	c.Tap("30 days")
	c.Tap("▐ Create ▌")

	list := tokensOf(c)
	if len(list) != 1 || list[0].Name != "ci" || list[0].Scope != auth.ScopeEdit || time.Until(list[0].Expires) < 29*24*time.Hour {
		t.Fatalf("tokens %+v", list)
	}
	c.Has(`Token "ci" created (edit, no push, expires in 30 d). Copy it now; it is not shown again.`)
	c.Tap("[ Copy ]")
	secret := c.Copied
	if !strings.HasPrefix(secret, "nxm_") {
		t.Fatalf("copied %q", secret)
	}
	c.Has("Bearer " + secret)
	c.Tap("Copy configuration")
	if !strings.Contains(c.Copied, `"url": "`+c.URL+`/mcp"`) || !strings.Contains(c.Copied, `"Bearer `+secret+`"`) {
		t.Fatalf("copied %s", c.Copied)
	}
	c.Tap("Done")
	c.Lacks(secret)
	c.Has("Bearer <token>", "ci")

	// Another one, with Enter: revoking it takes its secret off the screen.
	c.Tap("e.g. backup-script")
	c.Type("laptop")
	c.Press("enter")
	c.Has(`Token "laptop" created`)
	c.TapNth("[! Revoke ]", 1)
	c.Has(`Revoke "laptop"? Clients using it stop working immediately.`)
	c.Press("enter") // Cancel is what Enter does in a dangerous question
	eq(t, len(tokensOf(c)), 2)
	c.Tap("▸ Revoke ◂")
	c.TapNth("[! Revoke ]", 1)
	eq(t, len(tokensOf(c)), 1)
	c.Lacks("laptop", "nxm_")
}

// The next login does not see the secret of the one before it.
func TestTokenAfterLogOut(t *testing.T) {
	c := open(t, "tokens")
	c.Tap("e.g. backup-script")
	c.Type("ci")
	c.Press("enter")
	c.Has("nxm_")
	c.Do((*app.App).LogOut)
	c.Lacks("nxm_")
	c.Type(tuitest.Password)
	c.Press("enter")
	c.Wait("MCP ENDPOINT")
	c.Has("ci ")
	c.Lacks("nxm_")
}
