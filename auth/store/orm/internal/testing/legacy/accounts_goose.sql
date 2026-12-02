-- +goose Up
CREATE TABLE public.gomnium_auth_users (
 id UUID PRIMARY KEY,
 status TEXT NOT NULL DEFAULT 'enabled' CHECK (status IN ('enabled','disabled')),
 display_name TEXT NOT NULL DEFAULT '' CHECK (octet_length(display_name) <= 2048),
 contact_email TEXT NOT NULL DEFAULT '' CHECK (octet_length(contact_email) <= 254),
 session_version BIGINT NOT NULL DEFAULT 1 CHECK (session_version > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 disabled_at TIMESTAMPTZ
);
CREATE TABLE public.gomnium_auth_identities (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES public.gomnium_auth_users(id) ON DELETE RESTRICT,
 provider TEXT COLLATE "C" NOT NULL CHECK (provider ~ '^[a-z0-9][a-z0-9._-]*$' AND octet_length(provider) <= 64),
 issuer TEXT COLLATE "C" NOT NULL CHECK (octet_length(issuer) BETWEEN 1 AND 2048),
 subject TEXT COLLATE "C" NOT NULL CHECK (octet_length(subject) BETWEEN 1 AND 512),
 active BOOLEAN NOT NULL DEFAULT true,
 revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
 provider_email TEXT NOT NULL DEFAULT '' CHECK (octet_length(provider_email) <= 254),
 provider_email_verified BOOLEAN NOT NULL DEFAULT false CHECK (NOT provider_email_verified OR provider_email <> ''),
 display_name TEXT NOT NULL DEFAULT '' CHECK (octet_length(display_name) <= 2048),
 linked_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 last_authenticated_at TIMESTAMPTZ,
 UNIQUE (provider,issuer,subject),
 CHECK (provider <> 'local' OR (issuer = 'local' AND subject = user_id::text))
);
CREATE INDEX gomnium_auth_identities_owner ON public.gomnium_auth_identities(user_id) WHERE active;
-- One exact case-sensitive identifier per local user. No email normalization.
CREATE TABLE public.gomnium_auth_local_credentials (
 user_id UUID PRIMARY KEY REFERENCES public.gomnium_auth_users(id) ON DELETE RESTRICT,
 login_identifier TEXT COLLATE "C" NOT NULL UNIQUE CHECK (octet_length(login_identifier) BETWEEN 1 AND 512),
 password_hash TEXT NOT NULL CHECK (octet_length(password_hash) BETWEEN 1 AND 512),
 revision UUID NOT NULL,
 password_updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
-- Successful Sync receipts map the unchanged Auth SessionRecord to revisions.
-- Retaining identity tombstones prevents unlink/relink/owner-reassignment ABA.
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

-- +goose Down
-- Rollback is safe only for a never-used installation. Never destroy accounts.
LOCK TABLE public.gomnium_auth_users,public.gomnium_auth_identities,public.gomnium_auth_local_credentials,public.gomnium_auth_authentications IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM public.gomnium_auth_users) OR EXISTS (SELECT 1 FROM public.gomnium_auth_identities) THEN
  RAISE EXCEPTION 'account schema rollback requires an empty installation';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE public.gomnium_auth_authentications;
DROP TABLE public.gomnium_auth_local_credentials;
DROP TABLE public.gomnium_auth_identities;
DROP TABLE public.gomnium_auth_users;
