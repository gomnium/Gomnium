package orm_test

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"strings"
	"testing"

	atlas "ariga.io/atlas/sql/migrate"
	pg "ariga.io/atlas/sql/postgres"
	atschema "ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	eschema "entgo.io/ent/dialect/sql/schema"
	"github.com/DATA-DOG/go-sqlmock"
	candidate "github.com/gomnium/gomnium/mailer/queue/orm/models/ent/migrate"
)

//go:embed migrate/schema.sql migrate/migrations/00001_mailer.sql migrate/migrations/00002_payload_limit.sql
var compatibilitySQL embed.FS

// candidateDDL compiles dialect metadata offline. The mock supplies only the
// target server version; no SQL execution or PostgreSQL behavior is simulated.
func candidateDDL(t *testing.T) []byte {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SHOW server_version_num").WillReturnRows(sqlmock.NewRows([]string{"server_version_num"}).AddRow("180000"))
	converter, err := eschema.NewMigrate(entsql.OpenDB(dialect.Postgres, db), eschema.WithSchemaName("public"))
	if err != nil {
		t.Fatal(err)
	}
	realm, err := converter.StateReader(candidate.Tables...).ReadState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var changes []atschema.Change
	for _, table := range realm.Schemas[0].Tables {
		changes = append(changes, &atschema.AddTable{T: table})
	}
	plan, err := pg.DefaultPlan.PlanChanges(t.Context(), "mailer", changes, func(o *atlas.PlanOptions) { s := "public"; o.SchemaQualifier = &s })
	if err != nil {
		t.Fatal(err)
	}
	files, err := atlas.DefaultFormatter.Format(plan)
	if err != nil {
		t.Fatal(err)
	}
	var ddl []byte
	for _, file := range files {
		ddl = append(ddl, file.Bytes()...)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	return ddl
}

// Exact compiled DDL must match the current snapshot. Historical initial bytes
// and the forward-only constraint change are verified separately below.
func TestORMOfflineDDL(t *testing.T) {
	actual := candidateDDL(t)
	for _, source := range []string{"migrate/schema.sql"} {
		expected, err := compatibilitySQL.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(actual, expected) {
			t.Fatalf("generated ORM PostgreSQL DDL differs from %s", source)
		}
	}
}

func TestPostgresForeignKeyIdentifiersFitWithoutTruncation(t *testing.T) {
	for _, table := range candidate.Tables {
		for _, fk := range table.ForeignKeys {
			if len(fk.Symbol) > 63 {
				t.Fatalf("PostgreSQL would truncate foreign key %q", fk.Symbol)
			}
		}
	}
}

func TestForwardPayloadMigrationPreservesHistory(t *testing.T) {
	initial, e := compatibilitySQL.ReadFile("migrate/migrations/00001_mailer.sql")
	if e != nil {
		t.Fatal(e)
	}
	if fmt.Sprintf("%x", sha256.Sum256(initial)) != "bfdc33a418070835929e356fc5b5e851d88d72aaa8542eb94d1b42def7d3f273" {
		t.Fatal("applied initial migration changed")
	}
	forward, e := compatibilitySQL.ReadFile("migrate/migrations/00002_payload_limit.sql")
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(forward), "CHECK (octet_length(payload) <= 47185920)") || strings.Contains(string(forward), "DROP TABLE") {
		t.Fatal("unexpected migration")
	}
}
