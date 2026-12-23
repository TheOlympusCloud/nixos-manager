package logic

import "github.com/TheOlympusCloud/nixos-manager/internal/core"

// Notice is what the banner says. Tone is accent, busy or err; Action is ""
// or: update offers the button, howto the README (this host installs nothing by
// itself).
type Notice struct{ Tone, Text, Action string }

var updateSteps = map[string]string{
	"requested": "asking the host to start…",
	"fetching":  "getting the new version…",
	"building":  "building and installing it, which takes a few minutes. The server restarts at the end.",
	"checking":  "checking that the new version answers…",
	"reverting": "that did not work, so going back to the version before…",
}

// UnderWay says whether an update of nixos-manager is running.
func UnderWay(s *core.SelfUpdateStatus) bool {
	return s != nil && s.Run != nil && s.Run.State != "done" && s.Run.State != "failed"
}

// NoticeOf is what to say of the update, or nil.
func NoticeOf(s *core.SelfUpdateStatus) *Notice {
	if s == nil {
		return nil
	}
	if UnderWay(s) {
		step, ok := updateSteps[s.Run.State]
		if !ok {
			step = s.Run.State
		}
		return &Notice{Tone: "busy", Text: "Updating nixos-manager: " + step}
	}
	action := "howto"
	if s.Installs {
		action = "update"
	}
	// Also while GitHub cannot be asked, which may be why it failed.
	if s.Run != nil && s.Run.State == "failed" && (s.Behind != 0 || s.Error != "") {
		return &Notice{"err", "The update of nixos-manager failed: this server still runs " + s.Version + ".", action}
	}
	if s.Behind == 0 {
		return nil
	}
	return &Notice{"accent", "A new version of nixos-manager is available: " + Plural(s.Behind, "commit") + " since " + s.Version + ".", action}
}
