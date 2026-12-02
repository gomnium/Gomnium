//go:build integration

package orm_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	store "github.com/gomnium/gomnium/auth/store/orm"
	models "github.com/gomnium/gomnium/auth/store/orm/models"
	native "github.com/gomnium/gomnium/auth/store/orm/models/ent"
	migrations "github.com/gomnium/gomnium/database/migrate"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// Verify the final ORM graph against freshly compiled DDL and the immutable
// deployed Atlas history, with SQL-seeded preexisting account/receipt continuity.
func TestORMPostgresCompatibility(t *testing.T) {
	ctx := t.Context()
	url := fixture.Start(t)
	existing := open(t, url)
	history, err := store.Migrations(existing)
	ok(t, err)
	_, err = history.Up(ctx)
	ok(t, err)
	accounts, err := store.New(store.Options{DB: existing, Dialect: "postgres"})
	ok(t, err)
	preserved, proof, _ := seedExistingAccount(t, existing, claims("preserved-before-orm"), "", "")

	fresh := open(t, fixture.SeparateDatabase(t, url))
	dir := testDirectory(t, map[string]string{"00001_candidate.sql": string(candidateDDL(t))})
	reference, err := migrations.New(fresh, dir, "candidate_schema_revisions", "gomnium_auth_users", "gomnium_auth_identities", "gomnium_auth_local_credentials", "gomnium_auth_authentications")
	ok(t, err)
	_, err = reference.Up(ctx)
	ok(t, err)
	// Record the existing history only after its verified baseline comparison
	// proves the freshly executed candidate DDL matches the migrated database.
	compatibleHistory, err := store.Migrations(fresh)
	ok(t, err)
	ok(t, compatibleHistory.Baseline(ctx, existing))
	// Atlas compares inspected PostgreSQL columns, constraints, defaults, indexes,
	// collations and key semantics; histories and application data are not reset.
	ok(t, history.Check(ctx, fresh))
	ok(t, accounts.ValidateSession(ctx, proof))

	for name, db := range map[string]*sql.DB{"existing_history": existing, "fresh_candidate": fresh} {
		t.Run(name, func(t *testing.T) {
			c, err := models.NewClient(db, dialect.Postgres)
			ok(t, err)
			u := models.User{DisplayName: "original contact", ContactEmail: "application@example.test"}
			ok(t, u.Create(ctx, c))
			credential := models.Credential{ID: u.ID, LoginIdentifier: "ExactLogin", PasswordHash: "shape-only-encoded-hash", Revision: uuid.New()}
			ok(t, credential.Create(ctx, c))
			i := models.Identity{UserID: u.ID, Provider: "local", Issuer: "local", Subject: u.ID.String()}
			ok(t, i.Create(ctx, c))
			external := models.Identity{UserID: u.ID, Provider: "oidc", Issuer: "https://issuer.example", Subject: "external", ProviderEmail: "before@example.test"}
			ok(t, external.Create(ctx, c))
			loaded, err := c.QueryUser().Where(orm.Eq("ID", u.ID)).With(orm.With("Credential", orm.With("User")), orm.With("Identities")).First(ctx)
			ok(t, err)
			if len(loaded.Identities) != 2 || loaded.Credential == nil || loaded.Credential.ID != u.ID || loaded.Credential.User == nil || loaded.Credential.User.ID != u.ID || loaded.Credential.PasswordHash != credential.PasswordHash || loaded.Credential.Revision != credential.Revision {
				t.Fatal("shared credential key, revision or relationships lost")
			}
			external.ProviderEmail = "after@example.test"
			ok(t, external.Update(ctx, c))
			// Zero-value updates and partial snapshots must not reset other columns.
			partial, err := c.QueryUser().Select("DisplayName").Where(orm.Eq("ID", u.ID)).First(ctx)
			ok(t, err)
			partial.DisplayName = ""
			ok(t, partial.Update(ctx, c))
			reloaded, err := c.QueryUser().Where(orm.Eq("ID", u.ID)).First(ctx)
			ok(t, err)
			if reloaded.DisplayName != "" || reloaded.ContactEmail != u.ContactEmail || reloaded.Status != "enabled" {
				t.Fatal("partial zero update changed unrelated account state")
			}
			external.Active = false
			ok(t, external.Update(ctx, c))
			duplicate := models.Identity{UserID: u.ID, Provider: external.Provider, Issuer: external.Issuer, Subject: external.Subject}
			if err := duplicate.Create(ctx, c); !native.IsConstraintError(err) {
				t.Fatal("tombstone uniqueness lost", err)
			}
			orphan := models.Identity{UserID: uuid.New(), Provider: "oidc", Issuer: external.Issuer, Subject: "orphan"}
			if err := orphan.Create(ctx, c); !native.IsConstraintError(err) {
				t.Fatal("required FK lost", err)
			}
			duplicateCredential := credential
			duplicateCredential.ID = uuid.New()
			if err := duplicateCredential.Create(ctx, c); !native.IsConstraintError(err) {
				t.Fatal("credential FK/uniqueness lost", err)
			}
			protected, err := c.QueryUser().Where(orm.Eq("ID", u.ID)).With(orm.With("Identities")).First(ctx)
			ok(t, err)
			if len(protected.Identities) != 2 {
				t.Fatal("expected both identities before restricted deletion")
			}
			err = u.Delete(ctx, c)
			var restriction *pgconn.PgError
			// PostgreSQL reports RESTRICT as 23001, which Ent may return without
			// wrapping it in its own ConstraintError. Check the database cause.
			if !errors.As(err, &restriction) || restriction.Code != "23001" || restriction.ConstraintName != "gomnium_auth_identities_user_id_fkey" {
				t.Fatal("expected identity FK restrict_violation (23001)", err)
			}
			retained, err := c.QueryUser().Where(orm.Eq("ID", u.ID)).With(orm.With("Identities")).First(ctx)
			ok(t, err)
			sameTime := func(a, b *time.Time) bool {
				if a == nil || b == nil {
					return a == nil && b == nil
				}
				return a.Equal(*b)
			}
			if retained.ID != protected.ID || retained.Status != protected.Status ||
				retained.DisplayName != protected.DisplayName || retained.ContactEmail != protected.ContactEmail ||
				retained.SessionVersion != protected.SessionVersion || !retained.CreatedAt.Equal(protected.CreatedAt) ||
				!retained.UpdatedAt.Equal(protected.UpdatedAt) || !sameTime(retained.DisabledAt, protected.DisabledAt) {
				t.Fatal("restricted deletion changed the protected user")
			}
			identities := make(map[uuid.UUID]*models.Identity, len(retained.Identities))
			for _, identity := range retained.Identities {
				identities[identity.ID] = identity
			}
			if len(retained.Identities) != len(protected.Identities) || len(identities) != len(protected.Identities) {
				t.Fatal("restricted deletion changed the protected identity set")
			}
			for _, before := range protected.Identities {
				after, exists := identities[before.ID]
				if !exists || after.UserID != before.UserID || after.Provider != before.Provider ||
					after.Issuer != before.Issuer || after.Subject != before.Subject ||
					after.Active != before.Active || after.Revision != before.Revision ||
					after.ProviderEmail != before.ProviderEmail || after.ProviderEmailVerified != before.ProviderEmailVerified ||
					after.DisplayName != before.DisplayName || !after.LinkedAt.Equal(before.LinkedAt) ||
					!sameTime(after.LastAuthenticatedAt, before.LastAuthenticatedAt) {
					t.Fatal("restricted deletion changed a protected identity")
				}
			}
			// Facade writes and narrow SQL share one real Ent transaction.
			rollback := errors.New("rollback requested")
			temporary := models.User{DisplayName: "rolled back"}
			err = c.WithTx(ctx, nil, func(tx *models.Client) error {
				if err := temporary.Create(ctx, tx); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE public.gomnium_auth_users SET contact_email=$2 WHERE id=$1`, temporary.ID, "rollback@example.test"); err != nil {
					return err
				}
				return rollback
			})
			want(t, err, rollback)
			_, err = c.QueryUser().Where(orm.Eq("ID", temporary.ID)).First(ctx)
			want(t, err, orm.ErrNotFound)
			ok(t, c.Close())
			ok(t, db.PingContext(ctx))
		})
	}
	// Reading/writing through the candidate must retain existing UUID/receipts.
	loaded, err := accounts.Find(ctx, proof.Key)
	ok(t, err)
	if loaded.ID != preserved.ID {
		t.Fatal("existing account ID changed")
	}
	ok(t, accounts.ValidateSession(ctx, proof))
	ok(t, history.Validate())
	ok(t, history.Check(ctx, fresh))
}
