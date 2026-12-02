package database_test

import (
	"context"
	"database/sql"
	"github.com/gomnium/gomnium/database"
	"github.com/gomnium/gomnium/database/postgres"
)

// Compile-checked; no network without application configuration.
func ExampleNew() {
	run := func(ctx context.Context, url string) error {
		db, e := database.New("postgres", postgres.Options{URL: url})
		if e != nil {
			return e
		}
		defer db.Close()
		if e = db.PingContext(ctx); e != nil {
			return postgres.SafeError(e)
		}
		var n int
		return db.QueryRowContext(ctx, "SELECT 42").Scan(&n)
	}
	_ = run
}
func ExampleNew_transactions() {
	update := func(ctx context.Context, db *sql.DB, id string) error {
		tx, e := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if e != nil {
			return postgres.SafeError(e)
		}
		defer tx.Rollback()
		if _, e = tx.ExecContext(ctx, "UPDATE application_records SET updated_at=clock_timestamp() WHERE id=$1", id); e != nil {
			return postgres.SafeError(e)
		}
		return postgres.SafeError(tx.Commit())
	}
	_ = update
}
