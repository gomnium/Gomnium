# ORM v1 review fixes and generator finalization — 2026-10-29

This report covers the follow-up source review. The Ent architecture, Database
connectivity boundary, existing Auth adapter and production data are preserved.
The implementation is ready for owner review; trusted Docker integration remains
unexecuted in this restricted environment.

## 1. Fixes and modified files

Implemented deterministic package-directory generation with cross-file relation
resolution, consistent nil validation, complete staged generation/build checking,
owned-file publication rollback, a small explicit transactional CreateGraph API,
and schema/collation/sensitivity metadata extensions. Added targeted regressions
and refreshed the canonical documentation and repository conventions.

Handwritten files changed or added:

```text
AGENTS.md
Makefile
internal/tooling/orm/main.go
internal/tooling/docs/developer/design/orm-ent-model-facade.md
internal/tooling/docs/developer/reviews/orm-v1-finalization-2026-10-29.md
orm/query.go
orm/orm_test.go
orm/generate/generate.go
orm/generate/source.go
orm/generate/pipeline.go
orm/generate/publish.go
orm/generate/check.go
orm/generate/paths.go
orm/generate/facade.go
orm/generate/schema.go
orm/generate/generate_test.go
orm/generate/review_test.go
orm/internal/testing/models/models.go
orm/internal/testing/models/user.go
orm/internal/testing/models/order.go
orm/internal/testing/models/address.go
orm/internal/testing/models/role.go
orm/internal/testing/models/permission.go
orm/internal/testing/models/account.go
orm/internal/testing/models/facade_test.go
orm/internal/testing/scenarios/scenarios.go
orm/README.md
orm/code-generation.md
orm/models.md
orm/relations.md
orm/transactions.md
orm/crud.md
orm/fields-and-tags.md
orm/ent-integration.md
orm/migrations.md
```

Owned schema/facade/native Ent artifacts were regenerated; their changed file
list appears at the end. Zensical pages/manifest were synchronized through the
existing allowlist; no new public guide or navigation entry was needed.
`auth/`, `database/`, `legacy/`, their migration histories, LICENSE, go.mod and
go.sum were not edited in this review. No dependency or license-policy changes.

## 2. Final multi-file generation API

Options.Source now accepts either a local package directory or an explicit Go
file. The remaining options keep their existing names and meanings:

```go
generate.Options{
    Source:       "models", // or "models/models.go" for explicit-file mode
    SchemaTarget: "models/schema",
    EntTarget:    "models/ent",
    EntPackage:   "example.com/shop/models/ent",
    Output:       "models/orm_gen.go",
}
```

Use generate.Generate(options) to publish or generate.Check(options) to validate.
Paths belong to the source module and EntPackage must match EntTarget's actual
import path. Directory mode selects authored files in one package, not recursive
subpackages. Files retain separate import scopes. Discovery sorts files and the
combined models; relations resolve after all models are collected. Known ORM/time/
UUID import aliases work. Duplicate declarations, mixed packages, model aliases/
derived types/generics, platform/build-dependent models and unsupported declarations
are rejected. Generated, test, hidden and underscore-prefixed sources are ignored;
build-constrained helper programs without models are ignored. Source/output
symlinks and non-regular source/output files are rejected.

The private User, Order, Address, Role, Permission and Account declarations now
live in separate files. The five-model discovery regression changes filename/
iteration order and proves the complete generated graph stays byte-identical.
Explicit-file UUID/self-edge generation remains compiled and checked.

Commands: make orm-generate, make orm-check. The fixture go:generate selects `.`;
the check target runs from the permitted internal import parent. Independent
processes must use independent working directories/output sets; Ent uses `.entc`
scratch space. Calls in one process are serialized. Source files must stay stable
for the generation run.

## 3. Generated model API safety and changes

