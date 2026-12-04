package postgres

import (
	"context"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/grid"
	gridpg "github.com/gomnium/gomnium/grid/postgres"
	"github.com/gomnium/gomnium/orm"
)

func (s *Store) Grid(size int, detail, edit, create, remove *controller.BoundAction) (*grid.Grid, error) {
	text := []grid.Operator{grid.ContainsFold}
	dates := []grid.Operator{grid.Eq, grid.Before, grid.After, grid.Between}
	fields := []grid.Field{
		{ID: "id", Type: grid.UUID, Primary: true, Unique: true},
		{ID: "name", LabelKey: "admin.account", Type: grid.String, Searchable: true, FilterOperators: text},
		{ID: "role", LabelKey: "keys.role", Type: grid.String, Searchable: true, FilterOperators: text},
		{ID: "status", LabelKey: "admin.status", Type: grid.Enum, Values: []string{"active", "disabled", "expired", "revoked"}, FilterOperators: []grid.Operator{grid.Eq}},
		{ID: "expires", LabelKey: "admin.expires", Nullable: true, Type: grid.DateTime, FilterOperators: dates},
		{ID: "last_used", LabelKey: "keys.last_used", Type: grid.DateTime, Nullable: true, FilterOperators: dates},
		{ID: "per_minute", LabelKey: "keys.limit", Type: grid.Integer, FilterOperators: []grid.Operator{grid.Eq}},
		{ID: "used", LabelKey: "keys.used", Type: grid.Integer, FilterOperators: []grid.Operator{grid.Eq}},
	}
	for i := range fields[3].Values {
		v := fields[3].Values[i]
		fields[3].Choices = append(fields[3].Choices, grid.Choice{Value: v, LabelKey: "keys." + v})
	}
	grants := map[string]map[grid.Operation]string{}
	for i := range fields {
		f := &fields[i]
		f.ReadOnly = true
		f.Sortable = true
		f.Exposure = orm.Protected
		grants[f.ID] = map[grid.Operation]string{grid.Read: apikey.ReadPermission, grid.SortPermission: apikey.ReadPermission, grid.FilterPermission: apikey.ReadPermission}
	}
	src, err := gridpg.NewProjection(s.db, "SELECT * FROM ("+projection+") account_data(id,name,role,status,expires,last_used,per_minute,used)", grid.Description{Fields: fields})
	if err != nil {
		return nil, err
	}
	// Editing limits requires both grants in the service. Management alone cannot expose this grid.
	policy, err := grid.NewRBACPolicy(s.authz, apikey.ReadPermission, grants, map[string]string{"create": apikey.ManagePermission, "details": apikey.ReadPermission, "edit": apikey.ManagePermission, "delete": apikey.ManagePermission})
	if err != nil {
		return nil, err
	}
	managementAction := func(ctx context.Context, p auth.Principal, _ string, _ grid.Row) (grid.Availability, error) {
		ok, err := s.CanManage(ctx, p)
		return grid.Availability{Enabled: ok}, err
	}
	return grid.New(grid.Config{ID: "service_accounts", TitleKey: "keys.title", ExternalText: true, PersistentQuickFilter: true, DisableQuickSearch: true, PageSize: size, Policy: policy,
		Columns: []string{"name", "role", "status", "per_minute", "used", "last_used", "expires"},
		Fields:  []grid.FieldOptions{{ID: "name", DefaultSort: &grid.DefaultSort{Direction: grid.Asc, Priority: 1}}},
		Identity: &grid.Identity{Resolve: func(_ context.Context, _ auth.Principal, r grid.Row) (string, error) {
			id, ok := r["id"].(string)
			if !ok {
				return "", grid.ErrSource
			}
			return id, nil
		}},
		Actions: []grid.Action{
			{ID: "create", LabelKey: "keys.create", Placement: grid.Toolbar, Enabled: true, Binding: create, Route: "service_accounts.create", HideUnavailable: true, Available: func(ctx context.Context, p auth.Principal, _ string) (grid.Availability, error) {
				ok, err := s.CanManage(ctx, p)
				return grid.Availability{Enabled: ok}, err
			}},
			{ID: "details", LabelKey: "actions.details", Placement: grid.RowPlacement, Enabled: true, Binding: detail, Route: "service_accounts.details"},
			{ID: "edit", LabelKey: "actions.edit", Placement: grid.RowPlacement, Enabled: true, Binding: edit, Route: "service_accounts.edit", HideUnavailable: true,
				CanExecute: managementAction},
			{ID: "delete", LabelKey: "actions.delete", Placement: grid.RowPlacement, Enabled: true, Binding: remove, Route: "service_accounts.delete", HideUnavailable: true, CanExecute: managementAction},
		},
	}, src)
}
