package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// Condition is a validated expression translated to native Ent predicates.
// Construct with Eq, And, Has and the other helpers; its representation is private.
type Condition struct {
	op, field string
	values    []any
	children  []Condition
}

func compare(op, field string, values ...any) Condition {
	return Condition{op: op, field: field, values: slices.Clone(values)}
}
func ContainsAny(f string, values ...string) Condition {
	v := make([]any, len(values))
	for i, s := range values {
		v[i] = s
	}
	return compare("setany", f, v...)
}
func ContainsAll(f string, values ...string) Condition {
	c := ContainsAny(f, values...)
	c.op = "setall"
	return c
}
func SetEmpty(f string, empty bool) Condition { return compare("setempty", f, empty) }

func Eq(f string, v any) Condition { return compare("eq", f, v) }
func Ne(f string, v any) Condition { return compare("ne", f, v) }
func Gt(f string, v any) Condition { return compare("gt", f, v) }
func Ge(f string, v any) Condition { return compare("ge", f, v) }
func Lt(f string, v any) Condition { return compare("lt", f, v) }
func Le(f string, v any) Condition { return compare("le", f, v) }
func In[T any](f string, values ...T) Condition {
	v := make([]any, len(values))
	for i := range values {
		v[i] = values[i]
	}
	return compare("in", f, v...)
}
func NotIn[T any](f string, values ...T) Condition { c := In(f, values...); c.op = "notin"; return c }
func IsNull(f string) Condition                    { return compare("null", f) }
func IsNotNull(f string) Condition                 { return compare("notnull", f) }
func Contains(f, v string) Condition               { return compare("contains", f, v) }
func ContainsFold(f, v string) Condition           { return compare("containsfold", f, v) }
func StartsWith(f, v string) Condition             { return compare("startswith", f, v) }
func EndsWith(f, v string) Condition               { return compare("endswith", f, v) }
func Like(f, v string) Condition                   { return compare("like", f, v) }
func And(c ...Condition) Condition                 { return Condition{op: "and", children: slices.Clone(c)} }
func Or(c ...Condition) Condition                  { return Condition{op: "or", children: slices.Clone(c)} }
func Not(c Condition) Condition                    { return Condition{op: "not", children: []Condition{c}} }
func Has(relation string, c ...Condition) Condition {
	return Condition{op: "has", field: relation, children: slices.Clone(c)}
}

// Order is a validated scalar field order.
type Order struct {
	Field      string
	Descending bool
}

func Asc(field string) Order  { return Order{Field: field} }
func Desc(field string) Order { return Order{Field: field, Descending: true} }

// Include describes bounded explicit eager loading. Ent batches each edge level.
// Limit/Offset and partial selection are deliberately unavailable per edge.
type Include struct {
	Relation   string
	Conditions []Condition
	Children   []Include
}

func With(relation string, children ...Include) Include {
	return Include{Relation: relation, Children: slices.Clone(children)}
}
func (i Include) Where(c ...Condition) Include {
	i.Conditions = append(slices.Clone(i.Conditions), c...)
	return i
}

// Options is the generated executor boundary, not a SQL execution API.
type Options struct {
	Conditions    []Condition
	Fields        []string
	Includes      []Include
	Orders        []Order
	Limit, Offset int
	Deleted       DeletedMode
}
type DeletedMode uint8

const (
	Live DeletedMode = iota
	IncludeDeleted
	OnlyDeleted
)

// Executor is implemented by generated typed Ent mappings.
type Executor[T any] interface {
	All(context.Context, Options) ([]T, error)
	Count(context.Context, Options) (int, error)
}

// Selection is an immutable query. A client may be shared; a model may not.
type Selection[T any] struct {
	executor Executor[T]
	options  Options
	err      error
}

func NewQuery[T any](e Executor[T]) *Selection[T] {
	if nilExecutor(e) {
		return &Selection[T]{err: ErrConfiguration}
	}
	return &Selection[T]{executor: e}
}

