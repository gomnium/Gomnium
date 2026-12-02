package orm

import (
	"database/sql"
	owned "github.com/gomnium/gomnium/auth/rbac/store/orm/migrate"
	"github.com/gomnium/gomnium/database/migrate"
)

// Migrations configures RBAC history without I/O. Apply Auth migrations first.
func Migrations(db *sql.DB) (*migrate.Runner, error) { return owned.New(db) }
