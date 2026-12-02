// PostgreSQL/Auth runnable example. Run -mode migrate and -mode seed explicitly
// before serving; startup never runs migrations or provisions accounts.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gomnium/gomnium/auth/internal/testing/postgresapp"
	sessions "github.com/gomnium/gomnium/auth/session/postgres"
	accounts "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database"
	"github.com/gomnium/gomnium/database/migrate"
	"github.com/gomnium/gomnium/database/postgres"
)

func run() error {
	mode := flag.String("mode", "serve", "migrate, baseline, seed, simulate, disable, revoke, cleanup, or serve")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, e := database.New("postgres", postgres.Options{URL: os.Getenv("DATABASE_URL"), ApplicationName: "gomnium-auth-example"})
	if e != nil {
		return e
	}
	defer db.Close()
	ping, cancel := context.WithTimeout(ctx, 5*time.Second)
	e = db.PingContext(ping)
	cancel()
	if e != nil {
		slog.Error("database startup check failed", "reason", "database_unavailable")
		return postgres.SafeError(e)
	}
	if *mode == "baseline" {
		reference, e := database.New("postgres", postgres.Options{URL: os.Getenv("GOMNIUM_REFERENCE_DATABASE_URL"), ApplicationName: "gomnium-atlas-reference"})
		if e != nil {
			return e
		}
		defer reference.Close()
		owners, e := accounts.Migrations(db)
		if e != nil {
			return e
		}
		browser, e := sessions.Migrations(db)
		if e != nil {
			return e
		}
		for _, history := range []*migrate.Runner{owners, browser} {
			v, e := history.GetDBVersion(ctx)
			if e != nil {
				return e
			}
			if v == 0 {
				e = history.Baseline(ctx, reference)
			} else {
				e = history.Check(ctx, reference)
			}
			if e != nil {
				return e
			}
		}
		slog.Info("verified migration baseline recorded")
		return nil
	}
	if *mode == "migrate" {
		users, e := accounts.Migrations(db)
		if e != nil {
			return e
		}
		if _, e = users.Up(ctx); e != nil {
			slog.Error("schema migration failed", "reason", "auth_users_migration_failed")
			return e
		}
		slog.Info("schema migrations applied", "schema", "auth_users")
		sessions, e := sessions.Migrations(db)
		if e != nil {
			return e
		}
		_, e = sessions.Up(ctx)
		if e != nil {
			slog.Error("schema migration failed", "reason", "auth_sessions_migration_failed")
		} else {
			slog.Info("schema migrations applied", "schema", "auth_sessions")
		}
		return e
	}
	origin := os.Getenv("GOMNIUM_ORIGIN")
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}
	app, e := postgresapp.New(db, origin)
	if e != nil {
		return e
	}
	switch *mode {
	case "seed":
		u, e := app.Seed(ctx, os.Getenv("GOMNIUM_LOGIN"), os.Getenv("GOMNIUM_PASSWORD"))
		if e == nil {
			slog.Info("account created", "user_id", u.ID)
		}
		return e
	case "simulate":
		id, e := app.Demonstrate(ctx, os.Getenv("GOMNIUM_LOGIN"), os.Getenv("GOMNIUM_PASSWORD"))
		if e == nil {
			slog.Info("simulated linked identities resolved", "user_id", id)
		}
		return e
	case "disable":
		return app.Store.SetDisabled(ctx, os.Getenv("GOMNIUM_USER_ID"), true)
	case "revoke":
		return app.Store.RevokeSessions(ctx, os.Getenv("GOMNIUM_USER_ID"))
	case "cleanup":
		if _, e = app.Store.CleanupAuthentications(ctx, 1000); e != nil {
			return e
		}
		_, e = app.SessionStore.Cleanup(ctx, 1000)
		return e
	case "serve":
		server := &http.Server{Addr: "127.0.0.1:8080", Handler: app.Handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: time.Minute}
		done := make(chan error, 1)
		go func() { done <- server.ListenAndServe() }()
		select {
		case e := <-done:
			if errors.Is(e, http.ErrServerClosed) {
				return nil
			}
			return e
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return server.Shutdown(shutdown)
		}
	default:
		return errors.New("unknown example mode")
	}
}
func main() {
	if e := run(); e != nil { // Do not log raw migration errors or connection details.
		slog.Error("example failed", "reason", "operation_failed")
		os.Exit(1)
	}
}
