# Gomnium ORM, Ent and Atlas development

Database connectivity remains native database/sql. Auth's optional PostgreSQL
adapter has a separate Ent graph; applications can generate independent business
graphs and share the pool. Sharing connections does not create cross-graph Ent
edges. Read [architecture](../../../../database/README.md#database-architecture) and
[migration safety](../../../../database/README.md#atlas-versioned-migrations) before changing persistence.

## Code generation

The root go.mod pins Ent v0.14.6 and Atlas Go SDK v1.3.0; the Make targets verify
these versions. Use the supported Go toolchain; no globally installed CLI or
remote installer is required. Commit generated Go and reviewed migration files.

```sh
make ent-generate
make ent-check
make atlas-generate
make atlas-check
```

The single relational Auth store is `auth/store/orm`. Its models and associated
metadata in `internal/tooling/authorm` generate all schemas, native clients and
facade methods. `make orm-generate` / `make orm-check` cover Auth and the private
general fixture. `make ent-generate` / `make ent-check` select the same Auth
compiler pipeline; no separate native generator or independently authored graph
remains. Generated files are never hand-maintained.

The preceding PostgreSQL store was retired following trusted dev security and
concurrency verification. Repeat the final integration layout in trusted dev/CI.
Receipts retain their audited composite-key SQL under `auth/store/orm/migrate`;
Auth history bytes, versions, checksums and revision names are unchanged. SCS
remains its separate PostgreSQL infrastructure. Ordinary entity persistence uses
Gomnium ORM; narrow security SQL shares the same actual transaction and locks.

## Versioned migration generation

atlas-generate refreshes only desired snapshots; it never edits applied history.
atlas-check compares Auth's relocated snapshot with its generated ORM graph plus receipt DDL and checks
both Atlas directories' native atlas.sum integrity. Integrity is not proof of
semantic schema equivalence: the PostgreSQL integration suite compares actual
schemas and tests drift/baselines. No startup Schema.Create is permitted.

For a new version, use trusted dev/CI and an **empty disposable PostgreSQL** public
schema. Supply its secret URL as GOMNIUM_DEV_DATABASE_URL without printing it:

```sh
make atlas-diff NAME=add_reviewed_field
make atlas-diff OWNER=sessions NAME=review_session_change
make atlas-check
```

The source-built Atlas tool replays existing and desired SQL in transactions,
inspects both states and rolls back, then generates a new diff and atlas.sum. It
refuses nonempty public schemas. Do not point it at a developer/production database.
Review generated SQL, destructive operations, locking and compatibility; no target
applies changes automatically. Nontransactional DDL needs a separate reviewed
deployment plan; the v1 runner deliberately keeps all pending DDL and metadata in
one transaction. Never rewrite an applied version or merely rehash modified history.

Accounts and sessions use separate owner histories under their migrate/migrations
directories. Existing Goose databases require the verified reference/baseline
procedure; frozen legacy SQL is passive integration-test evidence only. There is
no active Goose dependency or executor. The custom RevisionReadWriter persists
Atlas's public revision records (including native hash/type/partial hashes), not a
second migration engine. This metadata format is not interchangeable with an
unconfigured Atlas CLI revision table.

## Verification and ownership

Run make ent-check atlas-check, scoped verification/coverage, race checks and full
make verify. Normal checks require no Docker. Trusted dev/CI must additionally run
real integration tests and combined coverage; agent must never receive Docker
permissions. Raw coverage retains generated production packages. The handwritten threshold
filters only standard leading generated-file headers. Mixed-package handwritten
files remain enforced; generated source remains exercised and generation-checked.

NewClient(db) borrows the application pool. Drain HTTP/workers before releasing
clients, then close db once, last. Default Ent OpenDB drivers close the pool on
Client.Close: application-generated clients must also choose ownership explicitly.
Use tx.Client().ExecContext/QueryContext for raw SQL requiring atomicity with Ent;
separate Ent/SQL transactions are never implicitly atomic together. A client made
from a completed transaction cannot be reused. Do not expose trusted generated
mutations as account-management endpoints; UserStore supplies security policy.

[License policy](licensing.md) records both exact approved exceptions and source/
notice obligations. The optional generated Ent graph includes schema dependencies
in its binary graph; no claim is made that all Atlas dependencies are dev-only.
