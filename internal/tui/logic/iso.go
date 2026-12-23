package logic

import (
	"slices"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// Installer ISOs (Machines → Installer ISO): what the list and the install steps say.

// ReportModule is fleet.deployReport.version of this release's modules/report-deployments.nix (reportModuleVersion on the server).
const ReportModule = 2

// Readiness is why a machine will not report to Deployments; Fix when Update the report module mends it.
type Readiness struct {
	Fix  bool
	Text string
}

// ReportReadiness says whether the machine, installed from its ISO, will report to Deployments, from the working copy's
// evaluation: nil when it will (or is not known), else why not.
func ReportReadiness(h *core.Host) *Readiness {
	if h == nil || h.Error != "" {
		return nil
	}
	c := h.Checks
	switch {
	case !c.Comin:
		return &Readiness{false, "comin does not deploy " + h.Name + ", so it will not report to Deployments."}
	case c.ReportModule == 0:
		return &Readiness{true, h.Name + " does not load the deployment report module: it would never tell Deployments what it runs."}
	case c.ReportModule < ReportModule:
		return &Readiness{true, h.Name + " loads an older report module: a failed build or evaluation would not say why."}
	case c.ReportURL == "":
		return &Readiness{true, "fleet.deployReport.url is not set on " + h.Name + ", so it would report nowhere."}
	}
	return nil
}

// FlashCommand writes an ISO to a USB stick: /dev/sdX is the stick, which it erases.
func FlashCommand(file string) string {
	return "sudo dd if=" + file + " of=/dev/sdX bs=4M status=progress conv=fsync"
}

// IsoBuilding says whether a build is waiting or running.
func IsoBuilding(isos []core.ISO) bool {
	return slices.ContainsFunc(isos, func(i core.ISO) bool { return i.State == "queued" || i.State == "running" })
}

// IsoState is a build's state as a status dot ("busy", "err" or "ok") and a word.
func IsoState(i core.ISO) (dot, text string) {
	switch i.State {
	case "queued":
		return "busy", "Waiting"
	case "running":
		return "busy", "Building"
	case "failed":
		return "err", "Failed"
	case "cancelled":
		return "err", "Cancelled"
	}
	return "ok", "Ready"
}
