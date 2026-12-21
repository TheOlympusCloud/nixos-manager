package core

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What keeps this server small on a small VPS: one Nix evaluation at a time,
// no Nix work while its disk is nearly full, its own temporary folders and
// Nix's cache trimmed, and what it uses, for status and Health.

const (
	gib = 1 << 30
	// DefaultMinFree is the free space under which no Nix job is queued.
	DefaultMinFree = 2 * gib
	// DefaultNixCacheMax is how large $HOME/.cache/nix may grow.
	DefaultNixCacheMax = 2 * gib
	tempMaxAge         = 24 * time.Hour // a temporary folder older than any job can be is left over
)

// ErrDiskLow refuses Nix work while the server's disk is nearly full.
var ErrDiskLow = errors.New("server disk low")

// DiskUse is the space left on the file system holding Path.
type DiskUse struct {
	Path  string `json:"path"`
	Free  uint64 `json:"free"` // bytes this service may still use
	Total uint64 `json:"total"`
	Error string `json:"error,omitempty"`
}

// ServerUse is what this server uses of its host.
type ServerUse struct {
	Disks   []DiskUse `json:"disks"`
	MinFree uint64    `json:"minFree"` // under it no Nix job is queued
	// Memory is this process's resident memory; ServiceMemory its cgroup's
	// (the Nix processes it runs and their file cache included), 0 when unknown.
	Memory        uint64 `json:"memory"`
	ServiceMemory uint64 `json:"serviceMemory,omitempty"`
}

// Disks says how much space is left where Nix and this server write.
func (js *Jobs) Disks() []DiskUse {
	free := js.statfs
	if free == nil {
		free = diskFree
	}
	out := []DiskUse{}
	for _, p := range js.DiskPaths {
		d := DiskUse{Path: p}
		var err error
		if d.Free, d.Total, err = free(p); err != nil {
			d.Error = err.Error()
		}
		out = append(out, d)
	}
	return out
}

// Use is what this server uses of its host now.
func (js *Jobs) Use() ServerUse {
	return ServerUse{Disks: js.Disks(), MinFree: js.MinFree, Memory: processRSS(), ServiceMemory: cgroupMemory()}
}

// lowDisks are the file systems Nix and this server write to that have less
// than MinFree left.
func (js *Jobs) lowDisks() []DiskUse {
	return slices.DeleteFunc(js.Disks(), func(d DiskUse) bool { return d.Error != "" || d.Free >= js.MinFree })
}

// roomForNix refuses Nix work while a file system it writes to has less than
// MinFree left: an evaluation writes sources to the store, a check or an ISO
// builds there, and git needs what is left to commit and push.
func (js *Jobs) roomForNix() error {
	if low := js.lowDisks(); len(low) > 0 {
		return errorf(ErrDiskLow, "server disk low: %s GiB free on %s; no Nix job runs under %s GiB (collect garbage: nix-collect-garbage)",
			gibs(low[0].Free), low[0].Path, gibs(js.MinFree))
	}
	return nil
}

func gibs(b uint64) string { return strconv.FormatFloat(float64(b)/gib, 'f', 1, 64) }

// DiskInsights warns, for Health, while this server's disk is nearly full.
func (js *Jobs) DiskInsights() []Insight {
	var low []string
	for _, d := range js.lowDisks() {
		low = append(low, fmt.Sprintf("%s GiB free on %s", gibs(d.Free), d.Path))
	}
	if len(low) == 0 {
		return nil
	}
	return []Insight{{ID: "server-disk-low", Severity: "warning", Hosts: []string{},
		Title: "This server's disk is almost full",
		Detail: fmt.Sprintf("%s, under the %s GiB it keeps free. Evaluations, checks, package indexes and installer ISOs are refused until there is more; "+
			"editing, committing and pushing still work. On the server: nix-collect-garbage, and delete installer ISOs you no longer need.", strings.Join(low, "; "), gibs(js.MinFree))}}
}

// slot waits until fewer than EvalJobs Nix processes that evaluate run, in
// every lane together: each can take a gigabyte of memory.
func (js *Jobs) slot(ctx context.Context) (release func(), err error) {
	slots := js.nixSlots()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (js *Jobs) nixSlots() chan struct{} {
	js.slotsOnce.Do(func() { js.slots = make(chan struct{}, max(1, js.EvalJobs)) })
	return js.slots
}

// runNix runs cmd, a nix command that evaluates (from nixCmd), in its turn.
func (js *Jobs) runNix(ctx context.Context, cmd *exec.Cmd) error {
	release, err := js.slot(ctx)
	if err != nil {
		return err
	}
	defer release()
	return cmd.Run()
}

// CleanTemp removes this server's temporary folders and files (nixmgr-*) in
// dir last changed before cutoff, and says how many. At start-up, before any
// job runs, all of them are left over.
func CleanTemp(dir string, before time.Time) int {
	entries, _ := os.ReadDir(dir)
	n := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "nixmgr-") {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(before) && os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
			n++
		}
	}
	return n
}

