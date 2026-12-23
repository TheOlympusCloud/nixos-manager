package logic

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/internal/core"
)

const (
	// Shared takes the place of a machine name in edits of modules/managed.json, set for every machine.
	Shared     = core.SharedHost
	SharedFile = "modules/managed.json"
	// Home and a homeConfigurations name take the place of a machine name to edit a standalone home: home:pablo@laptop.
	Home       = core.HomePrefix
	HomeModule = "modules/managed-home.nix"
)

var nixPathName = regexp.MustCompile(`^[A-Za-z0-9._+-]+$`)

// HomeEditingLine is what a standalone home's modules need for its managed.json; a name a Nix path cannot hold goes in a string.
func HomeEditingLine(name string) string {
	path := "(./homes + " + JSON("/"+name+"/managed.json") + ")"
	if nixPathName.MatchString(name) {
		path = "./homes/" + name + "/managed.json"
	}
	return "(import ./" + HomeModule + " " + path + ")"
}

var homeName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@+-]{0,99}$`)

// HomeNameOk says whether a homeConfigurations name can be edited here, as the server accepts it: a folder name in homes/.
func HomeNameOk(name string) bool { return homeName.MatchString(name) }

// HomeDir is where a standalone home's own files go: homes/pablo@laptop.
func HomeDir(name string) string { return "homes/" + name }

// HomeEditable says whether edits here reach the home: they go to homes/<name>/managed.json, so it must load that file.
func HomeEditable(home core.Home) bool {
	return HomeNameOk(home.Name) && home.ManagedFile != nil && *home.ManagedFile == HomeDir(home.Name)+"/managed.json"
}

// managedFileOf is the machine's managed.json, "" for a Code only machine.
func managedFileOf(host core.Host) string {
	if host.ManagedFile == nil {
		return ""
	}
	return *host.ManagedFile
}

func managedAtLeast(host core.Host, version int) bool {
	return managedFileOf(host) != "" && host.ManagedVersion >= version
}

// AppliesShared says whether the machine's modules/managed.nix applies modules/managed.json (version 3).
func AppliesShared(host core.Host) bool { return managedAtLeast(host, 3) }

// TakesFromInputs says whether it takes a package from another nixpkgs (version 4).
func TakesFromInputs(host core.Host) bool { return managedAtLeast(host, 4) }

// LinksSecrets says whether it puts secrets in homes (version 5).
func LinksSecrets(host core.Host) bool { return managedAtLeast(host, 5) }

// ManagesApps says whether it writes app configs and keyring entries in homes (version 6).
func ManagesApps(host core.Host) bool { return managedAtLeast(host, 6) }

// PackageRow is one row of a packages table.
type PackageRow struct {
	Name    string
	Version string
	Files   []string
	// Attr: in managed.json's list, by this attribute.
	Attr string
	// Overridden: changed by managed.json or packages/<attr>.nix, by this attribute.
	Overridden string
	// Pending: added in managed.json, not in the evaluation yet.
	Pending bool
	// Removed: taken out by name (removedPackages), in the evaluation or not yet.
	Removed bool
	// SharedAttr: in modules/managed.json's list (every machine), by this attribute.
	SharedAttr string
	// RemovedShared: taken out by name in modules/managed.json, for every machine.
	RemovedShared bool
	// SharedOverride: changed by modules/managed.json, by this attribute, and not by the machine's own.
	SharedOverride string
	// Core: NixOS's own package for a working system.
	Core bool
}

// MachineDir is the folder of a machine's managed.json, where its own Nix files go: hosts/pc.
func MachineDir(host core.Host) string {
	f := managedFileOf(host)
	if f == "" {
		return "hosts/" + host.Name
	}
	if i := strings.LastIndexByte(f, '/'); i >= 0 {
		return f[:i]
	}
	return f
}

func PackageFile(host core.Host, attr string) string {
	return MachineDir(host) + "/packages/" + attr + ".nix"
}
func HostNixFile(host core.Host) string { return MachineDir(host) + "/custom.nix" }
func HomeNixFile(host core.Host, user string) string {
	return MachineDir(host) + "/home/" + user + "/custom.nix"
}
func DotfilesDir(host core.Host, user string) string {
	return MachineDir(host) + "/home/" + user + "/files/"
}

// SecretTemplatesDir holds files with secrets: each @secret:<name>@ in them is filled in on the machine.
func SecretTemplatesDir(host core.Host, user string) string {
	return MachineDir(host) + "/home/" + user + "/templates/"
}

// HomePathProblem says why path cannot be a new file in ~ ("" when it can, or is empty): it stays inside the home and is none of taken.
func HomePathProblem(path string, taken []string) string {
	f := strings.TrimSpace(path)
	if f == "" {
		return ""
	}
	parts := strings.Split(f, "/")
	if strings.HasPrefix(f, "/") || strings.HasPrefix(f, "~") || slices.ContainsFunc(parts, func(s string) bool { return s == ".." || s == "" || s == "." }) {
		return "A path inside the home folder, such as .config/starship.toml."
	}
	if slices.ContainsFunc(parts, func(s string) bool { return strings.ToLower(s) == ".git" }) {
		return "A .git folder cannot be kept in the repository."
	}
	if slices.Contains(taken, f) {
		return "That file is already here."
	}
	return ""
}

// AttrOf is the attribute of a package name in managed.json's lists or overrides: nodejs -> nodejs_22; "" for none.
// managed is the machine's or home's ManagedPackages.
func AttrOf(managed map[string]string, name string, attrs []string) string {
	for _, match := range []func(string) bool{
		func(a string) bool { return a == name },
		func(a string) bool { return managed[a] == name },
		func(a string) bool { return lastAttr(a) == name },
	} {
		if i := slices.IndexFunc(attrs, match); i >= 0 {
			return attrs[i]
		}
	}
	return ""
}

func lastAttr(a string) string { return a[strings.LastIndexByte(a, '.')+1:] }

// OverriddenAttrs are the attributes changed on the machine: in managed.json, or by a packages/<attr>.nix file.
func OverriddenAttrs(host core.Host, managed *core.ManagedView, paths []string) []string {
	dir := MachineDir(host) + "/packages/"
	var out []string
	if managed != nil {
		out = slices.Collect(maps.Keys(managed.PackageOverrides))
	}
	for _, p := range paths {
		if attr, ok := strings.CutPrefix(p, dir); ok && !strings.Contains(attr, "/") {
			if attr, ok = strings.CutSuffix(attr, ".nix"); ok {
				out = append(out, attr)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// compareText orders names for reading: punctuation, then digits, then letters whatever their case.
func compareText(a, b string) int {
	key := func(s string) string {
		return strings.Map(func(r rune) rune {
			if i := strings.IndexRune("_-.@", r); i >= 0 {
				return rune(i + 1)
			}
			return r
		}, strings.ToLower(s))
	}
	// Names that differ only in case: lower case first.
	return cmp.Or(strings.Compare(key(a), key(b)), strings.Compare(b, a))
}

// packageLists are the two files' lists of one kind (the system's or a user's home), as managed.nix joins them.
type packageLists struct{ attrs, removed, sharedAttrs, removedShared []string }

// packageRows are rows for what is installed and what the evaluation lists as removed, plus what
// the files add or take out that it does not show yet. system: the machine's own packages, whose
// files (ownFile is its managed.json) say where each comes from; a home's packages come without files.
func packageRows(managed map[string]string, l packageLists, installed, removedEval []core.Package, system bool, ownFile string, extra func(*PackageRow)) []PackageRow {
	known := map[string]bool{}
	for _, p := range slices.Concat(installed, removedEval) {
		known[p.Name] = true
	}
	unknown := func(a string) bool { return !known[a] && !known[lastAttr(a)] && !known[managed[a]] }
	from := func(p core.Package, file string) bool { return !system || slices.Contains(p.Files, file) }
	var rows []PackageRow
	add := func(r PackageRow) {
		extra(&r)
		rows = append(rows, r)
	}
	row := func(p core.Package, evalRemoved bool) {
		r := PackageRow{Name: p.Name, Version: p.Version, Files: p.Files}
		if from(p, ownFile) {
			r.Attr = AttrOf(managed, p.Name, l.attrs)
		}
		if from(p, SharedFile) {
			r.SharedAttr = AttrOf(managed, p.Name, l.sharedAttrs)
		}
		// What either file adds stays whatever the shared file removes (nodejs_20 replaced by
		// nodejs_24); a name the machine removes takes out what the shared file adds.
		r.RemovedShared = slices.Contains(l.removedShared, p.Name) && r.Attr == "" && r.SharedAttr == ""
		r.Removed = evalRemoved || slices.Contains(l.removed, p.Name) && r.Attr == "" || r.RemovedShared
		add(r)
	}
	for _, p := range installed {
		row(p, false)
	}
	for _, p := range removedEval {
		row(p, true)
	}
	for _, a := range l.attrs {
		if !unknown(a) {
			continue
		}
		files := []string{}
		if system && ownFile != "" {
			files = []string{ownFile}
		}
		add(PackageRow{Name: a, Files: files, Attr: a, Pending: true})
	}
	for _, a := range l.sharedAttrs {
		name, ok := managed[a]
		if !ok {
			name = a
		}
		if !unknown(a) || slices.Contains(l.attrs, a) || slices.Contains(l.removed, name) {
			continue
		}
		files := []string{}
		if system {
			files = []string{SharedFile}
		}
		add(PackageRow{Name: a, Files: files, SharedAttr: a, Pending: true})
	}
	// Removed by name, but the evaluation does not know the package: still listed, to give it back.
	seen := map[string]bool{}
	for _, n := range slices.Concat(l.removed, l.removedShared) {
		if !seen[n] && !known[n] {
			rows = append(rows, PackageRow{Name: n, Files: []string{}, Removed: true, RemovedShared: slices.Contains(l.removedShared, n) && !slices.Contains(l.removed, n)})
		}
		seen[n] = true
	}
	slices.SortStableFunc(rows, func(a, b PackageRow) int { return compareText(a.Name, b.Name) })
	return rows
}

// SystemRows are the machine's packages: installed ones (the evaluation's), ones added since
// (pending), and ones taken out by name, whether the evaluation shows it yet.
// shared is modules/managed.json, given when the machine applies it.
func SystemRows(host core.Host, managed *core.ManagedView, paths []string, shared *core.ManagedView) []PackageRow {
	changed := OverriddenAttrs(host, managed, paths)
	var l packageLists
	var sharedChanged []string
	if managed != nil {
		l.attrs, l.removed = managed.Packages, managed.RemovedPackages
	}
	if shared != nil {
		l.sharedAttrs, l.removedShared = shared.Packages, shared.RemovedPackages
		sharedChanged = slices.Sorted(maps.Keys(shared.PackageOverrides))
	}
	// A Code only machine has no managed.json: "" matches no file.
	return packageRows(host.ManagedPackages, l, host.Packages, host.RemovedPackages, true, managedFileOf(host), func(r *PackageRow) {
		r.Overridden = AttrOf(host.ManagedPackages, r.Name, changed)
		if r.Overridden == "" {
			r.SharedOverride = AttrOf(host.ManagedPackages, r.Name, sharedChanged)
			r.Overridden = r.SharedOverride
		}
		r.Core = slices.Contains(host.CorePackages, r.Name)
	})
}

func namedPackages(names []string) []core.Package {
	out := make([]core.Package, len(names))
	for i, n := range names {
		out[i] = core.Package{Name: n, Files: []string{}}
	}
	return out
}

// HomeRows are a user's home-manager packages, as the evaluation lists them and as managed.json changes
// them; shared (modules/managed.json) counts only where managed.json has the user's home.
func HomeRows(host core.Host, user string, managed, shared *core.ManagedView) []PackageRow {
	var l packageLists
	if managed != nil {
		if mine, ok := managed.Home[user]; ok {
			l.attrs, l.removed = mine.Packages, mine.RemovedPackages
			if shared != nil {
				theirs := shared.Home[user]
				l.sharedAttrs, l.removedShared = theirs.Packages, theirs.RemovedPackages
			}
		}
	}
	var installed []string
	if i := slices.IndexFunc(host.Users, func(u core.User) bool { return u.Name == user }); i >= 0 && host.Users[i].Home != nil {
		installed = host.Users[i].Home.Packages
	}
	return packageRows(host.ManagedPackages, l, namedPackages(installed), nil, false, "", func(*PackageRow) {})
}

// StandaloneRows are a standalone home's packages, as the evaluation lists them and as its managed.json changes them.
func StandaloneRows(home core.Home, managed *core.ManagedView) []PackageRow {
	var l packageLists
	if managed != nil {
		l.attrs, l.removed = managed.Packages, managed.RemovedPackages
	}
	return packageRows(home.ManagedPackages, l, namedPackages(home.Packages), nil, false, "", func(*PackageRow) {})
}

var releaseNumber = regexp.MustCompile(`^\d{2}\.\d{2}`)

// HomeStateVersion is the release a new home starts at (home.stateVersion): the machine's NixOS release, 26.05.
func HomeStateVersion(host core.Host) string {
	return cmp.Or(releaseNumber.FindString(host.Release), host.StateVersion)
}

// ---- copying a customisation or a home to other machines ----

// CopyTargets are the machines a package's customisation can be copied to from `from`: editable, with a
// managed.nix that applies it (version 2). For a user's home (user not ""), also with the user and home-manager.
func CopyTargets(hosts []core.Host, from string, user string) []core.Host {
	var out []core.Host
	for _, h := range hosts {
		if h.Name != from && managedAtLeast(h, 2) &&
			(user == "" || h.HomeManager && slices.ContainsFunc(h.Users, func(u core.User) bool { return u.Name == user })) {
			out = append(out, h)
		}
	}
	return out
}

// CopySummary is one sentence per outcome of a copy; ok is false when a machine did not get it.
func CopySummary(what string, results []core.CopyResult) (text string, ok bool) {
	// A machine whose files were written before its managed.json failed counts as not copied.
	var copied, same, parts []string
	ok = true
	for _, r := range results {
		if r.Changed && r.Error == "" {
			copied = append(copied, r.Host)
		}
		if !r.Changed && len(r.Conflicts) == 0 && r.Error == "" {
			same = append(same, r.Host)
		}
	}
	if len(copied) > 0 {
		parts = append(parts, "Copied "+what+" to "+strings.Join(copied, ", ")+".")
	}
	if len(same) > 0 {
		verb := "has"
		if len(same) > 1 {
			verb = "have"
		}
		parts = append(parts, strings.Join(same, ", ")+" already "+verb+" it.")
	}
	for _, r := range results {
		if len(r.Conflicts) > 0 {
			parts = append(parts, "Not copied to "+r.Host+", which has another value for "+strings.Join(r.Conflicts, ", ")+".")
		} else if r.Error != "" {
			parts = append(parts, "Not copied to "+r.Host+": "+r.Error+".")
		}
		ok = ok && len(r.Conflicts) == 0 && r.Error == ""
	}
	return strings.Join(parts, " "), ok
}

// ---- override arguments as text: one `name = <JSON value>` per line ----

// FormatArgs writes {withVimKeys: true} as "withVimKeys = true".
func FormatArgs(args map[string]any) string {
	var lines []string
	for _, k := range slices.Sorted(maps.Keys(args)) {
		lines = append(lines, k+" = "+JSON(args[k]))
	}
	return strings.Join(lines, "\n")
}

var argLine = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_'-]*)\s*=\s*(.+?)\s*;?$`)

