package orm

import (
	"context"
	entsql "entgo.io/ent/dialect/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestSnapshot(t *testing.T) {
	var m Model
	if m.Loaded("Name") || m.Changed("Name", "") || m.HasSnapshot() {
		t.Fatal("zero model")
	}
	v := "before"
	p := ClonePtr(&v)
	m.Snapshot(map[string]any{"Name": v, "Nullable": p}, []string{"Children"})
	v = "after"
	if !m.Loaded("Children") || !m.Changed("Name", "") || m.Changed("Missing", false) || m.Changed("Nullable", ClonePtr(p)) {
		t.Fatal("snapshot state")
	}
	copied := m
	copied.Snapshot(map[string]any{}, nil)
	if !m.Loaded("Name") {
		t.Fatal("copy changed original")
	}
	if ClonePtr[string](nil) != nil {
		t.Fatal("nil pointer")
	}
	if SelectFields([]string{"bad"}, []string{"good"}) == nil || SelectFields(nil, nil) != nil {
		t.Fatal("field selection")
	}
}

type validated struct{ err error }

func (v validated) Validate(ctx context.Context) error { return v.err }
func TestValidate(t *testing.T) {
	e := errors.New("validation")
	if Validate(t.Context(), 42) != nil || Validate(t.Context(), validated{e}) != e {
		t.Fatal("model validator")
	}
}
func TestPredicates(t *testing.T) {
	fields := map[string]Field{"ID": TypedField[int]("id", false, false, true), "Name": TypedField[string]("name", true, true, true), "Active": TypedField[bool]("active", false, false, false)}
	cases := []struct {
		c    Condition
		sql  string
		args int
	}{
		{Eq("ID", 42), `= $1`, 1}, {Ne("ID", 42), `<> $1`, 1}, {Gt("ID", 42), `> $1`, 1}, {Ge("ID", 42), `>= $1`, 1}, {Lt("ID", 42), `< $1`, 1}, {Le("ID", 42), `<= $1`, 1},
		{In("ID", 1, 2), `IN ($1, $2)`, 2}, {NotIn("ID", 1), `NOT IN ($1)`, 1}, {IsNull("Name"), `IS NULL`, 0}, {IsNotNull("Name"), `IS NOT NULL`, 0},
		{Contains("Name", "' OR 1=1"), `LIKE $1`, 1}, {ContainsFold("Name", "ann"), `ILIKE $1`, 1}, {StartsWith("Name", "a"), `LIKE $1`, 1}, {EndsWith("Name", "a"), `LIKE $1`, 1}, {Like("Name", "%john%"), `LIKE $1`, 1}, {And(Eq("ID", 1), Eq("Active", false)), `AND`, 1}, {Or(Eq("ID", 1), Eq("ID", 2)), `OR`, 2}, {Not(Eq("ID", 1)), `NOT`, 1},
		{In[int]("ID"), `FALSE`, 0}, {NotIn[int]("ID"), `NOT`, 0},
	}
	for _, tt := range cases {
		p, err := Compile(tt.c, fields, nil)
		if err != nil {
			t.Fatal(err)
		}
		q := entsql.Dialect("postgres").Select("id").From(entsql.Table("users"))
		p(q)
		s, args := q.Query()
		if !strings.Contains(s, tt.sql) || len(args) != tt.args {
			t.Fatalf("%s %#v", s, args)
		}
	}
	for _, c := range []Condition{Eq("ID; DROP TABLE users", 1), Eq("ID", "42"), Gt("Active", true), IsNull("ID"), IsNotNull("ID"), Contains("ID", "x"), And(), Or(), Not(Condition{}), Has("Orders"), Condition{op: "bad", field: "ID", values: []any{1}}, Condition{op: "eq", field: "ID"}, Condition{op: "like", field: "Active", values: []any{true}}} {
		if _, err := Compile(c, fields, nil); !errors.Is(err, ErrField) {
			t.Fatalf("expected field rejection %#v: %v", c, err)
		}
	}
	called := false
	_, err := Compile(Has("Orders", Eq("ID", 1)), fields, func(s string, c []Condition) (Predicate, error) {
		called = s == "Orders" && len(c) == 1
		return entsql.FieldEQ("id", 1), nil
	})
	if err != nil || !called {
		t.Fatal("relation predicate")
	}
}

type sample struct{ Value int }
type execution struct {
	options Options
	rows    []sample
	err     error
}

