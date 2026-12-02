# Database, Ent and Atlas delivery review — 2026-10-29

The refactor is implemented for owner source review. Ordinary verification,
scoped coverage reporting, race checks, generation/integrity validation, tagged
integration compilation/vet, license enforcement and documentation checks pass.
**Production acceptance remains open:** real PostgreSQL execution is forbidden
for this restricted agent account, and the required >90% per-production-package
combined coverage gate is not certified. Several packages are below that threshold
in unit coverage. No SQL mock or schema compilation is presented as PostgreSQL
concurrency evidence. Remote CI and GoLand UI results were not observed.

## Preserved implementation and boundaries

Database's Registry, typed pgx/v5/stdlib provider, native *sql.DB API, pooling,
TLS/timeouts, PingContext, Stats, explicit lifecycle, safe errors and optional
SetDefault/Default were already suitable and remain intact. The established SCS
PostgreSQL store and Gomnium's browser/session/Router protections remain intact.
Auth's UserStore, CredentialStore, VersionedCredentialStore and SessionValidator
contracts and private Principal semantics remain provider-neutral. Dependency-graph
checks confirm Database/PostgreSQL has no Ent/Atlas/Auth runtime import and Auth
core has no Database/Ent/Atlas runtime import. No RBAC implementation was added.

The former handwritten account CRUD now uses Ent models, generated queries,
relations, conditional upserts and Ent transactions. Narrow composite-receipt SQL
remains inside the actual Ent transaction via supported ExecContext/QueryContext.
There is no second transaction engine, SQL abstraction, ORM or connection pool.

The active Goose dependency and executor histories were removed in favor of Atlas.
Exact former SQL is retained only in private transition-test fixtures. Existing
Goose metadata in deployed databases is never executed, rewritten or deleted.
No deployed/developer database was inspected or changed during this work.

## Relevant directory structure

```text
database/
  database.go                    existing Registry/native SQL API
  postgres/                      pgx/v5/stdlib provider and typed Options
  databasetest/                   reusable SQL provider contracts
  migrate/
    migrate.go                   explicit Atlas Runner and verified baseline
    revisions.go                 Atlas RevisionReadWriter metadata persistence
    migrate_test.go
    migrate_integration_test.go
auth/store/postgres/
  store.go, credentials.go        Ent-backed UserStore/credentials/revocation
  client.go                      borrowed-pool generated client construction
  schema/
    user.go, identity.go, credential.go
    receipts.sql                 composite-key security receipt DDL
  ent/                           committed generated client and queries
  migrate/
    migrate.go                   independently owned account history
    schema.sql                   generated desired-state snapshot
    migrations/00001_accounts.sql
    migrations/atlas.sum
  internal/testing/legacy/        exact former Goose transition fixtures
  client_test.go, ent_integration_test.go
  store_test.go, failure_test.go, store_integration_test.go
auth/session/postgres/
  postgres.go                    established SCS SQL store, unchanged engine
  schema.sql                     authoritative external SCS DDL
  migrate/migrations/00001_sessions.sql
  migrate/migrations/atlas.sum
auth/internal/testing/
  postgresapp/                   Router/Auth integration application
  postgresdemo/                  migrate/baseline/seed/simulate/serve commands
internal/
  scripts/persistence.sh         pinned Make entry points
  tooling/persistence/            Ent generator and shared credential-key hook
  tooling/atlas/                  source-built Atlas generation/diff/check tooling
  tooling/verify/report.go       exact module/version license exception enforcement
  tooling/licenses/              unchanged approved upstream license notices
  tooling/docs/developer/        workflow, licensing, design and delivery records
  reports/database-ent/          ignored local validation/dependency evidence
```

## Database public API and ownership

`database.New(name, options) (*sql.DB, error)` remains lazy; explicitly PingContext
before serving. Native QueryContext, ExecContext, PrepareContext, BeginTx, Stats
and Close provide ordinary raw SQL. Register/MustRegister use typed Registry
factories plus optional dynamic decoders; Providers lists canonical names.
SetDefault publishes an existing pointer without constructing or owning it;
replacement with another pointer is rejected. PostgreSQL typed Options remain in
database/postgres. No global connection, automatic DDL or Ent import is required.

