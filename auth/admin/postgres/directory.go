// Package postgres projects a read-only account directory from Gomnium's Auth
// and indexed SCS stores. It never loads an encoded session or password hash.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/admin"
	pg "github.com/gomnium/gomnium/database/postgres"
	"github.com/google/uuid"
)

type Directory struct {
	db          *sql.DB
	defaultDays int
}

func New(db *sql.DB) (*Directory, error) {
	return NewWithInactivityDefault(db, 0)
}
func NewWithInactivityDefault(db *sql.DB, days int) (*Directory, error) {
	if db == nil || days < 0 || days > 3650 {
		return nil, auth.ErrConfiguration
	}
	return &Directory{db: db, defaultDays: days}, nil
}

// Both queries use the Auth receipt's validity and the actual browser row's
// expiration. Receipts from non-browser logins never count as sessions.
const activeSessions = `
 FROM public.gomnium_auth_sessions s
 JOIN public.gomnium_auth_authentications a ON a.identity_id=s.identity_id
  AND a.authenticated_at=s.authenticated_ns AND a.user_id=s.account_id
 JOIN public.gomnium_auth_users owner ON owner.id=a.user_id AND owner.status='enabled'
  AND owner.session_version=a.session_version
 JOIN public.gomnium_auth_identities i ON i.id=a.identity_id AND i.user_id=owner.id
  AND i.active AND i.revision=a.identity_revision
 WHERE s.expiry>CURRENT_TIMESTAMP AND a.expires_at>CURRENT_TIMESTAMP`

// Automated service identities have key expiry and usage in the API-key directory.
const humanAccount = `NOT EXISTS(SELECT 1 FROM public.gomnium_auth_identities machine WHERE machine.user_id=u.id AND machine.provider='api-key' AND machine.issuer='gomnium')`
const accountSource = `
 FROM public.gomnium_auth_users u
 LEFT JOIN public.gomnium_auth_local_credentials c ON c.user_id=u.id`
const providerName = `(SELECT NULLIF(i.display_name,'') FROM public.gomnium_auth_identities i WHERE i.user_id=u.id AND i.active AND i.display_name<>'' ORDER BY i.last_authenticated_at DESC NULLS LAST,i.id LIMIT 1)`
const nameExpr = `COALESCE(NULLIF(u.display_name,''),` + providerName + `,c.login_identifier,u.id::text)`
const accountColumns = `u.id, ` + nameExpr + `, COALESCE(c.login_identifier,''),u.status,u.created_at,
 (SELECT max(last_authenticated_at) FROM public.gomnium_auth_identities WHERE user_id=u.id),
 (SELECT count(*)` + activeSessions + ` AND s.account_id=u.id)`

func scanAccount(row interface{ Scan(...any) error }) (admin.Account, error) {
	var a admin.Account
	err := row.Scan(&a.ID, &a.Name, &a.Login, &a.Status, &a.CreatedAt, &a.LastAuthenticatedAt, &a.ActiveSessions)
	return a, err
}

func (d *Directory) snapshot(ctx context.Context) (*sql.Tx, error) {
	return d.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

func (d *Directory) Summary(ctx context.Context) (admin.Summary, error) {
	var p admin.Summary
	err := d.db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE status='enabled'),count(*) FILTER(WHERE status='disabled'),
 EXISTS(SELECT 1 FROM public.gomnium_auth_sessions WHERE last_seen_at IS NULL AND expiry>CURRENT_TIMESTAMP)
 FROM public.gomnium_auth_users u WHERE `+humanAccount).Scan(&p.Totals.All, &p.Totals.Enabled, &p.Totals.Disabled, &p.UnindexedSessions)
	return p, pg.SafeError(err)
}

func (d *Directory) Detail(ctx context.Context, id uuid.UUID) (admin.Detail, error) {
	tx, err := d.snapshot(ctx)
	if err != nil {
		return admin.Detail{}, pg.SafeError(err)
	}
	defer tx.Rollback()
	a, err := scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+accountSource+" WHERE u.id=$1 AND "+humanAccount, id))
	if errors.Is(err, sql.ErrNoRows) {
		return admin.Detail{}, auth.ErrUnknownIdentity
	}
	if err != nil {
		return admin.Detail{}, pg.SafeError(err)
	}
	out := admin.Detail{Account: a, Sessions: []admin.BrowserSession{}}
	if err = tx.QueryRowContext(ctx, `SELECT display_name,contact_email FROM public.gomnium_auth_users WHERE id=$1`, id).Scan(&out.Profile.Name, &out.Profile.Email); err != nil {
		return admin.Detail{}, pg.SafeError(err)
	}
	providers, err := tx.QueryContext(ctx, `SELECT provider,display_name,provider_email FROM public.gomnium_auth_identities WHERE user_id=$1 AND active ORDER BY provider,id`, id)
	if err != nil {
		return admin.Detail{}, pg.SafeError(err)
	}
	external := false
	out.Providers = []admin.ProviderProfile{}
	for providers.Next() {
		var item admin.ProviderProfile
		if err = providers.Scan(&item.Provider, &item.Name, &item.Email); err != nil {
			providers.Close()
			return admin.Detail{}, pg.SafeError(err)
		}
		out.Providers = append(out.Providers, item)
		if item.Provider == "local" {
			out.LocalPassword = a.Login != ""
		} else {
			external = true
		}
	}
	if err = providers.Err(); err != nil {
		providers.Close()
		return admin.Detail{}, pg.SafeError(err)
	}
	providers.Close()
	out.EditableProfile = out.LocalPassword && !external
	rows, err := tx.QueryContext(ctx, `SELECT s.browser,s.authenticated_ns,s.last_seen_at,least(s.expiry,a.expires_at)`+activeSessions+` AND s.account_id=$1 ORDER BY s.last_seen_at DESC,s.authenticated_ns DESC LIMIT 100`, id)
	if err != nil {
		return admin.Detail{}, pg.SafeError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var session admin.BrowserSession
		var ns int64
		if err := rows.Scan(&session.Browser, &ns, &session.LastSeenAt, &session.ExpiresAt); err != nil {
			return admin.Detail{}, pg.SafeError(err)
		}
		session.SignedInAt = time.Unix(0, ns).UTC()
		out.Sessions = append(out.Sessions, session)
	}
	if err := rows.Err(); err != nil {
		return admin.Detail{}, pg.SafeError(err)
	}
	if err := tx.Commit(); err != nil {
		return admin.Detail{}, pg.SafeError(err)
	}
	return out, nil
}
