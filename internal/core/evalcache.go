package core

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Evaluations kept on disk, so a restart does not evaluate the whole fleet
// again: the fleet models by tree, and the system each machine builds at a
// commit. A tree and a commit never change, and Nix evaluates them purely, so
// a result stays true. One that failed (no network, say) is not kept.

// modelVersion names what a kept model was evaluated with: the Nix
// expressions this server runs. A server whose expressions differ evaluates
// again rather than read a model they would not give.
var modelVersion = func() string {
	h := sha256.New()
	io.WriteString(h, "model 1\n") // bump when the Go side changes what a model holds
	fs.WalkDir(nixFiles, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := fs.ReadFile(nixFiles, p) // embedded: never fails
			io.WriteString(h, p+"\n")
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))[:12]
}()

// savedModel is a model as kept on disk, with the detail of each machine,
// which the model's JSON leaves out.
type savedModel struct {
	Model   *Model                 `json:"model"`
	Details map[string]*HostDetail `json:"details"`
}

// PersistEvaluations keeps evaluations in dir from now on, and loads the
// systems kept there. An unreadable file only means evaluating again.
func (js *Jobs) PersistEvaluations(dir string) error {
	if err := os.MkdirAll(filepath.Join(dir, "models"), 0o700); err != nil {
		return err
	}
	var kept map[string]SystemEval
	b, err := os.ReadFile(filepath.Join(dir, "systems.json"))
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &kept); err != nil {
			slog.Warn("cannot read the kept systems; they are evaluated again", "dir", dir, "err", err)
			kept = nil
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	js.mu.Lock()
	defer js.mu.Unlock()
	js.evalDir = dir
	keys := make([]string, 0, len(kept))
	for k, e := range kept {
		if _, ok := js.systems[k]; !ok && e.Error == "" {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int { return kept[a].At.Compare(kept[b].At) }) // oldest first, forgotten first
	for _, k := range keys {
		js.systems[k] = kept[k]
		js.systemOrder = append(js.systemOrder, k)
	}
	return nil
}

func (js *Jobs) modelFile(tree string) string {
	return filepath.Join(js.evalDir, "models", tree+"-"+modelVersion+".json.gz")
}

// loadModel reads the kept model of tree, nil when there is none; js.mu held.
func (js *Jobs) loadModel(tree string) *Model {
	if js.evalDir == "" {
		return nil
	}
	f, err := os.Open(js.modelFile(tree))
	if err != nil {
		return nil
	}
	defer f.Close()
	var s savedModel
	zr, err := gzip.NewReader(f)
	if err == nil {
		err = json.NewDecoder(zr).Decode(&s)
	}
	if err != nil || s.Model == nil || s.Model.Tree != tree {
		slog.Warn("cannot read a kept evaluation; the fleet is evaluated again", "tree", tree, "err", err)
		return nil
	}
	for i, h := range s.Model.Hosts {
		s.Model.Hosts[i].Detail = s.Details[h.Name]
	}
	return s.Model
}

// saveModel keeps m, unless something in it failed, and forgets the oldest
// kept models beyond keepModels. Failing only means evaluating it again after
// a restart, so it is logged.
func (js *Jobs) saveModel(m *Model) {
	js.mu.Lock()
	dir := js.evalDir
	js.mu.Unlock()
	if dir == "" || m.Tree == "" || modelFailed(m) {
		return
	}
	s := savedModel{Model: m, Details: map[string]*HostDetail{}}
	for _, h := range m.Hosts {
		s.Details[h.Name] = h.Detail
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	err := json.NewEncoder(zw).Encode(s)
	if err == nil {
		err = zw.Close()
	}
	if err == nil {
		err = writeAtomic(js.modelFile(m.Tree), buf.Bytes())
	}
	if err != nil {
		slog.Warn("cannot keep the fleet's evaluation; a restart evaluates it again", "err", err)
		return
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "models"))
	type file struct {
		name string
		mod  int64
	}
	var files []file
	for _, e := range entries {
		if i, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".json.gz") {
			files = append(files, file{e.Name(), i.ModTime().UnixNano()})
		}
	}
	slices.SortFunc(files, func(a, b file) int { return cmp.Compare(b.mod, a.mod) }) // newest first
	for _, f := range files[min(len(files), keepModels):] {
		os.Remove(filepath.Join(dir, "models", f.name))
	}
}

// forgetModel drops the kept model of tree, which is to be evaluated again; js.mu held.
func (js *Jobs) forgetModel(tree string) {
	if js.evalDir != "" {
		os.Remove(js.modelFile(tree))
	}
}

// saveSystems keeps the systems evaluated without error. Failing only means
// evaluating them again after a restart, so it is logged.
func (js *Jobs) saveSystems() {
	js.mu.Lock()
	dir := js.evalDir
	kept := map[string]SystemEval{}
	for k, e := range js.systems {
		if e.Error == "" {
			kept[k] = e
		}
	}
	js.mu.Unlock()
	if dir == "" {
		return
	}
	b, _ := json.Marshal(kept) // strings and times always marshal
	if err := writeAtomic(filepath.Join(dir, "systems.json"), b); err != nil {
		slog.Warn("cannot keep the machines' evaluated systems; a restart evaluates them again", "err", err)
	}
}
