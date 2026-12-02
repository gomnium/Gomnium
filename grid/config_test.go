package grid

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/auth"
)

func TestInvalidSetupIsRejectedBeforeRequests(t *testing.T) {
	badConfigs := []func(*Config){
		func(c *Config) { c.ID = "" }, func(c *Config) { c.Policy = nil }, func(c *Config) { c.PageSize = -1 }, func(c *Config) { c.PageSize = 101 }, func(c *Config) { c.MaxPageSize = -1 }, func(c *Config) { c.MaxPageSize = 1001 }, func(c *Config) { c.AllowedPageSizes = []int{-1, 25} }, func(c *Config) { c.AllowedPageSizes = []int{25, 25} }, func(c *Config) { c.AllowedPageSizes = []int{10} }, func(c *Config) { c.ReturnCount = Bool(true) },
		func(c *Config) { c.Fields = []FieldOptions{{ID: "unknown"}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name"}, {ID: "name"}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name", Type: Integer}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "internal", Sortable: Bool(true)}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "internal", Filterable: Bool(true)}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name", Operators: []Operator{GT}}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "status", Searchable: Bool(true)}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name", Width: "expression(evil)"}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name", Position: Position(-1)}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name", LabelKey: "Invalid"}} },
		func(c *Config) {
			c.Fields = []FieldOptions{{ID: "name", DefaultSort: &DefaultSort{Direction: Asc, Priority: 0}}}
		}, func(c *Config) {
			c.Fields = []FieldOptions{{ID: "name", DefaultSort: &DefaultSort{Direction: "bad", Priority: 1}}}
		}, func(c *Config) {
			c.Fields = []FieldOptions{{ID: "name", Sortable: Bool(false), DefaultSort: &DefaultSort{Direction: Asc, Priority: 1}}}
		}, func(c *Config) {
			c.Fields = []FieldOptions{{ID: "name", DefaultSort: &DefaultSort{Asc, 1}}, {ID: "salary", DefaultSort: &DefaultSort{Desc, 1}}}
		}, func(c *Config) { c.DefaultSort = []Sort{{"unknown", Asc, ""}} }, func(c *Config) {
			c.DefaultSort = []Sort{{"name", Asc, ""}}
			c.Fields = []FieldOptions{{ID: "name", DefaultSort: &DefaultSort{Asc, 1}}}
		},
		func(c *Config) { c.Columns = []string{"unknown"} }, func(c *Config) { c.Columns = []string{"name", "name"} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name", SortMapping: "unknown"}} }, func(c *Config) { c.Fields = []FieldOptions{{ID: "name", SortMapping: "internal"}} }, func(c *Config) { c.TitleKey = "Invalid" }, func(c *Config) { c.Title = strings.Repeat("x", 9000) },
		func(c *Config) { c.RowActionsPosition = "center" },
	}
	for i, change := range badConfigs {
		c := config()
		change(&c)
		src := Source(base())
		if i == 9 {
			src = noCount{base()}
		}
		if _, e := New(c, src); e == nil {
			t.Fatal(i, c)
		}
	}
	badSources := []func(*Description){func(d *Description) { d.Fields = nil }, func(d *Description) { d.Fields = append(d.Fields, d.Fields[0]) }, func(d *Description) { d.Fields[1].ID = "BAD!" }, func(d *Description) { d.Fields[0].Type = "invalid" }, func(d *Description) { d.Fields[0].Primary = false }, func(d *Description) { d.Fields[1].Primary = true; d.Fields[1].Unique = true }, func(d *Description) { d.Fields[1].FilterOperators = []Operator{HasAll} }, func(d *Description) { d.Fields[0].Default = json.RawMessage(`invalid`) }, func(d *Description) { d.Fields[1].Type = Relation }, func(d *Description) {
		for i := 0; i < 300; i++ {
			d.Fields = append(d.Fields, Field{ID: "x", Type: String})
		}
	}}
	for i, change := range badSources {
		s := base()
		change(&s.d)
		if _, e := New(config(), s); e == nil {
			t.Fatal(i)
		}
	}
	if _, e := New(config(), nil); e == nil {
		t.Fatal("nil source")
	}
	s := base()
	s.describeErr = errors.New("unavailable metadata")
	if _, e := New(config(), s); !errors.Is(e, ErrConfiguration) {
		t.Fatal(e)
	}
}
func TestOptionalConfigurationAndSafeSortMapping(t *testing.T) {
	s := base()
	s.d.Title = "Employees"
	s.d.TitleKey = "models.employee.title"
	s.d.Description = "People"
	s.d.DescriptionKey = "models.employee.description"
	c := config()
	c.PageSize = 7
	c.MaxPageSize = 8
	c.Fields = []FieldOptions{{ID: "name", SortMapping: "status", Sortable: Bool(true), Filterable: Bool(true), Operators: []Operator{Eq, Contains}, Description: "Employee name", DescriptionKey: "models.employee.fields.name.help", LabelKey: "models.employee.fields.name.label"}}
	g := newGrid(t, c, s)
	schema, e := g.Schema(ctx, actor)
	if e != nil || schema.Grid.TitleKey != "models.employee.title" || schema.Grid.DescriptionKey != "models.employee.description" || len(g.LocalizationDescriptors()) != 0 {
		t.Fatal(schema, e)
	}
	var got Criteria
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) { got = c; return nil, nil }
	if _, e = g.Query(ctx, actor, Request{Sort: []Sort{{"name", Asc, ""}}}); e != nil || got.Sort[0].Field != "status" {
		t.Fatal(got, e)
	}
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) { return a.Field != "status", nil })
	g = newGrid(t, c, s)
	if _, e = g.Query(ctx, actor, Request{Sort: []Sort{{"name", Asc, ""}}}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	c = config()
	c.Fields = []FieldOptions{{ID: "salary", Sortable: Bool(false), Filterable: Bool(false)}}
	g = newGrid(t, c, s)
	if _, e = g.Query(ctx, actor, Request{Sort: []Sort{{"salary", Asc, ""}}}); !errors.Is(e, ErrQuery) {
		t.Fatal(e)
	}
	c = config()
	c.Fields = []FieldOptions{{ID: "name", Type: LongText, Label: "Full name"}}
	c.ReturnCount = Bool(false)
	g = newGrid(t, c, s)
	if g.presentation.Count {
		t.Fatal("count override")
	}
}
func TestActionSetupAndRequestFailures(t *testing.T) {
	b := binding(t)
	action := Action{ID: "edit", Placement: RowPlacement, Enabled: true, Binding: b, Route: "employees.edit"}
	for _, change := range []func(*Action){func(a *Action) { a.ID = "" }, func(a *Action) { a.Placement = "unknown" }, func(a *Action) { a.ID = "create" }, func(a *Action) { a.Placement = Toolbar }, func(a *Action) { a.Binding = nil }, func(a *Action) { a.Route = "missing" }, func(a *Action) { a.LabelKey = "BAD" }, func(a *Action) { a.Icon = strings.Repeat("x", 65) }, func(a *Action) { a.Emphasis = "unknown" }, func(a *Action) { a.Fields = []string{"missing"} }, func(a *Action) { a.Fields = []string{"name", "name"} }, func(a *Action) {
		a.Available = func(context.Context, auth.Principal, string) (Availability, error) { return Availability{}, nil }
	}, func(a *Action) {
		a.CanExecute = func(context.Context, auth.Principal, string, Row) (Availability, error) { return Availability{}, nil }
		a.EvaluateBatch = func(context.Context, auth.Principal, string, []Row) ([]Availability, error) { return nil, nil }
	}} {
		a := action
		change(&a)
		c := config()
		c.Actions = []Action{a}
		if _, e := New(c, base()); e == nil {
			t.Fatal(a)
		}
	}
	c := config()
	c.Actions = []Action{action, action}
	if _, e := New(c, base()); e == nil {
		t.Fatal("duplicates")
	}
	c.Actions = make([]Action, 33)
	if _, e := New(c, base()); e == nil {
		t.Fatal("action limit")
	}
	// Row-policy denial prevents callbacks even when action-level RBAC grants.
	s := base()
	s.fetch = func(context.Context, Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "A", "status": "active", "salary": 1}}, nil
	}
	action.Fields = []string{"internal"}
	action.CanExecute = func(context.Context, auth.Principal, string, Row) (Availability, error) {
		t.Fatal("dependency denied")
		return Availability{}, nil
	}
	c = config()
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) { return a.Field != "internal", nil })
	c.Actions = []Action{action}
	g := newGrid(t, c, s)
	p, e := g.Query(ctx, actor, Request{})
	if e != nil || p.Rows[0].Actions["edit"].Enabled {
		t.Fatal(p, e)
	}
	action.Fields = nil
	action.CanExecute = nil
	action.ID = "download"
	action.AliasFor = "edit"
	action.Placement = Selection
	action.Available = func(context.Context, auth.Principal, string) (Availability, error) {
		return Availability{}, errors.New("private")
	}
	c.RowSelection = true
	c.Actions = []Action{action}
	g = newGrid(t, c, s)
	schema, e := g.Schema(ctx, actor)
	if e != nil || len(schema.Actions) != 1 || schema.Actions[0].Enabled {
		t.Fatal(schema, e)
	}
	action.HideUnavailable = true
	c.Actions = []Action{action}
	g = newGrid(t, c, s)
	schema, e = g.Schema(ctx, actor)
	if e != nil || len(schema.Actions) != 0 {
		t.Fatal(schema, e)
	}
	action.HideUnavailable = false
	c.DisableRowActions = true
	c.RowSelection = false
	c.Actions = []Action{action}
	g = newGrid(t, c, s)
	schema, e = g.Schema(ctx, actor)
	if e != nil || len(schema.Actions) != 0 {
		t.Fatal(schema, e)
	}
}
