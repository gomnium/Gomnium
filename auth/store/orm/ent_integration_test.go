//go:build integration

package orm_test

import (
	"embed"
	"io/fs"
	"strings"
	"testing"
	"time"

	atlas "ariga.io/atlas/sql/migrate"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/local"
	sessions "github.com/gomnium/gomnium/auth/session/postgres"
	store "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent/identity"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent/user"
	migrations "github.com/gomnium/gomnium/database/migrate"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"github.com/google/uuid"
)

//go:embed internal/testing/legacy/*.sql
var formerGoose embed.FS

func TestEntAndAtlasIntegration(t *testing.T) {
	ctx := t.Context()
	url := fixture.Start(t)
	db := open(t, url)
	history, e := store.Migrations(db)
	ok(t, e)
	_, e = history.Up(ctx)
	ok(t, e)
	sessionHistory, e := sessions.Migrations(db)
	ok(t, e)
	_, e = sessionHistory.Up(ctx)
	ok(t, e)
	client, e := models.NewClient(db, "postgres")
	ok(t, e)
	t.Run("CRUDRelationsConstraintsAndSharedPool", func(t *testing.T) {
		owner, e := client.User.Create().SetDisplayName("application contact").Save(ctx)
		ok(t, e)
		key, e := client.Identity.Create().SetUser(owner).SetProvider("oidc").SetIssuer("issuer").SetSubject("stable").Save(ctx)
		ok(t, e)
		loaded, e := client.Identity.Query().Where(identity.IDEQ(key.ID)).WithUser().Only(ctx)
		ok(t, e)
		if loaded.Edges.User.ID != owner.ID {
			t.Fatal("relation lost")
		}
		_, e = client.Identity.Create().SetUser(owner).SetProvider("oidc").SetIssuer("issuer").SetSubject("stable").Save(ctx)
		if !ent.IsConstraintError(e) {
			t.Fatal("identity uniqueness absent", e)
		}
		_, e = client.Identity.Create().SetUserID(uuid.New()).SetProvider("oidc").SetIssuer("issuer").SetSubject("orphan").Save(ctx)
		if !ent.IsConstraintError(e) {
			t.Fatal("FK absent", e)
		}
		var name string
		ok(t, db.QueryRowContext(ctx, `SELECT display_name FROM public.gomnium_auth_users WHERE id=$1`, owner.ID).Scan(&name))
		if name != owner.DisplayName {
			t.Fatal("raw SQL did not share pool data")
		}
		tx, e := client.Tx(ctx)
		ok(t, e)
		temporary := uuid.New()
		_, e = tx.User.Create().SetID(temporary).Save(ctx)
		ok(t, e)
		_, e = tx.Client().ExecContext(ctx, `UPDATE public.gomnium_auth_users SET display_name=$2 WHERE id=$1`, temporary, "raw inside Ent transaction")
		ok(t, e)
		ok(t, tx.Rollback())
		exists, e := client.User.Query().Where(user.IDEQ(temporary)).Exist(ctx)
		ok(t, e)
		if exists {
			t.Fatal("rollback did not cover Ent/raw SQL")
		}
		credentials, e := client.Credential.Create().SetID(owner.ID).SetLoginIdentifier("relation-login").SetPasswordHash("shape-only relation fixture").SetRevision(uuid.New()).Save(ctx)
		ok(t, e)
		relation, e := client.Credential.Query().Where(func(s *entsql.Selector) { s.Where(entsql.EQ("user_id", credentials.ID)) }).WithUser().Only(ctx)
		ok(t, e)
		if relation.Edges.User.ID != owner.ID {
			t.Fatal("shared credential PK relationship failed")
		}
		sessionStore, e := sessions.New(sessions.Options{DB: db})
		ok(t, e)
		ok(t, sessionStore.Commit("shared-pool-lifecycle", []byte("persisted"), time.Now().Add(time.Hour)))
		ok(t, client.Close())
		ok(t, db.PingContext(ctx)) // Ent never owns borrowed SQL/SCS pool.
		data, found, e := sessionStore.Find("shared-pool-lifecycle")
		ok(t, e)
		if !found || string(data) != "persisted" {
			t.Fatal("closing borrowed Ent client interrupted SCS")
		}
	})
	t.Run("SchemaSnapshotMatchesVersionedHistory", func(t *testing.T) {
		reference := open(t, fixture.SeparateDatabase(t, url))
		// A synthetic reference history contains the generated desired snapshot. No
		// declarative Schema.Create is used in production or this migration test.
		desired, e := fs.ReadFile(desiredSchema, "migrate/schema.sql")
		ok(t, e)
		refDir := testDirectory(t, map[string]string{"00001_accounts.sql": string(desired)})
		ref, e := migrations.New(reference, refDir, "desired_reference", "gomnium_auth_users", "gomnium_auth_identities", "gomnium_auth_local_credentials", "gomnium_auth_authentications")
		ok(t, e)
		_, e = ref.Up(ctx)
		ok(t, e)
		// Compare using the matching history name: reference schema is independent
		// from revision metadata, so use the current owned history for drift checks.
		comparison, e := store.Migrations(reference)
		ok(t, e)
		// Populate only current Atlas revision metadata via a verified baseline.
		source := open(t, fixture.SeparateDatabase(t, url))
		sourceHistory, e := store.Migrations(source)
		ok(t, e)
		_, e = sourceHistory.Up(ctx)
		ok(t, e)
		ok(t, comparison.Baseline(ctx, source))
		ok(t, history.Check(ctx, reference))
		_, e = reference.ExecContext(ctx, `ALTER TABLE public.gomnium_auth_users ADD COLUMN unexpected_drift TEXT`)
		ok(t, e)
		want(t, history.Check(ctx, reference), migrations.ErrDrift)
	})
	t.Run("VerifiedGooseBaselinePreservesData", func(t *testing.T) {
		legacy := open(t, fixture.SeparateDatabase(t, url))
		reference := open(t, fixture.SeparateDatabase(t, url))
		for _, name := range []string{"accounts", "sessions"} {
			data, e := fs.ReadFile(formerGoose, "internal/testing/legacy/"+name+"_goose.sql")
			ok(t, e)
			up := strings.Split(string(data), "-- +goose Down")[0]
			_, e = legacy.ExecContext(ctx, up)
			ok(t, e)
		}
		// Frozen historical metadata is preserved, never used for new migrations.
		_, e = legacy.ExecContext(ctx, `CREATE TABLE public.gomnium_auth_users_version(version_id BIGINT,is_applied BOOLEAN);INSERT INTO public.gomnium_auth_users_version VALUES(1,true)`)
		ok(t, e)
		accounts, e := store.New(store.Options{DB: legacy, Dialect: "postgres"})
		ok(t, e)
		passwords, e := local.New(local.Options{Store: accounts})
		ok(t, e)
		hash, e := passwords.Hash(ctx, "a long baseline password")
		ok(t, e)
		person, e := accounts.CreateLocal(ctx, "baseline", hash)
		ok(t, e)
		service, e := auth.NewService(auth.Options{Store: accounts})
		ok(t, e)
		principal, e := service.Authenticate(ctx, passwords, auth.Credentials{Identifier: "baseline", Password: "a long baseline password"})
		ok(t, e)
		persistent, e := sessions.New(sessions.Options{DB: legacy})
		ok(t, e)
		ok(t, persistent.Commit("baseline-token", []byte("opaque-state"), time.Now().Add(time.Hour)))
		current, e := store.Migrations(legacy)
		ok(t, e)
		_, e = current.Up(ctx)
		want(t, e, migrations.ErrExistingSchema)
		ref, e := store.Migrations(reference)
		ok(t, e)
		_, e = ref.Up(ctx)
		ok(t, e)
		refSessions, e := sessions.Migrations(reference)
		ok(t, e)
		_, e = refSessions.Up(ctx)
		ok(t, e)
		ok(t, current.Baseline(ctx, reference))
		sessionHistory, e := sessions.Migrations(legacy)
		ok(t, e)
		ok(t, sessionHistory.Baseline(ctx, reference))
		_, e = current.Up(ctx)
		ok(t, e)
		owner, persisted, e := accounts.Credential(ctx, "baseline")
		ok(t, e)
		if owner.ID != person.ID || persisted != hash {
			t.Fatal("baseline changed account/credentials")
		}
		ok(t, accounts.ValidateSession(ctx, principal.Session()))
		data, found, e := persistent.Find("baseline-token")
		ok(t, e)
		if !found || string(data) != "opaque-state" {
			t.Fatal("baseline lost SCS state")
		}
		var version int
		ok(t, legacy.QueryRowContext(ctx, `SELECT version_id FROM public.gomnium_auth_users_version`).Scan(&version))
		if version != 1 {
			t.Fatal("legacy metadata changed")
		}
		// A later mismatch is rejected instead of being silently repaired or reset.
		_, e = legacy.ExecContext(ctx, `ALTER TABLE public.gomnium_auth_users DROP CONSTRAINT gomnium_auth_users_status_check`)
		ok(t, e)
		want(t, current.Check(ctx, reference), migrations.ErrDrift)
	})
}

//go:embed migrate/schema.sql
var desiredSchema embed.FS

func testDirectory(t *testing.T, files map[string]string) *atlas.MemDir {
	t.Helper()
	dir := &atlas.MemDir{}
	for name, data := range files {
		ok(t, dir.WriteFile(name, []byte(data)))
	}
	sum, e := dir.Checksum()
	ok(t, e)
	ok(t, atlas.WriteSumFile(dir, sum))
	return dir
}
