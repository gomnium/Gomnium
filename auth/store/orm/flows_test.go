package orm

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alexedwards/argon2id"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

const accountID = "00000000-0000-4000-8000-000000000001"

func fixture(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{DB: db, Dialect: "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = db.Close()
	})
	return s, mock
}
func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func expectError(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got %v, want %v", err, target)
	}
}
func testClaims() auth.Claims {
	return auth.Claims{Key: auth.Key{Provider: "oidc", Issuer: "issuer", Subject: "stable"}, Profile: auth.Profile{Email: "changed@example.test", DisplayName: "provider name"}}
}
func testActor() auth.SessionRecord {
	return auth.SessionRecord{UserID: accountID, Key: testClaims().Key, AuthenticatedAt: time.Now()}
}
func hashFixture(t *testing.T) string {
	t.Helper()
	h, err := argon2id.CreateHash("long test password", &argon2id.Params{Memory: 19456, Iterations: 2, Parallelism: 1, SaltLength: 16, KeyLength: 32})
	check(t, err)
	return h
}
func lock(mock sqlmock.Sqlmock, status string, version int64) {
	mock.ExpectQuery(`SELECT.*FOR UPDATE`).WithArgs(uuid.MustParse(accountID)).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(accountID))
	mock.ExpectQuery(`SELECT.*gomnium_auth_users`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "session_version"}).AddRow(accountID, status, version))
}
func actor(mock sqlmock.Sqlmock) {
	lock(mock, "enabled", 1)
	mock.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
}
func update(mock sqlmock.Sqlmock, table, idColumn string) {
	mock.ExpectExec(`UPDATE "public"."` + table + `"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT.*` + table).WillReturnRows(sqlmock.NewRows([]string{idColumn}).AddRow(accountID))
}

func TestExplicitDialectAndBorrowedLifecycle(t *testing.T) {
	s, m := fixture(t)
	for _, dialect := range []string{"", "sqlite3", "mysql", "POSTGRES"} {
		_, err := New(Options{DB: fakePool(t), Dialect: dialect})
		expectError(t, err, auth.ErrConfiguration)
	}
	check(t, s.client.Close())
	// Closing the facade must not close the application's pool.
	m.ExpectQuery(`SELECT`).WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(accountID, "enabled"))
	u, err := s.User(t.Context(), accountID)
	check(t, err)
	if u.ID != accountID {
		t.Fatal(u)
	}
}

