package logic

import (
	"strings"
	"testing"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

func secretFile(machines, enabledOn, unknown []string) core.SecretFile {
	if enabledOn == nil {
		unknown = nil
	}
	return core.SecretFile{Path: "secrets/modules/bsc.json", Host: "module:bsc", Module: "bsc", Names: []string{"bsc-password"}, Machines: machines, EnabledOn: enabledOn, Unknown: unknown}
}

func TestModuleSecretsNoteChanges(t *testing.T) {
	eq(t, ModuleSecretsNote(secretFile([]string{"ares"}, []string{"ares"}, nil)), "")
	eq(t, ModuleSecretsNote(secretFile([]string{"ares"}, []string{"ares", "athena"}, nil)), "athena turns bsc on and cannot open these yet")
	eq(t, ModuleSecretsNote(secretFile([]string{"ares", "hades"}, []string{}, nil)), "ares, hades turn bsc off and can still open these")
	eq(t, ModuleSecretsNote(secretFile([]string{"hades"}, []string{"ares"}, nil)), "ares turns bsc on and cannot open these yet; hades turns bsc off and can still open these")
}

func TestModuleSecretsNoteUnknown(t *testing.T) {
	eq(t, ModuleSecretsNote(secretFile([]string{"ares", "hades"}, []string{"ares"}, []string{"hades"})), "hades did not evaluate and keeps what it had")
	eq(t, ModuleSecretsNote(secretFile([]string{"hades"}, []string{"ares"}, []string{"hades", "zeus"})),
		"ares turns bsc on and cannot open these yet; hades, zeus did not evaluate and keep what they had")
}

func TestModuleSecretsNoteQuiet(t *testing.T) {
	eq(t, ModuleSecretsNote(secretFile([]string{"ares"}, nil, nil)), "")
	f := secretFile([]string{"ares"}, []string{"web"}, nil)
	f.Module = ""
	eq(t, ModuleSecretsNote(f), "")
}

func TestSecretNameProblem(t *testing.T) {
	for _, ok := range []string{"", "wifi", "comin-token", "api.key_2", strings.Repeat("A", 100)} {
		eq(t, SecretNameProblem(ok), "")
	}
	for _, bad := range []string{"-x", "a/b", "../x", "with space", strings.Repeat("A", 101), "sops", "pass_unencrypted", "é"} {
		eq(t, SecretNameProblem(bad) != "", true)
	}
}

func TestTakesSecretFile(t *testing.T) {
	for _, c := range []struct {
		path []string
		typ  string
		want bool
	}{
		{[]string{"services", "tailscale", "authKeyFile"}, "null or absolute path", true},
		{[]string{"users", "users", "pablo", "hashedPasswordFile"}, "null or string", true},
		{[]string{"services", "x", "environmentFile"}, "null or path", true},
		{[]string{"services", "x", "token_file"}, "string", true},
		{[]string{"services", "x", "environmentFiles"}, "list of absolute path", false},
		{[]string{"services", "x", "dataDir"}, "path", false},
		{[]string{"services", "x", "configFile"}, "attribute set of anything", false},
	} {
		eq(t, TakesSecretFile(c.path, c.typ), c.want)
	}
}

func TestPasswordHashPath(t *testing.T) {
	eq(t, ForUsers([]string{"users", "users", "pablo", "hashedPasswordFile"}), true)
	eq(t, ForUsers([]string{"users", "users", "pablo", "passwordFile"}), false)
	eq(t, ForUsers([]string{"services", "x", "hashedPasswordFile"}), false)
	eq(t, SecretPath("pw", true), "/run/secrets-for-users/pw")
	eq(t, SecretPath("wifi", false), "/run/secrets/wifi")
}
