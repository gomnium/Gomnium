package grid

import (
	"context"
	"errors"
	"testing"

	"github.com/gomnium/gomnium/auth"
)

func relationSource() *source {
	s := base()
	s.d.Fields = append(s.d.Fields, Field{ID: "department", Type: Relation, Relation: &Relationship{Kind: "belongsTo", Target: "departments", ValueType: Integer}}, Field{ID: "skills", Type: Relation, Relation: &Relationship{Kind: "manyToMany", Target: "skills", ValueType: Integer, Multiple: true}}, Field{ID: "reports", Type: Relation, Relation: &Relationship{Kind: "hasMany", Target: "employees", ValueType: Integer, Multiple: true}}, Field{ID: "profile", Type: Relation, Relation: &Relationship{Kind: "hasOne", Target: "profiles", ValueType: Integer}})
	return s
}
func TestRelationOptionsBoundedAuthorization(t *testing.T) {
	targetSource := base()
	var seen Criteria
	targetSource.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		seen = c
		return []Row{{"id": 7, "name": "Engineering", "status": "active", "salary": 0}}, nil
	}
	target := newGrid(t, config(), targetSource)
	b := binding(t)
	c := config()
	c.Policy = PolicyFunc(allPolicy)
	c.Relations = []RelationOptions{{Field: "department", Target: target, ValueField: "id", LabelField: "name", Binding: b, Route: "employees.edit"}}
	g := newGrid(t, c, relationSource())
	schema, e := g.Schema(ctx, actor)
	if e != nil {
		t.Fatal(e)
	}
	f := schema.Fields[g.byID["department"]]
	if f.Relation.OptionsRoute != "employees.edit" || len(f.Relation.AllowedFields) != 2 || f.Sortable || f.Visible {
		t.Fatal(f)
	}
	page, e := g.Options(ctx, actor, "department", OptionsRequest{Page: 2, PageSize: 10, Search: "Eng", Filters: leaf("id", GT, 0)})
	if e != nil {
		t.Fatal(e)
	}
	if len(page.Options) != 1 || page.Options[0].Label != "Engineering" || seen.Offset != 10 || seen.Limit != 11 || len(seen.Filter.And) != 2 {
		t.Fatal(page, seen)
	}
	if _, e = g.Options(ctx, actor, "skills", OptionsRequest{}); !errors.Is(e, ErrQuery) {
		t.Fatal(e)
	}
	c.Policy = PublicPolicy{Fields: []string{"id"}}
	g = newGrid(t, c, relationSource())
	if _, e = g.Options(ctx, actor, "department", OptionsRequest{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	c.Policy = PolicyFunc(func(_ context.Context, _ auth.Principal, a Access) (bool, error) {
		return a.Operation != OptionsPermission, nil
	})
	g = newGrid(t, c, relationSource())
	if _, e = g.Options(ctx, actor, "department", OptionsRequest{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	c.Policy = PolicyFunc(allPolicy)
	target.policy = PublicPolicy{Fields: []string{"id"}}
	g = newGrid(t, c, relationSource())
	if _, e = g.Options(ctx, actor, "department", OptionsRequest{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	schema, e = g.Schema(ctx, actor)
	if e != nil || schema.Fields[g.byID["department"]].Relation.OptionsRoute != "" {
		t.Fatal(schema, e)
	}
	target.policy = PublicPolicy{Fields: []string{"id", "name"}}
	if _, e = g.Options(ctx, actor, "department", OptionsRequest{Search: "Engineering", Filters: leaf("salary", Eq, 0)}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
}
func TestRelationConfigurationRejectsInventedOrUnsafeEdges(t *testing.T) {
	target := newGrid(t, config(), base())
	b := binding(t)
	valid := RelationOptions{Field: "department", Target: target, ValueField: "id", LabelField: "name", Binding: b, Route: "employees.edit"}
	for _, change := range []func(*RelationOptions){func(r *RelationOptions) { r.Field = "missing" }, func(r *RelationOptions) { r.Field = "name" }, func(r *RelationOptions) { r.Target = nil }, func(r *RelationOptions) { r.Binding = nil }, func(r *RelationOptions) { r.Route = "missing" }, func(r *RelationOptions) { r.ValueField = "missing" }, func(r *RelationOptions) { r.ValueField = "name" }, func(r *RelationOptions) { r.LabelField = "salary" }, func(r *RelationOptions) { r.ValueField = "status" }} {
		r := valid
		change(&r)
		c := config()
		c.Relations = []RelationOptions{r}
		if _, e := New(c, relationSource()); e == nil {
			t.Fatal(r)
		}
	}
	c := config()
	c.Relations = []RelationOptions{valid, valid}
	if _, e := New(c, relationSource()); e == nil {
		t.Fatal("duplicate")
	}
	s := relationSource()
	s.d.Fields[5].Relation.Kind = "recursiveUnknown"
	if _, e := New(config(), s); e == nil {
		t.Fatal("kind")
	}
}
