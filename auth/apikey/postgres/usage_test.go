package postgres

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	"github.com/gomnium/gomnium/router"
	"github.com/google/uuid"
)

func TestQuotaWindows(t *testing.T) {
	route := router.Route{Access: router.Secure, Method: "GET", Pattern: "/jobs/{id}", Name: "jobs.read"}
	now := time.Date(2026, 1, 1, 12, 24, 17, 100000000, time.UTC)
	window := now.Truncate(time.Minute)
	next := window.Add(time.Minute)
	for _, tc := range []struct {
		name       string
		start, now time.Time
		used       int
		limited    bool
	}{
		{"final permitted request", window, now, 1, false},
		{"at limit", window, now, 2, true},
		{"next window", window, next, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, m, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			s := &Store{db: db}
			token, digest, err := apikey.Generate()
			if err != nil {
				t.Fatal(err)
			}
			user, identity := uuid.New(), uuid.New()
			m.ExpectBegin()
			m.ExpectQuery("SELECT a.user_id,a.identity_id").WithArgs(digest[:], apikey.Provider, apikey.Issuer).WillReturnRows(
				sqlmock.NewRows([]string{"u", "i", "limit", "used", "window", "expires"}).AddRow(user, identity, 2, tc.used, tc.start, tc.now.Add(time.Hour)))
			m.ExpectQuery("SELECT clock_timestamp").WillReturnRows(sqlmock.NewRows([]string{"now"}).AddRow(tc.now))
			flag := 0
			if tc.limited {
				flag = 1
			} else {
				used := tc.used + 1
				if !tc.start.Equal(tc.now.Truncate(time.Minute)) {
					used = 1
				}
				m.ExpectExec("UPDATE public.gomnium_auth_api_accounts").WithArgs(user, used, tc.now.Truncate(time.Minute), tc.now).WillReturnResult(sqlmock.NewResult(0, 1))
				m.ExpectQuery("SELECT a.authenticated_at").WithArgs(identity, user, tc.now).WillReturnRows(sqlmock.NewRows([]string{"stamp"}).AddRow(now.UnixNano()))
			}
			m.ExpectExec("INSERT INTO public.gomnium_auth_api_usage").WithArgs(user, tc.now, "GET", "/jobs/{id}", "jobs.read", flag).WillReturnResult(sqlmock.NewResult(0, 1))
			m.ExpectCommit()
			rec, err := s.Admit(t.Context(), token, route)
			var limited apikey.Limited
			if tc.limited {
				if !errors.As(err, &limited) || limited.RetryAfter != 43 || rec.UserID != "" {
					t.Fatal("incorrect limited response", err)
				}
			} else if err != nil || rec.Key.Provider != apikey.Provider || rec.UserID != user.String() {
				t.Fatal("missing service receipt", err)
			}
			if err = m.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestUnknownKeyCreatesNoMetrics(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Store{db: db}
	token, _, err := apikey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	m.ExpectBegin()
	m.ExpectQuery("SELECT a.user_id,a.identity_id").WillReturnError(sql.ErrNoRows)
	m.ExpectRollback()
	_, err = s.Admit(t.Context(), token, router.Route{Access: router.Secure, Method: "GET", Pattern: "/items"})
	if !errors.Is(err, auth.ErrCredentials) {
		t.Fatal(err)
	}
	if err = m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
