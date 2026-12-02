package grid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/grid/internal/testing/models"
	"github.com/google/uuid"
)

func TestHiddenIdentityWithIndependentExposurePermission(t *testing.T) {
	s := base()
	var fieldsFetched []string
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		fieldsFetched = slices.Clone(c.Fields)
		return []Row{{"id": 42, "name": "Anna", "status": "archived", "salary": 3000, "internal": "never expose"}}, nil
	}
	c := config()
	c.Fields = []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}}
	c.Actions = []Action{{ID: "edit", Placement: RowPlacement, Enabled: true, Binding: binding(t), Route: "employees.edit", Fields: []string{"id", "status"}, CanExecute: func(_ context.Context, _ auth.Principal, _ string, row Row) (Availability, error) {
		if row["id"] != json.Number("42") {
			t.Fatal(row)
		}
		return Availability{Enabled: row["status"] != "archived"}, nil
	}}}
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		if a.Field == "id" {
			return a.Operation == IdentityPermission || a.Operation == InternalPermission, nil
		}
		return a.Field != "salary" && a.Field != "internal", nil
	})
	g := newGrid(t, c, s)
	schema, e := g.Schema(ctx, actor)
	if e != nil || !schema.RowKey || len(schema.Actions) != 1 {
		t.Fatal(schema, e)
	}
	for _, f := range schema.Fields {
		if f.ID == "id" || f.ID == "salary" {
			t.Fatal(schema)
		}
	}
	page, e := g.Query(ctx, actor, Request{})
	if e != nil {
		t.Fatal(e)
	}
	if page.Rows[0].Key != `g1:[["integer","42"]]` || page.Rows[0].Actions["edit"].Enabled {
		t.Fatal(page)
	}
	if _, ok := page.Rows[0].Values["id"]; ok {
		t.Fatal("technical ID leaked into values")
	}
	if !slices.Contains(fieldsFetched, "id") {
		t.Fatal(fieldsFetched)
	}
	// Removing identity exposure does not disclose the ID or advertise its actions.
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		return a.Field != "id" && a.Field != "salary" && a.Field != "internal", nil
	})
	g = newGrid(t, c, s)
	schema, e = g.Schema(ctx, actor)
	if e != nil || schema.RowKey || len(schema.Actions) != 0 {
		t.Fatal(schema, e)
	}
	page, e = g.Query(ctx, actor, Request{})
	if e != nil || page.Rows[0].Key != "" || len(page.Rows[0].Actions) != 0 || slices.Contains(fieldsFetched, "id") {
		t.Fatal(page, e, fieldsFetched)
	}
}
func TestIdentityKindsCompositeAndOpaqueResolver(t *testing.T) {
	id := uuid.MustParse("a0000000-0000-0000-0000-000000000001")
	for _, tc := range []struct {
		typ   Type
		value any
		want  string
	}{{Integer, int64(-42), `g1:[["integer","-42"]]`}, {Integer, uint64(18446744073709551615), `g1:[["integer","18446744073709551615"]]`}, {UUID, id, `g1:[["uuid","a0000000-0000-0000-0000-000000000001"]]`}, {String, "employee_42", `g1:[["string","employee_42"]]`}} {
		s := &source{d: Description{Fields: []Field{{ID: "key", Type: tc.typ, Unique: true, Primary: true}, {ID: "name", Type: String}}}, fetch: func(context.Context, Criteria) ([]Row, error) { return []Row{{"key": tc.value, "name": "Anna"}}, nil }}
		g := newGrid(t, Config{ID: "employees", Identity: &Identity{}, Policy: PublicPolicy{Fields: []string{"key", "name"}}}, s)
		page, e := g.Query(ctx, actor, Request{})
		if e != nil || page.Rows[0].Key != tc.want {
			t.Fatal(page, e)
		}
	}
	s := &source{d: Description{Fields: []Field{{ID: "region", Type: String}, {ID: "number", Type: Integer}, {ID: "name", Type: String}}, StableOrder: []Sort{{"region", Asc, ""}, {"number", Asc, ""}}}, fetch: func(_ context.Context, c Criteria) ([]Row, error) {
		if len(c.StableOrder) != 2 || len(c.Sort) != 0 {
			t.Fatal(c)
		}
		return []Row{{"region": "eu", "number": 42, "name": "Anna"}}, nil
	}}
	c := Config{ID: "employees", Identity: &Identity{Fields: []string{"region", "number"}}, Policy: PublicPolicy{Fields: []string{"region", "number", "name"}}}
	g := newGrid(t, c, s)
	page, e := g.Query(ctx, actor, Request{})
	if e != nil || page.Rows[0].Key != `g1:[["string","eu"],["integer","42"]]` {
		t.Fatal(page, e)
	}
	// An application-defined stored public identifier is returned as-is, not an
	// encoded credential or implicit obfuscation of the database key.
	c.Identity = &Identity{Fields: []string{"region", "number"}, Resolve: func(_ context.Context, _ auth.Principal, row Row) (string, error) {
		if len(row) != 2 {
			t.Fatal(row)
		}
		return "public_employee_b7f3", nil
	}}
	g = newGrid(t, c, s)
	page, e = g.Query(ctx, actor, Request{})
	if e != nil || page.Rows[0].Key != "public_employee_b7f3" {
		t.Fatal(page, e)
	}
}
func TestIdentityFailuresAndSourceOrderingConfiguration(t *testing.T) {
	c := config()
	for _, identity := range []*Identity{{Fields: []string{"missing"}}, {Fields: []string{"id", "id"}}, {Fields: []string{"status"}, Resolve: nil}, {Fields: make([]string, 9)}} {
		copy := c
		copy.Identity = identity
		s := base()
		if identity.Fields[0] == "status" {
			s.d.Fields[2].Nullable = true
		}
		if _, e := New(copy, s); e == nil {
			t.Fatal(identity)
		}
	}
	s := base()
	s.fetch = func(context.Context, Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1}, {"id": 1, "name": "B", "status": "active", "salary": 2}}, nil
	}
	g := newGrid(t, c, s)
	if _, e := g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
		t.Fatal("duplicate keys accepted", e)
	}
	for _, value := range []any{nil, 1.5, "42", json.Number("1.2"), func() {}} {
		s.fetch = func(context.Context, Criteria) ([]Row, error) {
			return []Row{{"id": value, "name": "A", "status": "active", "salary": 1}}, nil
		}
		if _, e := g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
			t.Fatal(value, e)
		}
	}
	for _, resolver := range []func(context.Context, auth.Principal, Row) (string, error){func(context.Context, auth.Principal, Row) (string, error) { return "", nil }, func(context.Context, auth.Principal, Row) (string, error) { return strings.Repeat("a", 2049), nil }, func(context.Context, auth.Principal, Row) (string, error) { return "a\x00", nil }, func(context.Context, auth.Principal, Row) (string, error) {
		return "private", errors.New("private cause")
	}} {
		s = base()
		s.fetch = func(context.Context, Criteria) ([]Row, error) {
			return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1}}, nil
		}
		copy := c
		copy.Identity = &Identity{Resolve: resolver}
		g = newGrid(t, copy, s)
		if _, e := g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
			t.Fatal(e)
		}
	}
	for _, order := range [][]Sort{{{"missing", Asc, ""}}, {{"name", "invalid", ""}}, {{"id", Asc, ""}, {"id", Desc, ""}}} {
		s = base()
		s.d.StableOrder = order
		if _, e := New(c, s); e == nil {
			t.Fatal(order)
		}
	}
	s = base()
	s.d.Fields[0].Primary = false
	if _, e := New(c, s); e == nil {
		t.Fatal("unknown stable order")
	}
	c.Identity = nil
	c.Actions = []Action{{ID: "edit", Placement: RowPlacement, Enabled: true, Binding: binding(t), Route: "employees.edit"}}
	if _, e := New(c, base()); e == nil {
		t.Fatal("action without identity")
	}
}
func TestORMInternalOrderingIgnoresClientSortPermission(t *testing.T) {
	client, mock := ormFixture(t)
	src, e := Orm[models.Employee](client)
	if e != nil {
		t.Fatal(e)
	}
	c := Config{ID: "employees", Identity: &Identity{}, Policy: PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		if a.Field == "id" {
			return a.Operation == IdentityPermission, nil
		}
		return a.Field == "first_name" || a.Field == "" && a.Operation == Read, nil
	}), Fields: []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}}}
	g := newGrid(t, c, src)
	mock.ExpectQuery(`SELECT COUNT`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(200))
	mock.ExpectQuery(`SELECT.*ORDER BY "grid_employees"."first_name" ASC, "grid_employees"."id" ASC LIMIT 26 OFFSET 25`).WillReturnRows(sqlmock.NewRows([]string{"id", "first_name"}).AddRow(42, "Anna"))
	page, e := g.Query(ctx, actor, Request{Page: 2, Sort: []Sort{{"first_name", Asc, ""}}})
	if e != nil || page.Rows[0].Key == "" || len(page.Applied.Sort) != 1 || len(page.Rows[0].Values) != 1 {
		t.Fatal(page, e)
	}
	if _, e = g.Query(ctx, actor, Request{Sort: []Sort{{"id", Asc, ""}}}); e == nil {
		t.Fatal("internal key became a client sort")
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
func TestKeysRemainStableAcrossPagesWithDuplicateSortValues(t *testing.T) {
	s := base()
	s.count = func(Criteria) (int, error) { return 300, nil }
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		rows := []Row{}
		for i := c.Offset; i < min(300, c.Offset+c.Limit); i++ {
			rows = append(rows, Row{"id": i + 1, "name": "same", "status": "active", "salary": 1})
		}
		return rows, nil
	}
	c := config()
	c.Fields = []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}}
	g := newGrid(t, c, s)
	for _, size := range []int{10, 25, 50, 100} {
		seen := map[string]bool{}
		for page := 1; page <= 300/size; page++ {
			result, e := g.Query(ctx, actor, Request{Page: page, PageSize: size, Sort: []Sort{{"name", Asc, ""}, {"status", Desc, ""}}})
			if e != nil {
				t.Fatal(e)
			}
			for _, r := range result.Rows {
				if seen[r.Key] || r.Key == "" {
					t.Fatal("duplicate or missing key", r)
				}
				seen[r.Key] = true
			}
		}
		if len(seen) != 300 {
			t.Fatal(fmt.Sprint(seen))
		}
	}
}

