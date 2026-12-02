// Package migrate integrates Atlas versioned SQL migrations with an explicitly
// supplied PostgreSQL pool. It never owns the pool or runs migrations at import.
package migrate

import (
	"context"
	"database/sql"
	"errors"
	"hash/fnv"
	"io/fs"
	"regexp"
	"strconv"

	atlas "ariga.io/atlas/sql/migrate"
	pg "ariga.io/atlas/sql/postgres"
	"ariga.io/atlas/sql/schema"
	"github.com/gomnium/gomnium/database"
)

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
var (
	ErrNotApplied     = errors.New("migrate: no applied migrations")
	ErrPending        = errors.New("migrate: pending migrations")
	ErrIncomplete     = errors.New("migrate: incomplete migration")
	ErrIntegrity      = errors.New("migrate: invalid Atlas directory")
	ErrExistingSchema = errors.New("migrate: existing schema requires verified baseline")
	ErrDrift          = errors.New("migrate: schema differs from migration reference")
)

// Runner delegates planning, SQL scanning, checksums and version execution to
// Atlas. Its RevisionReadWriter persists Atlas's own records inside the same SQL
// transaction as DDL. Histories are independent per schema owner.
type Runner struct {
	db      *sql.DB
	dir     *atlas.MemDir
	history string
	tables  []string
}

// New snapshots and validates an embedded Atlas directory. Owned table names and
// history are fixed identifiers in public. Construction performs no database I/O.
func New(db *sql.DB, files fs.FS, history string, owned ...string) (*Runner, error) {
	if db == nil || files == nil || !identifier.MatchString(history) || len(owned) == 0 {
		return nil, database.ErrConfiguration
	}
	seen := map[string]bool{}
	for _, name := range owned {
		if !identifier.MatchString(name) || seen[name] || name == history {
			return nil, database.ErrConfiguration
		}
		seen[name] = true
	}

	dir := &atlas.MemDir{}
	var names []string
	if source, ok := files.(atlas.Dir); ok {
		entries, e := source.Files()
		if e != nil {
			return nil, ErrIntegrity
		}
		for _, file := range entries {
			names = append(names, file.Name())
		}
		names = append(names, "atlas.sum")
	} else {
		entries, e := fs.ReadDir(files, ".")
		if e != nil {
			return nil, ErrIntegrity
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				names = append(names, entry.Name())
			}
		}
	}
	for _, name := range names {
		if name != "atlas.sum" && !regexp.MustCompile(`^[0-9]+_[a-z0-9_]+[.]sql$`).MatchString(name) {
			continue
		}
		data, e := fs.ReadFile(files, name)
		if e != nil {
			return nil, ErrIntegrity
		}
		if e = dir.WriteFile(name, data); e != nil {
			return nil, ErrIntegrity
		}
	}

	migrations, e := dir.Files()
	if e != nil || len(migrations) == 0 {
		return nil, ErrIntegrity
	}
	versionsSeen := map[string]bool{}
	for _, file := range migrations {
		if versionsSeen[file.Version()] {
			return nil, ErrIntegrity
		}
		versionsSeen[file.Version()] = true
		if _, e = strconv.ParseInt(file.Version(), 10, 64); e != nil {
			return nil, ErrIntegrity
		}
		if _, e = file.Stmts(); e != nil {
			return nil, ErrIntegrity
		}
	}
	if e = atlas.Validate(dir); e != nil {
		return nil, ErrIntegrity
	}
	return &Runner{db: db, dir: dir, history: history, tables: append([]string(nil), owned...)}, nil
}

// Validate checks the immutable directory snapshot's atlas.sum without I/O.
func (r *Runner) Validate() error {
	if atlas.Validate(r.dir) != nil {
		return ErrIntegrity
	}
	return nil
}
func (r *Runner) locked(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, e := r.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer func() { _ = tx.Rollback() }()
	if _, e = tx.ExecContext(ctx, `SET LOCAL search_path = public`); e != nil {
		return e
	}
	key := fnv.New64a()
	_, _ = key.Write([]byte("gomnium:atlas:" + r.history))
	if _, e = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(key.Sum64())); e != nil {
		return e
	}
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit()
}
func (r *Runner) hasHistory(ctx context.Context, q queryer) (bool, error) {
	var exists bool
	e := q.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+r.history).Scan(&exists)
	return exists, e
}
func (r *Runner) existing(ctx context.Context, tx *sql.Tx) (bool, error) {
	for _, table := range r.tables {
		var exists bool
		if e := tx.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&exists); e != nil {
			return false, e
		}
		if exists {
			return true, nil
		}
	}
	return false, nil
}

