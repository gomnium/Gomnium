// The account grid is a read-only projection of user, identity and live session data.
package postgres

import (
	"context"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/admin"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/grid"
	gridpg "github.com/gomnium/gomnium/grid/postgres"
	"github.com/gomnium/gomnium/orm"
)

const native = `EXISTS(SELECT 1 FROM public.gomnium_auth_identities i WHERE i.user_id=u.id AND i.active AND i.provider='local') AND c.user_id IS NOT NULL`
const external = `EXISTS(SELECT 1 FROM public.gomnium_auth_identities i WHERE i.user_id=u.id AND i.active AND i.provider<>'local')`
const accountProjection = `SELECT u.id, ` + nameExpr + ` AS name,
 COALESCE(NULLIF(u.contact_email,''),(SELECT i.provider_email FROM public.gomnium_auth_identities i WHERE i.user_id=u.id AND i.active AND i.provider_email<>'' ORDER BY i.last_authenticated_at DESC NULLS LAST,i.id LIMIT 1),'') AS email,
 u.status, u.created_at AS created, (SELECT max(last_authenticated_at) FROM public.gomnium_auth_identities WHERE user_id=u.id) AS authenticated,
 (SELECT count(*)` + activeSessions + ` AND s.account_id=u.id) AS sessions,
 (` + native + ` AND NOT ` + external + `) AS editable` + accountSource + " WHERE " + humanAccount

func accountDescription() grid.Description {
	dates := []grid.Operator{grid.Eq, grid.Before, grid.After, grid.Between}
	text := []grid.Operator{grid.ContainsFold}
	fields := []grid.Field{
		{ID: "id", Type: grid.UUID, Primary: true, Unique: true},
		{ID: "name", LabelKey: "admin.account", Type: grid.String, FilterOperators: text, Searchable: true},
		{ID: "email", LabelKey: "admin.email", Type: grid.String, FilterOperators: text, Searchable: true},
		{ID: "status", LabelKey: "admin.status", Type: grid.Enum, Values: []string{"enabled", "disabled"}, Choices: []grid.Choice{{Value: "enabled", LabelKey: "admin.enabled"}, {Value: "disabled", LabelKey: "admin.disabled"}}, FilterOperators: []grid.Operator{grid.Eq}},
		{ID: "created", LabelKey: "admin.created", Type: grid.DateTime, FilterOperators: dates},
		{ID: "authenticated", LabelKey: "admin.authenticated", Type: grid.DateTime, Nullable: true, FilterOperators: dates},
		{ID: "sessions", LabelKey: "admin.sessions", Type: grid.Integer, FilterOperators: []grid.Operator{grid.Eq}},
		{ID: "editable", Type: grid.Boolean},
	}
	for i := range fields {
		fields[i].ReadOnly = true
		fields[i].Sortable = fields[i].ID != "editable"
		fields[i].Exposure = orm.Protected
	}
	return grid.Description{Fields: fields}
}

// Grid binds the shared Gomnium Grid to the account projection and the host's actual
// detail/edit controllers. Each read, sort, filter and action uses the host authorizer.
func (d *Directory) Grid(authorizer *rbac.Authorizer, size int, detail, edit, create *controller.BoundAction) (*grid.Grid, error) {
	description := accountDescription()
	source, err := gridpg.NewProjection(d.db, accountProjection, description)
	if err != nil {
		return nil, err
	}
	mapping := map[string]map[grid.Operation]string{}
	for _, f := range description.Fields {
		mapping[f.ID] = map[grid.Operation]string{grid.Read: admin.ReadPermission, grid.SortPermission: admin.ReadPermission, grid.FilterPermission: admin.ReadPermission}
	}
	mapping["editable"] = map[grid.Operation]string{grid.InternalPermission: admin.ProfilePermission}
	policy, err := grid.NewRBACPolicy(authorizer, admin.ReadPermission, mapping, map[string]string{"create": admin.CreatePermission, "details": admin.ReadPermission, "edit": admin.ProfilePermission})
	if err != nil {
		return nil, err
	}
	return grid.New(grid.Config{ID: "accounts", TitleKey: "admin.users", ExternalText: true, PersistentQuickFilter: true, DisableQuickSearch: true, PageSize: size,
		Policy: policy, Identity: &grid.Identity{Resolve: func(_ context.Context, _ auth.Principal, r grid.Row) (string, error) { return r["id"].(string), nil }},
		Columns: []string{"name", "email", "status", "created", "authenticated", "sessions"},
		Fields:  []grid.FieldOptions{{ID: "name", DefaultSort: &grid.DefaultSort{Direction: grid.Asc, Priority: 1}}},
		Actions: []grid.Action{
			{ID: "create", LabelKey: "admin.create", Placement: grid.Toolbar, Enabled: true, Binding: create, Route: "accounts.create"},

			{ID: "details", LabelKey: "actions.details", Placement: grid.RowPlacement, Enabled: true, Binding: detail, Route: "accounts.details"},
			{ID: "edit", LabelKey: "actions.edit", Placement: grid.RowPlacement, Enabled: true, Binding: edit, Route: "accounts.edit", Fields: []string{"editable"}, HideUnavailable: true,
				CanExecute: func(_ context.Context, _ auth.Principal, _ string, row grid.Row) (grid.Availability, error) {
					return grid.Availability{Enabled: row["editable"] == true}, nil
				}},
		},
	}, source)
}
