package orm

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestBoundariesAndSanitization(t *testing.T) {
	ctx := t.Context()
	if _, e := New(Options{}); !errors.Is(e, auth.ErrConfiguration) {
		t.Fatal(e)
	}
	db, m, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var logs bytes.Buffer
	s, e := New(Options{Dialect: "postgres", DB: db, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	if e != nil {
		t.Fatal(e)
	}
	for _, original := range []error{&pgconn.PgError{Code: "23505", Message: "password-hash-secret"}, &pgconn.PgError{Code: "40001", Detail: "password-hash-secret"}, &pgconn.PgError{Code: "40P01", Hint: "password-hash-secret"}, errors.New("password-hash-secret"), context.Canceled, context.DeadlineExceeded, sql.ErrNoRows} {
		got := s.failure(ctx, original)
		if strings.Contains(got.Error(), "secret") {
			t.Fatal("error leaked")
		}
		if original == context.Canceled && !errors.Is(got, context.Canceled) {
			t.Fatal(got)
		}
		var pgerr *pgconn.PgError
		if errors.As(got, &pgerr) {
			t.Fatal("raw PG error exposed")
		}
	}
	if strings.Contains(logs.String(), "secret") {
		t.Fatal("log leaked")
	}
	for _, e := range []error{auth.ErrDisabled, auth.ErrCredentials, auth.ErrConflict, auth.ErrLastMethod, auth.ErrToken, auth.ErrProvisioning, auth.ErrConfiguration, auth.ErrUnknownIdentity} {
		if s.failure(ctx, e) != e {
			t.Fatal(e)
		}
	}
	if s.failure(ctx, nil) != nil {
		t.Fatal("nil changed")
	}
	if _, e = s.User(ctx, "bad"); !errors.Is(e, auth.ErrUnknownIdentity) {
		t.Fatal(e)
	}
	if _, e = s.Find(ctx, auth.Key{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	if _, e = s.Profile(ctx, auth.Key{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	if _, e = s.Provision(ctx, auth.Claims{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	if _, e = s.Provision(ctx, auth.Claims{Key: auth.Key{Provider: "local", Issuer: "local", Subject: "id"}}); !errors.Is(e, auth.ErrProvisioning) {
		t.Fatal(e)
	}
	if e = s.Sync(ctx, "bad", auth.Claims{}, time.Now()); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	c := auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "issuer", Subject: "subject"}}
	for _, at := range []time.Time{{}, time.Now().Add(time.Hour), time.Now().Add(-time.Hour)} {
		if e = s.Sync(ctx, "bad", c, at); !errors.Is(e, auth.ErrCredentials) {
			t.Fatal(e)
		}
	}
	if e = s.Link(ctx, auth.SessionRecord{}, auth.Claims{}, time.Now()); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	if e = s.Unlink(ctx, auth.SessionRecord{}, auth.Key{}); !errors.Is(e, auth.ErrToken) {
		t.Fatal(e)
	}
	if _, e = s.CreateLocal(ctx, "", "plaintext"); !errors.Is(e, auth.ErrConfiguration) {
		t.Fatal(e)
	}
	if e = s.SetLocal(ctx, auth.SessionRecord{}, "login", "plaintext"); !errors.Is(e, auth.ErrConfiguration) {
		t.Fatal(e)
	}
	if e = s.UpgradeHash(ctx, "bad", "plaintext", "plaintext"); !errors.Is(e, auth.ErrConfiguration) {
		t.Fatal(e)
	}
	if _, _, e = s.Credential(ctx, ""); !errors.Is(e, auth.ErrUnknownIdentity) {
		t.Fatal(e)
	}
	for _, limit := range []int{0, 10001} {
		if _, e = s.CleanupAuthentications(ctx, limit); !errors.Is(e, auth.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	// A failed BEGIN must not execute a callback, commit or expose credentials.
	m.ExpectBegin().WillReturnError(errors.New("connection-secret"))
	called := false
	e = s.transaction(ctx, func(*models.Tx) error { called = true; return nil })
	if called || !errors.Is(e, auth.ErrUnavailable) || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	// Cancellation/rollback and uncertain commit are distinct failures; no retries.
	m.ExpectBegin()
	m.ExpectRollback()
	if e = s.transaction(ctx, func(*models.Tx) error { return auth.ErrDisabled }); !errors.Is(e, auth.ErrDisabled) {
		t.Fatal(e)
	}
	m.ExpectBegin()
	m.ExpectCommit().WillReturnError(errors.New("commit-secret"))
	if e = s.transaction(ctx, func(*models.Tx) error { return nil }); !errors.Is(e, auth.ErrUnavailable) {
		t.Fatal(e)
	}
	if e = m.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
func TestInvalidHashBounds(t *testing.T) {
	for _, h := range []string{"", "plaintext", strings.Repeat("x", 513), "$argon2id$v=19$m=4294967295,t=2,p=1$c2FsdA$a2V5"} {
		if validHash(h) {
			t.Fatal("accepted invalid hash")
		}
	}
	for _, login := range []string{"", strings.Repeat("x", 513), "x\x00", "x\r", "x\n"} {
		if validLogin(login) {
			t.Fatal("invalid login")
		}
	}
}
