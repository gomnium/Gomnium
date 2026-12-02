# ORM native field types and Grid completion — 2026-10-31

Owner source review required. No next module, deployment, frontend or migration application is authorized.

## Result and API

Models plus associated `generate.ModelMetadata.Fields[GoName]` remain authoritative.
Native `orm.Date`, `orm.Time`, `orm.Decimal`, `orm.Set` and `orm.JSON` are immutable string-backed value types implementing checked SQL Scanner/Valuer and JSON codecs. Construct them with ParseDate, ParseTime, ParseDecimal, NewSet and ParseJSON. Decimal reuses existing pgx Numeric validation; no dependency was added. The generator uses Ent String.GoType/SchemaType and validators, not a second persistence layer.

`generate.FieldMetadata` adds Type (orm.LogicalType), Precision/Scale, Values, ValueLabelKeys and MinSelections/MaxSelections. Existing tags continue to supply required/default/unique/immutable/read-only/write-only/sensitive and bounds. FieldLocalization.Values optionally registers source-language choice phrases through existing Locale descriptors. Explicit ValueLabelKeys references existing keys.

Stable names: string, text, password, integer, float, decimal, boolean, date, time, datetime, enum, set, uuid and json. Native Date/Time/Decimal/Set/JSON types infer their classification. Enum/Text/Password classifications are explicit on string fields. Existing time.Time keeps its previous storage; explicit TypeDateTime selects timestamptz. Graphs adopting logical declarations currently reject non-PostgreSQL facade construction, preventing fallback varchar comparisons for decimals. Legacy graphs retain existing dialect support.

The complete compiled Employee/Department/Project declaration and generator options are in orm/native-example.md, based on grid/internal/testing/models/native.go and internal/tooling/gridorm. It contains all required scalar types, nullable BelongsTo Department and real ManyToMany Projects; Skills is a finite Set, not a relationship. Grid registration simply uses `Orm[models.NativeEmployee](client)`, an explicit Policy and ordinary Config. The existing Employee action/export example remains valid.

## Supported mappings

| Logical | Go | PostgreSQL | Public JSON / query capability |
| --- | --- | --- | --- |
| String | string | Ent varchar or reviewed text override | string; text comparisons/search, sorting |
| Text | string + TypeText | text | string; text comparisons/search, sorting |
| Password | string + TypePassword | optional sensitive text | absent from safe inventory and every Grid view; generic writes rejected |
| Int / Int64 | native supported signed/unsigned widths | Ent integer/bigint, database range applies | exact numeric spelling; numeric comparisons/sort; clients need lossless parsing beyond JS range |
| Float | float32/float64 | real/double precision | number; numeric comparisons/sort |
| Decimal | orm.Decimal + Precision/Scale | numeric(p,s) | exact decimal string; numeric comparisons/ranges/sort |
| Bool | bool | boolean | boolean; eq and sorting |
| Date | orm.Date | date | YYYY-MM-DD; temporal comparisons/ranges/sort |
| Time | orm.Time | time without time zone | HH:mm:ss[.ffffff]; temporal comparisons/ranges/sort |
| DateTime | time.Time, optional explicit TypeDateTime | existing mapping preserved; explicit timestamptz | RFC 3339 instant; temporal comparisons/ranges/sort |
| Enum | string + TypeEnum/Values | varchar + named CHECK | permitted string; eq/ne/in/sort |
| Set | orm.Set + Values | jsonb + named CHECK | canonical string array; containsAny/containsAll/isEmpty; no sort |
| UUID | uuid.UUID | uuid | UUID string; eq/ne/in/sort |
| JSON | orm.JSON | jsonb | arbitrary JSON value; SQL null checks only when nullable; no sort |

Nullable scalars use pointers and advertise SQL null checks. Decimal bounds and precision/scale reject excess digits without rounding or float conversion. Date/Time do not convert timezone; Time rejects offsets, leap seconds, 24:00 and more than microseconds. Date rejects invalid civil dates including year zero. PostgreSQL is responsible for timestamp instant storage; offset names are not preserved.

Set constructors/JSON decoding/scanning sort and reject duplicates. Direct noncanonical conversions fail generated validation. CHECKs enforce JSON array shape, vocabulary containment and counts. Canonical-order/duplicate checks are not database constraints against trusted raw SQL. Empty Set is []; nil *Set is SQL NULL. JSON zero is JSON null; nil *JSON is SQL NULL. Both publish null, whereas isNull tests SQL NULL.

Password fields are not usable through generic credential writes: supplied values fail both facade/native Ent builder validation; omitted values are allowed. Existing Auth hashing/storage is unchanged and is the credential-write boundary. Trusted SQL/modifiers and arbitrary application serialization remain application-owned. No automatic hashing, generic credential writer or password form was added.

## Generated Ent, metadata and Atlas

