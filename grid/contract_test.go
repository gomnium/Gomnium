package grid

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/rbac"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gomnium/gomnium/grid/internal/testing/models"
)

func TestEmployeeWireContract(t *testing.T) {
	client, mock := ormFixture(t)
	src, e := Orm[models.Employee](client)
	if e != nil {
		t.Fatal(e)
	}
	c := Config{ID: "employees", Identity: &Identity{Fields: []string{"public_id"}, Resolve: func(_ context.Context, _ auth.Principal, row Row) (string, error) {
		return row["public_id"].(string), nil
	}}, Title: "Employees", TitleKey: "models.employee.title", Subtitle: "Team directory", Description: "Find employees by name, status and department.", Policy: PolicyFunc(allPolicy), Fields: []FieldOptions{{ID: "id", Views: &Views{}, Sortable: Bool(false)}, {ID: "first_name", DefaultSort: &DefaultSort{Asc, 1}, Width: "180px", Searchable: Bool(true)}, {ID: "status", Type: Enum, Values: []string{"active", "archived"}}, {ID: "salary", Views: &Views{Detail: true}}}}
	principal, _ := authenticated(t, "employee-reviewer")
	keys := map[string]map[Operation]string{}
	grants := []rbac.Permission{{Key: "employees:read"}, {Key: "employees:edit"}, {Key: "employees:delete"}, {Key: "employees.public_id:identify"}}
	for _, id := range []string{"first_name", "status", "active", "birth_date", "department_id", "department", "skills", "profile"} {
		keys[id] = map[Operation]string{}
		for _, op := range []Operation{Read, FilterPermission, SortPermission} {
			key := "employees." + id + ":" + string(op)
			keys[id][op] = key
			grants = append(grants, rbac.Permission{Key: key})
		}
	}
	keys["public_id"] = map[Operation]string{IdentityPermission: "employees.public_id:identify"}
	store := &measuredPolicyStore{grants: map[string][]rbac.Permission{principal.User().ID: grants}}
	authorizer, _ := rbac.New(store)
	c.Policy, e = NewRBACPolicy(authorizer, "employees:read", keys, map[string]string{"edit": "employees:edit", "delete": "employees:delete"})
	if e != nil {
		t.Fatal(e)
	}
	c.Actions = []Action{{ID: "edit", LabelKey: "controllers.employees.actions.edit", Placement: RowPlacement, Enabled: true, Binding: binding(t), Route: "employees.edit", Fields: []string{"status"}, DisabledReasonKey: "employees.archived", CanExecute: func(_ context.Context, _ auth.Principal, _ string, row Row) (Availability, error) {
		return Availability{Enabled: row["status"] != "archived"}, nil
	}}, {ID: "delete", LabelKey: "controllers.employees.actions.delete", Placement: RowPlacement, Enabled: false, Binding: bindingFor(t, "employees", "delete"), Route: "employees.delete"}}
	g := newGrid(t, c, src)
	schema, e := g.Schema(ctx, principal)
	if e != nil {
		t.Fatal(e)
	}
	mock.ExpectQuery(`SELECT COUNT`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(237))
	birth := time.Date(1990, 1, 2, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`SELECT .*LIMIT 26 OFFSET 25`).WillReturnRows(sqlmock.NewRows([]string{"id", "first_name", "status", "active", "birth_date", "department_id", "public_id"}).AddRow(42, "Anna", "archived", true, birth, 7, "a0000000-0000-4000-8000-000000000042"))
	page, e := g.Query(ctx, principal, Request{Page: 2})
	if e != nil {
		t.Fatal(e)
	}
	for name, v := range map[string]any{"schema": schema, "page": page} {
		data, e := json.MarshalIndent(v, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		data = append(data, '\n')
		path := filepath.Join("testdata", name+".json")
		if os.Getenv("UPDATE_GRID_CONTRACT") == "1" {
			if e = os.WriteFile(path, data, 0644); e != nil {
				t.Fatal(e)
			}
		}
		want, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(data, want) {
			t.Fatalf("%s wire contract drift; review before updating", name)
		}
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
