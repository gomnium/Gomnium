# Grid v1 final hardening handoff — 2026-10-31

The four source-review fixes are implemented. Available scoped/full verification,
race, coverage, generation/Atlas and documentation checks pass. The existing Grid
pipeline was preserved. Stop for owner source review. Actual PostgreSQL/Testcontainers
execution and PostgreSQL timing remain unverified in this restricted session.

## 1. Changed files and scope

Handwritten runtime changes:

- auth/rbac/bulk.go: Check, BulkStore, CheckMany, bounded validation and one-union
  evaluator; auth/rbac/store/orm/store.go: one-transaction batch implementation.
- controller/bindings.go: finalized authored BindingIdentity inspection.
- grid/authorization.go: optional BulkPolicy and operation/session-bound decisions.
- grid/identity.go: explicit identity configuration, canonical/opaque keys, bounds
  and duplicate/missing/error handling.
- grid/policy.go, query.go, actions.go, types.go, config.go, validate.go, orm.go,
  relations.go and templates.go: integrate the four changes into the existing flow.

Tests and examples:

- auth/rbac/bulk_test.go and store/orm/bulk_test.go; existing real PostgreSQL RBAC
  integration tests now compare single/bulk, concurrent snapshots and revocation.
- controller/bindings_test.go: immutable/finalized identity checks.
- grid/authorization_test.go, identity_test.go and binding_identity_test.go.
- Updated existing grid/config_test.go, grid_test.go, contract_test.go,
  example_test.go and postgres_integration_test.go to use real action identities,
  explicit keys and separate ordering. Goldens are grid/testdata/{schema,page}.json.
- grid/performance_integration_test.go: real-store/ORM instrumentation, not executed here.
- Private existing models add immutable unique Employee.PublicID UUID and a
  48-field WideEmployee proof in grid/internal/testing/models/wide.go. Their native
  Ent/schema/facade artifacts were regenerated through the existing compiler.

Documentation changes:

- Grid README, configuration, frontend-schema, actions, controller-actions,
  security, pagination, sorting, custom-sources, orm-integration, field-types and
  employee-example guides; new row-identity guide.
- Controller metadata guide; RBAC README/field-authorization and ORM-store README.
- Explicit documentation allowlist/navigation/regressions, synchronized pages,
  docs/zensical.toml/manifest, root AGENTS.md and developer status.

No new dependency, production ORM scalar type, RBAC schema/migration, role model,
global permission cache, CRUD endpoint or frontend application was introduced.
Legacy remains untouched. Git metadata is inaccessible; git status/diff could not
be obtained, and no Git history/configuration/publication action was performed.

## 2. Final bulk authorization API

```go
type rbac.Check struct {
    Match rbac.Match
    Keys  []string
}
decisions, err := authorizer.CheckMany(ctx, principal, []rbac.Check{
    {Match:rbac.All, Keys:[]string{"employees:read","employees.first_name:read"}},
    {Match:rbac.All, Keys:[]string{"employees:read","employees.salary:read","employees.salary:export"}},
})
```

Results correspond by index. Empty/missing grants deny. Limits are 4096 checks,
16384 total key references and the existing 64 keys per check. Shape, key syntax,
limits and cancellation are checked before I/O. Errors or malformed result lengths
produce no usable partial decisions. Caller/store slices are detached.

Optional `rbac.BulkStore.CheckMany` is implemented by the production ORM store.
It reuses the actual existing Ent transaction, lockActor and shared policy lock,
then loads effective inherited/multiple-role grants once. `Check` delegates to that
same implementation for one check. Existing Store implementations retain individual
Check fallback. They remain correct but do not acquire a single-snapshot/one-
transaction guarantee; wrappers should forward the optional capability explicitly.

`grid.Policy.Allow` is retained. Optional `grid.BulkPolicy.AllowMany` takes a bounded
[]Access inventory. RBACPolicy composes exact resource/read/operation prerequisites
into CheckMany. Grid caches only the indexed boolean decisions inside the current
operation, keyed by immutable Grid instance and bound to the exact trusted Auth
SessionRecord. Unknown/missing decisions are false, not permission to fall back to
an unrelated grant. Existing custom Policies retain individual calls.

Schema, Query, ExportPage, Options and ApplyTemplate start fresh scopes. Internal
template/selector helpers reuse that operation's scope; each involved target Grid
gets its own validated batch. Independent calls, reused caller contexts and
principals cannot share decisions. No decisions live on Grid, RBACPolicy, sessions,
roles or a global cache.

