CREATE TABLE public.gomnium_auth_sessions (
 token TEXT COLLATE "C" PRIMARY KEY CHECK (octet_length(token) BETWEEN 1 AND 256),
 data BYTEA NOT NULL CHECK (octet_length(data) <= 1048576),
 expiry TIMESTAMPTZ NOT NULL
);
CREATE INDEX gomnium_auth_sessions_expiry ON public.gomnium_auth_sessions(expiry);
