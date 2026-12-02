// Package migrate owns RBAC's independently versioned Atlas history. Apply Auth
// migrations first, then explicitly apply these using deployment DDL credentials.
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
	dir, err := fs.Sub(source, "migrations")
	if err != nil {
		return nil, err
	}
	return migrations.New(db, dir, "gomnium_rbac_atlas_revisions", "gomnium_rbac_roles", "gomnium_rbac_permissions", "gomnium_rbac_user_roles", "gomnium_rbac_role_permissions", "gomnium_rbac_policy")
}
