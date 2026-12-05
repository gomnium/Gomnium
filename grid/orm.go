package grid

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

// OrmOptions contains application-owned source security, executed independently
// for every Count/Fetch. Scope must deterministically express the same tenant/
// ownership predicate during a request. Relation scopes must also authorize
// target traversal/keys before returning predicates; absent scopes deny traversal.
type OrmOptions[T any] struct {
	Scope     func(context.Context, auth.Principal) ([]orm.Condition, error)
	Relations map[string]func(context.Context, auth.Principal) ([]orm.Condition, error)
}
type modelMetadata interface {
	ORMMetadata() orm.Metadata
	ORMDecode(string, json.RawMessage) (any, error)
	ORMRow() map[string]any
}
type ormSource[T any] struct {
	client      any
	description Description
	metadata    orm.Metadata
	options     OrmOptions[T]
}

// Orm adapts a generated model and its existing application-owned facade client.
// No connection, generation, registration or query occurs during construction.
// Regenerate older models with the current compiler to obtain the inventory.
func Orm[T any](client any, options ...OrmOptions[T]) (Source, error) {
	var model T
	m, ok := any(&model).(modelMetadata)
	q, queryOK := any(&model).(interface{ ORMQuery(any) orm.Executor[T] })
	if !ok || !queryOK || auth.Nil(client) || auth.Nil(q.ORMQuery(client)) || len(options) > 1 {
		return nil, invalid("ORM model/client or generated inventory")
	}
	s := &ormSource[T]{client: client, metadata: m.ORMMetadata()}
	if len(options) == 1 {
		s.options = options[0]
		s.options.Relations = map[string]func(context.Context, auth.Principal) ([]orm.Condition, error){}
		for k, v := range options[0].Relations {
			if v == nil {
				return nil, invalid("nil relation scope")
			}
			s.options.Relations[k] = v
		}
	}
	s.description = Description{Title: s.metadata.Title, TitleKey: s.metadata.TitleKey, Description: s.metadata.Description, DescriptionKey: s.metadata.DescriptionKey}
	for _, f := range s.metadata.Fields {
		if f.Exposure == orm.Private || f.Sensitive || f.WriteOnly {
			continue
		}
		x := Field{Exposure: f.Exposure, ID: f.ID, Type: Type(f.Type), Label: f.Label, LabelKey: f.LabelKey, Description: f.Description, DescriptionKey: f.DescriptionKey, Nullable: f.Nullable, Required: f.Required, ReadOnly: f.ReadOnly, Primary: f.Primary, Unique: f.Unique || f.Primary, Default: f.Default, Min: f.Min, Max: f.Max, MinLength: f.MinLength, MaxLength: f.MaxLength, Sortable: f.Sortable}
		x.JSONType = f.JSONType
		x.Precision = f.Precision
		x.Scale = f.Scale
		x.Values = f.Values
		x.MinSelections = f.MinSelections
		x.MaxSelections = f.MaxSelections
		for _, v := range f.Choices {
			x.Choices = append(x.Choices, Choice{Value: v.Value, LabelKey: v.LabelKey})
		}
		if f.Relation != nil {
			x.Relation = &Relationship{Kind: f.Relation.Kind, Target: f.Relation.Target, ValueType: Type(f.Relation.ValueType), Multiple: f.Relation.Multiple}
			if s.options.Relations[f.ID] != nil {
				x.FilterOperators = []Operator{Exists, NotExists}
				if f.Relation.Kind == "belongsTo" {
					x.FilterOperators = append(x.FilterOperators, Eq, In, IsNull, IsNotNull)
				} else {
					x.FilterOperators = append(x.FilterOperators, HasAny, HasAll)
				}
			}
		} else {
			x.FilterOperators = OperatorsFor(x.Type, x.Nullable)
		}
		x.Filterable = len(x.FilterOperators) > 0
		s.description.Fields = append(s.description.Fields, x)
		if f.Primary {
			s.description.StableOrder = append(s.description.StableOrder, Sort{Field: f.ID, Direction: Asc})
		}
	}
	for id := range s.options.Relations {
		if !slices.ContainsFunc(s.metadata.Fields, func(f orm.FieldDescriptor) bool { return f.ID == id && f.Relation != nil }) {
			return nil, invalid("unknown relation scope")
		}
	}
	return s, nil
}
func (s *ormSource[T]) Describe() (Description, error) { return cloneJSON(s.description), nil }
func (s *ormSource[T]) field(id string) (orm.FieldDescriptor, error) {
	for _, f := range s.metadata.Fields {
		if f.ID == id {
			return f, nil
		}
	}
	return orm.FieldDescriptor{}, ErrQuery
}
func (s *ormSource[T]) selection(ctx context.Context, p auth.Principal, c Criteria) (*orm.Selection[T], error) {
	q := orm.Query[T](s.client)
	if s.options.Scope != nil {
		cs, err := s.options.Scope(ctx, p)
		if err != nil {
			return nil, err
		}
		q = q.Where(cs...)
	}
	if c.Filter != nil {
		cond, err := s.condition(ctx, p, *c.Filter)
		if err != nil {
			return nil, err
		}
		q = q.Where(cond)
	}
	return q, nil
}
func (s *ormSource[T]) Count(ctx context.Context, p auth.Principal, c Criteria) (int, error) {
	q, err := s.selection(ctx, p, c)
	if err != nil {
		return 0, err
	}
	return q.Count(ctx)
}

