package grid

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	authorization "github.com/gomnium/gomnium/auth/middleware/rbac"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/controller"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
)

// These test stores exercise public Auth orchestration; principals are never
// constructed through reflection, unsafe state or client permission claims.
type identityStore struct{ auth.UserStore }

func (identityStore) Find(_ context.Context, k auth.Key) (auth.User, error) {
	return auth.User{ID: k.Subject}, nil
}
func authenticated(t *testing.T, id string) (auth.Principal, *auth.Service) {
	t.Helper()
	service, e := auth.NewService(auth.Options{Store: identityStore{}})
	if e != nil {
		t.Fatal(e)
	}
	p, e := service.Resume(ctx, record(id))
	if e != nil {
		t.Fatal(e)
	}
	return p, service
}
func record(id string) auth.SessionRecord {
	return auth.SessionRecord{UserID: id, Key: auth.Key{Provider: "local", Issuer: "local", Subject: id}, AuthenticatedAt: time.Now().Add(-time.Second)}
}

type grantsStore struct{ grants map[string][]rbac.Permission }

func (s grantsStore) Check(_ context.Context, p auth.Principal, m rbac.Match, keys []string) (bool, error) {
	return rbac.Allows(m, keys, s.grants[p.User().ID]), nil
}

type sessionStub struct {
	record auth.SessionRecord
	err    error
}