`auth/store/postgres.NewClient(db)` uses documented Ent OpenDB integration with
only driver Close adapted to no-op borrowed semantics. It never closes the
application pool. Store instances similarly borrow. Ordinary Ent OpenDB clients
normally close their driver/pool, so independently generated application clients
must choose ownership explicitly. Drain HTTP/workers, release borrowed clients,
then close the pool once, last. Unit tests exercise borrowed Close/owner Close and
same-transaction Ent/raw SQL rollback; integration tests additionally verify SCS
survives borrowed client shutdown.

Sharing a pool does not merge generated graphs. Application schemas remain
application-owned; Auth schemas stay framework-owned. Stable internal UUIDs cross
that boundary. Direct generated mutations are trusted administration and bypass
UserStore's security policy; they must not replace public account operations.

## Ent graph, generation and account behavior

Ent v0.14.6 generates User, Identity and Credential entities under
`auth/store/postgres/ent` from `schema/`. The generator is source-built from the
pinned module; `make ent-check` compares clean regeneration. A standard generation
hook binds Credential's ID and foreign key to the same existing user_id column,
preventing a duplicate unpopulated eager-load field without changing live keys.
The relation and sensitive-field rendering regression tests pass.

Schema relationships remain user 1:N identities, user 1:0..1 credentials and user
1:N short-lived successful-authentication receipts. UUID primary keys, RESTRICT
foreign keys, exact C-collated provider/issuer/subject uniqueness, exact unique local
identifiers, active-owner/receipt-expiry/session-expiry indexes and bounded checks
remain enforced by PostgreSQL. Contact email is neither unique nor an identity key.
Credential's encoded hash is Sensitive and absent from ordinary profile queries.
The existing one-login credential contract needs no redundant local_logins table.
SCS data is external DDL, not an invented Ent session entity.

Provision, Find, Sync, CreateLocal, VersionedCredential, SetLocal, UpgradeHash,
Link, Unlink, SetDisabled, RevokeSessions and ValidateSession are implemented.
Provider email changes preserve account UUID/contact/status/other login methods.
Passwords are hashed/verified by Local; the adapter persists the existing bounded
encoded hash. Compare-and-swap rehash preserves password/session revisions;
password replacement changes credential/account revisions. No email merging,
provider token persistence, automatic group grants or role columns were added.

Mutations use Ent Read Committed transactions, locking the user row first with
FOR UPDATE. Actor authorization checks enabled ownership and successful Sync
receipts with account/identity revisions under that same lock. Unique keys arbitrate
cross-account conflicts. Unlink checks usable remaining methods, removes local
credentials explicitly and retains/increments identity tombstones. Unlink/relink
cannot restore old authority. Deadlocks/serialization failures remain safely
classified; arbitrary automatic transaction retry is not performed. Commit failure
is an error with potentially unknown outcome, requiring authoritative reconciliation.

## Atlas histories and data-preserving transition

Accounts and sessions have independent versioned SQL plus atlas.sum and independent
`gomnium_auth_users_atlas_revisions` / `gomnium_auth_sessions_atlas_revisions` tables.
`Migrations(db)` remains the public configuration entry. The optional
`database/migrate.Runner` supplies Up, UpTo, GetDBVersion, Validate, Check and
Baseline. It delegates checksums, SQL scanning/planning and execution to Atlas's
native SDK; its RevisionReadWriter stores native revision records, hashes, partial
hashes and numeric type. All pending DDL/revisions commit together under an advisory
transaction lock. There is no destructive Down API; production never calls Ent Schema.Create.
Applied SQL hash edits are rejected even if atlas.sum is recalculated.

`make atlas-generate` refreshes only the desired snapshot, never applied versions.
`make atlas-check` validates snapshots and native integrity. Trusted dev/CI can run
`make atlas-diff NAME=... [OWNER=sessions]` against an explicitly supplied empty
**disposable** PostgreSQL public schema; Atlas replays/inspects states in rolled-back
transactions, then writes a new reviewed migration and checksum. No CLI installer
or global tool is required. Offline schema compilation provides PostgreSQL target
metadata only, refuses execution, and is not actual database validation.

