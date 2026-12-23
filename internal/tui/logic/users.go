package logic

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Users and SSH keys: checks before they reach managed.json.

var keyTypes = []string{"ssh-ed25519", "ssh-rsa", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521", "sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com"}

// SSHKey is one authorized_keys line in its parts.
type SSHKey struct{ Type, Data, Comment string }

const pasteKey = "Paste a public key, e.g. the contents of ~/.ssh/id_ed25519.pub."

var base64Text = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)

func keyFields(line string) (typ, data, comment string) {
	f := append(strings.Fields(line), "", "")
	return f[0], f[1], strings.TrimSpace(strings.Join(f[2:], " "))
}

// ParseSSHKey reads one authorized_keys line ("ssh-ed25519 AAAA… me@laptop"), or says why it is not one.
func ParseSSHKey(line string) (key SSHKey, problem string) {
	typ, data, comment := keyFields(line)
	switch {
	case typ == "":
		return key, pasteKey
	case typ == "ssh-dss":
		return key, "DSA keys are no longer accepted by OpenSSH; use an ed25519 key."
	case !slices.Contains(keyTypes, typ):
		if strings.Contains(line, "PRIVATE KEY") {
			return key, "This is a private key. Never share it; paste the .pub file instead."
		}
		return key, "A public key starts with its type, e.g. ssh-ed25519 or ssh-rsa, then the key data."
	case data == "":
		return key, "The key data after the type is missing."
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil || !base64Text.MatchString(data) {
		return key, "The key data is not valid; copy the whole line from the .pub file."
	}
	// The data starts with its own type: a 4-byte length, then the name.
	var head [4]byte
	copy(head[:], raw)
	inner := ""
	if len(raw) > 4 {
		inner = string(raw[4 : 4+min(uint64(binary.BigEndian.Uint32(head[:])), uint64(len(raw)-4))])
	}
	if inner != typ {
		if inner == "" {
			inner = "another type"
		}
		return key, "The key data is for " + inner + ", not " + typ + "."
	}
	return SSHKey{typ, data, comment}, ""
}

// EditableList is a list option to edit; false while its value is not known: a list set here replaces
// the whole option, so editing from a guess would drop entries written in code.
// fresh: a user created here that no evaluation has seen yet, whose lists start empty.
func EditableList(e *EffectiveValue, fresh bool) ([]string, bool) {
	if e != nil && e.State == "value" {
		items, ok := e.Value.([]any)
		if ss, isStrings := e.Value.([]string); isStrings {
			return ss, !e.Pending && Copyable(ss)
		}
		if e.Pending || !ok || !Copyable(items) {
			return nil, false
		}
		out := make([]string, len(items))
		for i, x := range items {
			out[i] = fmt.Sprint(x)
		}
		return out, true
	}
	if fresh {
		return []string{}, true
	}
	return nil, false
}

// ParseSSHKeys reads every key in pasted text, one per line, or gives the first line's problem.
func ParseSSHKeys(text string) (keys []string, problem string) {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	for i, l := range lines {
		k, problem := ParseSSHKey(l)
		if problem != "" {
			if len(lines) > 1 {
				problem = fmt.Sprintf("Key %d: %s", i+1, problem)
			}
			return nil, problem
		}
		keys = append(keys, strings.TrimSpace(k.Type+" "+k.Data+" "+k.Comment))
	}
	if len(keys) == 0 {
		return nil, pasteKey
	}
	return keys, ""
}

// KeyBrief is what to show of a key: its type, its comment and the end of the data.
type KeyBrief struct{ Type, Comment, Tail string }

var keyPrefix = regexp.MustCompile(`^ssh-|@openssh\.com$`)

// KeySummary reads "ssh-ed25519 AAAA…xyz me@laptop".
func KeySummary(line string) KeyBrief {
	typ, data, comment := keyFields(line)
	typ = keyPrefix.ReplaceAllString(typ, "")
	if rest, ok := strings.CutPrefix(typ, "ecdsa-sha2-"); ok {
		typ = "ecdsa " + rest
	}
	return KeyBrief{typ, comment, data[max(0, len(data)-10):]}
}

var reservedNames = []string{"root", "nobody", "daemon", "bin", "sys", "sshd", "messagebus", "systemd-network", "nixbld"}

var newUserName = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)

// UserNameProblem says what is wrong with a new user name, or "" when it is fine.
func UserNameProblem(name string, existing []string) string {
	switch {
	case name == "":
		return ""
	case !newUserName.MatchString(name):
		return "Lowercase letters, digits, - and _, starting with a letter."
	case len(name) > 32:
		return "At most 32 characters."
	case slices.Contains(reservedNames, name):
		return name + " is a system account."
	case slices.Contains(existing, name):
		return name + " already exists on this machine."
	}
	return ""
}

// UserGroup is a group offered when adding users, with what it gives.
type UserGroup struct{ Name, Note string }

var CommonGroups = []UserGroup{
	{"wheel", "administrator: can use sudo"},
	{"networkmanager", "change network settings"},
	{"docker", "run containers"},
	{"video", "cameras and GPU access"},
	{"audio", "sound devices"},
	{"dialout", "serial ports"},
	{"input", "input devices"},
}
