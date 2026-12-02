package core

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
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
	// URL is the address the machines report to: the one most of the fleet
	// has, else the one asked for; "" when neither is known.
	URL string `json:"url"`
	// Addressed got URL as fleet.deployReport.url in their managed.json.
	Addressed []string `json:"addressed"`
	// ByHand run comin but cannot be set up without editing a file of the
	// user's: the module's import (a custom.nix of their own, or no managed.nix
	// that loads one) or the address (no managed.json at hosts/<name>/).
	ByHand []string `json:"byHand"`
	// NotEvaluated did not evaluate, so nothing is known of them.
	NotEvaluated []string `json:"notEvaluated"`
}

// UpdateReportModule sets up deployment reports on every machine comin
// deploys: it writes this release's report module into modules/, has each
// machine that does not load it load it from a new custom.nix next to its
// managed.json (managed.nix 2 loads that file), and gives each machine that
// loads it without an address the fleet's, else address, in its managed.json.
// It never rewrites a file of the user's: such machines are in ByHand. Nothing
// is committed: commit and push it, and comin deploys it.
func (s *Service) UpdateReportModule(ctx context.Context, address string) (ReportModuleUpdate, error) {
	out := ReportModuleUpdate{Files: []string{}, Machines: []string{}, Addressed: []string{}, ByHand: []string{}, NotEvaluated: []string{}}
	if address != "" {
		u, err := url.Parse(address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || strings.ContainsAny(address, "\"\\$` \t\n") {
			return out, errorf(ErrInvalid, "the address machines report to must look like http://nixos-manager.home.lan:8080, not %q", address)
		}
		out.URL = strings.TrimRight(address, "/")
	}
	m, err := s.Jobs.workingModel(ctx) // before writing: the files change it
	if err != nil {
		return out, err
	}
	used := map[string]int{}
	for _, h := range m.Hosts {
		if h.Checks.ReportModule > reportModuleVersion {
			return out, errorf(ErrConflict, "%s loads a newer report module than this nixos-manager's: update nixos-manager instead", h.Name)
		}
		if u := h.Checks.ReportURL; u != "" {
			if used[u]++; used[u] > used[out.URL] || out.URL == "" {
				out.URL = u // the address most of the fleet reports to wins
			}
		}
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
		if h.Error != "" {
			out.NotEvaluated = append(out.NotEvaluated, h.Name)
			continue
		}
		if !h.Checks.Comin || (h.Checks.ReportModule > 0 && h.Checks.ReportURL != "") {
			continue
		}
		own := h.ManagedFile != nil && *h.ManagedFile == "hosts/"+h.Name+"/managed.json"
		if h.Checks.ReportModule == 0 {
			loaded, err := s.loadReportModule(h)
			if err != nil {
				return out, err
			}
			if !loaded {
				out.ByHand = append(out.ByHand, h.Name)
				continue // its address would name an option it does not have
			}
			out.Machines = append(out.Machines, h.Name)
		}
		switch {
		case out.URL == "" || h.Checks.ReportURL != "":
		case !own:
			out.ByHand = append(out.ByHand, h.Name)
		default:
			if _, err := s.SetOption(h.Name, []string{"fleet", "deployReport", "url"}, out.URL, nil); err != nil {
				return out, err
			}
			out.Addressed = append(out.Addressed, h.Name)
		}
	}
	return out, nil
}

// loadReportModule writes a custom.nix next to h's managed.json that loads the
// report module; false when h has one of its own, or no managed.nix that loads it.
func (s *Service) loadReportModule(h Host) (bool, error) {
	if h.ManagedFile == nil || h.ManagedVersion < 2 {
		return false, nil
	}
	dir := path.Dir(*h.ManagedFile)
	custom := path.Join(dir, "custom.nix")
	if s.inRepo(custom) {
		return false, nil
	}
	up := "./"
	if dir != "." {
		up = strings.Repeat("../", strings.Count(dir, "/")+1)
	}
	nix := "# Loads the deployment report module, which this machine's configuration does\n" +
		"# not import. nixos-manager wrote it; modules/managed.nix loads this file.\n" +
		"{\n  imports = [ " + up + "modules/report-deployments.nix ];\n}\n"
	_, err := s.Write(custom, nix, "")
	return err == nil, err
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
