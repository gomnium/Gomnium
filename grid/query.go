package grid

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gomnium/gomnium/auth"
)

// Requirement is additional to the model constraint and independent for each write.
type Requirement struct {
	Create bool `json:"create,omitempty"`
	Update bool `json:"update,omitempty"`
}
type RequirementResolver func(context.Context, auth.Principal, string, []ReviewField) (map[string]Requirement, error)

// SetRequirementResolver is called during startup, before serving requests.
func (g *Grid) SetRequirementResolver(resolve RequirementResolver) { g.resolveRequirements = resolve }
func (g *Grid) RoleRequirements(ctx context.Context, p auth.Principal) (map[string]Requirement, error) {
	if len(g.requiredInputs) == 0 || g.resolveRequirements == nil {
		return nil, nil
	}
	id, fields := g.ReviewFields()
	return g.resolveRequirements(ctx, p, id, fields)
}

// RequiredFieldError identifies an absent value without exposing the submitted data.
type RequiredFieldError struct{ Field string }

func (e *RequiredFieldError) Error() string { return "required field: " + e.Field }

// ValidateRequired checks the final record after merging a partial update.
// The caller supplies relation assignments under their grid field IDs.
func ValidateRequired(rules map[string]Requirement, op Operation, values map[string]any) error {
	for id, rule := range rules {
		if !(op == CreatePermission && rule.Create || op == UpdatePermission && rule.Update) {
			continue
		}
		raw, err := json.Marshal(values[id])
		if err != nil {
			return err
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		missing := value == nil
		switch v := value.(type) {
		case string:
			missing = strings.TrimSpace(v) == ""
		case []any:
			missing = len(v) == 0
		}
		if missing {
			return &RequiredFieldError{Field: id}
		}
	}
	return nil
}

type permissions struct{ read, filter, sort, export map[string]bool }

func (g *Grid) permissions(ctx context.Context, p auth.Principal) (permissions, error) {
	perms := permissions{map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}}
	ok, err := g.allow(ctx, p, Read, "", "")
	if err != nil {
		return perms, err
	}
	if !ok {
		return perms, ErrDenied
	}
	for _, f := range g.fields {
		ok, err := g.allow(ctx, p, Read, f.ID, "")
		if err != nil {
			return perms, err
		}
		perms.read[f.ID] = ok
		if !ok {
			continue
		}
		for _, v := range []struct {
			op Operation
			m  map[string]bool
		}{{FilterPermission, perms.filter}, {SortPermission, perms.sort}, {ExportPermission, perms.export}} {
			ok, err := g.allow(ctx, p, v.op, f.ID, "")
			if err != nil {
				return perms, err
			}
			v.m[f.ID] = ok
		}
	}
	return perms, nil
}

// Schema applies fresh policy and returns a detached, deterministic user-specific
// schema. Its hash covers only authorized metadata; private field changes cannot
// be inferred from a global hash. Do not share responses between users.
func (g *Grid) Schema(ctx context.Context, p auth.Principal) (Schema, error) {
	return g.schemaAuthorized(authorizationContext(ctx, p), p)
}

