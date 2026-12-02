# ORM UserStore

`github.com/gomnium/gomnium/auth/store/orm` implements the complete Auth
`UserStore`, `CredentialStore`, `VersionedCredentialStore` and `SessionValidator`
contracts with Gomnium ORM. It also provides the existing trusted credential,
profile, status, revocation and receipt-cleanup operations.

This is the single production relational Auth UserStore. The preceding
PostgreSQL-specific UserStore and its independently authored Ent graph were
retired after trusted dev security/concurrency tests passed. Construction remains
explicit; no deployment, migration or process-wide default is selected on import.

## New and application selection

```go
import (
    "github.com/gomnium/gomnium/auth"
    "github.com/gomnium/gomnium/auth/local"
    ormstore "github.com/gomnium/gomnium/auth/store/orm"
)

// db is an application-owned *sql.DB. Apply the existing Auth Atlas history
// separately before using either store; construction performs no I/O.
accounts, err := ormstore.New(ormstore.Options{DB: db, Dialect: "postgres"})
if err != nil { return err }
service, err := auth.NewService(auth.Options{Store: accounts})
if err != nil { return err }
passwords, err := local.New(local.Options{Store: accounts})
if err != nil { return err }
// Inject service/passwords into application-owned handlers.
```

| Option | Type | Default | Contract |
| --- | --- | --- | --- |
| DB | *sql.DB | required | application owns the pool and shutdown; nil rejected |
| Dialect | string | required | exactly `postgres` in v1; empty/unsupported dialects return `auth.ErrConfiguration` |
| Logger | *slog.Logger | nil | optional fixed safe reason codes; no raw storage errors or account secrets |

Independent Store instances and SQL pools use database locks and constraints for
consistency. There is no singleton, process mutex, automatic retry or background
cleanup. Drain application work before closing the pool. The generated facade
borrows it through `orm/ent.Borrow`; closing a facade never closes SQL or SCS.
Auth core and authentication providers do not import ORM, Ent or Database.

## Models, queries and relationships

`models/models.go` declares the authoritative Auth ORM entities. Its User, Identity and Credential structs plus reviewed metadata
in `internal/tooling/authorm` generate the Ent schemas, client and facade. No
additional authored Ent graph was created. `make orm-generate` and `make orm-check`
cover these production artifacts and the general private ORM fixture.

Ordinary account creates, reads, updates, relationship queries, profile updates,
credential inserts/replacements/deletes and status/revocation writes use
`QueryUser`, `QueryIdentity`, `QueryCredential`, ORM conditions/relationships and
model `Create`, `Update` and `Delete`. Partial reads use explicit update fields,
including false, empty and nil writes. User/Profile reads never select hashes.
Generated model access is trusted persistence access; it bypasses Store policy.
Do not expose native mutations as public account-management endpoints.

## User, Find, Provision and Sync

`User(ctx, id)` returns a canonical UUID and disabled flag. `Find(ctx, key)` uses
the exact active provider/issuer/subject relationship. Provider and login keys
remain case-sensitive. No email merge or account linking occurs automatically.

`Provision(ctx, claims)` creates a separate external account and identity in one
transaction; competing claims yield `ErrConflict` and roll back the losing user.
Service still owns provisioning authorization. Local accounts use `CreateLocal`.

`Sync(ctx, id, claims, at)` locks the account, checks enabled identity ownership,
checks the local credential revision when applicable, updates only bounded
provider metadata, and records the exact nanosecond authentication receipt.
The receipt copies authoritative identity/account revisions in that same
transaction. Timestamp replay fails closed and rolls back profile changes.
Provider email changes never overwrite application contacts or account status.
`Profile(ctx, key)` returns only stored email, verification and display name.

## Link, Unlink and account status

`Link(ctx, actor, claims, at)` revalidates the original actor while holding its
account lock. Conditional identity reactivation preserves the unique triple and
increments the tombstone revision, rejecting active owners even for the same
account. Local credentials cannot transfer between users.

`Unlink(ctx, actor, key)` checks ownership and counts remaining usable methods
under that lock. A local identity counts only with a credential. Removing the
last method returns `ErrLastMethod`; successful unlink retains a tombstone and
advances identity revision, preventing unlink/relink ABA authority reuse.