// Obtain a separate fake pool for construction-only dialect checks, without
// exposing a mutation or client replacement API on the production Store.
func fakePool(t *testing.T) *sql.DB {
	t.Helper()
	db, _, err := sqlmock.New()
	check(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestFacadeReads(t *testing.T) {
	for _, name := range []string{"user", "identity", "profile", "credential"} {
		t.Run(name, func(t *testing.T) {
			s, m := fixture(t)
			ctx := t.Context()
			switch name {
			case "user", "identity":
				m.ExpectQuery(`SELECT`).WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(accountID, "disabled"))
				var u auth.User
				var err error
				if name == "user" {
					u, err = s.User(ctx, accountID)
				} else {
					u, err = s.Find(ctx, testClaims().Key)
				}
				check(t, err)
				if u.ID != accountID || !u.Disabled {
					t.Fatal(u)
				}
			case "profile":
				m.ExpectQuery(`SELECT`).WillReturnRows(sqlmock.NewRows([]string{"id", "provider_email", "provider_email_verified", "display_name"}).AddRow(accountID, "new@example.test", true, "name"))
				p, err := s.Profile(ctx, testClaims().Key)
				check(t, err)
				if p.Email != "new@example.test" || !p.EmailVerified || p.DisplayName != "name" {
					t.Fatal(p)
				}
			case "credential":
				revision := uuid.New()
				m.ExpectQuery(`SELECT.*gomnium_auth_local_credentials`).WillReturnRows(sqlmock.NewRows([]string{"user_id", "password_hash", "revision"}).AddRow(accountID, "encoded", revision))
				m.ExpectQuery(`SELECT.*gomnium_auth_users`).WillReturnRows(sqlmock.NewRows([]string{"id", "status"}).AddRow(accountID, "enabled"))
				u, h, r, err := s.VersionedCredential(ctx, "ExactLogin")
				check(t, err)
				if u.ID != accountID || h != "encoded" || r != revision.String() {
					t.Fatal("credential relationship or revision lost")
				}
			}
		})
	}
}

func TestAtomicProvisioning(t *testing.T) {
	for _, local := range []bool{false, true} {
		t.Run(map[bool]string{false: "external", true: "local"}[local], func(t *testing.T) {
			s, m := fixture(t)
			m.ExpectBegin()
			m.ExpectExec(`INSERT INTO "public"."gomnium_auth_users"`).WillReturnResult(sqlmock.NewResult(0, 1))
			var hash string
			if local {
				hash = hashFixture(t)
				m.ExpectQuery(`SELECT.*gomnium_auth_local_credentials`).WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
				m.ExpectExec(`INSERT INTO "public"."gomnium_auth_local_credentials"`).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			m.ExpectQuery(`INSERT INTO "public"."gomnium_auth_identities".*ON CONFLICT.*WHERE.*active.*RETURNING`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uuid.New()))
			m.ExpectCommit()
			var u auth.User
			var err error
			if local {
				u, err = s.CreateLocal(t.Context(), "ExactLogin", hash)
			} else {
				u, err = s.Provision(t.Context(), testClaims())
			}
			check(t, err)
			if !validID(u.ID) || u.Disabled {
				t.Fatal(u)
			}
		})
	}
}

func TestSyncAndReceiptShareTransaction(t *testing.T) {
	for _, outcome := range []string{"success", "replay", "acknowledgement failure", "credential replaced", "credential valid", "ownership lost"} {
		t.Run(outcome, func(t *testing.T) {
			s, m := fixture(t)
			ctx := t.Context()
			c := testClaims()
			at := time.Now()
			m.ExpectBegin()
			lock(m, "enabled", 1)
			if outcome == "credential replaced" || outcome == "credential valid" {
				c.Key = auth.Key{Provider: "local", Issuer: "local", Subject: accountID}
				c.CredentialVersion = uuid.NewString()
				rows := sqlmock.NewRows([]string{"user_id"})
				if outcome == "credential valid" {
					rows.AddRow(accountID)
				}
				m.ExpectQuery(`SELECT.*gomnium_auth_local_credentials`).WillReturnRows(rows)
				if outcome == "credential replaced" {
					m.ExpectRollback()
					expectError(t, s.Sync(ctx, accountID, c, at), auth.ErrCredentials)
					return
				}
			}
			rows := sqlmock.NewRows([]string{"id"})
			if outcome != "ownership lost" {
				rows.AddRow(accountID)
			}
			m.ExpectQuery(`SELECT.*gomnium_auth_identities`).WillReturnRows(rows)
			if outcome == "ownership lost" {
				m.ExpectRollback()
				expectError(t, s.Sync(ctx, accountID, c, at), auth.ErrConflict)
				return
			}
			update(m, "gomnium_auth_identities", "id")
			result := sqlmock.NewResult(0, 1)
			if outcome == "replay" {
				result = sqlmock.NewResult(0, 0)
			}
			if outcome == "acknowledgement failure" {
				result = sqlmock.NewErrorResult(errors.New("private error"))
			}
			m.ExpectExec(`INSERT INTO public.gomnium_auth_authentications`).WithArgs(accountID, c.Key.Provider, c.Key.Issuer, c.Key.Subject, at.UnixNano()).WillReturnResult(result)
			if outcome == "replay" || outcome == "acknowledgement failure" {
				m.ExpectRollback()
			} else {
				m.ExpectCommit()
			}
			err := s.Sync(ctx, accountID, c, at)
			switch outcome {
			case "replay":
				expectError(t, err, auth.ErrCredentials)
			case "acknowledgement failure":
				expectError(t, err, auth.ErrUnavailable)
			default:
				check(t, err)
			}
		})
	}
}

func TestActorRejectionStopsMutations(t *testing.T) {
	for _, scenario := range []string{"disabled", "missing account", "invalid id", "invalid key", "zero timestamp", "revoked receipt", "local transfer", "invalid local revision"} {
		t.Run(scenario, func(t *testing.T) {
			s, m := fixture(t)
			a := testActor()
			c := testClaims()
			want := auth.ErrCredentials
			m.ExpectBegin()
			switch scenario {
			case "invalid id":
				a.UserID = "bad"
			case "missing account":
				m.ExpectQuery(`SELECT.*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			case "disabled":
				lock(m, "disabled", 1)
				want = auth.ErrDisabled
			default:
				lock(m, "enabled", 1)
				if scenario == "invalid key" {
					a.Key = auth.Key{}
				} else if scenario == "zero timestamp" {
					a.AuthenticatedAt = time.Time{}
				} else if scenario != "invalid local revision" {
					m.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(scenario != "revoked receipt"))
				}
			}
			m.ExpectRollback()
			if scenario == "local transfer" {
				c.Key = auth.Key{Provider: "local", Issuer: "local", Subject: accountID}
				want = auth.ErrConflict
			}
			var err error
			if scenario == "invalid local revision" {
				c.Key = auth.Key{Provider: "local", Issuer: "local", Subject: accountID}
				err = s.Sync(t.Context(), accountID, c, time.Now())
			} else {
				err = s.Link(t.Context(), a, c, time.Now())
			}
			expectError(t, err, want)
		})
	}
}

func TestLinkAndUnlink(t *testing.T) {
	t.Run("link", func(t *testing.T) {
		s, m := fixture(t)
		m.ExpectBegin()
		actor(m)
		m.ExpectQuery(`INSERT INTO "public"."gomnium_auth_identities"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uuid.New()))
		m.ExpectCommit()
		check(t, s.Link(t.Context(), testActor(), testClaims(), time.Now()))
	})
	for _, scenario := range []string{"external", "local", "absent credential", "unknown target", "last method", "revision exhausted"} {
		t.Run(scenario, func(t *testing.T) {
			s, m := fixture(t)
			m.ExpectBegin()
			actor(m)
			k := testClaims().Key
			revision := int64(2)
			if scenario == "revision exhausted" {
				revision = math.MaxInt64
			}
			rows := sqlmock.NewRows([]string{"id", "revision"})
			if scenario != "unknown target" {
				rows.AddRow(accountID, revision)
			}
			m.ExpectQuery(`SELECT.*gomnium_auth_identities`).WillReturnRows(rows)
			if scenario == "unknown target" {
				m.ExpectRollback()
				expectError(t, s.Unlink(t.Context(), testActor(), k), auth.ErrConflict)
				return
			}
			count := 2
			if scenario == "last method" {
				count = 1
			}
			m.ExpectQuery(`SELECT COUNT.*gomnium_auth_identities`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
			if count == 1 {
				m.ExpectRollback()
				expectError(t, s.Unlink(t.Context(), testActor(), k), auth.ErrLastMethod)
				return
			}
			if scenario == "local" || scenario == "absent credential" {
				k = auth.Key{Provider: "local", Issuer: "local", Subject: accountID}
				rows := sqlmock.NewRows([]string{"user_id"})
				if scenario == "local" {
					rows.AddRow(accountID)
				}
				m.ExpectQuery(`SELECT.*gomnium_auth_local_credentials`).WillReturnRows(rows)
				if scenario == "local" {
					m.ExpectExec(`DELETE FROM "public"."gomnium_auth_local_credentials"`).WillReturnResult(sqlmock.NewResult(0, 1))
				}
			}
			if scenario == "revision exhausted" {
				m.ExpectRollback()
				expectError(t, s.Unlink(t.Context(), testActor(), k), auth.ErrUnavailable)
				return
			}
			update(m, "gomnium_auth_identities", "id")
			m.ExpectCommit()
			check(t, s.Unlink(t.Context(), testActor(), k))
		})
	}
}

func TestCredentialReplacementAndRehash(t *testing.T) {
	hash := hashFixture(t)
	for _, scenario := range []string{"existing credential", "new credential", "restore identity", "rehash", "stale hash"} {
		t.Run(scenario, func(t *testing.T) {
			s, m := fixture(t)
			m.ExpectBegin()
			if scenario == "rehash" || scenario == "stale hash" {
				lock(m, "enabled", 1)
				n := int64(1)
				if scenario == "stale hash" {
					n = 0
				}
				m.ExpectExec(`UPDATE "public"."gomnium_auth_local_credentials".*password_hash`).WillReturnResult(sqlmock.NewResult(0, n))
				if n == 0 {
					m.ExpectRollback()
					expectError(t, s.UpgradeHash(t.Context(), accountID, hash, hash), auth.ErrConflict)
				} else {
					m.ExpectCommit()
					check(t, s.UpgradeHash(t.Context(), accountID, hash, hash))
				}
				return
			}
			actor(m)
			rows := sqlmock.NewRows([]string{"user_id"})
			if scenario == "existing credential" {
				rows.AddRow(accountID)
			}
			m.ExpectQuery(`SELECT.*gomnium_auth_local_credentials`).WillReturnRows(rows)
			if scenario == "existing credential" {
				update(m, "gomnium_auth_local_credentials", "user_id")
			} else {
				m.ExpectExec(`INSERT INTO "public"."gomnium_auth_local_credentials"`).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			rows = sqlmock.NewRows([]string{"id"})
			if scenario != "restore identity" {
				rows.AddRow(accountID)
			}
			m.ExpectQuery(`SELECT.*gomnium_auth_identities`).WillReturnRows(rows)
			if scenario == "restore identity" {
				m.ExpectQuery(`INSERT INTO "public"."gomnium_auth_identities"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uuid.New()))
			}
			update(m, "gomnium_auth_users", "id")
			m.ExpectCommit()
			check(t, s.SetLocal(t.Context(), testActor(), "ExactLogin", hash))
		})
	}
}

func TestAccountStatusRevocationAndCleanup(t *testing.T) {
	for _, operation := range []string{"disable", "enable", "revoke", "validate", "overflow", "cleanup"} {
		t.Run(operation, func(t *testing.T) {
			s, m := fixture(t)
			if operation == "cleanup" {
				m.ExpectExec(`DELETE FROM public.gomnium_auth_authentications`).WithArgs(10).WillReturnResult(sqlmock.NewResult(0, 3))
				n, err := s.CleanupAuthentications(t.Context(), 10)
				check(t, err)
				if n != 3 {
					t.Fatal(n)
				}
				return
			}
			m.ExpectBegin()
			if operation == "validate" {
				actor(m)
				m.ExpectCommit()
				check(t, s.ValidateSession(t.Context(), testActor()))
				return
			}
			version := int64(1)
			if operation == "overflow" {
				version = math.MaxInt64
			}
			lock(m, "enabled", version)
			if operation == "overflow" {
				m.ExpectRollback()
				expectError(t, s.RevokeSessions(t.Context(), accountID), auth.ErrUnavailable)
				return
			}
			update(m, "gomnium_auth_users", "id")
			m.ExpectCommit()
			if operation == "revoke" {
				check(t, s.RevokeSessions(t.Context(), accountID))
			} else {
				check(t, s.SetDisabled(t.Context(), accountID, operation == "disable"))
			}
		})
	}
}

func TestTransactionPanicAndErrorClassification(t *testing.T) {
	s, m := fixture(t)
	m.ExpectBegin()
	m.ExpectRollback()
	func() {
		defer func() {
			if recover() != "boom" {
				t.Fatal("panic was swallowed")
			}
		}()
		_ = s.transaction(t.Context(), func(*models.Tx) error { panic("boom") })
	}()
	for _, err := range []error{query.ErrNotFound, &ent.NotFoundError{}, &ent.ConstraintError{}} {
		want := auth.ErrUnknownIdentity
		if ent.IsConstraintError(err) {
			want = auth.ErrConflict
		}
		expectError(t, s.failure(t.Context(), err), want)
	}
	expectError(t, s.failure(t.Context(), context.Canceled), context.Canceled)
	expectError(t, s.failure(t.Context(), context.DeadlineExceeded), context.DeadlineExceeded)
}
