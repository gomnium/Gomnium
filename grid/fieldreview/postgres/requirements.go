// Package postgres loads Gomnium Grid role requirements from the RBAC database.
package postgres

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/grid"
	"github.com/gomnium/gomnium/grid/fieldreview"
)

// Resolver reads only reviews belonging to this principal and grid. Requirements
// accumulate across assigned roles and their ancestors.
func Resolver(db *sql.DB) grid.RequirementResolver {
	return func(ctx context.Context, p auth.Principal, id string, fields []grid.ReviewField) (map[string]grid.Requirement, error) {
		if db == nil || id == "" {
			return nil, auth.ErrConfiguration
		}
		if !p.Valid() {
			return nil, auth.ErrCredentials
		}
		rows, err := db.QueryContext(ctx, `WITH RECURSIVE assigned(id) AS (
   SELECT role_id FROM public.gomnium_rbac_user_roles WHERE user_id=$1
   UNION SELECT r.parent_id FROM public.gomnium_rbac_roles r JOIN assigned a ON r.id=a.id WHERE r.parent_id IS NOT NULL
  ) SELECT rules FROM public.gomnium_field_reviews JOIN assigned ON assigned.id=role_id WHERE grid_id=$2`, p.User().ID, id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		result := map[string]grid.Requirement{}
		for rows.Next() {
			var raw []byte
			var rules fieldreview.Rules
			if err := rows.Scan(&raw); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(raw, &rules); err != nil {
				return nil, err
			}
			rules.AddRequirements(result, fields)
		}
		return result, rows.Err()
	}
}
