//go:build integration

package orm

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	rbacstore "github.com/gomnium/gomnium/auth/rbac/store/orm"
	authstore "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database/postgres"
	pgfixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"github.com/gomnium/gomnium/locale"
	"github.com/gomnium/gomnium/locale/store/orm/migrate"
	"github.com/gomnium/gomnium/locale/store/orm/models"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

type verified string

func (verified) Name() string { return "verified" }
func (v verified) Verify(context.Context, auth.Credentials) (auth.Claims, error) {
	return auth.Claims{Key: auth.Key{Provider: "verified", Issuer: "https://trusted.example", Subject: string(v)}}, nil
}
func open(t *testing.T, url string) *sql.DB {
	t.Helper()
	db, e := postgres.New(postgres.Options{URL: url, MaxOpenConns: 12})
	must(t, e)
	t.Cleanup(func() { _ = db.Close() })
	return db
}
func migrateDB(t *testing.T, db *sql.DB) {
	t.Helper()
	runner, e := migrate.New(db)
	must(t, e)
	versions, e := runner.Up(t.Context())
	must(t, e)
	if len(versions) != 1 {
		t.Fatal(versions)
	}
	versions, e = runner.Up(t.Context())
	must(t, e)
	if len(versions) != 0 {
		t.Fatal("migration not idempotent")
	}
}

