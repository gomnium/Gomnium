// Package databasetest supplies reusable native database/sql provider contracts.
// Run against real isolated SQL databases; mocks do not establish SQL semantics.
package databasetest

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
)

// Run exercises health, native statements, transactions, rollback, cancellation,
// concurrent use and close ownership. Factory supplies a fresh isolated database.
func Run(t *testing.T, factory func(*testing.T) *sql.DB) {
	t.Helper()
	db := factory(t)
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(db.PingContext(ctx))
	_, e := db.ExecContext(ctx, `CREATE TABLE gomnium_database_contract (id INTEGER PRIMARY KEY)`)
	check(e)
	tx, e := db.BeginTx(ctx, nil)
	check(e)
	_, e = tx.ExecContext(ctx, `INSERT INTO gomnium_database_contract VALUES (1)`)
	check(e)
	check(tx.Rollback())
	var count int
	check(db.QueryRowContext(ctx, `SELECT count(*) FROM gomnium_database_contract`).Scan(&count))
	if count != 0 {
		t.Fatal("rollback persisted")
	}
	tx, e = db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	check(e)
	_, e = tx.ExecContext(ctx, `INSERT INTO gomnium_database_contract VALUES (2)`)
	check(e)
	check(tx.Commit())
	if !errors.Is(tx.Rollback(), sql.ErrTxDone) {
		t.Fatal("transaction still usable")
	}
	stmt, e := db.PrepareContext(ctx, `SELECT count(*) FROM gomnium_database_contract`)
	check(e)
	defer stmt.Close()
	check(stmt.QueryRowContext(ctx).Scan(&count))
	if count != 1 {
		t.Fatal("commit lost")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if e = db.PingContext(canceled); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			var n int
			if e := db.QueryRowContext(ctx, `SELECT 1`).Scan(&n); e != nil || n != 1 {
				t.Error(n, e)
			}
		})
	}
	wg.Wait()
	check(db.Close())
	check(db.Close())
	if e = db.PingContext(ctx); e == nil {
		t.Fatal("closed pool usable")
	}
}
