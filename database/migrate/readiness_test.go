package migrate

import (
	"encoding/json"
	"errors"
	"testing"

	atlas "ariga.io/atlas/sql/migrate"
	"github.com/DATA-DOG/go-sqlmock"
)

func TestReadinessUsesCompleteAtlasHistory(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		exists                       bool
		count                        int
		incomplete, failed, tampered bool
		want                         error
	}{
		{name: "fresh", want: ErrNotApplied},
		{name: "empty-ledger", exists: true, want: ErrNotApplied},
		{name: "pending", exists: true, count: 1, want: ErrPending},
		{name: "ready", exists: true, count: 2},
		{name: "incomplete", exists: true, count: 1, incomplete: true, want: ErrIncomplete},
		{name: "failed", exists: true, count: 1, failed: true, want: ErrIncomplete},
		{name: "tampered", exists: true, count: 1, tampered: true, want: ErrIntegrity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, m, e := sqlmock.New()
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			dir := directory(t, map[string]string{"00001_test.sql": "SELECT 1;", "00002_test.sql": "SELECT 2;"}).(*atlas.MemDir)
			r, e := New(db, dir, "versions", "test")
			if e != nil {
				t.Fatal(e)
			}
			if r.LatestVersion() != 2 {
				t.Fatal(r.LatestVersion())
			}
			m.ExpectQuery("SELECT to_regclass").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(tc.exists))
			encoded := [][]byte{}
			if tc.exists {
				files, _ := dir.Files()
				sum, _ := dir.Checksum()
				for i := 0; i < tc.count; i++ {
					hash, _ := sum.SumByName(files[i].Name())
					v := &atlas.Revision{Version: files[i].Version(), Hash: hash, Total: 1, Applied: 1, Type: atlas.RevisionTypeExecute}
					if tc.incomplete {
						v.Applied = 0
					}
					if tc.failed {
						v.Error = "private SQL failure"
					}
					if tc.tampered {
						v.Hash = "edited"
					}
					b, e := json.Marshal(persistedRevision{Revision: v, Hash: v.Hash, Type: uint(v.Type)})
					if e != nil {
						t.Fatal(e)
					}
					encoded = append(encoded, b)
				}
				rows := sqlmock.NewRows([]string{"revision"})
				for _, b := range encoded {
					rows.AddRow(b)
				}
				m.ExpectQuery("SELECT revision").WillReturnRows(rows)
			}
			if tc.exists && tc.count > 0 && !tc.incomplete && !tc.failed && !tc.tampered {
				m.ExpectQuery("SELECT current_setting").WillReturnRows(sqlmock.NewRows([]string{"version", "access", "crdb"}).AddRow("180000", "heap", nil))
				rows := sqlmock.NewRows([]string{"revision"})
				for _, b := range encoded {
					rows.AddRow(b)
				}
				m.ExpectQuery("SELECT revision").WillReturnRows(rows)
			}
			e = r.CheckReady(t.Context())
			if !errors.Is(e, tc.want) {
				t.Fatal(e, tc.want)
			}
			if e = m.ExpectationsWereMet(); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestReadinessDatabaseErrorsAndLatestVersion(t *testing.T) {
	db, m, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	dir := directory(t, map[string]string{"00001_test.sql": "SELECT 1;", "00002_test.sql": "SELECT 2;", "00010_test.sql": "SELECT 10;"})
	r, e := New(db, dir, "versions", "test")
	if e != nil {
		t.Fatal(e)
	}
	if r.LatestVersion() != 10 {
		t.Fatal(r.LatestVersion())
	}
	failure := errors.New("unavailable")
	m.ExpectQuery("SELECT to_regclass").WillReturnError(failure)
	if e = r.CheckReady(t.Context()); !errors.Is(e, failure) {
		t.Fatal(e)
	}
	m.ExpectQuery("SELECT to_regclass").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	m.ExpectQuery("SELECT revision").WillReturnError(failure)
	if e = r.CheckReady(t.Context()); !errors.Is(e, failure) {
		t.Fatal(e)
	}
	if e = m.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
