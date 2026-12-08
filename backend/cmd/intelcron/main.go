// Command intelcron is the single IntelCron binary (ADR-0006). Sub-commands:
//
//	intelcron serve     run the roles in INTELCRON_ROLES (all | api | scheduler | worker)
//	intelcron migrate   apply PostgreSQL, River and ClickHouse migrations
//	intelcron health    exit 0 when the local server answers /healthz (container health checks)
//	intelcron create-admin --email …   create an Admin and print a one-time password setup link
//	intelcron version   print the version
//
// The files: main.go has the sub-commands; api.go wires the HTTP API (one port per bounded context), jobs.go the River
// workers of the scheduler and worker roles, and connectors.go the platforms (ADR-0015). Wiring is the only place
// where bounded contexts meet: small adapter types here turn one context's app layer into the interface another
// context declares (ADR-0007).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	identitypg "github.com/intelcron/intelcron/internal/identity/adapters/postgres"
	identitycmd "github.com/intelcron/intelcron/internal/identity/app/command"
	identitydomain "github.com/intelcron/intelcron/internal/identity/domain"
	"github.com/intelcron/intelcron/internal/platform/config"
	"github.com/intelcron/intelcron/internal/platform/database"
	"github.com/intelcron/intelcron/internal/platform/httpserver"
	"github.com/intelcron/intelcron/internal/platform/logging"
	"github.com/intelcron/intelcron/internal/platform/migrate"
	"github.com/intelcron/intelcron/internal/platform/webui"
)

// version is set at build time with -ldflags "-X main.version=…".
var version = "dev"

// usage is printed for help, and when no or an unknown command is given.
const usage = `Usage: intelcron <command>

Commands:
  serve     Run the roles in INTELCRON_ROLES (all, or a comma-separated list of api, scheduler, worker)
  migrate   Apply PostgreSQL, River and ClickHouse migrations (safe to run again)
  health    Exit 0 when the server on INTELCRON_HTTP_ADDR answers /healthz (for container health checks)
  create-admin --email EMAIL [--name NAME] [--organization NAME]
            Create an Admin (and, on a fresh install, the Organization) and print a one-time link
            to set the password (valid 7 days)
  version   Print the version
`

// process is what a sub-command gets from the process it runs in: the environment, where to write output and logs,
// and, for tests, a channel that receives the HTTP address once serve listens (nil otherwise).
type process struct {
	getenv func(string) string
	stdout io.Writer
	ready  chan<- string
}

// main runs the sub-command in os.Args until it ends or the process gets SIGINT or SIGTERM, and exits 1 on an error.
func main() {
	os.Exit(exitCode())
}

// exitCode runs the sub-command and returns the process's exit code, so that its deferred calls run before main
// exits.
func exitCode() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], process{getenv: os.Getenv, stdout: os.Stdout}); err != nil {
		// An error serve or migrate already logged is not printed again (ADR-0016).
		if !errors.As(err, new(loggedError)) {
			fmt.Fprintln(os.Stderr, "intelcron:", err)
		}
		return 1
	}
	return 0
}

// loggedError is an error that was already logged, so main only exits.
type loggedError struct{ error }

func (e loggedError) Unwrap() error { return e.error }

// logFatal logs err, the error a sub-command stops with, once as JSON on stdout like every other line, and returns
// it marked as logged. A nil err stays nil.
func logFatal(log *slog.Logger, err error) error {
	if err == nil {
		return nil
	}
	log.Error("intelcron stopped with an error", logging.KeyError, err)
	return loggedError{err}
}