// Up applies all pending files atomically, including Atlas revision records.
// No Down API exists: production rollback requires a reviewed forward migration.
func (r *Runner) Up(ctx context.Context) ([]string, error) { return r.up(ctx, "") }

// UpTo applies through the numeric version, with the same transactional semantics.
func (r *Runner) UpTo(ctx context.Context, version int64) ([]string, error) {
	files, _ := r.dir.Files()
	for _, f := range files {
		v, _ := strconv.ParseInt(f.Version(), 10, 64)
		if v == version {
			return r.up(ctx, f.Version())
		}
	}
	return nil, ErrIntegrity
}
func (r *Runner) up(ctx context.Context, to string) ([]string, error) {
	if e := r.Validate(); e != nil {
		return nil, e
	}
	var versions []string
	e := r.locked(ctx, func(tx *sql.Tx) error {
		history, e := r.hasHistory(ctx, tx)
		if e != nil {
			return e
		}
		if !history {
			present, e := r.existing(ctx, tx)
			if e != nil {
				return e
			}
			if present {
				return ErrExistingSchema
			}
		}
		rrw := revisions{tx, r.history, r.dir}
		if e = rrw.ensure(ctx); e != nil {
			return e
		}
		driver, e := pg.Open(contextQueries{ctx, tx})
		if e != nil {
			return e
		}
		executor, e := atlas.NewExecutor(driver, r.dir, rrw, atlas.WithAllowDirty(true))
		if e != nil {
			return e
		}
		pending, e := executor.Pending(ctx)
		if errors.Is(e, atlas.ErrNoPendingFiles) {
			return nil
		}
		if e != nil {
			return e
		}
		for _, f := range pending {
			if to != "" && f.Version() > to {
				break
			}
			versions = append(versions, f.Version())
		}
		if to != "" {
			return executor.ExecuteTo(ctx, to)
		}
		return executor.ExecuteN(ctx, 0)
	})
	if e != nil {
		return nil, e
	}
	return versions, nil
}

// GetDBVersion reads Atlas history without creating or modifying tables.
func (r *Runner) GetDBVersion(ctx context.Context) (int64, error) {
	exists, e := r.hasHistory(ctx, r.db)
	if e != nil || !exists {
		return 0, e
	}
	records, e := (revisions{r.db, r.history, r.dir}).ReadRevisions(ctx)
	if e != nil {
		return 0, e
	}
	if len(records) == 0 {
		return 0, nil
	}
	return strconv.ParseInt(records[len(records)-1].Version, 10, 64)
}

// LatestVersion returns the last version in the validated immutable Atlas
// directory. It performs no database I/O; adding a migration updates it naturally.
func (r *Runner) LatestVersion() int64 {
	files, _ := r.dir.Files()
	version, _ := strconv.ParseInt(files[len(files)-1].Version(), 10, 64)
	return version
}

// CheckReady verifies complete, checksum-valid history through the latest local
// migration. It never creates a ledger or applies migrations. Fresh databases
// return ErrNotApplied; older histories ErrPending; partial/failed revisions
// ErrIncomplete. Unknown or altered history fails with ErrIntegrity. This is a
// history readiness check, not live schema drift comparison (use Check for that).
func (r *Runner) CheckReady(ctx context.Context) error {
	if err := r.Validate(); err != nil {
		return err
	}
	exists, err := r.hasHistory(ctx, r.db)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotApplied
	}
	rrw := revisions{r.db, r.history, r.dir}
	records, err := rrw.ReadRevisions(ctx)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return ErrNotApplied
	}
	for _, record := range records {
		if record.Error != "" || record.Applied != record.Total {
			return ErrIncomplete
		}
	}
	driver, err := pg.Open(contextQueries{ctx, r.db})
	if err != nil {
		return err
	}
	executor, err := atlas.NewExecutor(driver, r.dir, rrw, atlas.WithAllowDirty(true))
	if err != nil {
		return err
	}
	_, err = executor.Pending(ctx)
	if errors.Is(err, atlas.ErrNoPendingFiles) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrPending
}

