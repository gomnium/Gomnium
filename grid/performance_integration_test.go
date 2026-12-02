//go:build integration

package grid

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	policyStore "github.com/gomnium/gomnium/auth/rbac/store/orm"
	"github.com/gomnium/gomnium/grid/internal/testing/models"
	"github.com/gomnium/gomnium/orm"
)

type timedPostgresPolicy struct {
	store               *policyStore.Store
	single, bulk, nanos atomic.Int64
}

func (s *timedPostgresPolicy) Check(ctx context.Context, p auth.Principal, m rbac.Match, k []string) (bool, error) {
	s.single.Add(1)
	start := time.Now()
	defer func() { s.nanos.Add(time.Since(start).Nanoseconds()) }()
	return s.store.Check(ctx, p, m, k)
}
func (s *timedPostgresPolicy) CheckMany(ctx context.Context, p auth.Principal, c []rbac.Check) ([]bool, error) {
	s.bulk.Add(1)
	start := time.Now()
	defer func() { s.nanos.Add(time.Since(start).Nanoseconds()) }()
	return s.store.CheckMany(ctx, p, c)
}

type measuredORMSource struct {
	Source
	counter      Counter
	fetch, count atomic.Int64
}

func (s *measuredORMSource) Fetch(c context.Context, p auth.Principal, q Criteria) ([]Row, error) {
	s.fetch.Add(1)
	return s.Source.Fetch(c, p, q)
}
func (s *measuredORMSource) Count(c context.Context, p auth.Principal, q Criteria) (int, error) {
	s.count.Add(1)
	return s.counter.Count(c, p, q)
}

// measureWidePostgres is run inside the real container-owned Auth/RBAC/Grid proof.
// The individual-policy wrapper reproduces the old per-check transaction path;
// both variants execute the SAME PostgreSQL store, models, scopes and predicates.
func measureWidePostgres(t *testing.T, db *sql.DB, client *models.Client, store *policyStore.Store, owner, manager auth.Principal, role rbac.Role) {
	t.Helper()
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	metadata := new(models.WideEmployee).ORMMetadata()
	if len(metadata.Fields) != 48 {
		t.Fatal(len(metadata.Fields))
	}
	fieldKeys := map[string]map[Operation]string{}
	grant := func(key string) {
		p, e := store.CreatePermission(ctx, owner, key, "")
		check(e)
		check(store.GrantPermission(ctx, owner, role.ID, p.ID))
	}
	grant("wide:read")
	for _, f := range metadata.Fields {
		fieldKeys[f.ID] = map[Operation]string{}
		for _, op := range []Operation{Read, FilterPermission, SortPermission, CreatePermission, UpdatePermission, ExportPermission, IdentityPermission} {
			key := "wide." + f.ID + ":" + string(op)
			fieldKeys[f.ID][op] = key
			if f.ID == "salary" && op == Read || f.Primary && op != IdentityPermission {
				continue
			}
			grant(key)
		}
	}
	actions := []Action{}
	actionKeys := map[string]string{}
	for _, id := range []string{"edit", "details", "archive"} {
		key := "wide:" + id
		actionKeys[id] = key
		grant(key)
		actions = append(actions, Action{ID: id, Placement: RowPlacement, Enabled: true, Binding: bindingFor(t, "employees", id), Route: "employees." + id, Fields: []string{"status"}, CanExecute: func(_ context.Context, _ auth.Principal, _ string, row Row) (Availability, error) {
			return Availability{Enabled: row["status"] != "archived"}, nil
		}})
	}
	check(client.WithTx(ctx, nil, func(tx *models.Client) error {
		for i := 0; i < 250; i++ {
			row := models.WideEmployee{FirstName: "Anna", Status: "active", Salary: 5000, Field01: "stable"}
			if e := row.Create(ctx, tx); e != nil {
				return e
			}
		}
		return nil
	}))
	// A second inherited role grants an unrelated permission; the existing real
	// policy graph already supplies direct+ancestor unions and fresh receipts.
	request := Request{Page: 2, PageSize: 25, Sort: []Sort{{"first_name", Asc, ""}, {"status", Desc, ""}}, Filters: &Expression{And: []Expression{*leaf("first_name", ContainsFold, "anna"), *leaf("status", Eq, "active"), *leaf("field01", Eq, "stable")}}}
	for _, baseline := range []bool{true, false} {
		measured := &timedPostgresPolicy{store: store}
		authorizer, e := rbac.New(measured)
		check(e)
		policy, e := NewRBACPolicy(authorizer, "wide:read", fieldKeys, actionKeys)
		check(e)
		var selected Policy = policy
		if baseline {
			selected = individualPolicy{policy}
		}
		native, e := Orm[models.WideEmployee](client, OrmOptions[models.WideEmployee]{Scope: func(context.Context, auth.Principal) ([]orm.Condition, error) {
			return []orm.Condition{orm.Eq("Active", false)}, nil
		}})
		check(e)
		source := &measuredORMSource{Source: native, counter: native.(Counter)}
		g, e := New(Config{ID: "wide", ControllerID: "employees", Identity: &Identity{}, Policy: selected, Actions: actions, Fields: []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}}}, source)
		check(e)
		start := time.Now()
		schema, e := g.Schema(ctx, manager)
		check(e)
		schemaTime := time.Since(start)
		schemaCalls := measured.single.Load() + measured.bulk.Load()
		schemaAuth := measured.nanos.Load()
		measured.single.Store(0)
		measured.bulk.Store(0)
		measured.nanos.Store(0)
		start = time.Now()
		page, e := g.Query(ctx, manager, request)
		check(e)
		queryTime := time.Since(start)
		queryCalls := measured.single.Load() + measured.bulk.Load()
		if len(page.Rows) != 25 || len(page.Actions) != 3 || len(schema.Fields) != 46 || source.count.Load() != 1 || source.fetch.Load() != 1 {
			t.Fatal(len(page.Rows), len(page.Actions), len(schema.Fields), source.count.Load(), source.fetch.Load())
		}
		for _, row := range page.Rows {
			if row.Key == "" {
				t.Fatal("missing key")
			}
			if _, ok := row.Values["id"]; ok {
				t.Fatal("hidden ID leaked")
			}
			if _, ok := row.Values["salary"]; ok {
				t.Fatal("denied salary leaked")
			}
		}
		if !baseline && (schemaCalls != 1 || queryCalls != 1) {
			t.Fatal(schemaCalls, queryCalls)
		}
		t.Logf("REAL POSTGRES baseline=%v fields=48 rows=25 filters=3 sorts=2 actions=3 schema_auth_transactions=%d schema_wall=%s schema_auth=%s query_auth_transactions=%d query_wall=%s query_auth=%s ORM_count_queries=%d ORM_page_queries=%d", baseline, schemaCalls, schemaTime, time.Duration(schemaAuth), queryCalls, queryTime, time.Duration(measured.nanos.Load()), source.count.Load(), source.fetch.Load())
	}
	// Explicit pool ownership remains unchanged after measurements.
	check(db.PingContext(ctx))
}
