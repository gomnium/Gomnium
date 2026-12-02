# Auth ORM migration preparation — 2026-10-29

Status: reusable compiler extensions and a schema-equivalent candidate are
implemented. **The production Auth UserStore migration is not complete.** The
working adapter is retained under the task's explicit safe-fallback instruction.
Trusted PostgreSQL execution must precede promotion and adapter replacement.

## 1. ORM schema capabilities

The compiler now supports assigned UUID primary keys, optional immutable/mapped
UUID IDs, and a validated assigned immutable UUID shared primary/foreign key with
a hasOne inverse. Create rejects missing assigned IDs. The shared-key generator
hook binds Ent's FK descriptor to ID using the same public generation mechanism
already used by Auth. Facade shared-key associations have no reassignment methods;
reads, predicates and eager loading remain available.

`generate.Options.Metadata` associates typed build-time policy with declared
models. It supports type-checked PostgreSQL text/timestamptz overrides, the closed
ClockTimestamp database-default selector, named native Ent CHECK expressions,
ordered composite/partial indexes, and exact owning-edge FK symbols. Metadata
symbols are ASCII identifiers limited to 63 bytes to prevent PostgreSQL truncation.
Unknown references, duplicate index names/fields and incompatible types/defaults
fail before publication. `Options.Upsert` enables native conditional upsert
builders; it supplies no implicit merge policy.

CHECK and partial-index expressions are trusted authored native DDL boundaries,
not unrestricted SQL struct tags or runtime configuration. Their SQL is reviewed
as code, not claimed to be sanitized by the compiler. Ent remains the engine.

## 2. Auth model declarations

The candidate declarations are in
`auth/store/postgres/internal/testing/ormmodels/models.go`. User, Identity and
Credential retain the actual production columns, defaults, UUIDs, revision
structures and table names. User has many identities and zero-or-one credential.
Credential.ID maps to user_id and is both the assigned immutable PK and FK.
`internal/tooling/authorm/main.go` owns associated reviewed build-time metadata.
The candidate is private test evidence; it is not used by the production adapter.

## 3. Generated Ent structure

The compiler emits the candidate's schema/models.go, complete native ent graph and
orm_gen.go facade. Model declarations are the candidate's sole authored entity
definitions; the Ent schemas are generated. The generated graph includes native
locking, transaction SQL, schema qualification and conditional conflict builders.

