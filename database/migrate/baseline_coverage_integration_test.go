//go:build integration

package migrate_test

import (
	"errors"
	"testing"

	"github.com/gomnium/gomnium/database/migrate"
	"github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
)

func TestBaselineAndSchemaDriftIntegration(t *testing.T) {
	ctx := t.Context()

	reference, err := postgres.New(postgres.Options{URL: fixture.Start(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer reference.Close()

	actual, err := postgres.New(postgres.Options{URL: fixture.Start(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer actual.Close()

	const ddl = `CREATE TABLE public.baseline_coverage_example (id INTEGER PRIMARY KEY, label TEXT NOT NULL DEFAULT 'kept')`

	dir := migrations(t, map[string]string{
		"00001_example.sql": ddl + ";",
	})

	refRunner, err := migrate.New(reference, dir, "baseline_coverage_history", "baseline_coverage_example")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = refRunner.Up(ctx); err != nil {
		t.Fatalf("reference migration: %v", err)
	}

	if _, err = actual.ExecContext(ctx, ddl); err != nil {
		t.Fatal(err)
	}

	runner, err := migrate.New(actual, dir, "baseline_coverage_history", "baseline_coverage_example")
	if err != nil {
		t.Fatal(err)
	}

	if err = runner.Check(ctx, reference); err != nil {
		t.Fatalf("equivalent schemas differ: %v", err)
	}

	if _, err = runner.Up(ctx); !errors.Is(err, migrate.ErrExistingSchema) {
		t.Fatalf("unbaselined schema: %v", err)
	}

	if err = runner.Baseline(ctx, reference); err != nil {
		t.Fatalf("baseline: %v", err)
	}

	if err = runner.CheckReady(ctx); err != nil {
		t.Fatalf("baseline not ready: %v", err)
	}

	if version, err := runner.GetDBVersion(ctx); err != nil || version != 1 {
		t.Fatalf("version %d: %v", version, err)
	}

	if err = runner.Baseline(ctx, reference); !errors.Is(err, migrate.ErrExistingSchema) {
		t.Fatalf("repeated baseline: %v", err)
	}

	if _, err = actual.ExecContext(ctx, `ALTER TABLE public.baseline_coverage_example ADD COLUMN extra TEXT`); err != nil {
		t.Fatal(err)
	}

	if err = runner.Check(ctx, reference); !errors.Is(err, migrate.ErrDrift) {
		t.Fatalf("schema drift: %v", err)
	}
}
