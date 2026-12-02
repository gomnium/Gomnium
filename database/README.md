# Database

`github.com/gomnium/gomnium/database` constructs independent, application-owned
`*sql.DB` pools through Gomnium Registry. PostgreSQL is the first provider. Use
native `database/sql` queries, statements, transactions, statistics and Close.
Database core has no ORM, query builder, custom pool, mandatory default or Auth
dependency. Gomnium ORM is the generated relational model layer, powered by Ent; raw SQL
remains available for migrations, SCS and narrowly justified operations.

## Quick start

```go
import (
    "context"
    "github.com/gomnium/gomnium/database"
    "github.com/gomnium/gomnium/database/postgres"
)

func run(ctx context.Context, connectionURL string) error {
    db, err := database.New("postgres", postgres.Options{URL: connectionURL})
    if err != nil { return err }
    defer db.Close()
    if err = db.PingContext(ctx); err != nil { return postgres.SafeError(err) }
    var answer int
    return db.QueryRowContext(ctx, "SELECT 42").Scan(&answer)
}
```

## New and registration

`New(name string, options any) (*sql.DB, error)` invokes the registered factory on
every call. Pools are lazy: explicitly call `PingContext` to establish and check a
connection. Always put a deadline on startup checks. Queries acquire connections
as needed. Importing a provider only registers its factory.

A normal PostgreSQL import registers typed `postgres.Options`. A blank import
(`_ "github.com/gomnium/gomnium/database/postgres"`) also registers the provider,
but does not expose its option type. PostgreSQL intentionally has no map decoder;
applications decode configuration into its typed options. Third-party factories
may provide a Registry map decoder.

`Register[O](name, func(O) (*sql.DB, error), decode)` and `MustRegister[O]` use the
existing Registry. Names are case-insensitive; duplicate names, unknown providers
and incompatible option types retain Registry error identities. `MustRegister`
panics only for initialization errors. A nil pool result is rejected with
`ErrInvalidProvider`. `Providers()` returns sorted canonical names.

Factories and decoders must be concurrent and return independent usable pools.
Implement a SQL driver through established libraries; register its constructor,
not a live pool. Independent registries can use `registry.New[*sql.DB]()` directly.
No second registry design or unrelated provider is needed.

## Queries, prepared statements and transactions

Use `ExecContext`, `QueryContext`, `QueryRowContext`, `PrepareContext` and
`BeginTx` directly. Parameterize values; PostgreSQL uses `$1`, `$2`, etc. Native SQL
syntax and placeholders remain dialect-specific; `*sql.DB` is the portable Go
boundary. The module does not claim that arbitrary SQL is portable.

