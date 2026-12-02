//go:build integration

package orm_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/local"
	store "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	pg "github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func is(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

// Frozen-layout SQL fixture rows precede ORM account access. Independent ORM
// store instances then alternate operations on the unchanged deployed history.
func TestORMExistingAccountsAndReceiptContinuity(t *testing.T) {
	ctx := t.Context()
	url := fixture.Start(t)
	db, err := pg.New(pg.Options{URL: url})
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })
	other, err := pg.New(pg.Options{URL: url + "&search_path=pg_catalog"})
	must(t, err)
	t.Cleanup(func() { _ = other.Close() })
	history, err := store.Migrations(db)
	must(t, err)
	_, err = history.Up(ctx)
	must(t, err)
	previous, err := store.New(store.Options{DB: db, Dialect: "postgres"})
	must(t, err)
	passwords, err := local.New(local.Options{Store: previous})
	must(t, err)
	hash, err := passwords.Hash(ctx, "original long password")
	must(t, err)
	u, originalReceipt, originalRevision := seedExistingAccount(t, db, auth.Claims{Key: auth.Key{Provider: "local"}}, "OriginalLogin", hash)
	service, err := auth.NewService(auth.Options{Store: previous})
	must(t, err)
	principal, err := service.Resume(ctx, originalReceipt)
	must(t, err)

	current, err := store.New(store.Options{DB: other, Dialect: "postgres"})
	must(t, err)
	must(t, current.ValidateSession(ctx, principal.Session()))
	read, preserved, revision, err := current.VersionedCredential(ctx, "OriginalLogin")
	must(t, err)
	if read.ID != u.ID || preserved != hash || revision != originalRevision.String() {
		t.Fatal("existing UUID/credential changed")
	}
	c, err := models.NewClient(other, "postgres")
	must(t, err)
	defer c.Close()
	entity, err := c.QueryUser().Where(query.Eq("ID", uuid.MustParse(u.ID))).First(ctx)
	must(t, err)
	entity.ContactEmail = "application@example.test"
	must(t, entity.Update(ctx, c))

	external := auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "https://issuer.example", Subject: "immutable-subject"}, Profile: auth.Profile{Email: "before@example.test", EmailVerified: true}}
	must(t, current.Link(ctx, principal.Session(), external, time.Now()))
	at := time.Now()
	must(t, current.Sync(ctx, u.ID, external, at))
	proof := auth.SessionRecord{UserID: u.ID, Key: external.Key, AuthenticatedAt: at}
	must(t, previous.ValidateSession(ctx, proof))
	// A replay must roll back the preceding facade profile mutation as well.
	external.Profile.Email = "should-rollback@example.test"
	is(t, current.Sync(ctx, u.ID, external, at), auth.ErrCredentials)
	profile, err := previous.Profile(ctx, external.Key)
	must(t, err)
	if profile.Email != "before@example.test" {
		t.Fatal("receipt failure committed profile mutation")
	}
	external.Profile.Email = "after@example.test"
	must(t, current.Sync(ctx, u.ID, external, time.Now()))
	found, err := previous.Find(ctx, external.Key)
	must(t, err)
	if found.ID != u.ID {
		t.Fatal("email changed owner")
	}
	entity, err = c.QueryUser().Where(query.Eq("ID", entity.ID)).First(ctx)
	must(t, err)
	if entity.ContactEmail != "application@example.test" {
		t.Fatal("provider changed application contact")
	}

	// Replacing credentials through ORM invalidates both independently connected stores'
	// authority, while preserving UUID, history and the receipt rows themselves.
	replacement, err := passwords.Hash(ctx, "replacement long password")
	must(t, err)
	must(t, current.SetLocal(ctx, proof, "ReplacementLogin", replacement))
	is(t, previous.ValidateSession(ctx, principal.Session()), auth.ErrCredentials)
	is(t, current.ValidateSession(ctx, proof), auth.ErrCredentials)
	principal, err = service.Authenticate(ctx, passwords, auth.Credentials{Identifier: "ReplacementLogin", Password: "replacement long password"})
	must(t, err)
	must(t, current.ValidateSession(ctx, principal.Session()))
	must(t, current.RevokeSessions(ctx, u.ID))
	is(t, previous.ValidateSession(ctx, principal.Session()), auth.ErrCredentials)
	owner, newHash, newRevision, err := previous.VersionedCredential(ctx, "ReplacementLogin")
	must(t, err)
	if owner.ID != u.ID || newHash != replacement || newRevision == revision {
		t.Fatal("credential replacement continuity failed")
	}
	tombstone, err := c.QueryIdentity().Where(query.Eq("UserID", entity.ID), query.Eq("Issuer", "https://previous.example")).First(ctx)
	must(t, err)
	if tombstone.Active || tombstone.Revision != 11 || tombstone.Subject != u.ID {
		t.Fatal("preexisting identity tombstone changed")
	}
	entity, err = c.QueryUser().Where(query.Eq("ID", entity.ID)).First(ctx)
	must(t, err)
	if entity.SessionVersion != 9 {
		t.Fatal("preexisting account revision was reset")
	}
	var receipts int
	must(t, db.QueryRowContext(ctx, `SELECT count(*) FROM public.gomnium_auth_authentications WHERE user_id=$1`, u.ID).Scan(&receipts))
	if receipts < 3 {
		t.Fatal("existing receipts were removed")
	}
	must(t, history.Validate())
	version, err := history.GetDBVersion(ctx)
	must(t, err)
	if version != 1 {
		t.Fatal("migration history changed")
	}

	// Facade and explicit SQL rollback use one actual Ent-backed transaction.
	rollback := errors.New("rollback requested")
	temporary := models.User{}
	err = c.WithTx(ctx, nil, func(tx *models.Client) error {
		if err := temporary.Create(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE public.gomnium_auth_users SET display_name=$2 WHERE id=$1`, temporary.ID, "rolled back"); err != nil {
			return err
		}
		return rollback
	})
	is(t, err, rollback)
	_, err = c.QueryUser().Where(query.Eq("ID", temporary.ID)).First(ctx)
	is(t, err, query.ErrNotFound)
	// Canceled ORM operations cannot become committed identities.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = current.Provision(canceled, auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: external.Key.Issuer, Subject: "canceled"}})
	is(t, err, context.Canceled)
}
