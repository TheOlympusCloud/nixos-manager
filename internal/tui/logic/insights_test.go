package logic

import (
	"fmt"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func sshInsight(change ...func(*core.Insight)) core.Insight {
	i := core.Insight{
		ID: "ssh-password", Severity: "warning", Title: "SSH accepts passwords",
		Hosts: []string{"pi", "ws", "gone", "broken"},
		Fix: &core.InsightFix{Label: "Allow SSH keys only", Settings: []core.Setting{
			{Path: []string{"services", "openssh", "settings", "PasswordAuthentication"}, Value: false},
			{Path: []string{"nix", "gc", "dates"}, Value: "weekly"},
		}},
	}
	for _, f := range change {
		f(&i)
	}
	return i
}

func keys(n int) func(*core.Host) {
	return func(h *core.Host) { h.Checks = core.Checks{SSH: true, SSHUserKeys: &n} }
}

func TestInsights(t *testing.T) {
	ssh := sshInsight()
	hosts := []core.Host{
		testHost("pi", func(h *core.Host) { h.ManagedFile = nil }),
		testHost("ws", keys(1)),
		testHost("broken", func(h *core.Host) { h.Error = "boom" }),
	}
	t.Run("plans a fix only on machines that are Editable here", func(t *testing.T) {
		p := FixPlan(ssh, hosts)
		eq(t, p.Editable, []string{"ws"})
		eq(t, p.CodeOnly, []string{"pi"})
		eq(t, pluck(p.Steps, func(s FixStep) string { return fmt.Sprint(s.Host, " ", s.Path[len(s.Path)-1], " ", s.Value) }), []string{"ws PasswordAuthentication false", "ws dates weekly"})
		input := sshInsight(func(i *core.Insight) { i.Fix = &core.InsightFix{Label: "x", UpdateInput: "nixpkgs"} })
		eq(t, len(FixPlan(input, hosts).Steps), 0)
	})
	t.Run("leaves out machines where keys-only SSH would lock everyone out", func(t *testing.T) {
		fleet := []core.Host{testHost("ws", keys(1)), testHost("nokey", keys(0)), testHost("unknown"), testHost("old")}
		p := FixPlan(sshInsight(func(i *core.Insight) { i.Hosts = []string{"ws", "nokey", "unknown", "old"} }), fleet)
		eq(t, p.Editable, []string{"ws"})
		eq(t, p.NoKey, []string{"nokey", "unknown", "old"})
		eq(t, pluck(p.Steps, func(s FixStep) string { return s.Host }), []string{"ws", "ws"})
		gc := sshInsight(func(i *core.Insight) {
			i.Hosts = []string{"nokey"}
			i.Fix = &core.InsightFix{Label: "gc", Settings: []core.Setting{{Path: []string{"nix", "gc", "automatic"}, Value: true}}}
		})
		g := FixPlan(gc, fleet)
		eq(t, g.Editable, []string{"nokey"})
		eq(t, len(g.NoKey), 0)
	})
	t.Run("writes the fix as Nix for Code only machines", func(t *testing.T) {
		eq(t, NixLines(ssh), "services.openssh.settings.PasswordAuthentication = false;\nnix.gc.dates = \"weekly\";")
	})
	t.Run("groups by severity, most serious first", func(t *testing.T) {
		info := sshInsight(func(i *core.Insight) { i.ID, i.Severity, i.Hosts = "missing-package:htop", "info", []string{"pi"} })
		bad := sshInsight(func(i *core.Insight) { i.ID, i.Severity = "eval-error", "error" })
		all := []core.Insight{info, ssh, bad}
		eq(t, pluck(BySeverity(all), func(g SeverityGroup) string { return fmt.Sprint(g.Severity, " ", len(g.Items)) }), []string{"error 1", "warning 1", "info 1"})
		eq(t, pluck(Serious(all), func(i core.Insight) string { return i.ID }), []string{"ssh-password", "eval-error"})
		eq(t, len(Serious(nil)), 0)
		eq(t, MissingPackage(info), "htop")
		eq(t, MissingPackage(ssh), "")
	})
	t.Run("uses the console words for Code only machines", func(t *testing.T) {
		title := func(hosts ...string) string {
			return InsightTitle(sshInsight(func(i *core.Insight) { i.ID, i.Hosts = "not-managed", hosts }))
		}
		eq(t, title("pi"), "pi is Code only")
		eq(t, title("pi", "x"), "2 machines are Code only")
	})
}

func TestServerUse(t *testing.T) {
	const gib = 1 << 30
	free := 123 * gib / 10
	use := core.ServerUse{Disks: []core.DiskUse{{Path: "/nix/store", Free: uint64(free), Total: 30 * gib}, {Path: "/gone", Error: "no such file"}}, MinFree: 2 * gib, Memory: 85 << 20}
	text, low := ServerUse(use)
	eq(t, text, "12.30 GiB free on /nix/store · 85.0 MiB memory")
	eq(t, low, false)
	service := 12 * gib / 10
	use.Disks = []core.DiskUse{{Path: "/nix/store", Free: gib, Total: 30 * gib}}
	use.ServiceMemory = uint64(service)
	text, low = ServerUse(use)
	eq(t, text, "1.00 GiB free on /nix/store · 85.0 MiB memory (1.20 GiB with its Nix processes)")
	eq(t, low, true)
}
