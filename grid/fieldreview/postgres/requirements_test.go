package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/grid"
)

type principals struct{ auth.UserStore }

func (principals) Find(_ context.Context, key auth.Key) (auth.User, error) {
	return auth.User{ID: key.Subject}, nil
}

func TestRequirementsFromIndependentHost(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = Migrations(db); err != nil {
		t.Fatal(err)
	}
	svc, err := auth.NewService(auth.Options{Store: principals{}})
	if err != nil {
		t.Fatal(err)
	}
	key := auth.Key{Provider: "local", Issuer: "local", Subject: "test"}
	actor, err := svc.Resume(t.Context(), auth.SessionRecord{UserID: "test", Key: key, AuthenticatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	fields := []grid.ReviewField{{ID: "title", Revision: "2", ConfigurableRequired: true, Create: true, Update: true}}
	resolve := Resolver(db)
	if _, err := resolve(t.Context(), auth.Principal{}, "books", fields); !errors.Is(err, auth.ErrCredentials) {
		t.Fatal(err)
	}
	rows := sqlmock.NewRows([]string{"rules"}).
		AddRow(`{"fields":{"title":{"revision":"2","required":{"create":true}}}}`).
		AddRow(`{"fields":{"title":{"revision":"1","required":{"update":true}}}}`)
	mock.ExpectQuery("WITH RECURSIVE assigned").WithArgs("test", "books").WillReturnRows(rows)
	got, err := resolve(t.Context(), actor, "books", fields)
	if err != nil || got["title"] != (grid.Requirement{Create: true}) {
		t.Fatal(got, err)
	}
	mock.ExpectQuery("WITH RECURSIVE assigned").WithArgs("test", "books").WillReturnRows(sqlmock.NewRows([]string{"rules"}).AddRow("invalid"))
	if _, err = resolve(t.Context(), actor, "books", fields); err == nil {
		t.Fatal("invalid review accepted")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