Receipts are not forced into a fabricated entity. Ent composite IDs belong to
edge schemas with edge-field identifiers; authenticated_at is a scalar nanosecond
timestamp. The current facade also assumes a scalar ID. The existing composite
receipt definition and narrow SQL boundary are retained. See
[Ent edge schemas](https://entgo.io/docs/schema-edges/#edge-schema).

## 4. PostgreSQL compatibility results

`TestCandidateORMSchemaDescriptors` passes a recursive equality comparison of the
entire native schema descriptors against the production Auth graph: columns,
order, types, nullability, defaults, checks, indexes, collations, PKs, FK symbols,
references and RESTRICT actions. The generated migrate/schema.go files also match
byte for byte.

`TestCandidateORMOfflineDDL` passes exact byte comparison of Ent/Atlas-generated
PostgreSQL DDL against the reviewed Auth snapshot, appending unchanged receipt
DDL. Its test double supplies only a target version for offline dialect conversion;
it does not simulate SQL execution. **These are offline results, not PostgreSQL
integration verification.** No live database was read or changed.

## 5. Schema and migration changes

None. Both Auth and SCS versioned migration files and atlas.sum files retain their
original SHA-256 hashes. Production desired snapshots are unchanged. No new
migration, reset, drop, baseline of application data or history rewrite occurred.
Offline evidence indicates no DDL migration is needed for the three candidate
entities; actual PostgreSQL equivalence still requires trusted execution.

## 6. UserStore refactoring

Deferred. The existing public UserStore/CredentialStore contracts and production
Store implementation remain intact. Switching ordinary persistence before the
mandatory PostgreSQL equivalence check would violate the migration order.

The next implementation step, after that check, is facade CRUD, queries and
relations in the existing adapter while preserving one actual Ent transaction,
account-first locks, conditional upserts and receipt/revision checks. No dormant
second security adapter was added.

## 7. Duplicate implementation removal

No production code was removed. Removing the reviewed native schemas/graph is
conditional on successful promotion, so the working production definitions remain.
The candidate is explicitly isolated as a private compatibility fixture. After
promotion, remove the obsolete native authored schemas and redundant graph;
do not maintain two production authorities.

## 8. Native SQL exceptions

Keep receipt composite-key DDL, receipt INSERT SELECT and continuity/revision
joins, and bounded tuple/SKIP LOCKED expiry cleanup as narrowly parameterized SQL
on the same Ent transaction. Account locking and conditional upsert policy remain
native Ent operations where required. Atlas and established SCS PostgreSQL storage
retain their existing boundaries. Database still owns connectivity/lifecycle;
borrowed client Close must not close the shared pool.

## 9. Security regressions

Existing unit and race suites pass against the retained production adapter.
No Auth provider, identity/email matching, disabled-account policy, credential
revision, receipt, SCS, Router authentication or revocation implementation changed.

Existing PostgreSQL concurrency, stale-actor, ABA, last-method, credential-race
and revocation tests remain intact but were not executed here. Their execution
against a future refactored adapter is still mandatory; current results do not
certify an ORM-backed UserStore.

## 10. Unit and PostgreSQL tests

Passed scoped verification for ORM, Database and Auth, explicit combined ORM/Auth
race tests, and full verification. Integration-tagged ORM/Auth Go vet passes.
The Auth tagged suite compiles and its selected offline candidate tests pass.

The new TestCandidateORMPostgresCompatibility is ready for trusted Testcontainers
execution. It executes candidate DDL in a fresh database, compares inspected
schema with the immutable existing Atlas history via verified baseline, preserves
an existing account UUID/authentication receipt, and exercises candidate facade
CRUD, shared/nested relationships, partial and zero-value updates, tombstone
uniqueness, FKs/RESTRICT, borrowed Close and mixed facade/SQL rollback.

`make integration MODULE=auth` was refused by the established restricted-agent
guard before Docker access: no integration tests executed. No PostgreSQL service
or alternative SQLite proof was used. Fresh/existing live schema and data
equivalence remain unverified.

## 11. Generation and Atlas verification

Passed make orm-check, make ent-check and make atlas-check. The ORM Make targets
now generate/check both the general fixture and Auth candidate; existing CI uses
those targets. The Auth generator runs inside auth/store/postgres to satisfy Go
internal import visibility. Generation uses the existing staged compile/overlay
and publication rollback pipeline. No generated source was hand-edited.

## 12. Coverage

Final unit-only production coverage:

| Package | Coverage |
| --- | ---: |
| orm | 100.00% |
| orm/ent | 100.00% |
| orm/generate | 93.38% |
| auth | 99.57% |
| auth/github | 94.83% |
| auth/internal/flow | 100.00% |
| auth/ldap | 90.70% |
| auth/local | 95.59% |
| auth/middleware/authentication | 96.00% |
| auth/oidc | 96.15% |
| auth/session | 97.26% |
| auth/session/postgres | 95.24% |
| auth/store/postgres | 77.95% |
| auth/store/postgres/ent | 23.68% |
| auth/store/postgres/ent/credential | 11.54% |
| auth/store/postgres/ent/enttest | 0.00% |
| auth/store/postgres/ent/hook | 0.00% |
| auth/store/postgres/ent/identity | 12.26% |
| auth/store/postgres/ent/internal | 100.00% |
| auth/store/postgres/ent/migrate | 60.00% |
| auth/store/postgres/ent/user | 14.29% |
| auth/store/postgres/migrate | 75.00% |
| auth/store/postgres/schema | 30.00% |

Native predicate/runtime packages have no statements. Production generated code
remains in the denominator. Existing helper/internal-testing exclusions were not
expanded. The new candidate is an executed/compiled private fixture under the
existing fixture policy. Auth persistence's >90% combined target is **not
certified** by these unit-only results. Raw/scoped reports remain ignored under
internal/reports/coverage/modules/{orm,auth}.

## 13. Licenses

The established pinned go-licenses/v2 policy passes for normal and
integration-tagged Go test dependency graphs. No dependencies or licensing policy
changed. Scanner warnings identify assembly whose dependencies cannot be fully
inspected and source-export module version/URL limitations. This Go scan does not
certify other platforms/tags or Zensical/non-Go dependencies.

## 14. Documentation, verification limits and recovery

Auth README/store/schema guide, ORM README/models/tags/generation/Ent integration,
Database README/architecture, developer generation guidance and root AGENTS.md
describe the actual preparatory state and approved exceptions. AGENTS establishes
Gomnium ORM as the standard within supported/verified capabilities, preserving
the explicit production Auth exception until promotion.

Zensical sync/check, all 29 documentation regressions, strict build and site
checks pass: 80 HTML pages with local links, anchors, assets and search validation.
Private loopback preview returned HTTP 200 for the home page and updated Auth/ORM
guides; it was stopped afterward. This is HTTP evidence, not a visual browser
review. No public publication/deployment occurred.

A full-gate rerun initially failed while linking an Ent loader because the
temporary filesystem filled. Task-owned caches were moved to ignored workspace
storage before rerunning. Shared caches, Docker permissions, checks and dependency
manifests were not changed. The final gate result is recorded below.

## 15. RBAC readiness and outstanding work

No RBAC implementation is included or approved by this work. Reusable schema
capabilities are available, but Auth is not yet the first production module on the
facade. Trusted dev/CI must run schema/CRUD integration, then complete the adapter
refactor and run every existing security/concurrency/Router/SCS regression on it,
certify required coverage, remove obsolete schemas/graph, and obtain owner source
review. Do not proceed to RBAC on the basis of offline equivalence alone.

Final full-gate rerun: **PASS**, including formatting, project-wide read-only tidy,
Go vet, unit tests, race tests, normal/integration dependency license policy and
build. The earlier ENOSPC failure is resolved; no checks were disabled.

| Command | Result |
| --- | --- |
| make orm-check | PASS |
| make ent-check | PASS |
| make atlas-check | PASS |
| make verify MODULE=orm | PASS |
| make coverage MODULE=orm | PASS, unit only |
| make verify MODULE=database | PASS |
| make verify MODULE=auth | PASS |
| make coverage MODULE=auth | PASS, unit only; does not certify combined target |
| go test -race ./orm/... ./auth/... | PASS |
| go vet -tags=integration ./orm/... ./auth/... | PASS, no containers |
| go test -tags=integration ./auth/store/postgres -run '^TestCandidateORM(OfflineDDL|SchemaDescriptors)$' | PASS, offline tests only |
| make verify | PASS, final complete rerun |
| make integration MODULE=auth | REFUSED by restricted-agent guard; no containers accessed |
| Documentation sync/check/test/build/check-site | PASS |

Commands used task-owned writable GOCACHE/GOMODCACHE overrides because the shared
home caches are read-only in this environment. The original caches remain intact.

Trusted follow-up commands include make integration MODULE=auth, make integration
MODULE=orm and make coverage MODULE=auth INTEGRATION=1 (also ORM combined coverage).
Passing candidate integration is the prerequisite for starting the production
adapter switch; rerun those security gates after that switch before removal of
old code. This report does not assert that those future steps have passed.