// run executes the sub-command in args[0] with the rest of args. Returns an error (after printing the usage) for no
// or an unknown command, and whatever the sub-command returns.
func run(ctx context.Context, args []string, p process) error {
	if len(args) == 0 {
		_, _ = fmt.Fprint(p.stdout, usage)
		return errors.New("no command given")
	}
	switch args[0] {
	case "serve":
		return serve(ctx, p)
	case "migrate":
		return migrateCmd(ctx, p)
	case "health":
		return health(ctx, p.getenv)
	case "create-admin":
		return createAdmin(ctx, args[1:], p)
	case "version":
		_, err := fmt.Fprintln(p.stdout, "intelcron", version)
		return err
	case "help", "-h", "--help":
		_, err := fmt.Fprint(p.stdout, usage)
		return err
	default:
		_, _ = fmt.Fprint(p.stdout, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// serve runs the roles in INTELCRON_ROLES until ctx ends: every role serves /healthz and /readyz, the api role the
// HTTP API and the UI, the scheduler and worker roles River (ADR-0006). With role all it first applies the migrations
// (ADR-0008); split deployments run `intelcron migrate` as a separate step. On shutdown it stops River and the HTTP
// server within INTELCRON_SHUTDOWN_TIMEOUT.
//
// Returns an error for invalid configuration, a database that cannot be reached, failed migrations or a server that
// cannot listen.
func serve(ctx context.Context, p process) (err error) {
	cfg, err := config.Load(p.getenv)
	if err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}
	log := logging.New(p.stdout, cfg.LogLevel, cfg.LogFormat)
	defer func() { err = logFatal(log, err) }()
	log.InfoContext(ctx, "starting intelcron",
		"version", version, "roles", cfg.Roles, "http_addr", cfg.HTTPAddr, "log_level", cfg.LogLevel.String())

	pool, err := database.OpenPostgres(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()
	ch, err := database.OpenClickHouse(cfg.ClickHouse)
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()
	// ADR-0008: a single-container install (role all) migrates on start-up; split deployments run
	// `intelcron migrate` as a separate step (e.g. a Kubernetes Job).
	if cfg.IsAll() {
		chDB := database.OpenClickHouseDB(cfg.ClickHouse)
		err = migrate.Run(ctx, pool, chDB, cfg.ClickHouse, log)
		_ = chDB.Close()
		if err != nil {
			return fmt.Errorf("migrations on start-up: %w", err)
		}
		if err := copyMarks(ctx, pool, ch, log); err != nil {
			return fmt.Errorf("migrations on start-up: %w", err)
		}
	}

	checks := map[string]httpserver.Check{
		"postgres":   pool.Ping,
		"clickhouse": ch.Ping,
	}

	b := backends{pool: pool, ch: ch, cfg: cfg, log: log}
	mux := http.NewServeMux()
	// Every role serves /healthz and /readyz for container probes (httpserver); the api role also the API and the UI.
	if cfg.Has(config.RoleAPI) {
		if err := mountAPI(ctx, mux, b); err != nil {
			return err
		}
		mux.Handle("/", webui.Handler())
	}
	jobsClient, err := newJobsClient(b, time.Minute)
	if err != nil {
		return err
	}
	if jobsClient != nil {
		if err := jobsClient.Start(ctx); err != nil {
			return fmt.Errorf("start job queue: %w", err)
		}
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
			defer cancel()
			if err := jobsClient.Stop(stopCtx); err != nil {
				log.ErrorContext(ctx, "job queue did not stop cleanly", "error", err)
			}
		}()
	}

	handler := httpserver.NewHandler(mux, checks, log)
	if err := httpserver.Run(ctx, cfg.HTTPAddr, handler, cfg.ShutdownTimeout, log, p.ready); err != nil {
		return err
	}
	log.InfoContext(ctx, "stopped")
	return nil
}

// migrateCmd applies the PostgreSQL, River and ClickHouse migrations under an advisory lock, then copies the False
// positive marks to ClickHouse (ADR-0012). Safe to run again, also while other processes start. Returns an error for
// invalid configuration, a database that cannot be reached or a migration that fails.
func migrateCmd(ctx context.Context, p process) (err error) {
	cfg, err := config.Load(p.getenv)
	if err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}
	log := logging.New(p.stdout, cfg.LogLevel, cfg.LogFormat)
	defer func() { err = logFatal(log, err) }()

	pool, err := database.OpenPostgres(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()
	chDB := database.OpenClickHouseDB(cfg.ClickHouse)
	defer func() { _ = chDB.Close() }()

	if err := migrate.Run(ctx, pool, chDB, cfg.ClickHouse, log); err != nil {
		return err
	}
	ch, err := database.OpenClickHouse(cfg.ClickHouse)
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()
	if err := copyMarks(ctx, pool, ch, log); err != nil {
		return err
	}
	log.InfoContext(ctx, "migrations complete")
	return nil
}

// health checks the local server; it reads only INTELCRON_HTTP_ADDR, so it works without other config.
func health(ctx context.Context, getenv func(string) string) error {
	addr := getenv("INTELCRON_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("INTELCRON_HTTP_ADDR: %w", err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("build health request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("check health: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("/healthz returned %d", resp.StatusCode)
	}
	return nil
}

// createAdmin creates an Admin (and, on a fresh install, the Organization) and prints a one-time link to set the
// password, valid 7 days (an invitation). The link is printed for the operator only, never logged. Returns an error
// when --email is missing, the configuration is invalid, or the Admin cannot be created (e.g. an Organization name
// is needed).
func createAdmin(ctx context.Context, args []string, p process) error {
	fs := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	fs.SetOutput(p.stdout)
	email := fs.String("email", "", "email address of the Admin (required)")
	name := fs.String("name", "", "display name (default: the email address)")
	org := fs.String("organization", "", "name of the Organization (required on a fresh install)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if *email == "" {
		fs.Usage()
		return errors.New("--email is required")
	}
	cfg, err := config.Load(p.getenv)
	if err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}
	pool, err := database.OpenPostgres(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()

	create := identitycmd.CreateAdmin{Store: identitypg.New(pool), Now: time.Now}
	token, expires, err := create.Handle(ctx, *org, *email, *name)
	if err != nil {
		return err
	}
	// The token is in the fragment (#), so browsers do not send it to the server or in Referer headers.
	_, err = fmt.Fprintf(
		p.stdout,
		"Admin %s created. Open this link to set the password (valid until %s):\n\n  %s/setup-password#token=%s\n\n",
		identitydomain.NormalizeEmail(*email),
		expires.UTC().Format(time.RFC1123),
		cfg.PublicURL,
		token,
	)
	return err
}
