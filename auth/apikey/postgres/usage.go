package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/gomnium/gomnium/auth"
	"github.com/gomnium/gomnium/auth/apikey"
	pg "github.com/gomnium/gomnium/database/postgres"
	"github.com/gomnium/gomnium/router"
	"github.com/google/uuid"
)

// Admit verifies an API key on a server-selected route. A row lock serializes
// concurrent use and rotation across instances. Only admitted requests consume quota.
func (s *Store) Admit(ctx context.Context, token string, route router.Route) (auth.SessionRecord, error) {
	var record auth.SessionRecord
	if route.Access != router.Secure || route.Pattern == "" || route.Method == "" {
		return record, auth.ErrCredentials
	}
	digest, err := apikey.Digest(token)
	if err != nil {
		return record, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return record, pg.SafeError(err)
	}
	defer tx.Rollback()
	var user, identity uuid.UUID
	var limit, used int
	var start *time.Time
	var expiry *time.Time
	err = tx.QueryRowContext(ctx, `SELECT a.user_id,a.identity_id,a.per_minute,a.used,a.window_start,a.expires_at
	  FROM public.gomnium_auth_api_accounts a JOIN public.gomnium_auth_users u ON u.id=a.user_id
	  JOIN public.gomnium_auth_identities i ON i.id=a.identity_id AND i.user_id=u.id
	  WHERE a.digest=$1 AND u.status='enabled' AND i.active AND i.provider=$2 AND i.issuer=$3 AND i.subject=u.id::text
	  FOR UPDATE OF a`, digest[:], apikey.Provider, apikey.Issuer).Scan(&user, &identity, &limit, &used, &start, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		return record, auth.ErrCredentials
	}
	if err != nil {
		return record, pg.SafeError(err)
	}
	var now time.Time
	if err = tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return record, pg.SafeError(err)
	}
	if expiry != nil && !expiry.After(now) {
		return record, auth.ErrCredentials
	}
	now = now.UTC()
	window := now.Truncate(time.Minute)
	nextDay := start == nil || !start.UTC().Truncate(24*time.Hour).Equal(window.Truncate(24*time.Hour))
	if start == nil || !start.Equal(window) {
		used = 0
	}
	var limited int
	if used >= limit {
		limited = 1
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE public.gomnium_auth_api_accounts SET used=$2,window_start=$3,last_used_at=$4 WHERE user_id=$1", user, used+1, window, now)
		if err != nil {
			return record, pg.SafeError(err)
		}
		record, err = receipt(ctx, tx, user, identity, now)
		if err != nil {
			return auth.SessionRecord{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_api_usage AS m(user_id,day,method,pattern,route_name,requests,limited,last_called_at)
		VALUES($1,($2::timestamptz AT TIME ZONE 'UTC')::date,$3,$4,$5,1,$6,$2)
		ON CONFLICT(user_id,day,method,pattern) DO UPDATE SET requests=m.requests+1,limited=m.limited+EXCLUDED.limited,
		route_name=EXCLUDED.route_name,last_called_at=EXCLUDED.last_called_at`, user, now, route.Method, route.Pattern, route.Name, limited)
	if err != nil {
		return auth.SessionRecord{}, pg.SafeError(err)
	}
	if nextDay {
		if _, err = tx.ExecContext(ctx, "DELETE FROM public.gomnium_auth_api_usage WHERE user_id=$1 AND day < ($2::timestamptz AT TIME ZONE 'UTC')::date - 29", user, now); err != nil {
			return auth.SessionRecord{}, pg.SafeError(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return auth.SessionRecord{}, pg.SafeError(err)
	}
	if limited == 1 {
		remaining := window.Add(time.Minute).Sub(now)
		return auth.SessionRecord{}, apikey.Limited{RetryAfter: int((remaining + time.Second - 1) / time.Second)}
	}
	return record, nil
}

// Reuse one receipt per service identity. Revocation and rotation delete it under
// the same key lock. Resume and RBAC still validate current account/identity revisions.
func receipt(ctx context.Context, tx *sql.Tx, user, identity uuid.UUID, now time.Time) (auth.SessionRecord, error) {
	var stamp int64
	err := tx.QueryRowContext(ctx, `SELECT a.authenticated_at FROM public.gomnium_auth_authentications a
		JOIN public.gomnium_auth_users u ON u.id=a.user_id AND u.session_version=a.session_version
		JOIN public.gomnium_auth_identities i ON i.id=a.identity_id AND i.revision=a.identity_revision
		WHERE a.identity_id=$1 AND a.user_id=$2 AND a.expires_at>$3 AND u.status='enabled' AND i.active LIMIT 1`, identity, user, now).Scan(&stamp)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err = tx.ExecContext(ctx, "DELETE FROM public.gomnium_auth_authentications WHERE identity_id=$1", identity); err != nil {
			return auth.SessionRecord{}, pg.SafeError(err)
		}
		stamp = now.UnixNano()
		result, err := tx.ExecContext(ctx, `INSERT INTO public.gomnium_auth_authentications(identity_id,authenticated_at,user_id,identity_revision,session_version)
		    SELECT i.id,$3,u.id,i.revision,u.session_version FROM public.gomnium_auth_identities i
		    JOIN public.gomnium_auth_users u ON u.id=i.user_id WHERE i.id=$1 AND u.id=$2 AND u.status='enabled' AND i.active`, identity, user, stamp)
		if err != nil {
			return auth.SessionRecord{}, pg.SafeError(err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return auth.SessionRecord{}, pg.SafeError(err)
		}
		if n != 1 {
			return auth.SessionRecord{}, auth.ErrCredentials
		}
	} else if err != nil {
		return auth.SessionRecord{}, pg.SafeError(err)
	}
	return auth.SessionRecord{UserID: user.String(), Key: auth.Key{Provider: apikey.Provider, Issuer: apikey.Issuer, Subject: user.String()}, AuthenticatedAt: time.Unix(0, stamp).UTC()}, nil
}

const projection = `SELECT u.id,u.display_name,COALESCE((SELECT string_agg(r.name,', ' ORDER BY r.name)
	FROM public.gomnium_rbac_user_roles ur JOIN public.gomnium_rbac_roles r ON r.id=ur.role_id WHERE ur.user_id=u.id),''),
	CASE WHEN a.revoked_at IS NOT NULL THEN 'revoked' WHEN u.status='disabled' THEN 'disabled'
	WHEN a.expires_at<=clock_timestamp() THEN 'expired' ELSE 'active' END,
	a.expires_at,a.last_used_at,a.per_minute,CASE WHEN a.window_start=date_trunc('minute',clock_timestamp()) THEN a.used ELSE 0 END
	FROM public.gomnium_auth_api_accounts a JOIN public.gomnium_auth_users u ON u.id=a.user_id`

type scanner interface{ Scan(...any) error }

func scanAccount(row scanner) (apikey.Account, error) {
	var a apikey.Account
	err := row.Scan(&a.ID, &a.Name, &a.Role, &a.Status, &a.ExpiresAt, &a.LastUsedAt, &a.PerMinute, &a.Used)
	return a, err
}
func (s *Store) Report(ctx context.Context, actor auth.Principal, id uuid.UUID) (apikey.Report, error) {
	var out apikey.Report
	if err := s.allow(ctx, actor, apikey.ReadPermission); err != nil {
		return out, err
	}
	row, err := scanAccount(s.db.QueryRowContext(ctx, projection+" WHERE u.id=$1", id))
	if errors.Is(err, sql.ErrNoRows) {
		return out, apikey.ErrNotFound
	}
	if err != nil {
		return out, pg.SafeError(err)
	}
	out.Account = row
	out.Endpoints = []apikey.Endpoint{}
	rows, err := s.db.QueryContext(ctx, `SELECT method,pattern,(array_agg(route_name ORDER BY last_called_at DESC))[1],sum(requests),sum(limited),max(last_called_at)
		FROM public.gomnium_auth_api_usage WHERE user_id=$1 AND day >= (CURRENT_TIMESTAMP AT TIME ZONE 'UTC')::date-29
		GROUP BY method,pattern ORDER BY sum(requests) DESC,method,pattern`, id)
	if err != nil {
		return apikey.Report{}, pg.SafeError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e apikey.Endpoint
		if err = rows.Scan(&e.Method, &e.Pattern, &e.Name, &e.Requests, &e.Limited, &e.LastCalledAt); err != nil {
			return apikey.Report{}, pg.SafeError(err)
		}
		out.Endpoints = append(out.Endpoints, e)
	}
	return out, pg.SafeError(rows.Err())
}
func (s *Store) Roles(ctx context.Context, actor auth.Principal) ([]apikey.Role, error) {
	if err := s.manage(ctx, actor); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,name FROM public.gomnium_rbac_roles ORDER BY name,id")
	if err != nil {
		return nil, pg.SafeError(err)
	}
	defer rows.Close()
	roles := []apikey.Role{}
	for rows.Next() {
		var v apikey.Role
		if err = rows.Scan(&v.ID, &v.Name); err != nil {
			return nil, pg.SafeError(err)
		}
		roles = append(roles, v)
	}
	return roles, pg.SafeError(rows.Err())
}

// PruneUsage removes expired daily aggregates, including dormant service accounts.
func (s *Store) PruneUsage(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM public.gomnium_auth_api_usage WHERE day < (CURRENT_TIMESTAMP AT TIME ZONE 'UTC')::date-29`)
	return pg.SafeError(err)
}