func (e *execution) All(_ context.Context, o Options) ([]sample, error) {
	e.options = o
	return e.rows, e.err
}
func (e *execution) Count(_ context.Context, o Options) (int, error) {
	e.options = o
	return len(e.rows), e.err
}
func (*sample) ORMQuery(c any) Executor[sample] {
	v, _ := c.(*execution)
	if v == nil {
		return nil
	}
	return v
}
func TestQueries(t *testing.T) {
	e := &execution{rows: []sample{{42}}}
	q := Query[sample](e)
	base := q.Where(Eq("Value", 42))
	v, err := base.OrderBy(Desc("Value"), Asc("ID")).With(With("Orders", With("User")).Where(Gt("Total", 1))).Select("Value").Page(3, 5).WithDeleted().First(t.Context())
	if err != nil || v.Value != 42 || e.options.Limit != 1 || e.options.Offset != 10 || e.options.Deleted != IncludeDeleted {
		t.Fatal(v, err, e.options)
	}
	if len(q.options.Conditions) != 0 || len(base.options.Includes) != 0 {
		t.Fatal("query branch changed")
	}
	n, err := q.Limit(9).Offset(3).DeletedOnly().Count(t.Context())
	if err != nil || n != 1 || e.options.Limit != 0 || e.options.Offset != 0 || e.options.Deleted != OnlyDeleted {
		t.Fatal(n, err, e.options)
	}
	if ok, err := q.Exists(t.Context()); !ok || err != nil {
		t.Fatal(ok, err)
	}
	e.rows = nil
	if _, err = q.First(t.Context()); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if ok, err := q.Exists(t.Context()); ok || err != nil {
		t.Fatal(ok, err)
	}
	e.err = context.Canceled
	if _, err = q.First(t.Context()); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err = q.Count(t.Context()); err != context.Canceled {
		t.Fatal(err)
	}
	for _, bad := range []*Selection[sample]{q.Limit(-1), q.Offset(-1), q.Page(0, 1), q.Page(1, 0), q.Page(int(^uint(0)>>1), int(^uint(0)>>1)), Query[sample](nil), NewQuery[sample](nil)} {
		if _, err := bad.All(t.Context()); err == nil {
			t.Fatal("invalid All")
		}
		if _, err := bad.Count(t.Context()); err == nil {
			t.Fatal("invalid Count")
		}
	}
	if _, err := Query[int](e).All(t.Context()); err != ErrConfiguration {
		t.Fatal(err)
	}
	p := With("Orders")
	p2 := p.Where(Eq("ID", 1))
	if len(p.Conditions) != 0 || reflect.DeepEqual(p, p2) {
		t.Fatal("mutable include")
	}
}

type panicExecutor struct{}

func (panicExecutor) All(context.Context, Options) ([]sample, error) {
	panic("unexpected executor failure")
}
func (panicExecutor) Count(context.Context, Options) (int, error) {
	panic("unexpected executor failure")
}
func TestNilQueriesAndExecutorPanics(t *testing.T) {
	var nilExec *execution
	var nilQuery *Selection[sample]
	for _, q := range []*Selection[sample]{nilQuery, nilQuery.Limit(-1), nilQuery.Offset(-1), nilQuery.Page(0, 0), &Selection[sample]{}, NewQuery[sample](nilExec), nilQuery.Where(Eq("ID", 1)).With(With("Orders")).OrderBy(Asc("ID")).Select("Name").Page(1, 10).WithDeleted(), nilQuery.DeletedOnly()} {
		if _, err := q.All(t.Context()); !errors.Is(err, ErrConfiguration) {
			t.Fatal(err)
		}
		if _, err := q.Count(t.Context()); !errors.Is(err, ErrConfiguration) {
			t.Fatal(err)
		}
		if _, err := q.First(t.Context()); !errors.Is(err, ErrConfiguration) {
			t.Fatal(err)
		}
		if ok, err := q.Exists(t.Context()); ok || !errors.Is(err, ErrConfiguration) {
			t.Fatal(ok, err)
		}
	}
	for _, run := range []func(){func() { _, _ = NewQuery[sample](panicExecutor{}).All(t.Context()) }, func() { _, _ = NewQuery[sample](panicExecutor{}).Count(t.Context()) }} {
		func() {
			defer func() {
				if recover() != "unexpected executor failure" {
					t.Error("internal panic was hidden")
				}
			}()
			run()
		}()
	}
}
