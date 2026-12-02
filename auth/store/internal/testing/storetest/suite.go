//go:build integration

package storetest

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/authtest"
	"github.com/gomnium/gomnium/auth/local"
	store "github.com/gomnium/gomnium/auth/store/orm"
	"github.com/gomnium/gomnium/database"
	pg "github.com/gomnium/gomnium/database/postgres"
	fixture "github.com/gomnium/gomnium/internal/testing/postgres"
)

// Store is the complete persistence surface exercised by the shared security suite.
type Store interface {
	auth.UserStore
	auth.CredentialStore
	auth.VersionedCredentialStore
	auth.SessionValidator
	Profile(context.Context, auth.Key) (auth.Profile, error)
	CreateLocal(context.Context, string, string) (auth.User, error)
	SetLocal(context.Context, auth.SessionRecord, string, string) error
	UpgradeHash(context.Context, string, string, string) error
	RevokeSessions(context.Context, string) error
	SetDisabled(context.Context, string, bool) error
	CleanupAuthentications(context.Context, int) (int64, error)
}

func ok(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func want(t *testing.T, e, target error) {
	t.Helper()
	if !errors.Is(e, target) {
		t.Fatalf("got %v, want %v", e, target)
	}
}
func claims(subject string) auth.Claims {
	return auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "https://issuer.example", Subject: subject}, Profile: auth.Profile{Email: "same@example.test", EmailVerified: true}}
}
func authenticated(t *testing.T, s Store, u auth.User, c auth.Claims) auth.SessionRecord {
	t.Helper()
	at := time.Now()
	ok(t, s.Sync(t.Context(), u.ID, c, at))
	return auth.SessionRecord{UserID: u.ID, Key: c.Key, AuthenticatedAt: at}
}
func open(t *testing.T, url string) *sql.DB {
	t.Helper()
	db, e := database.New("postgres", pg.Options{URL: url, MaxOpenConns: 4, ApplicationName: "gomnium-integration"})
	ok(t, e)
	t.Cleanup(func() { _ = db.Close() })
	ok(t, db.PingContext(t.Context()))
	return db
}

// rotatingStore deliberately delegates through independently connected pools.
// It has no application lock; all invariants must come from PostgreSQL.
type rotatingStore struct {
	auth.UserStore
	stores [2]Store
	next   atomic.Uint64
}

func (s *rotatingStore) pick() Store { return s.stores[s.next.Add(1)%2] }
func (s *rotatingStore) Provision(c context.Context, v auth.Claims) (auth.User, error) {
	return s.pick().Provision(c, v)
}
func (s *rotatingStore) Find(c context.Context, k auth.Key) (auth.User, error) {
	return s.pick().Find(c, k)
}
func (s *rotatingStore) Sync(c context.Context, id string, v auth.Claims, at time.Time) error {
	return s.pick().Sync(c, id, v, at)
}
func (s *rotatingStore) Link(c context.Context, a auth.SessionRecord, v auth.Claims, at time.Time) error {
	return s.pick().Link(c, a, v, at)
}
func (s *rotatingStore) Unlink(c context.Context, a auth.SessionRecord, k auth.Key) error {
	return s.pick().Unlink(c, a, k)
}