Ordinary Up refuses existing owned tables lacking Atlas metadata. Back up and
rehearse first. Fully migrate a separate isolated reference; Check compares actual
owned PostgreSQL schemas against that hash-verified complete history. Explicit
Baseline rechecks while locking owned tables and writes only metadata. Mismatched
schemas fail closed; no repair/drop/reset or account/session rewrite occurs. The
example exposes this only through `-mode baseline` with a separately supplied
reference URL. Old Goose deployment jobs must stop. Unsupported/custom database
objects and deployment policies still need operator review; a table-level schema
comparison is not a general database/security audit. The transition tests exist
but have not executed against PostgreSQL in this environment.

## Sessions and revocation

The existing SCS postgresstore continues using the shared SQL pool; no Ent session
engine or automatic worker/table creation was added. Expiry/deletion, bounded
explicit cleanup, token hashing, secure cookies, rotation, Origin checks, no-store
responses and trusted Secure routing remain unchanged. Separate managers share
persistent records. SCS calls have upstream context limitations; configure finite
connection/statement timeouts.

Account-wide revocation persists session_version, while successful-Sync receipts
map unchanged SessionRecords to account/identity revisions and a 24-hour maximum
receipt lifetime. Disabled/expired/revoked records fail authoritative validation.
Enabling or relinking does not resurrect them. A late SCS save can recreate a
deleted token, but authoritative revocation rejects it on its next validation.
Token deletion alone is not account-wide revocation. In-flight already-authorized
handlers are not canceled; sensitive mutations revalidate transactionally. Browser
provider one-use transactions still need an application-supplied shared durable
store in multi-replica deployments; this work does not replace that contract.

## Dependency and license changes

Original Gomnium remains MIT; root LICENSE is unchanged. Default automatic licenses
remain MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause and ISC. The owner separately
approved exactly these exceptions:

| Module | Resolved version | License/policy |
| --- | --- | --- |
| entgo.io/ent | v0.14.6 | Apache-2.0; preferred ORM |
| ariga.io/atlas | v1.3.0 | Apache-2.0; source-built SDK/tooling |
| github.com/hashicorp/hcl/v2 | v2.18.1 | scoped approved MPL-2.0 |
| github.com/apparentlymart/go-textseg/v15 | v15.0.0 | scoped approved Unicode-DFS-2016 tables, retained MIT/Apache portions |
| github.com/pressly/goose/v3 | removed | replaced active history ownership |

Other Ent/Atlas graph dependencies meet the unchanged default policy, including
levenshtein v1.2.3 (Apache-2.0), inflect v0.19.0 (MIT), go-wordwrap v1.0.1 (MIT),
go-cty v1.14.4 (MIT), and go-cty-yaml v1.1.0 (Apache-2.0). The complete scanner
report contains 102 library/license rows across 88 owning modules; no additional
exception was required. `internal/reports/licenses.csv` and the version-joined
`internal/reports/database-ent/dependency-licenses.csv` retain exact graph evidence.
These counts include existing dependencies, not just newly introduced modules.

The pinned scanner traverses ordinary and integration test graphs without ignored
libraries. The existing report helper enforces each exception against exact resolved
module/version/license metadata, rejecting replacements, nested-module/prefix
lookalikes and unapproved versions/licenses. Negative regression tests pass. No
blanket MPL/Unicode allowance, package exclusion or global policy weakening occurs.
Existing scanner assembly/platform limitations remain explicitly documented.

Unmodified upstream notices are retained under internal/tooling/licenses. The
licensing guide documents MPL-covered source access, covered modifications, terms
and recipient information for distributed binaries, plus Unicode notice retention.
Release maintainers must provide release-specific source/notice artifacts; this
work distributes no release binary. Generated Ent schema tooling makes Atlas/HCL
reachable in optional Auth binaries, so these are not claimed to be exclusively
dev dependencies. Database-only binaries retain their clean dependency boundary.

## Tests, verification and documentation

Passed locally on Go 1.27.3 linux/arm64:

- make verify MODULE=database; make coverage MODULE=database.
- make verify MODULE=auth; make coverage MODULE=auth.
- go test -race ./database/... ./auth/...; focused migration race check after the
  added applied-history integrity regression.
- make verify, including formatting, vet, unit/race tests, both license graphs and build.
- make ent-check atlas-check; make license-report.
- make test-tools: 40 verification and 7 coverage-tool regression tests.
- go test -tags=integration -run '^$' ./database/... ./auth/... (compilation only).
- go vet -tags=integration ./database/... ./auth/....
- Zensical sync/check, 28 documentation tests, strict build, 65-page links/assets/
  anchors/search checks, private localhost preview smoke test. Preview was stopped.

