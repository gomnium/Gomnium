package postgres

import (
	"context"
	"time"

	"github.com/gomnium/gomnium/auth"
)

// Commit metadata in the same statement as the SCS row. Token renewal and
// deletion therefore have exactly the same lifetime as the displayed session.
func (s *Store) commitActivity(token string, data []byte, expiry time.Time) error {
	_, values, err := s.activityCodec.Decode(data)
	if err != nil {
		return auth.ErrUnavailable
	}
	user, _ := values["auth_user"].(string)
	provider, _ := values["auth_provider"].(string)
	issuer, _ := values["auth_issuer"].(string)
	subject, _ := values["auth_subject"].(string)
	started, _ := values["auth_at"].(int64)
	browser, _ := values["auth_browser"].(string)
	_, err = s.db.Exec(`INSERT INTO public.gomnium_auth_sessions
		(token, data, expiry, account_id, identity_id, authenticated_ns, browser, last_seen_at)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,
		 (SELECT id FROM public.gomnium_auth_identities WHERE user_id = NULLIF($4,'')::uuid
		  AND provider=$5 AND issuer=$6 AND subject=$7),NULLIF($8::bigint,0),$9,statement_timestamp())
		ON CONFLICT (token) DO UPDATE SET data=EXCLUDED.data, expiry=EXCLUDED.expiry,
		account_id=EXCLUDED.account_id, identity_id=EXCLUDED.identity_id,
		authenticated_ns=EXCLUDED.authenticated_ns, browser=EXCLUDED.browser,
		last_seen_at=EXCLUDED.last_seen_at`, token, data, expiry, user, provider, issuer, subject, started, browser)
	return s.failure(context.Background(), err)
}
