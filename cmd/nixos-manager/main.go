// Command nixos-manager serves the web editor and MCP server for a Nix flake repository.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // TZ works in an image without zoneinfo: the update schedule is in local time

	"github.com/TheOlympusCloud/nixos-manager/internal/auth"
	"github.com/TheOlympusCloud/nixos-manager/internal/core"
	"github.com/TheOlympusCloud/nixos-manager/internal/mcpserver"
	"github.com/TheOlympusCloud/nixos-manager/internal/server"
	"github.com/TheOlympusCloud/nixos-manager/templates"
	"github.com/TheOlympusCloud/nixos-manager/web"
)

var version = "dev"

const usage = `nixos-manager: web editor and MCP server for a Nix flake repository.

Usage:
  nixos-manager                 run the server (configured by environment variables)
  nixos-manager hash-password   read a password on stdin and print its hash for NIXMGR_PASSWORD_HASH
  nixos-manager version

Environment:
  NIXMGR_AUTHOR_NAME, NIXMGR_AUTHOR_EMAIL   commit identity (required)
  NIXMGR_PASSWORD_HASH or _FILE             bcrypt hash of the login password (required)
  NIXMGR_DATA      state folder (default /var/lib/nixos-manager)
  NIXMGR_REPO      working copy (default $NIXMGR_DATA/repo)
  NIXMGR_REMOTE    git remote to clone from and push to (optional; also settable in Settings)
  NIXMGR_LISTEN    address to listen on (default 127.0.0.1:8080)
  NIXMGR_NIX, NIXMGR_NIXFMT, NIXMGR_NIXD   tool commands (default nix, nixfmt, nixd)
  NIXMGR_EVAL_JOBS Nix evaluations at once, in every job together (default 1; about 1 GB each)
  NIXMGR_MIN_FREE_GIB  no Nix job runs while the store's or $NIXMGR_DATA's file system has less
                   free (default 2)
  NIXMGR_NIX_CACHE_GIB  $HOME/.cache/nix is trimmed to this at start-up and daily (default 2;
                   0 never trims)
  NIXMGR_CHECK_BUILD   1: checks build the changed machines here (default 0: they evaluate and
                   dry-build them, and each builds itself when comin deploys)
  NIXMGR_MCP_WAIT  seconds an MCP tool waits for its job before answering with the job's
                   state, for get_job (default 45: under a reverse proxy's 60 s idle timeout)
  NIXMGR_SELF_UPDATE   state folder of the host service that updates nixos-manager when asked
                   (set by services.nixos-manager.selfUpdate; without it, no Update button)
  NIXMGR_TRUSTED_PROXIES   reverse proxies besides loopback (addresses or CIDR ranges) whose
                   X-Forwarded-For names the client for the login limits
  TZ               time zone of the update schedule (default the system's, else UTC)
`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "hash-password":
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			h, err := auth.HashPassword(strings.TrimRight(line, "\r\n"))
			if err != nil {
				fail(err)
			}
			fmt.Println(h)
			return
		case "version":
			fmt.Println(version)
			return
		default:
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
	}
	if err := run(); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nixos-manager:", err)
	os.Exit(1)
}