`ValidateSession(ctx, actor)` checks enabled ownership, exact receipt continuity,
identity revision, account session version and database-clock expiry.
`RevokeSessions(ctx, id)` increments the account version. `SetDisabled(ctx, id,
disabled)` increments it on both disable and enable; enabling never restores old
sessions. These are trusted administration operations. SCS records remain opaque
and separate; read validation cannot cancel already executing requests.

## Credentials

`Credential` and `VersionedCredential` resolve an exact login and its ORM user
relationship. Only trusted Local verification receives the encoded hash and
opaque revision. `CreateLocal(ctx, login, encodedHash)` atomically creates a user,
shared-key credential and local identity. Hash parameters and sizes are bounded;
the store never hashes passwords itself.

`SetLocal(ctx, actor, login, encodedHash)` validates the actor, creates/replaces
credentials, restores the local identity if needed and revokes prior sessions in
one transaction. Account-first locking serializes facade credential reads/writes
across independently connected store instances. `UpgradeHash(ctx, id, previous, replacement)`
keeps the database compare-and-swap and preserves credential/session revisions;
use it only to rehash the same verified password, never for a password change.

## Security SQL and transaction ownership

`internal/security.Capabilities` selects explicit dialect behavior. Only the
PostgreSQL implementation exists in v1. Adding a driver alone cannot make a
dialect supported. Required locks, conflict semantics, constraints and receipt
continuity must be implemented and verified before another capability is added.

Account operations own one generated `models.Tx` with Read Committed isolation.
The capability receives that actual transaction, never a pool, and cannot begin
an independent sub-operation transaction. Ordinary facade calls use `tx.Client()`.
Account locks precede identity, credential and receipt work. Errors and panics
roll back; commit errors remain failures with potentially unknown remote outcomes.

The small audited exceptions are native Ent `FOR UPDATE`, conditional identity
upsert and hash compare-and-swap, plus parameterized receipt INSERT SELECT and
revision/expiry continuity SQL. Receipts keep the existing composite primary key
`(identity_id, authenticated_at)`, foreign keys and expiry default exactly.
`CleanupAuthentications(ctx, limit)` uses one bounded atomic SKIP LOCKED deletion
for 1..10000 expired receipts. Schedule it explicitly; expiry already fails closed.
Database-specific error sanitization is isolated in the same capability package.

## Schema, migrations and verification

Existing [Atlas history](../../../database/README.md#atlas-versioned-migrations), UUIDs, credentials,
identity tombstones, constraints and revision counters are unchanged.
`Migrations(db)` and `migrate.New(db)` expose the authoritative embedded history
from `auth/store/orm/migrate`; use it explicitly during deployment. SCS storage is unchanged.
No new migration, reset, schema replacement or `Schema.Create` is introduced.

Unit tests exercise successful facade flows, authorization rejection, parameter
binding, rollback, sanitization and uncertain commit boundaries. They do not prove
PostgreSQL locking or concurrency. Integration tests run the same shared suite
against independently connected stores. The transition test reads/writes
accounts seeded in the deployed pre-ORM row layout and verifies receipts, credential changes,
revocation, application contact preservation and mixed ORM/SQL rollback.

The runnable PostgreSQL example now explicitly selects this store, and session
integration tests exercise it with the unchanged SCS adapter. The compatibility,
constraint and baseline tests live alongside this implementation.

Trusted dev/CI release verification (including the final cleanup layout):

```sh
go test -race -tags=integration ./auth/store/... -count=1 -timeout=15m
make integration MODULE=auth
make integration MODULE=database
make integration MODULE=orm
make coverage MODULE=auth INTEGRATION=1
```

The restricted agent only compiles tagged tests. Trusted dev verified the store
before retirement; rerun the final fixture/tooling layout in trusted dev/CI.
Atlas history remains immutable. The separate [RBAC store](../../rbac/store/orm/README.md)
references this module's stable account UUID and shares receipt validation without
duplicating the User model. Its policy checks/mutations use their own single Ent
transaction; pool sharing alone never combines transactions.
