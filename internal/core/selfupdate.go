package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Updating nixos-manager itself: the web UI says when the repository's main
// has commits this server was not built from, and on a host that allows it
// (services.nixos-manager.selfUpdate) a button installs them. This process has
// no right to change its host. It only writes the file Request; a systemd path
// unit sees that and starts nixos-manager-update as root, which reads nothing
// from here (nix/self-update.sh) and tells how it goes in Dir, which this
// process can only read.

const (
	// CompareAPI answers <commit>...main for anyone: the repository is public.
	CompareAPI = "https://api.github.com/repos/TheOlympusCloud/nixos-manager/compare/"

	selfCheckEvery = time.Hour // GitHub answers 60 anonymous requests an hour
	selfCheckRetry = 5 * time.Minute
	selfStartGrace = 30 * time.Second // for systemd to start the update
)

var commitID = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// SelfUpdate knows how far behind this server is and asks its host to update it.
type SelfUpdate struct {
	Version string // the commit this server was built from
	API     string // CompareAPI
	Request string // writing it starts the update
	Dir     string // where the host's update service keeps its state and log; "" on a host without one
	Jobs    *Jobs  // whose free disk space an update needs too

	mu        sync.Mutex
	checked   time.Time
	behind    int
	url       string
	err       string
	requested time.Time
}

// SelfUpdateStatus is what the banner and Settings show.
type SelfUpdateStatus struct {
	Version  string         `json:"version"`
	Behind   int            `json:"behind"`          // commits of main this server does not have
	URL      string         `json:"url,omitempty"`   // what they change
	Error    string         `json:"error,omitempty"` // why Behind is not known
	Installs bool           `json:"installs"`        // the host installs updates when asked
	Run      *SelfUpdateRun `json:"run,omitempty"`
}

// SelfUpdateRun is the update under way, or the last one since the host started.
type SelfUpdateRun struct {
	// State is requested, fetching, building (and switching to it), checking
	// (that the new version answers), reverting (it did not work), done or failed.
	State string `json:"state"`
	Log   string `json:"log"` // its last lines
}

// Status asks GitHub again when the last answer is old, or with refresh.
func (u *SelfUpdate) Status(ctx context.Context, refresh bool) SelfUpdateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	every := selfCheckEvery
	if u.err != "" {
		every = selfCheckRetry
	}
	if refresh || time.Since(u.checked) > every {
		// The answer is kept for everyone, so it does not end with the request that asked.
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		u.err, u.checked = "", time.Now()
		if err := u.compare(cctx); err != nil {
			u.behind, u.url, u.err = 0, "", err.Error()
		}
	}
	return SelfUpdateStatus{Version: u.Version, Behind: u.behind, URL: u.url, Error: u.err,
		Installs: u.Dir != "", Run: u.run()}
}

// compare asks how many commits main has that this server does not; u.mu held.
func (u *SelfUpdate) compare(ctx context.Context) error {
	if !commitID.MatchString(u.Version) {
		return fmt.Errorf("this server was built without its commit (version %s), so it cannot tell whether there is a newer one", u.Version)
	}
	// The second page of one commit: without it, GitHub sends every commit and changed file along.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.API+u.Version+"...main?per_page=1&page=2", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return fmt.Errorf("GitHub does not know commit %s, which this server was built from", u.Version)
	default:
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var out struct {
		AheadBy int    `json:"ahead_by"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return fmt.Errorf("reading GitHub's answer: %w", err)
	}
	u.behind, u.url = out.AheadBy, out.HTMLURL
	return nil
}

// run reads what the host's update service last said; u.mu held.
func (u *SelfUpdate) run() *SelfUpdateRun {
	if u.Dir == "" {
		return nil
	}
	fi, err := os.Stat(filepath.Join(u.Dir, "state"))
	if err != nil || fi.ModTime().Before(u.requested) { // nothing yet about the update asked for last
		switch {
		case u.requested.IsZero():
			return nil
		case time.Since(u.requested) < selfStartGrace:
			return &SelfUpdateRun{State: "requested"}
		}
		return &SelfUpdateRun{State: "failed", Log: "The host did not start the update. On the server, see: systemctl status nixos-manager-update.path nixos-manager-update.service"}
	}
	state, err := os.ReadFile(filepath.Join(u.Dir, "state"))
	if err != nil {
		return nil
	}
	log, _ := os.ReadFile(filepath.Join(u.Dir, "log")) // without it, the state still counts
	return &SelfUpdateRun{State: strings.TrimSpace(string(state)), Log: tail(string(log), 60)}
}

// Start asks the host to install the newest version. This server restarts at
// the end of it.
func (u *SelfUpdate) Start(ctx context.Context) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.Dir == "" {
		return errorf(ErrInvalid, "this host does not install updates from here: set services.nixos-manager.selfUpdate.enable = true")
	}
	if run := u.run(); run != nil && run.State != "done" && run.State != "failed" {
		return errorf(ErrConflict, "an update is under way already")
	}
	if err := u.Jobs.roomForNix(); err != nil { // it builds the new version here
		return err
	}
	before := u.requested
	u.requested = time.Now()
	if err := os.WriteFile(u.Request, []byte(u.requested.Format(time.RFC3339)+"\n"), 0o600); err != nil {
		u.requested = before
		return err
	}
	who, _ := callerOf(ctx)
	slog.Info("asked the host to update nixos-manager", "version", u.Version, "via", who.Via)
	return nil
}
