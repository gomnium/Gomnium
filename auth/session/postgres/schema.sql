CREATE TABLE public.gomnium_auth_sessions (
 token TEXT COLLATE "C" PRIMARY KEY CHECK (octet_length(token) BETWEEN 1 AND 256),
 data BYTEA NOT NULL CHECK (octet_length(data) <= 1048576),
 expiry TIMESTAMPTZ NOT NULL,
 account_id uuid,
 identity_id uuid,
 authenticated_ns bigint,
 browser text NOT NULL DEFAULT '',
 last_seen_at timestamptz
);
CREATE INDEX gomnium_auth_sessions_expiry ON public.gomnium_auth_sessions(expiry);
CREATE INDEX gomnium_auth_sessions_account_expiry ON public.gomnium_auth_sessions(account_id, expiry) WHERE account_id IS NOT NULL;
