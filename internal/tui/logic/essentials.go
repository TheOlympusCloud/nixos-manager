package logic

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// Essential is one setting of the curated page; Kind is "switch", "tristate", "select", "text" or "retention".
type Essential struct {
	Option, Label, Help, Kind string
	Choices                   []string
	// Suggest is offered in the input's list; other values are allowed.
	Suggest func() []string
	// Check, for text, checks the typed value ("" when fine).
	Check func(string) string
	// When: shown only when this other option is on.
	When string
	// Danger is the value that reads as unsafe.
	Danger any
}

// EssentialGroup is one card of the page.
type EssentialGroup struct {
	Title, Note string
	Items       []Essential
}

// TimeZones are the IANA time zones this computer knows, UTC first; only UTC without a zone database.
var TimeZones = sync.OnceValue(func() []string {
	var zones []string
	for _, dir := range []string{os.Getenv("TZDIR"), "/usr/share/zoneinfo", "/etc/zoneinfo"} {
		b, err := os.ReadFile(dir + "/zone.tab")
		if dir == "" || err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Split(line, "\t"); len(f) > 2 && !strings.HasPrefix(line, "#") && f[2] != "UTC" {
				zones = append(zones, f[2])
			}
		}
		break
	}
	slices.Sort(zones)
	return append([]string{"UTC"}, zones...)
})

var (
	locales    = []string{"en_US.UTF-8", "en_GB.UTF-8", "es_ES.UTF-8", "ca_ES.UTF-8", "de_DE.UTF-8", "fr_FR.UTF-8", "it_IT.UTF-8", "nl_NL.UTF-8", "pt_PT.UTF-8", "pt_BR.UTF-8", "pl_PL.UTF-8", "sv_SE.UTF-8", "ja_JP.UTF-8", "C.UTF-8"}
	keymaps    = []string{"us", "uk", "es", "de", "de-latin1", "fr", "it", "pt-latin1", "br-abnt2", "dvorak", "colemak", "sv-latin1", "no", "dk", "fi", "pl"}
	schedules  = []string{"daily", "weekly", "monthly", "Sun 03:00", "*-*-* 04:00"}
	localeName = regexp.MustCompile(`^[A-Za-z]+(_[A-Za-z]+)?(\.[A-Za-z0-9-]+)?(@\w+)?$`)
)

func noSpaces(v string) string {
	if strings.ContainsFunc(strings.TrimSpace(v), unicode.IsSpace) {
		return "No spaces."
	}
	return ""
}

var Essentials = []EssentialGroup{
	{Title: "Region", Note: "Clock, language and keyboard.", Items: []Essential{
		{Option: "time.timeZone", Label: "Time zone", Help: "Used by the clock, logs and timers.", Kind: "text", Suggest: TimeZones,
			Check: func(v string) string {
				if zones := TimeZones(); len(zones) > 1 && !slices.Contains(zones, strings.TrimSpace(v)) {
					return "Pick a zone from the list, e.g. Europe/Madrid."
				}
				return noSpaces(v)
			}},
		{Option: "i18n.defaultLocale", Label: "Language and formats", Help: "The default locale: messages, dates and numbers.", Kind: "text", Suggest: func() []string { return locales },
			Check: func(v string) string {
				if localeName.MatchString(strings.TrimSpace(v)) {
					return ""
				}
				return "A locale looks like en_US.UTF-8."
			}},
		{Option: "console.keyMap", Label: "Console keyboard", Help: "The keyboard layout on the text console.", Kind: "text", Suggest: func() []string { return keymaps }, Check: noSpaces},
	}},
	{Title: "Maintenance", Note: "Keep the Nix store from filling the disk.", Items: []Essential{
		{Option: "nix.gc.automatic", Label: "Automatic garbage collection", Help: "Delete store paths no generation uses any more.", Kind: "switch"},
		{Option: "nix.gc.dates", Label: "Schedule", Help: "When it runs: a systemd calendar time.", Kind: "text", Suggest: func() []string { return schedules }, When: "nix.gc.automatic",
			Check: func(v string) string {
				if strings.TrimSpace(v) != "" {
					return ""
				}
				return "Enter a schedule, e.g. weekly."
			}},
		{Option: "nix.gc.options", Label: "Keep generations for", Help: "Older system generations are deleted, so rollback reaches back this far.", Kind: "retention", When: "nix.gc.automatic"},
		{Option: "nix.optimise.automatic", Label: "Store optimisation", Help: "Deduplicate identical files in the store on a schedule.", Kind: "switch"},
	}},
	{Title: "Memory and network", Note: "Swap in RAM and the firewall.", Items: []Essential{
		{Option: "zramSwap.enable", Label: "Compressed swap in RAM (zram)", Help: "More usable memory for little CPU; good on small machines and desktops.", Kind: "switch"},
		{Option: "networking.firewall.enable", Label: "Firewall", Help: "Only listed ports accept connections. See Network for the open ports.", Kind: "switch", Danger: false},
	}},
	{Title: "SSH", Note: "Remote logins.", Items: []Essential{
		{Option: "services.openssh.enable", Label: "SSH server", Help: "Accept remote logins with OpenSSH.", Kind: "switch"},
		{Option: "services.openssh.settings.PasswordAuthentication", Label: "Password logins", Help: "Off means keys only, which stops password guessing. Add your key in Users first.",
			Kind: "tristate", When: "services.openssh.enable", Danger: true},
		{Option: "services.openssh.settings.PermitRootLogin", Label: "Root login", Help: "Whether root can log in over SSH.", Kind: "select",
			Choices: []string{"no", "prohibit-password", "forced-commands-only", "without-password", "yes"}, When: "services.openssh.enable", Danger: "yes"},
	}},
	{Title: "Protection and VPN", Note: "Ban attackers and join your tailnet.", Items: []Essential{
		{Option: "services.fail2ban.enable", Label: "fail2ban", Help: "Ban addresses after repeated failed logins.", Kind: "switch"},
		{Option: "services.tailscale.enable", Label: "Tailscale", Help: "Join your tailnet; log in on the machine once with tailscale up.", Kind: "switch"},
	}},
}

var EssentialOptions = func() []string {
	var out []string
	for _, g := range Essentials {
		for _, i := range g.Items {
			out = append(out, i.Option)
		}
	}
	return out
}()

var (
	retention     = regexp.MustCompile(`--delete-older-than\s+(\d+)d\b`)
	retentionFlag = regexp.MustCompile(`--delete-older-than\s+\S+`)
)

// RetentionDays reads "--delete-older-than 14d" as 14; false when the options say something else.
func RetentionDays(options any) (int, bool) {
	s, _ := options.(string)
	m := retention.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	return n, err == nil
}

// WithRetention is the gc options with the retention set to days, other flags kept.
func WithRetention(options any, days int) string {
	flag := "--delete-older-than " + strconv.Itoa(days) + "d"
	s, _ := options.(string)
	s = strings.TrimSpace(s)
	if at := retentionFlag.FindStringIndex(s); at != nil {
		return s[:at[0]] + flag + s[at[1]:]
	}
	return strings.TrimSpace(s + " " + flag)
}
