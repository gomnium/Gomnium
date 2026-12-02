package grid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

var actor auth.Principal
var ctx = context.Background()

type source struct {
	d           Description
	fetch       func(context.Context, Criteria) ([]Row, error)
	count       func(Criteria) (int, error)
	describeErr error
}

func (s *source) Describe() (Description, error) { return s.d, s.describeErr }
func (s *source) Fetch(ctx context.Context, _ auth.Principal, c Criteria) ([]Row, error) {
	if s.fetch != nil {
		return s.fetch(ctx, c)
	}
	return nil, nil
}
func (s *source) Count(_ context.Context, _ auth.Principal, c Criteria) (int, error) {
	if s.count != nil {
		return s.count(c)
	}
	return 0, nil
}

type noCount struct{ Source }

func fields() []Field {
	return []Field{
		{ID: "id", Type: Integer, Primary: true, Unique: true, Sortable: true, FilterOperators: OperatorsFor(Integer, false)},
		{ID: "name", Type: String, Sortable: true, FilterOperators: OperatorsFor(String, false), Searchable: true},
		{ID: "status", Type: Enum, Values: []string{"active", "archived"}, Sortable: true, FilterOperators: OperatorsFor(Enum, false)},
		{ID: "salary", Type: Integer, Sortable: true, FilterOperators: OperatorsFor(Integer, false)},
		{ID: "internal", Type: String},
	}
}
func config() Config {
	return Config{ID: "employees", Identity: &Identity{}, Policy: PublicPolicy{Fields: []string{"id", "name", "status", "salary"}}}
}
func newGrid(t *testing.T, c Config, s Source) *Grid {
	t.Helper()
	g, e := New(c, s)
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func base() *source             { return &source{d: Description{Fields: fields()}} }
func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
func leaf(f string, o Operator, v any) *Expression {
	return &Expression{Field: f, Operator: o, Value: raw(v)}
}
func allPolicy(_ context.Context, _ auth.Principal, _ Access) (bool, error) { return true, nil }
func binding(t testing.TB) *controller.BoundAction                          { return bindingFor(t, "employees", "edit") }
func bindingFor(t testing.TB, controllerID, actionID string) *controller.BoundAction {
	t.Helper()
	r, e := router.New("stdlib", stdlib.Options{})
	if e != nil {
		t.Fatal(e)
	}
	d, e := controller.NewDescriptor(controller.Metadata{ID: controllerID, Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: actionID, Label: "Action", RouteNames: []string{controllerID + "." + actionID}}}})
	if e != nil {
		t.Fatal(e)
	}
	b, e := controller.NewBindings(r, d)
	if e != nil {
		t.Fatal(e)
	}
	a, e := b.Bind(controllerID, actionID, func(c *controller.Context) error { return c.NoContent(204) })
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Handle(nil, "POST", "/employees/{id}", router.RouteOptions{Name: controllerID + "." + actionID}); e != nil {
		t.Fatal(e)
	}
	if _, e = b.Finalize(); e != nil {
		t.Fatal(e)
	}
	return a
}
func TestSchemaProjectionAndImmutability(t *testing.T) {
	s := base()
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		if slices.Contains(c.Fields, "internal") {
			t.Fatal("unauthorized SQL projection")
		}
		return []Row{{"id": 1, "name": "Anna", "status": "active", "salary": 3000, "internal": "secret", "unknown": "private"}}, nil
	}
	s.count = func(c Criteria) (int, error) {
		if c.Limit != 0 || c.Offset != 0 {
			t.Fatal(c)
		}
		return 1, nil
	}
	c := config()
	c.Title = "Employees"
	c.Subtitle = "People"
	c.Description = "Directory"
	c.Help = "Help"
	c.SourceLanguage = "en"
	c.PublicText = true
	c.Fields = []FieldOptions{{ID: "salary", Views: &Views{Detail: true}}}
	g := newGrid(t, c, s)
	c.Fields[0].Views.Table = true
	s.d.Fields[0].ID = "changed"
	schema, e := g.Schema(ctx, actor)
	if e != nil {
		t.Fatal(e)
	}
	if len(schema.Fields) != 4 || slices.Contains(schema.Columns, "salary") || slices.Contains(schema.Columns, "internal") {
		t.Fatal(schema)
	}
	if schema.Grid.TitleKey != "grids.employees.title" || len(g.LocalizationDescriptors()) != 4 {
		t.Fatal(schema)
	}
	hash := schema.SchemaVersion
	schema.Fields[0].ID = "tampered"
	schema.Grid.AllowedPageSizes[0] = 999
	again, _ := g.Schema(ctx, actor)
	if again.SchemaVersion != hash || again.Fields[0].ID == "tampered" {
		t.Fatal("mutable schema")
	}
	p, e := g.Query(ctx, actor, Request{})
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := p.Rows[0].Values["salary"]; ok {
		t.Fatal(p)
	}
	if len(p.Rows[0].Values) != 3 || *p.Pagination.TotalRows != 1 {
		t.Fatal(p)
	}
	b, _ := json.Marshal(p)
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), "unknown") {
		t.Fatal(string(b))
	}
}
func TestPaginationAndStableOrder(t *testing.T) {
	for _, count := range []int{0, 1, 237, 600} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			s := base()
			s.count = func(c Criteria) (int, error) { return count, nil }
			s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
				if len(c.StableOrder) != 1 || c.StableOrder[0].Field != "id" {
					t.Fatal(c)
				}
				rows := []Row{}
				for i := c.Offset; i < min(count, c.Offset+c.Limit); i++ {
					rows = append(rows, Row{"id": i + 1, "name": "duplicate", "status": "active", "salary": 3000})
				}
				return rows, nil
			}
			g := newGrid(t, config(), s)
			seen := map[string]bool{}
			for page := 1; page <= max(1, (count+24)/25); page++ {
				p, e := g.Query(ctx, actor, Request{Page: page, Sort: []Sort{{"name", Asc, ""}}})
				if e != nil {
					t.Fatal(e)
				}
				if *p.Pagination.TotalRows != count || p.Pagination.HasPrevious != (page > 1) {
					t.Fatal(p)
				}
				for _, r := range p.Rows {
					id := fmt.Sprint(r.Values["id"])
					if seen[id] {
						t.Fatal("unstable order")
					}
					seen[id] = true
				}
			}
			p, e := g.Query(ctx, actor, Request{Page: 1000})
			if e != nil || len(p.Rows) != 0 || p.Pagination.HasNext {
				t.Fatal(p, e)
			}
		})
	}
	s := base()
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		rows := []Row{}
		for i := 0; i < c.Limit; i++ {
			rows = append(rows, Row{"id": i, "name": "A", "status": "active", "salary": 1})
		}
		return rows, nil
	}
	g := newGrid(t, config(), noCount{s})
	p, e := g.Query(ctx, actor, Request{})
	if e != nil || p.Pagination.TotalRows != nil || !p.Pagination.HasNext {
		t.Fatal(p, e)
	}
	c := config()
	c.DisablePagination = true
	g = newGrid(t, c, base())
	if _, e = g.Query(ctx, actor, Request{Page: 2}); !errors.Is(e, ErrQuery) {
		t.Fatal(e)
	}
	for _, r := range []Request{{Page: -1}, {PageSize: -1}, {PageSize: 101}, {PageSize: 13}, {Page: math.MaxInt, PageSize: 100}} {
		if _, e = g.Query(ctx, actor, r); !errors.Is(e, ErrQuery) {
			t.Fatal(r, e)
		}
	}
}
func TestExplicitEmptySortClearsDefaults(t *testing.T) {
	c := config()
	c.DefaultSort = []Sort{{"name", Asc, ""}}
	source := base()
	var fetched Criteria
	source.fetch = func(_ context.Context, criteria Criteria) ([]Row, error) {
		fetched = criteria
		return nil, nil
	}
	g := newGrid(t, c, source)
	for _, tc := range []struct {
		body string
		want []Sort
	}{
		{`{}`, c.DefaultSort},
		{`{"sort":[]}`, []Sort{}},
	} {
		var req Request
		if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
			t.Fatal(err)
		}
		page, err := g.Query(ctx, actor, req)
		if err != nil || !reflect.DeepEqual(page.Applied.Sort, tc.want) ||
			!slices.Equal(fetched.Sort, tc.want) || len(fetched.StableOrder) == 0 {
			t.Fatalf("request %s: applied %v, criteria %+v, err %v", tc.body, page.Applied.Sort, fetched, err)
		}
	}
}

