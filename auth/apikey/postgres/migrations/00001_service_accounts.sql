CREATE TABLE public.gomnium_auth_api_accounts (
  user_id uuid PRIMARY KEY REFERENCES public.gomnium_auth_users(id),
  identity_id uuid NOT NULL UNIQUE REFERENCES public.gomnium_auth_identities(id),
  digest bytea UNIQUE CHECK (octet_length(digest)=32),
  per_minute integer NOT NULL CHECK (per_minute BETWEEN 1 AND 10000),
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  last_used_at timestamptz,
  window_start timestamptz,
  used integer NOT NULL DEFAULT 0 CHECK (used >= 0),
  CHECK ((digest IS NULL) = (revoked_at IS NOT NULL))
);
CREATE TABLE public.gomnium_auth_api_usage (
  user_id uuid NOT NULL REFERENCES public.gomnium_auth_api_accounts(user_id),
  day date NOT NULL,
  method text NOT NULL,
  pattern text NOT NULL,
  route_name text NOT NULL,
  requests bigint NOT NULL CHECK (requests > 0),
  limited bigint NOT NULL CHECK (limited BETWEEN 0 AND requests),
  last_called_at timestamptz NOT NULL,
  PRIMARY KEY (user_id, day, method, pattern)
);
CREATE INDEX gomnium_auth_api_usage_retention ON public.gomnium_auth_api_usage(day);
