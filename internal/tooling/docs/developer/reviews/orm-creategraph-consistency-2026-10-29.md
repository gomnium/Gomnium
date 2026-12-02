# CreateGraph returned-parent consistency — 2026-10-29

## Exact change

The generated helper captures the created primary key before calling the mutable
parent callback. After a successful callback it reloads that original key through
the same native Ent transaction into a separate model value. Only a successful
commit publishes that refreshed value to the caller.

Unsaved ID/scalar/pointer/byte-slice edits cannot masquerade as persisted values.
Legitimate ORM updates, zero-value updates and SQL using the transaction client
are reflected. The return value has fresh readable scalars and snapshots; write-only
fields remain unreadable and relations remain unloaded. Child and association
writes retain their existing explicit transaction semantics. A retained callback
pointer does not alias the returned model's mutable scalars.

The refresh includes a legitimately soft-deleted row. Physical deletion/re-keying
of the original row or other refresh failure aborts before commit and rolls back
graph writes. Callback errors/panics and commit errors preserve the caller's
receiver. Failed commits retain native Ent's potentially unknown remote outcome;
no automatic retry or post-commit read is introduced. The returned snapshot is
the final parent read in the transaction, not a guarantee against later writers.

## Modified files

- `orm/generate/facade.go`: generated CreateGraph logic and GoDoc.
- `orm/internal/testing/models/orm_gen.go`: regenerated helpers for all six models.
- `orm/internal/testing/scenarios/create_graph.go`: real PostgreSQL regressions.
- `orm/internal/testing/scenarios/scenarios.go`: registers the new regression group
  in the existing shared PostgreSQL/Testcontainers suite.
- `orm/internal/testing/models/facade_test.go`: unit tests for the captured lookup
  ID, successful refresh, failed refresh, missing parent and failed commit.
- `orm/README.md`, `orm/relations.md`, `orm/transactions.md`, `orm/crud.md`:
  callback/persistence/refresh/return semantics.
- `AGENTS.md`: verified CreateGraph consistency convention.
- This review report; generated Zensical copies/manifest were synchronized from
  canonical documentation through the existing allowlist.

No Auth, Database, RBAC, schema or existing migration files changed. Native Ent
artifacts beyond the model facade remain unchanged. Dependencies/licenses and
coverage instrumentation policy remain unchanged.

## Verification results

Passed all requested repository commands:

```sh
make orm-generate
make orm-check
make verify MODULE=orm
make coverage MODULE=orm
go test -race ./orm/...
make verify
```

Full verification includes formatting, read-only module tidy, vet, unit tests,
race tests, dependency licenses and build. The generation check rebuilds and
compares the complete staged artifact set; existing generator regression tests
also verify repeated generation consistency.

The new real PostgreSQL regressions passed with the race detector in a disposable
local PostgreSQL 17.11 cluster: unchanged/zero/other-row ID mutations, unsaved scalar
edits, saved zero-value updates plus later unsaved edits, transaction SQL, UUID/
mutable fields, retained callback pointers, callback failure/rollback, failed
parent refresh/child rollback and legitimate soft deletion. Existing graph,
relations, hooks, eager loading, transaction and ownership scenarios still passed.
The cluster was stopped and its temporary machine-specific launcher removed.

The integration-tagged suite compiles (`go test -tags=integration -run '^$'
./orm/...`), but **trusted Docker-backed execution was not performed**. AGENTS.md
forbids this restricted agent from running Docker or becoming dev. The committed
Testcontainers entry point includes the new scenarios; run `make integration
MODULE=orm` in trusted dev/CI before freezing.

Documentation: 29 regressions passed, deterministic sync/check passed, strict
Zensical build and site/link/anchor/asset/search checks passed across 80 HTML pages.

| Production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| orm | 188 / 188 | 100.00% |
| orm/ent | 4 / 4 | 100.00% |
| orm/generate | 720 / 780 | 92.31% |

Private generated fixtures and contract helpers retain the existing exclusion
from instrumentation, not test execution. No unrun integration coverage is claimed.

Stop for owner source review and the outstanding trusted container gate.
