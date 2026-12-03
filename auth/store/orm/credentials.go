package orm

import (
	"context"
	"errors"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	query "github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
)

func validHash(hash string) bool {
	if len(hash) > 512 {
		return false
	}
	p, _, _, err := argon2id.DecodeHash(hash)
	return err == nil && p.Memory >= 19*1024 && p.Memory <= 256*1024 && p.Iterations >= 2 && p.Iterations <= 6 && p.Parallelism >= 1 && p.Parallelism <= 4 && p.SaltLength >= 16 && p.SaltLength <= 64 && p.KeyLength >= 16 && p.KeyLength <= 64
}

// Credential resolves one exact login; only trusted Local verification gets hashes.
func (s *Store) Credential(ctx context.Context, login string) (auth.User, string, error) {
	u, h, _, err := s.VersionedCredential(ctx, login)
	return u, h, err
}

// VersionedCredential loads the owner through ORM relationships and returns the
// opaque revision used by Sync to reject a password replacement during verification.
func (s *Store) VersionedCredential(ctx context.Context, login string) (auth.User, string, string, error) {
	if !validLogin(login) {
		return auth.User{}, "", "", auth.ErrUnknownIdentity
	}
	v, err := s.client.QueryCredential().Where(query.Eq("LoginIdentifier", login), query.Has("User", query.Has("Identities", query.Eq("Provider", "local"), query.Eq("Issuer", "local"), query.Eq("Active", true)))).With(query.With("User")).First(ctx)
	if err != nil {
		return auth.User{}, "", "", s.failure(ctx, err)
	}
	if v.User == nil {
		return auth.User{}, "", "", auth.ErrUnavailable
	}
	return userValue(*v.User), v.PasswordHash, v.Revision.String(), nil
}

// CreateLocal atomically creates the account, shared-key credential and identity.
// It accepts an already encoded bounded Argon2id hash; no password hashing or
// automatic provisioning occurs inside this trusted persistence operation.
func (s *Store) CreateLocal(ctx context.Context, login, hash string) (auth.User, error) {
	if !validLogin(login) || !validHash(hash) {
		return auth.User{}, auth.ErrConfiguration
	}
	u := models.User{ID: uuid.New()}
	err := s.transaction(ctx, func(tx *models.Tx) error {
		if err := u.Create(ctx, tx.Client()); err != nil {
			return err
		}
		if err := saveLocal(ctx, tx.Client(), u.ID, login, hash); err != nil {
			return err
		}
		return s.security.PutIdentity(ctx, tx, u.ID, auth.Claims{Key: auth.Key{Provider: "local", Issuer: "local", Subject: u.ID.String()}})
	})
	if err != nil {
		return auth.User{}, err
	}
	return userValue(u), nil
}

// saveLocal requires either a newly inserted account or its row lock. All store
// implementations modifying these rows acquire that same account lock first.
// A facade read/write here therefore shares the original replacement serialization.
func saveLocal(ctx context.Context, client *models.Client, id uuid.UUID, login, hash string) error {
	v, err := client.QueryCredential().Where(query.Eq("ID", id)).Select("ID").First(ctx)
	if errors.Is(err, query.ErrNotFound) {
		v = models.Credential{ID: id, LoginIdentifier: login, PasswordHash: hash, Revision: uuid.New()}
		return v.Create(ctx, client)
	}
	if err != nil {
		return err
	}
	v.LoginIdentifier = login
	v.PasswordHash = hash
	v.Revision = uuid.New()
	v.PasswordUpdatedAt = time.Now().UTC()
	v.UpdatedAt = v.PasswordUpdatedAt
	return v.Update(ctx, client, "LoginIdentifier", "PasswordHash", "Revision", "PasswordUpdatedAt", "UpdatedAt")
}

// SetLocal attaches/replaces the actor's credential in one locked ORM transaction.
// Password changes rotate credential revision and revoke all prior account sessions.
func (s *Store) SetLocal(ctx context.Context, a auth.SessionRecord, login, hash string) error {
	if !validLogin(login) || !validHash(hash) {
		return auth.ErrConfiguration
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		u, err := s.actor(ctx, tx, a)
		if err != nil {
			return err
		}
		client := tx.Client()
		if err = saveLocal(ctx, client, u.ID, login, hash); err != nil {
			return err
		}
		active, err := client.QueryIdentity().Select("ID").Where(query.Eq("UserID", u.ID), query.Eq("Provider", "local"), query.Eq("Active", true)).Exists(ctx)
		if err != nil {
			return err
		}
		if !active {
			if err = s.security.PutIdentity(ctx, tx, u.ID, auth.Claims{Key: auth.Key{Provider: "local", Issuer: "local", Subject: a.UserID}}); err != nil {
				return err
			}
		}
		return bump(ctx, client, &u)
	})
}

// UpgradeHash conditionally rehashes the SAME verified password, retaining the
// credential revision and sessions. Password changes must use SetLocal.
func (s *Store) UpgradeHash(ctx context.Context, id, previous, replacement string) error {
	if !validHash(previous) || !validHash(replacement) {
		return auth.ErrConfiguration
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		u, err := s.lockUser(ctx, tx, id)
		if err = enabled(u, err); err != nil {
			return err
		}
		return s.security.UpgradeHash(ctx, tx, u.ID, previous, replacement)
	})
}

// UpdateLocalProfile edits application contact details for an exclusively native account.
// Identity ownership and edits are serialized with linking and provider synchronization.
func (s *Store) UpdateLocalProfile(ctx context.Context, id, name, email string) error {
	claims := auth.Claims{Key: auth.Key{Provider: "local", Issuer: "local", Subject: id}, Profile: auth.Profile{DisplayName: name, Email: email}}
	if claims.Validate() != nil {
		return auth.ErrConfiguration
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		user, err := s.lockUser(ctx, tx, id)
		if err != nil {
			return err
		}
		client := tx.Client()
		_, err = activeLocalLogin(ctx, client, user.ID)
		if err != nil {
			return err
		}
		external, err := client.QueryIdentity().Where(query.Eq("UserID", user.ID), query.Eq("Active", true), query.Ne("Provider", "local")).Exists(ctx)
		if err != nil {
			return err
		}
		if external {
			return auth.ErrConflict
		}
		user.DisplayName, user.ContactEmail, user.UpdatedAt = name, email, time.Now().UTC()
		return user.Update(ctx, client, "DisplayName", "ContactEmail", "UpdatedAt")
	})
}

// ResetLocalPassword replaces an existing local credential without linking a new identity.
// The credential revision and the account's session version advance in the same transaction.
func (s *Store) ResetLocalPassword(ctx context.Context, id, hash string) error {
	if !validHash(hash) {
		return auth.ErrConfiguration
	}
	return s.transaction(ctx, func(tx *models.Tx) error {
		user, err := s.lockUser(ctx, tx, id)
		if err != nil {
			return err
		}
		client := tx.Client()
		login, err := activeLocalLogin(ctx, client, user.ID)
		if err != nil {
			return err
		}
		if err = saveLocal(ctx, client, user.ID, login, hash); err != nil {
			return err
		}
		return bump(ctx, client, &user)
	})
}
func activeLocalLogin(ctx context.Context, client *models.Client, id uuid.UUID) (string, error) {
	c, err := client.QueryCredential().Select("LoginIdentifier").Where(query.Eq("ID", id), query.Has("User", query.Has("Identities", query.Eq("Provider", "local"), query.Eq("Issuer", "local"), query.Eq("Active", true)))).First(ctx)
	if errors.Is(err, query.ErrNotFound) {
		return "", auth.ErrConflict
	}
	return c.LoginIdentifier, err
}
