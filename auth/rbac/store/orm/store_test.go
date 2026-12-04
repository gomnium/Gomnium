package orm

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gomnium/gomnium/auth"
	fixture "github.com/gomnium/gomnium/auth/internal/testing/rbacfixture"
	"github.com/gomnium/gomnium/auth/rbac"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models"
	native "github.com/gomnium/gomnium/auth/rbac/store/orm/models/ent"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

var adminRole = uuid.MustParse("00000000-0000-4000-8000-000000000011")
var roleID = uuid.MustParse("00000000-0000-4000-8000-000000000012")
var parentID = uuid.MustParse("00000000-0000-4000-8000-000000000013")
var permissionID = uuid.MustParse("00000000-0000-4000-8000-000000000014")
var userID = uuid.MustParse("00000000-0000-4000-8000-000000000015")

const management = "policy:manage"
const account = "00000000-0000-4000-8000-000000000001"

func testStore(t *testing.T) (*Store, sqlmock.Sqlmock, auth.Principal) {
	t.Helper()
	db, m, e := sqlmock.New()
	must(t, e)
	s, e := New(Options{DB: db, Dialect: "postgres", ManagementPermission: management})
	must(t, e)
	p, _, _ := fixture.PrincipalID(t, account)
	t.Cleanup(func() {
		if e := m.ExpectationsWereMet(); e != nil {
			t.Error(e)
		}
		_ = db.Close()
	})
	return s, m, p
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func want(t *testing.T, e, target error) {
	t.Helper()
	if !errors.Is(e, target) {
		t.Fatalf("got %v want %v", e, target)
	}
}

// Scripts model database boundaries, not PostgreSQL semantics. Real constraints,
// locking and persistence are exercised separately in the tagged container suite.
type step struct {
	pattern string
	columns []string
	values  [][]driver.Value
	exec    bool
}

func rows(pattern string, columns []string, values ...[]driver.Value) step {
	return step{pattern: pattern, columns: columns, values: values}
}
func execute(pattern string) step { return step{pattern: pattern, exec: true} }
func roleRows(values ...[]driver.Value) step {
	return rows(`SELECT.*gomnium_rbac_roles`, []string{"id", "key", "name", "parent_id"}, values...)
}
func rrow(id uuid.UUID, key string, parent any) []driver.Value {
	return []driver.Value{id.String(), key, key, parent}
}
func assignments(ids ...uuid.UUID) step {
	vals := [][]driver.Value{}
	for _, id := range ids {
		vals = append(vals, []driver.Value{uuid.NewString(), account, id.String()})
	}
	return rows(`SELECT.*gomnium_rbac_user_roles`, []string{"id", "user_id", "role_id"}, vals...)
}
func permissions(keys ...string) step {
	vals := [][]driver.Value{}
	for _, key := range keys {
		vals = append(vals, []driver.Value{permissionID.String(), key, "permission"})
	}
	return rows(`SELECT.*gomnium_rbac_permissions`, []string{"id", "key", "description"}, vals...)
}
func count(table string, n int) step {
	return rows(`SELECT COUNT.*`+table, []string{"count"}, []driver.Value{int64(n)})
}
func accounts(actor, target uuid.UUID, status string) step {
	values := [][]driver.Value{}
	if actor != uuid.Nil {
		values = append(values, []driver.Value{actor.String(), status})
	}
	if target != uuid.Nil && target != actor {
		values = append(values, []driver.Value{target.String(), status})
	}
	return rows(`SELECT id,status FROM public.gomnium_auth_users.*FOR SHARE`, []string{"id", "status"}, values...)
}
func policyRow(write bool, key string) step {
	suffix := `FOR SHARE`
	if write {
		suffix = `FOR UPDATE`
	}
	return rows(`SELECT.*gomnium_rbac_policy.*`+suffix, []string{"id", "management_key"}, []driver.Value{int64(1), key})
}
func authenticated(target uuid.UUID) []step {
	return []step{accounts(uuid.MustParse(account), target, "enabled"), rows(`SELECT EXISTS`, []string{"exists"}, []driver.Value{true})}
}
func adminPrefix(target uuid.UUID) []step {
	result := authenticated(target)
	return append(result, policyRow(true, management), assignments(adminRole), roleRows(rrow(adminRole, "operator", nil)), permissions(management))
}
func updateRole(id uuid.UUID) []step {
	return []step{execute(`UPDATE "public"."gomnium_rbac_roles"`), roleRows(rrow(id, "changed", nil))}
}
func expect(m sqlmock.Sqlmock, script []step, failAt int) {
	for i, s := range script {
		if s.exec {
			e := m.ExpectExec(s.pattern)
			if i == failAt {
				e.WillReturnError(errors.New("SQL-sensitive-details"))
				return
			}
			e.WillReturnResult(sqlmock.NewResult(0, 1))
		} else {
			e := m.ExpectQuery(s.pattern)
			if i == failAt {
				e.WillReturnError(errors.New("SQL-sensitive-details"))
				return
			}
			result := sqlmock.NewRows(s.columns)
			for _, v := range s.values {
				result.AddRow(v...)
			}
			e.WillReturnRows(result)
		}
	}
}
func TestAdministrativeTransactionsAndRollback(t *testing.T) {
	type operation struct {
		name   string
		target uuid.UUID
		steps  []step
		call   func(*Store, auth.Principal) error
	}
	ops := []operation{
		{name: "create role", steps: []step{count("gomnium_rbac_roles", 1), execute(`INSERT INTO "public"."gomnium_rbac_roles"`)}, call: func(s *Store, p auth.Principal) error {
			r, e := s.CreateRole(t.Context(), p, rbac.RoleInput{Key: "shipping", Name: "Shipping"})
			if e == nil && (r.ID == uuid.Nil || r.Key != "shipping") {
				t.Fatal(r)
			}
			return e
		}},
		{name: "create role with parent", steps: []step{count("gomnium_rbac_roles", 1), roleRows(rrow(parentID, "employee", nil)), execute(`INSERT INTO "public"."gomnium_rbac_roles"`)}, call: func(s *Store, p auth.Principal) error {
			role, err := s.CreateRoleWithParent(t.Context(), p, rbac.RoleInput{Key: "shipping", Name: "Shipping"}, parentID)
			if err == nil && (role.ParentID == nil || *role.ParentID != parentID) {
				t.Fatal(role)
			}
			return err
		}},
		{name: "update role", steps: append([]step{roleRows(rrow(roleID, "shipping", nil))}, updateRole(roleID)...), call: func(s *Store, p auth.Principal) error {
			return s.UpdateRole(t.Context(), p, roleID, "Changed", "description")
		}},
		{name: "permission", steps: []step{count("gomnium_rbac_permissions", 1), execute(`INSERT INTO "public"."gomnium_rbac_permissions"`)}, call: func(s *Store, p auth.Principal) error {
			r, e := s.CreatePermission(t.Context(), p, "shipments:read", "Read shipments")
			if e == nil && (r.ID == uuid.Nil || r.Key != "shipments:read") {
				t.Fatal(r)
			}
			return e
		}},
		{name: "assign", target: userID, steps: []step{roleRows(rrow(roleID, "shipping", nil)), count("gomnium_rbac_user_roles", 0), execute(`INSERT INTO "public"."gomnium_rbac_user_roles"`)}, call: func(s *Store, p auth.Principal) error { return s.AssignRole(t.Context(), p, userID, roleID) }},
		{name: "revoke role", target: userID, steps: []step{assignments(roleID), execute(`DELETE FROM "public"."gomnium_rbac_user_roles"`)}, call: func(s *Store, p auth.Principal) error { return s.RevokeRole(t.Context(), p, userID, roleID) }},
		{name: "grant", steps: []step{roleRows(rrow(roleID, "shipping", nil)), permissions("shipments:read"), execute(`INSERT INTO "public"."gomnium_rbac_role_permissions"`)}, call: func(s *Store, p auth.Principal) error { return s.GrantPermission(t.Context(), p, roleID, permissionID) }},
		{name: "revoke permission", steps: []step{rows(`SELECT.*gomnium_rbac_role_permissions`, []string{"id", "role_id", "permission_id"}, []driver.Value{uuid.NewString(), roleID.String(), permissionID.String()}), execute(`DELETE FROM "public"."gomnium_rbac_role_permissions"`)}, call: func(s *Store, p auth.Principal) error {
			return s.RevokePermission(t.Context(), p, roleID, permissionID)
		}},
		{name: "parent", steps: append([]step{roleRows(rrow(roleID, "shipping", nil)), roleRows(rrow(parentID, "parent", adminRole.String())), roleRows(rrow(adminRole, "root", nil))}, updateRole(roleID)...), call: func(s *Store, p auth.Principal) error { return s.SetParent(t.Context(), p, roleID, parentID) }},
		{name: "remove parent", steps: append([]step{roleRows(rrow(roleID, "shipping", parentID.String()))}, updateRole(roleID)...), call: func(s *Store, p auth.Principal) error { return s.SetParent(t.Context(), p, roleID, uuid.Nil) }},
		{name: "delete", steps: append(append([]step{roleRows(rrow(roleID, "shipping", nil)), roleRows(rrow(parentID, "child", roleID.String()))}, updateRole(parentID)...), assignments(roleID), execute(`DELETE FROM "public"."gomnium_rbac_user_roles"`), rows(`SELECT.*gomnium_rbac_role_permissions`, []string{"id", "role_id", "permission_id"}, []driver.Value{uuid.NewString(), roleID.String(), permissionID.String()}), execute(`DELETE FROM "public"."gomnium_rbac_role_permissions"`), execute(`DELETE FROM "public"."gomnium_rbac_roles"`)), call: func(s *Store, p auth.Principal) error { return s.DeleteRole(t.Context(), p, roleID) }},
		{name: "inspect", target: userID, steps: []step{assignments(roleID), roleRows(rrow(roleID, "shipping", parentID.String()), rrow(parentID, "base", nil)), permissions("shipments:read")}, call: func(s *Store, p auth.Principal) error {
			a, e := s.Inspect(t.Context(), p, userID)
			if e == nil && (len(a.AssignedRoles) != 1 || len(a.EffectiveRoles) != 2 || len(a.Permissions) != 1) {
				t.Fatal(a)
			}
			if e != nil && (len(a.AssignedRoles) != 0 || len(a.Permissions) != 0) {
				t.Fatal("partial result leaked")
			}
			return e
		}},
	}
	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			script := append(adminPrefix(op.target), op.steps...)
			for failAt := -2; failAt < len(script); failAt++ {
				t.Run(caseName(failAt), func(t *testing.T) {
					s, m, p := testStore(t)
					m.ExpectBegin()
					expect(m, script, failAt)
					if failAt >= 0 {
						m.ExpectRollback()
					} else if failAt == -2 {
						m.ExpectCommit()
					} else {
						m.ExpectCommit().WillReturnError(errors.New("uncertain-secret-commit"))
					}
					e := op.call(s, p)
					if failAt == -2 {
						must(t, e)
					} else {
						want(t, e, rbac.ErrUnavailable)
						if strings.Contains(e.Error(), "secret") || strings.Contains(e.Error(), "sensitive") {
							t.Fatal("storage error exposed")
						}
					}
				})
			}
		})
	}
}
func caseName(i int) string {
	if i == -2 {
		return "success"
	}
	if i == -1 {
		return "commit failure"
	}
	return fmt.Sprintf("database failure %02d", i)
}
func TestBootstrapAtomicAndOneUse(t *testing.T) {
	script := []step{accounts(uuid.Nil, userID, "enabled"), policyRow(true, ""), count("gomnium_rbac_roles", 0), count("gomnium_rbac_permissions", 0), execute(`INSERT INTO "public"."gomnium_rbac_roles"`), execute(`INSERT INTO "public"."gomnium_rbac_permissions"`), execute(`INSERT INTO "public"."gomnium_rbac_role_permissions"`), execute(`INSERT INTO "public"."gomnium_rbac_user_roles"`), execute(`UPDATE "public"."gomnium_rbac_policy"`), rows(`SELECT.*gomnium_rbac_policy`, []string{"id", "management_key"}, []driver.Value{int64(1), management})}
	for i := -2; i < len(script); i++ {
		t.Run(caseName(i), func(t *testing.T) {
			s, m, _ := testStore(t)
			m.ExpectBegin()
			expect(m, script, i)
			if i >= 0 {
				m.ExpectRollback()
			} else if i == -1 {
				m.ExpectCommit().WillReturnError(errors.New("uncertain"))
			} else {
				m.ExpectCommit()
			}
			r, e := s.Bootstrap(t.Context(), userID, rbac.RoleInput{Key: "operator", Name: "Operator"})
			if i == -2 {
				must(t, e)
				if r.ID == uuid.Nil {
					t.Fatal(r)
				}
			} else {
				want(t, e, rbac.ErrUnavailable)
				if r.ID != uuid.Nil {
					t.Fatal("uncommitted role leaked")
				}
			}
		})
	}
	for _, tc := range []struct {
		name  string
		steps []step
		err   error
	}{
		{"used", []step{accounts(uuid.Nil, userID, "enabled"), policyRow(true, management)}, rbac.ErrInitialized},
		{"disabled", []step{accounts(uuid.Nil, userID, "disabled")}, rbac.ErrDenied},
		{"nonempty", []step{accounts(uuid.Nil, userID, "enabled"), policyRow(true, ""), count("gomnium_rbac_roles", 1), count("gomnium_rbac_permissions", 0)}, rbac.ErrInitialized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m, _ := testStore(t)
			m.ExpectBegin()
			expect(m, tc.steps, -1)
			m.ExpectRollback()
			_, e := s.Bootstrap(t.Context(), userID, rbac.RoleInput{Key: "operator", Name: "Operator"})
			want(t, e, tc.err)
		})
	}
}
func TestAuthorizationAndFreshState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps []step
		want  bool
		err   error
	}{
		{name: "no roles", steps: []step{assignments()}},
		{name: "direct", steps: []step{assignments(roleID), roleRows(rrow(roleID, "reader", nil)), permissions("shipments:read")}, want: true},
		{name: "unknown", steps: []step{assignments(roleID), roleRows(rrow(roleID, "reader", nil)), permissions("users:read")}},
		{name: "multiple multilevel", steps: []step{assignments(roleID, parentID), roleRows(rrow(roleID, "child", parentID.String()), rrow(parentID, "parent", adminRole.String()), rrow(adminRole, "base", nil)), permissions("users:read", "shipments:read")}, want: true},
		{name: "unknown role", steps: []step{assignments(roleID), roleRows()}, err: rbac.ErrIntegrity},
		{name: "missing parent", steps: []step{assignments(roleID), roleRows(rrow(roleID, "child", parentID.String()))}, err: rbac.ErrIntegrity},
		{name: "cycle", steps: []step{assignments(roleID), roleRows(rrow(roleID, "child", parentID.String()), rrow(parentID, "parent", roleID.String()))}, err: rbac.ErrIntegrity},
		{name: "zero parent", steps: []step{assignments(roleID), roleRows(rrow(roleID, "child", uuid.Nil.String()))}, err: rbac.ErrIntegrity},
		{name: "malformed permission", steps: []step{assignments(roleID), roleRows(rrow(roleID, "reader", nil)), permissions("WILDCARD")}, err: rbac.ErrIntegrity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m, p := testStore(t)
			m.ExpectBegin()
			script := append(authenticated(uuid.Nil), policyRow(false, management))
			script = append(script, tc.steps...)
			expect(m, script, -1)
			if tc.err == nil {
				m.ExpectCommit()
			} else {
				m.ExpectRollback()
			}
			yes, e := s.Check(t.Context(), p, rbac.All, []string{"shipments:read"})
			if tc.err == nil {
				must(t, e)
			} else {
				want(t, e, tc.err)
			}
			if yes != tc.want {
				t.Fatal(yes)
			}
		})
	}
	// Every call reads again. The same principal cannot retain revoked permissions.
	s, m, p := testStore(t)
	for _, grants := range [][]string{{"shipments:read"}, {}} {
		m.ExpectBegin()
		script := append(authenticated(uuid.Nil), policyRow(false, management), assignments(roleID), roleRows(rrow(roleID, "reader", nil)), permissions(grants...))
		expect(m, script, -1)
		m.ExpectCommit()
		yes, e := s.Check(t.Context(), p, rbac.All, []string{"shipments:read"})
		must(t, e)
		if yes != (len(grants) > 0) {
			t.Fatal("stale permissions")
		}
	}
}
func TestSecurityDenials(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps []step
		err   error
	}{
		{"disabled actor", []step{accounts(uuid.MustParse(account), uuid.Nil, "disabled")}, rbac.ErrUnauthenticated},
		{"deleted actor", []step{rows(`SELECT id,status`, []string{"id", "status"})}, rbac.ErrUnauthenticated},
		{"revoked receipt", []step{accounts(uuid.MustParse(account), uuid.Nil, "enabled"), rows(`SELECT EXISTS`, []string{"exists"}, []driver.Value{false})}, rbac.ErrUnauthenticated},
		{"wrong policy", append(authenticated(uuid.Nil), policyRow(true, "other:manage")), rbac.ErrConfiguration},
		{"uninitialized", append(authenticated(uuid.Nil), policyRow(true, "")), rbac.ErrDenied},
		{"ordinary user", append(authenticated(uuid.Nil), policyRow(true, management), assignments()), rbac.ErrDenied},
		{"not a manager", append(authenticated(uuid.Nil), policyRow(true, management), assignments(roleID), roleRows(rrow(roleID, "admin", nil)), permissions("users:read")), rbac.ErrDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m, p := testStore(t)
			m.ExpectBegin()
			expect(m, tc.steps, -1)
			m.ExpectRollback()
			_, e := s.CreateRole(t.Context(), p, rbac.RoleInput{Key: "escalation", Name: "Escalation"})
			want(t, e, tc.err)
		})
	}
	s, m, p := testStore(t)
	m.ExpectBegin()
	expect(m, append(authenticated(uuid.Nil), policyRow(false, "")), -1)
	m.ExpectCommit()
	yes, e := s.Check(t.Context(), p, rbac.All, []string{management})
	must(t, e)
	if yes {
		t.Fatal("unbootstrapped allowed")
	}
	m.ExpectBegin()
	expect(m, append(adminPrefix(uuid.Nil), roleRows(rrow(roleID, "child", nil)), roleRows(rrow(parentID, "parent", roleID.String()))), -1)
	m.ExpectRollback()
	want(t, s.SetParent(t.Context(), p, roleID, parentID), rbac.ErrCycle)
	// Missing target account cannot create orphan assignments.
	m.ExpectBegin()
	expect(m, []step{accounts(uuid.MustParse(account), uuid.Nil, "enabled")}, -1)
	m.ExpectRollback()
	want(t, s.AssignRole(t.Context(), p, userID, roleID), rbac.ErrNotFound)
}
func TestValidationOwnershipAndSafeErrors(t *testing.T) {
	s, m, p := testStore(t)
	db := s.client
	for _, o := range []Options{{}, {DB: new(sql.DB), Dialect: "sqlite3", ManagementPermission: management}, {DB: new(sql.DB), Dialect: "postgres"}} {
		_, e := New(o)
		want(t, e, rbac.ErrConfiguration)
	}
	calls := []func() error{
		func() error { _, e := s.CreateRole(t.Context(), p, rbac.RoleInput{}); return e }, func() error { return s.UpdateRole(t.Context(), p, uuid.Nil, "x", "") }, func() error { return s.UpdateRole(t.Context(), p, roleID, "", "") }, func() error { return s.DeleteRole(t.Context(), p, uuid.Nil) }, func() error { _, e := s.CreatePermission(t.Context(), p, "bad", ""); return e }, func() error { _, e := s.CreatePermission(t.Context(), p, "a:b", "x\n"); return e }, func() error { return s.AssignRole(t.Context(), p, uuid.Nil, roleID) }, func() error { return s.RevokeRole(t.Context(), p, userID, uuid.Nil) }, func() error { return s.GrantPermission(t.Context(), p, uuid.Nil, permissionID) }, func() error { return s.RevokePermission(t.Context(), p, roleID, uuid.Nil) }, func() error { return s.SetParent(t.Context(), p, uuid.Nil, roleID) }, func() error { _, e := s.Inspect(t.Context(), p, uuid.Nil); return e }, func() error { _, e := s.Bootstrap(t.Context(), uuid.Nil, rbac.RoleInput{}); return e },
	}
	for _, f := range calls {
		want(t, f(), rbac.ErrInvalid)
	}
	want(t, s.SetParent(t.Context(), p, roleID, roleID), rbac.ErrCycle)
	_, e := s.Check(t.Context(), auth.Principal{}, rbac.All, []string{"a:b"})
	want(t, e, rbac.ErrUnauthenticated)
	_, e = s.Check(t.Context(), p, rbac.All, []string{"bad"})
	want(t, e, rbac.ErrInvalid)
	yes, e := s.Check(t.Context(), p, rbac.Any, nil)
	must(t, e)
	if yes {
		t.Fatal("empty allowed")
	}
	_, e = s.CreateRole(t.Context(), auth.Principal{}, rbac.RoleInput{Key: "a", Name: "A"})
	want(t, e, rbac.ErrUnauthenticated)
	for _, bad := range []*Store{nil, {}} {
		want(t, bad.transaction(t.Context(), func(*models.Tx) error { t.Fatal("called"); return nil }), rbac.ErrConfiguration)
	}
	m.ExpectBegin().WillReturnError(errors.New("connection-secret"))
	want(t, s.transaction(t.Context(), func(*models.Tx) error { t.Fatal("called"); return nil }), rbac.ErrUnavailable)
	m.ExpectBegin()
	m.ExpectRollback()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic swallowed")
			}
		}()
		_ = s.transaction(t.Context(), func(*models.Tx) error { panic("test") })
	}()
	bad, _, _ := fixture.PrincipalID(t, "not-a-uuid")
	m.ExpectBegin()
	m.ExpectRollback()
	_, e = s.Check(t.Context(), bad, rbac.All, []string{"a:b"})
	want(t, e, rbac.ErrUnauthenticated)
	for _, original := range []error{rbac.ErrDenied, rbac.ErrLimit, rbac.ErrInvalid, rbac.ErrNotFound, rbac.ErrCycle, rbac.ErrConfiguration, rbac.ErrUnauthenticated, rbac.ErrInitialized, rbac.ErrIntegrity, rbac.ErrConflict} {
		if failure(original) != original {
			t.Fatal(original)
		}
	}
	for _, original := range []error{query.ErrNotFound, &native.NotFoundError{}, &native.ConstraintError{}, &pgconn.PgError{Code: "23505", Message: "secret"}, &pgconn.PgError{Code: "40001", Detail: "secret"}, context.Canceled, context.DeadlineExceeded, sql.ErrNoRows, errors.New("secret")} {
		e := failure(original)
		if e == nil || strings.Contains(e.Error(), "secret") {
			t.Fatal(e)
		}
		if original == context.Canceled && !errors.Is(e, context.Canceled) {
			t.Fatal(e)
		}
	}
	must(t, failure(nil))
	must(t, db.Close())
	m.ExpectBegin()
	m.ExpectRollback()
	want(t, s.transaction(t.Context(), func(*models.Tx) error { return rbac.ErrDenied }), rbac.ErrDenied)
	if _, e = Migrations(nil); e == nil {
		t.Fatal("nil pool migrations")
	}
	// Defensive metadata snapshot, including the parent UUID pointer.
	parent := parentID
	original := models.Role{ID: roleID, ParentID: &parent}
	value := roleValue(original)
	*value.ParentID = uuid.New()
	if *original.ParentID != parentID {
		t.Fatal("metadata alias")
	}
}