func TestPostgresLocalePersistencePublicationAndCrossInstance(t *testing.T) {
	ctx := t.Context()
	url := pgfixture.Start(t)
	db := open(t, url)
	migrateDB(t, db)
	reference := open(t, pgfixture.SeparateDatabase(t, url))
	migrateDB(t, reference)
	runner, e := migrate.New(db)
	must(t, e)
	must(t, runner.Check(ctx, reference))
	ar, e := authstore.Migrations(db)
	must(t, e)
	_, e = ar.Up(ctx)
	must(t, e)
	rr, e := rbacstore.Migrations(db)
	must(t, e)
	_, e = rr.Up(ctx)
	must(t, e)
	users, e := authstore.New(authstore.Options{DB: db, Dialect: "postgres"})
	must(t, e)
	authentication, e := auth.NewService(auth.Options{Store: users, Provision: auth.AutomaticProvisioning})
	must(t, e)
	operator, e := authentication.Authenticate(ctx, verified("operator"), auth.Credentials{})
	must(t, e)
	editor, e := authentication.Authenticate(ctx, verified("editor"), auth.Credentials{})
	must(t, e)
	policies, e := rbacstore.New(rbacstore.Options{DB: db, Dialect: "postgres", ManagementPermission: "policy:manage"})
	must(t, e)
	role, e := policies.Bootstrap(ctx, uuid.MustParse(operator.User().ID), rbac.RoleInput{Key: "operators", Name: "Operators"})
	must(t, e)
	authorizer, e := rbac.New(policies)
	must(t, e)
	permissions := locale.Permissions{Read: "locale:read", Languages: "locale:languages", Sync: "locale:sync", Edit: "locale:edit", Review: "locale:review", Publish: "locale:publish", Machine: "locale:machine"}
	editorRole, e := policies.CreateRole(ctx, operator, rbac.RoleInput{Key: "editors", Name: "Editors"})
	must(t, e)
	for _, key := range []string{permissions.Read, permissions.Languages, permissions.Sync, permissions.Edit, permissions.Review, permissions.Publish, permissions.Machine} {
		permission, e := policies.CreatePermission(ctx, operator, key, "")
		must(t, e)
		must(t, policies.GrantPermission(ctx, operator, role.ID, permission.ID))
		if key == permissions.Read || key == permissions.Edit {
			must(t, policies.GrantPermission(ctx, operator, editorRole.ID, permission.ID))
		}
	}
	must(t, policies.AssignRole(ctx, operator, uuid.MustParse(editor.User().ID), editorRole.ID))
	first, e := New(Options{DB: db, Dialect: "postgres"})
	must(t, e)
	secondDB := open(t, url)
	second, e := New(Options{DB: secondDB, Dialect: "postgres"})
	must(t, e)
	service, e := locale.NewService(locale.Options{Store: first, Authorizer: authorizer, Permissions: permissions})
	must(t, e)
	must(t, service.SetLanguage(ctx, operator, locale.Language{Tag: "en", Name: "English", Default: true, Enabled: true}))
	must(t, service.SetLanguage(ctx, operator, locale.Language{Tag: "de", Name: "Deutsch", Fallback: "en", Enabled: true}))
	d := locale.Descriptor{Key: "models.employee.title", SourceLanguage: "en", Source: locale.Forms{Other: "Employees"}, Origin: locale.Model, Owner: "employee", Public: true}
	private := d
	private.Key = "models.private.title"
	private.Public = false
	metadata := &locale.Metadata{}
	must(t, metadata.Register(d, private))
	_, e = service.Sync(ctx, operator, metadata)
	must(t, e)
	state, e := second.Load(ctx)
	must(t, e)
	before := state.Version
	_, e = service.Sync(ctx, operator, metadata)
	must(t, e)
	state, e = second.Load(ctx)
	must(t, e)
	if state.Version != before {
		t.Fatal("sync not idempotent")
	}
	must(t, service.Edit(ctx, editor, state.Version, d.Key, "de", d.Revision(), locale.Forms{Other: "Mitarbeitende"}))
	state, e = second.Load(ctx)
	must(t, e)
	want(t, service.Transition(ctx, editor, state.Version, d.Key, "de", locale.Reviewed), locale.ErrDenied)
	want(t, service.Transition(ctx, editor, state.Version, d.Key, "de", locale.Published), locale.ErrDenied)
	snap, e := locale.NewSnapshot(state)
	must(t, e)
	a, e := locale.New(snap)
	must(t, e)
	b, e := locale.New(snap)
	must(t, e)
	must(t, service.Transition(ctx, operator, state.Version, d.Key, "de", locale.Reviewed))
	state, e = second.Load(ctx)
	must(t, e)
	must(t, service.Transition(ctx, operator, state.Version, d.Key, "de", locale.Published))
	must(t, a.Refresh(ctx, first))
	text, e := a.Snapshot().Translate("de-AT", d.Key, nil, nil)
	must(t, e)
	if text != "Mitarbeitende" {
		t.Fatal(text)
	}
	old, e := b.Snapshot().Translate("de", d.Key, nil, nil)
	must(t, e)
	if old != "Employees" {
		t.Fatal("implicit refresh")
	}
	must(t, b.Refresh(ctx, second))
	if b.Snapshot().Version() != a.Snapshot().Version() {
		t.Fatal("cross-instance visibility")
	}
	catalog, e := b.Snapshot().Export("de")
	must(t, e)
	if _, ok := catalog.Messages[private.Key]; ok {
		t.Fatal("private metadata leaked")
	}
	state, e = second.Load(ctx)
	must(t, e)
	// Concurrent optimistic edits cannot both commit an identical catalog version.
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, storage := range []*Store{first, second} {
		wg.Go(func() {
			admin, e := locale.NewService(locale.Options{Store: storage, Authorizer: authorizer, Permissions: permissions})
			if e != nil {
				results <- e
				return
			}
			results <- admin.Edit(ctx, editor, state.Version, d.Key, "de", d.Revision(), locale.Forms{Other: "New draft"})
		})
	}
	wg.Wait()
	close(results)
	success, stale := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, locale.ErrStale) {
			stale++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || stale != 1 {
		t.Fatal(success, stale)
	}
	must(t, a.Refresh(ctx, first))
	text, e = a.Snapshot().Translate("de", d.Key, nil, nil)
	must(t, e)
	if text != "Mitarbeitende" {
		t.Fatal("draft replaced published content")
	}
	d.Source.Other = "Team members"
	metadata = &locale.Metadata{}
	must(t, metadata.Register(d))
	_, e = service.Sync(ctx, operator, metadata)
	must(t, e)
	must(t, a.Refresh(ctx, first))
	text, e = a.Snapshot().Translate("de", d.Key, nil, nil)
	must(t, e)
	if text != "Team members" {
		t.Fatal("stale publication served")
	}
	// The approved text and every edit/review/publish event remain durable.
	client, e := models.NewClient(db, "postgres")
	must(t, e)
	history, e := client.QueryTranslationRevision().All(ctx)
	must(t, e)
	if len(history) != 4 {
		t.Fatal("translation history lost", len(history))
	}
	stored, e := second.Load(ctx)
	must(t, e)
	if stored.Translations[locale.Pair{Key: d.Key, Language: "de"}].Published.Other != "Mitarbeitende" {
		t.Fatal("approved content lost")
	}
	// Database uniqueness and FK restrictions are real, not mocked assertions.
	duplicate := models.Language{Tag: "de", Name: "Duplicate", Enabled: true}
	if duplicate.Create(ctx, client) == nil {
		t.Fatal("duplicate tag")
	}
	message, e := client.QueryMessage().Where(query.Eq("Key", d.Key)).First(ctx)
	must(t, e)
	if message.Delete(ctx, client) == nil {
		t.Fatal("translated message deletion allowed")
	}
	invalid := models.Translation{MessageID: 999999, LanguageID: 999999, Payload: "{}", Status: "draft", SourceRevision: d.Revision()}
	if invalid.Create(ctx, client) == nil {
		t.Fatal("invalid foreign keys")
	}
	// Default selection remains unique and fallback cycles roll back.
	must(t, service.SetLanguage(ctx, operator, locale.Language{Tag: "de", Name: "Deutsch", Default: true, Enabled: true}))
	want(t, service.SetLanguage(ctx, operator, locale.Language{Tag: "de", Name: "Deutsch", Default: true, Enabled: true, Fallback: "de"}), locale.ErrInvalid)
	// Closing a generated borrowed facade leaves the application's pool usable.
	must(t, client.Close())
	must(t, db.PingContext(ctx))
}
