package orm_test

import (
	"bytes"
	"embed"
	"testing"

	atlas "ariga.io/atlas/sql/migrate"
	pg "ariga.io/atlas/sql/postgres"
	atschema "ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	eschema "entgo.io/ent/dialect/sql/schema"
	"github.com/DATA-DOG/go-sqlmock"
	candidate "github.com/gomnium/gomnium/locale/store/orm/models/ent/migrate"
)

//go:embed migrate/schema.sql migrate/integrity.sql migrate/migrations/00001_locale.sql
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
	plan, err := pg.DefaultPlan.PlanChanges(t.Context(), "accounts", changes, func(o *atlas.PlanOptions) { s := "public"; o.SchemaQualifier = &s })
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
	receipts, err := compatibilitySQL.ReadFile("migrate/integrity.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	return append(ddl, receipts...)
}

// Exact compiled DDL and the explicit catalog lock-row SQL must match the snapshot
// and immutable initial migration; checksum validation is tested by migrate.
func TestORMOfflineDDL(t *testing.T) {
	actual := candidateDDL(t)
	for _, source := range []string{"migrate/schema.sql", "migrate/migrations/00001_locale.sql"} {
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