func TestBoundedPolicies(t *testing.T) {
	excessiveAssignments := make([]uuid.UUID, MaxUserRoles+1)
	for i := range excessiveAssignments {
		excessiveAssignments[i] = roleID
	}
	excessiveRoles := make([][]driver.Value, MaxRoles+1)
	for i := range excessiveRoles {
		excessiveRoles[i] = rrow(uuid.New(), "role", nil)
	}
	excessiveKeys := make([]string, MaxPermissions+1)
	for i := range excessiveKeys {
		excessiveKeys[i] = "shipments:read"
	}
	for _, steps := range [][]step{
		{assignments(excessiveAssignments...)},
		{assignments(roleID), roleRows(excessiveRoles...)},
		{assignments(roleID), roleRows(rrow(roleID, "reader", nil)), permissions(excessiveKeys...)},
	} {
		s, m, p := testStore(t)
		m.ExpectBegin()
		script := append(authenticated(uuid.Nil), policyRow(false, management))
		script = append(script, steps...)
		expect(m, script, -1)
		m.ExpectRollback()
		yes, e := s.Check(t.Context(), p, rbac.All, []string{"shipments:read"})
		want(t, e, rbac.ErrLimit)
		if yes {
			t.Fatal("overflow allowed")
		}
	}
	for _, tc := range []struct {
		steps  []step
		target uuid.UUID
		call   func(*Store, auth.Principal) error
	}{
		{steps: []step{count("gomnium_rbac_roles", MaxRoles)}, call: func(s *Store, p auth.Principal) error {
			_, e := s.CreateRole(t.Context(), p, rbac.RoleInput{Key: "role", Name: "Role"})
			return e
		}},
		{steps: []step{count("gomnium_rbac_permissions", MaxPermissions)}, call: func(s *Store, p auth.Principal) error {
			_, e := s.CreatePermission(t.Context(), p, "shipments:read", "")
			return e
		}},
		{target: userID, steps: []step{roleRows(rrow(roleID, "reader", nil)), count("gomnium_rbac_user_roles", MaxUserRoles)}, call: func(s *Store, p auth.Principal) error { return s.AssignRole(t.Context(), p, userID, roleID) }},
	} {
		s, m, p := testStore(t)
		m.ExpectBegin()
		expect(m, append(adminPrefix(tc.target), tc.steps...), -1)
		m.ExpectRollback()
		want(t, tc.call(s, p), rbac.ErrLimit)
	}
}
func TestAccountReadErrorsAndNotFound(t *testing.T) {
	for _, mode := range []string{"scan", "row", "unknown role", "duplicate association"} {
		t.Run(mode, func(t *testing.T) {
			s, m, p := testStore(t)
			m.ExpectBegin()
			expected := rbac.ErrUnavailable
			switch mode {
			case "scan":
				m.ExpectQuery(`SELECT id,status`).WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow("bad-uuid", "enabled"))
			case "row":
				m.ExpectQuery(`SELECT id,status`).WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(account, "enabled").RowError(0, errors.New("lost connection")))
			case "unknown role":
				expect(m, adminPrefix(uuid.Nil), -1)
				expect(m, []step{roleRows()}, -1)
				expected = rbac.ErrNotFound
			case "duplicate association":
				expect(m, adminPrefix(uuid.Nil), -1)
				expect(m, []step{roleRows(rrow(roleID, "reader", nil)), permissions("shipments:read")}, -1)
				m.ExpectExec(`INSERT INTO`).WillReturnError(&pgconn.PgError{Code: "23505"})
				expected = rbac.ErrConflict
			}
			m.ExpectRollback()
			want(t, s.GrantPermission(t.Context(), p, roleID, permissionID), expected)
		})
	}
}

