package ent_test

import (
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/orm/ent"
	"testing"
)

func TestBorrow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{"postgres", "mysql", "sqlite3"} {
		d, err := ent.Borrow(db, name)
		if err != nil {
			t.Fatal(err)
		}
		if d.Dialect() != name {
			t.Fatal(d.Dialect())
		}
		if err = d.Close(); err != nil {
			t.Fatal(err)
		}
	}
	mock.ExpectPing()
	if err = db.Ping(); err != nil {
		t.Fatal(err)
	}
	if _, err = ent.Borrow(nil, "postgres"); err == nil {
		t.Fatal("nil accepted")
	}
	if _, err = ent.Borrow(db, "unknown"); err == nil {
		t.Fatal("dialect accepted")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
