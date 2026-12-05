package grid

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/orm"
)

var (
	ErrInput      = errors.New("grid: invalid write input")
	ErrAssignment = errors.New("grid: invalid relation assignment")
)

func writable(f Field, op Operation) bool {
	return !f.ReadOnly && !f.Primary && (op == CreatePermission && f.Views.Create || op == UpdatePermission && f.Views.Update)
}

func (g *Grid) configureWrites(ids []string) error {
	if ids == nil {
		return nil
	}
	g.writeInputs = make(map[string]string, len(ids))
	for _, id := range ids {
		i, ok := g.byID[id]
		if !ok {
			return invalid("unknown write field " + id)
		}
		f := g.fields[i]
		input := id
		if f.Relation != nil {
			a := g.relations[id].Assignment
			if a == nil {
				return invalid("missing assignment for " + id)
			}
			input = a.Input
		} else if !writable(f, CreatePermission) && !writable(f, UpdatePermission) {
			return invalid("read-only write field " + id)
		}
		if g.writeInputs[input] != "" {
			return invalid("duplicate write input " + input)
		}
		g.writeInputs[input] = id
	}
	for i := range g.fields {
		f := &g.fields[i]
		if a := g.relations[f.ID].Assignment; a != nil && g.writeInputs[a.Input] != f.ID {
			return invalid("assignment missing from WriteFields")
		}
		if f.Relation != nil || g.writeInputs[f.ID] == "" {
			f.Views.Create, f.Views.Update = false, false
		}
	}
	return nil
}

// PreparedWrite holds a detached, request-local snapshot. Call Validate inside
// the record transaction before applying the original typed input. A prepared
// write must never be reused across requests or principals.
type PreparedWrite struct {
	grid      *Grid
	principal auth.Principal
	op        Operation
	values    map[string]json.RawMessage
	required  map[string]Requirement
	targets   map[string][]json.RawMessage
}

// PrepareWrite authorizes and validates one explicit create/update DTO. Only
// properties present in its JSON encoding are submitted. Nullable inputs must
// preserve explicit null, and omitted fields must be absent from the encoding.
// The caller authorizes the action and record and owns the transaction.
func (g *Grid) PrepareWrite(ctx context.Context, p auth.Principal, op Operation, input any) (*PreparedWrite, error) {
	if g == nil || g.writeInputs == nil || op != CreatePermission && op != UpdatePermission {
		return nil, ErrConfiguration
	}
	ctx = authorizationContext(ctx, p)
	body, err := json.Marshal(input)
	if err != nil {
		return nil, ErrInput
	}
	var values map[string]json.RawMessage
	if json.Unmarshal(body, &values) != nil || len(values) == 0 {
		return nil, ErrInput
	}
	// Finish authorization before any value checks or target lookups. Bulk
	// policies resolve once per participating grid, regardless of field count.
	keys := slices.Sorted(maps.Keys(values))
	for _, key := range keys {
		id, ok := g.writeInputs[key]
		if !ok {
			return nil, ErrInput
		}
		if err := g.authorizeField(ctx, p, id, op); err != nil {
			return nil, err
		}
	}
	w := &PreparedWrite{grid: g, principal: p, op: op, values: values, targets: map[string][]json.RawMessage{}}
	for _, key := range keys {
		id, raw := g.writeInputs[key], values[key]
		f := g.fields[g.byID[id]]
		if f.Relation == nil {
			if !validInput(f, raw) {
				return nil, ErrInput
			}
			continue
		}
		if i, ok := g.byID[key]; ok && key != id {
			if !validInput(g.fields[i], raw) {
				return nil, ErrAssignment
			}
			f.Nullable = g.fields[i].Nullable
		}
		r := g.relations[id]
		ids, err := assignmentValues(f, r.Target.fields[r.Target.byID[r.ValueField]], raw)
		if err != nil {
			return nil, err
		}
		if len(ids) != 0 {
			w.targets[id] = ids
		}
	}
	if op == CreatePermission {
		for key, id := range g.writeInputs {
			if _, supplied := values[key]; supplied {
				continue
			}
			f := g.fields[g.byID[id]]
			if a := g.relations[id].Assignment; a != nil {
				if !a.Create {
					continue
				}
				if i, ok := g.byID[key]; ok && key != id && g.fields[i].Required {
					f = g.fields[i]
				}
			} else if !f.Views.Create {
				continue
			}
			if f.Required && len(f.Default) == 0 {
				return nil, ErrInput
			}
		}
	}
	required, err := g.RoleRequirements(ctx, p)
	if err != nil {
		return nil, err
	}
	w.required = maps.Clone(required)
	return w, nil
}

