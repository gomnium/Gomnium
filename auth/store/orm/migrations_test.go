package orm_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	store "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database"
	"github.com/gomnium/gomnium/database/migrate"
)

// Auth migration construction must preserve the deployed revision table.
// This checks configuration and read-only behavior, not PostgreSQL execution.
func TestMigrationOwnerPreservesRevisionTable(t *testing.T) {
	for name, construct := range map[string]func(*sql.DB) (*migrate.Runner, error){
		"orm": store.Migrations,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := construct(nil); !errors.Is(err, database.ErrConfiguration) {
				t.Fatal(err)
			}
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			history, err := construct(db)
			if err != nil {
				t.Fatal(err)
			}
			if err := history.Validate(); err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery(`SELECT to_regclass`).WithArgs("public.gomnium_auth_users_atlas_revisions").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
			version, err := history.GetDBVersion(t.Context())
			if err != nil || version != 0 {
				t.Fatalf("unexpected history read: %d, %v", version, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
