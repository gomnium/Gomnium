package grid

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/gomnium/gomnium/orm"
	"maps"
	"slices"
)

// PermissionMapping identifies the existing RBAC grant behind a grid capability.
// Multiple rows may intentionally refer to the same grant.
type PermissionMapping struct {
	Export     bool      `json:"export,omitempty"`
	LabelKey   string    `json:"labelKey,omitempty"`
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
				assignment := g.relations[f.ID].Assignment
				if (!f.Views.Create || f.ReadOnly) && (assignment == nil || !assignment.Create) {
					continue
				}
			case UpdatePermission:
				assignment := g.relations[f.ID].Assignment
				if (!f.Views.Update || f.ReadOnly) && (assignment == nil || !assignment.Update) {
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
			out = append(out, PermissionMapping{Grid: id, Action: action.ID, Export: action.Export, LabelKey: action.LabelKey, Route: action.Route, Operation: ActionPermission, Permission: key})
		}
	}
	return out
}

// ReviewField describes a configurable user-facing field at its current schema revision.
type ReviewField struct {
	ModelRequired        bool   `json:"modelRequired,omitempty"`
	ConfigurableRequired bool   `json:"configurableRequired,omitempty"`
	RelationKind         string `json:"relationKind,omitempty"`
	RelationTarget       string `json:"relationTarget,omitempty"`
	ID                   string `json:"id"`
	Label                string `json:"label"`
	Revision             string `json:"revision"`
	View                 bool   `json:"view"`
	Create               bool   `json:"create"`
	Update               bool   `json:"update"`
}

func (g *Grid) ReviewFields() (string, []ReviewField) {
	var out []ReviewField
	assignmentInputs := map[string]bool{}
	for id, relation := range g.relations {
		if relation.Assignment != nil && relation.Assignment.Input != id {
			assignmentInputs[relation.Assignment.Input] = true
		}
	}
	for _, f := range g.fields {
		if f.Exposure == orm.Private {
			continue
		}
		r := ReviewField{ID: f.ID, Label: f.Label, View: f.Views.Table || f.Views.Detail, Create: f.Views.Create && !f.ReadOnly, Update: f.Views.Update && !f.ReadOnly}
		r.ModelRequired = f.Required
		r.ConfigurableRequired = g.requiredInputs[f.ID]
		if assignmentInputs[f.ID] {
			r.Create, r.Update = false, false
		}
		if f.Relation != nil {
			r.RelationKind, r.RelationTarget = f.Relation.Kind, f.Relation.Target
			if assignment := g.relations[f.ID].Assignment; assignment != nil {
				r.Create, r.Update = assignment.Create, assignment.Update
				if i, ok := g.byID[assignment.Input]; ok {
					r.ModelRequired = r.ModelRequired || g.fields[i].Required
				}
			}
		}
		if !r.View && !r.Create && !r.Update {
			continue
		}
		signature, _ := json.Marshal([]any{f.ID, f.Type, f.JSONType, f.Exposure, f.Primary, f.Relation, r.View, r.Create, r.Update})
		r.Revision = fmt.Sprintf("%x", sha256.Sum256(signature))
		out = append(out, r)
	}
	return g.presentation.ID, out
}