func TestFilteringSortingAndQuickSearch(t *testing.T) {
	s := base()
	var got Criteria
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) { got = c; return nil, nil }
	g := newGrid(t, config(), s)
	f := &Expression{And: []Expression{*leaf("salary", GTE, 3000), {Or: []Expression{*leaf("status", Eq, "active"), *leaf("name", Contains, "ann")}}}}
	req := Request{Page: 2, PageSize: 10, Filters: f, Search: "anna", Sort: []Sort{{"salary", Desc, ""}, {"name", Asc, ""}}}
	p, e := g.Query(ctx, actor, req)
	if e != nil {
		t.Fatal(e)
	}
	if got.Offset != 10 || got.Limit != 11 || len(got.Sort) != 2 || len(got.StableOrder) != 1 || got.Filter.And[1].Or[0].Operator != ContainsFold || !reflect.DeepEqual(p.Applied, req) {
		t.Fatal(got, p)
	}
	for _, req := range []Request{{Filters: leaf("missing", Eq, "x")}, {Filters: leaf("internal", Eq, "x")}, {Filters: leaf("name", GT, "x")}, {Filters: leaf("salary", Eq, "3")}, {Filters: leaf("status", Eq, "bogus")}, {Filters: leaf("salary", In, []int{})}, {Filters: leaf("salary", Between, []int{1})}, {Filters: &Expression{And: []Expression{}}}, {Filters: &Expression{Field: "name", And: []Expression{}, Operator: Eq, Value: raw("x")}}, {Filters: &Expression{Field: "name", Operator: Eq, Value: json.RawMessage(`broken`)}}, {Search: strings.Repeat("a", 513)}, {Sort: []Sort{{"missing", Asc, ""}}}, {Sort: []Sort{{"internal", Asc, ""}}}, {Sort: []Sort{{"salary", "sideways", ""}}}, {Sort: []Sort{{"salary", Asc, "first"}}}, {Sort: []Sort{{"salary", Asc, ""}, {"salary", Desc, ""}}}} {
		if _, e = g.Query(ctx, actor, req); e == nil {
			t.Fatal(req)
		}
	}
	for _, key := range []string{"name", "status", "salary"} {
		_, e = g.Query(ctx, actor, Request{Filters: leaf(key, Eq, "x' OR 1=1 --")})
		if key == "name" && e != nil {
			t.Fatal(e)
		}
		if key != "name" && e == nil {
			t.Fatal(key)
		}
	}
	c := config()
	c.DisableFiltering = true
	g = newGrid(t, c, base())
	if _, e = g.Query(ctx, actor, Request{Filters: f}); e == nil {
		t.Fatal("disabled filter")
	}
	if _, e = g.Query(ctx, actor, Request{Search: "x"}); e == nil {
		t.Fatal("disabled quick")
	}
}
func TestDefaultsAndViews(t *testing.T) {
	c := config()
	c.Fields = []FieldOptions{{ID: "name", DefaultSort: &DefaultSort{Desc, 2}, Width: "150px", Label: "Employee", LabelKey: "models.employee.fields.name.label", Description: "Name", DescriptionKey: "models.employee.fields.name.help", Component: "text", Position: Position(2)}, {ID: "salary", DefaultSort: &DefaultSort{Asc, 1}, Filterable: Bool(false)}}
	g := newGrid(t, c, base())
	s, e := g.Schema(ctx, actor)
	if e != nil || len(s.DefaultSort) != 2 || s.DefaultSort[0].Field != "salary" {
		t.Fatal(s, e)
	}
	if s.Fields[g.byID["name"]].DefaultSort.Priority != 2 {
		t.Fatal(s)
	}
	c = config()
	c.Columns = []string{"status", "name", "id"}
	c.Fields = []FieldOptions{{ID: "name", Type: LongText, Searchable: Bool(false)}}
	g = newGrid(t, c, base())
	s, _ = g.Schema(ctx, actor)
	if !slices.Equal(s.Columns, c.Columns) {
		t.Fatal(s.Columns)
	}
	c = config()
	c.DefaultSort = []Sort{{"salary", Desc, ""}}
	g = newGrid(t, c, base())
	p, e := g.Query(ctx, actor, Request{Sort: []Sort{{"name", Asc, ""}}})
	if e != nil || p.Applied.Sort[0].Field != "name" {
		t.Fatal(p, e)
	}
	c = config()
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) { return a.Field != "salary", nil })
	g = newGrid(t, c, base())
	s, _ = g.Schema(ctx, actor)
	for _, f := range s.Fields {
		if f.ID == "salary" {
			t.Fatal(s)
		}
	}
	if _, e = g.Query(ctx, actor, Request{Sort: []Sort{{"salary", Asc, ""}}}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
}
func TestActionsPrecedenceAndBatch(t *testing.T) {
	b := binding(t)
	var calls atomic.Int64
	s := base()
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		if !slices.Contains(c.Fields, "internal") {
			t.Fatal("dependency not fetched")
		}
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 2, "internal": "open"}, {"id": 2, "name": "B", "status": "archived", "salary": 3, "internal": "closed"}}, nil
	}
	c := config()
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		return a.Field != "internal" || a.Operation == InternalPermission, nil
	})
	c.Actions = []Action{{ID: "edit", Placement: RowPlacement, Binding: b, Route: "employees.edit", Enabled: true, Fields: []string{"internal"}, DisabledReasonKey: "employees.archived", EvaluateBatch: func(_ context.Context, _ auth.Principal, _ string, rows []Row) ([]Availability, error) {
		calls.Add(1)
		if len(rows) != 2 || len(rows[0]) != 1 {
			t.Fatal(rows)
		}
		return []Availability{{Enabled: true}, {ReasonKey: "private.internal.reason"}}, nil
	}}, {ID: "create", Placement: Toolbar, Binding: bindingFor(t, "employees", "create"), Route: "employees.create", Enabled: false, Available: func(context.Context, auth.Principal, string) (Availability, error) {
		t.Fatal("disabled callback")
		return Availability{}, nil
	}}}
	g := newGrid(t, c, s)
	p, e := g.Query(ctx, actor, Request{})
	if e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 1 || !p.Rows[0].Actions["edit"].Enabled || p.Rows[1].Actions["edit"].ReasonKey != "employees.archived" {
		t.Fatal(p)
	}
	for _, r := range p.Rows {
		if _, ok := r.Values["internal"]; ok {
			t.Fatal(r)
		}
	}
	c.Actions[0].Enabled = false
	c.Actions[0].HideUnavailable = true
	g = newGrid(t, c, base())
	if _, e = g.Query(ctx, actor, Request{}); e != nil || calls.Load() != 1 {
		t.Fatal(e, calls.Load())
	}
	c.Actions[0].Enabled = true
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		return a.Operation != ActionPermission, nil
	})
	g = newGrid(t, c, base())
	s1, e := g.Schema(ctx, actor)
	if e != nil || len(s1.Actions) != 0 || calls.Load() != 1 {
		t.Fatal(s1, e)
	}
	c.Policy = PolicyFunc(allPolicy)
	c.Actions[0].HideUnavailable = false
	c.Actions[0].EvaluateBatch = func(context.Context, auth.Principal, string, []Row) ([]Availability, error) {
		return nil, errors.New("private database details")
	}
	g = newGrid(t, c, s)
	p, e = g.Query(ctx, actor, Request{})
	if e != nil || p.Rows[0].Actions["edit"].Enabled {
		t.Fatal(p, e)
	}
	c.Actions[0].EvaluateBatch = nil
	c.Actions[0].CanExecute = func(_ context.Context, _ auth.Principal, _ string, r Row) (Availability, error) {
		return Availability{}, errors.New("private")
	}
	g = newGrid(t, c, s)
	p, e = g.Query(ctx, actor, Request{})
	if e != nil || p.Rows[0].Actions["edit"].Enabled {
		t.Fatal(p, e)
	}
	c.Actions[0].CanExecute = nil
	g = newGrid(t, c, s)
	p, e = g.Query(ctx, actor, Request{})
	if e != nil || !p.Rows[0].Actions["edit"].Enabled {
		t.Fatal(p, e)
	}
}
func TestTemplatesExportsFailuresAndRace(t *testing.T) {
	s := base()
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1, "internal": "safe"}}, nil
	}
	c := config()
	c.Policy = PolicyFunc(allPolicy)
	g := newGrid(t, c, s)
	schema, _ := g.Schema(ctx, actor)
	template := Template{Version: Version, GridID: "employees", Name: "Active", SchemaVersion: schema.SchemaVersion, Query: Request{Filters: leaf("status", Eq, "active")}, Columns: []string{"id", "name"}}
	b, _ := json.Marshal(template)
	var restored Template
	if e := json.Unmarshal(b, &restored); e != nil {
		t.Fatal(e)
	}
	p, e := g.ApplyTemplate(ctx, actor, restored)
	if e != nil || len(p.Rows[0].Values) != 2 {
		t.Fatal(p, e)
	}
	template.SchemaVersion = "stale"
	if _, e = g.ApplyTemplate(ctx, actor, template); e == nil {
		t.Fatal("stale")
	}
	template.SchemaVersion = schema.SchemaVersion
	template.GroupBy = []string{"status"}
	if _, e = g.ApplyTemplate(ctx, actor, template); e == nil {
		t.Fatal("group")
	}
	template.GroupBy = nil
	template.Columns = []string{"secret"}
	if _, e = g.ApplyTemplate(ctx, actor, template); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	c.Fields = []FieldOptions{{ID: "internal", Views: &Views{}}, {ID: "salary", Views: &Views{Table: true}}}
	g = newGrid(t, c, s)
	p, e = g.ExportPage(ctx, actor, Request{})
	if e != nil || len(p.Rows[0].Values) != 3 || p.Actions != nil {
		t.Fatal(p, e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 8; j++ {
				if _, e := g.Query(ctx, actor, Request{}); e != nil {
					t.Error(e)
				}
			}
		}()
	}
	wg.Wait()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = g.Query(canceled, actor, Request{}); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	s = base()
	s.fetch = func(context.Context, Criteria) ([]Row, error) { return nil, errors.New("SQL secrets") }
	g = newGrid(t, config(), s)
	if _, e = g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
		t.Fatal(e)
	}
	s = base()
	s.count = func(Criteria) (int, error) { return -1, nil }
	g = newGrid(t, config(), s)
	if _, e = g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
		t.Fatal(e)
	}
	for _, e := range []error{nil, ErrQuery, ErrDenied, ErrSource} {
		h := HTTPError(e)
		if e == nil {
			if h != nil {
				t.Fatal(h)
			}
			continue
		}
		var p *controller.HTTPError
		if !errors.As(h, &p) || p.Message != "" {
			t.Fatal(h)
		}
	}
}
func TestHTTP(t *testing.T) {
	g := newGrid(t, config(), base())
	for _, tc := range []struct {
		method, path, body string
		fn                 controller.Func
		status             int
	}{{"GET", "/schema", "", g.SchemaAction, 200}, {"GET", "/?page=2&pageSize=10&sort=-name&q=ann", "", g.ListAction, 200}, {"GET", "/?page=0", "", g.ListAction, 400}, {"GET", "/?page=x", "", g.ListAction, 400}, {"GET", "/?unknown=x", "", g.ListAction, 400}, {"GET", "/?q=a&q=b", "", g.ListAction, 400}, {"POST", "/query", `{"page":1}`, g.QueryAction, 200}, {"POST", "/query", `{"page":-1}`, g.QueryAction, 400}, {"POST", "/query", `broken`, g.QueryAction, 400}} {
		t.Run(tc.path+tc.body, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			controller.Action(tc.fn).ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	// Router installation is explicit; constructing a Grid adds no CRUD route.
	r, _ := router.New("stdlib", stdlib.Options{})
	if e := r.GET("/schema", controller.Action(g.SchemaAction)); e != nil {
		t.Fatal(e)
	}
	h, e := r.Finalize()
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/employees/1", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
