package orm

import (
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"fmt"
)

// Field describes a generated, whitelisted Ent scalar. Column is never user SQL.
type Field struct {
	Column                  string
	Nullable, Text, Ordered bool
	Set                     bool
	Accept                  func(any) bool
}

func TypedField[T any](column string, nullable, text, ordered bool) Field {
	return Field{Column: column, Nullable: nullable, Text: text, Ordered: ordered, Accept: func(v any) bool { _, ok := v.(T); return ok }}
}

func SetField(column string, nullable bool) Field {
	f := TypedField[Set](column, nullable, false, false)
	f.Set = true
	return f
}

type Predicate = func(*entsql.Selector)
type RelationPredicate func(string, []Condition) (Predicate, error)

// Compile translates the vocabulary to Ent SQL predicate helpers. Generated
// fields/edge callbacks supply all identifiers and concrete value type checks.
func Compile(c Condition, fields map[string]Field, relation RelationPredicate) (Predicate, error) {
	fail := func() (Predicate, error) { return nil, fmt.Errorf("%w: %s", ErrField, c.field) }
	if c.op == "has" {
		if relation == nil {
			return fail()
		}
		return relation(c.field, c.children)
	}
	if c.op == "and" || c.op == "or" || c.op == "not" {
		if len(c.children) == 0 {
			return fail()
		}
		p := make([]Predicate, len(c.children))
		for i, child := range c.children {
			v, e := Compile(child, fields, relation)
			if e != nil {
				return nil, e
			}
			p[i] = v
		}
		switch c.op {
		case "and":
			return entsql.AndPredicates(p...), nil
		case "or":
			return entsql.OrPredicates(p...), nil
		default:
			return entsql.NotPredicates(p...), nil
		}
	}
	f, ok := fields[c.field]
	if !ok {
		return fail()
	}
	switch c.op {
	case "null":
		if !f.Nullable {
			return fail()
		}
		return entsql.FieldIsNull(f.Column), nil
	case "notnull":
		if !f.Nullable {
			return fail()
		}
		return entsql.FieldNotNull(f.Column), nil
	}
	if c.op == "setany" || c.op == "setall" || c.op == "setempty" {
		if !f.Set {
			return fail()
		}
		if c.op == "setempty" {
			if len(c.values) != 1 {
				return fail()
			}
			empty, ok := c.values[0].(bool)
			if !ok {
				return fail()
			}
			return func(q *entsql.Selector) {
				p := sqljson.LenEQ(q.C(f.Column), 0)
				if !empty {
					p = entsql.Not(p)
				}
				q.Where(p)
			}, nil
		}
		if len(c.values) == 0 || len(c.values) > 100 {
			return fail()
		}
		values := make([]string, len(c.values))
		for i, v := range c.values {
			s, ok := v.(string)
			if !ok {
				return fail()
			}
			values[i] = s
		}
		return func(q *entsql.Selector) {
			ps := make([]*entsql.Predicate, len(values))
			for i, s := range values {
				ps[i] = sqljson.ValueContains(q.C(f.Column), []string{s})
			}
			p := entsql.And(ps...)
			if c.op == "setany" {
				p = entsql.Or(ps...)
			}
			q.Where(p)
		}, nil
	}
	for _, v := range c.values {
		if f.Accept == nil || !f.Accept(v) {
			return fail()
		}
	}
	if c.op == "in" {
		return entsql.FieldIn(f.Column, c.values...), nil
	}
	if c.op == "notin" {
		return entsql.FieldNotIn(f.Column, c.values...), nil
	}
	if len(c.values) != 1 {
		return fail()
	}
	v := c.values[0]
	switch c.op {
	case "eq":
		return entsql.FieldEQ(f.Column, v), nil
	case "ne":
		return entsql.FieldNEQ(f.Column, v), nil
	case "gt", "ge", "lt", "le":
		if !f.Ordered {
			return fail()
		}
		switch c.op {
		case "gt":
			return entsql.FieldGT(f.Column, v), nil
		case "ge":
			return entsql.FieldGTE(f.Column, v), nil
		case "lt":
			return entsql.FieldLT(f.Column, v), nil
		default:
			return entsql.FieldLTE(f.Column, v), nil
		}
	case "contains", "containsfold", "startswith", "endswith", "like":
		s, ok := v.(string)
		if !f.Text || !ok {
			return fail()
		}
		switch c.op {
		case "containsfold":
			return entsql.FieldContainsFold(f.Column, s), nil
		case "startswith":
			return entsql.FieldHasPrefix(f.Column, s), nil
		case "endswith":
			return entsql.FieldHasSuffix(f.Column, s), nil
		}
		if c.op == "contains" {
			return entsql.FieldContains(f.Column, s), nil
		}
		return func(q *entsql.Selector) { q.Where(entsql.Like(q.C(f.Column), s)) }, nil
	}
	return fail()
}
