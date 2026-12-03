ALTER TABLE public.gomnium_auth_sessions
 ADD COLUMN account_id uuid,
 ADD COLUMN identity_id uuid,
 ADD COLUMN authenticated_ns bigint,
 ADD COLUMN browser text NOT NULL DEFAULT '',
 ADD COLUMN last_seen_at timestamptz;
CREATE INDEX gomnium_auth_sessions_account_expiry ON public.gomnium_auth_sessions(account_id, expiry) WHERE account_id IS NOT NULL;
