// Package db connects to Postgres and applies the schema migrations.
package db

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ConnectTimeout is how long Connect waits for Postgres to accept connections.
// On a fresh environment the CNPG cluster can need a few minutes to start, and the
// connection Secret can exist before the database answers.
const ConnectTimeout = 5 * time.Minute

// Connect opens a connection pool and waits until Postgres answers a ping.
func Connect(ctx context.Context, url string, log *slog.Logger) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// Do not wrap err: the pgx message can contain the URL with the password.
		return nil, fmt.Errorf("parse DATABASE_URL: invalid connection string")
	}
	cfg.MaxConns = 10
	cfg.MinConns = 1
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.ConnConfig.RuntimeParams["application_name"] = "demo-app"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, ConnectTimeout)
	defer cancel()

	backoff := 500 * time.Millisecond
	for attempt := 1; ; attempt++ {
		pingCtx, pingCancel := context.WithTimeout(ctx, 5*time.Second)
		err = pool.Ping(pingCtx)
		pingCancel()
		if err == nil {
			log.Info("connected to postgres",
				"host", cfg.ConnConfig.Host, "database", cfg.ConnConfig.Database, "attempts", attempt)
			return pool, nil
		}

		log.Warn("postgres not ready, retrying", "attempt", attempt, "error", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, fmt.Errorf("postgres did not answer within %s: %w", ConnectTimeout, err)
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}
