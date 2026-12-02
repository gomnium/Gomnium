// Package continuity shares Auth's PostgreSQL receipt validation across stores.
// Callers must hold the Auth account lock in their actual transaction. It owns
// no pool or transaction and does not query provider profiles or credentials.
package continuity

import (
	"context"
	"database/sql"
	"github.com/gomnium/gomnium/auth"
)

// Querier is the native Ent sql/execquery transaction capability.
type Querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Validate verifies exact account/identity revision and unexpired receipt
// continuity. The caller separately verifies the locked account remains enabled.
func Validate(ctx context.Context, db Querier, a auth.SessionRecord) error {
	rows, err := db.QueryContext(ctx, `SELECT EXISTS(SELECT 1 FROM public.gomnium_auth_authentications a
 JOIN public.gomnium_auth_identities i ON i.id=a.identity_id JOIN public.gomnium_auth_users u ON u.id=a.user_id
 WHERE a.user_id=$1 AND i.user_id=u.id AND i.provider=$2 AND i.issuer=$3 AND i.subject=$4 AND i.active
 AND a.authenticated_at=$5 AND a.identity_revision=i.revision AND a.session_version=u.session_version AND a.expires_at>clock_timestamp())`, a.UserID, a.Key.Provider, a.Key.Issuer, a.Key.Subject, a.AuthenticatedAt.UnixNano())
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return auth.ErrCredentials
	}
	var valid bool
	if err := rows.Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return auth.ErrCredentials
	}
	return rows.Err()
}
