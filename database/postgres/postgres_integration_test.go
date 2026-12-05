//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"github.com/gomnium/gomnium/database"
	"github.com/gomnium/gomnium/database/databasetest"
	"github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"testing"
	"time"
)

func TestPostgresIntegration(t *testing.T) {
	url := fixture.Start(t)
	t.Run("SlowQuery", func(t *testing.T) {
		o := postgres.Options{URL: url, SlowQueryThreshold: 5 * time.Millisecond}
		history := o.MonitorSlowQueries(nil)
		db, err := postgres.New(o)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		const query = "SELECT pg_sleep($1)"
		if _, err = db.ExecContext(t.Context(), query, 0.025); err != nil {
			t.Fatal(err)
		}
		stats := history.Snapshot(true)
		if stats.Count != 1 || stats.Recent[0].SQL != query || stats.Recent[0].DurationMs <= 5 {
			t.Fatal("missing slow query")
		}
	})
	t.Run("Contract", func(t *testing.T) {
		databasetest.Run(t, func(t *testing.T) *sql.DB {
			d, e := database.New("postgres", postgres.Options{URL: url})
			if e != nil {
				t.Fatal(e)
			}
			t.Cleanup(func() { _ = d.Close() })
			return d
		})
	})
	db, e := postgres.New(postgres.Options{URL: url, MaxOpenConns: 2, StatementTimeout: 25 * time.Millisecond, ConnMaxLifetime: 50 * time.Millisecond})
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx := t.Context()
	if e = db.PingContext(ctx); e != nil {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, "SELECT pg_sleep(1)"); e == nil {
		t.Fatal("statement timeout ignored")
	}
	cancelCtx, cancel := context.WithTimeout(ctx, time.Millisecond)
	defer cancel()
	if _, e = db.ExecContext(cancelCtx, "SELECT pg_sleep(1)"); e == nil {
		t.Fatal("context ignored")
	}
	// A canceled transaction cannot commit; native sql owns rollback.
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.ExecContext(ctx, "SELECT missing_column"); e == nil {
		t.Fatal("bad statement accepted")
	}
	if e = tx.Commit(); e == nil {
		t.Fatal("aborted transaction committed")
	}
	time.Sleep(60 * time.Millisecond)
	if e = db.PingContext(ctx); e != nil {
		t.Fatal(e)
	}
	if db.Stats().MaxLifetimeClosed == 0 {
		t.Fatal("pool lifetime not honored")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if !errors.Is(db.PingContext(c), context.Canceled) {
		t.Fatal("cancellation lost")
	}
}