func TestRollbackFailureAndMissingPolicyFailClosed(t *testing.T) {
	s, m, p := testStore(t)
	m.ExpectBegin()
	m.ExpectRollback().WillReturnError(errors.New("rollback-secret"))
	e := s.transaction(t.Context(), func(*models.Tx) error { return rbac.ErrDenied })
	want(t, e, rbac.ErrDenied)
	want(t, e, rbac.ErrUnavailable)
	if strings.Contains(e.Error(), "secret") {
		t.Fatal(e)
	}
	m.ExpectBegin()
	expect(m, authenticated(uuid.Nil), -1)
	m.ExpectQuery(`SELECT.*gomnium_rbac_policy.*FOR SHARE`).WillReturnRows(sqlmock.NewRows([]string{"id", "management_key"}))
	m.ExpectRollback()
	yes, e := s.Check(t.Context(), p, rbac.All, []string{management})
	want(t, e, rbac.ErrIntegrity)
	if yes {
		t.Fatal("missing lock row allowed")
	}
}

type groupClaims struct{}

func (groupClaims) Name() string { return "local" }
func (groupClaims) Verify(context.Context, auth.Credentials) (auth.Claims, error) {
	return auth.Claims{Key: auth.Key{Provider: "local", Issuer: "local", Subject: account}, Profile: auth.Profile{Groups: []string{"admin", management}, Email: "operator@example.test", EmailVerified: true}}, nil
}
func TestVerifiedExternalMetadataDoesNotGrantPolicy(t *testing.T) {
	s, m, _ := testStore(t)
	_, service, _ := fixture.PrincipalID(t, account)
	p, e := service.Authenticate(t.Context(), groupClaims{}, auth.Credentials{})
	must(t, e)
	if len(p.Identity().Profile.Groups) != 2 {
		t.Fatal("missing verified profile fixture")
	}
	m.ExpectBegin()
	expect(m, append(authenticated(uuid.Nil), policyRow(false, management), assignments()), -1)
	m.ExpectCommit()
	yes, e := s.Check(t.Context(), p, rbac.All, []string{management})
	must(t, e)
	if yes {
		t.Fatal("profile granted authority")
	}
	m.ExpectBegin()
	expect(m, append(authenticated(uuid.Nil), policyRow(true, management), assignments()), -1)
	m.ExpectRollback()
	_, e = s.CreateRole(t.Context(), p, rbac.RoleInput{Key: "escalation", Name: "Escalation"})
	want(t, e, rbac.ErrDenied)
}