See [Transactions](#transactions-1), [Connection Pooling](#connection-pooling) and
[PostgreSQL](postgres/README.md) for deadlines, isolation and error classification.

## Close, Stats and ownership

The application owns `Close`, active transactions, rows and statements. Close rows
and roll back uncommitted transactions. `db.Close()` prevents new work and waits
for queries already processing at the server. Stop accepting requests, drain the
HTTP server/workers and cancel overdue work before closing the pool. It is not a
context-aware shutdown API and cannot cancel arbitrary application callbacks.

`db.Stats()` is the standard concurrency-safe bounded pool snapshot: connection
counts, waits and lifetime/idle closures, without values, SQL or credentials. Log
these counters explicitly if diagnostics are required; imports start no monitor.

## Optional SetDefault and Default

`SetDefault(db) error` explicitly publishes one application-owned pointer;
`Default() (*sql.DB, error)` retrieves that exact pointer. Access before publication
returns `ErrNoDefault`; nil publication returns `ErrInvalidProvider`. Publishing
the same pointer again is harmless. Replacing it returns `ErrDefaultSet`, including
after Close. Publication and access are concurrent. There is no reset API or
automatic cleanup; a closed default remains closed. Prefer injection and separate
processes/explicit instances in tests. A default is local to one process.

## Errors and security

Constructor errors are sanitized. Native operations intentionally return native
SQL errors for trusted server code; `postgres.SafeError` removes messages, detail,
SQL, constraint names and connection strings while preserving safe classification
and context cancellation. Never pass native errors to HTTP clients or log DSNs,
parameters, passwords, hashes, raw claims or session data. Gomnium Logger returns
native `*slog.Logger`; log fixed reason codes and optionally safe SQLSTATE codes.

## Migrations and Auth

[Atlas migrations](#atlas-versioned-migrations) are explicit and schema-owner scoped.
[Auth ORM UserStore](../auth/store/orm/README.md) imports Database;
Database never imports Auth. Auth core and Router remain database-independent.

## Migration from Gofer and validation

Gofer combined mutable query builders, MySQL configuration, ORM models and
server-wide defaults. Gomnium uses typed factories and native SQL lifetimes,
parameterized PostgreSQL statements and explicit Auth adapters. The old schema,
JWT/controller layer, implicit server lookup and SQL builder are not ported.
The final architecture preserves native database/sql infrastructure, uses Ent as
the engine beneath Gomnium ORM and uses Atlas for explicit migrations. The optional Auth adapter
uses Ent without putting Ent types into Auth core interfaces. Legacy source remains read-only.

The [getting started](#database-getting-started), [architecture](#database-architecture),
[provider guide](#database-providers) and [integration testing](#database-integration-testing)
cover deployment and verification. Real PostgreSQL tests require trusted Docker
access. Unit coverage alone does not certify transaction or SQL correctness.

The complete [Auth ORM store](../auth/store/orm/README.md) is implemented and
explicitly selectable. Ordinary persistence uses generated models, CRUD,
relationships and queries; a narrow dialect capability supplies security locking,
conditional mutations and receipt SQL inside the same Ent-backed transaction.
The preceding PostgreSQL-specific UserStore was retired after trusted dev
security/concurrency verification. Atlas history,
SCS storage and pool ownership remain unchanged. See [the gate](../orm/README.md#ent-integration).

Application startup can call its migration Runner.CheckReady(ctx) to distinguish
fresh histories, pending versions and failed/partial revisions without applying
migrations. Runner.LatestVersion() derives the expected version from the immutable
Atlas directory. See [migration readiness](#atlas-versioned-migrations); explicit operator Up
and schema drift comparison remain separate operations.


## Detailed reference

- [Database Getting Started](#database-getting-started)
- [Database Architecture](#database-architecture)
- [Database Providers](#database-providers)
- [Connection Pooling](#connection-pooling)
- [Transactions](#transactions-1)
- [Atlas Versioned Migrations](#atlas-versioned-migrations)
- [Database Integration Testing](#database-integration-testing)

## Database Getting Started

Use Go 1.27 and an isolated PostgreSQL 18 database. Load `DATABASE_URL` from your
application's configuration/secret source. [PostgreSQL options](postgres/README.md)
include pool limits, TLS, application name and timeouts.

1. Import `database/postgres` to register its factory.
2. Call `database.New("postgres", postgres.Options{URL: connectionURL})`.
3. Verify startup with a deadline-bound `db.PingContext(ctx)`.
4. Run explicit migrations using a separate deployment command and DDL role.
5. Construct `auth/store/orm.New(Options{DB: db, Dialect: "postgres"})` and
   `auth/session/postgres.New(Options{DB: db})` using the same application-owned pool.
6. Inject the store into Auth and the persistent session store into SCS. Drain
   application work before closing the pool.

A fully compiling runnable example lives in the repository at
`auth/internal/testing/postgresdemo`; its [usage](../auth/README.md#runnable-postgresql-auth-example)
demonstrates migrations, seeding, linked identities, sessions and a Secure route.
It is development/test tooling, not a production user-management API.

Migration and server commands are separate. `serve` never creates tables or users.
Use the [Auth schema](../auth/README.md#postgresql-user-schema) and
[deployment migration guide](#atlas-versioned-migrations) to plan permissions and backups.


Gomnium ORM is the model API on this pool, powered by Ent; raw SQL needs no Ent dependency. Use
[the shared-pool ownership pattern](#database-architecture) and the [Atlas workflow](#atlas-versioned-migrations).
The Auth adapter's schema graph is independent of application business graphs.

## Database Architecture

**Database = connectivity. Gomnium ORM = model API. Ent = execution engine.
Atlas = migrations. Auth UserStore = account persistence and security policy.**

Registry factories return native `*sql.DB`. pgx/v5/stdlib supplies PostgreSQL's SQL
driver; the standard library supplies pooling, queries, prepared statements,
transactions, statistics and lifecycle. Database core imports neither Ent nor Auth.
Raw SQL applications need no ORM client or mandatory global connection.

The selectable Auth ORM store uses its generated Gomnium ORM models for users,
identities, credentials, queries and Ent-backed transactions. Auth core exposes only its
existing provider-neutral contracts. SCS continues using the established SQL store,
not Ent entities or another session framework. All can borrow the same pool.

### Shared pools and independent graphs

`entsql.OpenDB(dialect.Postgres, db)` followed by
`ent.NewClient(ent.Driver(driver))` is Ent's standard integration pattern. Its
normal Client.Close calls the driver's Close, which closes db. Explicitly choose
ownership: the Auth ORM model client's borrowed driver makes Close a no-op for
the pool, preserving native Ent queries/transactions on the original pool. It performs no migration or I/O.
The application drains HTTP/workers, releases borrowed clients and closes db last.
Never call an owning client.Close while SQL/SCS/other clients still use that pool.

Sharing a pool does not merge generated Ent graphs. Applications keep their own
business schemas/client. Auth's internal UUIDs are the stable reference boundary;
use explicit UUID references/queries unless a future reviewed schema composition
mechanism provides direct application-to-Auth Ent edges. Gomnium ORM generates independent model graphs; it does not merge them. Future
RBAC must follow the supported ORM model convention after separate authorization.

### Transactions

Use native SQL transactions for raw SQL and native Ent transactions for Ent work.
Auth's narrow receipt/continuity SQL runs via `tx.Client().ExecContext/QueryContext`
inside its Ent transaction, never through an independently started SQL transaction.
[Transactions](#transactions-1) explains isolation, rollback, retry and commit limits.
Two clients or transactions sharing a pool are not automatically atomic together.

[Atlas](#atlas-versioned-migrations) owns explicit migrations, [PostgreSQL](postgres/README.md)
owns connection options, and [Auth atomic linking](../auth/README.md#atomic-postgresql-account-linking)
owns account authorization invariants. [RBAC](../auth/rbac/README.md) owns a separate
generated Gomnium ORM graph and policy history, using the same application-owned
pool and revalidating Auth continuity in each RBAC transaction.

### Auth migration status

The complete [Auth ORM store](../auth/store/orm/README.md) is implemented and
explicitly selectable. Ordinary persistence uses generated models, CRUD,
relationships and queries; a narrow dialect capability supplies security locking,
conditional mutations and receipt SQL inside the same Ent-backed transaction.
The preceding PostgreSQL-specific UserStore was retired after trusted dev
security/concurrency verification. Atlas history,
SCS storage and pool ownership remain unchanged. See [the gate](../orm/README.md#ent-integration).

## Database Providers

A provider is a registered constructor returning native `*sql.DB`. PostgreSQL is
the only built-in implementation. The [Registry contract](../registry/README.md)
supplies typed factories and optional map decoding without depending on TOML,
JSON, Config or any particular SQL driver.

```go
// In an independently importable provider package:
func init() {
    database.MustRegister("my-sql-provider", New, decodeOptions)
}
// New has signature func(Options) (*sql.DB, error).
// decodeOptions may be nil, or func(map[string]any) (Options, error).
```

This registration snippet is conceptual: no additional provider is implemented.
Validate typed and decoded options in New. Imports must not connect, create
pools, migrate, start workers or select defaults. Provider errors must not include
DSNs or credentials. Constructors may be called concurrently and must create
independent instances. Registering names differing only by ASCII case conflicts.

Third-party tests can import `database/databasetest` and call `Run(t, factory)`
against an isolated SQL database. Its contract exercises native SQL health,
statements, commit/rollback, cancellation, concurrency and Close. Add driver-specific
pooling, timeout, error, migration and actual SQL tests; mocks cannot establish
remote behavior. Test blank imports in a separate package/process.

## Connection Pooling

One `*sql.DB` is a long-lived pool shared by injected users, SCS stores and workers.
`database.New` always creates a separate pool, even for the same URL. Share the
pointer when sharing a pool is intended. There is no custom pooling engine.

Size maximum open connections across all replicas and migration/administration
connections against PostgreSQL capacity. A small pool bounds concurrent database
work; waiting callers need context deadlines. Idle limits retain established
connections; lifetime and idle-time limits let the standard library retire them.
Timeouts on connection establishment and server statements are independent.

Use `db.Stats()` counters (`InUse`, `Idle`, `WaitCount`, `WaitDuration`, lifetime
closures) for bounded diagnostics. Do not log queries, parameters, DSNs or
credential/session values. If using Gomnium Logger, supply a native slog logger
and fixed reason codes such as `database_unavailable` or `pool_wait`.

Explicitly configure server `lock_timeout`, idle-in-transaction and deployment
migration statement limits if needed. Per-query context deadlines are normally
shorter than the provider's server timeout. SCS's upstream postgresstore lacks
request-context methods; its statements rely on the pool's finite connect/server
timeouts. HTTP cancellation alone does not cancel those SCS calls.

Close rows and statements. Keep transactions short; never perform OAuth/LDAP
network calls while holding account locks. Drain servers/workers before pool
Close; Close does not own session managers, supplied log writers or HTTP servers.

## Transactions

Use native `database/sql` transactions. The caller owns commit/rollback and must
keep the transaction context alive until completion.

```go
func update(ctx context.Context, db *sql.DB, id string) error {
    tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
    if err != nil { return postgres.SafeError(err) }
    defer tx.Rollback() // harmless after Commit
    if _, err = tx.ExecContext(ctx,
        "UPDATE application_records SET updated_at=clock_timestamp() WHERE id=$1", id); err != nil {
        return postgres.SafeError(err)
    }
    return postgres.SafeError(tx.Commit())
}
```

The example SQL is conceptual application schema, not a framework table. The
transaction syntax is compile-checked in Database examples. PostgreSQL defaults
to Read Committed. Choose Repeatable Read/Serializable when the operation needs
it; isolation is not a substitute for explicit uniqueness and lock invariants.
The Ent-backed Auth adapter serializes all account mutations on the user row, then checks identity and
receipt revisions in the same transaction. Independent users can proceed
concurrently; identity uniqueness arbitrates conflicting ownership.

Acquire locks consistently: account first, then owned/target identity and
credential/receipt rows. Keep external I/O outside transactions. PostgreSQL can
still report deadlocks (`40P01`) or serialization failures (`40001`).
`postgres.SafeError` classifies these as `database.ErrRetryable`; Auth store errors
also retain that classification through `errors.Is` and fail closed.

No automatic retry occurs. Retry only the entire explicitly idempotent operation,
with bounded attempts/backoff and a live context. Retrying one statement inside
an aborted transaction is incorrect. Repeated identity Link returns a conflict;
do not silently convert it to success. Authentication receipt timestamps are
single-use and are never overwritten on a retry.

Context cancellation triggers standard-library rollback. Always defer Rollback,
even when an operation fails. After a successful Commit, Rollback returns
`sql.ErrTxDone`. A failed Commit caused by a lost connection can have an unknown
outcome: do not claim success or blindly repeat side effects. Reconcile through
a fresh authoritative read/application idempotency policy. The pool does not
own application work done outside its transaction.


### Ent and raw SQL in one transaction

Use the generated client's native Tx/BeginTx and defer tx.Rollback. Ent builders
on tx.User/Identity/Credential and raw SQL through tx.Client().ExecContext or
QueryContext share the same underlying transaction. Commit only once through tx.
The adapter uses this supported feature for receipt continuity/ABA checks. A raw
sql.DB.ExecContext call during an Ent transaction can acquire another connection
and is not part of that transaction. Likewise, two independently created SQL/Ent
transactions are not atomic together. Independent generated application/Auth
graphs do not gain shared transactions simply by using the same pool.

Auth's NewClient borrows the pool; its Close does not close db. Ent's ordinary
entsql.OpenDB driver does close its DB when Client.Close is called. Choose and test
owned/borrowed semantics explicitly; drain work and close the application pool last.

## Atlas Versioned Migrations

Database provides connectivity. Gomnium ORM declares models; Ent executes persistence. Atlas plans and executes
versioned SQL. `database/migrate` is an optional Atlas Go SDK integration; importing
Database or constructing a pool never applies migrations. No globally installed
CLI, commercial binary, custom migration engine or production Schema.Create is used.

### Explicit deployment

```go
users, err := accountsorm.Migrations(migrationDB)
if err != nil { return err }
if _, err = users.Up(ctx); err != nil { return err }
sessions, err := sessionpostgres.Migrations(migrationDB)
if err != nil { return err }
_, err = sessions.Up(ctx)
return err
```

The [runnable example](../auth/README.md#runnable-postgresql-auth-example) has a separate migrate command.
Use deployment DDL credentials, a deadline and reviewed SQL files. Runtime roles
need table DML and public USAGE, with no CREATE/ALTER/DROP privilege.

### Ownership and integrity

Auth entities own `auth/store/orm/migrate/migrations/` and
`public.gomnium_auth_users_atlas_revisions`. SCS owns
`auth/session/postgres/migrate/migrations/` and its independent
`public.gomnium_auth_sessions_atlas_revisions`. [RBAC](../auth/rbac/README.md#rbac-migrations-and-generation) owns
`auth/rbac/store/orm/migrate/migrations/` and `public.gomnium_rbac_atlas_revisions`;
apply Auth before RBAC to satisfy its existing-user FK.
Each directory has ordered SQL files and Atlas's `atlas.sum`.
The Auth history was relocated byte-for-byte from the preceding store's directory;
SQL contents, versions, checksums and revision-table name did not change. The preceding PostgreSQL UserStore has been retired; there is no second ledger.


`migrate.New(db, filesystem, historyTable, ownedTables...)` snapshots and validates
an embedded directory without connecting. `Validate()` checks integrity locally.
`Up(ctx)` and `UpTo(ctx, version)` delegate SQL scanning, ordering and execution to
Atlas. The runner supplies Atlas's RevisionReadWriter storage, including native
hashes/type/partial hashes, in an owner-specific table. A PostgreSQL transaction
advisory lock serializes migration jobs. Pending DDL and revision records commit
in the same database transaction; failure rolls back both. Already-applied file
hashes are also checked, even if someone recomputes atlas.sum after editing them.

`GetDBVersion(ctx)` reads history without creating tables. `LatestVersion()`
returns the last version in the immutable, validated Atlas directory without I/O.
Use `CheckReady(ctx)` for startup/readiness: it verifies hashes, complete revisions
and Atlas pending history without creating tables or executing migrations.
`ErrNotApplied` identifies a fresh/empty history; `ErrPending` an older history;
`ErrIncomplete` a failed/partial persisted revision. Unknown/modified histories
fail with `ErrIntegrity`; database/Atlas operational errors propagate. A failed
transactional Up rolls back its revision, so readiness remains pending (or fresh).
Adding a new migration naturally changes expected readiness, with no hardcoded
version. `CheckReady` verifies history, while `Check` compares actual schemas
against an isolated fully migrated reference for drift. Startup must never call Up.

```go
runner, err := migrate.New(db, files, "application_atlas_revisions", "employees")
if err != nil { return err }
// Application readiness Check; explicit operator command separately calls Up.
return runner.CheckReady(ctx)
```

There is no automatic Down: review a forward correction or restore procedure. Never rewrite a released
SQL migration, run competing Goose/Atlas executors, or treat native migration errors
as safe HTTP output. The example logs fixed reason codes. Commit acknowledgment
loss can have unknown outcome; reconcile before repeating work.

### Generation and schema changes

Auth ORM declarations and metadata generate schemas under `auth/store/orm/models/schema/`
and the native client under `auth/store/orm/models/ent/`. The receipt continuity
table retains its composite key in `auth/store/orm/migrate/receipts.sql`. SCS has
authoritative external SQL in `auth/session/postgres/schema.sql`, not an ORM entity.
No independently authored Auth Ent graph remains.

```sh
make orm-generate
make orm-check
make ent-check
make atlas-generate
make atlas-check
# Trusted dev/CI, with an EMPTY disposable PostgreSQL public schema:
# Supply GOMNIUM_DEV_DATABASE_URL through the environment, without logging it.
make atlas-diff OWNER=auth NAME=add_reviewed_field
make atlas-diff OWNER=sessions NAME=reviewed_session_change
```

`atlas-generate` compiles the generated Auth ORM model through Ent's StateReader and
Atlas's PostgreSQL planner into the desired `auth/store/orm/migrate/schema.sql`
snapshot. It never rewrites initial/applied migrations. The initial history was
bootstrapped explicitly during development; that operation refuses existing files.
`atlas-check` compares the source snapshot and validates both directories' sums.
Offline compilation targets PostgreSQL 18 metadata, not a simulated SQL validation.

`atlas-diff` requires an empty disposable dev database. It uses Atlas to replay the
current history and desired snapshot in transactions which are rolled back, then
writes a new exclusively created SQL file and updated atlas.sum. It refuses a
nonempty public schema. It does not apply changes to a deployment or drop/reset
existing tables. Review generated SQL, especially destructive operations. Actual
schema/history equality, drift and upgrades require PostgreSQL integration tests;
an offline checksum is not a drift check.

### Existing Goose databases: preserve data

No important database was inspected/reset during this refactor. Existing tables
are preserved by the new schema: internal UUIDs, credentials, exact identity keys,
receipt revisions, constraints and SCS serialized data keep their representation.
Old Goose SQL is retained only as private transition-test evidence, not an active
second migration history. Existing Goose version tables remain frozen in deployed
databases; the application never updates or drops them automatically.

Normal Up rejects preexisting owned tables without Atlas history. To transition:

1. Back up data/history and stop schema-changing deployments. Keep application
   traffic drained for the administrative baseline and reserve connection capacity.
2. Create a separate isolated reference database and apply the exact reviewed Atlas
   directories there using migrate mode. Verify current source/history integration.
3. Call `history.Check(ctx, referenceDB)` to inspect/compare all owned PostgreSQL
   tables with that fully migrated, hash-verified reference. A mismatch fails closed.
4. Explicitly call `history.Baseline(ctx, referenceDB)`. It locks owned tables,
   rechecks schema equality and records Atlas's baseline metadata transactionally;
   it never updates account/session rows. Repeat separately for SCS ownership.
5. Run normal Up; preserve old Goose metadata as evidence and disable every old
   Goose deployment job. Do not use Atlas CLI revision management interchangeably
   with this owner-specific Go SDK revision store without a reviewed transition.

The example's `baseline` mode implements these checks using
GOMNIUM_REFERENCE_DATABASE_URL. Unknown/mismatched schemas need a reviewed forward
migration plan; never skip inspection or select a baseline solely by a version
number. Baseline equality and data-preservation tests are supplied but require
trusted real PostgreSQL execution before acceptance.

Back up encrypted data and history together, test restoration into an isolated
instance, and plan binary/schema compatibility. Restoring old authentication state
can restore old authority: invalidate sessions and advance account revisions before
reopening traffic. Backups, account deletion and tombstone purging remain explicit
application policy.

## Database Integration Testing

Ordinary verification requires no Docker:

```sh
make ent-check atlas-check
make verify MODULE=database
make coverage MODULE=database
make verify MODULE=auth
make coverage MODULE=auth
go test -race ./database/... ./auth/...
make verify
```

The `integration` build tag starts isolated PostgreSQL 18 Alpine containers using
existing Testcontainers. Ports bind to loopback, passwords are generated per
container, and test/container failures are fatal rather than skipped. Tests use
independent pools and real transactions; they never use a developer/production DB.
No MySQL/SQLite fallback or mock pretends to test PostgreSQL.

Run as trusted dev or CI with legitimate Docker access:

```sh
make integration MODULE=database
make integration MODULE=auth
make coverage MODULE=database INTEGRATION=1
make coverage MODULE=auth INTEGRATION=1
# Equivalent tagged test selection:
go test -race -tags=integration ./database/... ./auth/...
```

The restricted `agent` account must not execute Docker-backed tests. Integration
entry points reject that account before Docker access. Never change socket modes
or group membership. Compilation can be checked without running tests with
`go test -tags=integration -run '^$' ./database/... ./auth/...` and tagged vet.
Compilation and mocks are not PostgreSQL validation.

The suites cover native statements, queries, commit/rollback, cancellation,
statement/pool lifetime limits, Atlas upgrades, integrity, drift, verified legacy baselines and repeated invocation,
constraints/indexes, stable provider keys/email updates, disabled accounts,
credentials/hash upgrades, conflicting owners, last-method races, stale actors,
unlink/relink ABA, revocation, independent SCS managers, Secure Router requests,
expiration and concurrent logout/late SCS save.

Coverage discovers production packages automatically, excluding public
`databasetest`/`authtest` and `internal/testing` fixtures from instrumentation,
not execution. Reports and GoLand-compatible profiles use existing
`internal/reports/coverage/` conventions. Unit-only coverage reports real local
results; combined integration coverage requires strictly greater than 90% per
production package. SQL adapter behavior and its coverage remain unverified
until trusted PostgreSQL integration execution succeeds.


The Ent suites add CRUD/relations (including the existing shared credential primary
key), unique/FK constraints, sensitive-field rendering, borrowed-client Close,
Ent/raw SQL shared transactions and rollback. Legacy Goose SQL is private passive
transition-test input only. No test substitutes mocks for PostgreSQL schema or
transaction behavior. Generated production Ent code remains instrumented; actual
unit/combined coverage is reported without excluding it to obtain a passing gate.

### Generated source and handwritten coverage

Coverage still compiles and executes every selected package and instruments its
production graph. Raw profiles under `raw/` retain generated statements. Per-file
inventories inspect Go's standard `// Code generated ... DO NOT EDIT.` marker in
leading line comments, before the package clause. Paths and `_gen.go` filenames
alone grant no exemption. Generated-only packages are absent from the handwritten
summary; handwritten declarations/functions in mixed `models` packages remain.
Missing/conflicting source classifications fail closed. Unit and integration use
the same filter and union semantics, and the existing >90% combined per-handwritten-
package threshold is unchanged. Unit-only reporting remains diagnostic. Published
profiles, HTML and summaries use the handwritten denominator; raw profiles and
classification inventories retain the complete audit trail. Generation checks and
real integration requirements are unchanged.
