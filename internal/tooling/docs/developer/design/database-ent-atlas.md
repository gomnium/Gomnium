# Database final architecture inspection — Ent and Atlas

Historical design: Auth now uses the sole `auth/store/orm` implementation. The
preceding native-store layout described below is retired; see the current
[development guide](../persistence.md) for generation, history and coverage policy.

Status: initial inspection retained below, updated after the approved Ent/Atlas
refactor on 2026-10-29. The implementation now uses Ent and Atlas; real PostgreSQL
execution and the combined production coverage gate still require trusted dev/CI.
See the [delivery review](../reviews/database-ent-atlas-2026-10-29.md).

## Preserve

Database already returns a native application-owned *sql.DB through the existing
Registry and pgx/v5/stdlib provider. Pool settings, PingContext, Stats, context-aware
queries, native SQL transactions, safe configuration/error handling and optional
explicit default publication require no architecture replacement. Database core
need not import Ent. The existing persistent SCS store also reuses this pool and
should remain independent of the ORM.

The current Auth contract requires atomic actor revalidation, last-method checks,
identity ownership, disabled status, and stale-principal/ABA rejection. The SQL
implementation uses user-row locks, identity tombstones, revisions and successful
Sync receipts. Those semantics and the optional credential-version race protection
must survive the Ent refactor; generated ORM models must not enter Auth core.

Baseline scoped make verify MODULE=database and MODULE=auth both pass. PostgreSQL
container tests remain unexecuted under the restricted agent account.

## Required refactor

Move framework-owned account, identity and credential models/relations into a
single authoritative Ent schema graph under auth/store/postgres. Commit generated
client source with a pinned generator and regeneration comparison target. Keep
application business graphs independent: sharing a pool does not merge generated
Ent graphs. Use Ent transactions and row locks for account operations. Narrow
security SQL, where needed, must execute through the same Ent transaction.

Ent's entsql.OpenDB wraps a borrowed pool but its Close closes that pool. Wrap only
that lifecycle method in a borrowed Ent driver, retaining native Ent query and
transaction methods. Closing a borrowed Auth client must leave SQL/SCS/other clients
usable; the application drains work, releases clients, and closes the pool last.
Never create another pool merely to avoid lifecycle ownership.

Replace active Goose ownership with separate Atlas versioned histories for Auth
entities and SCS SQL. Preserve existing table/column/key semantics where practical.
Existing receipt composite primary keys need special care: Ent's composite IDs are
restricted to edge-schema keys, so do not silently replace this key or add a fake
single-column primary key to make generation succeed.

No deployed database was inspected or modified. Do not assume that owners have not
applied the previous migrations. Important existing data must use an explicit,
read-only inspected schema comparison before an Atlas baseline, preserving all
accounts, identities, hashes, revisions and SCS tokens. Freeze any old Goose
metadata as historical evidence; do not run both migration systems for the same
tables. Reject mismatched/unknown schemas and require a reviewed forward plan.
No automatic Schema.Create, import/startup/request migration, reset or drop.

## Approved dependency policy

Ent v0.14.6 and the source-built Atlas Go SDK v1.3.0 are Apache-2.0. The owner
separately approved exact scoped exceptions for HCL v2.18.1 (MPL-2.0) and
apparentlymart/go-textseg/v15 v15.0.0 (Unicode-DFS-2016 tables). The full default
allowlist remains unchanged; the license checker rejects other modules, versions,
replacement sources or nested-module lookalikes. All other scanned dependencies
meet the existing permissive policy. See [licensing](../licensing.md) for retained
notices and covered-source distribution obligations. Generated Ent schema tooling
makes Atlas/HCL reachable in optional Auth binaries, so these are not claimed to
be exclusively development dependencies. No commercial CLI installer is used.

## Verification and review requirements

Retain existing security contracts and PostgreSQL cross-pool tests; adapt SQL mocks
only where generated queries change. Add borrowed-client lifecycle, Ent/raw SQL
same-pool and same-transaction rollback tests, generation consistency, Atlas checksum,
schema drift, repeat application and verified existing-database transition tests.
Generated production code currently remains in the coverage denominator under the
existing discovery policy; report actual coverage without silently weakening it.

Run the requested scoped verification/coverage, race and full make verify, generation
comparison and migration integrity checks after implementation. Real PostgreSQL,
concurrency, drift and baseline assertions still require trusted dev/CI. Preserve
historical delivery reports; add a new final report rather than rewriting past tests
as current evidence. RBAC remains a proposal until persistence is verified/reviewed.
