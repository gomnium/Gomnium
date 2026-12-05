package postgres

import (
	admin "github.com/gomnium/gomnium/auth/admin/postgres"
	keys "github.com/gomnium/gomnium/auth/apikey/postgres"
	policy "github.com/gomnium/gomnium/auth/rbac/store/orm"
	sessions "github.com/gomnium/gomnium/auth/session/postgres"
	accounts "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database/migrate"
)

// Histories lists the independent schema requirements for this optional runtime.
func Histories() []migrate.Factory {
	return []migrate.Factory{accounts.Migrations, sessions.Migrations, policy.Migrations, admin.Migrations, keys.Migrations}
}
