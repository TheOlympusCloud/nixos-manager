package logic

import (
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

// Secrets kept with sops-nix (Settings → Secrets): the rules the server applies, and where an option form can use one.

const (
	// CominSecret is what comin pulls a private repository with; ReportSecret each machine's report token.
	CominSecret  = core.CominSecret
	ReportSecret = core.ReportSecret
)

// ModuleSecretsNote is, for a fleet module's file, the machines that turned the module on or off since it was
// encrypted (Re-encrypt follows them), and those that did not evaluate, which keep what they had.
func ModuleSecretsNote(f core.SecretFile) string {
	if f.Module == "" || f.EnabledOn == nil {
		return ""
	}
	var add, drop, parts []string
	for _, m := range f.EnabledOn {
		if !slices.Contains(f.Machines, m) {
			add = append(add, m)
		}
	}
	for _, m := range f.Machines {
		if !slices.Contains(f.EnabledOn, m) && !slices.Contains(f.Unknown, m) {
			drop = append(drop, m)
		}
	}
	say := func(ms []string, one, many string) {
		if len(ms) == 0 {
			return
		}
		if len(ms) > 1 {
			one = many
		}
		parts = append(parts, strings.Join(ms, ", ")+" "+one)
	}
	say(add, "turns "+f.Module+" on and cannot open these yet", "turn "+f.Module+" on and cannot open these yet")
	say(drop, "turns "+f.Module+" off and can still open these", "turn "+f.Module+" off and can still open these")
	say(f.Unknown, "did not evaluate and keeps what it had", "did not evaluate and keep what they had")
	return strings.Join(parts, "; ")
}

var secretName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// SecretNameProblem says why the server would refuse this name, or "" (it becomes /run/secrets/<name>).
func SecretNameProblem(name string) string {
	switch {
	case name == "":
		return ""
	case !secretName.MatchString(name):
		return `Letters, digits, ".", "_" and "-", starting with a letter or digit (at most 100).`
	case name == "sops":
		return `"sops" is the file’s own metadata.`
	case strings.HasSuffix(name, "_unencrypted"):
		return "sops would keep a value named …_unencrypted in plain text."
	}
	return ""
}

var fileOption = regexp.MustCompile(`(File|_file)$`)

// TakesSecretFile says whether an option takes the path of a file, such as a password or token file: a secret fits there.
func TakesSecretFile(path []string, typ string) bool {
	return len(path) > 0 && fileOption.MatchString(path[len(path)-1]) && ControlFor(typ).Kind == "text"
}

// ForUsers is a user's password hash: sops-nix must decrypt it before users are made (neededForUsers).
func ForUsers(path []string) bool {
	return len(path) == 4 && path[0] == "users" && path[1] == "users" && path[3] == "hashedPasswordFile"
}

// SecretPath is where sops-nix puts a secret on the machine, by default.
func SecretPath(name string, users bool) string {
	if users {
		return "/run/secrets-for-users/" + name
	}
	return "/run/secrets/" + name
}
