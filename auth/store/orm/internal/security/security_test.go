package security

import (
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/google/uuid"
)

func TestReceiptReadFailuresAndBoundParameters(t *testing.T) {
	for _, scenario := range []string{"missing", "row error", "invalid boolean", "valid"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			client, err := models.NewClient(db, "postgres")
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectBegin()
			tx, err := client.Begin(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			a := auth.SessionRecord{UserID: uuid.NewString(), Key: auth.Key{Provider: "oidc", Issuer: "issuer' OR true--", Subject: "Exact Subject"}, AuthenticatedAt: time.Now()}
			rows := sqlmock.NewRows([]string{"exists"})
			sentinel := errors.New("read failed")
			switch scenario {
			case "row error":
				rows.AddRow(true).RowError(0, sentinel)
			case "invalid boolean":
				rows.AddRow("invalid")
			case "valid":
				rows.AddRow(true)
			}
			mock.ExpectQuery(`SELECT EXISTS.*a.identity_revision=i.revision AND a.session_version=u.session_version AND a.expires_at>clock_timestamp`).WithArgs(a.UserID, a.Key.Provider, a.Key.Issuer, a.Key.Subject, a.AuthenticatedAt.UnixNano()).WillReturnRows(rows)
			err = (postgres{}).Validate(t.Context(), tx, a)
			switch scenario {
			case "missing":
				if !errors.Is(err, auth.ErrCredentials) {
					t.Fatal(err)
				}
			case "row error":
				if !errors.Is(err, sentinel) {
					t.Fatal(err)
				}
			case "invalid boolean":
				if err == nil {
					t.Fatal("scan failure was accepted")
				}
			case "valid":
				if err != nil {
					t.Fatal(err)
				}
			}
			mock.ExpectRollback()
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestActiveIdentityConflictDoesNotOverwriteOwner(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c, err := models.NewClient(db, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	m.ExpectBegin()
	tx, err := c.Begin(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// PostgreSQL returns no row when the ON CONFLICT update predicate rejects an
	// already active identity. It must be a conflict, never success or retry.
	m.ExpectQuery(`INSERT.*ON CONFLICT.*WHERE.*active.*RETURNING`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	err = (postgres{}).PutIdentity(t.Context(), tx, uuid.New(), auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "issuer", Subject: "stable"}})
	if !errors.Is(err, auth.ErrConflict) {
		t.Fatal(err)
	}
	m.ExpectRollback()
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err = m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
