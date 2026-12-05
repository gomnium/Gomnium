package grid

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gomnium/gomnium/auth"
)

func (g *Grid) configureRelations(options []RelationOptions) error {
	inputs := map[string]bool{}
	for _, r := range options {
		idx, ok := g.byID[r.Field]
		if !ok || g.fields[idx].Relation == nil || r.Target == nil || r.Target == g || r.Binding == nil {
			return invalid("relation option configuration")
		}
		if _, ok := g.relations[r.Field]; ok {
			return invalid("duplicate relation options")
		}
		if _, err := r.Binding.Binding(r.Route); err != nil {
			return invalid("relation options binding")
		}
		for _, id := range []string{r.ValueField, r.LabelField} {
			idx, ok := r.Target.byID[id]
			if !ok || r.Target.fields[idx].Relation != nil {
				return invalid("relation label/value fields")
			}
		}
		value := r.Target.fields[r.Target.byID[r.ValueField]]
		label := r.Target.fields[r.Target.byID[r.LabelField]]
		if value.Nullable || label.Nullable || value.Type != g.fields[idx].Relation.ValueType || !value.Unique && !value.Primary || label.Type != String && !slices.Contains([]Type{LongText, Enum}, label.Type) {
			return invalid("relation label/value type")
		}
		if r.Assignment != nil {
			a := *r.Assignment
			if !fieldPattern.MatchString(a.Input) || inputs[a.Input] || !a.Create && !a.Update {
				return invalid("invalid or duplicate assignment input")
			}
			if i, ok := g.byID[a.Input]; ok && a.Input != r.Field {
				f := g.fields[i]
				if f.Primary || f.ReadOnly || f.Relation != nil || f.Type != value.Type || g.fields[idx].Relation.Multiple {
					return invalid("invalid assignment field")
				}
			}
			inputs[a.Input] = true
			r.Assignment = &a
		}
		g.relations[r.Field] = r
	}
	return nil
}

// A denied target hides the picker without denying the entire parent schema.
func (g *Grid) hasSelector(ctx context.Context, p auth.Principal, r RelationOptions) (bool, error) {
	for _, op := range []Operation{Read, OptionsPermission} {
		if ok, err := g.allow(ctx, p, op, r.Field, ""); !ok || err != nil {
			return false, err
		}
	}
	for _, id := range []string{"", r.ValueField, r.LabelField} {
		if ok, err := r.Target.allow(ctx, p, Read, id, ""); !ok || err != nil {
			return false, err
		}
	}
	return true, nil
}

// Called only after resource and selector access is established. If a separate
// scalar backs the relation, both the edge and the scalar must permit the write.
func (g *Grid) mayAssign(ctx context.Context, p auth.Principal, r RelationOptions, op Operation) (bool, error) {
	a := r.Assignment
	if a == nil || !(a.Create && op == CreatePermission || a.Update && op == UpdatePermission) {
		return false, nil
	}
	if i, ok := g.byID[a.Input]; ok && a.Input != r.Field {
		if !writable(g.fields[i], op) {
			return false, nil
		}
		if ok, err := g.allow(ctx, p, Read, a.Input, ""); !ok || err != nil {
			return false, err
		}
		if ok, err := g.allow(ctx, p, op, a.Input, ""); !ok || err != nil {
			return false, err
		}
	}
	return g.allow(ctx, p, op, r.Field, "")
}

type OptionsRequest struct {
	Page     int         `json:"page,omitempty"`
	PageSize int         `json:"pageSize,omitempty"`
	Search   string      `json:"q,omitempty"`
	Filters  *Expression `json:"filters,omitempty"`
}
type Option struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}
type OptionsPage struct {
	Version    string     `json:"version"`
	Options    []Option   `json:"options"`
	Pagination Pagination `json:"pagination"`
}

// Options authorizes the edge, target resource and target label/value fields.
// A dedicated target Grid source must enforce any relationship-specific scope.
// No caller-controlled traversal, label templates or collection expansion exists.
func (g *Grid) Options(ctx context.Context, p auth.Principal, field string, r OptionsRequest) (OptionsPage, error) {
	relation, ok := g.relations[field]
	// Authorize the parent edge before disclosing whether its selector exists.
	parent, err := g.optionPermissions(ctx, p, []Access{{GridID: g.presentation.ID, Operation: Read}, {GridID: g.presentation.ID, Operation: Read, Field: field}, {GridID: g.presentation.ID, Operation: OptionsPermission, Field: field}})
	if err != nil {
		return OptionsPage{}, err
	}
	for _, v := range parent {
		if !v {
			return OptionsPage{}, ErrDenied
		}
	}
	if !ok {
		return OptionsPage{}, queryError("relation options not configured")
	}
	return relation.Target.optionsPage(ctx, p, relation, r)
}

