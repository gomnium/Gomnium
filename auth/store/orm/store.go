// Package orm implements Auth persistence with Gomnium ORM models and real Ent
// transactions. Dialect capabilities supply the narrow security escape hatches.
// Construction performs no I/O, migrations or default-store selection.
package orm

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/store/orm/internal/security"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent"
	"github.com/gomnium/gomnium/database"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

// Options selects an application-owned pool and an explicit supported dialect.
// Dialect must be "postgres" in v1; missing/unsupported capabilities fail closed.
// Logger receives safe reason codes, never SQL, profiles, credentials or tokens.
type Options struct {
	DB      *sql.DB
	Dialect string
	Logger  *slog.Logger
}

// Store is concurrency-safe. Each mutation serializes through the database,
// including across independent pools and application instances. It borrows DB
// and starts no workers; the application owns shutdown and migrations.
type Store struct {
	client   *models.Client
	security security.Capabilities
	log      *slog.Logger
}

var _ auth.UserStore = (*Store)(nil)
var _ auth.CredentialStore = (*Store)(nil)
var _ auth.VersionedCredentialStore = (*Store)(nil)
var _ auth.SessionValidator = (*Store)(nil)

// New creates an independently injectable store. It does not connect, migrate,
// provision accounts or publish global state.
func New(o Options) (*Store, error) {
	if o.DB == nil {
		return nil, auth.ErrConfiguration
	}
	capabilities, err := security.Select(o.Dialect)
	if err != nil {
		return nil, err
	}
	client, err := models.NewClient(o.DB, o.Dialect)
	if err != nil {
		return nil, auth.ErrConfiguration
	}
	return &Store{client: client, security: capabilities, log: o.Logger}, nil
}

func validID(id string) bool   { v, err := uuid.Parse(id); return err == nil && v.String() == id }
func validKey(k auth.Key) bool { return (auth.Claims{Key: k}).Validate() == nil }
func validLogin(login string) bool {
	return len(login) > 0 && len(login) <= 512 && !strings.ContainsAny(login, "\x00\r\n")
}
func userValue(u models.User) auth.User {
	return auth.User{ID: u.ID.String(), Disabled: u.Status == "disabled"}
}

func (s *Store) failure(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	for _, sentinel := range []error{auth.ErrConfiguration, auth.ErrCredentials, auth.ErrUnknownIdentity, auth.ErrDisabled, auth.ErrConflict, auth.ErrLastMethod, auth.ErrToken, auth.ErrProvisioning} {
		if errors.Is(err, sentinel) {
			if s.log != nil {
				s.log.InfoContext(ctx, "authentication storage event", "reason", "account_state_rejected")
			}
			return sentinel
		}
	}
	if errors.Is(err, query.ErrNotFound) || ent.IsNotFound(err) {
		return auth.ErrUnknownIdentity
	}
	if ent.IsConstraintError(err) {
		return auth.ErrConflict
	}
	safe := s.security.SafeError(err)
	if errors.Is(safe, sql.ErrNoRows) {
		return auth.ErrUnknownIdentity
	}
	if errors.Is(safe, database.ErrConflict) {
		return auth.ErrConflict
	}
	reason := "store_unavailable"
	if errors.Is(safe, database.ErrRetryable) {
		reason = "transaction_retry_required"
	}
	if s.log != nil {
		s.log.WarnContext(ctx, "authentication storage event", "reason", reason)
	}
	return errors.Join(auth.ErrUnavailable, safe)
}

