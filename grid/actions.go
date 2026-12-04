package grid

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/gomnium/gomnium/auth"
)

func (g *Grid) configureActions(actions []Action) error {
	if len(actions) > 32 {
		return invalid("too many actions")
	}
	seen := map[string]bool{}
	mappings := map[string]bool{}
	for _, a := range actions {
		if !idPattern.MatchString(a.ID) || seen[a.ID] || !slices.Contains([]Placement{Toolbar, RowPlacement, Selection}, a.Placement) {
			return invalid("duplicate/invalid action ID or placement")
		}
		seen[a.ID] = true
		if a.ViewRoute != "" && (len(a.ViewRoute) > 128 || !keyPattern.MatchString(a.ViewRoute)) {
			return invalid("invalid action view route")
		}
		if a.ID == "create" && a.Placement != Toolbar || slices.Contains([]string{"details", "edit", "delete"}, a.ID) && a.Placement != RowPlacement {
			return invalid("standard action placement")
		}
		nonexecutable := !a.Enabled && a.Binding == nil && a.Route == "" && a.ControllerID == "" && a.AliasFor == "" && !a.Export && a.Available == nil && a.CanExecute == nil && a.EvaluateBatch == nil && len(a.Fields) == 0
		if !nonexecutable {
			if a.Binding == nil {
				return invalid("action requires Controller binding")
			}
			if _, err := a.Binding.Binding(a.Route); err != nil {
				return invalid("action requires finalized Controller binding")
			}
			identity, err := a.Binding.Identity()
			if err != nil {
				return invalid("action requires finalized identity")
			}
			expectedController := a.ControllerID
			if expectedController == "" {
				expectedController = g.controllerID
			}
			expectedAction := a.ID
			if a.AliasFor != "" {
				if !idPattern.MatchString(a.AliasFor) {
					return invalid("invalid explicit action alias")
				}
				expectedAction = a.AliasFor
			}
			if !idPattern.MatchString(expectedController) || identity.ControllerID != expectedController || identity.ActionID != expectedAction {
				return invalid("Controller action identity mismatch")
			}
			mapping := expectedController + ":" + expectedAction + ":" + a.Route
			if mappings[mapping] {
				return invalid("duplicate Controller action mapping")
			}
			mappings[mapping] = true
		}
		if a.Enabled && (a.Placement == RowPlacement || a.Placement == Selection) && g.identity == nil {
			return invalid("row/selection actions require explicit row identity")
		}
		if a.CanExecute != nil && a.EvaluateBatch != nil || a.Placement != RowPlacement && (a.CanExecute != nil || a.EvaluateBatch != nil || len(a.Fields) > 0) || a.Placement == RowPlacement && a.Available != nil {
			return invalid("action predicate placement")
		}
		for _, key := range []string{a.LabelKey, a.DisabledReasonKey} {
			if key != "" && !keyPattern.MatchString(key) {
				return invalid("action locale key")
			}
		}
		for _, v := range []string{a.Icon, a.Emphasis} {
			if len(v) > 64 {
				return invalid("action presentation hint")
			}
		}
		if a.Emphasis != "" && !slices.Contains([]string{"normal", "primary", "danger"}, a.Emphasis) {
			return invalid("action emphasis")
		}
		fields := map[string]bool{}
		for _, id := range a.Fields {
			idx, ok := g.byID[id]
			if !ok || fields[id] || g.fields[idx].Type == Relation {
				return invalid("missing/duplicate action dependency")
			}
			fields[id] = true
		}
		seenReasons := map[string]bool{}
		for _, key := range a.AllowedReasonKeys {
			if !keyPattern.MatchString(key) || seenReasons[key] {
				return invalid("invalid/duplicate action reason key")
			}
			seenReasons[key] = true
		}
		a.AllowedReasonKeys = slices.Clone(a.AllowedReasonKeys)
		a.Fields = slices.Clone(a.Fields)
		g.actions = append(g.actions, a)
	}
	return nil
}
func (g *Grid) allow(ctx context.Context, p auth.Principal, op Operation, field, action string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !g.fieldEligible(p, field) {
		return false, nil
	}
	return g.decision(ctx, p, Access{GridID: g.presentation.ID, Operation: op, Field: field, Action: action})
}
func (g *Grid) actionDescriptors(ctx context.Context, p auth.Principal, rowKey bool) ([]ActionDescriptor, error) {
	out := []ActionDescriptor{}
	for _, a := range g.actions {
		if (a.Placement == RowPlacement || a.Placement == Selection) && !rowKey {
			continue
		}
		if a.Placement == RowPlacement && !g.presentation.RowActions || a.Placement == Selection && !g.presentation.RowSelection {
			continue
		}
		// Resource/action RBAC precedes all developer predicates, even for disabled UI.
		ok, err := g.allow(ctx, p, ActionPermission, "", a.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		avail := Availability{Enabled: a.Enabled}
		if avail.Enabled && a.Available != nil {
			avail, err = a.Available(ctx, p, a.ID)
			if err != nil {
				avail = Availability{}
			}
		}
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if !avail.Enabled && a.HideUnavailable {
			continue
		}
		d := ActionDescriptor{ViewRoute: a.ViewRoute, ID: a.ID, LabelKey: a.LabelKey, Icon: a.Icon, Placement: a.Placement, Route: a.Route, Enabled: avail.Enabled, Confirm: a.Confirm, Emphasis: a.Emphasis, Export: a.Export}
		if !d.Enabled {
			d.ReasonKey = a.reason(avail.ReasonKey)
		}
		out = append(out, d)
	}
	return out, nil
}
func (g *Grid) actionDependencies(ctx context.Context, p auth.Principal, actions []ActionDescriptor) ([]string, map[string]bool, error) {
	fields := []string{}
	blocked := map[string]bool{}
	for _, d := range actions {
		if !d.Enabled || d.Placement != RowPlacement {
			continue
		}
		a := g.action(d.ID)
		for _, id := range a.Fields {
			read, err := g.allow(ctx, p, Read, id, "")
			if err != nil {
				return nil, nil, err
			}
			if !read {
				internal, err := g.allow(ctx, p, InternalPermission, id, "")
				if err != nil {
					return nil, nil, err
				}
				if !internal {
					blocked[a.ID] = true
					break
				}
			}
		}
		if !blocked[a.ID] {
			for _, id := range a.Fields {
				if !slices.Contains(fields, id) {
					fields = append(fields, id)
				}
			}
		}
	}
	return fields, blocked, nil
}
func (g *Grid) action(id string) Action {
	for _, a := range g.actions {
		if a.ID == id {
			return a
		}
	}
	return Action{}
}
func (g *Grid) rowActions(ctx context.Context, p auth.Principal, rows []Row, records []Record, actions []ActionDescriptor, blocked map[string]bool) error {
	for _, d := range actions {
		if d.Placement != RowPlacement {
			continue
		}
		a := g.action(d.ID)
		vals := make([]Availability, len(rows))
		if d.Enabled && !blocked[a.ID] {
			safe := make([]Row, len(rows))
			valid := true
			for i, r := range rows {
				safe[i] = Row{}
				for _, id := range a.Fields {
					v, ok := r[id]
					if !ok {
						valid = false
					}
					safe[i][id] = v
				}
				if _, err := json.Marshal(safe[i]); err != nil {
					valid = false
				}
				safe[i] = cloneJSON(safe[i])
			}
			if valid {
				var err error
				if a.EvaluateBatch != nil {
					vals, err = a.EvaluateBatch(ctx, p, a.ID, safe)
					if err != nil || len(vals) != len(rows) {
						vals = make([]Availability, len(rows))
					}
				} else {
					for i := range rows {
						if err = ctx.Err(); err != nil {
							return err
						}
						if a.CanExecute == nil {
							vals[i].Enabled = true
						} else {
							v, e := a.CanExecute(ctx, p, a.ID, safe[i])
							if e == nil {
								vals[i] = v
							}
						}
					}
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		for i, v := range vals {
			if !v.Enabled && a.HideUnavailable {
				continue
			}
			reason := v.ReasonKey
			v.ReasonKey = ""
			if !v.Enabled {
				v.ReasonKey = a.reason(reason)
			}
			if records[i].Actions == nil {
				records[i].Actions = map[string]Availability{}
			}
			records[i].Actions[a.ID] = v
		}
	}
	return nil
}

func (a Action) reason(key string) string {
	if key != "" && slices.Contains(a.AllowedReasonKeys, key) {
		return key
	}
	return a.DisabledReasonKey
}
