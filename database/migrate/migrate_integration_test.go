//go:build integration

package migrate_test

import (
	"errors"
	"testing"

	atlas "ariga.io/atlas/sql/migrate"
	"github.com/gomnium/gomnium/database/migrate"
	"github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
)

func migrations(t *testing.T, files map[string]string) *atlas.MemDir {
	t.Helper()
	dir := &atlas.MemDir{}
	for name, data := range files {
		if e := dir.WriteFile(name, []byte(data)); e != nil {
			t.Fatal(e)
		}
	}
	sum, e := dir.Checksum()
	if e != nil {
		t.Fatal(e)
	}
	if e = atlas.WriteSumFile(dir, sum); e != nil {
		t.Fatal(e)
	}
	return dir
}
func TestVersionedUpgradeIntegration(t *testing.T) {
	db, e := postgres.New(postgres.Options{URL: fixture.Start(t)})
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	files := migrations(t, map[string]string{"00001_accounts.sql": "CREATE TABLE public.upgrade_example(id INTEGER PRIMARY KEY);", "00002_label.sql": "ALTER TABLE public.upgrade_example ADD COLUMN label TEXT NOT NULL DEFAULT 'retained';"})
	p, e := migrate.New(db, files, "integration_upgrade_version", "upgrade_example")
	if e != nil {
		t.Fatal(e)
	}
	ctx := t.Context()
	if p.LatestVersion() != 2 {
		t.Fatal(p.LatestVersion())
	}
	if e = p.CheckReady(ctx); !errors.Is(e, migrate.ErrNotApplied) {
		t.Fatal(e)
	}
	if _, e = p.UpTo(ctx, 1); e != nil {
		t.Fatal(e)
	}
	if e = p.CheckReady(ctx); !errors.Is(e, migrate.ErrPending) {
		t.Fatal(e)
	}
	if _, e = db.ExecContext(ctx, "INSERT INTO public.upgrade_example VALUES(42)"); e != nil {
		t.Fatal(e)
	}
	if _, e = p.Up(ctx); e != nil {
		t.Fatal(e)
	}
	var label string
	if e = db.QueryRowContext(ctx, "SELECT label FROM public.upgrade_example WHERE id=42").Scan(&label); e != nil || label != "retained" {
		t.Fatal("upgrade lost data", e)
	}
	p2, e := migrate.New(db, files, "integration_upgrade_version", "upgrade_example")
	if e != nil {
		t.Fatal(e)
	}
	if r, e := p2.Up(ctx); e != nil || len(r) != 0 {
		t.Fatal("nonrepeatable migration", e)
	}
	if v, e := p2.GetDBVersion(ctx); e != nil || v != 2 {
		t.Fatal(v, e)
	}
	if e = p2.CheckReady(ctx); e != nil {
		t.Fatal(e)
	}
	// Atlas executes failing DDL and its history in one SQL transaction.
	extended := migrations(t, map[string]string{"00001_accounts.sql": "CREATE TABLE public.upgrade_example(id INTEGER PRIMARY KEY);", "00002_label.sql": "ALTER TABLE public.upgrade_example ADD COLUMN label TEXT NOT NULL DEFAULT 'retained';", "00003_broken.sql": "CREATE TABLE public.partial_migration(id INTEGER);SELECT nonexistent_column;"})
	p3, e := migrate.New(db, extended, "integration_upgrade_version", "upgrade_example")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p3.Up(ctx); e == nil {
		t.Fatal("invalid migration succeeded")
	}
	if e = p3.CheckReady(ctx); !errors.Is(e, migrate.ErrPending) {
		t.Fatal("rolled-back failure must remain pending", e)
	}
	var absent bool
	if e = db.QueryRowContext(ctx, "SELECT to_regclass('public.partial_migration') IS NULL").Scan(&absent); e != nil || !absent {
		t.Fatal("partial DDL persisted", e)
	}
	if v, e := p3.GetDBVersion(ctx); e != nil || v != 2 {
		t.Fatal("failed migration changed history", v, e)
	}
	// Rehashing an edited applied file does not bypass the persisted Atlas hashes.
	edited := migrations(t, map[string]string{"00001_accounts.sql": "CREATE TABLE public.upgrade_example(id INTEGER PRIMARY KEY); -- edited", "00002_label.sql": "ALTER TABLE public.upgrade_example ADD COLUMN label TEXT NOT NULL DEFAULT 'retained';"})
	changed, e := migrate.New(db, edited, "integration_upgrade_version", "upgrade_example")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = changed.Up(ctx); !errors.Is(e, migrate.ErrIntegrity) {
		t.Fatal("edited applied history accepted", e)
	}
}
