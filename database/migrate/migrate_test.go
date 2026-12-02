package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"

	atlas "ariga.io/atlas/sql/migrate"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/database"
)

func directory(t *testing.T, files map[string]string) fs.FS {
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
func TestConfiguration(t *testing.T) {
	db, m, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	files := directory(t, map[string]string{"00001_test.sql": "CREATE TABLE test(id INTEGER PRIMARY KEY);\n"})
	for _, tc := range []struct {
		db      *sql.DB
		fs      fs.FS
		history string
		owned   []string
	}{
		{nil, files, "versions", []string{"test"}}, {db, nil, "versions", []string{"test"}}, {db, files, "", []string{"test"}},
		{db, files, "x;DROP TABLE t", []string{"test"}}, {db, files, "versions", nil}, {db, files, "versions", []string{"bad.name"}}, {db, files, "versions", []string{"test", "test"}}, {db, files, "versions", []string{"versions"}},
	} {
		if _, e := New(tc.db, tc.fs, tc.history, tc.owned...); !errors.Is(e, database.ErrConfiguration) {
			t.Fatal(e)
		}
	}
	if _, e = New(db, fstest.MapFS{}, "versions", "test"); !errors.Is(e, ErrIntegrity) {
		t.Fatal(e)
	}
	if _, e = New(db, fstest.MapFS{"00001_bad.sql": {Data: []byte("SELECT 1;")}}, "versions", "test"); !errors.Is(e, ErrIntegrity) {
		t.Fatal(e)
	}
	r, e := New(db, files, "versions", "test")
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Validate(); e != nil {
		t.Fatal(e)
	}
	if _, e = r.UpTo(t.Context(), 2); !errors.Is(e, ErrIntegrity) {
		t.Fatal(e)
	}
	if e = r.Check(t.Context(), nil); !errors.Is(e, database.ErrConfiguration) {
		t.Fatal(e)
	}
	if e = r.Baseline(t.Context(), db); !errors.Is(e, database.ErrConfiguration) {
		t.Fatal(e)
	}
	// The directory is snapshotted; callers cannot replace validated source bytes.
	files.(*atlas.MemDir).WriteFile("00001_test.sql", []byte("DROP TABLE test;"))
	if e = r.Validate(); e != nil {
		t.Fatal("mutable source escaped snapshot")
	}
	m.ExpectQuery("SELECT to_regclass").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	if v, e := r.GetDBVersion(t.Context()); e != nil || v != 0 {
		t.Fatal(v, e)
	}
	m.ExpectBegin()
	m.ExpectExec("SET LOCAL").WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectExec("SELECT pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	m.ExpectQuery("SELECT to_regclass").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	m.ExpectQuery("SELECT to_regclass").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	m.ExpectRollback()
	if _, e = r.Up(t.Context()); !errors.Is(e, ErrExistingSchema) {
		t.Fatal(e)
	}
	if e = m.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
func TestAtlasRevisionStorage(t *testing.T) {
	db, m, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	ctx := context.Background()
	dir := directory(t, map[string]string{"00001_test.sql": "SELECT 1;"}).(*atlas.MemDir)
	r := revisions{db, "versions", dir}
	if r.Ident().Schema != "public" {
		t.Fatal(r.Ident())
	}
	revision := &atlas.Revision{Version: "00001", Description: "test", Hash: "", PartialHashes: []string{"partial"}, ExecutedAt: time.Now(), Total: 1, Applied: 1, Type: atlas.RevisionTypeExecute}
	m.ExpectExec("INSERT INTO public.versions").WillReturnResult(sqlmock.NewResult(0, 1))
	if e = r.WriteRevision(ctx, revision); e != nil {
		t.Fatal(e)
	}
	encoded, e := json.Marshal(persistedRevision{revision, uint(revision.Type), revision.Hash, revision.PartialHashes})
	if e != nil {
		t.Fatal(e)
	}
	m.ExpectQuery("SELECT revision").WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(encoded))
	found, e := r.ReadRevision(ctx, "00001")
	if e != nil || found.Hash != revision.Hash || len(found.PartialHashes) != 1 || found.Type != revision.Type || found.PartialHashes[0] != "partial" {
		t.Fatal(found, e)
	}
	m.ExpectQuery("SELECT revision").WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(encoded))
	records, e := r.ReadRevisions(ctx)
	if e != nil || len(records) != 1 {
		t.Fatal(records, e)
	}
	// A recalculated directory checksum must not authorize edits to applied SQL.
	edited := directory(t, map[string]string{"00001_test.sql": "SELECT 2;"}).(*atlas.MemDir)
	m.ExpectQuery("SELECT revision").WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(encoded))
	if _, e = (revisions{db, "versions", edited}).ReadRevisions(ctx); !errors.Is(e, ErrIntegrity) {
		t.Fatal("rehashing edited applied history bypassed stored checksum", e)
	}
	unknown := *revision
	unknown.Version = "00009"
	invalid, e := json.Marshal(persistedRevision{&unknown, uint(unknown.Type), unknown.Hash, nil})
	if e != nil {
		t.Fatal(e)
	}
	m.ExpectQuery("SELECT revision").WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(invalid))
	if _, e = r.ReadRevisions(ctx); !errors.Is(e, ErrIntegrity) {
		t.Fatal("unknown applied version accepted", e)
	}
	m.ExpectQuery("SELECT revision").WillReturnError(sql.ErrNoRows)
	if _, e = r.ReadRevision(ctx, "unknown"); !errors.Is(e, atlas.ErrRevisionNotExist) {
		t.Fatal(e)
	}
	m.ExpectExec("DELETE FROM public.versions").WillReturnResult(sqlmock.NewResult(0, 1))
	if e = r.DeleteRevision(ctx, "00001"); e != nil {
		t.Fatal(e)
	}
	if e = decodeRevision([]byte(`{}`), &atlas.Revision{}); e == nil {
		t.Fatal("malformed metadata accepted")
	}
	if e = m.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