func TestPersistedFieldKeysRemainIndependentGrants(t *testing.T) {
	s, m, p := testStore(t)
	m.ExpectBegin()
	expect(m, append(adminPrefix(uuid.Nil), count("gomnium_rbac_permissions", 1), execute(`INSERT INTO "public"."gomnium_rbac_permissions"`)), -1)
	m.ExpectCommit()
	field, e := s.CreatePermission(t.Context(), p, "employees.salary:read", "Sensitive salary read")
	must(t, e)
	if field.Key != "employees.salary:read" {
		t.Fatal(field)
	}
	authorizer, e := rbac.New(s)
	must(t, e)
	for _, grants := range [][]string{{"employees:read"}, {"employees.salary:read"}, {"employees:read", "employees.salary:read"}, {"employees:read", "employees.salary:update"}} {
		m.ExpectBegin()
		expect(m, append(authenticated(uuid.Nil), policyRow(false, management), assignments(roleID), roleRows(rrow(roleID, "employees", nil)), permissions(grants...)), -1)
		m.ExpectCommit()
		yes, e := authorizer.CheckAll(t.Context(), p, "employees:read", "employees.salary:read")
		must(t, e)
		if yes != (len(grants) == 2 && grants[1] == "employees.salary:read") {
			t.Fatal("implicit field authority", grants, yes)
		}
	}
}

func TestDeleteUnusedRoleProtectsAssignments(t *testing.T) {
	for _, tc := range []struct {
		name     string
		children step
		users    int
	}{
		{"assigned account", roleRows(), 1},
		{"child role", roleRows(rrow(parentID, "child", roleID.String())), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m, p := testStore(t)
			m.ExpectBegin()
			script := append(adminPrefix(uuid.Nil), roleRows(rrow(roleID, "shipping", nil)), tc.children, count("gomnium_rbac_user_roles", tc.users))
			expect(m, script, -1)
			m.ExpectRollback()
			want(t, s.DeleteUnusedRole(t.Context(), p, roleID), rbac.ErrConflict)
			must(t, m.ExpectationsWereMet())
		})
	}
}
