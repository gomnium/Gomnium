package grid

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/auth"
)

func TestNonexecutableDisabledActionsAndBindingValidation(t *testing.T) {
	c := config()
	c.Policy = PolicyFunc(allPolicy)
	disabled := Action{ID: "create", Placement: Toolbar, Enabled: false}
	c.Actions = []Action{disabled}
	g := newGrid(t, c, base())
	schema, e := g.Schema(ctx, actor)
	if e != nil || len(schema.Actions) != 1 || schema.Actions[0].Enabled || schema.Actions[0].Route != "" {
		t.Fatal(schema, e)
	}
	data, e := json.Marshal(schema.Actions)
	if e != nil || strings.Contains(string(data), `"route"`) || !strings.Contains(string(data), `"enabled":false`) {
		t.Fatal(string(data), e)
	}
	for _, change := range []func(*Action){
		func(a *Action) { a.Enabled = true }, func(a *Action) { a.Route = "employees.create" },
		func(a *Action) { a.AliasFor = "new" }, func(a *Action) { a.ControllerID = "employees" }, func(a *Action) { a.Export = true },
		func(a *Action) {
			a.Available = func(context.Context, auth.Principal, string) (Availability, error) {
				return Availability{Enabled: true}, nil
			}
		},
		func(a *Action) { a.Fields = []string{"name"} },
	} {
		a := disabled
		change(&a)
		c.Actions = []Action{a}
		if _, e = New(c, base()); !errors.Is(e, ErrConfiguration) {
			t.Fatal(a, e)
		}
	}
	c.Actions = []Action{{ID: "create", Placement: Toolbar, Enabled: true, Binding: bindingFor(t, "employees", "create"), Route: "employees.create", Available: func(context.Context, auth.Principal, string) (Availability, error) {
		return Availability{Enabled: false}, nil
	}}}
	g = newGrid(t, c, base())
	schema, e = g.Schema(ctx, actor)
	if e != nil || len(schema.Actions) != 1 || schema.Actions[0].Enabled {
		t.Fatal(schema, e)
	}
	// Disabled descriptors do not register HTTP routes; actions remain independent
	// Controller bindings. The existing Router/RBAC tests cover execution denial.
	c.Policy = PublicPolicy{Fields: []string{"id"}}
	c.Actions = []Action{disabled}
	g = newGrid(t, c, base())
	schema, e = g.Schema(ctx, actor)
	if e != nil || len(schema.Actions) != 0 {
		t.Fatal(schema, e)
	}
}
