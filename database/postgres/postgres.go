// Package postgres registers PostgreSQL database/sql pools using pgx/stdlib.
package postgres

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/gomnium/gomnium/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

const Name = "postgres"

// Options configures a lazy pool. URL is required (URI or pgx keyword DSN).
// Zero limits use 10 open/2 idle, 30m lifetime, 5m idle, 5s connect and 30s
// statement timeout. TLS is cloned; insecure custom configurations are rejected.
// Without TLS, pgx sslmode controls TLS: use sslmode=verify-full in production.
// Options are typed only; Registry still supports third-party dynamic decoders.
type Options struct {
	SlowQueryThreshold               time.Duration
	slow                             *SlowQueryLog
	URL                              string
	MaxOpenConns, MaxIdleConns       int
	ConnMaxLifetime, ConnMaxIdleTime time.Duration
	ConnectTimeout, StatementTimeout time.Duration
	ApplicationName                  string
	TLS                              *tls.Config
}

func init() { database.MustRegister(Name, New, nil) }

// New validates configuration without opening network connections. Returned
// pools support native Stats, PingContext, PrepareContext and BeginTx.
func New(o Options) (*sql.DB, error) {
	cfg, err := configuration(o)
	if err != nil {
		return nil, err
	}
	if o.SlowQueryThreshold > 0 {
		if o.slow == nil || o.slow.threshold != o.SlowQueryThreshold {
			o.MonitorSlowQueries(nil)
		}
		cfg.Tracer = o.slow
	}
	db := stdlib.OpenDB(*cfg)
	open, idle := o.MaxOpenConns, o.MaxIdleConns
	if open == 0 {
		open = 10
	}
	if idle == 0 {
		idle = 2
	}
	if idle > open {
		idle = open
	}
	life, idleTime := o.ConnMaxLifetime, o.ConnMaxIdleTime
	if life == 0 {
		life = 30 * time.Minute
	}
	if idleTime == 0 {
		idleTime = 5 * time.Minute
	}
	db.SetMaxOpenConns(open)
	db.SetMaxIdleConns(idle)
	db.SetConnMaxLifetime(life)
	db.SetConnMaxIdleTime(idleTime)
	return db, nil
}
func configuration(o Options) (*pgx.ConnConfig, error) {
	if o.SlowQueryThreshold < 0 || o.URL == "" || o.MaxOpenConns < 0 || o.MaxIdleConns < 0 || o.ConnMaxLifetime < 0 || o.ConnMaxIdleTime < 0 || o.ConnectTimeout < 0 || o.StatementTimeout < 0 || o.StatementTimeout > 24*time.Hour || len(o.ApplicationName) > 64 || strings.ContainsAny(o.ApplicationName, "\x00\r\n") || o.MaxOpenConns > 0 && o.MaxIdleConns > o.MaxOpenConns {
		return nil, database.ErrConfiguration
	}
	// Never wrap ParseConfig errors: malformed DSNs may contain credentials.
	cfg, err := pgx.ParseConfig(o.URL)
	if err != nil {
		return nil, database.ErrConfiguration
	}
	if o.TLS != nil {
		if o.TLS.InsecureSkipVerify || o.TLS.ServerName == "" || o.TLS.MinVersion != 0 && o.TLS.MinVersion < tls.VersionTLS12 || o.TLS.MaxVersion != 0 && (o.TLS.MaxVersion < tls.VersionTLS12 || o.TLS.MinVersion > o.TLS.MaxVersion) {
			return nil, database.ErrConfiguration
		}
		cfg.TLSConfig = o.TLS.Clone()
		if cfg.TLSConfig.MinVersion == 0 {
			cfg.TLSConfig.MinVersion = tls.VersionTLS12
		}
		// pgx may derive plaintext fallbacks from sslmode=prefer. Explicit TLS never
		// retains those fallbacks. Preserve target_session_attrs validation.
		cfg.Fallbacks = nil
	}
	cfg.ConnectTimeout = o.ConnectTimeout
	if cfg.ConnectTimeout == 0 {
		cfg.ConnectTimeout = 5 * time.Second
	}
	timeout := o.StatementTimeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ms := (timeout + time.Millisecond - 1) / time.Millisecond
	cfg.RuntimeParams["statement_timeout"] = strconv.FormatInt(int64(ms), 10)
	cfg.RuntimeParams["timezone"] = "UTC"
	if o.ApplicationName != "" {
		cfg.RuntimeParams["application_name"] = o.ApplicationName
	}
	return cfg, nil
}

// Error is safe for logs; SQLState is a classification, never a server message,
// statement, constraint name, DSN or detail. Native SQL operations return native
// errors; sanitize them at application boundaries using SafeError.
type Error struct {
	Kind     error
	SQLState string
}

func (e *Error) Error() string { return e.Kind.Error() }
func (e *Error) Unwrap() error { return e.Kind }

// SafeError strips database details, retaining cancellation and safe categories.
// Retryable means retry the entire transaction only when application-safe.
func SafeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, sql.ErrNoRows) {
		return sql.ErrNoRows
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		kind := database.ErrQuery
		switch {
		case pg.Code == "40001" || pg.Code == "40P01":
			kind = database.ErrRetryable
		case strings.HasPrefix(pg.Code, "23"):
			kind = database.ErrConflict
		case strings.HasPrefix(pg.Code, "08") || pg.Code == "57P01" || pg.Code == "53300":
			kind = database.ErrUnavailable
		}
		return &Error{kind, pg.Code}
	}
	return database.ErrUnavailable
}
