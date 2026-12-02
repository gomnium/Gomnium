//go:build integration

package orm_test

import (
	pg "github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"github.com/gomnium/gomnium/orm/internal/testing/scenarios"
	"testing"
)

func TestPostgresIntegration(t *testing.T) {
	db, err := pg.New(pg.Options{URL: fixture.Start(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	scenarios.Run(t, db)
}
