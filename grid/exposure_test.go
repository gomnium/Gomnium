package grid

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/orm"
)

// Explicit opt-in does not grant fields: the embedded evaluator still decides
// each operation with the actual Auth principal, including unknown accounts.
type protectedPolicy struct{ Policy }

func (protectedPolicy) ProtectedFields() bool { return true }

func TestProtectedFieldsRequirePrincipalOptInAndIndependentGrants(t *testing.T) {
	reviewer, _ := authenticated(t, "reviewer")
	unknown, _ := authenticated(t, "unknown")
	for _, tc := range []struct {
		name           string
		p              auth.Principal
		optIn, allowed bool
	}{
		{"anonymous", auth.Principal{}, true, false}, {"unknown", unknown, true, false},
		{"ordinary-policy", reviewer, false, false}, {"authorized", reviewer, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := base()
			s.d.Fields[3].Exposure = orm.Protected
			s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
				if slices.Contains(c.Fields, "salary") != tc.allowed {
					t.Fatal("incorrect SQL projection", c)
				}
				return []Row{{"id": 1, "name": "Ada", "salary": 12345, "internal": "never public"}}, nil
			}
			policy := PolicyFunc(func(_ context.Context, p auth.Principal, a Access) (bool, error) {
				if a.Field == "salary" {
					return p.Valid() && p.User().ID == "reviewer" && a.Operation == Read, nil
				}
				return PublicPolicy{Fields: []string{"id", "name"}}.Allow(ctx, p, a)
			})
			c := config()
			c.Policy = policy
			if tc.optIn {
				c.Policy = protectedPolicy{policy}
			}
			g := newGrid(t, c, s)
			schema, e := g.Schema(ctx, tc.p)
			if e != nil {
				t.Fatal(e)
			}
			if slices.ContainsFunc(schema.Fields, func(f Field) bool { return f.ID == "salary" }) != tc.allowed {
				t.Fatal(schema)
			}
			for _, f := range schema.Fields {
				if f.ID == "salary" && (f.Views.Update || f.Views.Create || f.Views.Export || f.Filterable || f.Sortable) {
					t.Fatal(f)
				}
			}
			page, e := g.Query(ctx, tc.p, Request{})
			if e != nil {
				t.Fatal(e)
			}
			_, found := page.Rows[0].Values["salary"]
			if found != tc.allowed {
				t.Fatal(page)
			}
			if _, e = g.Query(ctx, tc.p, Request{Filters: leaf("salary", Eq, 12345)}); !errors.Is(e, ErrDenied) {
				t.Fatal(e)
			}
			if _, e = g.Query(ctx, tc.p, Request{Sort: []Sort{{Field: "salary", Direction: Asc}}}); !errors.Is(e, ErrDenied) {
				t.Fatal(e)
			}
			if e = g.AuthorizeField(ctx, tc.p, "salary", UpdatePermission); !errors.Is(e, ErrDenied) {
				t.Fatal(e)
			}
			if _, e = g.ExportPage(ctx, tc.p, Request{}); !errors.Is(e, ErrDenied) {
				t.Fatal(e)
			}

		})
	}
	// Even an explicitly listed protected field in PublicPolicy stays denied for
	// a valid account; the public policy cannot opt into the protected capability.
	s := base()
	s.d.Fields[3].Exposure = orm.Protected
	g := newGrid(t, config(), s)
	if e := g.AuthorizeField(ctx, reviewer, "salary", Read); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	s.d.Fields[3].Exposure = orm.Private
	if _, e := New(config(), s); !errors.Is(e, ErrConfiguration) {
		t.Fatal("private source field accepted", e)
	}
	s.d.Fields[3].Exposure = "unknown"
	if _, e := New(config(), s); !errors.Is(e, ErrConfiguration) {
		t.Fatal(e)
	}
}