First explicitly checks model, facade client and native graph configuration before
querying. Create/Update/Delete/Purge, association methods, query factories/executors,
Begin/WithTx/Close and the new CreateGraph use consistent configuration guards.
Malformed native graphs with absent entity clients are rejected. Nil Set receivers
report configuration failure before invalid-ID checks. Tx.Commit/Rollback reject
nil/unconfigured wrappers; Tx.Client returns nil for an unconfigured wrapper, which
facade methods reject with orm.ErrConfiguration. Native completed-transaction I/O
errors continue to propagate.

Selection handles nil receivers, nil executors and typed-nil executors. Branching
preserves the first error, including ErrConfiguration when later arguments are
invalid. Unexpected operational failures/panics remain visible; no generic recover
converts them to successful/empty operations. Native Ent access remains an advanced
trusted API, not an attempt to wrap every native method.

New generated signature:

```text
CreateGraph(ctx context.Context, client *Client,
    build func(tx *Client, parent *Model) error) error
```

The concrete receiver/callback use each generated model's type. Existing CRUD,
collection-query and association signatures remain intact. Single-model graphs
without relations now omit the unused native predicate import; the staged compiler
caught and verifies that previous template defect.

## 4. Generation failure and rollback guarantees

Generate and Check share the same pipeline:

1. Validate source selection, declarations, target ownership and module paths.
2. Emit/load schemas and generate the entire native Ent graph in private staging.
3. Keep generated schema imports canonical, then compile the complete resulting
   model package and graph with Go's build overlay. Overlay deletions remove
   obsolete owned files from validation, without changing the real artifact set.
4. Generate prepares all replacement files/backups before publishing. Check only
   compares the full resulting set, including stale schema and native graph files.

Model/Ent/build-validation failures leave owned outputs untouched, including on a
first generation. Handwritten non-Go files survive. Authored Go inside exclusive
output directories causes a safe refusal, never overwrite. Obsolete generated Go
files are removed only on successful publication. Symlink and output-ownership
checks run before preparation/publication; concurrent edits to owned outputs are
rejected rather than overwritten.

Each replacement uses a same-directory atomic rename. A publication error restores
already applied changes, file bytes and permissions. If rollback itself fails,
the returned error includes both failures and recovery paths, and backup copies
are retained. Regression tests inject failures after multiple replacements and
during rollback and verify recovery data. This is not a cross-directory filesystem
transaction: a process crash/forced termination, a rollback filesystem failure or
concurrent readers can observe intermediate state. Quiesce readers and serialize
generation. No crash-atomic multi-path guarantee is claimed.

## 5. Relation behavior and graph persistence

Reviewed legacy eager graph creation/update again: legacy automatic updates can
interpret absent relations as deletions and contain soft-delete/callback TODOs.
That behavior was not reintroduced.

CreateGraph is a compact composition over the existing native Ent transaction:
it creates the parent, supplies its populated ID to the callback, and lets the
caller explicitly create children, assign FKs and mutate associations. The parent
receiver is replaced only after commit succeeds; supported pointer/byte fields are
detached before validation. Errors/panics roll back; callback-owned child Go values
must be discarded. External side effects are not rewound and failed commits can
have unknown remote outcomes. Custom isolation/default-field selection uses WithTx.
There is no implicit traversal, upsert, graph synchronization or nested transaction.

HasOne, HasMany, BelongsTo, ManyToMany and self-relations remain native Ent edges.
Loaded-empty differs from unloaded via Model.Loaded. Omitted/filtered slices and
nil singular values do not mutate relations during Update. Explicit Remove/Set-zero
detach; Replace explicitly replaces association sets. Child deletion is separate.
Occupied optional one-to-one replacement requires explicit clear/set inside one
transaction; direct Set may correctly fail its unique constraint. Regression tests
verify that constraint, preservation of detached children, omitted loaded edges,
all supported relation kinds, nested eager loading and graph rollback.

## 6. Auth compatibility matrix and small extensions