// ParseArgs reads "withVimKeys = true" lines. Values are JSON (true, 3, "text", [..], {..}),
// as managed.json keeps them; a trailing ; is allowed. problem is "" when every line reads.
func ParseArgs(text string) (args map[string]any, problem string) {
	args = map[string]any{}
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := argLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Sprintf("Line %d: write name = value.", i+1)
		}
		v, ok := parseJSON(m[2])
		if !ok {
			return nil, fmt.Sprintf("Line %d: %s is not a JSON value: use true, 3, \"text\" or [ … ].", i+1, m[2])
		}
		args[m[1]] = v
	}
	return args, ""
}

// OverrideSummary is what an override changes, in a few words.
func OverrideSummary(o *core.PackageOverride, rawFile bool) string {
	var parts []string
	if o != nil {
		if o.From != "" {
			parts = append(parts, "from "+o.From)
		}
		if n := len(o.Override); n > 0 {
			parts = append(parts, Plural(n, "argument"))
		}
		if n := len(o.OverrideAttrs); n > 0 {
			parts = append(parts, Plural(n, "attribute"))
		}
		if o.Version != "" {
			parts = append(parts, "version "+o.Version)
		} else if o.Src != nil {
			parts = append(parts, "another source")
		}
		if n := len(o.Patches); n > 0 {
			parts = append(parts, Plural(n, "patch", "patches"))
		}
	}
	if rawFile {
		parts = append(parts, "Nix file")
	}
	return strings.Join(parts, " · ")
}

