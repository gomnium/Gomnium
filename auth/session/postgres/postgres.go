// Package postgres integrates the established SCS PostgreSQL store. The pool and
// cleanup schedule are application-owned; no workers or DDL run at construction.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"io/fs"
	"log/slog"
	"time"

	upstream "github.com/alexedwards/scs/postgresstore"
	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/database/migrate"
	pg "github.com/gomnium/gomnium/database/postgres"
)

// Store delegates SCS persistence to upstream postgresstore, stripping raw errors.
// Upstream operations do not accept request contexts; configure bounded connect
// and statement timeouts on the supplied pool. Cleanup does accept a context.
// The Auth session manager hashes tokens before storage; never expose store data.
type Store struct {
	db            *sql.DB
	store         *upstream.PostgresStore
	log           *slog.Logger
	activityCodec scs.Codec
}

var _ scs.Store = (*Store)(nil)

// Options requires an application-owned pool. Logger receives fixed reason codes
// only; pool writers and logger lifetime remain application-owned.
type Options struct {
	DB     *sql.DB
	Logger *slog.Logger
	// ActivityCodec enables the account activity index for hosts using Gomnium
	// Auth. Supply the same codec as the SCS manager. Existing hosts may omit it.
	ActivityCodec scs.Codec
}

// New uses a fixed private table name and disables upstream background cleanup
// (including its unsanitized logging). The caller retains pool Close ownership.
func New(o Options) (*Store, error) {
	if o.DB == nil {
		return nil, auth.ErrConfiguration
	}
	if o.ActivityCodec != nil && auth.Nil(o.ActivityCodec) {
		return nil, auth.ErrConfiguration
	}
	return &Store{db: o.DB, store: upstream.NewWithConfig(o.DB, upstream.Config{TableName: "public.gomnium_auth_sessions"}), log: o.Logger, activityCodec: o.ActivityCodec}, nil
}

func (s *Store) failure(ctx context.Context, err error) error {
	if err != nil && s.log != nil {
		s.log.ErrorContext(ctx, "session storage event", "reason", "session_store_failed")
	}
	return pg.SafeError(err)
}
func (s *Store) Find(token string) ([]byte, bool, error) {
	b, ok, e := s.store.Find(token)
	return b, ok, s.failure(context.Background(), e)
}
func (s *Store) Commit(token string, b []byte, expiry time.Time) error {
	if s.activityCodec != nil {
		return s.commitActivity(token, b, expiry)
	}
	return s.failure(context.Background(), s.store.Commit(token, b, expiry))
}
func (s *Store) Delete(token string) error {
	return s.failure(context.Background(), s.store.Delete(token))
}

// Cleanup removes a bounded batch; schedule explicitly with Scheduler or a
// deployment job. Expired records are unreadable before physical removal.
func (s *Store) Cleanup(ctx context.Context, limit int) (int64, error) {
	if limit < 1 || limit > 10000 {
		return 0, auth.ErrConfiguration
	}
	r, e := s.db.ExecContext(ctx, `DELETE FROM public.gomnium_auth_sessions WHERE token IN (SELECT token FROM public.gomnium_auth_sessions WHERE expiry<=clock_timestamp() LIMIT $1 FOR UPDATE SKIP LOCKED)`, limit)
	if e != nil {
		return 0, s.failure(ctx, e)
	}
	n, e := r.RowsAffected()
	return n, s.failure(ctx, e)
}

//go:embed migrate/migrations/*.sql migrate/migrations/atlas.sum
var migrations embed.FS

// Migrations configures independently versioned SCS schema changes; call Up
// explicitly during deployment. UserStore migrations are independently owned.
func Migrations(db *sql.DB) (*migrate.Runner, error) {
	f, e := fs.Sub(migrations, "migrate/migrations")
	if e != nil {
		return nil, e
	}
	return migrate.New(db, f, "gomnium_auth_sessions_atlas_revisions", "gomnium_auth_sessions")
}