// optionPermissions deliberately loads only this selector's checks. It never
// generates a table schema, resolves public row identities or evaluates actions.
func (g *Grid) optionPermissions(ctx context.Context, p auth.Principal, checks []Access) ([]bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var decisions []bool
	var err error
	if bulk, ok := g.policy.(BulkPolicy); ok {
		decisions, err = bulk.AllowMany(ctx, p, checks)
	} else {
		decisions = make([]bool, len(checks))
		for i, c := range checks {
			decisions[i], err = g.policy.Allow(ctx, p, c)
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if len(decisions) != len(checks) {
		return nil, ErrConfiguration
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	for i, check := range checks {
		decisions[i] = decisions[i] && g.fieldEligible(p, check.Field)
	}
	return decisions, nil
}
func (g *Grid) optionsPage(ctx context.Context, p auth.Principal, relation RelationOptions, r OptionsRequest) (OptionsPage, error) {
	if _, err := json.Marshal(r); err != nil {
		return OptionsPage{}, queryError("invalid JSON relation query")
	}
	if err := g.validateExpression(r.Filters, nil); err != nil {
		return OptionsPage{}, err
	}
	filters := cloneJSON(r.Filters)
	if len(r.Search) > MaxText || !utf8.ValidString(r.Search) || strings.ContainsRune(r.Search, 0) {
		return OptionsPage{}, queryError("invalid relation search")
	}
	if r.Search != "" {
		label := g.fields[g.byID[relation.LabelField]]
		op := ContainsFold
		if !slices.Contains(label.FilterOperators, op) {
			op = Contains
		}
		raw, _ := json.Marshal(r.Search)
		search := Expression{Field: relation.LabelField, Operator: op, Value: raw}
		if filters == nil {
			filters = &search
		} else {
			filters = &Expression{And: []Expression{*filters, search}}
		}
	}
	if err := g.validateExpression(filters, nil); err != nil {
		return OptionsPage{}, err
	}
	filterIDs := map[string]bool{}
	var visit func(*Expression)
	visit = func(e *Expression) {
		if e == nil {
			return
		}
		if e.Field != "" {
			filterIDs[e.Field] = true
		}
		for _, v := range e.And {
			visit(&v)
		}
		for _, v := range e.Or {
			visit(&v)
		}
	}
	visit(filters)
	checks := []Access{{GridID: g.presentation.ID, Operation: Read}}
	fields := []string{relation.ValueField}
	if relation.LabelField != relation.ValueField {
		fields = append(fields, relation.LabelField)
	}
	for _, id := range fields {
		checks = append(checks, Access{GridID: g.presentation.ID, Operation: Read, Field: id})
	}
	// Field order makes authorization plans reproducible even with OR groups.
	for _, f := range g.fields {
		if filterIDs[f.ID] {
			checks = append(checks, Access{GridID: g.presentation.ID, Operation: Read, Field: f.ID}, Access{GridID: g.presentation.ID, Operation: FilterPermission, Field: f.ID})
		}
	}
	decisions, err := g.optionPermissions(ctx, p, checks)
	if err != nil {
		return OptionsPage{}, err
	}
	for _, v := range decisions {
		if !v {
			return OptionsPage{}, ErrDenied
		}
	}
	if r.Page == 0 {
		r.Page = 1
	}
	if r.PageSize == 0 {
		r.PageSize = g.presentation.PageSize
	}
	if r.Page < 1 || r.PageSize < 1 || r.PageSize > g.presentation.MaxPageSize || !slices.Contains(g.presentation.AllowedPageSizes, r.PageSize) || r.Page-1 > math.MaxInt/r.PageSize {
		return OptionsPage{}, queryError("invalid page or page size")
	}
	c := Criteria{Fields: fields, Filter: filters, StableOrder: slices.Clone(g.stableOrder), Limit: r.PageSize + 1, Offset: (r.Page - 1) * r.PageSize}
	pagination := Pagination{Page: r.Page, PageSize: r.PageSize, HasPrevious: r.Page > 1}
	if g.presentation.Count {
		cc := cloneJSON(c)
		cc.Limit = 0
		cc.Offset = 0
		n, e := g.source.(Counter).Count(ctx, p, cc)
		if e != nil {
			return OptionsPage{}, ErrSource
		}
		if n < 0 {
			return OptionsPage{}, ErrSource
		}
		pages := n / r.PageSize
		if n%r.PageSize > 0 {
			pages++
		}
		pagination.TotalRows = &n
		pagination.TotalPages = &pages
	}
	if err = ctx.Err(); err != nil {
		return OptionsPage{}, err
	}
	rows, err := g.source.Fetch(ctx, p, cloneJSON(c))
	if err != nil {
		return OptionsPage{}, ErrSource
	}
	if len(rows) > c.Limit {
		return OptionsPage{}, ErrSource
	}
	pagination.HasNext = len(rows) > r.PageSize
	if pagination.HasNext {
		rows = rows[:r.PageSize]
	}
	if pagination.TotalPages != nil {
		pagination.HasNext = r.Page < *pagination.TotalPages
	}
	out := OptionsPage{Version: Version, Options: []Option{}, Pagination: pagination}
	size := 0
	for _, row := range rows {
		values := map[string]any{}
		for _, id := range fields {
			value, ok := row[id]
			if !ok {
				return OptionsPage{}, ErrSource
			}
			raw, e := json.Marshal(value)
			size += len(raw)
			if e != nil || len(raw) > 65536 || size > MaxResponseBytes || validateOutput(g.fields[g.byID[id]], raw) != nil {
				return OptionsPage{}, ErrSource
			}
			d := json.NewDecoder(strings.NewReader(string(raw)))
			d.UseNumber()
			var detached any
			if d.Decode(&detached) != nil {
				return OptionsPage{}, ErrSource
			}
			values[id] = detached
		}
		label, ok := values[relation.LabelField].(string)
		if !ok {
			return OptionsPage{}, ErrSource
		}
		out.Options = append(out.Options, Option{Value: values[relation.ValueField], Label: label})
	}
	if err := ctx.Err(); err != nil {
		return OptionsPage{}, err
	}
	return out, nil
}