func TestProtectedRBACAndPolicyErrors(t *testing.T) {
	p, _ := authenticated(t, "reviewer")
	a, e := rbac.New(grantsStore{grants: map[string][]rbac.Permission{"reviewer": {{Key: "employees:read"}, {Key: "employees.id:read"}, {Key: "employees.salary:read"}, {Key: "employees.salary:sort"}, {Key: "employees.salary:filter"}, {Key: "employees.salary:export"}}}})
	if e != nil {
		t.Fatal(e)
	}
	policy, e := NewRBACPolicy(a, "employees:read", map[string]map[Operation]string{"id": {Read: "employees.id:read"}, "salary": {Read: "employees.salary:read", SortPermission: "employees.salary:sort", FilterPermission: "employees.salary:filter", ExportPermission: "employees.salary:export", UpdatePermission: "employees.salary:update"}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	c := config()
	c.Policy = policy
	s := base()
	s.d.Fields[3].Exposure = orm.Protected
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		if !slices.Contains(c.Fields, "salary") {
			t.Fatal(c)
		}
		return []Row{{"id": 1, "salary": 12345}}, nil
	}
	g := newGrid(t, c, s)
	if _, e = g.Query(ctx, p, Request{Sort: []Sort{{Field: "salary", Direction: Desc}}, Filters: leaf("salary", GT, 1)}); e != nil {
		t.Fatal(e)
	}
	if _, e = g.ExportPage(ctx, p, Request{}); e != nil {
		t.Fatal(e)
	}
	if e = g.AuthorizeField(ctx, p, "salary", UpdatePermission); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	// Writes have independent grants; neither update implies read nor read update.
	if keys := policy.keys(Access{Field: "salary", Operation: UpdatePermission}); slices.Contains(keys, "employees.salary:read") {
		t.Fatal(keys)
	}
	failure := errors.New("policy unavailable")
	c.Policy = protectedPolicy{PolicyFunc(func(context.Context, auth.Principal, Access) (bool, error) { return false, failure })}
	g = newGrid(t, c, s)
	if _, e = g.Schema(ctx, p); !errors.Is(e, failure) {
		t.Fatal(e)
	}
	if e = g.AuthorizeField(ctx, p, "salary", Read); !errors.Is(e, failure) {
		t.Fatal(e)
	}
	if e = g.AuthorizeField(ctx, p, "missing", Read); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if e = g.AuthorizeField(ctx, p, "salary", Operation("unknown")); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if e = g.AuthorizeField(canceled, p, "salary", Read); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestOptionsActionPropagatesTrustedPrincipalAndDeniesProtectedTargets(t *testing.T) {
	p, service := authenticated(t, "reviewer")
	targetSource := base()
	targetSource.d.Fields[1].Exposure = orm.Protected
	targetSource.fetch = func(context.Context, Criteria) ([]Row, error) { return []Row{{"id": 1, "name": "Approved label"}}, nil }
	policy := protectedPolicy{PolicyFunc(func(_ context.Context, p auth.Principal, a Access) (bool, error) {
		return p.Valid() && p.User().ID == "reviewer", nil
	})}
	c := config()
	c.Policy = policy
	target := newGrid(t, c, targetSource)
	c.Relations = []RelationOptions{{Field: "department", Target: target, ValueField: "id", LabelField: "name", Binding: binding(t), Route: "employees.edit"}}
	g := newGrid(t, c, relationSource())
	adapter, e := controller.New(controller.Options{RejectUnknownFields: true})
	if e != nil {
		t.Fatal(e)
	}
	handler, e := adapter.Handler(func(c *controller.Context) error { return g.OptionsAction(c, "department") })
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		user   string
		status int
	}{{"", 403}, {"reviewer", 200}, {"unknown", 403}} {
		var h http.Handler = handler
		if tc.user != "" {
			middleware, e := authentication.New(service, sessionStub{record: record(tc.user)})
			if e != nil {
				t.Fatal(e)
			}
			h = middleware.Middleware(h)
		}
		req := httptest.NewRequest("POST", "/options", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-User-ID", "reviewer")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		if tc.status != 200 && strings.Contains(w.Body.String(), "Approved label") {
			t.Fatal(w.Body.String())
		}
	}
	// The selector-specific BulkPolicy path must not bypass classification.
	target.policy = &selectorPolicy{}
	if _, e := g.Options(ctx, p, "department", OptionsRequest{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	target.policy = protectedPolicy{PolicyFunc(allPolicy)}
	if _, e := g.Options(ctx, p, "department", OptionsRequest{}); e != nil {
		t.Fatal(e)
	}
	// Parent-edge protection also applies before target lookups.
	parent := relationSource()
	parent.d.Fields[5].Exposure = orm.Protected
	c.Policy = PolicyFunc(allPolicy)
	g = newGrid(t, c, parent)
	if _, e := g.Options(ctx, p, "department", OptionsRequest{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
}
