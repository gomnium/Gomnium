package postgres

import (
	"bytes"
	"database/sql"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/database"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestPersistenceBoundary(t *testing.T) {
	if _, e := New(Options{}); !errors.Is(e, auth.ErrConfiguration) {
		t.Fatal(e)
	}
	db, m, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var logs bytes.Buffer
	s, e := New(Options{DB: db, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Migrations(db); e != nil {
		t.Fatal(e)
	}
	if _, e = Migrations(nil); !errors.Is(e, database.ErrConfiguration) {
		t.Fatal(e)
	}
	// Upstream SQL remains upstream-owned; these checks concern adapter behavior,
	// secret removal, absence and explicit bounded cleanup only.
	m.ExpectQuery("SELECT data").WithArgs("token").WillReturnError(sql.ErrNoRows)
	if b, ok, e := s.Find("token"); e != nil || ok || b != nil {
		t.Fatal(ok, e)
	}
	m.ExpectQuery("SELECT data").WillReturnError(errors.New("session-token-secret"))
	if _, _, e = s.Find("token"); e == nil || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	m.ExpectExec("INSERT INTO").WillReturnError(errors.New("token-secret"))
	if e = s.Commit("token", []byte("data"), time.Now()); e == nil || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	m.ExpectExec("DELETE FROM").WillReturnError(errors.New("token-secret"))
	if e = s.Delete("token"); e == nil || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	for _, limit := range []int{0, 10001} {
		if _, e = s.Cleanup(t.Context(), limit); !errors.Is(e, auth.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	m.ExpectExec("DELETE FROM").WithArgs(10).WillReturnResult(sqlmock.NewResult(0, 3))
	if n, e := s.Cleanup(t.Context(), 10); e != nil || n != 3 {
		t.Fatal(n, e)
	}
	m.ExpectExec("DELETE FROM").WillReturnError(errors.New("secret"))
	if _, e = s.Cleanup(t.Context(), 10); e == nil || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	m.ExpectExec("DELETE FROM").WillReturnResult(sqlmock.NewErrorResult(errors.New("secret")))
	if _, e = s.Cleanup(t.Context(), 10); e == nil || strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	if strings.Contains(logs.String(), "secret") || !strings.Contains(logs.String(), "session_store_failed") {
		t.Fatal("unsafe or missing failure diagnostics")
	}
	if e = m.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