// CleanOverride drops empty parts, so an override with nothing left (nil) puts the package back.
func CleanOverride(o core.PackageOverride) *core.PackageOverride {
	trim := strings.TrimSpace
	out := core.PackageOverride{From: trim(o.From), Version: trim(o.Version)}
	if len(o.Override) > 0 {
		out.Override = o.Override
	}
	if len(o.OverrideAttrs) > 0 {
		out.OverrideAttrs = o.OverrideAttrs
	}
	if s := o.Src; s != nil && (trim(s.URL) != "" || trim(s.GitHub) != "") {
		if url := trim(s.URL); url != "" {
			out.Src = &core.PackageSource{URL: url}
		} else {
			out.Src = &core.PackageSource{GitHub: trim(s.GitHub), Rev: trim(s.Rev)}
		}
		out.Src.Hash = trim(s.Hash)
	}
	for _, p := range o.Patches {
		if file := trim(p.File); file != "" {
			out.Patches = append(out.Patches, core.PackagePatch{File: file})
		} else if url := trim(p.URL); url != "" {
			out.Patches = append(out.Patches, core.PackagePatch{URL: url, Hash: trim(p.Hash)})
		}
	}
	if out.From == "" && out.Version == "" && out.Override == nil && out.OverrideAttrs == nil && out.Src == nil && out.Patches == nil {
		return nil
	}
	return &out
}

