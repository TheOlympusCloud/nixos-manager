package logic

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"testing"
)

// keyBlob is a well-formed public key's data: its own type, then n bytes.
func keyBlob(typ string, n int) string {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(typ)))
	b = binary.BigEndian.AppendUint32(append(b, typ...), uint32(n))
	return base64.StdEncoding.EncodeToString(append(b, strings.Repeat("k", n)...))
}

var edKey = "ssh-ed25519 " + keyBlob("ssh-ed25519", 32) + " me@laptop"

func TestParseSSHKey(t *testing.T) {
	k, problem := ParseSSHKey(edKey)
	eq(t, problem, "")
	eq(t, k, SSHKey{"ssh-ed25519", keyBlob("ssh-ed25519", 32), "me@laptop"})
	k, problem = ParseSSHKey("  ssh-rsa " + keyBlob("ssh-rsa", 256) + "  ")
	eq(t, []string{problem, k.Type, k.Comment}, []string{"", "ssh-rsa", ""})
}

func TestParseSSHKeyProblems(t *testing.T) {
	for _, c := range [][2]string{
		{"", "Paste a public key"},
		{"ssh-dss " + keyBlob("ssh-dss", 32), "DSA"},
		{"-----BEGIN OPENSSH PRIVATE KEY-----", "private key"},
		{"ssh-ed25519", "missing"},
		{"ssh-ed25519 not*base64", "not valid"},
		{"ssh-ed25519 " + keyBlob("ssh-rsa", 32), "The key data is for ssh-rsa, not ssh-ed25519."},
	} {
		if _, problem := ParseSSHKey(c[0]); !strings.Contains(problem, c[1]) {
			t.Errorf("%q: %q", c[0], problem)
		}
	}
}

func TestKeySummary(t *testing.T) {
	data := keyBlob("ssh-ed25519", 32)
	eq(t, KeySummary(edKey), KeyBrief{"ed25519", "me@laptop", data[len(data)-10:]})
	eq(t, KeySummary("ecdsa-sha2-nistp256 AAAA x").Type, "ecdsa nistp256")
}

func TestUserNameProblem(t *testing.T) {
	eq(t, UserNameProblem("", nil), "")
	eq(t, UserNameProblem("alice", []string{"pablo"}), "")
	for _, c := range [][2]string{{"Alice", "Lowercase"}, {"1a", "Lowercase"}, {"root", "system account"}, {"pablo", "already exists"}, {strings.Repeat("a", 33), "32"}} {
		eq(t, strings.Contains(UserNameProblem(c[0], []string{"pablo"}), c[1]), true)
	}
}

func TestParseSSHKeys(t *testing.T) {
	rsa := "ssh-rsa " + keyBlob("ssh-rsa", 256) + " work"
	keys, problem := ParseSSHKeys(edKey + "\n\n  " + rsa + "\n")
	eq(t, problem, "")
	eq(t, keys, []string{edKey, rsa})
}

func TestParseSSHKeysProblems(t *testing.T) {
	_, problem := ParseSSHKeys(edKey + "\nssh-ed25519")
	eq(t, strings.HasPrefix(problem, "Key 2: "), true)
	_, problem = ParseSSHKeys("  \n")
	eq(t, problem != "", true)
}

func TestEditableList(t *testing.T) {
	list := func(e *EffectiveValue, fresh bool) any {
		l, ok := EditableList(e, fresh)
		if !ok {
			return nil
		}
		return l
	}
	here := Source{Kind: "here"}
	eq(t, list(&EffectiveValue{State: "value", Value: []any{"a"}, Source: here}, false), []string{"a"})
	eq(t, list(&EffectiveValue{State: "value", Value: []any{"a"}, Source: here, Pending: true}, false), nil)
	eq(t, list(&EffectiveValue{State: "error", Error: "boom"}, false), nil)
	eq(t, list(&EffectiveValue{State: "missing"}, false), nil)
	// Never read, e.g. past the cap on options per request.
	eq(t, list(nil, false), nil)
	// A user created here starts with empty lists.
	eq(t, list(nil, true), []string{})
}