// CountAssignments borrows the caller's transaction without replacing the
// shared client's connection or dropping the target's configured Scope.
func (s *ormSource[T]) CountAssignments(ctx context.Context, p auth.Principal, tx any, c Criteria) (int, error) {
	var model T
	executor := any(&model).(interface{ ORMQuery(any) orm.Executor[T] })
	if auth.Nil(tx) || auth.Nil(executor.ORMQuery(tx)) {
		return 0, ErrConfiguration
	}
	scoped := *s
	scoped.client = tx
	return scoped.Count(ctx, p, c)
}
func (s *ormSource[T]) Fetch(ctx context.Context, p auth.Principal, c Criteria) ([]Row, error) {
	if c.Limit < 1 || c.Limit > 1001 || c.Offset < 0 {
		return nil, ErrQuery
	}
	q, err := s.selection(ctx, p, c)
	if err != nil {
		return nil, err
	}
	fields := []string{}
	for _, id := range c.Fields {
		f, e := s.field(id)
		if e != nil || f.Relation != nil {
			return nil, ErrQuery
		}
		fields = append(fields, f.Name)
	}
	if len(fields) == 0 {
		return nil, ErrQuery
	}
	orders := []orm.Order{}
	for _, o := range c.Sort {
		f, e := s.field(o.Field)
		if e != nil || !f.Sortable || !validDirection(o.Direction) || o.Nulls != "" {
			return nil, ErrQuery
		}
		orders = append(orders, orm.Order{Field: f.Name, Descending: o.Direction == Desc})
	}
	// The adapter owns the technical unique ordering. User criteria cannot change
	// its identity or direction, and Sortable/Sort grants do not apply to it.
	for _, o := range s.description.StableOrder {
		if slices.ContainsFunc(c.Sort, func(v Sort) bool { return v.Field == o.Field }) {
			continue
		}
		f, e := s.field(o.Field)
		if e != nil {
			return nil, e
		}
		orders = append(orders, orm.Order{Field: f.Name, Descending: o.Direction == Desc})
	}
	values, err := q.Select(fields...).OrderBy(orders...).Limit(c.Limit).Offset(c.Offset).All(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]Row, len(values))
	for i := range values {
		m := any(&values[i]).(modelMetadata)
		rows[i] = m.ORMRow()
	}
	return rows, nil
}
func (s *ormSource[T]) condition(ctx context.Context, p auth.Principal, e Expression) (orm.Condition, error) {
	if e.And != nil || e.Or != nil {
		children := e.And
		if e.Or != nil {
			children = e.Or
		}
		cs := make([]orm.Condition, len(children))
		for i, v := range children {
			c, err := s.condition(ctx, p, v)
			if err != nil {
				return orm.Condition{}, err
			}
			cs[i] = c
		}
		if e.Or != nil {
			return orm.Or(cs...), nil
		}
		return orm.And(cs...), nil
	}
	f, err := s.field(e.Field)
	if err != nil {
		return orm.Condition{}, err
	}
	if f.Relation != nil {
		return s.relationCondition(ctx, p, f, e)
	}
	if e.Operator == IsNull {
		return orm.IsNull(f.Name), nil
	}
	if e.Operator == IsNotNull {
		return orm.IsNotNull(f.Name), nil
	}
	if f.Type == "set" {
		if e.Operator == IsEmpty {
			return orm.SetEmpty(f.Name, true), nil
		}
		var values []string
		if json.Unmarshal(e.Value, &values) != nil {
			return orm.Condition{}, ErrQuery
		}
		if e.Operator == ContainsAny {
			return orm.ContainsAny(f.Name, values...), nil
		}
		if e.Operator == ContainsAll {
			return orm.ContainsAll(f.Name, values...), nil
		}
		return orm.Condition{}, ErrQuery
	}
	raws, err := expressionValues(e)
	if err != nil {
		return orm.Condition{}, err
	}
	vs := make([]any, len(raws))
	var model T
	m := any(&model).(modelMetadata)
	for i, raw := range raws {
		vs[i], err = m.ORMDecode(f.ID, raw)
		if err != nil {
			return orm.Condition{}, fmt.Errorf("%w: typed ORM input", ErrQuery)
		}
	}
	v := vs[0]
	switch e.Operator {
	case Eq:
		return orm.Eq(f.Name, v), nil
	case Ne:
		return orm.Ne(f.Name, v), nil
	case GT, After:
		return orm.Gt(f.Name, v), nil
	case GTE:
		return orm.Ge(f.Name, v), nil
	case LT, Before:
		return orm.Lt(f.Name, v), nil
	case LTE:
		return orm.Le(f.Name, v), nil
	case Between:
		return orm.And(orm.Ge(f.Name, v), orm.Le(f.Name, vs[1])), nil
	case In:
		return orm.In(f.Name, vs...), nil
	case Contains, ContainsFold, StartsWith, EndsWith:
		str, ok := v.(string)
		if !ok {
			return orm.Condition{}, ErrQuery
		}
		switch e.Operator {
		case Contains:
			return orm.Contains(f.Name, str), nil
		case ContainsFold:
			return orm.ContainsFold(f.Name, str), nil
		case StartsWith:
			return orm.StartsWith(f.Name, str), nil
		default:
			return orm.EndsWith(f.Name, str), nil
		}
	}
	return orm.Condition{}, ErrQuery
}
func (s *ormSource[T]) relationCondition(ctx context.Context, p auth.Principal, f orm.FieldDescriptor, e Expression) (orm.Condition, error) {
	scope := s.options.Relations[f.ID]
	if scope == nil {
		return orm.Condition{}, ErrDenied
	}
	cs, err := scope(ctx, p)
	if err != nil {
		return orm.Condition{}, err
	}
	has := func(extra ...orm.Condition) orm.Condition {
		return orm.Has(f.Name, append(slices.Clone(cs), extra...)...)
	}
	switch e.Operator {
	case Exists, IsNotNull:
		return has(), nil
	case NotExists, IsNull:
		return orm.Not(has()), nil
	}
	raws, err := expressionValues(e)
	if err != nil {
		return orm.Condition{}, err
	}
	vs := []any{}
	for _, raw := range raws {
		if f.Relation.ValueType == "uuid" {
			var id uuid.UUID
			if json.Unmarshal(raw, &id) != nil {
				return orm.Condition{}, ErrQuery
			}
			vs = append(vs, id)
		} else {
			var id int
			if json.Unmarshal(raw, &id) != nil {
				return orm.Condition{}, ErrQuery
			}
			vs = append(vs, id)
		}
	}
	if e.Operator == HasAll {
		all := []orm.Condition{}
		for _, v := range vs {
			all = append(all, has(orm.Eq("ID", v)))
		}
		return orm.And(all...), nil
	}
	if e.Operator == Eq || e.Operator == In || e.Operator == HasAny {
		return has(orm.In("ID", vs...)), nil
	}
	return orm.Condition{}, ErrQuery
}
