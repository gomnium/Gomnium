package grid

import (
	"maps"
	"slices"
)

// PermissionMapping identifies the existing RBAC grant behind a grid capability.
// Multiple rows may intentionally refer to the same grant.
type PermissionMapping struct {
	Grid       string    `json:"grid"`
	Field      string    `json:"field,omitempty"`
	Relation   string    `json:"relation,omitempty"`
	Operation  Operation `json:"operation"`
	Permission string    `json:"permission"`
	Action     string    `json:"action,omitempty"`
	Route      string    `json:"route,omitempty"`
}

func (g *Grid) PermissionMappings() []PermissionMapping {
	policy, ok := g.policy.(*RBACPolicy)
	if !ok {
		return nil
	}
	id := g.presentation.ID
	out := []PermissionMapping{{Grid: id, Operation: Read, Permission: policy.resource}}
	for _, f := range g.fields {
		for _, op := range slices.Sorted(maps.Keys(policy.fields[f.ID])) {
			switch op {
			case CreatePermission:
				if !f.Views.Create || f.ReadOnly {
					continue
				}
			case UpdatePermission:
				if !f.Views.Update || f.ReadOnly {
					continue
				}
			case SortPermission:
				if !f.Sortable {
					continue
				}
			case FilterPermission:
				if !f.Filterable {
					continue
				}
			case OptionsPermission:
				if f.Relation == nil {
					continue
				}
			case IdentityPermission, InternalPermission:
				continue
			}
			row := PermissionMapping{Grid: id, Field: f.ID, Operation: op, Permission: policy.fields[f.ID][op]}
			if f.Relation != nil {
				row.Relation = f.Relation.Target
			}
			out = append(out, row)
		}
	}
	for _, action := range g.actions {
		if key := policy.actions[action.ID]; key != "" {
			out = append(out, PermissionMapping{Grid: id, Action: action.ID, Route: action.Route, Operation: ActionPermission, Permission: key})
		}
	}
	return out
}
