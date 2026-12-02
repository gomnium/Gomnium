package orm

import (
	"bytes"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alexedwards/argon2id"
	"github.com/gomnium/gomnium/auth"
	"github.com/jackc/pgx/v5/pgconn"
)

// Fault injection tests only fail-closed/rollback/error boundaries. They do not
// establish PostgreSQL ownership, locking, uniqueness or transaction semantics.
func TestPersistenceFailuresFailClosed(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	c := auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "issuer", Subject: "subject"}}
	a := auth.SessionRecord{UserID: id, Key: c.Key, AuthenticatedAt: time.Now()}
	h, e := argon2id.CreateHash("a long fixture password", &argon2id.Params{Memory: 19456, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32})
	if e != nil {
		t.Fatal(e)
	}
	failure := &pgconn.PgError{Code: "08006", Message: "password-hash-token-secret", Detail: "unsafe SQL detail"}
	user := func(m sqlmock.Sqlmock) {
		m.ExpectQuery("SELECT.*FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
		m.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "session_version"}).AddRow(id, "enabled", 1))
	}
	receipt := func(m sqlmock.Sqlmock) {
		user(m)
		m.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	}
	cases := []struct {
		name  string
		setup func(sqlmock.Sqlmock)
		run   func(*Store) error
	}{
		{"user lookup", func(m sqlmock.Sqlmock) { m.ExpectQuery("SELECT").WillReturnError(failure) }, func(s *Store) error { _, e := s.User(t.Context(), id); return e }},
		{"identity lookup", func(m sqlmock.Sqlmock) { m.ExpectQuery("SELECT").WillReturnError(failure) }, func(s *Store) error { _, e := s.Find(t.Context(), c.Key); return e }},
		{"profile lookup", func(m sqlmock.Sqlmock) { m.ExpectQuery("SELECT").WillReturnError(failure) }, func(s *Store) error { _, e := s.Profile(t.Context(), c.Key); return e }},
		{"credential lookup", func(m sqlmock.Sqlmock) { m.ExpectQuery("SELECT").WillReturnError(failure) }, func(s *Store) error { _, _, e := s.Credential(t.Context(), "login"); return e }},
		{"provision account insert", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(`INSERT INTO "public"."gomnium_auth_users"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { _, e := s.Provision(t.Context(), c); return e }},
		{"local account insert", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(`INSERT INTO "public"."gomnium_auth_users"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { _, e := s.CreateLocal(t.Context(), "login", h); return e }},
		{"local credential insert", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			m.ExpectExec(`INSERT INTO "public"."gomnium_auth_users"`).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectQuery("SELECT.*gomnium_auth_local_credentials").WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
			m.ExpectExec(`INSERT INTO "public"."gomnium_auth_local_credentials"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { _, e := s.CreateLocal(t.Context(), "login", h); return e }},
		{"profile sync before receipt", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			user(m)
			m.ExpectQuery("SELECT.*gomnium_auth_identities").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
			m.ExpectExec(`UPDATE "public"."gomnium_auth_identities"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.Sync(t.Context(), id, c, time.Now()) }},
		{"receipt insert after profile update", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			user(m)
			m.ExpectQuery("SELECT.*gomnium_auth_identities").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
			m.ExpectExec(`UPDATE "public"."gomnium_auth_identities"`).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectQuery("SELECT.*gomnium_auth_identities").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
			m.ExpectExec("INSERT INTO public.gomnium_auth_authentications").WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.Sync(t.Context(), id, c, time.Now()) }},
		{"identity linking insert", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			receipt(m)
			m.ExpectQuery(`INSERT INTO "public"."gomnium_auth_identities"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.Link(t.Context(), a, c, time.Now()) }},
		{"unlink ownership read", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			receipt(m)
			m.ExpectQuery("SELECT").WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.Unlink(t.Context(), a, c.Key) }},
		{"unlink remaining methods read", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			receipt(m)
			m.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
			m.ExpectQuery("SELECT COUNT").WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.Unlink(t.Context(), a, c.Key) }},
		{"unlink local credential deletion", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			receipt(m)
			m.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
			m.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
			m.ExpectQuery("SELECT.*gomnium_auth_local_credentials").WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(id))
			m.ExpectExec(`DELETE FROM "public"."gomnium_auth_local_credentials"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error {
			return s.Unlink(t.Context(), a, auth.Key{Provider: "local", Issuer: "local", Subject: id})
		}},
		{"credential replacement", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			receipt(m)
			m.ExpectQuery("SELECT.*gomnium_auth_local_credentials").WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
			m.ExpectExec(`INSERT INTO "public"."gomnium_auth_local_credentials"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.SetLocal(t.Context(), a, "login", h) }},
		{"local identity read after credential write", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			receipt(m)
			m.ExpectQuery("SELECT.*gomnium_auth_local_credentials").WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
			m.ExpectExec(`INSERT INTO "public"."gomnium_auth_local_credentials"`).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectQuery("SELECT").WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.SetLocal(t.Context(), a, "login", h) }},
		{"rehash update", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			user(m)
			m.ExpectExec(`UPDATE "public"."gomnium_auth_local_credentials"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.UpgradeHash(t.Context(), id, h, h) }},
		{"revocation update", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			user(m)
			m.ExpectExec(`UPDATE "public"."gomnium_auth_users"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.RevokeSessions(t.Context(), id) }},
		{"status update", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			user(m)
			m.ExpectExec(`UPDATE "public"."gomnium_auth_users"`).WillReturnError(failure)
			m.ExpectRollback()
		}, func(s *Store) error { return s.SetDisabled(t.Context(), id, true) }},
		{"receipt cleanup", func(m sqlmock.Sqlmock) {
			m.ExpectExec("DELETE FROM public.gomnium_auth_authentications").WillReturnError(failure)
		}, func(s *Store) error { _, e := s.CleanupAuthentications(t.Context(), 10); return e }},
		{"receipt cleanup acknowledgement", func(m sqlmock.Sqlmock) {
			m.ExpectExec("DELETE FROM public.gomnium_auth_authentications").WillReturnResult(sqlmock.NewErrorResult(failure))
		}, func(s *Store) error { _, e := s.CleanupAuthentications(t.Context(), 10); return e }},
	}
	// No failed authorization read may be followed by any mutation or retry.
	for name, run := range map[string]func(*Store) error{
		"link":     func(s *Store) error { return s.Link(t.Context(), a, c, time.Now()) },
		"unlink":   func(s *Store) error { return s.Unlink(t.Context(), a, c.Key) },
		"password": func(s *Store) error { return s.SetLocal(t.Context(), a, "login", h) },
		"session":  func(s *Store) error { return s.ValidateSession(t.Context(), a) },
	} {
		cases = append(cases, struct {
			name  string
			setup func(sqlmock.Sqlmock)
			run   func(*Store) error
		}{name + " actor read", func(m sqlmock.Sqlmock) {
			m.ExpectBegin()
			user(m)
			m.ExpectQuery("SELECT EXISTS").WillReturnError(failure)
			m.ExpectRollback()
		}, run})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
			tc.setup(m)
			e = tc.run(s)
			if !errors.Is(e, auth.ErrUnavailable) || strings.Contains(e.Error(), "secret") || strings.Contains(logs.String(), "secret") {
				t.Fatal("unsafe failure boundary", e)
			}
			var native *pgconn.PgError
			if errors.As(e, &native) {
				t.Fatal("native error escaped")
			}
			if e = m.ExpectationsWereMet(); e != nil {
				t.Fatal(e)
			}
		})
	}
	// sql.ErrNoRows is an unknown identity rather than an availability failure.
	db, m, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s, _ := New(Options{Dialect: "postgres", DB: db})
	m.ExpectQuery("SELECT").WillReturnError(sql.ErrNoRows)
	if u, h, e := s.Credential(t.Context(), "unknown"); !errors.Is(e, auth.ErrUnknownIdentity) || u.ID != "" || h != "" {
		t.Fatal("unknown credential leaked data", e)
	}
	if e = m.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
