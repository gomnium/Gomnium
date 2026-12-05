package postgres

import (
	"database/sql"
	"embed"
	"io/fs"

	"github.com/gomnium/gomnium/database/migrate"
)

//go:embed migrations/*
var files embed.FS

func Migrations(db *sql.DB) (*migrate.Runner, error) {
	dir, err := fs.Sub(files, "migrations")
	if err != nil {
		return nil, err
	}
	return migrate.New(db, dir, "gomnium_field_reviews_revisions", "gomnium_field_reviews")
}
