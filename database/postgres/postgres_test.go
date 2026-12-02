package postgres

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"github.com/gomnium/gomnium/database"
	"github.com/jackc/pgx/v5/pgconn"
	"strings"
	"testing"
	"time"
)

func TestOptions(t *testing.T) {
	good := Options{URL: "postgres://test:secret@localhost/test?sslmode=disable"}
	invalid := []Options{{}, {URL: "postgres://secret:password%zz@x"}}
	for _, f := range []func(*Options){func(o *Options) { o.MaxOpenConns = -1 }, func(o *Options) { o.MaxIdleConns = -1 }, func(o *Options) { o.MaxOpenConns = 1; o.MaxIdleConns = 2 }, func(o *Options) { o.ConnMaxLifetime = -1 }, func(o *Options) { o.ConnMaxIdleTime = -1 }, func(o *Options) { o.ConnectTimeout = -1 }, func(o *Options) { o.StatementTimeout = -1 }, func(o *Options) { o.StatementTimeout = 25 * time.Hour }, func(o *Options) { o.ApplicationName = "bad\n" }, func(o *Options) { o.TLS = &tls.Config{InsecureSkipVerify: true} }, func(o *Options) { o.TLS = &tls.Config{} }, func(o *Options) { o.TLS = &tls.Config{ServerName: "db", MinVersion: tls.VersionTLS10} }} {
		o := good
		f(&o)
		invalid = append(invalid, o)
	}
	for _, o := range invalid {
		if _, e := New(o); !errors.Is(e, database.ErrConfiguration) || strings.Contains(e.Error(), "secret") {
			t.Fatal(e)
		}
	}
	d, e := database.New("POSTGRES", good)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	if d.Stats().MaxOpenConnections != 10 || d.Stats().OpenConnections != 0 {
		t.Fatal(d.Stats())
	}
	o := good
	o.MaxOpenConns = 1
	o.ConnectTimeout = time.Second
	o.StatementTimeout = time.Nanosecond
	o.ApplicationName = "unit"
	o.ConnMaxLifetime = time.Minute
	o.ConnMaxIdleTime = time.Second
	d, e = New(o)
	if e != nil {
		t.Fatal(e)
	}
	defer d.Close()
	if d.Stats().MaxOpenConnections != 1 {
		t.Fatal(d.Stats())
	}
	cfg, e := configuration(o)
	if e != nil || cfg.RuntimeParams["statement_timeout"] != "1" || cfg.RuntimeParams["application_name"] != "unit" || cfg.ConnectTimeout != time.Second {
		t.Fatal(cfg, e)
	}
	o.URL = "postgres://u:p@db/test?sslmode=prefer"
	o.TLS = &tls.Config{ServerName: "db"}
	cfg, e = configuration(o)
	if e != nil || cfg.TLSConfig == o.TLS || len(cfg.Fallbacks) != 0 || cfg.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Fatal("TLS downgrade", e)
	}
	o.TLS.MinVersion = tls.VersionTLS13
	cfg, e = configuration(o)
	if e != nil || cfg.TLSConfig.MinVersion != tls.VersionTLS13 {
		t.Fatal(e)
	}
	o.URL += "&target_session_attrs=read-write"
	cfg, e = configuration(o)
	if e != nil || cfg.ValidateConnect == nil {
		t.Fatal("TLS options discarded target_session_attrs", e)
	}
	o.TLS.MaxVersion = tls.VersionTLS12
	if _, e = configuration(o); !errors.Is(e, database.ErrConfiguration) {
		t.Fatal("conflicting TLS bounds", e)
	}
}
func TestSafeErrors(t *testing.T) {
	for _, tc := range []struct{ in, want error }{
		{nil, nil}, {context.Canceled, context.Canceled}, {fmt.Errorf("secret: %w", context.DeadlineExceeded), context.DeadlineExceeded}, {sql.ErrNoRows, sql.ErrNoRows}, {errors.New("secret"), database.ErrUnavailable},
		{&pgconn.PgError{Code: "23505", Message: "secret"}, database.ErrConflict}, {&pgconn.PgError{Code: "40001", Detail: "secret"}, database.ErrRetryable}, {&pgconn.PgError{Code: "40P01"}, database.ErrRetryable}, {&pgconn.PgError{Code: "08006"}, database.ErrUnavailable}, {&pgconn.PgError{Code: "57P01"}, database.ErrUnavailable}, {&pgconn.PgError{Code: "53300"}, database.ErrUnavailable}, {&pgconn.PgError{Code: "42601", Message: "secret"}, database.ErrQuery},
	} {
		e := SafeError(tc.in)
		if !errors.Is(e, tc.want) {
			t.Fatal(e, tc.want)
		}
		if e != nil && strings.Contains(e.Error(), "secret") {
			t.Fatal("leak", e)
		}
		var classified *Error
		if errors.As(e, &classified) && classified.SQLState == "" {
			t.Fatal("classification lost")
		}
	}
}