// An Executor can be a typed nil pointer (or another nil-capable named type).
// Detect only invalid configuration; operational panics remain visible.
func nilExecutor(e any) bool {
	if e == nil {
		return true
	}
	v := reflect.ValueOf(e)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

// Query selects a generated model. Prefer generated client.QueryUser() when the
// client type should be checked at compile time. Wrong graph/model pairs fail.
func Query[T any](client any) *Selection[T] {
	var model T
	p, ok := any(&model).(interface{ ORMQuery(any) Executor[T] })
	if !ok {
		return &Selection[T]{err: ErrConfiguration}
	}
	e := p.ORMQuery(client)
	if e == nil {
		return &Selection[T]{err: ErrConfiguration}
	}
	return NewQuery(e)
}
func (q *Selection[T]) copy() *Selection[T] {
	if q == nil {
		return &Selection[T]{err: ErrConfiguration}
	}
	c := *q
	return &c
}
func (q *Selection[T]) Where(c ...Condition) *Selection[T] {
	n := q.copy()
	n.options.Conditions = append(slices.Clone(n.options.Conditions), c...)
	return n
}
func (q *Selection[T]) Select(fields ...string) *Selection[T] {
	n := q.copy()
	n.options.Fields = slices.Clone(fields)
	return n
}
func (q *Selection[T]) With(i ...Include) *Selection[T] {
	n := q.copy()
	n.options.Includes = append(slices.Clone(n.options.Includes), i...)
	return n
}
func (q *Selection[T]) OrderBy(o ...Order) *Selection[T] {
	n := q.copy()
	n.options.Orders = append(slices.Clone(n.options.Orders), o...)
	return n
}
func (q *Selection[T]) Limit(v int) *Selection[T] {
	n := q.copy()
	n.options.Limit = v
	if v < 0 && n.err == nil {
		n.err = ErrField
	}
	return n
}
func (q *Selection[T]) Offset(v int) *Selection[T] {
	n := q.copy()
	n.options.Offset = v
	if v < 0 && n.err == nil {
		n.err = ErrField
	}
	return n
}
func (q *Selection[T]) Page(page, size int) *Selection[T] {
	if page < 1 || size < 1 || (page-1) > int(^uint(0)>>1)/size {
		n := q.copy()
		if n.err == nil {
			n.err = ErrField
		}
		return n
	}
	return q.Limit(size).Offset((page - 1) * size)
}
func (q *Selection[T]) WithDeleted() *Selection[T] {
	n := q.copy()
	n.options.Deleted = IncludeDeleted
	return n
}
func (q *Selection[T]) DeletedOnly() *Selection[T] {
	n := q.copy()
	n.options.Deleted = OnlyDeleted
	return n
}
func (q *Selection[T]) All(ctx context.Context) ([]T, error) {
	if q == nil {
		return nil, ErrConfiguration
	}
	if q.err != nil {
		return nil, q.err
	}
	if q.executor == nil {
		return nil, ErrConfiguration
	}
	return q.executor.All(ctx, q.options)
}
func (q *Selection[T]) First(ctx context.Context) (T, error) {
	var zero T
	rows, err := q.Limit(1).All(ctx)
	if err != nil {
		return zero, err
	}
	if len(rows) == 0 {
		return zero, ErrNotFound
	}
	return rows[0], nil
}

// Count counts the filtered set; ordering and pagination do not affect the total.
func (q *Selection[T]) Count(ctx context.Context) (int, error) {
	if q == nil {
		return 0, ErrConfiguration
	}
	if q.err != nil {
		return 0, q.err
	}
	if q.executor == nil {
		return 0, ErrConfiguration
	}
	o := q.options
	o.Limit = 0
	o.Offset = 0
	return q.executor.Count(ctx, o)
}
func (q *Selection[T]) Exists(ctx context.Context) (bool, error) {
	_, err := q.First(ctx)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// SelectFields validates explicit names before a write. No writes happen on error.
func SelectFields(fields, allowed []string) error {
	for _, f := range fields {
		if !slices.Contains(allowed, f) {
			return fmt.Errorf("%w: %s", ErrField, f)
		}
	}
	return nil
}
