// Package postgres stores service accounts, key limits and registered endpoint counts.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"io/fs"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	"github.com/gomnium/gomnium/auth/rbac"
	policy "github.com/gomnium/gomnium/auth/rbac/store/orm"
	"github.com/gomnium/gomnium/database/migrate"
	pg "github.com/gomnium/gomnium/database/postgres"
	"github.com/google/uuid"
)

//go:embed migrations/*.sql migrations/atlas.sum
var history embed.FS

func Migrations(db *sql.DB) (*migrate.Runner, error) {
	dir, err := fs.Sub(history, "migrations")
	if err != nil {
		return nil, err
	}
	return migrate.New(db, dir, "gomnium_api_keys_atlas_revisions", "gomnium_auth_api_accounts", "gomnium_auth_api_usage")
}

type Store struct {
	db         *sql.DB
	policy     *policy.Store
	authz      *rbac.Authorizer
	management string
}

func New(db *sql.DB, p *policy.Store, a *rbac.Authorizer, management string) (*Store, error) {
	if db == nil || p == nil || a == nil || rbac.ValidatePermission(management) != nil {
		return nil, auth.ErrConfiguration
	}
	return &Store{db, p, a, management}, nil
}
func (s *Store) allow(ctx context.Context, p auth.Principal, keys ...string) error {
	if !p.Valid() || p.Session().Key.Provider == apikey.Provider {
		return rbac.ErrDenied
	}
	yes, err := s.authz.CheckAll(ctx, p, keys...)
	if err != nil {
		return err
	}
	if !yes {
		return rbac.ErrDenied
	}
	return nil
}

// ManagementPermissions are the prerequisites for mutating service accounts.
func (s *Store) ManagementPermissions() []string {
	return []string{apikey.ManagePermission, s.management}
}
func (s *Store) manage(ctx context.Context, p auth.Principal) error {
	return s.allow(ctx, p, s.ManagementPermissions()...)
}

func (s *Store) Create(ctx context.Context, actor auth.Principal, input apikey.Create) (apikey.Issued, error) {
	if err := s.manage(ctx, actor); err != nil {
		return apikey.Issued{}, err
	}
	if !input.Valid() {
		return apikey.Issued{}, apikey.ErrInvalid
	}
	token, digest, err := apikey.Generate()
	if err != nil {
		return apikey.Issued{}, auth.ErrUnavailable
	}
	identity, err := uuid.NewRandom()
	if err != nil {
		return apikey.Issued{}, auth.ErrUnavailable
	}
	id, err := s.policy.ProvisionWithRole(ctx, actor, input.RoleID, func(tx policy.AccountWriter, user uuid.UUID) error {
		_, e := tx.ExecContext(ctx, "INSERT INTO public.gomnium_auth_users (id,display_name) VALUES ($1,$2)", user, input.Name)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO public.gomnium_auth_identities (id,user_id,provider,issuer,subject,display_name) VALUES ($1,$2,$3,$4,$5,$6)", identity, user, apikey.Provider, apikey.Issuer, user.String(), input.Name)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, "INSERT INTO public.gomnium_auth_api_accounts (user_id,identity_id,digest,per_minute,expires_at) VALUES ($1,$2,$3,$4,clock_timestamp()+NULLIF($5::integer,0)*INTERVAL '24 hours')", user, identity, digest[:], input.PerMinute, input.LifetimeDays)
		return e
	})
	if err != nil {
		return apikey.Issued{}, err
	}
	return apikey.Issued{ID: id, Token: token}, nil
}