The same staged compiler emits GoType/SchemaType, validators, defaults, choice CHECKs, typed predicate decoding, facade snapshots and safe descriptors. ORM FieldDescriptor separates Storage (Go type), DatabaseType (explicit PostgreSQL override, otherwise Ent default) and JSONType. Grid publishes logical/JSON/validation metadata, never internal names or SQL. Required/nullable/owning-side relationship descriptors use actual Ent edges and FK declarations; edge labels use existing Locale registration. No recursive loading was added.

The private native fixture adds native_employees, native_projects and their real edges. Existing framework graphs were regenerated for safe metadata only. Auth/RBAC/Locale Atlas histories, migration SQL, checksums and ledgers remain unchanged. No live migration was applied. Applications must generate/review their own forward Atlas diffs and data conversion when changing columns, decimal precision/scale or enum/set vocabularies. No historical migration is rewritten; no runtime Schema.Create occurs except the existing explicitly disposable integration fixture.

## Frontend contract and relation options

Contract version remains 1: additions are compatible jsonType, choices [{value,labelKey}] and optional Set count constraints. Existing values arrays and Record.key/values/actions remain. Schema hashes naturally change with authorized metadata; saved templates must be revalidated.

```json
{"id":"salary","type":"decimal","jsonType":"string","precision":12,"scale":2,"sortable":true,"filterable":true}
```

```json
{"key":"a0000000-0000-4000-8000-000000000042","values":{"name":"Anna","birth_date":"2024-03-31","work_start":"00:00:00.123456","salary":"9999999999.99","status":"active","skills":["go","sql"]},"actions":{"edit":{"enabled":false,"reasonKey":"employees.archived"}}}
```

These excerpts illustrate the contract. The complete Employee schema/page golden JSON is tested and synchronized into grid/employee-example.md. Password/private fields are absent; salary disappears entirely for principals without Read. Hidden primary keys still provide internal stable ordering without acquiring public sort/read grants. UUID row keys require separate Identify policy, and executing Controller endpoints still authorize their records. Conditional Edit, disabled Delete, action identity validation, batch callbacks and custom Controller CSV Renderer separation are unchanged.

Grid.Options now fetches only the configured value/label using target Source directly. It authorizes parent resource/edge/options, target resource/output Read and active-filter Read/Filter, preserves scopes/count/pagination/cancellation and uses source-owned stable order. No table schema, toolbar/row/batch action or identity callback executes. No unrelated fields are projected, even if a custom Source returns them. Value/label fields may be hidden from the target table; Read is still mandatory, and searching hidden labels needs explicit Filterable opt-in. Extra label templates/metadata are not introduced. Page sizes remain bounded by configured allowlists, count-unavailable mode works and text search is bounded.

## RBAC investigation and measurements

The existing request-scoped Authorizer.CheckMany/BulkPolicy is preserved. No cross-request permission cache or weaker principal validation was added. ORM RBAC takes its existing trusted actor/policy locks, validates principal continuity and resolves inherited/multiple-role effective grants consistently. Targeting only requested permission rows could skip corruption/integrity checks currently performed across the effective policy. Without PostgreSQL equivalence/selectivity evidence, retaining the proven loader is preferable to adding a second authorization path. No database performance improvement from targeted graph loading is claimed.

Selector authorization plans now request only relevant operations: the tested name-search target uses five checks (including one repeated label Read) rather than all field/action metadata operations. Parent and target are independently authorized; RBAC transaction counts remain one per bulk call, not one per field. Existing 48-field PostgreSQL instrumentation in grid/performance_integration_test.go compares individual/bulk store calls against the SAME real PostgreSQL store. Its execution remains for trusted dev/CI.

## Saved filter compatibility

ApplyTemplate still requires version/Grid ID/current authorized schema hash and current permissions. It now returns safe *TemplateError codes: invalid_template, column_unavailable, filter_incompatible, sort_incompatible and schema_changed. errors.Is matches ErrQuery and relevant ErrDenied. Current type/operator/enum/set checks precede hash reporting. Renames/deletions/revoked grants cannot revive fields, and no condition is silently dropped, rewritten or mapped. Generic HTTP Controller errors remain safe. Persistence is still application-owned and not implemented.

## Files changed

Handwritten production:
- orm/types.go (new), orm/metadata.go, orm/query.go, orm/condition.go.
- orm/generate/types.go (new), generate.go, source.go, metadata.go, schema.go, facade.go, inventory.go, localization.go.
- grid/types.go, orm.go, config.go, validate.go, query.go, relations.go, templates.go.

Tests/fixtures/tooling:
- orm/types_test.go (new), orm/generate/types_test.go (new).
- grid/native_test.go and native_integration_test.go (new), postgres_integration_test.go, testdata/schema.json and page.json.
- grid/internal/testing/models/native.go (new), models.go, generated schema/Ent/facade, internal/tooling/gridorm/main.go.
- Generated orm_gen.go inventories in ORM fixture, auth/store/orm/models, auth/rbac/store/orm/models and locale/store/orm/models. Production handwritten Auth/RBAC/Controller/Locale architecture is unchanged.
- internal/tooling/docs/docs.py and test_docs.py; explicit navigation/fixture updates.

