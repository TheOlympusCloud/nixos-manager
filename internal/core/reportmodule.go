package core

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"

	"github.com/TheOlympusCloud/nixos-manager/templates"
)

// reportModuleVersion is fleet.deployReport.version of this release's
// modules/report-deployments.nix; a machine loading a lower one (1: a copy
// from before versions) sends less than this console reads.
const reportModuleVersion = 2

var reportModuleFiles = []string{"modules/report-deployment.sh", "modules/report-deployments.nix"}

// ReportModuleUpdate is what UpdateReportModule changed in the working copy.
type ReportModuleUpdate struct {
	Files []string `json:"files"` // module files written
	// Machines got a custom.nix next to their managed.json that loads the module.
	Machines []string `json:"machines"`
	// ByHand run comin but do not load the module, and have a custom.nix of
	// their own or no managed.nix that loads one: their configuration needs
	// ./report-deployments.nix in its imports.
	ByHand []string `json:"byHand"`
}

// UpdateReportModule writes this release's deployment report module into
// modules/ and has every machine that runs comin without loading it load it,
// from a new custom.nix next to its managed.json (managed.nix 2 loads that
// file). It never rewrites a file of the user's: such machines are returned
// in ByHand. Nothing is committed: commit and push it, and comin deploys it.
func (s *Service) UpdateReportModule(ctx context.Context) (ReportModuleUpdate, error) {
	out := ReportModuleUpdate{Files: []string{}, Machines: []string{}, ByHand: []string{}}
	m, err := s.Jobs.workingModel(ctx) // before writing: the files change it
	if err != nil {
		return out, err
	}
	for _, p := range reportModuleFiles {
		b, err := fs.ReadFile(templates.Fleet, p)
		if err != nil {
			return out, err
		}
		cur, hash, err := s.Read(p)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return out, err
		}
		if cur != string(b) {
			if _, err := s.Write(p, string(b), hash); err != nil {
				return out, err
			}
			out.Files = append(out.Files, p)
		}
	}
	for _, h := range m.Hosts {
		if h.Error != "" || !h.Checks.Comin || h.Checks.ReportModule > 0 {
			continue
		}
		if h.ManagedFile == nil || h.ManagedVersion < 2 {
			out.ByHand = append(out.ByHand, h.Name)
			continue
		}
		dir := path.Dir(*h.ManagedFile)
		custom := path.Join(dir, "custom.nix")
		if s.inRepo(custom) {
			out.ByHand = append(out.ByHand, h.Name)
			continue
		}
		up := "./"
		if dir != "." {
			up = strings.Repeat("../", strings.Count(dir, "/")+1)
		}
		nix := "# Loads the deployment report module, which this machine's configuration does\n" +
			"# not import. nixos-manager wrote it; modules/managed.nix loads this file.\n" +
			"{\n  imports = [ " + up + "modules/report-deployments.nix ];\n}\n"
		if _, err := s.Write(custom, nix, ""); err != nil {
			return out, err
		}
		out.Machines = append(out.Machines, h.Name)
	}
	return out, nil
}

// workingModel waits for the working copy's evaluation.
func (js *Jobs) workingModel(ctx context.Context) (*Model, error) {
	for range 3 { // the working copy can move on while it is evaluated
		m, j, err := js.Model(ctx, "working")
		if err != nil || m != nil {
			return m, err
		}
		select {
		case <-j.Done():
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return nil, errorf(ErrConflict, "the working copy kept changing while it was evaluated: try again")
}
