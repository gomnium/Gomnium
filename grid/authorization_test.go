package grid

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
)

type measuredPolicyStore struct {
	single, bulk atomic.Int64
	nanos        atomic.Int64
	mu           sync.RWMutex
	grants       map[string][]rbac.Permission
}

func (s *measuredPolicyStore) Check(_ context.Context, p auth.Principal, m rbac.Match, k []string) (bool, error) {
	s.single.Add(1)
	start := time.Now()
	defer func() { s.nanos.Add(time.Since(start).Nanoseconds()) }()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return rbac.Allows(m, k, s.grants[p.User().ID]), nil
}
func (s *measuredPolicyStore) CheckMany(_ context.Context, p auth.Principal, r []rbac.Check) ([]bool, error) {
	s.bulk.Add(1)
	start := time.Now()
	defer func() { s.nanos.Add(time.Since(start).Nanoseconds()) }()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return rbac.Decide(r, s.grants[p.User().ID])
}

type individualPolicy struct{ Policy } // hides only the optional bulk capability
func wideDescription(n int) Description {
	fields := []Field{{ID: "id", Type: Integer, Primary: true, Unique: true, Sortable: true, ReadOnly: true}, {ID: "name", Type: String, Sortable: true, Searchable: true, FilterOperators: OperatorsFor(String, false)}, {ID: "status", Type: String, Sortable: true, FilterOperators: OperatorsFor(String, false)}, {ID: "salary", Type: Integer, Sortable: true, FilterOperators: OperatorsFor(Integer, false)}}
	for i := 4; i < n; i++ {
		fields = append(fields, Field{ID: fmt.Sprintf("f%02d", i), Type: String, Sortable: true, FilterOperators: OperatorsFor(String, false)})
	}
	return Description{Fields: fields}
}
func performanceGrid(t testing.TB, baseline bool) (*Grid, *measuredPolicyStore, auth.Principal, Request) {
	t.Helper()
	service, e := auth.NewService(auth.Options{Store: identityStore{}})
	if e != nil {
		t.Fatal(e)
	}
	p, e := service.Resume(context.Background(), record("manager"))
	if e != nil {
		t.Fatal(e)
	}
	d := wideDescription(48)
	grants := []rbac.Permission{{Key: "employees:read"}}
	fieldKeys := map[string]map[Operation]string{}
	for _, f := range d.Fields {
		fieldKeys[f.ID] = map[Operation]string{}
		for _, op := range []Operation{Read, FilterPermission, SortPermission, CreatePermission, UpdatePermission, ExportPermission, IdentityPermission} {
			key := "employees." + f.ID + ":" + string(op)
			fieldKeys[f.ID][op] = key
			if f.ID == "salary" && op == Read || f.ID == "id" && op != IdentityPermission {
				continue
			}
			grants = append(grants, rbac.Permission{Key: key})
		}
	}
	actions := []Action{}
	actionKeys := map[string]string{}
	for _, id := range []string{"edit", "details", "archive"} {
		key := "employees:" + id
		actionKeys[id] = key
		grants = append(grants, rbac.Permission{Key: key})
		actions = append(actions, Action{ID: id, Placement: RowPlacement, Enabled: true, Binding: bindingFor(t, "employees", id), Route: "employees." + id, Fields: []string{"status"}, CanExecute: func(_ context.Context, _ auth.Principal, _ string, row Row) (Availability, error) {
			return Availability{Enabled: row["status"] != "archived"}, nil
		}})
	}
	store := &measuredPolicyStore{grants: map[string][]rbac.Permission{"manager": grants, "reader": {{Key: "employees:read"}, {Key: "employees.name:read"}}}}
	a, _ := rbac.New(store)
	policy, e := NewRBACPolicy(a, "employees:read", fieldKeys, actionKeys)
	if e != nil {
		t.Fatal(e)
	}
	var selected Policy = policy
	if baseline {
		selected = individualPolicy{policy}
	}
	src := &source{d: d, count: func(Criteria) (int, error) { return 250, nil }, fetch: func(_ context.Context, c Criteria) ([]Row, error) {
		rows := make([]Row, c.Limit)
		for i := range rows {
			r := Row{"id": c.Offset + i + 1, "name": "Anna", "status": "active", "salary": 5000}
			for _, f := range d.Fields[4:] {
				r[f.ID] = "stable"
			}
			rows[i] = r
		}
		return rows, nil
	}}
	g, e := New(Config{ID: "employees", Identity: &Identity{}, Policy: selected, Actions: actions, Fields: []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}}}, src)
	if e != nil {
		t.Fatal(e)
	}
	r := Request{PageSize: 25, Sort: []Sort{{"name", Asc, ""}, {"status", Desc, ""}}, Filters: &Expression{And: []Expression{*leaf("name", ContainsFold, "Anna"), *leaf("status", Eq, "active"), *leaf("f04", Eq, "stable")}}}
	return g, store, p, r
}
func TestBulkGridOperationCountsAndNoRequestUserReuse(t *testing.T) {
	for _, baseline := range []bool{true, false} {
		g, store, p, r := performanceGrid(t, baseline)
		s, e := g.Schema(ctx, p)
		if e != nil {
			t.Fatal(e)
		}
		schemaCalls := store.single.Load() + store.bulk.Load()
		store.single.Store(0)
		store.bulk.Store(0)
		page, e := g.Query(ctx, p, r)
		if e != nil || len(page.Rows) != 25 || len(page.Actions) != 3 || page.Rows[0].Key == "" {
			t.Fatal(page, e)
		}
		queryCalls := store.single.Load() + store.bulk.Load()
		t.Logf("48 fields, 25 rows, 3 filters, 2 user sorts, 3 row actions; baseline=%v schema_store_calls=%d query_store_calls=%d", baseline, schemaCalls, queryCalls)
		if !baseline && (schemaCalls != 1 || queryCalls != 1 || store.single.Load() != 0) {
			t.Fatal(schemaCalls, queryCalls)
		}
		if baseline && (schemaCalls < 250 || queryCalls < 250) {
			t.Fatal("baseline fixture is not representative", schemaCalls, queryCalls)
		}
		if slices.Contains(s.Columns, "salary") || slices.Contains(s.Columns, "id") {
			t.Fatal(s.Columns)
		}
	}
	g, store, p, r := performanceGrid(t, false)
	reader, _ := authenticated(t, "reader")
	// Deliberately reuse the same caller context across independent users/requests.
	sameContext := authorizationContext(ctx, p)
	for _, who := range []auth.Principal{p, reader, p} {
		s, e := g.Schema(sameContext, who)
		if e != nil {
			t.Fatal(e)
		}
		if who.User().ID == "reader" && (len(s.Fields) != 1 || s.RowKey || len(s.Actions) != 0) {
			t.Fatal(s)
		}
	}
	store.mu.Lock()
	store.grants["manager"] = []rbac.Permission{{Key: "employees:read"}, {Key: "employees.name:read"}}
	store.mu.Unlock()
	if _, e := g.Query(sameContext, p, r); !errors.Is(e, ErrDenied) {
		t.Fatal("revoked query reused decisions", e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, e := g.Schema(sameContext, reader)
			if e != nil || len(s.Fields) != 1 {
				t.Error(s, e)
			}
		}()
	}
	wg.Wait()
}

