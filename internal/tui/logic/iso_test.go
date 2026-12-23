package logic

import (
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func isoIn(state string) core.ISO {
	return core.ISO{ID: "pc-abcdef0-1", Host: "pc", Commit: "abcdef0123", Branch: "main", State: state}
}

func TestFlashCommand(t *testing.T) {
	eq(t, FlashCommand("nixos-pc-abcdef0.iso"), "sudo dd if=nixos-pc-abcdef0.iso of=/dev/sdX bs=4M status=progress conv=fsync")
}

func TestIsoBuilding(t *testing.T) {
	eq(t, IsoBuilding([]core.ISO{isoIn("ready"), isoIn("failed")}), false)
	eq(t, IsoBuilding([]core.ISO{isoIn("ready"), isoIn("queued")}), true)
	eq(t, IsoBuilding([]core.ISO{isoIn("running")}), true)
}

func TestIsoState(t *testing.T) {
	for _, c := range [][3]string{{"queued", "busy", "Waiting"}, {"running", "busy", "Building"}, {"failed", "err", "Failed"}, {"cancelled", "err", "Cancelled"}, {"ready", "ok", "Ready"}} {
		dot, text := IsoState(isoIn(c[0]))
		eq(t, []string{dot, text}, []string{c[1], c[2]})
	}
}

func TestReportReadiness(t *testing.T) {
	pc := func(comin bool, module int, url string) *Readiness {
		h := pkgHost("pc", func(h *core.Host) { h.Checks = core.Checks{Comin: comin, ReportModule: module, ReportURL: url} })
		return ReportReadiness(&h)
	}
	eq(t, pc(true, ReportModule, "http://manager:8080"), (*Readiness)(nil))
	eq(t, pc(true, 0, "").Fix, true)
	eq(t, pc(true, 1, "http://manager:8080"), &Readiness{true, "pc loads an older report module: a failed build or evaluation would not say why."})
	eq(t, pc(true, ReportModule, ""), &Readiness{true, "fleet.deployReport.url is not set on pc, so it would report nowhere."})
	eq(t, pc(false, 0, "").Text, "comin does not deploy pc, so it will not report to Deployments.")
	broken := pkgHost("pc", func(h *core.Host) { h.Error, h.Checks = "boom", core.Checks{Comin: true} })
	eq(t, ReportReadiness(&broken), (*Readiness)(nil))
	eq(t, ReportReadiness(nil), (*Readiness)(nil))
}
