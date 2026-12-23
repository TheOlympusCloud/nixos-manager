package logic

import (
	"net/url"
	"regexp"
	"strings"
)

// Settings → Forgejo: links to Forgejo, and what its test results say.

var uriComponent = strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*")

// escapeSegments escapes each part of a path for a URL, keeping the slashes.
func escapeSegments(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = uriComponent.Replace(url.QueryEscape(s))
	}
	return strings.Join(parts, "/")
}

// CommitURL is a commit's page on Forgejo, or "" without a web address.
func CommitURL(web, sha string) string {
	if web == "" || sha == "" {
		return ""
	}
	return web + "/commit/" + uriComponent.Replace(url.QueryEscape(sha))
}

// FileURL is a file on a branch, as Forgejo shows it.
func FileURL(web, branch, path string) string {
	if web == "" || branch == "" || path == "" {
		return ""
	}
	return web + "/src/branch/" + escapeSegments(branch) + "/" + escapeSegments(path)
}

// OnRemote says whether the remote has the commit at index of the current
// branch's log: all but the ahead newest.
func OnRemote(index int, upstream string, ahead int) bool { return upstream != "" && index >= ahead }

// HookTarget is the webhook URL to paste into Forgejo, and why Forgejo may not reach it.
func HookTarget(origin string) (hook, warning string) {
	hook = origin + "/api/hooks/forgejo"
	u, err := url.Parse(origin)
	if err != nil {
		return hook, ""
	}
	if host := strings.ToLower(u.Hostname()); host == "localhost" || host == "::1" || strings.HasPrefix(host, "127.") {
		warning = "This address only works on this server itself. Connect to the console through the address Forgejo can reach (its LAN name or IP) and copy the URL from there."
	}
	return hook, warning
}

// CheckLabel is how a test result reads, and its tone: ok, warn, err or off.
type CheckLabel struct{ Title, Tone string }

// CheckTitle is each result of the connection test.
var CheckTitle = map[string]CheckLabel{
	"connected":        {"Connected", "ok"},
	"empty":            {"Connected · the repository is empty", "ok"},
	"readonly":         {"Connected, but read-only", "warn"},
	"unreachable":      {"Host unreachable", "err"},
	"auth":             {"Authentication refused", "err"},
	"not_found":        {"Repository not found", "err"},
	"host_key_changed": {"Host key changed", "err"},
	"no_remote":        {"No remote yet", "off"},
	"error":            {"Cannot connect", "err"},
}

var (
	sshRemote = regexp.MustCompile(`^ssh://(?:[^@/]+@)?(\[[^\]]+\]|[^:/]+)(?::(\d+))?/`)
	scpRemote = regexp.MustCompile(`^(?:[^@:/]+@)?([^:/]+):`)
)

// ForgetHostKey is the command that forgets a changed host key, for the host and
// port of an SSH remote; "" for other remotes.
func ForgetHostKey(remote, knownHosts string) string {
	re := scpRemote
	if strings.Contains(remote, "://") {
		re = sshRemote
	}
	m := re.FindStringSubmatch(remote)
	if m == nil || knownHosts == "" {
		return ""
	}
	name := m[1]
	if len(m) > 2 && m[2] != "" && m[2] != "22" {
		name = "[" + strings.TrimSuffix(strings.TrimPrefix(name, "["), "]") + "]:" + m[2]
	}
	return "ssh-keygen -R '" + name + "' -f '" + knownHosts + "'"
}