func (s *Store) Limits(ctx context.Context, actor auth.Principal, id uuid.UUID, limits apikey.Limits) error {
	if err := s.manage(ctx, actor); err != nil {
		return err
	}
	if !limits.Valid() {
		return apikey.ErrInvalid
	}
	result, err := s.db.ExecContext(ctx, "UPDATE public.gomnium_auth_api_accounts SET per_minute=$2 WHERE user_id=$1", id, limits.PerMinute)
	return affected(result, err)
}
func affected(r sql.Result, err error) error {
	if err != nil {
		return pg.SafeError(err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return pg.SafeError(err)
	}
	if n == 0 {
		return apikey.ErrNotFound
	}
	return nil
}

func (s *Store) Rotate(ctx context.Context, actor auth.Principal, id uuid.UUID, days int) (apikey.Issued, error) {
	return s.RotateWithExpiry(ctx, actor, id, days, false)
}
func (s *Store) RotateWithExpiry(ctx context.Context, actor auth.Principal, id uuid.UUID, days int, never bool) (apikey.Issued, error) {
	if err := s.manage(ctx, actor); err != nil {
		return apikey.Issued{}, err
	}
	if !apikey.ValidLifetime(days, never) {
		return apikey.Issued{}, apikey.ErrInvalid
	}
	token, digest, err := apikey.Generate()
	if err != nil {
		return apikey.Issued{}, auth.ErrUnavailable
	}
	if err = s.replace(ctx, id, digest[:], days); err != nil {
		return apikey.Issued{}, err
	}
	return apikey.Issued{ID: id, Token: token}, nil
}

// Delete removes a provisioned service identity and its dependent data atomically.
func (s *Store) Delete(ctx context.Context, actor auth.Principal, id uuid.UUID) error {
	if err := s.manage(ctx, actor); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return pg.SafeError(err)
	}
	defer tx.Rollback()
	var identity uuid.UUID
	err = tx.QueryRowContext(ctx, "SELECT identity_id FROM public.gomnium_auth_api_accounts WHERE user_id=$1 FOR UPDATE", id).Scan(&identity)
	if errors.Is(err, sql.ErrNoRows) {
		return apikey.ErrNotFound
	}
	if err != nil {
		return pg.SafeError(err)
	}
	for _, statement := range []string{
		"DELETE FROM public.gomnium_auth_api_usage WHERE user_id=$1",
		"DELETE FROM public.gomnium_auth_authentications WHERE user_id=$1",
		"DELETE FROM public.gomnium_rbac_user_roles WHERE user_id=$1",
		"DELETE FROM public.gomnium_auth_api_accounts WHERE user_id=$1",
	} {
		if _, err = tx.ExecContext(ctx, statement, id); err != nil {
			return pg.SafeError(err)
		}
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM public.gomnium_auth_identities WHERE id=$1 AND user_id=$2 AND provider=$3 AND issuer=$4", identity, id, apikey.Provider, apikey.Issuer)
	if err = affected(result, err); err != nil {
		return err
	}
	result, err = tx.ExecContext(ctx, "DELETE FROM public.gomnium_auth_users WHERE id=$1", id)
	if err = affected(result, err); err != nil {
		return err
	}
	return pg.SafeError(tx.Commit())
}

func (s *Store) Revoke(ctx context.Context, actor auth.Principal, id uuid.UUID) error {
	if err := s.manage(ctx, actor); err != nil {
		return err
	}
	return s.replace(ctx, id, nil, 0)
}
func (s *Store) replace(ctx context.Context, id uuid.UUID, digest []byte, days int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return pg.SafeError(err)
	}
	defer tx.Rollback()
	var identity uuid.UUID
	err = tx.QueryRowContext(ctx, `UPDATE public.gomnium_auth_api_accounts SET digest=$2::bytea,
		revoked_at=CASE WHEN $2::bytea IS NULL THEN COALESCE(revoked_at,clock_timestamp()) END,
		expires_at=CASE WHEN $2::bytea IS NULL THEN expires_at ELSE clock_timestamp()+NULLIF($3::integer,0)*INTERVAL '24 hours' END
		WHERE user_id=$1 RETURNING identity_id`, id, digest, days).Scan(&identity)
	if errors.Is(err, sql.ErrNoRows) {
		return apikey.ErrNotFound
	}
	if err != nil {
		return pg.SafeError(err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM public.gomnium_auth_authentications WHERE identity_id=$1", identity); err != nil {
		return pg.SafeError(err)
	}
	return pg.SafeError(tx.Commit())
}

// CanManage projects exactly the rights enforced on issuance, rotation and limits.
func (s *Store) CanManage(ctx context.Context, p auth.Principal) (bool, error) {
	err := s.manage(ctx, p)
	if errors.Is(err, rbac.ErrDenied) {
		return false, nil
	}
	return err == nil, err
}