The complete feature-by-feature matrix is canonical in
[Ent Integration](../../../../../orm/README.md#auth-schema-compatibility).
It compares actual Ent declarations, desired PostgreSQL DDL, account/receipt and
SCS migration SQL, the shared-key generation hook and security-sensitive Store
transactions. Its five classifications and implementation status are explicit.

| Capability | Current result |
| --- | --- |
| UUID keys, scalar revision/timestamp/tombstone fields | Directly supported; application state policies are not automatic ORM policy |
| Named composite unique / ordinary indexes | Directly supported, preserving field order |
| Required/inverse UUID relations and RESTRICT | Directly supported; exact FK symbols still need an extension |
| Qualified SQL namespaces | Small extension implemented: schema:identifier on every model in a qualified graph |
| Column collations | Small extension implemented: collation:identifier on strings; actual PostgreSQL C collation verified |
| Readable native-sensitive fields | Small extension implemented: sensitive flag; distinct from writeonly, with explicit facade JSON/logging ownership |
| PostgreSQL text/timestamptz overrides, partial indexes, DB expressions/defaults, every named CHECK | Native Ent support exists; struct compiler does not yet expose exact equivalents |
| Assigned immutable Credential PK stored in user_id and simultaneously FK | Not represented by current ID grammar; existing native generation hook must be preserved |
| Receipt composite PK and SCS string PK | Not currently compiler-supported; SCS remains library-owned |
| Native row locking / same Ent/raw-SQL transaction | Available; adapter retains its account-first policy and conditional updates |
| Receipt INSERT SELECT, continuity/ABA joins, bounded SKIP LOCKED cleanup | Retain narrowly scoped PostgreSQL SQL in the same actual transaction |
| Conditional upsert generation, exact FK symbol metadata | Small future extensions assessed, not enabled silently in this review |

Schema/collation options accept identifiers and sensitive is a flag. No arbitrary
user-supplied SQL execution or SQL-expression parser was added to model tags.
Native sensitivity affects native Ent rendering; readable facade fields still
need authored serialization/logging policy, e.g. json:"-".

## 7. Required future Auth migration steps

No Auth persistence migration was started. Before one is authorized:

- Review assigned/shared PK-FK binding and receipt composite-key representation;
  retain SCS ownership and the existing credential shared-key generation semantics.
- Expose the required native annotations and exact constraint/index/default/type
  metadata through typed build-time extensions with one authoritative model source.
- Prove desired schema equivalence against disposable migration references,
  including every C collation, partial predicate, check, clock expression, PK/FK,
  index/symbol and restrict action. Keep Atlas histories/checksums/baseline rules.
- Preserve all account-first locking, revisions, tombstones, last-method checks,
  ownership, stale actor/ABA/session/disabled-user guarantees together with narrow
  receipt SQL and actual Ent transaction identity.
- Run the existing trusted PostgreSQL security/migration contracts, races,
  generation/integrity and coverage gates before owner review/approval.

The conventions do not impose an unconditional adapter rewrite. No production
RBAC model/table or evaluation engine was added.

## 8. Test and integration results

Passed:

- make orm-check
- make verify MODULE=orm
- make coverage MODULE=orm
- go test -race ./orm/...
- make verify MODULE=auth
- make verify (all six full-project gates, including dependency licenses)
- make ent-check atlas-check
- make test-tools: 40 verification + 7 coverage regression tests
- Documentation: 29 regressions, deterministic sync/check, strict Zensical build
  and site/link/anchor/asset/search validation across 80 HTML pages.

Generator regressions cover cross-file discovery/relations/order, explicit files,
malformed/unsupported sources, aliases, metadata validation, Ent failures, staged
facade compilation failures, stale schema/client files, authored protection,
symlinks, repeated generation, failed publication and failed rollback recovery.
Nil tests cover model/client/native/transaction/query/executor boundaries and
unexpected-panic visibility. Existing CRUD/zero/partial/validation/soft-delete/
hooks/eager/relations/raw-SQL/ownership contracts are preserved.

Ten real PostgreSQL 17.11 scenario groups passed under the race detector in the
existing task-owned disposable local cluster. This adds explicit all-relation
graph commit/rollback, one-to-one constraint/detach semantics, explicit public
namespace queries with search_path=pg_catalog, installed C collation and native
sensitive-field behavior. No Docker or privileged account was used, no TCP listener
or application/developer database was involved, and the cluster was stopped. The
temporary machine-specific launcher was removed from source.

The committed integration-tag Testcontainers suite compiles with no test functions
executed. **Trusted Docker-backed PostgreSQL tests were not executed as agent.**
Run make integration MODULE=orm and make coverage MODULE=orm INTEGRATION=1 in
trusted dev/CI. This local database evidence is separate from that outstanding gate.

## 9. Coverage and reproducibility

Final unit production coverage:

| Package | Covered / statements | Coverage |
| --- | ---: | ---: |
| orm | 188 / 188 | 100.00% |
| orm/ent | 4 / 4 | 100.00% |
| orm/generate | 720 / 780 | 92.31% |

Every production package exceeds 90%. Existing ormtest/private-fixture exclusions
remain instrumentation-only; their tests still run. No coverage denominator or
license policy was weakened. Application generated production code remains
production instrumentation. No combined unrun container coverage is claimed.
Generation checks validate complete schemas, native graph, facade, stale outputs
and compile consistency without rewriting tracked outputs. No staging import/path
escapes into generated source.

## 10. Remaining blockers to freezing

Owner source review and the trusted Docker integration/combined-coverage gate
remain. The supported compiler subset is explicit: no polymorphic edges, arbitrary
custom GoType/Scanner/Valuer types, composite keys, custom join columns, SQL-expression
tags or implicit graph synchronization. The multi-path publication crash boundary
is documented; ordinary failure rollback is tested. These limitations must be
accepted as the v1 contract before freezing. Full Auth entity migration remains
blocked by the matrix requirements and requires separate authorization; future
RBAC remains deferred.

## Regenerated owned files changed by this review

```text
orm/internal/testing/models/orm_gen.go
orm/internal/testing/models/schema/models.go
orm/internal/testing/models/ent/account.go
orm/internal/testing/models/ent/account/account.go
orm/internal/testing/models/ent/account/where.go
orm/internal/testing/models/ent/account_create.go
orm/internal/testing/models/ent/account_delete.go
orm/internal/testing/models/ent/account_query.go
orm/internal/testing/models/ent/account_update.go
orm/internal/testing/models/ent/address/where.go
orm/internal/testing/models/ent/address_create.go
orm/internal/testing/models/ent/address_delete.go
orm/internal/testing/models/ent/address_query.go
orm/internal/testing/models/ent/address_update.go
orm/internal/testing/models/ent/client.go
orm/internal/testing/models/ent/internal/schemaconfig.go
orm/internal/testing/models/ent/migrate/schema.go
orm/internal/testing/models/ent/mutation.go
orm/internal/testing/models/ent/order/where.go
orm/internal/testing/models/ent/order_create.go
orm/internal/testing/models/ent/order_delete.go
orm/internal/testing/models/ent/order_query.go
orm/internal/testing/models/ent/order_update.go
orm/internal/testing/models/ent/permission/where.go
orm/internal/testing/models/ent/permission_create.go
orm/internal/testing/models/ent/permission_delete.go
orm/internal/testing/models/ent/permission_query.go
orm/internal/testing/models/ent/permission_update.go
orm/internal/testing/models/ent/role/where.go
orm/internal/testing/models/ent/role_create.go
orm/internal/testing/models/ent/role_delete.go
orm/internal/testing/models/ent/role_query.go
orm/internal/testing/models/ent/role_update.go
orm/internal/testing/models/ent/runtime.go
orm/internal/testing/models/ent/user/where.go
orm/internal/testing/models/ent/user_create.go
orm/internal/testing/models/ent/user_delete.go
orm/internal/testing/models/ent/user_query.go
orm/internal/testing/models/ent/user_update.go
```
