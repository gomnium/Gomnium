package security

import (
	"context"
	"database/sql"
	"errors"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/internal/continuity"
	"github.com/gomnium/gomnium/auth/store/orm/models"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent/credential"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent/identity"
	"github.com/gomnium/gomnium/auth/store/orm/models/ent/user"
	pg "github.com/gomnium/gomnium/database/postgres"
	"github.com/google/uuid"
)

type postgres struct{}

// UpgradeHash retains the existing database compare-and-swap, in addition to
// account-first serialization. A changed hash can never be overwritten by a
// verifier that authenticated against an earlier value.
func (postgres) UpgradeHash(ctx context.Context, tx *models.Tx, id uuid.UUID, previous, replacement string) error {
	n, err := tx.Credential.Update().Where(credential.IDEQ(id), credential.PasswordHashEQ(previous)).SetPasswordHash(replacement).SetUpdatedAt(time.Now().UTC()).Save(ctx)
	if err == nil && n != 1 {
		return auth.ErrConflict
	}
	return err
}

func (postgres) SafeError(err error) error { return pg.SafeError(err) }

func (postgres) LockUser(ctx context.Context, tx *models.Tx, id uuid.UUID) error {
	_, err := tx.User.Query().Where(user.IDEQ(id)).Select(user.FieldID).ForUpdate().Only(ctx)
	return err
}

// PutIdentity is a native Ent conditional upsert, not ordinary CRUD. The unique
// triple arbitrates competing accounts atomically; only tombstones may change
// owner. A reactivation increments the retained revision to prevent ABA.
func (postgres) PutIdentity(ctx context.Context, tx *models.Tx, id uuid.UUID, c auth.Claims) error {
	_, err := tx.Identity.Create().SetUserID(id).SetProvider(c.Key.Provider).SetIssuer(c.Key.Issuer).SetSubject(c.Key.Subject).
		SetProviderEmail(c.Profile.Email).SetProviderEmailVerified(c.Profile.EmailVerified).SetDisplayName(c.Profile.DisplayName).
		OnConflict(entsql.ConflictColumns(identity.FieldProvider, identity.FieldIssuer, identity.FieldSubject), entsql.UpdateWhere(entsql.EQ(identity.FieldActive, false))).
		Update(func(u *ent.IdentityUpsert) {
			u.SetUserID(id).SetActive(true).AddRevision(1).SetProviderEmail(c.Profile.Email).SetProviderEmailVerified(c.Profile.EmailVerified).SetDisplayName(c.Profile.DisplayName).SetLinkedAt(time.Now().UTC()).ClearLastAuthenticatedAt()
		}).ID(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.ErrConflict
	}
	return err
}

// Record preserves the deployed (identity_id, authenticated_at) primary key and
// copies authoritative revisions in one statement in the already locked ORM Tx.
func (postgres) Record(ctx context.Context, tx *models.Tx, id string, k auth.Key, at time.Time) error {
	r, err := tx.Client().ExecContext(ctx, `INSERT INTO public.gomnium_auth_authentications(identity_id,authenticated_at,user_id,identity_revision,session_version)
 SELECT i.id,$5,u.id,i.revision,u.session_version FROM public.gomnium_auth_identities i JOIN public.gomnium_auth_users u ON u.id=i.user_id WHERE u.id=$1 AND i.provider=$2 AND i.issuer=$3 AND i.subject=$4 AND i.active
 ON CONFLICT DO NOTHING`, id, k.Provider, k.Issuer, k.Subject, at.UnixNano())
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n != 1 {
		return auth.ErrCredentials
	}
	return err
}

// Validate requires the caller to hold the account lock first. Receipt time is
// an exact nonce, not a substitute for identity/account revision continuity.
func (postgres) Validate(ctx context.Context, tx *models.Tx, a auth.SessionRecord) error {
	return continuity.Validate(ctx, tx.Client(), a)
}

// Cleanup is an independent bounded atomic statement, never part of an account
// operation. The database clock is authoritative even if cleanup is not scheduled.
func (postgres) Cleanup(ctx context.Context, c *models.Client, limit int) (int64, error) {
	r, err := c.ExecContext(ctx, `DELETE FROM public.gomnium_auth_authentications WHERE (identity_id,authenticated_at) IN (SELECT identity_id,authenticated_at FROM public.gomnium_auth_authentications WHERE expires_at<=clock_timestamp() LIMIT $1 FOR UPDATE SKIP LOCKED)`, limit)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}
