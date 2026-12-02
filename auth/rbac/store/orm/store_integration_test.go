//go:build integration

package orm_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/middleware/authentication"
	middleware "github.com/gomnium/gomnium/auth/middleware/rbac"
	"github.com/gomnium/gomnium/auth/rbac"
	store "github.com/gomnium/gomnium/auth/rbac/store/orm"
	"github.com/gomnium/gomnium/auth/rbac/store/orm/models"
	"github.com/gomnium/gomnium/auth/session"
	authstore "github.com/gomnium/gomnium/auth/store/orm"
	authmodels "github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
	query "github.com/gomnium/gomnium/orm"
	"github.com/gomnium/gomnium/router"
	"github.com/gomnium/gomnium/router/stdlib"
	"github.com/google/uuid"
)

const management = "policy:manage"

func ok(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func is(t *testing.T, e, want error) {
	t.Helper()
	if !errors.Is(e, want) {
		t.Fatalf("got %v want %v", e, want)
	}
}
func open(t *testing.T, url string) *sql.DB {
	t.Helper()
	db, e := postgres.New(postgres.Options{URL: url, MaxOpenConns: 16})
	ok(t, e)
	t.Cleanup(func() { _ = db.Close() })
	return db
}
func migrate(t *testing.T, db *sql.DB) {
	t.Helper()
	a, e := authstore.Migrations(db)
	ok(t, e)
	_, e = a.Up(t.Context())
	ok(t, e)
	r, e := store.Migrations(db)
	ok(t, e)
	_, e = r.Up(t.Context())
	ok(t, e)
	ok(t, r.Validate())
}
func newStore(t *testing.T, db *sql.DB) *store.Store {
	t.Helper()
	s, e := store.New(store.Options{DB: db, Dialect: "postgres", ManagementPermission: management})
	ok(t, e)
	return s
}

type verified struct{ subject string }

func (verified) Name() string { return "verified" }
func (v verified) Verify(context.Context, auth.Credentials) (auth.Claims, error) {
	return auth.Claims{Key: auth.Key{Provider: "verified", Issuer: "https://trusted.example", Subject: v.subject}, Profile: auth.Profile{Email: "same@example.test", EmailVerified: true, Groups: []string{"admin", "policy:manage"}}}, nil
}
func principal(t *testing.T, a *auth.Service, subject string) auth.Principal {
	t.Helper()
	p, e := a.Authenticate(t.Context(), verified{subject}, auth.Credentials{})
	ok(t, e)
	return p
}
func check(t *testing.T, a *rbac.Authorizer, p auth.Principal, key string, want bool) {
	t.Helper()
	yes, e := a.Check(t.Context(), p, key)
	ok(t, e)
	if yes != want {
		t.Fatalf("%s: got %v want %v", key, yes, want)
	}
	decisions, e := a.CheckMany(t.Context(), p, []rbac.Check{{Match: rbac.All, Keys: []string{key}}, {Match: rbac.Any, Keys: []string{"ungranted:missing", key}}, {Match: rbac.All, Keys: []string{key, "ungranted:missing"}}, {Match: rbac.All}})
	ok(t, e)
	if len(decisions) != 4 || decisions[0] != want || decisions[1] != want || decisions[2] || decisions[3] {
		t.Fatal("bulk/single mismatch", key, decisions)
	}
}
func newRole(t *testing.T, s *store.Store, p auth.Principal, key string) rbac.Role {
	t.Helper()
	r, e := s.CreateRole(t.Context(), p, rbac.RoleInput{Key: key, Name: key})
	ok(t, e)
	return r
}
func newPermission(t *testing.T, s *store.Store, p auth.Principal, key string) rbac.Permission {
	t.Helper()
	v, e := s.CreatePermission(t.Context(), p, key, "")
	ok(t, e)
	return v
}

func TestRBACPostgres(t *testing.T) {
	ctx := t.Context()
	url := fixture.Start(t)
	db := open(t, url)
	migrate(t, db)
	reference := open(t, fixture.SeparateDatabase(t, url))
	migrate(t, reference)
	history, e := store.Migrations(db)
	ok(t, e)
	ok(t, history.Check(ctx, reference))
	versions, e := history.Up(ctx)
	ok(t, e)
	if len(versions) != 0 {
		t.Fatal("migration replay")
	}
	accounts, e := authstore.New(authstore.Options{DB: db, Dialect: "postgres"})
	ok(t, e)
	authService, e := auth.NewService(auth.Options{Store: accounts, Provision: auth.AutomaticProvisioning})
	ok(t, e)
	operator := principal(t, authService, "operator")
	user := principal(t, authService, "user")
	other := principal(t, authService, "other")
	s := newStore(t, db)
	secondDB := open(t, url)
	second := newStore(t, secondDB)
	a, e := rbac.New(s)
	ok(t, e)
	otherAuthorizer, e := rbac.New(second)
	ok(t, e)
	check(t, a, operator, management, false)
	initial, e := s.Bootstrap(ctx, uuid.MustParse(operator.User().ID), rbac.RoleInput{Key: "operators", Name: "Policy operators"})
	ok(t, e)
	check(t, a, operator, management, true)
	check(t, a, operator, "shipments:read", false)
	_, e = second.Bootstrap(ctx, uuid.MustParse(other.User().ID), rbac.RoleInput{Key: "replay", Name: "Replay"})
	is(t, e, rbac.ErrInitialized)
	check(t, a, user, management, false) // Verified provider groups and equal email grant nothing.
	_, e = s.CreateRole(ctx, user, rbac.RoleInput{Key: "self-escalation", Name: "Self escalation"})
	is(t, e, rbac.ErrDenied)
	_, e = s.Inspect(ctx, user, uuid.MustParse(operator.User().ID))
	is(t, e, rbac.ErrDenied)
	_, e = s.CreateRole(ctx, operator, rbac.RoleInput{Key: "Admin", Name: "Bad key"})
	is(t, e, rbac.ErrInvalid)

	read := newPermission(t, s, operator, "shipments:read")
	write := newPermission(t, s, operator, "shipments:update")
	extra := newPermission(t, s, operator, "users:read")
	_, e = s.CreatePermission(ctx, operator, read.Key, "")
	is(t, e, rbac.ErrConflict)
	base := newRole(t, s, operator, "base")
	middle := newRole(t, s, operator, "middle")
	leaf := newRole(t, s, operator, "leaf")
	sibling := newRole(t, s, operator, "sibling")
	additional := newRole(t, s, operator, "additional")
	_, e = s.CreateRole(ctx, operator, rbac.RoleInput{Key: base.Key, Name: "duplicate"})
	is(t, e, rbac.ErrConflict)
	ok(t, s.GrantPermission(ctx, operator, base.ID, read.ID))
	ok(t, s.GrantPermission(ctx, operator, middle.ID, write.ID))
	ok(t, s.GrantPermission(ctx, operator, additional.ID, extra.ID))
	is(t, s.GrantPermission(ctx, operator, base.ID, read.ID), rbac.ErrConflict)
	is(t, s.GrantPermission(ctx, operator, base.ID, uuid.New()), rbac.ErrNotFound)
	ok(t, s.SetParent(ctx, operator, middle.ID, base.ID))
	ok(t, s.SetParent(ctx, operator, leaf.ID, middle.ID))
	ok(t, s.SetParent(ctx, operator, sibling.ID, base.ID))
	is(t, s.SetParent(ctx, operator, base.ID, base.ID), rbac.ErrCycle)
	is(t, s.SetParent(ctx, operator, base.ID, leaf.ID), rbac.ErrCycle)
	userID := uuid.MustParse(user.User().ID)
	check(t, a, user, read.Key, false)
	ok(t, s.AssignRole(ctx, operator, userID, leaf.ID))
	ok(t, s.AssignRole(ctx, operator, userID, additional.ID))
	ok(t, s.AssignRole(ctx, operator, uuid.MustParse(other.User().ID), leaf.ID)) // Same role, multiple users.
	is(t, s.AssignRole(ctx, operator, userID, leaf.ID), rbac.ErrConflict)
	is(t, s.AssignRole(ctx, operator, userID, uuid.New()), rbac.ErrNotFound)
	is(t, s.AssignRole(ctx, operator, uuid.New(), base.ID), rbac.ErrNotFound)
	for _, key := range []string{read.Key, write.Key, extra.Key} {
		check(t, otherAuthorizer, user, key, true)
	}
	check(t, a, user, "unknown:read", false)
	check(t, a, user, management, false)
	yes, e := a.CheckAll(ctx, user, read.Key, write.Key, extra.Key)
	ok(t, e)
	if !yes {
		t.Fatal("ALL union")
	}
	yes, e = a.CheckAny(ctx, user, "unknown:read", read.Key)
	ok(t, e)
	if !yes {
		t.Fatal("ANY union")
	}
	yes, e = a.CheckAll(ctx, user, "unknown:read", read.Key)
	ok(t, e)
	if yes {
		t.Fatal("unknown ALL")
	}
	for _, mode := range []rbac.Match{rbac.All, rbac.Any} {
		yes, e = s.Check(ctx, user, mode, nil)
		ok(t, e)
		if yes {
			t.Fatal("empty allow")
		}
	}
	t.Run("bulk concurrent revocation snapshot", func(t *testing.T) {
		batch := make([]rbac.Check, 128)
		for i := range batch {
			batch[i] = rbac.Check{Match: rbac.All, Keys: []string{read.Key}}
		}
		done := make(chan error, 1)
		go func() {
			for i := 0; i < 12; i++ {
				if e := second.RevokePermission(ctx, operator, base.ID, read.ID); e != nil {
					done <- e
					return
				}
				if e := second.GrantPermission(ctx, operator, base.ID, read.ID); e != nil {
					done <- e
					return
				}
			}
			done <- nil
		}()
		for i := 0; i < 24; i++ {
			decisions, e := a.CheckMany(ctx, user, batch)
			ok(t, e)
			for _, v := range decisions {
				if v != decisions[0] {
					t.Fatal("mixed policy snapshot", decisions)
				}
			}
		}
		ok(t, <-done)
		check(t, a, user, read.Key, true)
	})
	inspection, e := s.Inspect(ctx, operator, userID)
	ok(t, e)
	if len(inspection.AssignedRoles) != 2 || len(inspection.EffectiveRoles) != 4 || len(inspection.Permissions) != 3 {
		t.Fatal(inspection)
	}
	ok(t, s.UpdateRole(ctx, operator, leaf.ID, "Leaf role", "new label"))
	// A changed ancestor changes all descendants without rewriting assignments.
	ok(t, second.SetParent(ctx, operator, middle.ID, uuid.Nil))
	check(t, a, user, read.Key, false)
	check(t, a, user, write.Key, true)
	ok(t, s.SetParent(ctx, operator, middle.ID, base.ID))
	check(t, otherAuthorizer, user, read.Key, true)
	ok(t, second.RevokePermission(ctx, operator, base.ID, read.ID))
	check(t, a, user, read.Key, false)
	ok(t, s.GrantPermission(ctx, operator, base.ID, read.ID))
	ok(t, second.RevokeRole(ctx, operator, userID, leaf.ID))
	check(t, a, user, read.Key, false)
	check(t, a, user, write.Key, false)
	check(t, a, user, extra.Key, true)
	ok(t, s.AssignRole(ctx, operator, userID, leaf.ID))
	// Closing/reopening the application pool and client loses no policy.
	restartedDB := open(t, url)
	restarted := newStore(t, restartedDB)
	restartedAuth, e := rbac.New(restarted)
	ok(t, e)
	check(t, restartedAuth, user, read.Key, true)
	ok(t, restartedDB.Close())
	is(t, func() error { _, e := restartedAuth.Check(ctx, user, read.Key); return e }(), rbac.ErrUnavailable)

	t.Run("resource and field keys", func(t *testing.T) {
		resourceRead := newPermission(t, s, operator, "employees:read")
		fieldRead := newPermission(t, s, operator, "employees.salary:read")
		resourceUpdate := newPermission(t, s, operator, "employees:update")
		fieldUpdate := newPermission(t, s, operator, "employees.salary:update")
		fieldCreate := newPermission(t, s, operator, "employees.salary:create")
		role := newRole(t, s, operator, "employee-fields")
		ok(t, s.AssignRole(ctx, operator, userID, role.ID))
		ok(t, s.GrantPermission(ctx, operator, role.ID, resourceRead.ID))
		yes, e := a.CheckAll(ctx, user, resourceRead.Key, fieldRead.Key)
		ok(t, e)
		if yes {
			t.Fatal("resource grant expanded to field")
		}
		ok(t, s.GrantPermission(ctx, operator, role.ID, fieldRead.ID))
		yes, e = otherAuthorizer.CheckAll(ctx, user, resourceRead.Key, fieldRead.Key)
		ok(t, e)
		if !yes {
			t.Fatal("explicit field read denied")
		}
		check(t, a, user, fieldUpdate.Key, false)
		check(t, a, user, fieldCreate.Key, false)
		check(t, a, user, "employees.bonus:read", false)
		ok(t, second.RevokePermission(ctx, operator, role.ID, fieldRead.ID))
		check(t, a, user, resourceRead.Key, true)
		check(t, a, user, fieldRead.Key, false)
		ok(t, s.GrantPermission(ctx, operator, role.ID, resourceUpdate.ID))
		ok(t, s.GrantPermission(ctx, operator, role.ID, fieldUpdate.ID))
		yes, e = a.CheckAll(ctx, user, resourceUpdate.Key, fieldUpdate.Key)
		ok(t, e)
		if !yes {
			t.Fatal("independent explicit write denied")
		}
		check(t, a, user, fieldRead.Key, false)
		check(t, a, user, fieldCreate.Key, false)
	})
	t.Run("schema constraints", func(t *testing.T) {
		c, e := models.NewClient(db, "postgres")
		ok(t, e)
		orphan := models.UserRole{UserID: uuid.New(), RoleID: base.ID}
		if e = orphan.Create(ctx, c); e == nil {
			t.Fatal("missing Auth FK")
		}
		dangling := models.RolePermission{RoleID: base.ID, PermissionID: uuid.New()}
		if e = dangling.Create(ctx, c); e == nil {
			t.Fatal("missing permission FK")
		}
		invalid := models.Role{Key: "Uppercase", Name: "invalid"}
		if e = invalid.Create(ctx, c); e == nil {
			t.Fatal("missing role-key CHECK")
		}
		self := models.Role{ID: uuid.New(), Key: "self-parent", Name: "self"}
		self.ParentID = &self.ID
		if e = self.Create(ctx, c); e == nil {
			t.Fatal("missing self-parent CHECK")
		}
		ac, e := authmodels.NewClient(db, "postgres")
		ok(t, e)
		// The cross-graph FK rejects deletion of an account with assignments, even
		// when it has no Auth identities/receipts of its own.
		bare := authmodels.User{}
		ok(t, bare.Create(ctx, ac))
		ok(t, s.AssignRole(ctx, operator, bare.ID, base.ID))
		if e = bare.Delete(ctx, ac); e == nil {
			t.Fatal("assigned account deletion allowed")
		}
		ok(t, s.RevokeRole(ctx, operator, bare.ID, base.ID))
		ok(t, bare.Delete(ctx, ac))
		// A failed facade transaction rolls back all prior writes, not just the last.
		sentinel := errors.New("rollback")
		temporary := models.Role{Key: "rolled-back", Name: "Rolled back"}
		e = c.WithTx(ctx, nil, func(tx *models.Client) error {
			if e := temporary.Create(ctx, tx); e != nil {
				return e
			}
			return sentinel
		})
		is(t, e, sentinel)
		_, e = c.QueryRole().Where(query.Eq("Key", temporary.Key)).First(ctx)
		is(t, e, query.ErrNotFound)
		ok(t, c.Close())
		ok(t, db.PingContext(ctx))
	})
	t.Run("concurrent inheritance", func(t *testing.T) {
		for i := 0; i < 12; i++ {
			left := newRole(t, s, operator, "left-"+uuid.NewString())
			right := newRole(t, s, operator, "right-"+uuid.NewString())
			start := make(chan struct{})
			out := make(chan error, 2)
			var wg sync.WaitGroup
			wg.Go(func() { <-start; out <- s.SetParent(ctx, operator, left.ID, right.ID) })
			wg.Go(func() { <-start; out <- second.SetParent(ctx, operator, right.ID, left.ID) })
			close(start)
			wg.Wait()
			close(out)
			success, cycles := 0, 0
			for e := range out {
				if e == nil {
					success++
				} else if errors.Is(e, rbac.ErrCycle) {
					cycles++
				} else {
					t.Fatal(e)
				}
			}
			if success != 1 || cycles != 1 {
				t.Fatal(success, cycles)
			}
		}
	})
	t.Run("concurrent grants and revocations", func(t *testing.T) {
		role := newRole(t, s, operator, "concurrent")
		permission := newPermission(t, s, operator, "concurrent:read")
		start := make(chan struct{})
		results := make(chan error, 8)
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				<-start
				chosen := s
				if i%2 == 1 {
					chosen = second
				}
				results <- chosen.GrantPermission(ctx, operator, role.ID, permission.ID)
			})
		}
		close(start)
		wg.Wait()
		close(results)
		granted := 0
		for e := range results {
			if e == nil {
				granted++
			} else {
				is(t, e, rbac.ErrConflict)
			}
		}
		if granted != 1 {
			t.Fatal("duplicate grants", granted)
		}
		assignmentStart := make(chan struct{})
		assigned := make(chan error, 8)
		for i := range 8 {
			wg.Go(func() {
				<-assignmentStart
				chosen := s
				if i%2 == 1 {
					chosen = second
				}
				assigned <- chosen.AssignRole(ctx, operator, userID, role.ID)
			})
		}
		close(assignmentStart)
		wg.Wait()
		close(assigned)
		success := 0
		for e := range assigned {
			if e == nil {
				success++
			} else {
				is(t, e, rbac.ErrConflict)
			}
		}
		if success != 1 {
			t.Fatal("duplicate assignments", success)
		}
		check(t, a, user, permission.Key, true)
		// Competing grants/revokes serialize; after an acknowledged final revocation
		// every independent instance must deny the same still-authenticated principal.
		for range 16 {
			wg.Go(func() {
				e := s.RevokePermission(ctx, operator, role.ID, permission.ID)
				if e != nil && !errors.Is(e, rbac.ErrNotFound) {
					t.Error(e)
				}
			})
			wg.Go(func() {
				e := second.GrantPermission(ctx, operator, role.ID, permission.ID)
				if e != nil && !errors.Is(e, rbac.ErrConflict) {
					t.Error(e)
				}
			})
		}
		wg.Wait()
		e = s.RevokePermission(ctx, operator, role.ID, permission.ID)
		if e != nil && !errors.Is(e, rbac.ErrNotFound) {
			t.Fatal(e)
		}
		check(t, a, user, permission.Key, false)
		check(t, otherAuthorizer, user, permission.Key, false)
		for range 16 {
			wg.Go(func() {
				e := s.RevokeRole(ctx, operator, userID, role.ID)
				if e != nil && !errors.Is(e, rbac.ErrNotFound) {
					t.Error(e)
				}
			})
			wg.Go(func() {
				e := second.AssignRole(ctx, operator, userID, role.ID)
				if e != nil && !errors.Is(e, rbac.ErrConflict) {
					t.Error(e)
				}
			})
		}
		wg.Wait()
		e = s.RevokeRole(ctx, operator, userID, role.ID)
		if e != nil && !errors.Is(e, rbac.ErrNotFound) {
			t.Fatal(e)
		}
		ok(t, s.GrantPermission(ctx, operator, role.ID, permission.ID))
		check(t, a, user, permission.Key, false)
		check(t, otherAuthorizer, user, permission.Key, false)
	})
	t.Run("administrative revocation", func(t *testing.T) {
		delegated := newRole(t, s, operator, "delegated")
		policy, e := s.Inspect(ctx, operator, uuid.MustParse(operator.User().ID))
		ok(t, e)
		var manageID uuid.UUID
		for _, permission := range policy.Permissions {
			if permission.Key == management {
				manageID = permission.ID
			}
		}
		ok(t, s.GrantPermission(ctx, operator, delegated.ID, manageID))
		otherID := uuid.MustParse(other.User().ID)
		ok(t, s.AssignRole(ctx, operator, otherID, delegated.ID))
		start := make(chan struct{})
		mutation := make(chan error, 1)
		revoked := make(chan error, 1)
		go func() {
			<-start
			_, e := second.CreateRole(ctx, other, rbac.RoleInput{Key: "before-revocation", Name: "Concurrent"})
			mutation <- e
		}()
		go func() { <-start; revoked <- s.RevokeRole(ctx, operator, otherID, delegated.ID) }()
		close(start)
		ok(t, <-revoked)
		e = <-mutation
		if e != nil && !errors.Is(e, rbac.ErrDenied) {
			t.Fatal(e)
		}
		_, e = second.CreateRole(ctx, other, rbac.RoleInput{Key: "after-revocation", Name: "Denied"})
		is(t, e, rbac.ErrDenied)
	})
	t.Run("browser revocation", func(t *testing.T) { browserRevocation(t, authService, s, second, operator, user, leaf, read) })
	// Role deletion detaches children, revokes direct assignments and grants in
	// the same transaction. Parent permissions cannot persist through a deleted role.
	ok(t, s.DeleteRole(ctx, operator, base.ID))
	check(t, a, user, read.Key, false)
	check(t, a, user, write.Key, true)
	ok(t, s.DeleteRole(ctx, operator, leaf.ID))
	check(t, a, user, write.Key, false)
	check(t, a, other, write.Key, false)
	is(t, s.DeleteRole(ctx, operator, leaf.ID), rbac.ErrNotFound)
	// A deliberately deleted account's old Auth principal is rejected. Test-only
	// cleanup honors FK order; no production account-deletion API is introduced.
	ac, e := authmodels.NewClient(db, "postgres")
	ok(t, e)
	otherID := uuid.MustParse(other.User().ID)
	_, e = db.ExecContext(ctx, `DELETE FROM public.gomnium_auth_authentications WHERE user_id=$1`, otherID)
	ok(t, e)
	identities, e := ac.QueryIdentity().Where(query.Eq("UserID", otherID)).All(ctx)
	ok(t, e)
	for _, identity := range identities {
		ok(t, identity.Delete(ctx, ac))
	}
	deleted, e := ac.QueryUser().Where(query.Eq("ID", otherID)).First(ctx)
	ok(t, e)
	ok(t, deleted.Delete(ctx, ac))
	_, e = a.Check(ctx, other, read.Key)
	is(t, e, rbac.ErrUnauthenticated)
	_, e = a.CheckMany(ctx, other, []rbac.Check{{Match: rbac.All, Keys: []string{read.Key}}})
	is(t, e, rbac.ErrUnauthenticated)
	// Session continuity, not just enabled status, gates checks and mutations.
	ok(t, accounts.SetDisabled(ctx, user.User().ID, true))
	_, e = a.Check(ctx, user, extra.Key)
	is(t, e, rbac.ErrUnauthenticated)
	_, e = a.CheckMany(ctx, user, []rbac.Check{{Match: rbac.All, Keys: []string{extra.Key}}})
	is(t, e, rbac.ErrUnauthenticated)
	ok(t, accounts.SetDisabled(ctx, user.User().ID, false))
	_, e = a.Check(ctx, user, extra.Key)
	is(t, e, rbac.ErrUnauthenticated)
	_, e = a.CheckMany(ctx, user, []rbac.Check{{Match: rbac.All, Keys: []string{extra.Key}}})
	is(t, e, rbac.ErrUnauthenticated)
	user = principal(t, authService, "user")
	check(t, a, user, extra.Key, true)
	ok(t, accounts.RevokeSessions(ctx, user.User().ID))
	_, e = otherAuthorizer.Check(ctx, user, extra.Key)
	is(t, e, rbac.ErrUnauthenticated)
	_, e = otherAuthorizer.CheckMany(ctx, user, []rbac.Check{{Match: rbac.All, Keys: []string{extra.Key}}})
	is(t, e, rbac.ErrUnauthenticated)
	ok(t, accounts.RevokeSessions(ctx, operator.User().ID))
	_, e = s.CreateRole(ctx, operator, rbac.RoleInput{Key: "stale-admin", Name: "Stale admin"})
	is(t, e, rbac.ErrUnauthenticated)
	operator = principal(t, authService, "operator")
	ok(t, s.DeleteRole(ctx, operator, initial.ID))
	_, e = s.Bootstrap(ctx, uuid.MustParse(operator.User().ID), rbac.RoleInput{Key: "replay", Name: "Replay"})
	is(t, e, rbac.ErrInitialized)
	ok(t, history.Check(ctx, reference))
	t.Run("permanent bootstrap marker", func(t *testing.T) {
		fresh := open(t, fixture.SeparateDatabase(t, url))
		migrate(t, fresh)
		accountStore, e := authstore.New(authstore.Options{DB: fresh, Dialect: "postgres"})
		ok(t, e)
		service, e := auth.NewService(auth.Options{Store: accountStore, Provision: auth.AutomaticProvisioning})
		ok(t, e)
		first := principal(t, service, "first")
		secondActor := principal(t, service, "second")
		policy := newStore(t, fresh)
		start := make(chan struct{})
		out := make(chan error, 2)
		bootstrap := func(p auth.Principal, key string) {
			<-start
			_, e := policy.Bootstrap(ctx, uuid.MustParse(p.User().ID), rbac.RoleInput{Key: key, Name: key})
			out <- e
		}
		go bootstrap(first, "first")
		go bootstrap(secondActor, "second")
		close(start)
		e1, e2 := <-out, <-out
		if !((e1 == nil && errors.Is(e2, rbac.ErrInitialized)) || (e2 == nil && errors.Is(e1, rbac.ErrInitialized))) {
			t.Fatal(e1, e2)
		}
		winner := first
		az, e := rbac.New(policy)
		ok(t, e)
		yes, e := az.Check(ctx, first, management)
		ok(t, e)
		if yes {
			winner = first
		} else {
			winner = secondActor
		}
		state, e := policy.Inspect(ctx, winner, uuid.MustParse(winner.User().ID))
		ok(t, e)
		if len(state.AssignedRoles) != 1 {
			t.Fatal(state)
		}
		ok(t, policy.DeleteRole(ctx, winner, state.AssignedRoles[0].ID))
		_, e = policy.Bootstrap(ctx, uuid.MustParse(first.User().ID), rbac.RoleInput{Key: "replay", Name: "Replay"})
		is(t, e, rbac.ErrInitialized)
	})
}

