# PostgreSQL Provider

`github.com/gomnium/gomnium/database/postgres` registers `postgres` using pgx/v5's
`stdlib` connector and native `database/sql` pooling. [Database quick start](../README.md)
shows `database.New("postgres", postgres.Options{URL: connectionURL})`.
Direct `postgres.New(options)` also returns an independent lazy `*sql.DB`.

## Options

| Field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| URL | string | required | PostgreSQL URI or pgx keyword DSN; parse failures are sanitized |
| MaxOpenConns | int | 10 | positive limit; negative rejected |
| MaxIdleConns | int | 2, capped to open limit | positive limit; explicit value cannot exceed explicit open limit; negative rejected |
| ConnMaxLifetime | time.Duration | 30m | maximum connection age; negative rejected |
| ConnMaxIdleTime | time.Duration | 5m | maximum idle age; negative rejected |
| ConnectTimeout | time.Duration | 5s | per connection establishment; negative rejected |
| StatementTimeout | time.Duration | 30s | server statement timeout, rounded up to 1ms, maximum 24h; negative rejected |
| ApplicationName | string | pgx/DSN setting | at most 64 bytes, no NUL/CR/LF |
| TLS | *tls.Config | pgx sslmode | cloned; ServerName required, InsecureSkipVerify forbidden, TLS 1.2 minimum |

Zero durations/limits choose framework defaults; configure native pool setters
explicitly afterward if zero idle capacity or unlimited lifetime is required.
Typed timeout/name options take precedence over DSN runtime parameters. The
connection timezone is UTC. There is no dynamic decoder, implicit Ping, SQL tracer
or query logging. `db.Stats()` provides optional diagnostics.

## TLS and deployment

Supply `sslmode=verify-full` and a trusted root certificate in production, or an
explicit validating TLS configuration. pgx's default `sslmode=prefer` can permit
plaintext; this is for explicitly chosen local/deployment configuration, not a
production assurance. Explicit TLS removes all pgx fallback connections and never retries plaintext. DSN target_session_attrs validation is retained.
TLS configuration and its referenced certificates/pools must remain immutable
after construction. Native pgx options support certificate files and trust roots.

Use dedicated least-privileged runtime credentials. Revoke CREATE/ALTER/DROP from
the runtime role; use separate deployment credentials for migrations. Limit
network exposure, protect backups, and rotate connection secrets outside source
control. Treat DSNs and environment variables as secrets; never print them.

## SafeError

`SafeError(err)` preserves nil, `sql.ErrNoRows`, `context.Canceled` and
`context.DeadlineExceeded`. PostgreSQL integrity failures (class 23) map to
`database.ErrConflict`; serialization failures (`40001`) and deadlocks (`40P01`)
map to `ErrRetryable`; connection failures, shutdown and capacity failures map to
`ErrUnavailable`. Other server errors map to `ErrQuery`; unexpected transport
errors map to `ErrUnavailable`.

`*postgres.Error` supports `errors.As`, carries only `Kind` and `SQLState`, and
unwraps to the safe sentinel for `errors.Is`. It never retains a raw PostgreSQL
error. Native SQL calls still return native errors until explicitly sanitized.
HTTP responses should use fixed application messages rather than SQLSTATE.

No operation retries an arbitrary transaction. See [transaction semantics](../README.md#transactions-1).

## Versions and verification

pgx v5.11.0 is the checked PostgreSQL connector (MIT). Ent v0.14.6 and the
Atlas Go module v1.3.0 are Apache-2.0 and belong to the optional ORM/schema tooling,
not this provider. Their two approved transitive license exceptions are documented
in the Auth persistence guide. pgx supports the project Go 1.27 toolchain. PostgreSQL 18
is the container integration target. SQL uses PostgreSQL 14+ features; 14–17
compatibility is a target, not a tested version matrix. No MySQL or SQLite
provider/driver is compiled by this module. Ent/Atlas support other dialects internally; no additional Gomnium provider or
all-driver CLI is introduced.

Run [the integration gates](../README.md#database-integration-testing) under trusted dev/CI.

## Slow queries

Set `database.connections.<name>.options.slow_query_threshold` to a duration
string such as `"500ms"`. Omit it or use `"0s"` to disable tracing. Negative
durations are invalid. This threshold does not cancel queries.

The pgx tracer measures time from query start through completion or row closure.
It includes time spent consuming rows and excludes waiting for a pool connection.
Each execution above the threshold produces a warning with timing and failure
status. Server-managed pools also include the connection name. Logs omit SQL,
arguments and driver error text.

The count and latest 50 events are per pool and process, reset on restart, and
include failed executions. Statement templates retain identifiers and parameter
placeholders. Inline literals are redacted. Unsupported statements, comments
and SQL longer than 16 KiB are withheld. Never put secrets in identifiers.
Direct pool users can call `options.MonitorSlowQueries(logger)` before `New`
to retain their own history handle.
