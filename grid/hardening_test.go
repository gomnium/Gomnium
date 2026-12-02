package grid

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/controller"
)

func TestProjectionValidatesCustomSourceValues(t *testing.T) {
	c := Config{ID: "reports", Policy: PolicyFunc(allPolicy)}
	desc := Description{Fields: []Field{{ID: "id", Type: Integer, Primary: true, Unique: true, Sortable: true}, {ID: "amount", Type: Decimal, Precision: 12, Scale: 2, FilterOperators: OperatorsFor(Decimal, false)}, {ID: "tags", Type: Set, Values: []string{"go", "sql"}, FilterOperators: OperatorsFor(Set, false)}, {ID: "payload", Type: JSON}, {ID: "optional", Type: String, Nullable: true, FilterOperators: OperatorsFor(String, true)}}}
	valid := Row{"id": 1, "amount": "3000.00", "tags": []string{"go", "sql"}, "payload": map[string]any{"public": true}, "optional": nil, "unsolicited": "sensitive"}
	s := &source{d: desc, fetch: func(context.Context, Criteria) ([]Row, error) { return []Row{valid}, nil }}
	g := newGrid(t, c, s)
	p, e := g.Query(ctx, actor, Request{})
	if e != nil || len(p.Rows[0].Values) != 5 {
		t.Fatal(p, e)
	}
	for _, mutate := range []func(Row){func(r Row) { delete(r, "id") }, func(r Row) { r["id"] = nil }, func(r Row) { r["amount"] = 3.5 }, func(r Row) { r["tags"] = map[string]string{"private": "secret"} }, func(r Row) { r["tags"] = []string{"private"} }, func(r Row) { r["payload"] = func() {} }, func(r Row) { r["payload"] = strings.Repeat("x", 65537) }} {
		row := Row{}
		for k, v := range valid {
			row[k] = v
		}
		mutate(row)
		s.fetch = func(context.Context, Criteria) ([]Row, error) { return []Row{row}, nil }
		if _, e = g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
			t.Fatal(row, e)
		}
	}
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) { return make([]Row, c.Limit+1), nil }
	if _, e = g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
		t.Fatal(e)
	}
	s.count = func(Criteria) (int, error) { return 0, errors.New("private count failure") }
	if _, e = g.Query(ctx, actor, Request{}); !errors.Is(e, ErrSource) {
		t.Fatal(e)
	}
}
func TestAvailabilityCancellationMissingRowsAndConcurrentRequests(t *testing.T) {
	b := binding(t)
	c := config()
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		return a.Field != "internal" || a.Operation == InternalPermission, nil
	})
	c.Actions = []Action{{ID: "edit", Placement: RowPlacement, Enabled: true, Binding: b, Route: "employees.edit", Fields: []string{"internal"}, CanExecute: func(context.Context, auth.Principal, string, Row) (Availability, error) {
		t.Error("missing dependency callback")
		return Availability{Enabled: true}, nil
	}}}
	s := base()
	s.fetch = func(context.Context, Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1}}, nil
	}
	g := newGrid(t, c, s)
	p, e := g.Query(ctx, actor, Request{})
	if e != nil || p.Rows[0].Actions["edit"].Enabled {
		t.Fatal(p, e)
	}
	s.fetch = func(context.Context, Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1, "internal": "safe"}}, nil
	}
	c.Actions[0].CanExecute = nil
	c.Actions[0].EvaluateBatch = func(_ context.Context, _ auth.Principal, _ string, rows []Row) ([]Availability, error) {
		a := make([]Availability, len(rows))
		for i := range rows {
			a[i].Enabled = rows[i]["internal"] == "safe"
		}
		return a, nil
	}
	g = newGrid(t, c, s)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, e := g.Query(ctx, actor, Request{})
			if e != nil || !p.Rows[0].Actions["edit"].Enabled {
				t.Error(p, e)
			}
			if _, ok := p.Rows[0].Values["internal"]; ok {
				t.Error("internal leak")
			}
		}()
	}
	wg.Wait()
	run, cancel := context.WithCancel(ctx)
	c.Actions[0].EvaluateBatch = func(context.Context, auth.Principal, string, []Row) ([]Availability, error) {
		cancel()
		return []Availability{{Enabled: true}}, nil
	}
	g = newGrid(t, c, s)
	if _, e = g.Query(run, actor, Request{}); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	c.Actions[0].EvaluateBatch = nil
	c.Actions[0].CanExecute = func(context.Context, auth.Principal, string, Row) (Availability, error) {
		return Availability{Enabled: true, ReasonKey: "never.publish"}, nil
	}
	g = newGrid(t, c, s)
	p, e = g.Query(ctx, actor, Request{})
	if e != nil || p.Rows[0].Actions["edit"].ReasonKey != "" {
		t.Fatal(p, e)
	}
}
func TestHTTPRejectsUnknownQueryPropertiesAndPolicyFailures(t *testing.T) {
	g := newGrid(t, config(), base())
	for _, body := range []string{`{"unknown":true}`, `{"filters":{"field":"name","operator":"eq","value":"A","sql":"anything"}}`} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/query", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		controller.Action(g.QueryAction).ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	c := config()
	c.Policy = PolicyFunc(func(context.Context, auth.Principal, Access) (bool, error) { return false, ErrDenied })
	g = newGrid(t, c, base())
	for _, fn := range []controller.Func{g.SchemaAction, g.ListAction} {
		w := httptest.NewRecorder()
		controller.Action(fn).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != 403 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	c = config()
	c.Fields = []FieldOptions{{ID: "name", SortMapping: "status"}}
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		if a.Operation == FilterPermission {
			return false, ErrDenied
		}
		return true, nil
	})
	g = newGrid(t, c, base())
	if _, e := g.Schema(ctx, actor); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
}
func TestTemplateColumnsAndSourceCapabilitiesStayNarrow(t *testing.T) {
	c := config()
	c.Fields = []FieldOptions{{ID: "name", Values: []string{"A"}, Type: Enum, Searchable: Bool(false)}}
	s := base()
	s.fetch = func(context.Context, Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1}}, nil
	}
	g := newGrid(t, c, s)
	schema, e := g.Schema(ctx, actor)
	if e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(Template{Version: Version, GridID: "employees", Name: "Layout", SchemaVersion: schema.SchemaVersion, Columns: []string{"name", "id"}})
	var template Template
	_ = json.Unmarshal(data, &template)
	p, e := g.ApplyTemplate(ctx, actor, template)
	if e != nil || !slices.Equal(p.Columns, []string{"name", "id"}) {
		t.Fatal(p, e)
	}
	c.Fields = []FieldOptions{{ID: "status", Values: []string{"not.in.source"}}}
	if _, e = New(c, base()); e == nil {
		t.Fatal("expanded enum")
	}
	c.Fields = []FieldOptions{{ID: "name", Type: Enum}}
	if _, e = New(c, base()); e == nil {
		t.Fatal("missing enum")
	}
}