## 3. Before/after operation counts and benchmark evidence

The representative test has 48 configured fields, 25 returned records, three active
filters, two user sort fields and three enabled row actions. ID and salary are not
normally readable; explicit identify authority provides keys. A wrapper hiding only
the optional BulkPolicy capability provides the individual-call baseline on the
same hardened Grid, source, predicates and permissions. It isolates the bulk change;
it is not a benchmark of an old historical binary.

| Operation | Individual compatibility path | Bulk path |
| --- | ---: | ---: |
| Schema authorization-store calls | 284 | 1 |
| Page-query authorization-store calls | 287 | 1 |

The ORM store performs one transaction per nonempty Check/CheckMany call. A unit
test scripts exactly one Begin, account validation, receipt validation, shared policy
lock, assignment/hierarchy/grant read and Commit for **300** decisions. Repeating
that transaction per field would fail its SQL-driver expectations. Thus the common
production-store path changes the above transaction contract from hundreds of
single checks to one batch. These are unit/store-contract measurements, not observed
live PostgreSQL transaction or latency measurements.

Final benchmark command:

```sh
go test ./grid -run '^$' -bench BenchmarkGridAuthorization -benchmem -benchtime=500ms -count=1
```

Go 1.27.3 linux/arm64, in-memory authoritative-grant test store:

| Metric per page query | Individual | Bulk |
| --- | ---: | ---: |
| Total time | 5,123,424 ns | 2,298,032 ns |
| Time inside authorization store | 2,564,880 ns | 39,345 ns |
| Authorization-store calls | 287 | 1 |
| Allocated bytes | 5,518,876 | 1,768,935 |
| Allocations | 20,060 | 19,421 |

These are local microbenchmark results, not PostgreSQL performance claims or a
statistical latency guarantee. Logs and operation-count evidence are ignored under
internal/reports/grid-hardening-{benchmark-final,operation-counts}.log.

The tagged `wide PostgreSQL authorization metrics` subtest uses the actual ORM RBAC
store, two assigned roles, current Auth principals, 48 native scalar fields, 250
seeded records and a source restriction. It measures Schema/Query wall time,
authorization time and store transactions for individual versus bulk. A separate
source counter asserts exactly one Ent COUNT and one page SELECT (no includes or
row-action I/O). It checks hidden ID/salary projection and stable row keys. It is
compiled/vetted but **not executed** here, so no PostgreSQL timings are reported.

## 4. Freshness, revocation and concurrency

Every batch revalidates the trusted Auth principal against server-side account and
receipt continuity. Existing disabled/deleted accounts, credential revisions,
tombstones, stale receipts and unlink/relink history remain protected by the same
lockActor/continuity code. No client role/permission input is accepted.

Account-first shared locks and the existing shared policy lock retain their ordering.
Effective roles/grants are read while policy writers are excluded; one batch cannot
mix ancestry/grants across concurrent edits. Multiple-role/ancestor unions and
additive exact-key semantics remain unchanged; there is no new negative ACL engine.
Store/commit/shape errors fail closed. A concurrent revocation may finish after an
already-authorized snapshot is obtained; the in-flight Grid operation may finish,
and the next independent operation revalidates. Grid source I/O is not made atomic
with the Auth/RBAC transaction. Executing Controller actions must check again.

Tests cover equivalence, limits, empty/missing grants, malformed provider output,
caller ownership, cancellation, user/request isolation and one-operation reuse.
SQL-driver tests cover multi-role hierarchy union, disabled/deleted/stale actors,
uninitialized/revoked grants and query/commit failure. Tagged real persistence tests
compare bulk/single throughout existing inheritance/revocation scenarios, reject
stale/disabled/deleted principals and race grant mutations against 128-decision
batches to assert a consistent snapshot. Trusted execution is still required.

## 5. Controller identity validation

`BoundAction.Identity() (controller.BindingIdentity, error)` returns authored
ControllerID/ActionID only after successful collection finalization. Existing
`Binding(routeName)` still proves installation by that binding. Grid checks both,
plus placement and duplicate mappings, during New even for disabled actions.

Config.ControllerID defaults to Grid ID. Action.ControllerID is an explicit override
for a genuinely different owning Controller. Action.ID must match the actual action.
A deliberate alias such as `download_csv` -> `export` uses `AliasFor:"export"` and
must match the actual authored binding. Duplicate Controller/action/route mappings
reject. A delete action pointing to edit without AliasFor fails immediately.
Function pointers, reflection, method names or route-name similarity never infer
identity. Ordinary Controller actions need not be referenced by a Grid.