// SchemaForView projects the caller's readable fields onto one configured view.
// The caller must enforce the action grant before serving its form or data.
// The revision is shared with query responses so clients can detect stale schemas.
func (g *Grid) SchemaForView(ctx context.Context, p auth.Principal, view View) (Schema, error) {
	switch view {
	case Table, Create, Detail, Update, Export:
	default:
		return Schema{}, ErrQuery
	}
	schema, err := g.Schema(ctx, p)
	if err != nil {
		return Schema{}, err
	}
	fields := schema.Fields[:0]
	for _, field := range schema.Fields {
		include := false
		switch view {
		case Table:
			include = field.Views.Table
		case Detail:
			include = field.Views.Detail
		case Export:
			include = field.Views.Export
		case Create:
			include = field.Views.Create
		case Update:
			include = g.fields[g.byID[field.ID]].Views.Update
			field.ReadOnly = field.ReadOnly || !field.Views.Update
		}
		// Relation selectors can write a separate assignment input (for example
		// department_id) while the relation itself remains read-only.
		if field.Relation != nil && field.Relation.Assignment != nil {
			assignment := field.Relation.Assignment
			include = include || (view == Create && assignment.Create) || (view == Update && (assignment.Update || field.Views.Detail))
		}
		if include {
			fields = append(fields, field)
		}
	}
	schema.Fields = fields
	if view != Table {
		schema.Columns = nil
		schema.DefaultSort = nil
		schema.Actions = nil
	}
	return schema, nil
}
func (g *Grid) schemaAuthorized(ctx context.Context, p auth.Principal) (Schema, error) {
	perms, err := g.permissions(ctx, p)
	if err != nil {
		return Schema{}, err
	}
	return g.schema(ctx, p, perms)
}
func (g *Grid) schema(ctx context.Context, p auth.Principal, perms permissions) (Schema, error) {
	requirements, err := g.RoleRequirements(ctx, p)
	if err != nil {
		return Schema{}, err
	}
	effectiveSort := map[string]bool{}
	rowKey, err := g.identityAllowed(ctx, p)
	if err != nil {
		return Schema{}, err
	}
	out := Schema{RowKey: rowKey, Version: Version, Grid: cloneJSON(g.presentation), Fields: []Field{}, Columns: []string{}, DefaultSort: []Sort{}}
	out.Grid.RowSelection = out.Grid.RowSelection && rowKey
	out.Grid.RowActions = out.Grid.RowActions && rowKey
	assignments := map[string]AssignmentDescriptor{}
	for _, src := range g.fields {
		if !perms.read[src.ID] {
			continue
		}
		f := cloneJSON(src)
		f.RoleRequired = requirements[f.ID]
		f.Sortable = f.Sortable && perms.sort[f.ID]
		if mapped := g.sortMappings[f.ID]; mapped != "" {
			f.Sortable = f.Sortable && perms.read[mapped] && perms.sort[mapped]
			directions := []Direction{}
			target := g.fields[g.byID[mapped]]
			for _, direction := range f.SortDirections {
				if target.Sortable && slices.Contains(target.SortDirections, direction) {
					directions = append(directions, direction)
				}
			}
			f.SortDirections = directions
			f.Sortable = f.Sortable && len(directions) > 0
		}
		effectiveSort[f.ID] = f.Sortable
		f.Filterable = f.Filterable && perms.filter[f.ID] && g.presentation.Filtering
		f.Searchable = f.Searchable && f.Filterable && g.presentation.QuickSearch
		if !f.Sortable {
			f.SortDirections = nil
			f.DefaultSort = nil
		}
		if !f.Filterable {
			f.FilterOperators = nil
		}
		for _, v := range []struct {
			op    Operation
			value *bool
		}{{CreatePermission, &f.Views.Create}, {UpdatePermission, &f.Views.Update}} {
			if *v.value {
				allowed, err := g.allow(ctx, p, v.op, f.ID, "")
				if err != nil {
					return Schema{}, err
				}
				*v.value = allowed && !f.ReadOnly
			}
		}
		f.Views.Export = f.Views.Export && perms.export[f.ID]
		if f.Relation != nil {
			f.Relation.OptionsRoute = ""
			f.Relation.AllowedFields = nil
			f.Relation.Assignment = nil
			if r, ok := g.relations[f.ID]; ok {
				allowed, err := g.hasSelector(ctx, p, r)
				if err != nil {
					return Schema{}, err
				}
				if allowed {
					f.Relation.OptionsRoute = r.Route
					f.Relation.AllowedFields = []string{r.ValueField, r.LabelField}
					if a := r.Assignment; a != nil {
						_, scalar := g.byID[a.Input]
						if !scalar || perms.read[a.Input] {
							d := AssignmentDescriptor{Input: a.Input, ValueField: r.ValueField, LabelField: r.LabelField}
							if d.Create, err = g.mayAssign(ctx, p, r, CreatePermission); err != nil {
								return Schema{}, err
							}
							if d.Update, err = g.mayAssign(ctx, p, r, UpdatePermission); err != nil {
								return Schema{}, err
							}
							f.Relation.Assignment = &d
							assignments[a.Input] = d
						}
					}
				}
			}
		}
		out.Fields = append(out.Fields, f)
		if f.Views.Table {
			out.Columns = append(out.Columns, f.ID)
		}
	}
	// A raw FK must not remain writable when its picker was denied.
	for i := range out.Fields {
		f := &out.Fields[i]
		if edge, ok := g.writeInputs[f.ID]; ok && edge != f.ID {
			a := assignments[f.ID]
			f.Views.Create, f.Views.Update = a.Create, a.Update
		}
	}
	for _, s := range g.sort {
		if effectiveSort[s.Field] {
			out.DefaultSort = append(out.DefaultSort, s)
		}
	}
	actions, err := g.actionDescriptors(ctx, p, rowKey)
	out.Actions = actions
	if err != nil {
		return Schema{}, err
	}
	out.SchemaVersion = hashSchema(out)
	return out, nil
}

