// Package migrate owns Locale's independent, explicitly applied Atlas history.
package migrate

import (
	"database/sql"
	"embed"
	migrations "github.com/gomnium/gomnium/database/migrate"
	"io/fs"
)

//go:embed migrations/*.sql migrations/atlas.sum
var files embed.FS

func New(db *sql.DB) (*migrations.Runner, error) { return newRunner(db, files) }
func newRunner(db *sql.DB, source fs.FS) (*migrations.Runner, error) {
	dir, e := fs.Sub(source, "migrations")
	if e != nil {
		return nil, e
	}
	return migrations.New(db, dir, "gomnium_locale_atlas_revisions", "gomnium_locale_languages", "gomnium_locale_messages", "gomnium_locale_translations", "gomnium_locale_history", "gomnium_locale_state")
}
