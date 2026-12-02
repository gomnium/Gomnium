package orm

import (
	"database/sql"
	owned "github.com/gomnium/gomnium/auth/store/orm/migrate"
	"github.com/gomnium/gomnium/database/migrate"
)

// Migrations configures the Auth-owned Atlas history without connecting or
// migrating. Existing schemas require an explicit verified Baseline transition.
func Migrations(db *sql.DB) (*migrate.Runner, error) { return owned.New(db) }