// gibEnv reads a size in GiB, such as 2 or 0.5, from key, in bytes.
func gibEnv(key string, def uint64) (uint64, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n < 0 || n > 1<<20 {
		return 0, fmt.Errorf("%s: want a size in GiB, such as 2 or 0.5, not %q", key, v)
	}
	return uint64(n * (1 << 30)), nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func run() error {
	name, email := os.Getenv("NIXMGR_AUTHOR_NAME"), os.Getenv("NIXMGR_AUTHOR_EMAIL")
	if name == "" || email == "" {
		return errors.New("set NIXMGR_AUTHOR_NAME and NIXMGR_AUTHOR_EMAIL: every commit is made as this person")
	}
	hash := os.Getenv("NIXMGR_PASSWORD_HASH")
	if f := os.Getenv("NIXMGR_PASSWORD_HASH_FILE"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		hash = strings.TrimSpace(string(b))
	}
	proxies, err := server.ParseTrustedProxies(os.Getenv("NIXMGR_TRUSTED_PROXIES"))
	if err != nil {
		return fmt.Errorf("NIXMGR_TRUSTED_PROXIES: %w", err)
	}
	evalJobs := 0 // the default
	if v := os.Getenv("NIXMGR_EVAL_JOBS"); v != "" {
		if evalJobs, err = strconv.Atoi(v); err != nil || evalJobs < 1 {
			return fmt.Errorf("NIXMGR_EVAL_JOBS: want how many machines to evaluate at once, 1 or more, not %q", v)
		}
	}
	mcpWait, err := strconv.Atoi(env("NIXMGR_MCP_WAIT", "45"))
	if err != nil || mcpWait < 1 {
		return fmt.Errorf("NIXMGR_MCP_WAIT: want the seconds an MCP tool waits for its job, 1 or more, not %q", os.Getenv("NIXMGR_MCP_WAIT"))
	}
	minFree, err := gibEnv("NIXMGR_MIN_FREE_GIB", core.DefaultMinFree)
	if err != nil {
		return err
	}
	cacheMax, err := gibEnv("NIXMGR_NIX_CACHE_GIB", core.DefaultNixCacheMax)
	if err != nil {
		return err
	}
	checkBuild, err := strconv.ParseBool(env("NIXMGR_CHECK_BUILD", "0"))
	if err != nil {
		return fmt.Errorf("NIXMGR_CHECK_BUILD: want 1 (checks build the changed machines) or 0 (they only evaluate them), not %q", os.Getenv("NIXMGR_CHECK_BUILD"))
	}
	data := env("NIXMGR_DATA", "/var/lib/nixos-manager")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	// Left over by a stop in the middle of a job: no job runs yet.
	if n := core.CleanTemp(os.TempDir(), time.Now()); n > 0 {
		slog.Info("removed left-over temporary folders", "count", n, "dir", os.TempDir())
	}
	a, err := auth.New(hash, filepath.Join(data, "tokens.json"))
	if err != nil {
		return err
	}
	if err := a.PersistSessions(filepath.Join(data, "sessions.json")); err != nil {
		return err
	}
	repo, err := core.OpenRepoSSH(env("NIXMGR_REPO", filepath.Join(data, "repo")), os.Getenv("NIXMGR_REMOTE"), name, email, filepath.Join(data, "ssh"))
	if err != nil {
		return fmt.Errorf("opening the repository: %w", err)
	}
	if seeded, err := repo.Seed(templates.Fleet); err != nil {
		return err
	} else if seeded {
		slog.Info("empty repository: wrote the starter flake (not committed yet)", "dir", repo.Dir)
	}
	svc := core.NewService(repo)
	svc.Jobs.Nix, svc.Jobs.Nixfmt = env("NIXMGR_NIX", "nix"), env("NIXMGR_NIXFMT", "nixfmt")
	if evalJobs > 0 {
		svc.Jobs.EvalJobs = evalJobs
	}
	svc.Jobs.DiskPaths = append(svc.Jobs.DiskPaths, data)
	svc.Jobs.MinFree = minFree
	if err := svc.Jobs.PersistChecks(filepath.Join(data, "checks.json")); err != nil {
		return err
	}
	if err := svc.Jobs.PersistMode(filepath.Join(data, "mode.json")); err != nil { // light mode, set in Settings
		return err
	}
	// The fleet's evaluations, so a restart does not evaluate every machine again.
	if err := svc.Jobs.PersistEvaluations(filepath.Join(data, "evaluations")); err != nil {
		return err
	}
	svc.Jobs.GCRoots = filepath.Join(data, "gcroots") // each machine's last system a check built
	svc.Jobs.EvalOnly = !checkBuild
	if !checkBuild { // nothing is built here: let the garbage collector have what earlier checks built
		if err := os.RemoveAll(svc.Jobs.GCRoots); err != nil {
			slog.Warn("cannot drop the GC roots of the systems checks built", "dir", svc.Jobs.GCRoots, "err", err)
		}
	}
	if svc.ISOs, err = core.OpenISOs(filepath.Join(data, "isos"), svc.Jobs); err != nil {
		return err
	}
	if svc.Deploys, err = core.OpenDeployments(data, repo); err != nil {
		return err
	}
	svc.Deploys.Systems = svc.Jobs             // what each machine should run, to compare with what it says it runs
	svc.Secrets = core.OpenSecrets(data, repo) // sops, age-keygen and ssh-to-age from PATH
	svc.Secrets.ModulesOn = svc.Jobs.ModulesOn // who gets each fleet module's secrets
	notifier, err := core.OpenNotifier(data, svc)
	if err != nil {
		return err
	}

	forgejo := &core.Forgejo{Repo: repo, DataDir: data, EnvRemote: os.Getenv("NIXMGR_REMOTE"), Jobs: svc.Jobs}
	if err := forgejo.Resume(); err != nil { // checks the pushed commits that waited when it stopped
		return err
	}
	if svc.Updates, err = core.OpenUpdates(data, svc); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := &server.Server{
		Svc: svc, Auth: a, UI: web.UI, Stopping: ctx.Done(),
		MCP:  mcpserver.Handler(svc, version, time.Duration(mcpWait)*time.Second),
		Nixd: strings.Fields(env("NIXMGR_NIXD", "nixd")),

		Forgejo: forgejo,
		Notify:  notifier,
		SelfUpdate: &core.SelfUpdate{Version: version, API: core.CompareAPI, Request: filepath.Join(data, "update-request"),
			Dir: os.Getenv("NIXMGR_SELF_UPDATE"), Jobs: svc.Jobs},
		TrustedProxies: proxies,
	}
	// No write timeout: job streams, the editor socket and MCP calls are long-lived.
	hs := &http.Server{Addr: env("NIXMGR_LISTEN", "127.0.0.1:8080"), Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", hs.Addr)
	if err != nil {
		return err
	}
	go notifier.Run(ctx)
	if cache, err := os.UserCacheDir(); err == nil && cacheMax > 0 { // Nix's: $XDG_CACHE_HOME/nix, else $HOME/.cache/nix
		go svc.Jobs.Housekeep(ctx, os.TempDir(), filepath.Join(cache, "nix"), int64(cacheMax))
	}
	go svc.Updates.Run(ctx) // after forgejo.Resume: an update's check is reported to Forgejo too
	slog.Info("nixos-manager listening", "addr", hs.Addr, "repo", repo.Dir, "version", version)
	return serve(ctx, hs, ln)
}

// serve answers on ln until ctx ends, then lets the requests under way (a
// commit, a push) finish, for up to 10 seconds, before it returns.
func serve(ctx context.Context, hs *http.Server, ln net.Listener) error {
	drained := make(chan error, 1)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		drained <- hs.Shutdown(sctx)
	}()
	if err := hs.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-drained
}
