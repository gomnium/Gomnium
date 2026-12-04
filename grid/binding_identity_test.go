package grid

import (
	"context"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
	"testing"
)

func TestGridChecksControllerActionAndAliasIdentity(t *testing.T) {
	edit := binding(t)
	c := config()
	valid := Action{ID: "edit", Placement: RowPlacement, Enabled: true, Binding: edit, Route: "employees.edit"}
	for _, change := range []func(*Action){func(a *Action) { a.ID = "delete" }, func(a *Action) { a.ControllerID = "other" }, func(a *Action) { a.Route = "employees.delete" }, func(a *Action) { a.Binding = nil }, func(a *Action) { a.AliasFor = "delete" }, func(a *Action) { a.AliasFor = "BAD" }} {
		a := valid
		change(&a)
		c.Actions = []Action{a}
		if _, e := New(c, base()); e == nil {
			t.Fatal(a)
		}
		a.Enabled = false
		c.Actions = []Action{a}
		if _, e := New(c, base()); e == nil {
			t.Fatal("disabled invalid mapping", a)
		}
	}
	c.Actions = []Action{valid}
	c.ControllerID = "other"
	if _, e := New(c, base()); e == nil {
		t.Fatal("wrong Controller")
	}
	c.ControllerID = "employees"
	c.Policy = PolicyFunc(allPolicy)
	c.Actions = []Action{{ID: "download_csv", AliasFor: "export", Placement: Toolbar, Enabled: true, Binding: bindingFor(t, "employees", "export"), Route: "employees.export", ViewRoute: "exports.preview", Available: func(context.Context, auth.Principal, string) (Availability, error) {
		return Availability{Enabled: true}, nil
	}}}
	g := newGrid(t, c, base())
	s, e := g.Schema(ctx, actor)
	if e != nil || s.Actions[0].ID != "download_csv" || s.Actions[0].Route != "employees.export" || s.Actions[0].ViewRoute != "exports.preview" {
		t.Fatal(s, e)
	}
	copy := c.Actions[0]
	copy.ID = "download_again"
	c.Actions = append(c.Actions, copy)
	if _, e = New(c, base()); e == nil {
		t.Fatal("duplicate route mapping")
	}
}

func TestUnfinalizedGridBindingIsRejected(t *testing.T) {
	r, e := router.New("stdlib", stdlib.Options{})
	if e != nil {
		t.Fatal(e)
	}
	d, e := controller.NewDescriptor(controller.Metadata{ID: "employees", Title: "Employees", SourceLanguage: "en", Actions: []controller.ActionMetadata{{ID: "edit", Label: "Edit", RouteNames: []string{"employees.edit"}}}})
	if e != nil {
		t.Fatal(e)
	}
	bindings, e := controller.NewBindings(r, d)
	if e != nil {
		t.Fatal(e)
	}
	a, e := bindings.Bind("employees", "edit", func(c *controller.Context) error { return c.NoContent(204) })
	if e != nil {
		t.Fatal(e)
	}
	c := config()
	c.Actions = []Action{{ID: "edit", Placement: RowPlacement, Binding: a, Route: "employees.edit", Enabled: false}}
	if _, e = New(c, base()); e == nil {
		t.Fatal("unfinalized disabled action advertised")
	}
}