// Query executes a table page. ExportPage uses the same bounded query contract
// with the additional export allowlist; it never enables unlimited fetching.
func (g *Grid) Query(ctx context.Context, p auth.Principal, r Request) (Page, error) {
	return g.query(ctx, p, r, Table)
}
func (g *Grid) ExportPage(ctx context.Context, p auth.Principal, r Request) (Page, error) {
	return g.query(ctx, p, r, Export)
}
func (g *Grid) query(ctx context.Context, p auth.Principal, r Request, view View) (Page, error) {
	return g.queryAuthorized(authorizationContext(ctx, p), p, r, view)
}
func (g *Grid) queryAuthorized(ctx context.Context, p auth.Principal, r Request, view View) (Page, error) {
	perms, err := g.permissions(ctx, p)
	if err != nil {
		return Page{}, err
	}
	schema, err := g.schema(ctx, p, perms)
	if err != nil {
		return Page{}, err
	}
	if _, e := json.Marshal(r); e != nil {
		return Page{}, queryError("invalid JSON query")
	}
	if err = g.validateExpression(r.Filters, perms.filter); err != nil {
		return Page{}, err
	}
	r = cloneJSON(r)
	if r.Page == 0 {
		r.Page = 1
	}
	if r.PageSize == 0 {
		r.PageSize = g.presentation.PageSize
	}
	if r.Page < 1 || r.PageSize < 1 || r.PageSize > g.presentation.MaxPageSize || !slices.Contains(g.presentation.AllowedPageSizes, r.PageSize) || r.Page-1 > math.MaxInt/r.PageSize {
		return Page{}, queryError("invalid page or page size")
	}
	if !g.presentation.Pagination && (r.Page != 1 || r.PageSize != g.presentation.PageSize) {
		return Page{}, queryError("pagination disabled")
	}
	if r.Sort == nil {
		r.Sort = slices.Clone(schema.DefaultSort)
	}
	if err = g.validateSort(r.Sort, perms.sort); err != nil {
		return Page{}, err
	}
	if r.Filters != nil && (!g.presentation.Filtering || !g.presentation.AdvancedFilter) {
		return Page{}, queryError("advanced filtering disabled")
	}
	if err = g.validateExpression(r.Filters, perms.filter); err != nil {
		return Page{}, err
	}
	filter := r.Filters
	if r.Search != "" {
		if !g.presentation.QuickSearch || len(r.Search) > MaxText || !utf8.ValidString(r.Search) || strings.ContainsRune(r.Search, 0) {
			return Page{}, queryError("invalid quick search")
		}
		children := []Expression{}
		for _, f := range g.fields {
			if f.Searchable && f.Filterable && perms.read[f.ID] && perms.filter[f.ID] {
				op := ContainsFold
				if !slices.Contains(f.FilterOperators, op) {
					op = Contains
				}
				raw, _ := json.Marshal(r.Search)
				children = append(children, Expression{Field: f.ID, Operator: op, Value: raw})
			}
		}
		if len(children) == 0 {
			return Page{}, ErrDenied
		}
		search := Expression{Or: children}
		if filter != nil {
			filter = &Expression{And: []Expression{*filter, search}}
		} else {
			filter = &search
		}
		// Composition is bounded too, rather than giving quick search a second budget.
		if err = g.validateExpression(filter, perms.filter); err != nil {
			return Page{}, err
		}
	}
	fields := []string{}
	projection := []Field{}
	for _, f := range g.fields {
		visible := f.Views.Table
		if view == Export {
			visible = f.Views.Export && perms.export[f.ID]
		}
		if visible && f.Type != Relation && perms.read[f.ID] {
			fields = append(fields, f.ID)
			projection = append(projection, f)
		}
	}
	if len(fields) == 0 {
		return Page{}, ErrDenied
	}
	actions := schema.Actions
	blocked := map[string]bool{}
	if view == Export {
		actions = nil
	} else {
		var deps []string
		deps, blocked, err = g.actionDependencies(ctx, p, actions)
		if err != nil {
			return Page{}, err
		}
		for _, id := range deps {
			if !slices.Contains(fields, id) {
				fields = append(fields, id)
			}
		}
	}
	keyEnabled := view == Table && schema.RowKey
	if keyEnabled {
		for _, id := range g.identity.Fields {
			if !slices.Contains(fields, id) {
				fields = append(fields, id)
			}
		}
	}
	c := Criteria{Fields: fields, Filter: filter, Sort: slices.Clone(r.Sort), StableOrder: slices.Clone(g.stableOrder), Limit: r.PageSize + 1, Offset: (r.Page - 1) * r.PageSize}

	for i := range c.Sort {
		if target := g.sortMappings[c.Sort[i].Field]; target != "" {
			if !perms.read[target] || !perms.sort[target] {
				return Page{}, ErrDenied
			}
			c.Sort[i].Field = target
		}
	}
	pagination := Pagination{Page: r.Page, PageSize: r.PageSize, HasPrevious: r.Page > 1}
	if g.presentation.Count {
		cc := cloneJSON(c)
		cc.Limit = 0
		cc.Offset = 0
		count, err := g.source.(Counter).Count(ctx, p, cc)
		if err != nil {
			return Page{}, fmt.Errorf("%w: %w", ErrSource, err)
		}
		if count < 0 {
			return Page{}, ErrSource
		}
		pages := count / r.PageSize
		if count%r.PageSize > 0 {
			pages++
		}
		pagination.TotalRows = &count
		pagination.TotalPages = &pages
	}
	if err = ctx.Err(); err != nil {
		return Page{}, err
	}
	rows, err := g.source.Fetch(ctx, p, cloneJSON(c))
	if err != nil {
		return Page{}, fmt.Errorf("%w: %w", ErrSource, err)
	}
	if len(rows) > c.Limit {
		return Page{}, ErrSource
	}
	keys := []string(nil)
	if keyEnabled {
		keys, err = g.rowKeys(ctx, p, rows)
		if err != nil {
			return Page{}, err
		}
	}
	pagination.HasNext = len(rows) > r.PageSize
	if pagination.HasNext {
		rows = rows[:r.PageSize]
	}
	if pagination.TotalPages != nil {
		pagination.HasNext = r.Page < *pagination.TotalPages
	}
	records := make([]Record, len(rows))
	responseBytes := 0
	for i, row := range rows {
		records[i].Values = Row{}
		if keyEnabled {
			records[i].Key = keys[i]
		}
		for _, f := range projection {
			value, ok := row[f.ID]
			if !ok {
				return Page{}, ErrSource
			}
			raw, e := json.Marshal(value)
			responseBytes += len(raw)
			if e != nil || len(raw) > 65536 || responseBytes > MaxResponseBytes {
				return Page{}, ErrSource
			}
			if string(raw) == "null" {
				if !f.Nullable && f.Type != JSON {
					return Page{}, ErrSource
				}
			} else if f.Type == Set {
				var vals []string
				if json.Unmarshal(raw, &vals) != nil {
					return Page{}, ErrSource
				}
				seen := map[string]bool{}
				if f.MinSelections != nil && len(vals) < *f.MinSelections || f.MaxSelections != nil && len(vals) > *f.MaxSelections {
					return Page{}, ErrSource
				}
				for _, v := range vals {
					if seen[v] || !slices.Contains(f.Values, v) {
						return Page{}, ErrSource
					}
					seen[v] = true
				}
			} else if f.Type != JSON {
				if e = validateOutput(f, raw); e != nil {
					return Page{}, ErrSource
				}
			}
			var detached any
			d := json.NewDecoder(strings.NewReader(string(raw)))
			d.UseNumber()
			if d.Decode(&detached) != nil {
				return Page{}, ErrSource
			}
			records[i].Values[f.ID] = detached
		}
	}
	if err = g.rowActions(ctx, p, rows, records, actions, blocked); err != nil {
		return Page{}, err
	}
	if err = ctx.Err(); err != nil {
		return Page{}, err
	}
	cols := make([]string, len(projection))
	for i, f := range projection {
		cols[i] = f.ID
	}
	return Page{Columns: cols, Version: Version, GridID: g.presentation.ID, SchemaVersion: schema.SchemaVersion, Rows: records, Pagination: pagination, Applied: r, Actions: actions}, nil
}
func validateOutput(f Field, raw json.RawMessage) error {
	// Output strings may be longer than filter inputs; bound them separately.
	if f.Type == String || f.Type == LongText {
		var s string
		if json.Unmarshal(raw, &s) != nil || !utf8.ValidString(s) {
			return ErrSource
		}
		return nil
	}
	return validateValue(f, raw)
}