Documentation:
- orm/field-types.md and native-example.md (new); README, fields-and-tags, code-generation, migrations, relations.
- grid/README, field-types, relations, frontend-schema, templates, security, orm-integration and employee-example.
- go.mod (existing concurrently introduced go-mail dependency classification only).
- AGENTS.md, internal/tooling/docs/developer/status.md, this report, docs/zensical.toml and synchronized public pages under docs/src/modules.

Ignored evidence: internal/reports/native-*.log and standard coverage outputs. Git metadata is inaccessible to the restricted workspace; this is a source/artifact manifest, not a claim of a Git diff.

## Limitations and owner decisions

- Actual PostgreSQL/Testcontainers integration and database timings were NOT executed by agent. Tagged compilation/vet are distinct evidence. Trusted dev/CI must run the relevant integration suites before approval.
- Native logical declarations currently target PostgreSQL only. Existing graphs remain compatible; broad dialect/type extensions and named Go enum aliases are deferred.
- Password generic writes are deliberately unsupported; credentials belong to Auth. No automatic forms or custom password hashing.
- JSON has syntax validation, not arbitrary shape validation; whole-model serialization remains application-owned. Large values must be bounded by sources before allocation.
- SQL NULL versus JSON null has one public JSON spelling; SQL filtering preserves the difference.
- Native enum types, polymorphism, frontend adapters, CRUD routes, internal CSV/PDF rendering, history, uploads and saved-template persistence remain unimplemented.
- Offset pagination retains existing concurrent-insert/delete limitations; source-owned ordering remains deterministic within those limits.

## Verification

Scoped, generation and documentation checks actually executed successfully:
- make orm-generate, orm-check, ent-check, atlas-check (offline generation and exact schema/history checks).
- make verify MODULE=orm/grid/auth/controller/locale, each separately.
- go test -race ./orm/... ./grid/... ./auth/rbac/... ./controller/... -count=1.
- make coverage MODULE=orm and MODULE=grid.
- go vet -tags=integration ./grid/... ./orm/....
- go test -race -tags=integration ./grid/... ./orm/... ./auth/rbac/... -run '^$' -count=1 -timeout=15m: compiled only; zero database scenarios ran.
- Final full make verify PASSED all six gates. An intermediate shared-workspace run failed in concurrently added mailer/queue/orm tests; those were subsequently updated outside this task, and the final complete rerun passed.
- Docs sync/check, 33 regression tests, strict build, 130-page local-link/anchor/asset validation. New ORM type/example and Grid type/relation pages returned HTTP 200 on the private loopback preview, which was stopped.

| Handwritten package | Covered / statements | Unit coverage |
| --- | --- | --- |
| orm | 424 / 426 | 99.53% |
| orm/ent | 4 / 4 | 100% |
| orm/generate | 1131 / 1205 | 93.86% |
| grid | 1388 / 1478 | 93.91% |

Generated files are excluded only from the handwritten gate and remain compiled/executed. Coverage commands explicitly report integration was not executed. No sudo, Docker permissions or container invocation was used.

In-memory instrumentation, three runs, linux/arm64:

| Path | Median elapsed | Store calls/op | Approx. allocation |
| --- | --- | --- | --- |
| Existing 48-field individual-policy replay | 8.38 ms | 287 | 5.55 MB / 20,061 allocations |
| Existing 48-field bulk-policy path | 5.21 ms | 1 | 1.80 MB / 19,427 allocations |
| Dedicated 25-option selector | 0.120 ms | policy-dependent, targeted plan | 66.9 KB / 950 allocations |

These mocks quantify call counts and local overhead, not PostgreSQL latency or transaction performance. Concurrent workspace verification makes timings noisy. The 287-to-1 comparison replays the previous individual mechanism against the already implemented bulk mechanism; it is not a new targeted-store optimization in this task. PostgreSQL fixture instrumentation and the new 320-row native-type proof are compiled but unexecuted; trusted dev/CI must supply database evidence.

During final verification, concurrently introduced mailer/ code imported the existing go-mail dependency directly while go.mod still classified it indirect. The full readonly tidy gate detected this; only that existing dependency's direct/indirect classification was corrected in go.mod. No Mailer implementation was changed or begun by this task, and no dependency/version was added for native types. An intermediate rerun encountered Mailer queue SQL-mock failures; after those tests were updated outside this task, the final full gate passed. No Mailer queue tests or implementation were changed by this task.

Ignored logs: internal/reports/native-generate.log, native-orm-check.log, native-ent-check.log, native-atlas-check.log, native-verify-{orm,grid,auth,controller,locale,full}.log, native-race.log, native-integration-{compile,vet}.log, native-coverage-{orm,grid}.log, native-benchmarks.log and native-docs-*.log.
