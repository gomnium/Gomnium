# Persistent PostgreSQL Sessions

`github.com/gomnium/gomnium/auth/session/postgres` adapts the established
`github.com/alexedwards/scs/postgresstore` to the existing Gomnium SCS integration.
The application supplies and owns a Database/pgx `*sql.DB`. No table is created
at import, New or session-manager construction.

## New and SCS configuration

```go
persistent, err := sessionpostgres.New(sessionpostgres.Options{DB: db})
if err != nil { return err }
raw := scs.New()
raw.Store = persistent
browser, err := session.New(session.Options{
    Manager: raw,
    Origin: "https://app.example",
})
if err != nil { return err }
// Wrap the Router handler once:
handler = browser.Middleware(handler)
```

See the complete [runnable example](../../README.md#runnable-postgresql-auth-example). A nil Options.DB pool is
rejected. Optional Options.Logger accepts a native *slog.Logger and receives fixed
session_store_failed reason codes; no raw errors, tokens or session data are logged. Each New/SCS manager is independent; managers using the same database
read the same session records. The creator retains database Close ownership.
The wrapper starts no workers; upstream cleanup and unsanitized background error
logging are disabled. Upstream v0.0.0-20251002162104-209de6e426de is MIT licensed.

Apply `Migrations(db).Up(ctx)` explicitly before serving. Session schema/version
history is separate from accounts, so anonymous SCS/browser sessions do not need
UserStore or an identity-provider implementation. Table creation privileges are
not needed at runtime.

| Option | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| DB | *sql.DB | required | application-owned pool; nil rejected |
| Logger | *slog.Logger | nil | optional fixed reason codes; no raw errors/tokens/data |

## Find, Commit, Delete and Cleanup

SCS owns token generation, serialization, renewal and expiry. Find returns absent
for expired/missing records; Commit performs upstream atomic token upsert; Delete
is idempotent. The fixed table name cannot be supplied by a request. Error messages
are sanitized with PostgreSQL SafeError. The wrapper intentionally does not expose
upstream All, which returns all tokens and session data.

`Cleanup(ctx, limit) (int64, error)` removes a bounded batch (1..10000) of expired
records with SKIP LOCKED. Schedule it explicitly through an application worker,
Scheduler or deployment job. Expired records are unreadable without cleanup.
No cron engine, background logger or resource ownership is added.

Upstream persistence operations do not accept request contexts. Configure finite
connect and statement timeouts on the supplied pool; cancellation of the HTTP
request alone does not stop these calls. Cleanup accepts a context. This explicit
limit is preferable to claiming context propagation that upstream does not offer.

The schema is token TEXT primary key, data BYTEA (up to 1 MiB) and TIMESTAMPTZ
expiry, with an expiration index. The existing Gomnium session adapter enables
`HashTokenInStore`; direct use of raw SCS must configure hashing explicitly.
Session data contains internal user/key/time references and browser binding,
not provider access/ID/refresh tokens. Protect database access and backups.

## Security, logout and revocation

Existing session policy remains: production Secure/HttpOnly `__Host-` cookies,
SameSite Lax, login token/binding rotation, exact unsafe-method Origin checks,
explicit Public `session.NoStore`, and trusted Auth Router guard state. A database
adapter does not weaken browser protection. Local HTTP requires explicit literal
localhost development configuration.

SCS is last-write-wins. A request loaded before logout can later save and recreate
a deleted token. Token deletion is not global account revocation. Call UserStore
`RevokeSessions` explicitly for account-wide invalidation; receipt/version checks
reject old records on later Secure requests even if SCS recreates them. Password
changes and status changes also advance account revision. No mechanism cancels
already-authorized handlers or promises strict immediate revocation.

The example chooses account-wide logout: first RevokeSessions, then SCS Destroy.
Applications may choose token-only logout with its documented concurrency limit.
See [Revocation](../../README.md#postgresql-session-revocation) and
[the original session contract](../../README.md#application-sessions).

## Migrations and tests

The authoritative `schema.sql` is external SCS DDL in its independent Atlas
`migrate/migrations/` history, with `atlas.sum` and
`gomnium_auth_sessions_atlas_revisions` metadata. No Ent session entity or second
session engine is introduced. There is no destructive Down API; existing tables
require the [verified baseline procedure](../../../database/README.md#atlas-versioned-migrations).
No startup migrations occur. Real PostgreSQL tests cover independent managers,
expiry/deletion, cookie protections, Secure Router behavior and logout/late-save
with and without authoritative policy. [Integration instructions](../../../database/README.md#database-integration-testing)
require trusted dev/CI; unit mocks do not establish PostgreSQL behavior.