Real PostgreSQL integration tests were **not executed**. No Docker permissions,
socket changes, privileged user switch, production database or SQLite substitute
was used. Suites target isolated PostgreSQL 18 with independent SQL pools and
cover native SQL contracts, transactions/rollback, schema versions/integrity,
constraints/relations, provider email changes, credentials, conflicting owners,
last-method protection, stale principals and ABA, disabled/revoked sessions,
credential changes during authentication, cross-manager SCS lookup, expiry,
renewal, logout/late save, borrowed lifecycle, drift and legacy baseline preservation.
These are authored assertions awaiting execution, not successful security results.

Canonical module/provider READMEs, Database/Auth persistence guides, concepts,
AGENTS.md and private workflow/licensing instructions reflect Ent/Atlas ownership.
The existing explicit Zensical allowlist/navigation is preserved. The runnable
Router/Local/simulated external identity example remains compile-checked, with
explicit migration/baseline/admin CLI commands and Secure profile routes.

## Actual unit production coverage

Helper/fixture/development-tool exclusions retain their existing policy. Generated
production packages remain in the denominator; no aggregate hides their low results.
The combined >90% gate is unchanged and is **not met/certified** by these unit runs.

| Production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| database | 22 / 22 | 100.00% |
| database/migrate | 138 / 258 | 53.49% |
| database/postgres | 65 / 65 | 100.00% |

| Production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| auth | 231 / 232 | 99.57% |
| auth/github | 55 / 58 | 94.83% |
| auth/internal/flow | 36 / 36 | 100.00% |
| auth/ldap | 117 / 129 | 90.70% |
| auth/local | 65 / 68 | 95.59% |
| auth/middleware/authentication | 24 / 25 | 96.00% |
| auth/oidc | 50 / 52 | 96.15% |
| auth/session | 71 / 73 | 97.26% |
| auth/session/postgres | 20 / 21 | 95.24% |
| auth/store/postgres | 197 / 252 | 78.17% |
| auth/store/postgres/ent | 1102 / 4653 | 23.68% |
| auth/store/postgres/ent/credential | 12 / 104 | 11.54% |
| auth/store/postgres/ent/enttest | 0 / 26 | 0.00% |
| auth/store/postgres/ent/hook | 0 / 70 | 0.00% |
| auth/store/postgres/ent/identity | 19 / 155 | 12.26% |
| auth/store/postgres/ent/internal | 3 / 3 | 100.00% |
| auth/store/postgres/ent/migrate | 9 / 15 | 60.00% |
| auth/store/postgres/ent/predicate | 0 / 0 | N/A (no statements) |
| auth/store/postgres/ent/runtime | 0 / 0 | N/A (no statements) |
| auth/store/postgres/ent/user | 20 / 140 | 14.29% |
| auth/store/postgres/migrate | 3 / 4 | 75.00% |
| auth/store/postgres/schema | 3 / 10 | 30.00% |

Stable GoLand-importable profiles and HTML remain in
internal/reports/coverage-database.out/.html and coverage-auth.out/.html; detailed
unit evidence lives under
internal/reports/coverage/modules/{database,auth}. Live PostgreSQL branches and
the generated CRUD/hook/helper surface need additional meaningful coverage; running
the current integration suite alone is not assumed to satisfy every package gate.

## Remaining acceptance work and RBAC readiness

Trusted dev/CI must execute the PostgreSQL integration suites and combined coverage,
resolve failures/coverage debt, rehearse the baseline against the actual deployment
schema and complete owner source review before production acceptance. Nontransactional
DDL, account/tombstone retention, custom provisioning approval policy and a shared
browser transaction store remain explicit application/deployment responsibilities.
No unsafe automatic fallback or placeholder implementation claims otherwise.

The existing independently owned RBAC schema proposal remains in
`developer/design/rbac.md`: stable user UUID references, roles/permissions/join
relationships, tenant/open-policy questions, explicit external-group mappings and
cache invalidation. No RBAC tables/engine were created. The architectural foundation
is implemented, but persistence verification and source review remain prerequisites
before beginning RBAC implementation.
