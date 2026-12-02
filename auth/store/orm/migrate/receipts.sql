CREATE TABLE public.gomnium_auth_authentications (
 identity_id UUID NOT NULL REFERENCES public.gomnium_auth_identities(id) ON DELETE RESTRICT,
 authenticated_at BIGINT NOT NULL,
 user_id UUID NOT NULL REFERENCES public.gomnium_auth_users(id) ON DELETE RESTRICT,
 identity_revision BIGINT NOT NULL,
 session_version BIGINT NOT NULL,
 expires_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp() + INTERVAL '24 hours',
 PRIMARY KEY (identity_id,authenticated_at)
);
CREATE INDEX gomnium_auth_authentications_expiry ON public.gomnium_auth_authentications(expires_at);
