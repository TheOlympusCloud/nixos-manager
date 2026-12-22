package core

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strings"
)

// PackageResult is one nixpkgs package from the package index.
type PackageResult struct {
	Attr        string `json:"attr"`
	Pname       string `json:"pname"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

// OptionDoc is one documented NixOS option of a machine.
type OptionDoc struct {
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Description *string `json:"description"`
	Default     *string `json:"default"`
	Example     *string `json:"example"`
	ReadOnly    bool    `json:"readOnly"`
}

// lockedNixpkgs is the nixpkgs input of flake.lock: what it pins, and what
// flake.nix asked for (its channel branch, such as nixos-26.05). ok is false
// without one.
func lockedNixpkgs(lock []byte) (locked, original lockRef, ok bool) {
	var l flakeLock
	if json.Unmarshal(lock, &l) != nil {
		return locked, original, false
	}
	var node string
	if json.Unmarshal(l.Nodes[l.Root].Inputs["nixpkgs"], &node) != nil {
		return locked, original, false
	}
	n, ok := l.Nodes[node]
	return n.Locked, n.Original, ok
}

// nixpkgsRef is the exact nixpkgs the flake locks, so package search matches
// what the machines get. Without a lock it falls back to the registry.
func nixpkgsRef(lock []byte) string {
	in, _, ok := lockedNixpkgs(lock)
	if !ok {
		return "nixpkgs"
	}
	switch in.Type {
	case "github", "gitlab", "sourcehut":
		return fmt.Sprintf("%s:%s/%s/%s", in.Type, in.Owner, in.Repo, in.Rev)
	case "git":
		return "git+" + in.URL + "?rev=" + in.Rev
	case "tarball", "file":
		return in.URL
	case "path":
		return "path:" + in.Path
	}
	return "nixpkgs"
}

// score ranks a match: exact name, name prefix, name contains, description only.
// Every word of the query must appear in the name or the description.
func score(name, desc, q string) int {
	name, desc = strings.ToLower(name), strings.ToLower(desc)
	for _, w := range strings.Fields(q) {
		if !strings.Contains(name, w) && !strings.Contains(desc, w) {
			return -1
		}
	}
	switch {
	case name == q:
		return 0
	case strings.HasPrefix(name, q):
		return 1
	case strings.Contains(name, q):
		return 2
	}
	return 3
}

func rankPackages(idx []PackageResult, q string, limit int) []PackageResult {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return []PackageResult{}
	}
	type hit struct {
		p PackageResult
		s int
	}
	var hits []hit
	for _, p := range idx {
		s := score(p.Attr, p.Description, q)
		if ps := score(p.Pname, p.Description, q); ps >= 0 && (s < 0 || ps < s) {
			s = ps
		}
		if s >= 0 {
			hits = append(hits, hit{p, s})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.s != b.s {
			return a.s - b.s
		}
		if len(a.p.Attr) != len(b.p.Attr) {
			return len(a.p.Attr) - len(b.p.Attr)
		}
		return strings.Compare(a.p.Attr, b.p.Attr)
	})
	out := []PackageResult{}
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].p)
	}
	return out
}

// rankOptions ranks like packages, then puts .enable first and shallow options
// before deep ones, which is what browsing a prefix such as services.openssh needs.
func rankOptions(idx []OptionDoc, q string, limit int) []OptionDoc {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return []OptionDoc{}
	}
	type hit struct {
		o OptionDoc
		s int
	}
	var hits []hit
	for _, o := range idx {
		desc := ""
		if o.Description != nil {
			desc = *o.Description
		}
		if s := score(o.Name, desc, q); s >= 0 {
			hits = append(hits, hit{o, s})
		}
	}
	enable := func(o OptionDoc) int {
		if strings.HasSuffix(o.Name, ".enable") {
			return 0
		}
		return 1
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.s != b.s {
			return a.s - b.s
		}
		if d := enable(a.o) - enable(b.o); d != 0 {
			return d
		}
		if d := strings.Count(a.o.Name, ".") - strings.Count(b.o.Name, "."); d != 0 {
			return d
		}
		return strings.Compare(a.o.Name, b.o.Name)
	})
	out := []OptionDoc{}
	for i := 0; i < len(hits) && i < limit; i++ {
		out = append(out, hits[i].o)
	}
	return out
}

func (js *Jobs) lockFile() []byte {
	b, _ := js.Repo.root.ReadFile("flake.lock")
	return b
}

// indexKey names an index. Options also depend on the repo's own modules, so
// their key follows the last commit as well as flake.lock.
func (js *Jobs) indexKey(ctx context.Context, kind, host string) string {
	lock := js.lockFile()
	if kind == "packages" {
		return "packages " + nixpkgsRef(lock)
	}
	h := sha256.Sum256(lock)
	head, _ := js.Repo.headTree(ctx)
	return "options " + host + " " + hex.EncodeToString(h[:8]) + " " + head
}

// index returns a ready index, or the job building it, or the error that
// stopped the last build (until RefreshIndex).
func (js *Jobs) index(ctx context.Context, kind, host string) (any, *Job, error) {
	if kind == "options" && !validTarget(host) {
		return nil, nil, errorf(ErrInvalid, "invalid machine or home name %q", host)
	}
	key := js.indexKey(ctx, kind, host)
	js.mu.Lock()
	defer js.mu.Unlock()
	if idx, ok := js.indexes[key]; ok {
		return idx, nil, nil
	}
	if err, ok := js.indexErrs[key]; ok {
		return nil, nil, err
	}
	for _, j := range js.jobs {
		if j.key == key && !j.finishedState() {
			return nil, j, nil
		}
	}
	return js.startIndex(ctx, kind, host, key)
}

// startIndex queues an index build; js.mu must be held.
func (js *Jobs) startIndex(ctx context.Context, kind, host, key string) (any, *Job, error) {
	tree := ""
	if kind == "options" {
		js.mu.Unlock() // WorkingTree takes the repo lock; never hold both
		var err error
		tree, err = js.Repo.WorkingTree(ctx)
		js.mu.Lock()
		if err != nil {
			return nil, nil, err
		}
		for _, j := range js.jobs { // another request may have started it while unlocked
			if j.key == key && !j.finishedState() {
				return nil, j, nil
			}
		}
	}
	j, err := js.enqueue(JobRequest{Kind: kind, Host: host}, tree, key)
	return nil, j, err
}

// SearchPackages searches the locked nixpkgs. While the index is being built
// (minutes the first time) it returns the job instead.
func (js *Jobs) SearchPackages(ctx context.Context, q string, limit int) ([]PackageResult, *Job, error) {
	idx, job, err := js.index(ctx, "packages", "")
	if idx == nil {
		return nil, job, err
	}
	return rankPackages(idx.([]PackageResult), q, clampLimit(limit)), nil, nil
}

// SearchOptions searches the documented options of one machine.
func (js *Jobs) SearchOptions(ctx context.Context, host, q string, limit int) ([]OptionDoc, *Job, error) {
	idx, job, err := js.index(ctx, "options", host)
	if idx == nil {
		return nil, job, err
	}
	return rankOptions(idx.([]OptionDoc), q, clampLimit(limit)), nil, nil
}

// Option returns the option named exactly name, if the machine has it.
func (js *Jobs) Option(ctx context.Context, host, name string) (*OptionDoc, *Job, error) {
	idx, job, err := js.index(ctx, "options", host)
	if idx == nil {
		return nil, job, err
	}
	for _, o := range idx.([]OptionDoc) {
		if o.Name == name {
			return &o, nil, nil
		}
	}
	return nil, nil, errorf(ErrNotFound, "%s has no option %s", host, name)
}

// RefreshIndex forgets an index (or its last error) and builds it again.
func (js *Jobs) RefreshIndex(ctx context.Context, kind, host string) (*Job, error) {
	if kind != "packages" && kind != "options" {
		return nil, errorf(ErrInvalid, "unknown index %q (want packages or options)", kind)
	}
	if kind == "options" && !validTarget(host) {
		return nil, errorf(ErrInvalid, "invalid machine or home name %q", host)
	}
	key := js.indexKey(ctx, kind, host)
	js.mu.Lock()
	defer js.mu.Unlock()
	delete(js.indexes, key)
	delete(js.indexErrs, key)
	_, j, err := js.startIndex(ctx, kind, host, key)
	return j, err
}

func clampLimit(n int) int {
	if n <= 0 || n > 200 {
		return 50
	}
	return n
}

func (js *Jobs) runIndex(ctx context.Context, job *Job) (err error) {
	defer func() {
		js.mu.Lock()
		// Every lock change or commit asks for a new index: keep only the newest
		// of this kind (and machine), as each can take tens of megabytes.
		family := job.Req.Kind + " "
		if job.Req.Kind == "options" {
			family += job.Req.Host + " "
		}
		older := func(k string) bool { return k != job.key && strings.HasPrefix(k, family) }
		maps.DeleteFunc(js.indexes, func(k string, _ any) bool { return older(k) })
		maps.DeleteFunc(js.indexErrs, func(k string, _ error) bool { return older(k) })
		if err != nil && !cancelled(ctx) { // a cancelled build is not remembered: asking again starts it again
			js.indexErrs[job.key] = fmt.Errorf("building the %s index failed: %w", job.Req.Kind, err)
		}
		js.mu.Unlock()
	}()
	switch job.Req.Kind {
	case "packages":
		idx, err := js.releasePackages(ctx, job)
		if err != nil {
			return err
		}
		fmt.Fprintf(job, "Indexed %d packages.\n", len(idx))
		js.mu.Lock()
		js.indexes[job.key] = idx
		js.mu.Unlock()
	case "options":
		fmt.Fprintf(job, "Indexing the NixOS options of %s.\n", job.Req.Host)
		src, cleanup, err := js.snapshot(ctx, job.tree)
		if err != nil {
			return err
		}
		defer cleanup()
		var idx []OptionDoc
		if err := js.evalJSON(ctx, src, map[string]string{"host": job.Req.Host}, nixExpr("options.nix"), &idx); err != nil {
			return err
		}
		fmt.Fprintf(job, "Indexed %d options.\n", len(idx))
		js.mu.Lock()
		js.indexes[job.key] = idx
		js.mu.Unlock()
	}
	return nil
}

// NixOSReleases is the bucket NixOS channels publish their releases in: each
// has packages.json.br, every package of its nixpkgs revision, so searching
// them needs no evaluation of nixpkgs here.
const NixOSReleases = "https://nix-releases.s3.amazonaws.com"

const (
	maxReleasePages = 50       // of 1000 releases: every channel's whole history
	maxPackageList  = 64 << 20 // compressed; a release's is about 9 MB
	maxPackageJSON  = 2 << 30  // its JSON, about 350 MB
)

// releasePackages reads the package list of the NixOS release of the locked
// nixpkgs: the release its channel published of that revision.
func (js *Jobs) releasePackages(ctx context.Context, job *Job) ([]PackageResult, error) {
	locked, original, _ := lockedNixpkgs(js.lockFile())
	channel := cmp.Or(original.Ref, locked.Ref)
	if locked.Rev == "" || releaseDir(channel) == "" {
		return nil, errorf(ErrNotFound, "no package index for this revision: flake.lock does not pin nixpkgs to a NixOS channel (such as github:NixOS/nixpkgs/nixos-26.05), whose releases list their packages")
	}
	fmt.Fprintf(job, "Looking for the %s release of nixpkgs %.12s.\n", channel, locked.Rev)
	rel, err := js.releaseOf(ctx, releaseDir(channel), locked.Rev)
	if err != nil {
		return nil, fmt.Errorf("cannot list the releases of %s: %w", channel, err)
	}
	if rel == "" {
		return nil, errorf(ErrNotFound, "no package index for this revision: %s has no release of nixpkgs %.12s (pinned by hand, or too old); update nixpkgs to search its packages", channel, locked.Rev)
	}
	u := cmp.Or(js.Releases, NixOSReleases) + "/" + rel + "packages.json.br"
	fmt.Fprintf(job, "Reading %s.\n", u)
	body, err := js.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "brotli", "-dc")
	cmd.Stdin = io.LimitReader(body, maxPackageList)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("cannot run brotli (%v); is it installed?", err)
	}
	idx, err := parsePackages(io.LimitReader(out, maxPackageJSON))
	if err != nil {
		cancel() // stops brotli, which may still be writing
	}
	if werr := cmd.Wait(); err == nil && werr != nil {
		err = fmt.Errorf("brotli: %v %s", werr, strings.TrimSpace(stderr.String()))
	}
	if err != nil {
		return nil, fmt.Errorf("reading the package list of %s: %w", rel, err)
	}
	return idx, nil
}

// releaseDir is where the releases of a channel are: nixos-26.05 in
// nixos/26.05/, nixos-unstable-small in nixos/unstable-small/,
// nixpkgs-unstable in nixpkgs/. "" for a branch that is no channel.
func releaseDir(channel string) string {
	switch {
	case channel == "nixpkgs-unstable":
		return "nixpkgs/"
	case strings.HasPrefix(channel, "nixos-"):
		return "nixos/" + strings.TrimPrefix(channel, "nixos-") + "/"
	case strings.HasPrefix(channel, "nixpkgs-"):
		return "nixpkgs/" + strings.TrimPrefix(channel, "nixpkgs-") + "/"
	}
	return ""
}

// releaseOf finds the release in dir of nixpkgs rev, named <name>.<short
// rev>/, in the bucket's listing; "" when there is none.
func (js *Jobs) releaseOf(ctx context.Context, dir, rev string) (string, error) {
	marker := ""
	for range maxReleasePages {
		q := url.Values{"delimiter": {"/"}, "prefix": {dir}, "marker": {marker}}
		body, err := js.get(ctx, cmp.Or(js.Releases, NixOSReleases)+"/?"+q.Encode())
		if err != nil {
			return "", err
		}
		var page struct {
			Prefixes   []string `xml:"CommonPrefixes>Prefix"`
			Truncated  bool     `xml:"IsTruncated"`
			NextMarker string   `xml:"NextMarker"`
		}
		err = xml.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&page)
		body.Close()
		if err != nil {
			return "", fmt.Errorf("unexpected listing: %v", err)
		}
		for _, p := range page.Prefixes {
			name := strings.TrimSuffix(p, "/")
			if i := strings.LastIndexByte(name, '.'); i >= 0 && len(name)-i > 7 && strings.HasPrefix(rev, name[i+1:]) {
				return p, nil
			}
		}
		if !page.Truncated || page.NextMarker == "" {
			break
		}
		marker = page.NextMarker
	}
	return "", nil
}

// get fetches u, failing on any status but 200.
func (js *Jobs) get(ctx context.Context, u string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", u, resp.Status)
	}
	return resp.Body, nil
}

// parsePackages reads a release's packages.json, {"packages": {attr: {pname,
// version, meta: {description}}}}, one package at a time: it is hundreds of
// megabytes, of which the index keeps a few dozen.
func parsePackages(r io.Reader) ([]PackageResult, error) {
	dec := json.NewDecoder(r)
	delim := func(want json.Delim) error {
		if t, err := dec.Token(); err != nil {
			return err
		} else if t != want {
			return fmt.Errorf("unexpected %v, want %v", t, want)
		}
		return nil
	}
	if err := delim('{'); err != nil {
		return nil, err
	}
	var idx []PackageResult
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if k != "packages" {
			if err := dec.Decode(&json.RawMessage{}); err != nil {
				return nil, err
			}
			continue
		}
		if err := delim('{'); err != nil {
			return nil, err
		}
		for dec.More() {
			attr, err := dec.Token()
			if err != nil {
				return nil, err
			}
			var p struct {
				Pname, Version string
				Meta           struct{ Description string }
			}
			if err := dec.Decode(&p); err != nil {
				return nil, fmt.Errorf("package %v: %w", attr, err)
			}
			idx = append(idx, PackageResult{Attr: fmt.Sprint(attr), Pname: p.Pname, Version: p.Version, Description: p.Meta.Description})
		}
		if err := delim('}'); err != nil {
			return nil, err
		}
	}
	if len(idx) == 0 {
		return nil, errors.New("it lists no packages")
	}
	return idx, nil
}