// NeedsCurrent reports whether an omitted relation or scalar needs its existing
// value for a role-required PATCH. This avoids loading every edge on each edit.
func (w *PreparedWrite) NeedsCurrent(field string) bool {
	if w.op != UpdatePermission || !w.required[field].Update {
		return false
	}
	if a := w.grid.relations[field].Assignment; a != nil {
		field = a.Input
	}
	_, set := w.values[field]
	return !set
}

// AssignmentCounter lets a custom target source validate IDs using the caller's
// transaction. It must apply the same principal scope as the options lookup.
type AssignmentCounter interface {
	CountAssignments(context.Context, auth.Principal, any, Criteria) (int, error)
}

// Validate checks the final role-required values and submitted relation IDs.
// current holds loaded values by field ID or foreign key. Pass nil on create.
// tx is a borrowed target client. With nil, the target's ordinary scoped Counter
// is used. An unsupported transaction is rejected, never silently ignored.
func (w *PreparedWrite) Validate(ctx context.Context, current map[string]any, tx any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w == nil || w.grid == nil {
		return ErrConfiguration
	}
	if len(w.required) > 0 {
		effective := map[string]any{}
		if w.op == UpdatePermission {
			maps.Copy(effective, current)
		}
		for key, id := range w.grid.writeInputs {
			if v, ok := w.values[key]; ok {
				effective[key], effective[id] = v, v
			} else if key != id {
				if v, ok := effective[key]; ok {
					effective[id] = v
				}
			}
		}
		if err := ValidateRequired(w.required, w.op, effective); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(w.targets)) {
		r := w.grid.relations[id]
		ids := w.targets[id]
		raw, _ := json.Marshal(ids)
		c := Criteria{Filter: &Expression{Field: r.ValueField, Operator: In, Value: raw}}
		var n int
		var err error
		if counter, ok := r.Target.source.(AssignmentCounter); ok && tx != nil {
			n, err = counter.CountAssignments(ctx, w.principal, tx, c)
		} else if counter, ok := r.Target.source.(Counter); ok && tx == nil {
			n, err = counter.Count(ctx, w.principal, c)
		} else {
			return ErrConfiguration
		}
		if errors.Is(err, ErrQuery) {
			return ErrAssignment
		}
		if err != nil {
			return err
		}
		if n != len(ids) {
			return ErrAssignment
		}
	}
	return ctx.Err()
}

func assignmentValues(f, target Field, raw json.RawMessage) ([]json.RawMessage, error) {
	if bytes.Equal(raw, []byte("null")) {
		if !f.Required && f.Nullable && !f.Relation.Multiple {
			return nil, nil
		}
		return nil, ErrAssignment
	}
	ids := []json.RawMessage{raw}
	if f.Relation.Multiple {
		if json.Unmarshal(raw, &ids) != nil || len(ids) > MaxValues || len(ids) == 0 && f.Required {
			return nil, ErrAssignment
		}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[string(id)] || !validInput(target, id) {
			return nil, ErrAssignment
		}
		seen[string(id)] = true
	}
	return ids, nil
}

// Query values deliberately have different text limits and range rules.
// Validate write constraints from the generated inventory without widening them.
func validInput(f Field, raw json.RawMessage) bool {
	if bytes.Equal(raw, []byte("null")) {
		return f.Nullable && !f.Required
	}
	switch f.Type {
	case JSON:
		return json.Valid(raw)
	case Set:
		min, max := 0, len(f.Values)
		if f.MinSelections != nil {
			min = *f.MinSelections
		}
		if f.Required && min == 0 {
			min = 1
		}
		if f.MaxSelections != nil {
			max = *f.MaxSelections
		}
		var set orm.Set
		return json.Unmarshal(raw, &set) == nil && orm.ValidateSet(string(set), f.Values, min, max) == nil
	case String, LongText:
		var v string
		if json.Unmarshal(raw, &v) != nil || strings.ContainsRune(v, 0) || f.Required && strings.TrimSpace(v) == "" ||
			f.MinLength != nil && len(v) < *f.MinLength || f.MaxLength != nil && len(v) > *f.MaxLength {
			return false
		}
		if f.Pattern != "" {
			ok, err := regexp.MatchString(f.Pattern, v)
			return ok && err == nil
		}
		return true
	}
	if validateValue(f, raw) != nil {
		return false
	}
	if (f.Type == Integer || f.Type == Float || f.Type == Decimal) && (f.Min != "" || f.Max != "") {
		number := string(raw)
		if f.Type == Decimal && json.Unmarshal(raw, &number) != nil {
			return false
		}
		value, ok := new(big.Rat).SetString(number)
		if !ok {
			return false
		}
		for i, bound := range []string{f.Min, f.Max} {
			if bound == "" {
				continue
			}
			b, valid := new(big.Rat).SetString(bound)
			if !valid || i == 0 && value.Cmp(b) < 0 || i == 1 && value.Cmp(b) > 0 {
				return false
			}
		}
	}
	return true
}