func (s sessionStub) Read(*http.Request) (auth.SessionRecord, error)                   { return s.record, s.err }
func (sessionStub) Write(http.ResponseWriter, *http.Request, auth.SessionRecord) error { return nil }
func (sessionStub) Destroy(http.ResponseWriter, *http.Request) error                   { return nil }
func TestRBACFieldPermissionsAndRouterMiddleware(t *testing.T) {
	employee, service := authenticated(t, "employee")
	manager, _ := authenticated(t, "manager")
	store := grantsStore{grants: map[string][]rbac.Permission{}}
	for _, user := range []string{"employee", "manager"} {
		store.grants[user] = []rbac.Permission{{Key: "employees:read"}, {Key: "employees.id:read"}, {Key: "employees.name:read"}, {Key: "employees.name:filter"}, {Key: "employees.name:sort"}}
	}
	store.grants["manager"] = append(store.grants["manager"], rbac.Permission{Key: "employees.salary:read"}, rbac.Permission{Key: "employees.salary:sort"}, rbac.Permission{Key: "employees.salary:export"}, rbac.Permission{Key: "employees:edit"})
	authorizer, e := rbac.New(store)
	if e != nil {
		t.Fatal(e)
	}
	fieldGrants := map[string]map[Operation]string{"id": {Read: "employees.id:read"}, "name": {Read: "employees.name:read", FilterPermission: "employees.name:filter", SortPermission: "employees.name:sort"}, "salary": {Read: "employees.salary:read", SortPermission: "employees.salary:sort", ExportPermission: "employees.salary:export"}, "internal": {InternalPermission: "employees.internal:internal"}}
	policy, e := NewRBACPolicy(authorizer, "employees:read", fieldGrants, map[string]string{"edit": "employees:edit"})
	if e != nil {
		t.Fatal(e)
	}
	// Mutating the caller's maps cannot grant a newly discovered field.
	fieldGrants["status"] = map[Operation]string{Read: "employees:read"}
	s := base()
	s.fetch = func(_ context.Context, c Criteria) ([]Row, error) {
		return []Row{{"id": 1, "name": "Anna", "salary": 5000, "status": "active", "internal": "secret"}}, nil
	}
	c := config()
	c.Policy = policy
	c.Actions = []Action{{ID: "edit", Placement: RowPlacement, Enabled: true, Binding: binding(t), Route: "employees.edit", CanExecute: func(_ context.Context, p auth.Principal, _ string, _ Row) (Availability, error) {
		if p.User().ID != "manager" {
			t.Error("RBAC-denied callback ran")
		}
		return Availability{Enabled: true}, nil
	}}}
	g := newGrid(t, c, s)
	for _, tc := range []struct {
		p       auth.Principal
		count   int
		actions int
	}{{employee, 2, 0}, {manager, 3, 1}} {
		schema, e := g.Schema(ctx, tc.p)
		if e != nil || len(schema.Fields) != tc.count || len(schema.Actions) != tc.actions {
			t.Fatal(schema, e)
		}
		page, e := g.Query(ctx, tc.p, Request{})
		if e != nil || len(page.Rows[0].Values) != tc.count {
			t.Fatal(page, e)
		}
	}
	if _, e = g.Query(ctx, employee, Request{Sort: []Sort{{"salary", Asc, ""}}}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if _, e = g.Query(ctx, employee, Request{Filters: leaf("salary", Eq, 5000)}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if _, e = g.Schema(ctx, auth.Principal{}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if _, e = g.Schema(ctx, func() auth.Principal { p, _ := authenticated(t, "ungranted"); return p }()); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	// Revoke while keeping the Grid alive; no global/schema cache restores access.
	store.grants["manager"] = slices.DeleteFunc(store.grants["manager"], func(p rbac.Permission) bool { return p.Key == "employees.salary:read" })
	schema, e := g.Schema(ctx, manager)
	if e != nil || len(schema.Fields) != 2 {
		t.Fatal(schema, e)
	}
	adapter, e := authentication.New(service, sessionStub{record: record("employee")})
	if e != nil {
		t.Fatal(e)
	}
	guard, e := authorization.New(authorizer)
	if e != nil {
		t.Fatal(e)
	}
	r, _ := router.New("stdlib", stdlib.Options{})
	if e = r.Use(adapter.Middleware); e != nil {
		t.Fatal(e)
	}
	if e = r.SetGuard(adapter); e != nil {
		t.Fatal(e)
	}
	api, e := r.SecureGroup("/api")
	if e != nil {
		t.Fatal(e)
	}
	if e = api.GET("/employees", controller.Action(g.ListAction), router.RouteOptions{Middleware: []router.Middleware{guard.Require("employees:read")}}); e != nil {
		t.Fatal(e)
	}
	h, e := r.Finalize()
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/employees", nil))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestRBACPolicyConfigurationAndDefaultDeny(t *testing.T) {
	a, _ := rbac.New(grantsStore{})
	for _, tc := range []struct {
		a       *rbac.Authorizer
		r       string
		f       map[string]map[Operation]string
		actions map[string]string
	}{{nil, "employees:read", nil, nil}, {a, "invalid", nil, nil}, {a, "employees:read", map[string]map[Operation]string{"BAD!": {Read: "a:b"}}, nil}, {a, "employees:read", map[string]map[Operation]string{"name": {"bad": "a:b"}}, nil}, {a, "employees:read", map[string]map[Operation]string{"name": {Read: "bad"}}, nil}, {a, "employees:read", nil, map[string]string{"BAD": "a:b"}}, {a, "employees:read", nil, map[string]string{"edit": "bad"}}} {
		if _, e := NewRBACPolicy(tc.a, tc.r, tc.f, tc.actions); e == nil {
			t.Fatal(tc)
		}
	}
	var zero *RBACPolicy
	if _, e := zero.Allow(ctx, actor, Access{}); e == nil {
		t.Fatal("nil policy")
	}
	p, _ := NewRBACPolicy(a, "employees:read", map[string]map[Operation]string{"name": {SortPermission: "employees.name:sort"}}, nil)
	for _, access := range []Access{{Operation: ActionPermission, Action: "missing"}, {Operation: SortPermission, Field: "name"}, {Operation: Read, Field: "missing"}, {Operation: CreatePermission}} {
		if ok, e := p.Allow(ctx, actor, access); ok || e != nil {
			t.Fatal(access, ok, e)
		}
	}
	public := PublicPolicy{Fields: []string{"id"}}
	if ok, e := public.Allow(ctx, actor, Access{Operation: ExportPermission, Field: "id"}); ok || e != nil {
		t.Fatal(ok, e)
	}
}
