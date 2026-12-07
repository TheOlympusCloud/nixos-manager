package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Light mode: this server neither checks nor builds what is committed and
// pushed. A commit only has its Nix files parsed (nix-instantiate --parse,
// which evaluates nothing), a push needs no check, and a pushed commit is not
// checked when the webhook announces it. Each machine validates the commit
// itself: comin evaluates and builds it before it switches, keeps the system
// it runs when that fails, and reports the result (Deployments). Checks still
// run when asked for, and PushChecked pushes one commit the way full mode does.

type modeFile struct {
	Light bool `json:"light"`
}

// PersistMode loads light mode from path, and SetLight saves it there. A new
// install, with no file yet, is in light mode, which builds nothing on a small
// server. An unreadable file is reported and means full mode until it is set
// again.
func (js *Jobs) PersistMode(path string) error {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f := modeFile{Light: true}
	if err == nil {
		if err := json.Unmarshal(b, &f); err != nil {
			slog.Warn("cannot read the mode; full mode until it is set again", "file", path, "err", err)
			f = modeFile{}
		}
	}
	js.mu.Lock()
	defer js.mu.Unlock()
	js.modePath = path
	js.light.Store(f.Light)
	return nil
}

// Light says whether light mode is on.
func (js *Jobs) Light() bool { return js.light.Load() }

// SetLight turns light mode on or off, saved where PersistMode said.
func (js *Jobs) SetLight(on bool) error {
	js.mu.Lock()
	defer js.mu.Unlock()
	if js.modePath != "" {
		b, _ := json.Marshal(modeFile{Light: on}) // a bool always marshals
		if err := writeAtomic(js.modePath, b); err != nil {
			return err
		}
	}
	js.light.Store(on)
	return nil
}

// parseStaged parses every Nix file the staged changes add or change: light
// mode's only check before a commit, which catches a typo in milliseconds.
// Needs r.mu.
func (s *Service) parseStaged(ctx context.Context) error {
	out, err := s.Repo.git(ctx, "diff", "--cached", "--name-only", "--diff-filter=ACMR", "-z")
	if err != nil {
		return err
	}
	for _, p := range strings.Split(out, "\x00") {
		if !strings.HasSuffix(p, ".nix") {
			continue
		}
		src, err := s.Repo.git(ctx, "cat-file", "blob", ":"+p)
		if err != nil {
			return err
		}
		if err := s.Jobs.parse(ctx, p, src); err != nil {
			return err
		}
	}
	return nil
}

// parse reads src, the content of the file p, as Nix, and evaluates nothing.
func (js *Jobs) parse(ctx context.Context, p, src string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, js.nixInstantiate(), "--parse", "-")
	cmd.Stdin = strings.NewReader(src)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr // stdout is the parsed expression: not needed
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ee) && ctx.Err() == nil:
		return errorf(ErrSyntax, "%s does not parse:\n%s", p, strings.ReplaceAll(strings.TrimSpace(stderr.String()), "«stdin»", p))
	default:
		return fmt.Errorf("parsing %s with nix-instantiate: %w", p, err)
	}
}

// nixInstantiate is the nix-instantiate next to the nix in use (Nix installs
// both in one folder), else the one on PATH.
func (js *Jobs) nixInstantiate() string {
	if p, err := exec.LookPath(js.Nix); err == nil {
		if q, err := exec.LookPath(filepath.Join(filepath.Dir(p), "nix-instantiate")); err == nil {
			return q
		}
	}
	return "nix-instantiate"
}
