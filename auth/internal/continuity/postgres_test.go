package continuity

import (
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"testing"
)

func TestReceiptValidationFailures(t *testing.T) {
	unavailable := errors.New("database failure")
	for _, mode := range []string{"valid", "invalid", "query", "empty", "scan", "row"} {
		t.Run(mode, func(t *testing.T) {
			db, m, e := sqlmock.New()
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			q := m.ExpectQuery(`SELECT EXISTS`)
			switch mode {
			case "query":
				q.WillReturnError(unavailable)
			case "valid":
				q.WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
			case "invalid":
				q.WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
			case "empty":
				q.WillReturnRows(sqlmock.NewRows([]string{"exists"}))
			case "scan":
				q.WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow("not-bool"))
			case "row":
				q.WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true).RowError(0, unavailable))
			}
			e = Validate(t.Context(), db, auth.SessionRecord{})
			if mode == "valid" {
				if e != nil {
					t.Fatal(e)
				}
			} else if e == nil {
				t.Fatal("invalid receipt allowed")
			}
			if (mode == "invalid" || mode == "empty") && !errors.Is(e, auth.ErrCredentials) {
				t.Fatal(e)
			}
			if (mode == "query" || mode == "row") && !errors.Is(e, unavailable) {
				t.Fatal(e)
			}
			if e = m.ExpectationsWereMet(); e != nil {
				t.Fatal(e)
			}
		})
	}
}