// PruneNixCache keeps Nix's caches in dir ($HOME/.cache/nix: evaluation
// caches, the fetcher and tarball caches, clones of git inputs) under limit
// bytes, deleting the least recently changed first. Nix's garbage collector
// never looks there; Nix downloads or evaluates again what it misses.
func PruneNixCache(dir string, limit int64) (freed int64, err error) {
	type cache struct {
		paths []string
		size  int64
		used  time.Time
	}
	caches := map[string]*cache{}
	add := func(key, p string) {
		c := caches[key]
		if c == nil {
			c = &cache{}
			caches[key] = c
		}
		c.paths = append(c.paths, p)
		filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil // gone meanwhile: nothing to count
			}
			if fi, err := d.Info(); err == nil && d.Type().IsRegular() {
				c.size += fi.Size()
				if fi.ModTime().After(c.used) { // when Nix last wrote it: SQLite and git write as they are used
					c.used = fi.ModTime()
				}
			}
			return nil
		})
	}
	top, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	for _, e := range top {
		p := filepath.Join(dir, e.Name())
		// Each evaluation cache and each git clone stands alone; any other entry is one cache.
		if e.IsDir() && (strings.HasPrefix(e.Name(), "eval-cache-") || strings.HasPrefix(e.Name(), "git")) {
			inner, _ := os.ReadDir(p)
			for _, f := range inner {
				add(filepath.Join(e.Name(), sqliteDB(f.Name())), filepath.Join(p, f.Name()))
			}
			continue
		}
		add(sqliteDB(e.Name()), p)
	}
	var total int64
	order := make([]*cache, 0, len(caches))
	for _, c := range caches {
		total += c.size
		order = append(order, c)
	}
	slices.SortFunc(order, func(a, b *cache) int { return a.used.Compare(b.used) })
	for _, c := range order {
		if total <= limit {
			break
		}
		for _, p := range c.paths {
			if e := os.RemoveAll(p); e != nil {
				err = cmp.Or(err, e)
			}
		}
		total -= c.size
		freed += c.size
	}
	return freed, err
}

// sqliteDB names a SQLite database for its journal and WAL files too, which
// go with it.
func sqliteDB(name string) string {
	for _, s := range []string{"-wal", "-shm", "-journal"} {
		if n, ok := strings.CutSuffix(name, s); ok {
			return n
		}
	}
	return name
}

// Housekeep trims Nix's cache in cacheDir to cacheMax bytes now and every day,
// and every day removes this server's temporary folders in tmpDir left over
// from a day ago, until ctx ends. No Nix job evaluates while the cache is
// trimmed.
func (js *Jobs) Housekeep(ctx context.Context, tmpDir, cacheDir string, cacheMax int64) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		js.pruneCache(ctx, cacheDir, cacheMax)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if n := CleanTemp(tmpDir, time.Now().Add(-tempMaxAge)); n > 0 {
			slog.Info("removed left-over temporary folders", "count", n, "dir", tmpDir)
		}
	}
}

func (js *Jobs) pruneCache(ctx context.Context, dir string, max int64) {
	// Every slot, so no Nix process reads the cache meanwhile; taken only all at once, so a
	// long build holding one does not keep the others from evaluations while this waits.
	slots := js.nixSlots()
	all := func() bool {
		for i := range cap(slots) {
			select {
			case slots <- struct{}{}:
			default:
				for range i {
					<-slots
				}
				return false
			}
		}
		return true
	}
	for !all() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
	freed, err := PruneNixCache(dir, max)
	for range cap(slots) {
		<-slots
	}
	if freed > 0 {
		slog.Info("trimmed Nix's cache", "dir", dir, "freedMiB", freed>>20)
	}
	if err != nil {
		slog.Warn("cannot trim Nix's cache", "dir", dir, "err", err)
	}
}

// processRSS is this process's resident memory in bytes, 0 when unknown.
func processRSS() uint64 {
	b, _ := os.ReadFile("/proc/self/status")
	for sc := bufio.NewScanner(bytes.NewReader(b)); sc.Scan(); {
		if v, ok := strings.CutPrefix(sc.Text(), "VmRSS:"); ok {
			kb, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			return kb << 10
		}
	}
	return 0
}

// cgroupMemory is what this process's cgroup (v2) uses in bytes: under
// systemd, the service with every Nix process it runs. 0 when unknown.
func cgroupMemory() uint64 {
	b, _ := os.ReadFile("/proc/self/cgroup")
	for _, line := range strings.Split(string(b), "\n") {
		if p, ok := strings.CutPrefix(line, "0::"); ok {
			v, _ := os.ReadFile(filepath.Join("/sys/fs/cgroup", p, "memory.current"))
			n, _ := strconv.ParseUint(strings.TrimSpace(string(v)), 10, 64)
			return n
		}
	}
	return 0
}
