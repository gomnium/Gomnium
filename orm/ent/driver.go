// Package ent contains reusable lifecycle integration for native Ent clients.
// It has no dependency on a database provider or generated application graph.
package ent

import (
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/gomnium/gomnium/orm"
)

type borrowed struct{ *entsql.Driver }

func (borrowed) Close() error { return nil }

// Borrow wraps an application-owned SQL pool without I/O. Closing the resulting
// Ent client never closes db. The application drains work and closes db last.
func Borrow(db *sql.DB, name string) (dialect.Driver, error) {
	if db == nil || (name != dialect.Postgres && name != dialect.MySQL && name != dialect.SQLite) {
		return nil, orm.ErrConfiguration
	}
	return borrowed{entsql.OpenDB(name, db)}, nil
}
