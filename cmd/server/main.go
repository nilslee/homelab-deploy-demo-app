// Command server runs the demo-app web server.
//
// Usage:
//
//	server              start the HTTP server (default)
//	server healthcheck  GET /healthz on localhost and exit 0 or 1, for container health checks
//	server version      print the version and exit
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/nilslee/homelab-deploy-demo-app/internal/config"
	"github.com/nilslee/homelab-deploy-demo-app/internal/db"
	"github.com/nilslee/homelab-deploy-demo-app/internal/store"
	"github.com/nilslee/homelab-deploy-demo-app/internal/web"
	"github.com/nilslee/homelab-deploy-demo-app/internal/web/views"
)

// Set at build time: go build -ldflags "-X main.version=1.2.3 -X main.commit=<sha>".
var (
	version = "dev"
	commit  = "unknown"
)

// shutdownTimeout must stay below terminationGracePeriodSeconds (30 s by default).
const shutdownTimeout = 20 * time.Second

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(healthcheck())
		case "version":
			fmt.Printf("demo-app %s (%s)\n", version, commit)
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q (commands: healthcheck, version)\n", os.Args[1])
			os.Exit(2)
		}
	}

	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})).
		With("app", "demo-app", "version", version, "env", cfg.Env)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Info("starting", "commit", commit, "addr", cfg.Addr(), "api_writes", cfg.APIToken != "")

	pool, err := db.Connect(ctx, cfg.DatabaseURL, log)
	if err != nil {
		return err
	}
	defer pool.Close()

	schema, err := db.Migrate(ctx, pool, log)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	handler := web.NewServer(web.Options{
		Tasks: store.NewTasks(pool),
		DB:    pool,
		Info: views.Info{
			Version: version,
			Commit:  commit,
			Env:     cfg.Env,
			BaseURL: cfg.PublicBaseURL,
			Schema:  schema,
		},
		APIToken: cfg.APIToken,
		Logger:   log,
	})

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("http server: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	log.Info("shutting down", "timeout", shutdownTimeout)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("stopped")
	return nil
}

// healthcheck lets a distroless image check itself: the image has no curl or wget.
func healthcheck() int {
	port := 8080
	if v := os.Getenv("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil {
			fmt.Fprintln(os.Stderr, "invalid PORT:", v)
			return 1
		}
		port = p
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/healthz"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil) //nolint:gosec // loopback URL, integer port

	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // loopback URL, integer port
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "status", resp.StatusCode)
		return 1
	}
	return 0
}