// Run exercises the complete persistence/security suite against disposable
// PostgreSQL using independently connected instances supplied by newStore.
func Run(t *testing.T, newStore func(*sql.DB) (Store, error)) {
	ctx := t.Context()
	url := fixture.Start(t)
	db := open(t, url)
	other := open(t, url+"&search_path=pg_catalog")
	migrations, e := store.Migrations(db)
	ok(t, e)
	_, e = migrations.Up(ctx)
	ok(t, e)
	s, e := newStore(db)
	ok(t, e)
	s2, e := newStore(other)
	ok(t, e)
	reset := func(t *testing.T) {
		t.Helper()
		_, e := db.ExecContext(ctx, `TRUNCATE gomnium_auth_authentications,gomnium_auth_local_credentials,gomnium_auth_identities,gomnium_auth_users`)
		ok(t, e)
	}
	t.Run("MigrationHistoryAndIntegrity", func(t *testing.T) {
		version, e := migrations.GetDBVersion(ctx)
		ok(t, e)
		if version != 1 {
			t.Fatal(version)
		}
		results, e := migrations.Up(ctx)
		ok(t, e)
		if len(results) != 0 {
			t.Fatal("repeated Up applied migrations")
		}
		ok(t, migrations.Validate())
		u, e := s.Provision(ctx, claims("schema"))
		ok(t, e)
		ok(t, migrations.Validate()) // Atlas is forward-only; there is no automatic Down.
		_, e = s.User(ctx, u.ID)
		ok(t, e)
		for _, query := range []string{
			`INSERT INTO gomnium_auth_users(id,status) VALUES('00000000-0000-0000-0000-000000000001','administrator')`,
			`INSERT INTO gomnium_auth_identities(id,user_id,provider,issuer,subject) VALUES('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000002','oidc','issuer','subject')`,
			`UPDATE gomnium_auth_identities SET issuer=''`,
			`DELETE FROM gomnium_auth_users`,
		} {
			if _, e = db.ExecContext(ctx, query); e == nil {
				t.Fatal("constraint absent")
			}
		}
		var indexes int
		ok(t, db.QueryRowContext(ctx, `SELECT count(*) FROM pg_indexes WHERE tablename IN ('gomnium_auth_users','gomnium_auth_identities','gomnium_auth_local_credentials','gomnium_auth_authentications')`).Scan(&indexes))
		if indexes != 8 {
			t.Fatal("unexpected indexes", indexes)
		}
	})
	t.Run("ReusableStoreContract", func(t *testing.T) { reset(t); authtest.Store(t, func() auth.UserStore { return s }) })
	t.Run("IndependentConnectionConcurrentContract", func(t *testing.T) {
		reset(t)
		authtest.ConcurrentStore(t, &rotatingStore{UserStore: s, stores: [2]Store{s, s2}})
		var users int
		ok(t, db.QueryRowContext(ctx, `SELECT count(*) FROM public.gomnium_auth_users`).Scan(&users))
		if users != 1 {
			t.Fatal("conflicting provisioning left orphan accounts", users)
		}
	})
	t.Run("RevokedActorAndABAContract", func(t *testing.T) {
		reset(t)
		authtest.RevokedActor(t, &rotatingStore{UserStore: s, stores: [2]Store{s, s2}})
	})
	t.Run("ConflictingOwners", func(t *testing.T) {
		reset(t)
		ca, cb, target := claims("a"), claims("b"), claims("target")
		ua, e := s.Provision(ctx, ca)
		ok(t, e)
		ub, e := s2.Provision(ctx, cb)
		ok(t, e)
		aa, ab := authenticated(t, s, ua, ca), authenticated(t, s2, ub, cb)
		ready := make(chan struct{})
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for i, a := range []auth.SessionRecord{aa, ab} {
			st := []Store{s, s2}[i]
			wg.Go(func() { <-ready; results <- st.Link(ctx, a, target, time.Now()) })
		}
		close(ready)
		wg.Wait()
		close(results)
		wins := 0
		for e := range results {
			if e == nil {
				wins++
			} else {
				want(t, e, auth.ErrConflict)
			}
		}
		if wins != 1 {
			t.Fatal("identity had multiple owners", wins)
		}
	})
	t.Run("EmailAndDisabledState", func(t *testing.T) {
		reset(t)
		c := claims("stable")
		u, e := s.Provision(ctx, c)
		ok(t, e)
		a := authenticated(t, s, u, c)
		_, e = db.ExecContext(ctx, `UPDATE gomnium_auth_users SET contact_email='application@example.test' WHERE id=$1`, u.ID)
		ok(t, e)
		c.Profile.Email = "new@example.test"
		ok(t, s2.Sync(ctx, u.ID, c, time.Now()))
		profile, e := s.Profile(ctx, c.Key)
		ok(t, e)
		if profile.Email != c.Profile.Email {
			t.Fatal(profile)
		}
		got, e := s2.Find(ctx, c.Key)
		ok(t, e)
		if got.ID != u.ID {
			t.Fatal("email changed owner")
		}
		var contact string
		ok(t, db.QueryRowContext(ctx, `SELECT contact_email FROM gomnium_auth_users WHERE id=$1`, u.ID).Scan(&contact))
		if contact != "application@example.test" {
			t.Fatal("provider overwrote contact")
		}
		ok(t, s2.SetDisabled(ctx, u.ID, true))
		want(t, s.ValidateSession(ctx, a), auth.ErrDisabled)
		want(t, s.Sync(ctx, u.ID, c, time.Now()), auth.ErrDisabled)
		want(t, s.Link(ctx, a, claims("new"), time.Now()), auth.ErrDisabled)
		ok(t, s.SetDisabled(ctx, u.ID, false))
		want(t, s.ValidateSession(ctx, a), auth.ErrCredentials)
		fresh := authenticated(t, s, u, c)
		ok(t, s2.ValidateSession(ctx, fresh))
		ok(t, s2.RevokeSessions(ctx, u.ID))
		want(t, s.ValidateSession(ctx, fresh), auth.ErrCredentials)
		unknown := auth.SessionRecord{UserID: u.ID, Key: c.Key, AuthenticatedAt: time.Now()}
		want(t, s.ValidateSession(ctx, unknown), auth.ErrCredentials)
	})
	t.Run("LocalCredentialsAndConcurrentReplacement", func(t *testing.T) {
		reset(t)
		p, e := local.New(local.Options{Store: s})
		ok(t, e)
		password := "long integration password"
		hash, e := p.Hash(ctx, password)
		ok(t, e)
		u, e := s.CreateLocal(ctx, "ExactLogin", hash)
		ok(t, e)
		authtest.Credentials(t, func(t *testing.T) (auth.CredentialProvider, auth.Credentials, auth.Credentials, auth.Key) {
			return p,
				auth.Credentials{Identifier: "ExactLogin", Password: password},
				auth.Credentials{Identifier: "ExactLogin", Password: "incorrect password"},
				auth.Key{Provider: "local", Issuer: "local", Subject: u.ID}
		})
		_, e = s2.CreateLocal(ctx, "ExactLogin", hash)
		want(t, e, auth.ErrConflict)
		_, _, e = s.Credential(ctx, "exactlogin")
		want(t, e, auth.ErrUnknownIdentity)
		svc, e := auth.NewService(auth.Options{Store: s})
		ok(t, e)
		principal, e := svc.Authenticate(ctx, p, auth.Credentials{Identifier: "ExactLogin", Password: password})
		ok(t, e)
		_, e = s2.Find(ctx, principal.Session().Key)
		ok(t, e)
		_, e = s.CreateLocal(ctx, "OccupiedLogin", hash)
		ok(t, e)
		want(t, s2.SetLocal(ctx, principal.Session(), "OccupiedLogin", hash), auth.ErrConflict)
		ok(t, s.ValidateSession(ctx, principal.Session())) // failed takeover rolls back revocation
		// Capture successful verification before a password replacement from another pool.
		proof, e := p.Verify(ctx, auth.Credentials{Identifier: "ExactLogin", Password: password})
		ok(t, e)
		replacement, e := p.Hash(ctx, "a different long password")
		ok(t, e)
		ok(t, s2.SetLocal(ctx, principal.Session(), "NewLogin", replacement))
		want(t, s.Sync(ctx, u.ID, proof, time.Now()), auth.ErrCredentials)
		want(t, s.ValidateSession(ctx, principal.Session()), auth.ErrCredentials)
		_, _, e = s.Credential(ctx, "ExactLogin")
		want(t, e, auth.ErrUnknownIdentity)
		principal, e = svc.Authenticate(ctx, p, auth.Credentials{Identifier: "NewLogin", Password: "a different long password"})
		ok(t, e)
		upgraded, e := p.Hash(ctx, "a different long password")
		ok(t, e)
		ok(t, s.UpgradeHash(ctx, u.ID, replacement, upgraded))
		ok(t, s2.ValidateSession(ctx, principal.Session()))
		want(t, s.UpgradeHash(ctx, u.ID, replacement, hash), auth.ErrConflict)
		want(t, s.Unlink(ctx, principal.Session(), principal.Session().Key), auth.ErrLastMethod)
		backup := claims("backup")
		ok(t, s.Link(ctx, principal.Session(), backup, time.Now()))
		otherActor := authenticated(t, s2, u, backup)
		ok(t, s2.Unlink(ctx, otherActor, principal.Session().Key))
		_, _, e = s.Credential(ctx, "NewLogin")
		want(t, e, auth.ErrUnknownIdentity)
		want(t, s.Link(ctx, otherActor, auth.Claims{Key: auth.Key{Provider: "local", Issuer: "local", Subject: u.ID}}, time.Now()), auth.ErrConflict)
		ok(t, s.SetLocal(ctx, otherActor, "RestoredLogin", hash))
		_, _, e = s2.Credential(ctx, "RestoredLogin")
		ok(t, e)
	})
	t.Run("ReceiptReplayExpiryAndCleanup", func(t *testing.T) {
		reset(t)
		c := claims("receipt")
		u, e := s.Provision(ctx, c)
		ok(t, e)
		a := authenticated(t, s, u, c)
		want(t, s.Sync(ctx, u.ID, c, a.AuthenticatedAt), auth.ErrCredentials)
		ok(t, s.ValidateSession(ctx, a))
		_, e = db.ExecContext(ctx, `UPDATE gomnium_auth_authentications SET expires_at=clock_timestamp()-interval '1 second'`)
		ok(t, e)
		want(t, s2.ValidateSession(ctx, a), auth.ErrCredentials)
		n, e := s.CleanupAuthentications(ctx, 1)
		ok(t, e)
		if n != 1 {
			t.Fatal(n)
		}
		n, e = s2.CleanupAuthentications(ctx, 10)
		ok(t, e)
		if n != 0 {
			t.Fatal(n)
		}
	})
	t.Run("DisableSerializedWithLink", func(t *testing.T) {
		reset(t)
		c := claims("disable-race")
		u, e := s.Provision(ctx, c)
		ok(t, e)
		a := authenticated(t, s, u, c)
		tx, e := db.BeginTx(ctx, nil)
		ok(t, e)
		defer tx.Rollback()
		_, e = tx.ExecContext(ctx, `UPDATE gomnium_auth_users SET status='disabled',session_version=session_version+1 WHERE id=$1`, u.ID)
		ok(t, e)
		done := make(chan error, 1)
		go func() { done <- s2.Link(ctx, a, claims("after-disable"), time.Now()) }()
		// Observe the independent connection waiting for the real row lock,
		// rather than relying on scheduler timing or a process mutex.
		waiting, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			var blocked bool
			e = db.QueryRowContext(waiting, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND wait_event_type='Lock' AND query LIKE '%gomnium_auth_users%FOR UPDATE%')`).Scan(&blocked)
			if e != nil {
				_ = tx.Rollback()
				<-done
				t.Fatal("link did not wait on account lock", e)
			}
			if blocked {
				break
			}
			select {
			case <-ticker.C:
			case <-waiting.Done():
				_ = tx.Rollback()
				<-done
				t.Fatal("account lock wait was not observed")
			}
		}
		ok(t, tx.Commit())
		want(t, <-done, auth.ErrDisabled)
		_, e = s.Find(ctx, claims("after-disable").Key)
		want(t, e, auth.ErrUnknownIdentity)
	})
	t.Run("ConcurrentCredentialMutationAndUnlink", func(t *testing.T) {
		reset(t)
		p, e := local.New(local.Options{Store: s})
		ok(t, e)
		hash, e := p.Hash(ctx, "long concurrency password")
		ok(t, e)
		u, e := s.CreateLocal(ctx, "concurrent-login", hash)
		ok(t, e)
		svc, e := auth.NewService(auth.Options{Store: s})
		ok(t, e)
		principal, e := svc.Authenticate(ctx, p, auth.Credentials{Identifier: "concurrent-login", Password: "long concurrency password"})
		ok(t, e)
		backup := claims("concurrent-backup")
		ok(t, s.Link(ctx, principal.Session(), backup, time.Now()))
		a := authenticated(t, s, u, backup)
		ready := make(chan struct{})
		results := make(chan error, 2)
		go func() { <-ready; results <- s.SetLocal(ctx, a, "changed-login", hash) }()
		go func() { <-ready; results <- s2.Unlink(ctx, a, principal.Session().Key) }()
		close(ready)
		first, second := <-results, <-results
		for _, e := range []error{first, second} {
			if e != nil && !errors.Is(e, auth.ErrCredentials) {
				t.Fatal(e)
			}
		}
		if first != nil && second != nil {
			t.Fatal("no mutation succeeded")
		}
		// Regardless of winner, the external method cannot disappear or lose ownership.
		found, e := s2.Find(ctx, backup.Key)
		ok(t, e)
		if found.ID != u.ID {
			t.Fatal("backup ownership changed")
		}
	})
	t.Run("CanceledMutationsAndUnavailableStore", func(t *testing.T) {
		reset(t)
		c := claims("cancel")
		u, e := s.Provision(ctx, c)
		ok(t, e)
		a := authenticated(t, s, u, c)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		e = s.Link(canceled, a, claims("not-linked"), time.Now())
		want(t, e, context.Canceled)
		_, e = s.Find(ctx, claims("not-linked").Key)
		want(t, e, auth.ErrUnknownIdentity)
		d := open(t, url)
		isolated, e := newStore(d)
		ok(t, e)
		ok(t, d.Close())
		_, e = isolated.User(ctx, u.ID)
		want(t, e, auth.ErrUnavailable)
	})
}