// transaction owns exactly one actual Ent-backed ORM transaction. Helpers receive
// that Tx, never the pool. Errors/panics roll back; uncertain commits are not retried.
func (s *Store) transaction(ctx context.Context, fn func(*models.Tx) error) error {
	tx, err := s.client.Begin(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return s.failure(ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(tx); err == nil {
		err = tx.Commit()
	}
	return s.failure(ctx, err)
}

func (s *Store) lockUser(ctx context.Context, tx *models.Tx, id string) (models.User, error) {
	if !validID(id) {
		return models.User{}, auth.ErrUnknownIdentity
	}
	if err := s.security.LockUser(ctx, tx, uuid.MustParse(id)); err != nil {
		return models.User{}, err
	}
	return tx.Client().QueryUser().Where(query.Eq("ID", uuid.MustParse(id))).Select("ID", "Status", "SessionVersion").First(ctx)
}
func enabled(u models.User, err error) error {
	if err != nil {
		return err
	}
	if u.Status != "enabled" {
		return auth.ErrDisabled
	}
	return nil
}

// User reads account status without selecting credentials or provider profiles.
func (s *Store) User(ctx context.Context, id string) (auth.User, error) {
	if !validID(id) {
		return auth.User{}, auth.ErrUnknownIdentity
	}
	u, err := s.client.QueryUser().Where(query.Eq("ID", uuid.MustParse(id))).Select("ID", "Status").First(ctx)
	if err != nil {
		return auth.User{}, s.failure(ctx, err)
	}
	return userValue(u), nil
}

func keyQuery(c *models.Client, k auth.Key) *query.Selection[models.Identity] {
	return c.QueryIdentity().Where(query.Eq("Provider", k.Provider), query.Eq("Issuer", k.Issuer), query.Eq("Subject", k.Subject), query.Eq("Active", true))
}

// Find resolves the exact active identity through its ORM user relationship.
func (s *Store) Find(ctx context.Context, k auth.Key) (auth.User, error) {
	if !validKey(k) {
		return auth.User{}, auth.ErrToken
	}
	u, err := s.client.QueryUser().Select("ID", "Status").Where(query.Has("Identities", query.Eq("Provider", k.Provider), query.Eq("Issuer", k.Issuer), query.Eq("Subject", k.Subject), query.Eq("Active", true))).First(ctx)
	if err != nil {
		return auth.User{}, s.failure(ctx, err)
	}
	return userValue(u), nil
}

// Provision atomically creates a separate external account and identity. Service
// owns provisioning policy. Email never links accounts; use CreateLocal for local.
func (s *Store) Provision(ctx context.Context, c auth.Claims) (auth.User, error) {
	if err := c.Validate(); err != nil {
		return auth.User{}, err
	}
	if c.Key.Provider == "local" {
		return auth.User{}, auth.ErrProvisioning
	}
	u := models.User{ID: uuid.New()}
	err := s.transaction(ctx, func(tx *models.Tx) error {
		if err := u.Create(ctx, tx.Client()); err != nil {
			return err
		}
		return s.security.PutIdentity(ctx, tx, u.ID, c)
	})
	if err != nil {
		return auth.User{}, err
	}
	return userValue(u), nil
}

// Sync validates current enabled ownership and local credential revision, updates
// only provider metadata, and records exact receipt continuity in the same Tx.
func (s *Store) Sync(ctx context.Context, id string, c auth.Claims, at time.Time) error {
	if err := c.Validate(); err != nil {
		return err
	}
	now := time.Now()
	if at.IsZero() || at.After(now) || at.Before(now.Add(-time.Minute)) {
		return auth.ErrCredentials
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		u, err := s.lockUser(ctx, tx, id)
		if err = enabled(u, err); err != nil {
			return err
		}
		client := tx.Client()
		if c.Key.Provider == "local" {
			revision, err := uuid.Parse(c.CredentialVersion)
			if err != nil {
				return auth.ErrCredentials
			}
			current, err := client.QueryCredential().Select("ID").Where(query.Eq("ID", u.ID), query.Eq("Revision", revision)).Exists(ctx)
			if err != nil {
				return err
			}
			if !current {
				return auth.ErrCredentials
			}
		}
		i, err := keyQuery(client, c.Key).Where(query.Eq("UserID", u.ID)).Select("ID").First(ctx)
		if errors.Is(err, query.ErrNotFound) {
			return auth.ErrConflict
		}
		if err != nil {
			return err
		}
		i.ProviderEmail = c.Profile.Email
		i.ProviderEmailVerified = c.Profile.EmailVerified
		i.DisplayName = c.Profile.DisplayName
		authenticated := time.Now().UTC()
		i.LastAuthenticatedAt = &authenticated
		if err = i.Update(ctx, client, "ProviderEmail", "ProviderEmailVerified", "DisplayName", "LastAuthenticatedAt"); err != nil {
			return err
		}
		return s.security.Record(ctx, tx, id, c.Key, at)
	})
}

// actor checks account state before receipt continuity while holding its row lock.
func (s *Store) actor(ctx context.Context, tx *models.Tx, a auth.SessionRecord) (models.User, error) {
	u, err := s.lockUser(ctx, tx, a.UserID)
	if errors.Is(err, query.ErrNotFound) || ent.IsNotFound(err) || errors.Is(err, auth.ErrUnknownIdentity) {
		return u, auth.ErrCredentials
	}
	if err = enabled(u, err); err != nil {
		return u, err
	}
	if a.AuthenticatedAt.IsZero() || !validKey(a.Key) {
		return u, auth.ErrCredentials
	}
	return u, s.security.Validate(ctx, tx, a)
}

// Link validates the original actor and unique ownership atomically. Local
// credentials cannot transfer; SetLocal creates an actor-owned local method.
func (s *Store) Link(ctx context.Context, a auth.SessionRecord, c auth.Claims, _ time.Time) error {
	if err := c.Validate(); err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		u, err := s.actor(ctx, tx, a)
		if err != nil {
			return err
		}
		if c.Key.Provider == "local" {
			return auth.ErrConflict
		}
		return s.security.PutIdentity(ctx, tx, u.ID, c)
	})
}

