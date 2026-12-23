// Command simplepanel runs the Simple Panel control plane.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/devsnurul/simple_panel/internal/agentproto"
	"github.com/devsnurul/simple_panel/internal/config"
	"github.com/devsnurul/simple_panel/internal/database"
	"github.com/devsnurul/simple_panel/internal/httpapi"
	"github.com/devsnurul/simple_panel/internal/identity"
	"github.com/devsnurul/simple_panel/internal/maintenance"
	"github.com/devsnurul/simple_panel/internal/mcpgateway"
	"github.com/devsnurul/simple_panel/internal/safehttp"
	"github.com/devsnurul/simple_panel/internal/secret"
	"github.com/devsnurul/simple_panel/internal/servers"
	"github.com/devsnurul/simple_panel/internal/tasks"
	"github.com/devsnurul/simple_panel/internal/version"
	"github.com/devsnurul/simple_panel/internal/webui"
)

const usage = `Usage:
  simplepanel serve                                  run the control plane
  simplepanel create-owner -email EMAIL -name NAME   add an owner and print a password
  simplepanel reset-password -email EMAIL            set and print a new password
  simplepanel reset-two-factor -email EMAIL          turn off two-factor sign-in
  simplepanel add-server -name NAME                  add a server and print its enrollment token
  simplepanel version

Configuration comes from SIMPLEPANEL_* environment variables.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "simplepanel:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("a command is required")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	var email, name string
	switch args[0] {
	case "serve":
	case "create-owner":
		flags.StringVar(&name, "name", "", "full name")
		fallthrough
	case "reset-password", "reset-two-factor":
		flags.StringVar(&email, "email", "", "email address")
	case "add-server":
		flags.StringVar(&name, "name", "", "server name")
	case "version":
		fmt.Println(version.Version)
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		return err
	}
	secrets, err := secret.NewBox(cfg.SecretKey)
	if err != nil {
		return err
	}
	users := identity.NewService(pool, secrets)

	var password string
	switch args[0] {
	case "add-server":
		var e servers.Enrollment
		if e, err = servers.NewService(pool, slog.Default()).Create(ctx, identity.Actor{}, name); err == nil {
			fmt.Println(e.Token)
			return nil
		}
	case "create-owner":
		password, err = users.CreateOwner(ctx, email, name)
	case "reset-password":
		password, err = users.ResetPassword(ctx, email)
	case "reset-two-factor":
		if err := users.ResetTwoFactorByEmail(ctx, email); err != nil {
			return err
		}
		fmt.Printf("Two-factor sign-in is off for %s.\n", email)
		return nil
	default:
		return serve(ctx, cfg, pool, users)
	}
	if invalid, ok := errors.AsType[identity.ValidationError](err); ok {
		return fmt.Errorf("%w: %v", err, map[string]string(invalid))
	} else if err != nil {
		return err
	}
	fmt.Printf("Password for %s: %s\nSign in and change it under Settings.\n", email, password)
	return nil
}

func serve(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, users *identity.Service) error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	fleet := servers.NewService(pool, log)
	ai := mcpgateway.New(pool, fleet, log, cfg.PublicURL, func(ctx context.Context, url string) ([]byte, error) {
		return safehttp.Get(ctx, url, 64<<10)
	})
	var queue *tasks.Queue
	queue = tasks.NewQueue(pool, log, map[string]tasks.Kind{
		maintenance.CleanupKind:           maintenance.Cleanup(pool, users, fleet, ai, func() *tasks.Queue { return queue }, cfg.AuditRetention),
		agentproto.RotateCredentials.Name: fleet.Rotation(),
	})
	api := &httpapi.Server{Config: cfg, Pool: pool, Users: users, Tasks: queue, Fleet: fleet, AI: ai, Log: log, Web: webui.Handler()}
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var background sync.WaitGroup
	background.Go(func() { queue.Work(ctx, 2) })
	background.Go(func() { maintenance.Schedule(ctx, queue, log) })

	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Info("listening", "address", cfg.ListenAddr, "version", version.Version)

	var err error
	select {
	case err = <-failed:
	case <-ctx.Done():
		log.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err = server.Shutdown(shutdownCtx)
	}
	stop()
	fleet.Close()
	background.Wait()
	return err
}
