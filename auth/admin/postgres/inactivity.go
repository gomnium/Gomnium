package postgres

import (
	"context"
	"database/sql"
	"embed"
	"io/fs"
	"strings"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/admin"
	"github.com/gomnium/gomnium/database/migrate"
	pg "github.com/gomnium/gomnium/database/postgres"
	"github.com/google/uuid"
)

//go:embed migrations/*.sql migrations/atlas.sum
var migrations embed.FS

func Migrations(db *sql.DB) (*migrate.Runner, error) {
	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	return migrate.New(db, dir, "gomnium_auth_admin_atlas_revisions", "gomnium_auth_admin_policy", "gomnium_auth_admin_activity")
}

func (d *Directory) Policy(ctx context.Context) (admin.InactivityPolicy, error) {
	var p admin.InactivityPolicy
	p.DefaultDays = d.defaultDays
	err := d.db.QueryRowContext(ctx, "SELECT CASE WHEN has_override THEN inactive_days ELSE $1::integer END,has_override,COALESCE(protected_account::text,'') FROM public.gomnium_auth_admin_policy WHERE singleton", d.defaultDays).Scan(&p.Days, &p.Overridden, &p.ProtectedAccount)
	return p, pg.SafeError(err)
}
func (d *Directory) ResetPolicy(ctx context.Context) error {
	_, err := d.db.ExecContext(ctx, "UPDATE public.gomnium_auth_admin_policy SET inactive_days=0, protected_account=NULL, has_override=false WHERE singleton")
	return pg.SafeError(err)
}
func (d *Directory) SavePolicy(ctx context.Context, days int, actor uuid.UUID) error {
	_, err := d.db.ExecContext(ctx, `UPDATE public.gomnium_auth_admin_policy SET has_override=true,inactive_days=$1,protected_account=CASE WHEN $1=0 THEN NULL ELSE $2::uuid END WHERE singleton`, days, actor)
	return pg.SafeError(err)
}

const stale = humanAccount + ` AND u.status='enabled' AND (CASE WHEN p.has_override THEN u.id<>p.protected_account ELSE NOT EXISTS (
 WITH RECURSIVE roles(id) AS (
 SELECT role_id FROM public.gomnium_rbac_user_roles WHERE user_id=u.id UNION
 SELECT r.parent_id FROM public.gomnium_rbac_roles r JOIN roles ON roles.id=r.id WHERE r.parent_id IS NOT NULL)
 SELECT 1 FROM roles JOIN public.gomnium_rbac_role_permissions g ON g.role_id=roles.id
 JOIN public.gomnium_rbac_permissions perm ON perm.id=g.permission_id WHERE perm.key='accounts:inactivity') END) AND GREATEST(u.created_at,
 (SELECT max(last_authenticated_at) FROM public.gomnium_auth_identities WHERE user_id=u.id),
 (SELECT greatest(reenabled_at,refreshed_at) FROM public.gomnium_auth_admin_activity WHERE user_id=u.id))
 <= CURRENT_TIMESTAMP - $1::integer * INTERVAL '24 hours'`

func (d *Directory) DisableInactive(ctx context.Context) ([]uuid.UUID, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, pg.SafeError(err)
	}
	defer tx.Rollback()
	var days int
	err = tx.QueryRowContext(ctx, `SELECT CASE WHEN has_override THEN inactive_days ELSE $1::integer END FROM public.gomnium_auth_admin_policy WHERE singleton FOR SHARE`, d.defaultDays).Scan(&days)
	if err != nil || days == 0 {
		return nil, pg.SafeError(err)
	}
	const policy = " FROM public.gomnium_auth_admin_policy p WHERE p.singleton AND "
	rows, err := tx.QueryContext(ctx, `SELECT u.id FROM public.gomnium_auth_users u,public.gomnium_auth_admin_policy p WHERE p.singleton AND `+stale+` ORDER BY u.id LIMIT 200 FOR UPDATE OF u SKIP LOCKED`, days)
	if err != nil {
		return nil, pg.SafeError(err)
	}
	candidates, err := accountIDs(rows)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	ids := make([]string, len(candidates))
	for i, id := range candidates {
		ids[i] = id.String()
	}
	// A fresh read-committed statement after the account locks observes a concurrent login or renewal.
	rows, err = tx.QueryContext(ctx, `UPDATE public.gomnium_auth_users u SET status='disabled',disabled_at=statement_timestamp(),updated_at=statement_timestamp(),session_version=u.session_version+1`+policy+stale+` AND u.id=ANY(string_to_array($2,',')::uuid[]) RETURNING u.id`, days, strings.Join(ids, ","))
	if err != nil {
		return nil, pg.SafeError(err)
	}
	disabled, err := accountIDs(rows)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, pg.SafeError(err)
	}
	return disabled, nil
}
func accountIDs(rows *sql.Rows) ([]uuid.UUID, error) {
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, pg.SafeError(err)
		}
		ids = append(ids, id)
	}
	return ids, pg.SafeError(rows.Err())
}

// RecordRefresh is called by a host after a successful trusted token renewal.
// The account lock serializes renewals with the inactivity worker and revocation.
func (d *Directory) RecordRefresh(ctx context.Context, p auth.Principal) error {
	if !p.Valid() {
		return auth.ErrCredentials
	}
	r := p.Session()
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return pg.SafeError(err)
	}
	defer tx.Rollback()
	var version int64
	if err = tx.QueryRowContext(ctx, `SELECT session_version FROM public.gomnium_auth_users WHERE id=$1 AND status='enabled' FOR UPDATE`, r.UserID).Scan(&version); err != nil {
		if err == sql.ErrNoRows {
			return auth.ErrCredentials
		}
		return pg.SafeError(err)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_admin_activity(user_id,refreshed_at)
 SELECT a.user_id,statement_timestamp() FROM public.gomnium_auth_authentications a JOIN public.gomnium_auth_identities i ON i.id=a.identity_id AND i.user_id=a.user_id AND i.active AND i.revision=a.identity_revision
 WHERE a.user_id=$1 AND a.session_version=$2 AND a.authenticated_at=$3 AND a.expires_at>CURRENT_TIMESTAMP AND i.provider=$4 AND i.issuer=$5 AND i.subject=$6
 ON CONFLICT(user_id) DO UPDATE SET refreshed_at=EXCLUDED.refreshed_at`, r.UserID, version, r.AuthenticatedAt.UnixNano(), r.Key.Provider, r.Key.Issuer, r.Key.Subject)
	if err != nil {
		return pg.SafeError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return pg.SafeError(err)
	}
	if n != 1 {
		return auth.ErrCredentials
	}
	return pg.SafeError(tx.Commit())
}
