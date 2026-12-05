package migrate

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/database"
)

func TestPlanOrderAndDuplicateLedger(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	history := func(name string) Factory {
		return func(pool *sql.DB) (*Runner, error) {
			return New(pool, directory(t, map[string]string{"00001_initial.sql": "SELECT 1;"}), name, name+"_records")
		}
	}
	a, b := history("first"), history("second")
	for _, histories := range [][]Factory{{a, a}, {a, nil}} {
		if _, err := NewPlan(db, histories...); !errors.Is(err, database.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	plan, err := NewPlan(db, b, a)
	if err != nil || plan[0].history != "second" || plan[1].history != "first" {
		t.Fatal(plan, err)
	}
	mock.ExpectBegin().WillReturnError(errors.New("unavailable"))
	if _, err = plan.Up(t.Context()); err == nil || !strings.Contains(err.Error(), "second") {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