func TestPageResponseByteBudget(t *testing.T) {
	s := &source{d: Description{Fields: []Field{{ID: "id", Type: Integer, Primary: true, Unique: true, Sortable: true}, {ID: "body", Type: LongText}, {ID: "extra", Type: LongText}}}, fetch: func(context.Context, Criteria) ([]Row, error) {
		rows := make([]Row, 100)
		for i := range rows {
			rows[i] = Row{"id": i + 1, "body": strings.Repeat("x", 60000), "extra": strings.Repeat("x", 60000)}
		}
		return rows, nil
	}}
	g := newGrid(t, Config{ID: "bounded", Policy: PublicPolicy{Fields: []string{"id", "body", "extra"}}}, s)
	if _, err := g.Query(ctx, actor, Request{PageSize: 100}); !errors.Is(err, ErrSource) {
		t.Fatal(err)
	}
}

func TestPredicateReasonsUseAuthoredVocabulary(t *testing.T) {
	b := binding(t)
	s := base()
	s.fetch = func(context.Context, Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1}}, nil
	}
	c := config()
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) { return a.Field != "internal", nil })
	c.Actions = []Action{{ID: "edit", Placement: RowPlacement, Enabled: true, Binding: b, Route: "employees.edit", AllowedReasonKeys: []string{"employees.archived"}, DisabledReasonKey: "employees.unavailable", CanExecute: func(context.Context, auth.Principal, string, Row) (Availability, error) {
		return Availability{ReasonKey: "employees.archived"}, nil
	}}}
	g := newGrid(t, c, s)
	p, e := g.Query(ctx, actor, Request{})
	if e != nil || p.Rows[0].Actions["edit"].ReasonKey != "employees.archived" {
		t.Fatal(p, e)
	}
	c.Actions[0].AllowedReasonKeys = []string{"Bad"}
	if _, e = New(c, s); e == nil {
		t.Fatal("invalid reason key")
	}
	c.Actions[0].AllowedReasonKeys = []string{"employees.archived", "employees.archived"}
	if _, e = New(c, s); e == nil {
		t.Fatal("duplicate reason key")
	}
}