func browserRevocation(t *testing.T, service *auth.Service, s, second *store.Store, operator, user auth.Principal, role rbac.Role, permission rbac.Permission) {
	t.Helper()
	sm, e := session.New(session.Options{Manager: scs.New(), Origin: "https://app.example"})
	ok(t, e)
	aa, e := authentication.New(service, sm)
	ok(t, e)
	authorizer, e := rbac.New(s)
	ok(t, e)
	rb, e := middleware.New(authorizer)
	ok(t, e)
	r, e := router.New("stdlib", stdlib.Options{})
	ok(t, e)
	ok(t, r.Use(aa.Middleware))
	ok(t, r.SetGuard(aa))
	ok(t, r.POST("/login", session.NoStore(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok(t, sm.Establish(r.Context(), user))
		w.WriteHeader(204)
	}))))
	group, e := r.SecureGroup("/api")
	ok(t, e)
	nested, e := group.Group("/v1")
	ok(t, e)
	ok(t, nested.GET("/shipments", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), router.RouteOptions{Middleware: []router.Middleware{rb.Require(permission.Key)}}))
	h, e := r.Finalize()
	ok(t, e)
	h = sm.Middleware(h)
	request := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://app.example"+path, nil)
		req.Header.Set("Origin", "https://app.example")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		return w
	}
	if w := request("GET", "/api/v1/shipments", nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	login := request("POST", "/login", nil)
	if login.Code != 204 || len(login.Result().Cookies()) != 1 {
		t.Fatal(login.Code)
	}
	cookie := login.Result().Cookies()[0]
	if w := request("GET", "/api/v1/shipments", cookie); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	ok(t, second.RevokeRole(t.Context(), operator, uuid.MustParse(user.User().ID), role.ID))
	if w := request("GET", "/api/v1/shipments", cookie); w.Code != 403 {
		t.Fatal(w.Code)
	}
	ok(t, s.AssignRole(t.Context(), operator, uuid.MustParse(user.User().ID), role.ID))
	if w := request("GET", "/api/v1/shipments", cookie); w.Code != 204 {
		t.Fatal(w.Code)
	}
}
