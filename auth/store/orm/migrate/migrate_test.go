package migrate

import (
	"database/sql"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/database"
	migrations "github.com/gomnium/gomnium/database/migrate"
)

type failingSource struct {
	fs.FS
	err error
}

func (s failingSource) Sub(string) (fs.FS, error) { return nil, s.err }

func TestHistorySourceErrorsFailBeforeDatabaseIO(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	failure := errors.New("history source unavailable")
	runner, err := newRunner(db, failingSource{err: failure})
	if runner != nil || !errors.Is(err, failure) {
		t.Fatal("source error lost", err)
	}
	corrupt := fstest.MapFS{
		"migrations/00001_accounts.sql": {Data: []byte("SELECT 1;")},
		"migrations/atlas.sum":          {Data: []byte("invalid checksum")},
	}
	runner, err = newRunner(db, corrupt)
	if runner != nil || !errors.Is(err, migrations.ErrIntegrity) {
		t.Fatal("corrupt history accepted", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEmbeddedHistoryConstructionAndReadOnlyOwnership(t *testing.T) {
	var unconfigured *sql.DB
	if _, err := New(unconfigured); !errors.Is(err, database.ErrConfiguration) {
		t.Fatal(err)
	}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runner, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Validate(); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT to_regclass").WithArgs("public.gomnium_auth_users_atlas_revisions").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	version, err := runner.GetDBVersion(t.Context())
	if err != nil || version != 0 {
		t.Fatal(version, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
