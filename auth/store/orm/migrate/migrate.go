// Package migrate owns the Auth ORM store's unchanged Atlas history. Construction never
// connects or migrates. A deployment applies Up explicitly using DDL credentials.
package migrate

import (
	"database/sql"
	"embed"
	migrations "github.com/gomnium/gomnium/database/migrate"
	"io/fs"
)

//go:embed migrations/*.sql migrations/atlas.sum
var files embed.FS

// New configures independently versioned Auth migrations on a borrowed pool.
func New(db *sql.DB) (*migrations.Runner, error) {
	return newRunner(db, files)
}

// newRunner isolates history-source validation from the application-owned pool.
func newRunner(db *sql.DB, source fs.FS) (*migrations.Runner, error) {
	dir, e := fs.Sub(source, "migrations")
	if e != nil {
		return nil, e
	}
	return migrations.New(db, dir, "gomnium_auth_users_atlas_revisions", "gomnium_auth_users", "gomnium_auth_identities", "gomnium_auth_local_credentials", "gomnium_auth_authentications")
}
