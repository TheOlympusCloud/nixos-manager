package logic

import "testing"

const testWeb = "https://forgejo.lan/pablo/nixos-config"

func TestLinksToForgejo(t *testing.T) {
	t.Run("builds commit and file pages", func(t *testing.T) {
		eq(t, CommitURL(testWeb, "abc123"), testWeb+"/commit/abc123")
		eq(t, FileURL(testWeb, "main", "hosts/pi/default.nix"), testWeb+"/src/branch/main/hosts/pi/default.nix")
		eq(t, FileURL(testWeb, "testing/pi", "a b/#1.nix"), testWeb+"/src/branch/testing/pi/a%20b/%231.nix")
	})
	t.Run("gives nothing without a web address", func(t *testing.T) {
		eq(t, CommitURL("", "abc"), "")
		eq(t, FileURL("", "main", "flake.nix"), "")
		eq(t, FileURL(testWeb, "", "flake.nix"), "")
	})
	t.Run("knows which commits the remote has", func(t *testing.T) {
		eq(t, OnRemote(0, "origin/main", 2), false)
		eq(t, OnRemote(1, "origin/main", 2), false)
		eq(t, OnRemote(2, "origin/main", 2), true)
		eq(t, OnRemote(0, "origin/main", 0), true)
		eq(t, OnRemote(5, "", 0), false)
	})
}

func TestHookTarget(t *testing.T) {
	hook, warning := HookTarget("http://nixmgr.lan:8080")
	eq(t, []string{hook, warning}, []string{"http://nixmgr.lan:8080/api/hooks/forgejo", ""})
	for _, origin := range []string{"http://127.0.0.1:8112", "http://localhost:8080"} {
		_, warning := HookTarget(origin)
		eq(t, warning != "", true)
	}
}

func TestForgetHostKey(t *testing.T) {
	const kh = "/var/lib/nixos-manager/ssh/known_hosts"
	eq(t, ForgetHostKey("ssh://git@forgejo.lan:2222/p/f.git", kh), "ssh-keygen -R '[forgejo.lan]:2222' -f '"+kh+"'")
	eq(t, ForgetHostKey("ssh://git@forgejo.lan/p/f.git", kh), "ssh-keygen -R 'forgejo.lan' -f '"+kh+"'")
	eq(t, ForgetHostKey("git@forgejo.lan:p/f.git", kh), "ssh-keygen -R 'forgejo.lan' -f '"+kh+"'")
	eq(t, ForgetHostKey("https://forgejo.lan/p/f.git", kh), "")
	eq(t, ForgetHostKey("git@forgejo.lan:p/f.git", ""), "")
}