## 6. Row identity API and JSON

```go
Identity: &grid.Identity{
    Fields:[]string{"public_id"},
    Resolve:func(ctx context.Context, actor auth.Principal, row grid.Row)(string,error){
        return row["public_id"].(string),nil
    },
},
```

Each dependency needs Read OR explicit IdentityPermission (`identify`). This is
purpose-specific authority for the configured resolver; it grants no normal field
metadata/value/filter/sort/export access. Without Resolve, Grid returns a transparent
canonical typed scalar/tuple string (integer, UUID, string or enum), such as
`g1:[["string","eu"],["integer","42"]]`. It is not encryption or a token.
With no Fields, the source's single primary field is the deliberate default.
Prefer a stored immutable public UUID when private database IDs are inappropriate.

The actual updated Employee wire fixture returns:

```json
{
  "key":"a0000000-0000-4000-8000-000000000042",
  "values":{
    "active":true,"birth_date":"1990-01-02T00:00:00Z","department_id":7,
    "first_name":"Anna","status":"archived"
  },
  "actions":{
    "delete":{"enabled":false},
    "edit":{"enabled":false,"reasonKey":"employees.archived"}
  }
}
```

The source numeric ID and salary are absent from metadata and Values. PublicID is
also absent as an ordinary field; identify permission permits only the configured
UUID key resolver. The fixture uses page 2, pageSize 25, count 237/10 pages. Full
actual schema/page JSON is in grid/testdata and the published Employee guide.

Nil Identity emits no keys. Enabled row/selection actions and row-selection UI
require Identity at setup. Current key-exposure denial suppresses those actions/UI
before callbacks. Keys do not become columns or permissions. Callbacks retain only
their declared read/internal dependencies and can inspect technical IDs without
publishing them. Key fields do not collide with ordinary fields under Values.

Sources/resolvers promise global uniqueness/stability; bounded checks reject missing,
invalid, empty, oversized and duplicate keys within each fetched page/lookahead.
There is no unbounded uniqueness scan or global seen-key cache. Arbitrary callback
stability across independent pages cannot be proven by Grid. Identifiers have at
most eight components and a 2048-byte public key bound. Resolver input is detached
and purpose-authorized. Errors fail the page closed; cancellation is preserved.
Opaque IDs are identifiers, never authorization credentials. Exports do not
implicitly publish keys. Endpoints must independently authorize the referenced row.

## 7. Separate deterministic ordering

Description.StableOrder is a server-defined unique tuple. A single unique Primary
is accepted as a compatible shorthand without requiring public Sortable. Missing
ordering capability rejects setup; custom sources can use string/UUID/composite
identifiers rather than integer IDs.

Criteria.Sort contains only permitted user/default sorts (including validated source
mappings); Criteria.StableOrder is the frozen technical suffix. The ORM adapter
appends its own generated primary-key order unless that key already participates
in public ordering. It never takes a technical expression from HTTP. Public field
Sortable(false), hidden columns, denied read and denied Sort grants do not disable
technical stability. They still reject client attempts to sort/filter/project that
field. Direction subsets and mapped source directions constrain UI/default sorts.
Neither schema/defaultSort nor Page.applied exposes technical ordering.

Tests traverse 300 rows under duplicate sort values with 10/25/50/100 page sizes,
exercise hidden/unsortable/read-denied keys, UUID/string/composite custom sources,
and assert actual generated Ent SELECT ORDER BY before LIMIT/OFFSET. Offset
consistency under concurrent inserts/deletes is unchanged; cursor/snapshot
pagination is not promised.

## 8. ORM field-type coverage and follow-up

| Type | Native ORM | Explicit Grid narrowing | Custom Source / next step |
| --- | --- | --- | --- |
| Integer / float | Yes, supported primitive widths | Capabilities/validation | Supported; floats are not exact money |
| DateTime | Yes, time.Time/pointer/timestamptz | Presentation only | Supported, RFC 3339 |
| Date-only / time-only | No dedicated declaration | Actual ISO date/HH:MM:SS string can narrow, with real source operator subset | Custom source today; separate ORM storage/codec/predicate review |
| Precision-safe decimal | No | Cannot invent numeric decimal semantics on float/string | Custom decimal string/source operations; separate exact-type/Ent/precision review |
| Enum | No native enum declaration | String + explicit accepted Values; storage remains string | Custom source; separate model/DB enum constraints follow-up |
| Set/multiselect | No | Cannot invent membership on a scalar | Custom string array; separate storage/Ent predicate follow-up |
| JSON | No supported native declaration | No fake scalar JSON operators | Custom whole-value JSON; separate shape/codec/Ent review |
| BelongsTo / HasOne / HasMany / ManyToMany | Yes, actual edges/FKs | Explicit scoped filters/selectors | No implicit nested collection loading |

