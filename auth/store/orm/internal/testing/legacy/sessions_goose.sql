-- +goose Up
CREATE TABLE public.gomnium_auth_sessions (
 token TEXT COLLATE "C" PRIMARY KEY CHECK (octet_length(token) BETWEEN 1 AND 256),
 data BYTEA NOT NULL CHECK (octet_length(data) <= 1048576),
 expiry TIMESTAMPTZ NOT NULL
);
CREATE INDEX gomnium_auth_sessions_expiry ON public.gomnium_auth_sessions(expiry);
-- +goose Down
-- Refuse to destroy any live session, including anonymous browser binding state.
LOCK TABLE public.gomnium_auth_sessions IN ACCESS EXCLUSIVE MODE;
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT 1 FROM public.gomnium_auth_sessions WHERE expiry > clock_timestamp()) THEN
  RAISE EXCEPTION 'session rollback requires no live sessions';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE public.gomnium_auth_sessions;
