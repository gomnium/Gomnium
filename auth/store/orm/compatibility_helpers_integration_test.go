//go:build integration

package orm_test

import (
	"database/sql"
	"errors"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/database"
	pg "github.com/gomnium/gomnium/database/postgres"
	"github.com/google/uuid"
	"testing"
	"time"
)

func ok(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func want(t *testing.T, e, target error) {
	t.Helper()
	if !errors.Is(e, target) {
		t.Fatalf("got %v, want %v", e, target)
	}
}
func claims(subject string) auth.Claims {
	return auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "https://issuer.example", Subject: subject}, Profile: auth.Profile{Email: "same@example.test", EmailVerified: true}}
}
func open(t *testing.T, url string) *sql.DB {
	t.Helper()
	db, e := database.New("postgres", pg.Options{URL: url, MaxOpenConns: 4, ApplicationName: "gomnium-integration"})
	ok(t, e)
	t.Cleanup(func() { _ = db.Close() })
	ok(t, db.PingContext(t.Context()))
	return db
}

// seedExistingAccount represents rows from the deployed pre-ORM schema without
// retaining an alternative UserStore implementation. It writes fixture data only
// into this test's disposable database, before any ORM account operation.
func seedExistingAccount(t *testing.T, db *sql.DB, c auth.Claims, login, hash string) (auth.User, auth.SessionRecord, uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	id, identityID, credentialRevision := uuid.New(), uuid.New(), uuid.New()
	if c.Key.Provider == "local" {
		c.Key.Issuer = "local"
		c.Key.Subject = id.String()
	}
	at := time.Now()
	tx, err := db.BeginTx(ctx, nil)
	ok(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_users(id,status,session_version) VALUES($1,'enabled',7)`, id)
	ok(t, err)
	if login != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_local_credentials(user_id,login_identifier,password_hash,revision) VALUES($1,$2,$3,$4)`, id, login, hash, credentialRevision)
		ok(t, err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_identities(id,user_id,provider,issuer,subject,revision,provider_email,provider_email_verified,display_name,last_authenticated_at) VALUES($1,$2,$3,$4,$5,3,$6,$7,$8,$9)`, identityID, id, c.Key.Provider, c.Key.Issuer, c.Key.Subject, c.Profile.Email, c.Profile.EmailVerified, c.Profile.DisplayName, at.UTC())
	ok(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_identities(id,user_id,provider,issuer,subject,active,revision) VALUES($1,$2,'oidc','https://previous.example',$3,false,11)`, uuid.New(), id, id.String())
	ok(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_authentications(identity_id,authenticated_at,user_id,identity_revision,session_version) VALUES($1,$2,$3,3,7)`, identityID, at.UnixNano(), id)
	ok(t, err)
	ok(t, tx.Commit())
	return auth.User{ID: id.String()}, auth.SessionRecord{UserID: id.String(), Key: c.Key, AuthenticatedAt: at}, credentialRevision
}
