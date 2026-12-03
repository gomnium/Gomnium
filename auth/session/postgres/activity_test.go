package postgres

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
)

func TestSessionIndexUsesPersistedBrowserRecord(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	codec := scs.GobCodec{}
	store, err := New(Options{DB: db, ActivityCodec: codec})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	expiry := now.Add(time.Hour)
	user := uuid.NewString()
	for _, tc := range []struct {
		name, user, provider, issuer, subject, browser string
		at                                             int64
	}{
		{"signed in", user, "local", "local", user, "Firefox", now.UnixNano()},
		{"anonymous", "", "", "", "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := codec.Encode(expiry, map[string]any{"auth_user": tc.user, "auth_provider": tc.provider, "auth_issuer": tc.issuer, "auth_subject": tc.subject, "auth_at": tc.at, "auth_browser": tc.browser})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectExec("INSERT INTO public.gomnium_auth_sessions").WithArgs("opaque", data, expiry, tc.user, tc.provider, tc.issuer, tc.subject, tc.at, tc.browser).WillReturnResult(sqlmock.NewResult(0, 1))
			if err := store.Commit("opaque", data, expiry); err != nil {
				t.Fatal(err)
			}
		})
	}
	if err := store.Commit("opaque", []byte("invalid"), expiry); err == nil {
		t.Fatal("invalid codec output was indexed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
