package grid

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/grid/internal/testing/models"
	"github.com/gomnium/gomnium/orm"
)

func ormFixture(t *testing.T) (*models.Client, sqlmock.Sqlmock) {
	t.Helper()
	db, m, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = db.Close() })
	c, e := models.NewClient(db, "postgres")
	if e != nil {
		t.Fatal(e)
	}
	return c, m
}
func TestORMDiscoveryAndRealEntQueries(t *testing.T) {
	client, mock := ormFixture(t)
	src, e := Orm[models.Employee](client)
	if e != nil {
		t.Fatal(e)
	}
	desc, e := src.Describe()
	if e != nil {
		t.Fatal(e)
	}
	if desc.TitleKey != "models.employee.title" {
		t.Fatal(desc)
	}
	names := []string{}
	kinds := []string{}
	for _, f := range desc.Fields {
		names = append(names, f.ID)
		if f.Relation != nil {
			kinds = append(kinds, f.Relation.Kind)
		}
		if f.ID == "first_name" && (f.LabelKey != "models.employee.fields.first_name.label" || !f.Required || *f.MaxLength != 80) {
			t.Fatal(f)
		}
	}
	for _, id := range []string{"secret", "token", "private"} {
		if slices.Contains(names, id) {
			t.Fatal(names)
		}
	}
	for _, kind := range []string{"belongsTo", "hasOne", "manyToMany"} {
		if !slices.Contains(kinds, kind) {
			t.Fatal(kinds)
		}
	}
	dept, e := Orm[models.Department](client)
	if e != nil {
		t.Fatal(e)
	}
	d, _ := dept.Describe()
	if d.Fields[len(d.Fields)-1].Relation.Kind != "hasMany" {
		t.Fatal(d)
	}
	g := newGrid(t, Config{ID: "employees", Policy: PublicPolicy{Fields: []string{"id", "first_name", "status", "salary"}}}, src)
	mock.ExpectQuery(`SELECT COUNT.*FROM "grid_employees" WHERE "grid_employees"."salary" >= \$1`).WithArgs(3000).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(237))
	mock.ExpectQuery(`SELECT .*FROM "grid_employees" WHERE .* ORDER BY "grid_employees"."first_name" DESC, "grid_employees"."id" ASC LIMIT 26 OFFSET 25`).WithArgs(3000).WillReturnRows(sqlmock.NewRows([]string{"id", "first_name", "status", "salary"}).AddRow(42, "Anna", "active", 4000))
	p, e := g.Query(ctx, actor, Request{Page: 2, Sort: []Sort{{"first_name", Desc, ""}}, Filters: leaf("salary", GTE, 3000)})
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Rows) != 1 || p.Rows[0].Values["first_name"] != "Anna" || *p.Pagination.TotalRows != 237 {
		t.Fatal(p)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
	// Closing a generated client cannot close the application's SQL pool.

	if e = client.Close(); e != nil {
		t.Fatal(e)
	}
}
func TestORMPredicateVocabulary(t *testing.T) {
	client, _ := ormFixture(t)
	src, e := Orm[models.Employee](client, OrmOptions[models.Employee]{Relations: map[string]func(context.Context, auth.Principal) ([]orm.Condition, error){"department": func(context.Context, auth.Principal) ([]orm.Condition, error) {
		return []orm.Condition{orm.Ne("Name", "private")}, nil
	}, "skills": func(context.Context, auth.Principal) ([]orm.Condition, error) { return nil, nil }}})
	if e != nil {
		t.Fatal(e)
	}
	s := src.(*ormSource[models.Employee])
	for _, tc := range []struct {
		f  string
		op Operator
		v  any
	}{{"salary", Eq, 1}, {"salary", Ne, 1}, {"salary", GT, 1}, {"salary", GTE, 1}, {"salary", LT, 1}, {"salary", LTE, 1}, {"salary", Between, []int{1, 2}}, {"salary", In, []int{1, 2}}, {"first_name", Contains, "x' OR 1=1 --"}, {"first_name", ContainsFold, "Ann%_"}, {"first_name", StartsWith, "A"}, {"first_name", EndsWith, "a"}, {"birth_date", Before, "2020-01-01T00:00:00Z"}, {"birth_date", After, "2000-01-01T00:00:00Z"}, {"birth_date", IsNull, nil}, {"birth_date", IsNotNull, nil}, {"department", Eq, 2}, {"department", In, []int{2, 3}}, {"department", Exists, nil}, {"department", NotExists, nil}, {"department", IsNull, nil}, {"department", IsNotNull, nil}, {"skills", HasAny, []int{1, 2}}, {"skills", HasAll, []int{1, 2}}} {
		t.Run(tc.f+string(tc.op), func(t *testing.T) {
			ex := *leaf(tc.f, tc.op, tc.v)
			if tc.v == nil {
				ex.Value = nil
			}
			c, e := s.condition(ctx, actor, ex)
			if e != nil {
				t.Fatal(e)
			}
			pred, e := models.EmployeePredicate(c)
			if e != nil {
				t.Fatal(e)
			}
			q := sql.Dialect("postgres").Select("id").From(sql.Table("grid_employees"))
			pred(q)
			text, args := q.Query()
			if len(text) == 0 || strings.Contains(text, "OR 1=1") || strings.Contains(text, "Ann%") {
				t.Fatal(text, args)
			}
			if tc.op != IsNull && tc.op != IsNotNull && len(args) == 0 {
				t.Fatal(text)
			}
		})
	}
	nested := Expression{Or: []Expression{{And: []Expression{*leaf("salary", Eq, 1), *leaf("active", Eq, true)}}, *leaf("salary", Eq, 2)}}
	if _, e = s.condition(ctx, actor, nested); e != nil {
		t.Fatal(e)
	}
	for _, ex := range []Expression{*leaf("missing", Eq, 1), *leaf("salary", Eq, "bad"), *leaf("salary", Contains, 1), *leaf("salary", "bad", 1), *leaf("salary", In, []int{}), *leaf("department", Eq, "bad"), *leaf("department", "bad", 1), *leaf("skills", HasAll, []string{"bad"}), {Or: []Expression{*leaf("salary", Eq, "bad")}}} {
		if _, e = s.condition(ctx, actor, ex); e == nil {
			t.Fatal(ex)
		}
	}
	s.options.Relations["skills"] = func(context.Context, auth.Principal) ([]orm.Condition, error) { return nil, ErrDenied }
	if _, e = s.condition(ctx, actor, *leaf("skills", HasAny, []int{1})); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	delete(s.options.Relations, "skills")
	if _, e = s.condition(ctx, actor, *leaf("skills", HasAny, []int{1})); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
}
func TestORMBoundaryFailuresAndScopes(t *testing.T) {
	c, mock := ormFixture(t)
	for _, bad := range []any{nil, 42, (*models.Client)(nil), &models.Client{}} {
		if _, e := Orm[models.Employee](bad); e == nil {
			t.Fatal(bad)
		}
	}
	if _, e := Orm[string](c); e == nil {
		t.Fatal("nongenerated model")
	}
	if _, e := Orm[models.Employee](c, OrmOptions[models.Employee]{}, OrmOptions[models.Employee]{}); e == nil {
		t.Fatal("options")
	}
	for _, rel := range []map[string]func(context.Context, auth.Principal) ([]orm.Condition, error){{"skills": nil}, {"missing": func(context.Context, auth.Principal) ([]orm.Condition, error) { return nil, nil }}} {
		if _, e := Orm[models.Employee](c, OrmOptions[models.Employee]{Relations: rel}); e == nil {
			t.Fatal(rel)
		}
	}
	src, _ := Orm[models.Employee](c, OrmOptions[models.Employee]{Scope: func(context.Context, auth.Principal) ([]orm.Condition, error) {
		return []orm.Condition{orm.Gt("Salary", 500)}, nil
	}})
	s := src.(*ormSource[models.Employee])
	mock.ExpectQuery(`SELECT COUNT.*WHERE "grid_employees"."salary" > \$1`).WithArgs(500).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	if n, e := s.Count(ctx, actor, Criteria{}); e != nil || n != 2 {
		t.Fatal(n, e)
	}
	mock.ExpectQuery(`SELECT .*WHERE "grid_employees"."salary" > \$1`).WithArgs(500).WillReturnRows(sqlmock.NewRows([]string{"id", "active", "birth_date"}).AddRow(1, true, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)))
	rows, e := s.Fetch(ctx, actor, Criteria{Fields: []string{"id", "active", "birth_date"}, Limit: 1, Sort: []Sort{{"id", Asc, ""}}})
	if e != nil || len(rows) != 1 {
		t.Fatal(rows, e)
	}
	for _, crit := range []Criteria{{Limit: 0}, {Limit: 1002}, {Limit: 1, Offset: -1}, {Limit: 1, Fields: []string{"missing"}}, {Limit: 1, Fields: []string{"department"}}, {Limit: 1}, {Limit: 1, Fields: []string{"id"}, Sort: []Sort{{"missing", Asc, ""}}}, {Limit: 1, Fields: []string{"id"}, Sort: []Sort{{"id", Asc, "first"}}}, {Limit: 1, Fields: []string{"id"}, Filter: leaf("salary", Eq, "x")}} {
		if _, e = s.Fetch(ctx, actor, crit); e == nil {
			t.Fatal(crit)
		}
	}
	s.options.Scope = func(context.Context, auth.Principal) ([]orm.Condition, error) { return nil, ErrDenied }
	if _, e = s.Fetch(ctx, actor, Criteria{Limit: 1}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if _, e = s.Count(ctx, actor, Criteria{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
	var employee models.Employee
	meta := employee.ORMMetadata()
	meta.Fields[0].ID = "changed"
	if employee.ORMMetadata().Fields[0].ID == "changed" {
		t.Fatal("metadata ownership")
	}
	if _, e = employee.ORMDecode("salary", json.RawMessage(`3.2`)); e == nil {
		t.Fatal("typed value")
	}
}