There is no date-name heuristic or new ORM inside Grid. Basic scalar/edge metadata
was already correct for these distinctions, so no broad compiler type extension was
needed. New public-UUID/wide fixtures use existing supported features. The published
field-types guide documents exact limits and next steps.

## 9. Compatibility

Policy.Allow, Store.Check, existing RBAC Check/CheckAll/CheckAny, Source Fetch/Counter,
Controller registrations, explicit CRUD, Renderer exports and saved-template storage
boundaries remain. Optional bulk interfaces preserve safe fallbacks for existing
implementations/wrappers. JSON gains optional Record.key and Schema.rowKey; Values
and Actions retain their envelope structure.

Intentional setup hardening: enabled row/selection actions now require explicit
Identity; bindings must match actual authored identities unless explicitly aliased;
Controller ownership must be declared when different from Grid ID. Custom sources
must provide a stable tuple or unique primary. A public primary key need not be
Sortable. Saved schema hashes/permissions are revalidated as before; identity or
metadata changes may invalidate saved templates rather than restoring authority.

## 10. Executed checks and coverage

Successful commands on final runtime/generated code (Go 1.27.3 linux/arm64):

- make verify MODULE=grid; make coverage MODULE=grid.
- make verify MODULE=controller; MODULE=auth; MODULE=orm; MODULE=locale.
- make coverage MODULE=auth/rbac; make coverage MODULE=controller.
- go test -race ./grid/... -count=1.
- go test -race ./auth/rbac/... -count=1.
- go test -race ./controller/... -count=1.
- make orm-check; make ent-check; make atlas-check.
- go test -tags=integration ./grid/... ./auth/rbac/... -run '^$' (compile only).
- go vet -tags=integration ./grid/... ./auth/rbac/... (no PostgreSQL execution).
- Full make verify: formatting, read-only tidy/vet, unit tests, race tests,
  dependency licensing and build pass. Final log is grid-hardening-final-verify.log.
- make test-tools: 41 verification and 10 Go/coverage tooling regressions.
- Documentation sync/check, 33 regressions, strict build and 128-page
  links/anchors/assets/search validation.
- Row-identity/Employee loopback previews: HTTP 200 and expected content; server stopped.
- The benchmark and operation-count commands/results above.

| Handwritten production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| grid | 1274 / 1341 | 95.00% |
| auth/rbac | 120 / 121 | 99.17% |
| auth/rbac/store/orm | 370 / 374 | 98.93% |
| auth/rbac/store/orm/migrate | 5 / 5 | 100.00% |
| controller | 498 / 511 | 97.46% |

Generated Ent/facade code stays compiled/executed and classified by its standard
leading generated header in raw profiles. Private fixtures remain executed but
excluded from handwritten instrumentation, not silently skipped. No coverage gate
or package exclusion was weakened. Cache/TMPDIR use the existing ignored disk-backed
internal/tools/.install.* workflow, avoiding read-only home and nearly full /tmp.

## 11. PostgreSQL results and remaining limits

Real integration tests were **not run** by restricted agent. No Docker/sudo privileges,
permissions, system configuration or private network access was requested/changed.
Trusted dev/CI must execute:

```sh
go test -race -tags=integration ./grid/... ./auth/rbac/... -count=1 -timeout=15m
make coverage MODULE=grid INTEGRATION=1
make coverage MODULE=auth/rbac INTEGRATION=1
```

Preserve the existing broader trusted Auth/Database/ORM gates. The tagged test code
includes bulk/single permission equivalence, inherited/multiple roles, concurrent
role/grant snapshots, receipt/account revocation, real typed ORM rows/filtering,
source restrictions, stable pages and the 48-field PostgreSQL metrics. Runtime
results/combined coverage and PostgreSQL timings remain pending, not implied by
successful tagged compilation/vet.

Owner review should confirm explicit identify grants/resolver ownership, active
Grid setup compatibility, declared custom-source uniqueness/stability and in-flight
snapshot semantics. Arbitrary custom resolver global uniqueness cannot be proven
without stronger application guarantees. Grouping, cursors, nested expansion,
new ORM scalar types, Vue, saved-filter persistence and generic CRUD remain outside
this hardening scope. No subsequent module work was started.