type badBulkPolicy struct {
	Policy
	values []bool
	err    error
}

func (p badBulkPolicy) AllowMany(context.Context, auth.Principal, []Access) ([]bool, error) {
	return p.values, p.err
}
func TestOptionalBulkPolicyFailsClosed(t *testing.T) {
	for _, p := range []Policy{badBulkPolicy{Policy: PolicyFunc(allPolicy)}, badBulkPolicy{Policy: PolicyFunc(allPolicy), values: []bool{true}}, badBulkPolicy{Policy: PolicyFunc(allPolicy), err: ErrDenied}} {
		c := config()
		c.Policy = p
		g := newGrid(t, c, base())
		if _, e := g.Schema(ctx, actor); e == nil {
			t.Fatal("bad batch accepted")
		}
	}
	// Existing custom policies are still used directly, without imposing caching.
	calls := 0
	c := config()
	c.Policy = PolicyFunc(func(context.Context, auth.Principal, Access) (bool, error) { calls++; return false, nil })
	g := newGrid(t, c, base())
	if _, e := g.Schema(ctx, actor); !errors.Is(e, ErrDenied) || calls != 1 {
		t.Fatal(calls, e)
	}
}
func BenchmarkGridAuthorization(b *testing.B) {
	for _, baseline := range []bool{true, false} {
		name := "bulk"
		if baseline {
			name = "individual"
		}
		b.Run(name, func(b *testing.B) {
			g, store, p, r := performanceGrid(b, baseline)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, e := g.Query(context.Background(), p, r); e != nil {
					b.Fatal(e)
				}
			}
			b.ReportMetric(float64(store.single.Load()+store.bulk.Load())/float64(b.N), "auth-store-calls/op")
			b.ReportMetric(float64(store.nanos.Load())/float64(b.N), "auth-ns/op")
		})
	}
}

func TestBulkScopeBindsPrincipalAndDeniesUnknownDecisions(t *testing.T) {
	g, store, p, _ := performanceGrid(t, false)
	other, _ := authenticated(t, "reader")
	scoped := authorizationContext(ctx, p)
	if _, err := g.permissions(scoped, p); err != nil {
		t.Fatal(err)
	}
	if _, err := g.permissions(scoped, other); !errors.Is(err, ErrDenied) {
		t.Fatal("internal scope accepted another principal", err)
	}
	if allowed, err := g.allow(scoped, p, Read, "unclassified", ""); err != nil || allowed {
		t.Fatal(allowed, err)
	}
	if store.bulk.Load() != 1 {
		t.Fatal(store.bulk.Load())
	}
	// Calls outside a Grid operation retain the existing individual-policy path.
	if _, err := g.allow(ctx, p, Read, "name", ""); err != nil || store.single.Load() != 1 {
		t.Fatal(err, store.single.Load())
	}
}