func TestSelectionUIRequiresPermittedIdentity(t *testing.T) {
	c := config()
	c.RowSelection = true
	c.Identity = nil
	if _, e := New(c, base()); e == nil {
		t.Fatal("selection without keys")
	}
	c.Identity = &Identity{}
	c.Policy = PublicPolicy{Fields: []string{"name"}}
	g := newGrid(t, c, base())
	schema, e := g.Schema(ctx, actor)
	if e != nil || schema.RowKey || schema.Grid.RowSelection || schema.Grid.RowActions {
		t.Fatal(schema, e)
	}
}

func TestSortDirectionsAlsoConstrainMappedSourceFields(t *testing.T) {
	s := base()
	s.d.Fields[2].SortDirections = []Direction{Desc}
	c := config()
	c.Fields = []FieldOptions{{ID: "name", SortMapping: "status"}}
	g := newGrid(t, c, s)
	schema, e := g.Schema(ctx, actor)
	if e != nil {
		t.Fatal(e)
	}
	if !slices.Equal(schema.Fields[g.byID["name"]].SortDirections, []Direction{Desc}) {
		t.Fatal(schema)
	}
	if _, e = g.Query(ctx, actor, Request{Sort: []Sort{{"name", Asc, ""}}}); e == nil {
		t.Fatal("unsupported source direction")
	}
	if _, e = g.Query(ctx, actor, Request{Sort: []Sort{{"name", Desc, ""}}}); e != nil {
		t.Fatal(e)
	}
	c.Fields[0].DefaultSort = &DefaultSort{Asc, 1}
	if _, e = New(c, s); e == nil {
		t.Fatal("unsupported mapped default")
	}
}
