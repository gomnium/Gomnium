//go:build integration

package grid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	policyStore "github.com/gomnium/gomnium/auth/rbac/store/orm"
	authStore "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database/postgres"
	"github.com/gomnium/gomnium/grid/internal/testing/models"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

type verifiedIdentity struct{ subject string }

func (verifiedIdentity) Name() string { return "verified" }
func (v verifiedIdentity) Verify(context.Context, auth.Credentials) (auth.Claims, error) {
	return auth.Claims{Key: auth.Key{Provider: "verified", Issuer: "https://trusted.example", Subject: v.subject}}, nil
}
func TestPostgresGridWithRealRBACAndRelations(t *testing.T) {
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	ctx := t.Context()
	db, e := postgres.New(postgres.Options{URL: fixture.Start(t), MaxOpenConns: 10})
	check(e)
	t.Cleanup(func() { _ = db.Close() })
	// Auth/RBAC retain their reviewed Atlas histories. Only the disposable Grid
	// fixture graph uses Schema.Create; production Grid creates no tables at all.
	am, e := authStore.Migrations(db)
	check(e)
	_, e = am.Up(ctx)
	check(e)
	pm, e := policyStore.Migrations(db)
	check(e)
	_, e = pm.Up(ctx)
	check(e)
	accounts, e := authStore.New(authStore.Options{DB: db, Dialect: "postgres"})
	check(e)
	service, e := auth.NewService(auth.Options{Store: accounts, Provision: auth.AutomaticProvisioning})
	check(e)
	principal := func(subject string) auth.Principal {
		p, e := service.Authenticate(ctx, verifiedIdentity{subject}, auth.Credentials{})
		check(e)
		return p
	}
	owner := principal("owner")
	reader := principal("reader")
	manager := principal("manager")
	policies, e := policyStore.New(policyStore.Options{DB: db, Dialect: "postgres", ManagementPermission: "policy:manage"})
	check(e)
	_, e = policies.Bootstrap(ctx, uuid.MustParse(owner.User().ID), rbac.RoleInput{Key: "operators", Name: "Operators"})
	check(e)
	readRole, e := policies.CreateRole(ctx, owner, rbac.RoleInput{Key: "readers", Name: "Readers"})
	check(e)
	manageRole, e := policies.CreateRole(ctx, owner, rbac.RoleInput{Key: "managers", Name: "Managers"})
	check(e)
	grant := func(role uuid.UUID, key string) {
		permission, e := policies.CreatePermission(ctx, owner, key, "")
		check(e)
		check(policies.GrantPermission(ctx, owner, role, permission.ID))
	}
	for _, key := range []string{"employees:read", "employees.id:read", "employees.first_name:read", "employees.first_name:filter", "employees.first_name:sort", "employees.active:read", "employees.active:filter", "employees.status:read", "employees.status:filter", "employees.birth_date:read", "employees.birth_date:filter", "employees.salary:read", "employees.salary:filter", "employees.salary:sort", "employees.salary:export", "employees.department:read", "employees.department:filter", "employees.skills:read", "employees.skills:filter"} {
		grant(readRole.ID, key)
	}
	salaryPermission, e := policies.CreatePermission(ctx, owner, "employees:edit", "")
	check(e)
	check(policies.GrantPermission(ctx, owner, manageRole.ID, salaryPermission.ID))
	check(policies.AssignRole(ctx, owner, uuid.MustParse(reader.User().ID), readRole.ID))
	check(policies.AssignRole(ctx, owner, uuid.MustParse(manager.User().ID), readRole.ID))
	check(policies.AssignRole(ctx, owner, uuid.MustParse(manager.User().ID), manageRole.ID))
	authorizer, e := rbac.New(policies)
	check(e)
	grants := map[string]map[Operation]string{}
	for _, id := range []string{"id", "first_name", "active", "status", "birth_date", "salary", "department", "skills"} {
		grants[id] = map[Operation]string{Read: "employees." + id + ":read", FilterPermission: "employees." + id + ":filter", SortPermission: "employees." + id + ":sort", ExportPermission: "employees." + id + ":export"}
	}
	policy, e := NewRBACPolicy(authorizer, "employees:read", grants, map[string]string{"edit": "employees:edit"})
	check(e)
	client, e := models.NewClient(db, "postgres")
	check(e)
	check(client.Schema.Create(ctx))
	exerciseNativePostgres(t, client)
	dep := models.Department{Name: "Engineering"}
	check(dep.Create(ctx, client))
	other := models.Department{Name: "Other tenant"}
	check(other.Create(ctx, client))
	skill := models.Skill{Name: "Go"}
	check(skill.Create(ctx, client))
	birthday := time.Date(1990, 1, 2, 0, 0, 0, 0, time.UTC)
	check(client.WithTx(ctx, nil, func(tx *models.Client) error {
		for i := 0; i < 625; i++ {
			department := dep.ID
			if i >= 600 {
				department = other.ID
			}
			employee := models.Employee{FirstName: fmt.Sprintf("Anna %03d", i%10), Status: "active", Salary: 3000 + i, Active: i%2 == 0, BirthDate: &birthday, DepartmentID: &department, Secret: "never expose", Token: "private"}
			if i%3 == 0 {
				employee.Status = "archived"
			}
			if err := employee.Create(ctx, tx, "Active"); err != nil {
				return err
			}
			if i%2 == 0 {
				if err := employee.AddSkills(ctx, tx, skill.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}))
	scopes := OrmOptions[models.Employee]{Scope: func(context.Context, auth.Principal) ([]orm.Condition, error) {
		return []orm.Condition{orm.Eq("DepartmentID", dep.ID)}, nil
	}, Relations: map[string]func(context.Context, auth.Principal) ([]orm.Condition, error){"department": func(context.Context, auth.Principal) ([]orm.Condition, error) {
		return []orm.Condition{orm.Eq("ID", dep.ID)}, nil
	}, "skills": func(context.Context, auth.Principal) ([]orm.Condition, error) {
		return []orm.Condition{orm.Eq("ID", skill.ID)}, nil
	}}}
	src, e := Orm[models.Employee](client, scopes)
	check(e)
	g := newGrid(t, Config{ID: "employees", Identity: &Identity{}, Policy: policy, Fields: []FieldOptions{{ID: "department", Filterable: Bool(true)}, {ID: "skills", Filterable: Bool(true)}}, Actions: []Action{{ID: "edit", Placement: RowPlacement, Binding: binding(t), Route: "employees.edit", Enabled: true, Fields: []string{"status"}, CanExecute: func(_ context.Context, _ auth.Principal, _ string, r Row) (Availability, error) {
		return Availability{Enabled: r["status"] != "archived"}, nil
	}}}}, src)
	seen := map[string]bool{}
	for page := 1; page <= 24; page++ {
		result, e := g.Query(ctx, manager, Request{Page: page, Sort: []Sort{{"first_name", Asc, ""}}})
		check(e)
		if *result.Pagination.TotalRows != 600 || len(result.Rows) != 25 {
			t.Fatal(result.Pagination)
		}
		for _, row := range result.Rows {
			id := fmt.Sprint(row.Values["id"])
			if seen[id] {
				t.Fatal("duplicate across stable pages")
			}
			seen[id] = true
			data, _ := json.Marshal(row)
			if strings.Contains(string(data), "never expose") || strings.Contains(string(data), "secret") {
				t.Fatal(string(data))
			}
			if row.Actions["edit"].Enabled != (row.Values["status"] != "archived") {
				t.Fatal(row)
			}
		}
	}
	if len(seen) != 600 {
		t.Fatal(len(seen))
	}
	for _, query := range []Request{{Filters: leaf("first_name", ContainsFold, "ANNA 001")}, {Filters: leaf("salary", Between, []int{3100, 3199})}, {Filters: leaf("birth_date", Between, []string{"1980-01-01T00:00:00Z", "2000-01-01T00:00:00Z"})}, {Filters: leaf("active", Eq, true)}, {Filters: leaf("department", Eq, dep.ID)}, {Filters: leaf("skills", HasAll, []int{skill.ID})}, {Filters: &Expression{And: []Expression{*leaf("active", Eq, true), {Or: []Expression{*leaf("salary", GT, 3100), *leaf("salary", LT, 3050)}}}}}} {
		p, e := g.Query(ctx, manager, query)
		check(e)
		if *p.Pagination.TotalRows < 1 || len(p.Rows) == 0 {
			t.Fatal(query, p.Pagination)
		}
	}
	none, e := g.Query(ctx, manager, Request{Filters: leaf("first_name", Contains, "' OR 1=1 --")})
	check(e)
	if *none.Pagination.TotalRows != 0 {
		t.Fatal(none)
	}
	salary, e := client.QueryEmployee().Where(orm.Eq("DepartmentID", dep.ID)).Count(ctx)
	check(e)
	if salary != 600 {
		t.Fatal(salary)
	}
	p, e := g.Query(ctx, reader, Request{})
	check(e)
	if len(p.Actions) != 0 {
		t.Fatal("reader acquired edit")
	}
	state, e := g.Schema(ctx, manager)
	check(e)
	template := Template{Version: Version, GridID: "employees", Name: "Salary", SchemaVersion: state.SchemaVersion, Query: Request{Filters: leaf("salary", GT, 3200)}}
	inspection, e := policies.Inspect(ctx, owner, uuid.MustParse(manager.User().ID))
	check(e)
	for _, permission := range inspection.Permissions {
		if permission.Key == "employees.salary:read" {
			check(policies.RevokePermission(ctx, owner, readRole.ID, permission.ID))
		}
	}
	if _, e = g.ApplyTemplate(ctx, manager, template); !errors.Is(e, ErrQuery) {
		t.Fatal(e)
	}
	if _, e = g.Query(ctx, manager, Request{Sort: []Sort{{"salary", Asc, ""}}}); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	t.Run("wide PostgreSQL authorization metrics", func(t *testing.T) { measureWidePostgres(t, db, client, policies, owner, manager, manageRole) })
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = g.Query(canceled, manager, Request{}); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