// Check compares all owned tables with an already-migrated isolated reference.
// It is read-only. Reference must have the same complete, hash-verified history.
func (r *Runner) Check(ctx context.Context, reference *sql.DB) error {
	if reference == nil || reference == r.db {
		return database.ErrConfiguration
	}
	refDriver, e := pg.Open(contextQueries{ctx, reference})
	if e != nil {
		return e
	}
	rrw := revisions{reference, r.history, r.dir}
	executor, e := atlas.NewExecutor(refDriver, r.dir, rrw, atlas.WithAllowDirty(true))
	if e != nil {
		return e
	}
	if _, e = executor.Pending(ctx); !errors.Is(e, atlas.ErrNoPendingFiles) {
		if e != nil {
			return e
		}
		return ErrDrift
	}
	actualDriver, e := pg.Open(contextQueries{ctx, r.db})
	if e != nil {
		return e
	}
	return r.compare(ctx, actualDriver, refDriver)
}
func (r *Runner) compare(ctx context.Context, actual, reference atlas.Driver) error {
	opts := &schema.InspectOptions{Tables: r.tables}
	want, e := reference.InspectSchema(ctx, "public", opts)
	if e != nil {
		return e
	}
	got, e := actual.InspectSchema(ctx, "public", opts)
	if e != nil {
		return e
	}
	if len(want.Tables) != len(r.tables) || len(got.Tables) != len(r.tables) {
		return ErrDrift
	}
	changes, e := actual.SchemaDiff(got, want)
	if e != nil {
		return e
	}
	if len(changes) != 0 {
		return ErrDrift
	}
	return nil
}

// Baseline explicitly adopts an existing schema only after comparison against a
// separate fully-migrated reference. It writes Atlas metadata, never account or
// session data. Old Goose metadata remains frozen, not executed or deleted.
func (r *Runner) Baseline(ctx context.Context, reference *sql.DB) error {
	if reference == nil || reference == r.db {
		return database.ErrConfiguration
	}
	if e := r.Check(ctx, reference); e != nil {
		return e
	}
	return r.locked(ctx, func(tx *sql.Tx) error {
		exists, e := r.hasHistory(ctx, tx)
		if e != nil {
			return e
		}
		if exists {
			return ErrExistingSchema
		}
		// Freeze each owned table against DDL/DML while rechecking and recording the
		// baseline; identifiers were validated at construction, never request values.
		for _, table := range r.tables {
			if _, e = tx.ExecContext(ctx, `LOCK TABLE public.`+table+` IN SHARE ROW EXCLUSIVE MODE`); e != nil {
				return e
			}
		}
		actual, e := pg.Open(contextQueries{ctx, tx})
		if e != nil {
			return e
		}
		ref, e := pg.Open(contextQueries{ctx, reference})
		if e != nil {
			return e
		}
		if e = r.compare(ctx, actual, ref); e != nil {
			return e
		}
		rrw := revisions{tx, r.history, r.dir}
		if e = rrw.ensure(ctx); e != nil {
			return e
		}
		files, _ := r.dir.Files()
		executor, e := atlas.NewExecutor(actual, r.dir, rrw, atlas.WithBaselineVersion(files[len(files)-1].Version()))
		if e != nil {
			return e
		}
		e = executor.ExecuteN(ctx, 0)
		if errors.Is(e, atlas.ErrNoPendingFiles) {
			return nil
		}
		return e
	})
}

// contextQueries keeps even Atlas driver initialization under the operation's
// context; PostgreSQL.Open itself otherwise uses context.Background internally.
type contextQueries struct {
	ctx context.Context
	schema.ExecQuerier
}

func (q contextQueries) QueryContext(_ context.Context, s string, args ...any) (*sql.Rows, error) {
	return q.ExecQuerier.QueryContext(q.ctx, s, args...)
}
func (q contextQueries) ExecContext(_ context.Context, s string, args ...any) (sql.Result, error) {
	return q.ExecQuerier.ExecContext(q.ctx, s, args...)
}