// ---- another nixpkgs to take a package from ----

var nixpkgsURL = regexp.MustCompile(`(?i)^github:[^/]+/nixpkgs(/|$)`)

// OtherNixpkgs are the locked flake inputs that are a nixpkgs (a fork too), less the one named nixpkgs: the machines' own.
func OtherNixpkgs(inputs []core.Input) []string {
	var out []string
	for _, i := range inputs {
		if i.Name != "nixpkgs" && nixpkgsURL.MatchString(i.URL) {
			out = append(out, i.Name)
		}
	}
	return out
}

var identStart = regexp.MustCompile(`^[A-Za-z_]`)

// NixpkgsInputLine adds a branch of NixOS/nixpkgs to flake.nix's inputs; a name not starting with a letter or _ is quoted.
func NixpkgsInputLine(name, branch string) string {
	if !identStart.MatchString(name) {
		name = JSON(name)
	}
	return name + `.url = "github:NixOS/nixpkgs/` + branch + `";`
}

// ---- starters for the files next to managed.json ----

func PackageFileTemplate(attr, host string) string {
	return fmt.Sprintf(`# How %[1]s is built on %[2]s, applied after what is set by clicking.
# pkg is %[1]s as nixpkgs has it, with those changes; return the package to use.
# pkgs has every change on this machine (do not read pkgs.%[1]s here: use pkg); prev has none.
{ pkgs, prev, lib, ... }:
pkg:
pkg.overrideAttrs (old: {
  # patches = (old.patches or [ ]) ++ [ ./../patches/fix.patch ];
  # configureFlags = (old.configureFlags or [ ]) ++ [ "--enable-something" ];
})
`, attr, host)
}

func HostNixTemplate(host string) string {
	return `# ` + host + `'s own NixOS settings, next to what is set by clicking in managed.json.
# Anything NixOS can do goes here; modules/managed.nix imports this file.
{ config, lib, pkgs, ... }:
{
}
`
}

func StandaloneNixTemplate(name string) string {
	return `# ` + name + `'s own home-manager settings, next to what is set by clicking.
# Anything home-manager can do goes here; modules/managed-home.nix imports this file.
{ config, lib, pkgs, ... }:
{
}
`
}

func HomeNixTemplate(user, host string) string {
	return `# ` + user + `'s home-manager settings on ` + host + `, next to what is set by clicking.
# Anything home-manager can do goes here; modules/managed.nix imports this file.
{ config, lib, pkgs, ... }:
{
}
`
}