// Unlink keeps the identity tombstone and advances its revision. The locked
// last-method check counts local identities only while a credential exists.
func (s *Store) Unlink(ctx context.Context, a auth.SessionRecord, k auth.Key) error {
	if !validKey(k) {
		return auth.ErrToken
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		u, err := s.actor(ctx, tx, a)
		if err != nil {
			return err
		}
		client := tx.Client()
		i, err := keyQuery(client, k).Where(query.Eq("UserID", u.ID)).Select("ID", "Revision").First(ctx)
		if errors.Is(err, query.ErrNotFound) {
			return auth.ErrConflict
		}
		if err != nil {
			return err
		}
		count, err := client.QueryIdentity().Where(query.Eq("UserID", u.ID), query.Eq("Active", true), query.Or(query.Ne("Provider", "local"), query.Has("User", query.Has("Credential")))).Count(ctx)
		if err != nil {
			return err
		}
		if count < 2 {
			return auth.ErrLastMethod
		}
		if k.Provider == "local" {
			credential, err := client.QueryCredential().Select("ID").Where(query.Eq("ID", u.ID)).First(ctx)
			if err != nil && !errors.Is(err, query.ErrNotFound) {
				return err
			}
			if err == nil {
				if err = credential.Delete(ctx, client); err != nil {
					return err
				}
			}
		}
		if i.Revision == math.MaxInt64 {
			return auth.ErrUnavailable
		}
		i.Active = false
		i.Revision++
		return i.Update(ctx, client, "Active", "Revision")
	})
}

// ValidateSession rechecks enabled ownership and exact receipt revisions. Mutations
// repeat this under the account lock; read validation cannot cancel in-flight work.
func (s *Store) ValidateSession(ctx context.Context, a auth.SessionRecord) error {
	return s.transaction(ctx, func(tx *models.Tx) error { _, err := s.actor(ctx, tx, a); return err })
}

func bump(ctx context.Context, client *models.Client, u *models.User) error {
	if u.SessionVersion == math.MaxInt64 {
		return auth.ErrUnavailable
	}
	u.SessionVersion++
	u.UpdatedAt = time.Now().UTC()
	return u.Update(ctx, client, "SessionVersion", "UpdatedAt")
}

// RevokeSessions advances the account revision without changing SCS records.
func (s *Store) RevokeSessions(ctx context.Context, id string) error {
	return s.transaction(ctx, func(tx *models.Tx) error {
		u, err := s.lockUser(ctx, tx, id)
		if err != nil {
			return err
		}
		return bump(ctx, tx.Client(), &u)
	})
}

// SetDisabled is trusted administration. Both transitions revoke old sessions;
// enabling never restores previously issued authority.
func (s *Store) SetDisabled(ctx context.Context, id string, disabled bool) error {
	return s.transaction(ctx, func(tx *models.Tx) error {
		u, err := s.lockUser(ctx, tx, id)
		if err != nil {
			return err
		}
		if u.SessionVersion == math.MaxInt64 {
			return auth.ErrUnavailable
		}
		u.Status = "enabled"
		u.DisabledAt = nil
		if disabled {
			now := time.Now().UTC()
			u.Status = "disabled"
			u.DisabledAt = &now
		}
		u.SessionVersion++
		u.UpdatedAt = time.Now().UTC()
		return u.Update(ctx, tx.Client(), "Status", "DisabledAt", "SessionVersion", "UpdatedAt")
	})
}

// Profile reads only bounded persisted provider metadata, never application
// contact fields, groups, claims, tokens or credentials.
func (s *Store) Profile(ctx context.Context, k auth.Key) (auth.Profile, error) {
	if !validKey(k) {
		return auth.Profile{}, auth.ErrToken
	}
	i, err := keyQuery(s.client, k).Select("ID", "ProviderEmail", "ProviderEmailVerified", "DisplayName").First(ctx)
	if err != nil {
		return auth.Profile{}, s.failure(ctx, err)
	}
	return auth.Profile{Email: i.ProviderEmail, EmailVerified: i.ProviderEmailVerified, DisplayName: i.DisplayName}, nil
}

// CleanupAuthentications removes at most limit expired receipts. Schedule
// explicitly. Expired receipts fail closed independently of cleanup.
func (s *Store) CleanupAuthentications(ctx context.Context, limit int) (int64, error) {
	if limit < 1 || limit > 10000 {
		return 0, auth.ErrConfiguration
	}
	n, err := s.security.Cleanup(ctx, s.client, limit)
	return n, s.failure(ctx, err)
}
