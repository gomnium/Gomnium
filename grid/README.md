# Grid

Grid v1 provides immutable frontend schemas and authorized, bounded table queries.
It uses the existing Gomnium ORM/Ent executor or an application `Source`. It owns
no connections, global instances, write endpoints, renderers or persistence.

```go
source, err := grid.Orm[models.Employee](client)
if err != nil { return err }
employees, err := grid.New(grid.Config{
    ID: "employees", Title: "Employees",
    Identity: &grid.Identity{}, // explicit key exposure; read/identify policy still applies
    TitleKey: "models.employee.title",
    Policy: policy, // application-owned field/resource policy; nil is rejected
    PageSize: 25, AllowedPageSizes: []int{10, 25, 50, 100},
    Fields: []grid.FieldOptions{
        {ID: "first_name", Position: grid.Position(1),
            Searchable: grid.Bool(true),
            DefaultSort: &grid.DefaultSort{Direction: grid.Asc, Priority: 1}},
        {ID: "salary", Views: &grid.Views{Detail: true}},
    },
}, source)
if err != nil { return err }
```

`New` validates and freezes configuration. Models must be regenerated with the
current compiler. `models` above is the application's existing generated model
package; no fixed directory, runtime reflection mapper or global registration is
required. Ordinary scalar filters/sorts are discovered automatically. Discovery
never grants access. Use `NewRBACPolicy` with the existing RBAC Authorizer or an
explicit trusted `Policy`. `PublicPolicy` requires a field allowlist and grants
only read/filter/sort/options access, never actions or exports.

The main operations are `Schema(ctx, principal)`, `Query(ctx, principal, Request)`,
`Options(ctx, principal, field, OptionsRequest)`, `AuthorizeField`, `ExportPage` and `ApplyTemplate`.
`SchemaAction`, `QueryAction`, `ListAction` and `OptionsAction(c, field)` are optional Controller functions;
applications register their own Router routes. No CRUD routes are inferred.

Start with the [complete Employee example](#employee-grid-with-secure-row-keys-and-conditional-actions). References:

- [Configuration](#grid-configuration), [row identity](#secure-row-identity), [field types](#field-types-and-frontend-assistance) and [frontend JSON](#frontend-json-contract-v1).
- [ORM integration](#orm-integration) and [custom sources](#custom-sources).
- [Relationships](#relationship-descriptors-and-selectors), [pagination](#pagination), [sorting](#sorting) and [filters](#filter-expressions).
- [Field security](#resource-field-and-action-security), [Locale](#locale-integration) and [conditional actions](#standard-custom-and-conditional-actions).
- [Controller integration](#explicit-controller-and-router-actions), [CSV/export actions](#custom-renderer-and-csv-export-actions) and [saved templates](#saved-filter-template-contract).
- [Migration from Gofer](#migration-from-gofer-grid).

Relations are descriptors and separately authorized selectors. Grid never expands
nested graphs into table records. ORM relation filters require explicit target
scopes. Grouping aggregates, cursor pagination, full-text search, CRUD, a frontend
application, audit storage and saved-filter persistence are outside v1. Native logical ORM types are described in the [field reference](../orm/README.md#native-field-types).

Run `make verify MODULE=grid`, `make coverage MODULE=grid`,
`go test -race ./grid/... -count=1`, generation/integrity gates and full `make verify`.
Real PostgreSQL/RBAC tests use `-tags=integration` and Testcontainers in trusted
dev/CI. Unit coverage and tagged compilation do not certify PostgreSQL execution.

The hardening contract separates row identity, user sorting and technical ordering.
Enable row/selection actions only with an explicit Identity. Bindings must match the
configured Controller/action IDs; intentional aliases use Action.AliasFor. RBACPolicy
implements optional BulkPolicy, using Authorizer.CheckMany to resolve current grants
once per Grid operation. Existing custom policies retain the individual-call fallback.
No snapshot is shared across independent operations, principals or HTTP requests.

Protected business fields explicitly use `orm:"exposure:protected"`. The existing
RBACPolicy supports them with a valid Auth principal and exact field grants;
ordinary public policies cannot expose them. Private/sensitive/json-excluded
fields remain permanently ineligible. See [field security](#resource-field-and-action-security).
Permanently disabled actions with no execution configuration may omit bindings;
see [action validation](#standard-custom-and-conditional-actions). These are additive API extensions.


## Detailed reference

- [Grid configuration](#grid-configuration)
- [ORM integration](#orm-integration)
- [Custom sources](#custom-sources)
- [Secure row identity](#secure-row-identity)
- [Frontend JSON contract v1](#frontend-json-contract-v1)
- [Field types and frontend assistance](#field-types-and-frontend-assistance)
- [Relationship descriptors and selectors](#relationship-descriptors-and-selectors)
- [Pagination](#pagination)
- [Sorting](#sorting)
- [Filter expressions](#filter-expressions)
- [Locale integration](#locale-integration)
- [Resource, field and action security](#resource-field-and-action-security)
- [Standard, custom and conditional actions](#standard-custom-and-conditional-actions)
- [Explicit Controller and Router actions](#explicit-controller-and-router-actions)
- [Custom Renderer and CSV export actions](#custom-renderer-and-csv-export-actions)
- [Saved filter template contract](#saved-filter-template-contract)
- [Migration from Gofer Grid](#migration-from-gofer-grid)
- [Employee Grid with secure row keys and conditional actions](#employee-grid-with-secure-row-keys-and-conditional-actions)

## Grid configuration

`New(Config, Source)` returns `(*Grid, error)`. It performs no query, connection,
background work or metadata publication. It snapshots serializable source metadata,
field overrides, actions, page sizes and layouts. Do not mutate trusted Source,
Policy or callback state concurrently; the application owns these dependencies.
There is no later builder mutation, finalization race or global Grid cache.

| Config property | Default | Meaning / validation |
| --- | --- | --- |
| `ControllerID` | Grid ID | Expected authored Controller identity; per-action override is explicit |
| `Identity` | nil | Explicit row-key dependencies/resolver; required for enabled row/selection actions |
| `ID` | required | Stable lowercase ASCII segment, maximum 64 bytes |
| `Title`, `Description` | ORM fallbacks | Source-language text |
| `TitleKey`, `DescriptionKey` | ORM keys when available | Existing Locale identity |
| `Subtitle`, `SubtitleKey`, `Help`, `HelpKey`, `EmptyKey` | empty | Optional presentation text/keys |
| `HideTitle`, `HideDescription` | false | Presentation only |
| `PageSize` | 25 | Positive, allowed, no more than maximum |
| `RowActionsPosition` | right | Optional action column placement, `left` or `right`. Clients use the right side when the hint is omitted. |
| `AllowedPageSizes` | 10, 25, 50, 100 within maximum | Sorted, distinct, positive; includes default |
| `MaxPageSize` | 100 | Hard limit, between 1 and 1000 |
| `DisablePagination` | false | First bounded default-size page only |
| `ReturnCount` | source capability | `*bool`; true requires `Counter` |
| `DefaultSort` | empty | Allowlisted `[]Sort`; unique key is appended internally |
| `Fields` | discovered safe fields | Validated `[]FieldOptions` |
| `Columns` | all eligible scalar fields | Exact ordered initial table projection; nil preserves defaults |
| `DisableFiltering` | false | Disables all incoming filtering/search |
| `DisableAdvancedFilter` | false | Disables explicit filter ASTs |
| `PersistentQuickFilter` | false | Restore column filter values and reopen the filter row when returning to this view during a session. |
| `DisableQuickSearch` | false | Quick search remains limited to explicitly searchable text fields |
| `RowSelection` | false | Selection UI/action placement |
| `DisableRowActions` | false | Suppresses row-action metadata/callbacks |
| `Actions` | absent | Explicit CRUD/custom/export descriptors with verified bindings |
| `Relations` | absent | Independent target Grid selector bindings |
| `Policy` | required | Trusted resource/field/action authority |
| `SourceLanguage` | en | Language of newly authored Grid text |
| `PublicText`, `ExternalText` | false | Locale publication/external translation eligibility |

`Fields` accepts only source IDs; unknown or duplicate IDs reject setup. Override
label/help keys/text, width, position, component hint, `Views`, `Sortable`,
`Filterable`, `Searchable`, `Operators`, `Values`, `DefaultSort` or `SortMapping`.
Pointer booleans distinguish inherit from explicit false. `Views` replaces all five
view flags: Table, Detail, Create, Update and Export. Read-only fields never gain
create/update frontend eligibility through a view override. A hidden table field
loses default search/filter/sort. Explicit filter/sort opt-ins still require source
support and current field grants; hiding is never an authorization boundary.

Width hints accept a positive integer with optional px, %, or rem. Positions are
nonnegative; ties use field ID. `Columns` determines the initial table order and
never accepts relations without implemented expansion. Relation table expansions
are not implemented; use scalar foreign keys and separate options.

A logical type override must preserve supported storage semantics. String may
narrow to text, enum, date or time; the source must actually return that
representation. Enum overrides supply nonempty accepted `Values`; an existing
source vocabulary may only narrow. Metadata is advisory to other actions, never
an instruction to change their backend validation. Unsupported source operators
or sort mappings cannot be invented by Grid configuration.

Configured actions are distinct from absent actions and disabled actions. Standard
IDs are `create` (toolbar) and `details`, `edit`, `delete` (row). Each is an ordinary
`Action`; none is automatically enabled. See [actions](#standard-custom-and-conditional-actions). Grouping and
aggregation are unsupported and cannot be enabled by a presentation flag.

Source Describe additionally declares StableOrder, an immutable server-defined unique
tuple. A single declared unique Primary remains a compatible shorthand. Technical
ordering does not require public Sortable/read/sort grants and is not configurable
through Request. Sources without a stable tuple or unique primary reject setup.
See [row identity](#secure-row-identity) and [sorting](#sorting).

## ORM integration

`Orm[T](client, optional OrmOptions[T]) (Source, error)` adapts an ordinary model
already compiled by Gomnium ORM. The client is the existing generated facade
client. Grid neither creates nor closes it or its application-owned SQL pool.
The constructor rejects wrong graph/model pairs, nil clients, nongenerated models
and missing runtime inventories before serving requests.

The shared build-time compiler emits three read-only model methods:
`ORMMetadata() orm.Metadata`, `ORMDecode(id, json.RawMessage)` and `ORMRow()`.
Inventory, schemas, predicates, facade and native Ent graph come from the same
model declaration. Generated rows include loaded safe scalars only. Grid does not
serialize whole ORM entities or run runtime source discovery.

Use your existing `generate.Options` and associated `ModelMetadata.Localization`.
Run that application's generator after upgrading; the repository's root
`make orm-generate` / `make orm-check` cover framework graphs and the private Grid
proof. These methods do not change Atlas migrations or persistence semantics.
Generated production code remains compiled/executed and present in raw coverage.

The inventory provides machine IDs, source mappings, scalar/storage types,
nullability, required/read-only status, primary/single-field uniqueness, safe
literal defaults, min/max/length constraints, relation cardinality and exact
Locale IDs/fallbacks. Locale-authored field IDs override derived IDs. Otherwise
scalar IDs follow JSON names when present, then snake-case Go field names.
Use lowercase stable authored IDs for Grid/RBAC. Changing an ID invalidates
saved templates. Binary values, sensitive fields, write-only fields and json:"-"
scalars are absent from Grid discovery. Unknown/new fields still require grants.
Dynamic defaults (`now`, new UUID) are not evaluated or advertised as literals.

| Existing model storage | Grid default |
| --- | --- |
| string | string |
| signed/unsigned integers | integer |
| float32/float64 | float |
| bool | boolean |
| time.Time | datetime, RFC 3339 |
| uuid.UUID | uuid string |
| pointer scalar | same type, nullable |
| relations | nonrecursive relation descriptor |
| []byte | omitted |

The current ORM compiler supports native Decimal, Enum, Set, JSON, Date and Time
declarations through its existing logical-type metadata.
Do not claim database enum validation for an application string narrowed to a Grid
enum. Arbitrary Go custom types, computed SQL expressions and relationship sorting
are not automatically supported. Custom source mappings must be server-authored.

```go
source, err := grid.Orm[models.Employee](client, grid.OrmOptions[models.Employee]{
    Scope: func(ctx context.Context, actor auth.Principal) ([]orm.Condition, error) {
        departmentID, err := applicationDepartment(ctx, actor)
        if err != nil { return nil, err }
        return []orm.Condition{orm.Eq("DepartmentID", departmentID)}, nil
    },
})
```

`applicationDepartment` is application policy, not a Grid API. Scope executes for
both Count and Fetch and must express the same restrictions for the request.
Use a request-owned context snapshot when resolving mutable tenant/ownership
selection; Grid never shares request query state. All ordinary filtering uses
`orm.Condition`, generated concrete decoders and generated Ent predicates.
Selection, ordering, count, limit and offset execute in the database. No arbitrary
HTTP identifier is passed to SQL. Scope/DB errors remain private Controller causes.
See [relation filters](#relationship-descriptors-and-selectors) for explicit target authorization scopes.

The ORM adapter declares its generated primary key as source-owned StableOrder.
It appends generated typed ORM order expressions independently of Grid visibility
and user sort grants. Row keys are a separate explicit Config.Identity; the same
client can instead use an immutable unique PublicID UUID field to avoid exposing
its numeric database ID. Withheld field read permission still requires a dedicated
identify grant for that resolver's dependencies. See [row identity](#secure-row-identity)
and [the type support matrix](#field-types-and-frontend-assistance).

Native logical types are generated automatically from ORM declarations and
FieldMetadata; see the [type matrix](../orm/README.md#native-field-types) and
[compiled Employee model](../orm/README.md#native-employee-example). Grid does not duplicate
vocabularies, decimal codecs or persistence validation. Set membership is a
parameterized Ent JSONB predicate, not a relation; relationship predicates retain
explicit target-authorizing scopes. Sensitive/Password fields never enter source
inventory, regardless of Grid overrides or grants.

Protected field classification is retained in generated descriptors and carried
unchanged into the Source. Private classifications remain omitted. Regenerate
models after adopting `exposure:protected`; authorizing an ordinary public policy
is insufficient. See [field security](#resource-field-and-action-security) and [ORM tags](../orm/README.md#fields-and-tags).

## Custom sources

The required interface is intentionally read-only:

```go
type Source interface {
    Describe() (Description, error)
    Fetch(context.Context, auth.Principal, Criteria) ([]Row, error)
}
type Counter interface {
    Count(context.Context, auth.Principal, Criteria) (int, error)
}
```

`Description.Fields` is the authoritative inventory. Supply supported logical types, actual sort capabilities and actual operators,
plus Description.StableOrder: a server-defined unique ordering tuple. A single unique
Primary is also accepted as a shorthand, independently of public Sortable.
`OperatorsFor(type, nullable)` is a vocabulary helper; advertising an operator
commits the source to execute it correctly. It does not implement source queries.
Sensitive fields must be absent from Describe. Accepted enum/set values and safe
validation metadata belong here. Request state never belongs in Describe.

Fetch receives an owned `Criteria`: permitted `Fields`, a validated filter AST,
allowlisted multi-column `Sort`, positive bounded `Limit` and checked `Offset`.
Use this to call an existing repository/service/API. For database sources, push
filtering/order/pagination into the database. Do not substitute whole-table Go
filtering. Respect context cancellation and server-authored field mapping. Grid
requests one lookahead row to determine hasNext; honor that bounded limit.

Count receives the same actor, AST and field/security criteria, with zero limit
and offset. Apply exactly the same source-level restrictions and filter semantics.
Do not expose a misleading total if the remote service cannot count; implement
only Source. `ReturnCount: grid.Bool(true)` then rejects setup. Counts may be
expensive; a source can support Counter while the application opts out.

Return fresh detached maps keyed by stable field ID. Source metadata is limited
to 1 MiB; projected values to 64 KiB each and 8 MiB per page. Bound large data
inside the source as well, before allocation. Include every requested
projected scalar, using nil only for nullable fields. `Set` values are JSON arrays
of accepted strings; `Decimal` is a decimal string; dates/times use the documented
wire formats. Grid discards unsolicited fields and authorizes each projected field.
An entire JSON field is one authorized value; sources must redact its contents or
model a safer explicit scalar projection before granting it.

A source is a trusted execution dependency. Projection can discard extra fields;
it cannot determine whether an external service silently omitted tenant filters,
lied about counts or used private data in a public aggregate. Enforce tenant,
ownership and target-label restrictions in the source before Fetch AND Count.
Grid's Policy is additional enforcement and never licenses bypassing source policy.
There are no mandatory Create/Update/Delete, Controller, cache or callback hooks.

Relationship choices use `RelationOptions` with a dedicated target Grid whose
source provides the correct relationship-specific scope. A reporting service may
expose a safe computed scalar and map its sort ID to another source-supported ID.
A mapping is an allowlisted field ID, never a client SQL expression.

### Identity and technical ordering

Config.Identity explicitly declares the key fields and optional source-owned opaque
resolver; see [row identity](#secure-row-identity). Components may be string/UUID/integer
identifiers or a bounded composite tuple. The source guarantees global uniqueness
and stability. Grid additionally checks missing/duplicate keys within fetched pages.
Identity fields need read or explicit identify permission, not table visibility.

Criteria.Sort contains only user/default sorts. Criteria.StableOrder is the frozen
source-owned technical tuple; apply it as a deterministic suffix where needed before
pagination, even when its fields are not publicly readable/sortable. Do not project
those fields merely because they are used in ORDER BY. A source with no stable
ordering contract rejects setup. The schema and applied UI state contain no technical
ordering fields. These capabilities never authorize access to underlying rows.

## Secure row identity

`Record.key` is separate from `Record.values` and `Record.actions`. It is a stable
string for frontend row tracking, selection and independently bound Controller
actions. A hidden primary-key column is not a source of implicit authority.

```json
{
  "key":"a0000000-0000-4000-8000-000000000042",
  "values":{"first_name":"Anna","status":"archived"},
  "actions":{"edit":{"enabled":false,"reasonKey":"employees.archived"}}
}
```

Configure identity explicitly. Nil Identity publishes no keys. Enabled row or
selection actions and row-selection UI require identity configuration at setup; toolbar actions do not.
When the current user cannot receive a key, row/selection actions are omitted and
predicates never run. `Schema.rowKey` indicates current identity availability. Selection/row-action
presentation is suppressed when key exposure is denied.

```go
Identity: &grid.Identity{
    Fields: []string{"public_id"},
    Resolve: func(ctx context.Context, actor auth.Principal, row grid.Row) (string, error) {
        return row["public_id"].(string), nil
    },
},
```

A stored, immutable, unique application UUID is a useful opaque public identifier.
The Employee proof uses `PublicID uuid.UUID` with the existing ORM default:new,
unique and immutable options. It does not expose the private numeric database ID.
No reversible encoding, signed credential or new token subsystem is introduced.
An opaque ID is still an identifier; the executing Controller must independently
authorize access and business rules for the selected record.

Each declared identity dependency requires field Read OR dedicated
`IdentityPermission` (`identify`). The latter is an explicit decision to permit
that field's use by the configured public-key resolver without granting its normal
metadata/value/filter/sort access. For example, map public_id identify to
`employees.public_id:identify`, while withholding public_id read. It remains absent
from ordinary schema fields and Values. Identity configuration plus read permission
also permits deliberate public identifiers on otherwise hidden columns.

With `Identity: &grid.Identity{}`, the single source primary field is selected.
Without Resolve, Grid emits a transparent typed canonical key, for example
`g1:[["integer","42"]]` or
`g1:[["string","eu"],["integer","42"]]`. This representation prevents numeric,
string and tuple ambiguities; it is not encryption or obfuscation. Use a public-ID
resolver when a raw identifier is inappropriate. UUID components normalize to
canonical UUID strings; integer spelling is normalized exactly without floats.

Custom Sources explicitly declare Identity.Fields (or their single primary field)
and may provide Resolve for a source-owned stable identifier. Supported components
are nonnullable integers, strings, UUIDs and enums; composite tuples have at most
eight components. Source contracts must guarantee identity uniqueness across the
whole result set and stability across pages/updates. Grid checks missing, invalid,
empty, oversized and duplicate keys within every fetched bounded page, including
the lookahead. It cannot prove global uniqueness of arbitrary application callbacks
without unbounded reads or cross-request state. There is no global seen-ID cache.

Resolver input contains only declared authorized dependencies, detached from the
source and normalized to JSON-compatible values. Missing identifiers and resolver
errors fail the page closed with a safe source error. Cancellation aborts. Public
keys are at most 2048 UTF-8 bytes. Use existing row data; do not add one database
lookup per identity. Internal callback fields remain separately declared in
Action.Fields and require read or InternalPermission. A callback can inspect a
technical ID without publishing that value; key permission does not silently grant
callback data access.

Rows with no permitted key can still be read-only table results. Exports do not
publish row keys automatically. Keys never become visible columns or sort/filter
grants, and an ordinary source field named key stays under Values without colliding
with the envelope. Existing clients can continue reading Values; actionable clients
must use the dedicated Key contract rather than assuming a visible ID column.

## Frontend JSON contract v1

Schema and data are separate operations. A future frontend loads schema, selects
controls from logical types, renders `columns`, then reloads pages without sending
the schema again. Clients interpret this data using their own rendering code. No UI library is required.

`Schema` contains `version`, `schemaVersion`, `grid`, `fields`, ordered `columns`,
`defaultSort` and optional `actions`. Grid presentation includes IDs/text/Locale
keys, page settings, filtering/search controls, row selection and row-action hints.
Each Field includes stable ID, logical type, nullable, sortable, filterable, visible,
view flags and position, plus applicable optional validation/presentation metadata.
Sensitive/unreadable fields are absent, including from nested selector descriptors.

`Page` contains version, gridId, schemaVersion, rows, pagination, applied request
state and optionally current action descriptors. Each Record has optional dedicated `key`, `values` and
optional `actions`; action availability is never inserted into ORM entity maps.

```json
{
  "version":"1",
  "gridId":"employees",
  "schemaVersion":"authorized-metadata-sha256",
  "rows":[{
    "key":"a0000000-0000-4000-8000-000000000042",
    "values":{"first_name":"Anna","status":"archived"},
    "actions":{"details":{"enabled":true},"edit":{"enabled":false,"reasonKey":"employees.archived"}}
  }],
  "pagination":{"page":2,"pageSize":25,"totalRows":237,"totalPages":10,"hasNext":true,"hasPrevious":true},
  "applied":{"page":2,"pageSize":25,"sort":[{"field":"first_name","direction":"asc"}]}
}
```

The complete [Employee example](#employee-grid-with-secure-row-keys-and-conditional-actions) includes actual generated
schema and page JSON. That example's deterministic hash is compared by tests.
The small excerpt above illustrates action envelopes; its placeholder hash is
not an accepted saved-template schema version.

`schemaVersion` is SHA-256 over the actual authorized schema with its hash cleared.
It covers presentation and current request-level action availability. Never use
one user's schema as another user's authority. HTTP helpers set no-store. A hash
is schema identity, not permission, a transaction snapshot or a revocation token.
Dynamic toolbar predicates can change it. Request-time permissions still apply.

Optional controller routes are application decisions, for example GET schema,
POST query, GET options. `ListAction` additionally accepts page, pageSize, sort
and q GET parameters. There is no automatic combined response route; an explicit
Controller may return a Schema and Page together. Native Controller encoding,
status/error handling, Auth middleware and Router matching remain in control.

`Schema.rowKey` is true only when current policy permits the explicit Identity.
`Record.key` remains independent of visible fields; absent identity suppresses row/
selection actions. It is an identifier, never an authorization credential. This is
an additive v1 JSON envelope change; setup validation is deliberately stricter for
previous active actions without Identity or with mismatched bindings. Saved template
hashes change with authorized identity availability and must be revalidated.
See [row identity](#secure-row-identity). Technical StableOrder is never serialized in
fields, defaultSort or applied.sort; those describe only permitted UI sorting.

### Client responsibilities

`version: "1"` identifies this wire contract. `schemaVersion` identifies the current
authorized schema, not a frontend build or client-state version. Saved-filter
[templates](#saved-filter-template-contract) carry typed filter/sort/page state and must be revalidated
against the current schema. Preserve explicit field IDs, enums and row keys.
Interpret values by the [field-type table](#field-types-and-frontend-assistance); nullable values remain
JSON null. Relations describe kind/target/value type and separately authorized
option routes, never component objects or automatically expanded records.

Select controls locally using logical types and validation metadata; optional
`component` hints are semantic strings that clients may ignore. Routes use generic
names and HTTP descriptors. No callback source, directive, state object or UI
library is serialized. Action and row availability are presentation hints; the
executing backend Controller must independently authorize and validate each request.

Native ORM type support is additive to contract v1. `jsonType` declares number,
string, boolean, array or arbitrary value. `values` retains stored strings and
`choices` optionally supplies value/labelKey pairs. `precision`/`scale` apply to
decimals; absent scale means zero. Set may declare minSelections/maxSelections.
For example, authorized ORM salary becomes:

```json
{"id":"salary","type":"decimal","jsonType":"string","precision":12,"scale":2,"sortable":true,"filterable":true}
```

A Date row value is `"2024-03-31"`, Time is `"00:00:00.123456"`, Salary is
`"9999999999.99"` and Set is `["go","sql"]`. Password has no descriptor or value.
These are excerpts: the tested complete Employee contract remains in the example.

## Field types and frontend assistance

Every descriptor retains a logical `type` independently of its optional `component`
hint. Component hints are optional semantic strings such as `textarea`; clients may ignore
them. Never use framework component names, directives or executable callbacks.
Only applicable optional properties are emitted.

| Type | JSON value | Suggested future control | Default vocabulary |
| --- | --- | --- | --- |
| string / text | string | input / textarea | eq, ne, contains, containsFold, startsWith, endsWith, in |
| integer | JSON integer | integer input | eq, ne, gt, gte, lt, lte, between, in |
| float | JSON number | numeric input | numeric operators |
| decimal | decimal string | precision-safe input | numeric operators |
| boolean | boolean | switch | eq |
| date | YYYY-MM-DD string | date picker | eq, ne, before, after, between, in |
| time | HH:MM:SS string | time picker | temporal operators |
| datetime | RFC 3339 string | date/time picker | temporal operators |
| enum | accepted string | select | eq, ne, in |
| set | array of accepted strings | multiselect | containsAny, containsAll, isEmpty |
| uuid | canonical UUID string | identifier display/input | eq, ne, in |
| json | JSON value | structured editor/view | no scalar comparisons |
| relation | metadata only | selector or relation link | only explicit source-supported operators |

Nullable fields may add `isNull` / `isNotNull`; these operators take no value.
Sources advertise only implemented subsets. Grid validates each filter value
against the logical type before execution; generated ORM decoding additionally
checks the exact signed/unsigned width and runtime predicate type.

Optional validation assistance includes required/nullability, readOnly,
min/max, minLength/maxLength, pattern, precision/scale, accepted values and literal
default. Integer and float min/max metadata describes the source's backend rules;
Grid filtering does not reject searches outside a write-validation range. Decimal
precision/scale bounds the accepted decimal-string query representation.
Backend write validation remains the independent Controller/store's responsibility.

Native ORM time.Time remains datetime even if named BirthDate. Native orm.Date,
orm.Time and orm.Decimal declarations now carry their own semantics automatically.
The [ORM type matrix](../orm/README.md#native-field-types) documents Go/storage/JSON mappings,
precision and credential boundaries. No arbitrary Go type names, SQL identifiers
or validation code is emitted to clients.

### Automatic ORM support

All listed scalar types now have generated native support: Date/Time/Decimal/Set/
JSON use their public orm value types; Text/Enum/Password use associated typed
field metadata. Relationships reuse the existing generated Ent edges. JSON and
Set are never sortable; Set membership uses Ent's parameterized PostgreSQL JSONB
predicates. Nullable JSON supports SQL null checks only, without speculative scalar
JSON operators. Date and Time filtering compares their actual PostgreSQL types.

`values` remains the compatible array of stored strings. Additive `choices`
contains `{value,labelKey}` objects for translated choices. `jsonType` describes
wire representation independently of logical type; minSelections/maxSelections
are optional Set constraints. Decimal precision/scale comes from ORM. Grid cannot
expand a vocabulary or make Password/sensitive/private fields readable. Source
capabilities, not frontend hints, decide which operators exist. JSON null and SQL
NULL have the same JSON representation; isNull checks SQL NULL.

Explicit Grid presentation overrides remain supported for existing string sources.
They do not change storage types or create unsupported numeric/set predicates.
Native ORM validation is authoritative; frontend constraints remain assistance.

## Relationship descriptors and selectors

Grid discovers actual Gomnium ORM belongsTo, hasOne, hasMany and manyToMany edges.
Each has a stable ID, kind, target identity, value type and multiplicity. There is
no recursive nested graph inventory. Relations are non-table metadata by default;
all four kinds are described without loading any related collection.

```json
{
  "id":"department",
  "type":"relation",
  "nullable":true,
  "readOnly":true,
  "sortable":false,
  "filterable":false,
  "visible":false,
  "views":{"table":false,"detail":true,"create":false,"update":false,"export":false},
  "position":7,
  "relation":{
    "kind":"belongsTo",
    "target":"department",
    "valueType":"integer",
    "multiple":false,
    "allowedFields":["id","name"],
    "optionsRoute":"employees.department-options"
  }
}
```

The exact position/required/nullability follows the source's declaration; the
selector route and allowedFields appear only after independent target checks.
No global URL is invented. `optionsRoute` is an exact finalized named Controller
binding, not a hardcoded URL. Applications own route resolution and parameter
binding. Multiple is true for hasMany/manyToMany and false for belongsTo/hasOne.

Create an independently configured target Grid (for example departments with only
id/name exposed). Supply `RelationOptions{Field:"department", Target:departments,
ValueField:"id", LabelField:"name", Binding:optionsBinding,
Route:"employees.department-options"}` after bindings finalize. Value must be a
nonnullable unique/primary scalar with the relation's value type; label must be a nonnullable explicit
text/enum field with independent Read permission. Neither is inferred from a field's struct position.

The Controller action invokes
`employees.Options(ctx, principal, "department", grid.OptionsRequest{
Page: 2, PageSize: 10, Search: "eng"})`. The response contains version, paginated
`options: [{"value":7,"label":"Engineering"}]` and pagination metadata. Search
uses only the explicit label field. Optional Filters are validated against the
target Grid. Target source policy must enforce relationship-specific and tenant
restrictions; do not point a selector at an unrestricted administrative source.
Parent read/options permission AND target resource/value/label read permissions
apply. Search additionally requires target label filter permission. The response
never returns other target fields, label templates or all records at once.

For ORM filters, set `OrmOptions.Relations[edgeID]` to an explicit trusted callback
returning `[]orm.Condition`. That callback must authorize target resource traversal
and identifier reads and return its tenant/ownership restrictions. Errors deny.
Then explicitly set `FieldOptions{ID:"skills", Filterable:grid.Bool(true)}`;
the field can stay non-table metadata. Supported scopes advertise exists/notExists;
belongsTo additionally supports eq/in/isNull/isNotNull, other edges hasAny/hasAll.
These test visible scoped edges (including null/existence), not hidden target rows.
They compile through generated Ent edge predicates; scope is included in every
EXISTS subquery. There is no client-authored nested target field/path predicate.

V1's expansion bound is zero: neither selectors nor table queries recursively load
edges. A relation cannot be configured as a visible table column. Show its scalar
foreign key, use the selector independently, or supply a safe scalar display field
through an application Source. This avoids cycles, unbounded many-side loading and
N+1 queries. Bounded nested expansion and relation-display sorting need a future
explicit source capability; they are not advertised by the ORM adapter.

### Dedicated option queries

Options executes a bounded value/label projection directly against the target
Source, including its scopes and identical count/fetch filters. It performs only
resource, edge/options, output Read and active-filter Read/Filter policy checks.
It never generates a full table schema, invokes actions or resolves public row
keys. Stable source ordering applies, with a limit+one lookahead and checked offset.
Search targets the explicitly configured label's supported contains operator.
Only configured page sizes are accepted. Missing/oversized/invalid labels and values
fail closed; unrelated source fields cannot enter option JSON. No extra display
fields or arbitrary label templates are implemented.

Selector value/label fields may be hidden from the target table. They still require
Read, and a hidden label requires explicit source-supported Filterable opt-in for
search. Table visibility grants no selector access and does not replace policy.

## Pagination

`Request{Page: 2, PageSize: 25}` uses one-based pages. Zero means the configured
default for direct Go/JSON requests; negative numbers, disallowed sizes and offset
overflow reject. GET parameters, when supplied, must be strictly positive integers.
The hard configured maximum is at most 1000; `pageSize=-1` is always invalid.

Grid validates `(page-1)*pageSize` using checked integer arithmetic, applies source
ordering and requests at most pageSize+1 records. The extra row is a private
lookahead; it never appears in output. Count queries have no pagination. ORM Count
uses Ent COUNT with identical source scope and predicate semantics.

```json
{"page":2,"pageSize":25,"totalRows":237,"totalPages":10,"hasNext":true,"hasPrevious":true}
```

An empty counted dataset has totalRows=0 and totalPages=0; page=1 is still valid.
An out-of-range positive page returns empty records, not a clamp to another page.
HasPrevious means page>1. Total pages use integer ceiling, without floating-point
rounding. Count-unavailable responses omit both totals and use the lookahead for
HasNext. No total is invented. Disabling pagination restricts requests to the
first default-size bounded page; it does not enable an unlimited query.

The source declares a unique technical StableOrder tuple. The ORM adapter appends
its generated primary-key order unless that primary key is already present in user ordering. This technical ordering does not grant key read permission or
publish an inaccessible key. Explicit sort requests remain permission-checked.
Count and Fetch are separate queries; concurrent writes can change the page/total
between them. Offset pages can shift under inserts/deletes. Applications needing
snapshot consistency must supply an appropriate request-owned transaction/source.
Grid promises neither cursor pagination nor a transaction across independent API
requests. Expensive counts can be disabled with `ReturnCount: grid.Bool(false)`.

Projected value JSON is additionally bounded to 8 MiB per page and 64 KiB per
value. Exceeding that source-output budget fails closed. Sources should also
bound large stored values before allocation; a post-fetch budget cannot prevent
a database from returning an oversized single value.

Technical ordering is not a client sort: Criteria.Sort contains only validated user/
default source mappings; Criteria.StableOrder carries the frozen source-owned tuple.
The ORM adapter derives its suffix directly from its own metadata and never trusts
a client ordering expression. Hidden PKs, Sortable(false) and absent public Sort grants
are supported without projecting those keys. Custom sources must honor their declared
unique tuple; this is independent of public row-key exposure.

## Sorting

Safe ORM scalars are sortable by default; complex values and relationships are not.
A custom source explicitly advertises `Sortable`, optional `NullOrders` and actual
source-supported mappings. Grid never sorts whole ORM tables in Go.

```go
Fields: []grid.FieldOptions{
    {ID: "first_name", Sortable: grid.Bool(true)},
    {ID: "salary", Sortable: grid.Bool(false)},
    {ID: "created_at", DefaultSort: &grid.DefaultSort{Direction: grid.Desc, Priority: 1}},
    {ID: "last_name", DefaultSort: &grid.DefaultSort{Direction: grid.Asc, Priority: 2}},
}
```

Default priorities are positive and unique. Invalid directions, duplicate fields,
unsupported null ordering, default sorts on disabled fields and conflicting
Grid-level versus field-level defaults reject initialization. Equal presentation
positions do not affect sort priority. `Sortable(false)` wins over discovery.

JSON clients supply `sort: [{"field":"last_name","direction":"asc"},
{"field":"created_at","direction":"desc"}]`. GET uses
`?sort=last_name,-created_at`. Omitting the sort uses the configured defaults. An explicit JSON `"sort": []` clears the user sort and leaves only the stable pagination order. A nonempty client sort replaces configured defaults. At most
eight client sort fields are accepted. Fields and directions are allowlisted.
Permission-revoked default sorts disappear; explicitly requesting a denied sort
fails before source execution. Schema includes sortable, sortDirections and
optional defaultSort. `Page.applied.sort` reports the effective user-visible sort.
The source-owned technical StableOrder is separate from Criteria.Sort and omitted
from applied UI state and frontend sort metadata.

`SortMapping` points to another explicit source field; it requires read/sort
permission on both IDs. It never accepts SQL. A custom source may implement safe
computed or relationship-display sorting and advertise it; the ORM adapter does
not implement relationship sorting or arbitrary SQL computed expressions.
ORM uses native PostgreSQL null ordering (NULLS LAST ascending, FIRST descending).
Explicit null overrides are rejected by that adapter. A custom source may
advertise supported `NullOrders` and honor the requested `Sort.Nulls` value.

An ORM PK configured Sortable(false), hidden or lacking read/sort grants remains a
valid internal pagination key. A client request for it still rejects. A permitted
explicit public PK sort already provides uniqueness; otherwise the adapter appends
its fixed generated key ordering. Custom sources declare a stable unique tuple in
Description.StableOrder (or a single unique Primary shorthand), independently of
public Sortable. No integer-key assumption is made. Missing ordering capability is
a setup error. Grid validates directions against the source's SortDirections subset.

## Filter expressions

Use the POST query action for bounded JSON filters:

```json
{
  "page": 1,
  "pageSize": 25,
  "filters": {
    "and": [
      {"field":"status","operator":"eq","value":"active"},
      {"field":"salary","operator":"gte","value":3000},
      {"or":[
        {"field":"first_name","operator":"containsFold","value":"anna"},
        {"field":"department_id","operator":"in","value":[2,4,8]}
      ]}
    ]
  }
}
```

An Expression contains exactly one of `field`, `and` or `or`. Leaf filters also
supply one advertised operator and its correctly typed value. Groups are nonempty
and contain no leaf properties. AND/OR are explicit; there is no client SQL,
raw predicate, NOT expression or arbitrary relationship traversal.

Lists use `in`, set membership or relation membership with nonempty bounded arrays.
`between` requires exactly two endpoints and is inclusive. Date `before` / `after`
are exclusive; datetime values require timezone-bearing RFC 3339 strings. Null,
not-null, empty-set and relation existence operators take no value. JSON null
is not a substitute for an equality value. Decimal values are strings, not binary
floating-point numbers. See [the type/operator table](#field-types-and-frontend-assistance).

Limits apply to the entire composed expression: 64 nodes, depth 4, 100 list values,
512 UTF-8 bytes per string search value, and eight sort fields. The HTTP body is
also bounded by Controller (default 1 MiB). Unknown query/AST properties reject.
Query errors are 400; resource/field policy denials are 403. SQL/provider details
are never public HTTP messages. Source errors remain private Controller causes.

Quick search uses `Request.Search` / JSON `q` / GET `?q=anna`. Only explicitly
searchable text fields participate, ANDed with advanced filters and ORed within
the search. Denied read/filter fields never participate. The same AST resource
budget applies after composition. Quick search uses containsFold when supported,
otherwise contains. The ORM adapter uses Ent's parameterized, wildcard-escaping
text predicates; SQL injection strings are ordinary bound text, not SQL fragments.
No default all-column search, full-text engine or unrestricted regex is provided.

Ordinary eligible ORM fields advertise appropriate filters automatically. Disabled,
hidden-by-default or unsupported fields cannot be queried just because they exist.
A developer can explicitly opt a non-table field into supported filtering, with
fresh read/filter grants still required. Relation filters are opt-in and scoped;
see [relations](#relationship-descriptors-and-selectors). Custom sources must implement their advertised set,
relation and decimal semantics; Grid never emulates database filters in Go.

## Locale integration

Generated ORM metadata carries the exact existing `ModelMetadata.Localization`
identities and source-language fallbacks. Grid reuses `models.employee.title` and
`models.employee.fields.first_name.label` rather than duplicating field labels.
Existing field help is referenced through its actual `.help` key; Grid's wire
property is `descriptionKey`. It does not invent a nonexistent `.description`
translation for models that publish `.help`.

New Grid-only text defaults to `grids.<id>.title`, `.subtitle`, `.description`,
`.help`. Configure explicit keys to reuse existing ownership. A Grid's
`LocalizationDescriptors()` returns only its authored Grid-namespace descriptors,
never copies of ORM/Controller-owned keys.

```go
var metadata locale.Metadata
if err := metadata.Register(models.LocalizationDescriptors()...); err != nil { return err }
if err := metadata.Register(employees.LocalizationDescriptors()...); err != nil { return err }
if err := metadata.Register(employeeController.LocalizationDescriptors()...); err != nil { return err }
```

Perform the existing privileged complete-manifest synchronization explicitly.
PublicText and ExternalText are independent opt-ins for Grid text, not record or
field permissions. Model publication retains its existing explicit flags.
Action labels/reason keys reference application/Controller Locale definitions;
register those through the same Metadata. Safe disabled reasons must be authored
keys and contain no values, SQL, business-rule internals or callback error text.

Grid emits keys and fallbacks; it performs no per-row Locale database lookup.
The existing filesystem JSON publisher remains the frontend catalog source. Grid
adds no translation table, publishing worker, source scanner or second catalog.
UI component choice and translation rendering belong to the future frontend.

## Resource, field and action security

Grid requires a Policy at construction. Default construction never assumes public
access. `PublicPolicy{Fields: []string{...}}` is explicit, audited read-only public
behavior, with source-level public row restrictions still required. It grants no
actions, create/update, internal dependency access or export permission.

`NewRBACPolicy(authorizer, resourceReadKey, fieldKeys, actionKeys)` snapshots exact
application-authored key mappings and uses the existing RBAC Authorizer. It checks
resource access AND field-operation permission; filter/sort/export additionally
require field read. Resource grants never cover unclassified/new fields. Missing
mappings deny. There is no policy database, role name tag, implicit admin or global
authorization cache in Grid.

```go
policy, err := grid.NewRBACPolicy(authorizer, "employees:read",
    map[string]map[grid.Operation]string{
        "first_name": {
            grid.Read: "employees.first_name:read",
            grid.FilterPermission: "employees.first_name:filter",
            grid.SortPermission: "employees.first_name:sort",
            grid.ExportPermission: "employees.first_name:export",
        },
        "salary": {grid.Read: "employees.salary:read"},
    },
    map[string]string{"edit":"employees:update"},
)
```

Map every readable field, including visible IDs, deliberately. Field policy uses
Read, CreatePermission, UpdatePermission, FilterPermission, SortPermission,
ExportPermission, OptionsPermission and InternalPermission. ActionPermission
selects a separate action mapping. A custom Policy may compose additional existing
RBAC keys and application ownership conditions; it must receive only trusted
server state. `auth.Principal` comes from Auth, and HTTP helpers retrieve it through
`authentication.From`. Client claims/role names never enter the query contract.

Every request authorizes resource access before metadata/query construction.
Unreadable fields are absent from schema and values. Explicit filters and sorts
must have read plus their operation grant before the database executes. Defaults
that lost authority are omitted. Count and Fetch share the same source scope and
filter AST. Returned maps are projected again; unsolicited source values are dropped.
No source can request additional frontend fields by returning extra map keys.
A trusted source must still prevent private data from influencing public rows,
counts, aggregates and relationship predicates/labels.

`Hidden`/table visibility and `ReadOnly` are presentation, never grants. Other view
metadata needs its own create/update/export grants and cannot reveal fields with
no read grant. Sensitive/write-only/json-excluded ORM fields do not enter inventory
at all. Callback-only dependencies need field read OR explicit InternalPermission;
the latter does not permit serialization. Callbacks see only declared dependencies.
They cannot grant denied actions, change fields or emit arbitrary denial details.

No authorization result is cached globally. RBAC changes are seen on subsequent
checks; an already authorized in-flight query can finish during concurrent
revocation. Grid does not claim atomic cross-graph authorization or immediate
revocation. Row availability is UI assistance: the actual Controller must repeat
resource/field/business checks, row/tenant selection, cancellation and CSRF policy.
See [actions](#standard-custom-and-conditional-actions), [relations](#relationship-descriptors-and-selectors) and [exports](#custom-renderer-and-csv-export-actions).

### One-operation bulk authorization

RBACPolicy implements optional `BulkPolicy.AllowMany(ctx, principal, []Access)`.
Grid asks once for its bounded resource/field/action inventory and keeps only an
indexed boolean map inside the current operation. The scope is bound to the trusted
Auth session (user, identity and authenticated-at), never stored on Grid/Policy or
reused by a later Schema/Query/Export/Options/Template call. Reusing a caller context
or changing users cannot reuse decisions. Each involved target Grid gets its own
validated snapshot within the operation; templates and selector query helpers reuse
that same operation scope. Existing custom Policies retain individual Allow calls.

The existing Authorizer.CheckMany and ORM BulkStore revalidate account/receipt
continuity, then lock and resolve inherited/multiple-role grants once. The same
account-first and shared policy locks serialize against role/grant edits and Auth
revocations. Errors or incomplete decisions fail closed; missing classifications
remain false. Existing stores without BulkStore retain separate authoritative calls
without a one-snapshot performance guarantee. Wrappers must forward the capability
to preserve the optimized path. There is no global grant cache or client-provided
role input. An in-flight operation can finish with its authorized snapshot after a
concurrent mutation; the next independent operation revalidates. This does not make
Grid source queries atomic with RBAC or replace executing Controller checks.

IdentityPermission is a separate exact field operation for an explicitly configured
row-key resolver; it grants no ordinary metadata/value/filter/sort/export access.
See [row identity](#secure-row-identity).

The RBAC permission loader remains unchanged: one transaction per bulk request
with trusted principal validation, policy continuity locking, inherited-role
resolution and effective grants. No targeted permission-loading claim is made.
Filtering the graph earlier could bypass existing integrity checks; retain the
safe implementation until PostgreSQL equivalence/selectivity measurements justify
a separate correction. Existing tagged 48-field PostgreSQL instrumentation remains
available to trusted dev/CI; agent-only unit timings are not database benchmarks.

### Protected and private fields

The ORM's `exposure:protected` classification retains typed inventory, decoding
and loaded-scalar projection for business fields such as Salary. Private fields
(`exposure:private`, existing sensitive/write-only/password/json-excluded fields)
are omitted at generation and cannot be restored with field overrides or grants.
Custom Sources may return public/protected classifications; `grid.New` rejects
private or unknown classifications. Trusted Sources still own correct source
classification, row scopes and relationship restrictions.

Protected fields require both a valid `auth.Principal` and a policy implementing
`grid.ProtectedPolicy` with `ProtectedFields() bool` returning true. This method
is an explicit declaration that the evaluator handles protected fields; it is
not a grant. The existing `Allow`/`AllowMany` then decide each exact resource and
field operation. An ordinary Policy or PublicPolicy cannot expose a protected
field, even if an allowlist accidentally contains it. Policy wrappers must opt
in deliberately and preserve the evaluator's checks. `NewRBACPolicy` implements
this capability using its existing exact grant mappings, current principal
validation and inherited-role resolution. ORM/Grid never hardcode role names.

Read controls discovery, values and default query eligibility. Filter, sort,
options and export also require their independent operation grant. Search only
includes permitted readable/filterable fields. Export uses fresh read/export
projection. Relation selectors enforce the same classification on parent edge,
target value/label and active filter fields, including their dedicated bulk path.
Private fields never enter relation traversal inventory. Missing/unknown principals
cannot acquire protected rights. Policy errors return no usable result. HTTP
errors carry safe fixed codes, not field values or raw policy/database details.
Schemas and responses are user-specific; never share them between users.

Create/update grants are independent from read, and read never grants write.
`Grid.AuthorizeField(ctx, principal, fieldID, operation)` checks current resource
and field grants; create/update also respect configured views and read-only
metadata. It can be reused before explicit Controller DTO writes. It neither
executes CRUD nor authorizes a record/tenant, transaction, CSRF or business rule.
Grid v1 has no generated write endpoint. Its create/update schema hints are
published only for discoverable fields; write-only forms remain deferred.
Controller.DecodeJSON still binds caller-owned input DTOs and never model fields.

### Validate a create or partial update

Set `Config.WriteFields` to the semantic field IDs that an explicit DTO can
change. Fields outside this list lose their create and update capabilities.
Without a list, existing schemas work as before and `PrepareWrite` is unavailable.
Include a relation by its field ID and use `RelationAssignment.Input` for
the DTO property. For example, list `department` once and configure its
assignment input as `department_id`. Set `RequiredInputs` to the fields for
which an operator can configure additional role requirements.

After checking the endpoint, action and principal, pass a strict create or
PATCH DTO to `PrepareWrite`. Its JSON encoding must distinguish omitted
properties from explicit null, zero and empty arrays. For example, use a
`json.RawMessage` with `omitempty` for a nullable date. Empty input and unknown
properties fail. The helper checks submitted field grants in a single
authorization scope per participating grid, validates the declared types and
constraints and loads role requirements. It does not mutate a model.

The following update sketch uses an application-owned transaction and model.

```go
write, err := staffGrid.PrepareWrite(ctx, principal, grid.UpdatePermission, patch)
if err != nil {
    return err
}
return client.WithTx(ctx, options, func(tx *models.Client) error {
    staff, err := loadEditableStaff(ctx, tx, principal, id)
    if err != nil {
        return err
    }
    current := staff.ORMRow()
    if write.NeedsCurrent("projects") {
        current["projects"], err = loadProjectIDs(ctx, tx, id)
        if err != nil {
            return err
        }
    }
    if err := write.Validate(ctx, current, tx); err != nil {
        return err
    }
    return applyStaffPatch(ctx, tx, staff, patch)
})
```

Call `Validate` before persisting the same typed input. It overlays explicit
values on the current record and checks role-required fields. On create, pass
`nil` for the current record. Relationship inputs require access to the selector
and to the target value and label, plus the parent relation's write grant and
any backing scalar's read and write grants. The authorized `relation.assignment`
descriptor includes `input`, `valueField`, `labelField`, `create` and `update`.
Clients can display a relation while both write flags are false.

For each nonempty assignment, all submitted IDs must exist within the target
source's scope. A generated ORM source checks this using its configured
`OrmOptions.Scope` and the borrowed transaction client. A custom source can
implement `AssignmentCounter` for its own transaction type. Passing a nil
transaction uses the target's ordinary `Counter` and gives no atomicity with
the subsequent write. The host owns record access, replacement of existing
edges, transaction isolation, business rules and persistence. When replacing
an association, verify that the caller may also remove the existing edges.

`grid.HTTPError` maps invalid inputs, invalid assignments and role-required
field errors to HTTP 422. Ent validators and database constraints continue to
apply at persistence time.

## Standard, custom and conditional actions

Executable actions are explicitly configured and reference a real finalized
`controller.BoundAction`. `Route` must be one of that binding's installed names.
ControllerID defaults to Config.ControllerID, which defaults to the Grid ID.
The bound Controller ID must match; the authored action ID must match Action.ID.
Matching arbitrary route names or supplying URLs is insufficient. Grid creates no
endpoint and never interprets the semantic meaning of the bound Go method.

An absent action is unconfigured. A present action with Enabled=false is configured
but unavailable. Enabled=true means potentially available after current RBAC and
business predicates. Global disabling wins. Standard IDs constrain placement:
create is toolbar; details, edit and delete are row. Custom stable IDs can use
toolbar, row or selection. No action column appears when no row actions survive.

```go
Identity: &grid.Identity{}, // use an explicitly permitted identifier
Actions: []grid.Action{
    {ID:"edit", Placement:grid.RowPlacement, Enabled:true,
        Binding:editBinding, Route:"employees.edit",
        LabelKey:"controllers.employees.actions.edit",
        Fields:[]string{"status"}, DisabledReasonKey:"employees.archived",
        CanExecute:func(ctx context.Context, actor auth.Principal, action string,
            row grid.Row) (grid.Availability,error) {
            if err := ctx.Err(); err != nil { return grid.Availability{},err }
            return grid.Availability{Enabled:row["status"]!="archived"},nil
        }},
    {ID:"delete", Placement:grid.RowPlacement, Enabled:false,
        HideUnavailable:true, Binding:deleteBinding, Route:"employees.delete"},
}
```

For draft-only Delete, explicitly enable it and declare `Fields:[]string{"status"}`
with a predicate permitting only draft; the actual delete Controller repeats that
rule transactionally. Other custom examples are approve, reject, archive,
download or export-selected. Configure LabelKey, Icon, Confirm, Emphasis
(normal/primary/danger), placement, Export and a safe DisabledReasonKey as needed.
Hints never implement confirmation, selection authorization or rendering code.

Evaluation order is configured/bound, globally enabled, trusted resource/action
RBAC, authorized dependency access, then request/row predicate. Denied resource
actions are omitted. `HideUnavailable` chooses omission rather than a disabled UI
entry for global/business/dependency denial. `DisableRowActions` suppresses row
actions and evaluation. Selection actions require RowSelection. An error or wrong
batch result length denies; cancellation aborts the response.

Toolbar/selection actions use optional `Available(ctx, actor, actionID)`.
Row actions use either CanExecute or EvaluateBatch, not both. EvaluateBatch receives
only declared fields for the bounded page and runs once per action/page. This
avoids one lookup per row/action. Prefer existing row data; callbacks must not issue
N+1 queries, mutate shared configuration or retain request maps. They are trusted
concurrent dependencies. Missing row dependencies fail the whole action batch
closed. A denied dependency prevents evaluation entirely.

Dependencies may use read OR explicit internal access, as permitted by source
policy. Internal-only values are fetched solely for evaluation and never added to
frontend rows/schema. Predicate ReasonKey values are published only when they belong to the action's
fixed AllowedReasonKeys vocabulary. Otherwise the authored DisabledReasonKey is
used. Enabled results carry no reason. Arbitrary error/value strings never appear.
Callbacks cannot override an earlier denial. Per-row availability is in
`Record.actions`, separate from `Record.values`, and is recalculated per request.
The executing backend action must independently repeat all authorization and
business rules; hidden/disabled buttons do not secure an endpoint.

Predicate input maps use detached JSON-compatible values: numbers are json.Number,
UUIDs and timestamps are strings, and nullable values are nil. They are safe
projections, not mutable ORM entities. Declare every needed ID in Fields and use
type-checked access in application callbacks.

### Explicit binding identity and aliases

A delete Grid action referencing an edit binding rejects setup, even when disabled.
Wrong Controller/route names and unfinalized bindings also reject. Grid checks only
its referenced actions; other independently registered Controller actions remain
valid. No function name, pointer or reflection determines identity.

For a deliberate presentation alias such as download_csv for a Controller export
action, use `Action{ID:"download_csv", AliasFor:"export", ControllerID:"employees",
Placement:grid.Toolbar, Binding:exportBinding, Route:"employees.export", Enabled:true}`.
The alias target must equal the actual bound authored action. Duplicate Grid IDs or
duplicate Controller/action/route mappings reject. Standard placements still follow
the Grid action ID. Aliases create no endpoint or permission; policy uses the Grid
action ID, and the executing Controller retains its own checks.

Enabled row and selection actions require explicit Identity. Current key-exposure
denial omits those actions before predicates. Hiding the PK column does not remove
identity or declared internal callback fields. See [the key contract](#secure-row-identity).

### Permanently disabled descriptors

`Action{ID:"create", Placement:grid.Toolbar, Enabled:false}` needs no binding.
This exception requires no Route, Binding, ControllerID, AliasFor, Export flag,
dependency fields or availability callbacks. Metadata remains disabled and omits
its route; no endpoint is created, so a manual HTTP request cannot execute it.
Resource/action policy still controls whether the descriptor is discoverable.

Any execution configuration retains the existing finalized binding/identity
validation, even when Enabled is false. Conditionally available actions must use
Enabled:true, a real binding and an availability callback. They cannot use the
unbound exception. Previously valid bound disabled actions keep their behavior;
callbacks never execute while globally disabled. All existing Controller routes
must independently authorize requests regardless of Grid UI state.

## Explicit Controller and Router actions

Grid supplies optional Controller functions SchemaAction, QueryAction and
ListAction. Register only operations the application actually wants:

```go
r.GET("/api/grid/employees/schema", controller.Action(employees.SchemaAction))
r.POST("/api/grid/employees/query", controller.Action(employees.QueryAction))
```

Use the existing authentication middleware and Secure guard. Existing RBAC
`Require` middleware belongs in RouteOptions.Middleware, after the guard; group
middleware runs before the guard and cannot grant privileged action access.
Apply session no-store/CSRF policy as appropriate. Grid helpers independently
check their explicit policy and set Cache-Control:no-store.

For executable frontend action metadata, author a Controller Descriptor with
ActionMetadata and exact RouteNames, create NewBindings, Bind typed functions,
install each through BoundAction.Handle, then Bindings.Finalize. Grid validates both `BoundAction.Identity()` (authored Controller/action IDs) and
`BoundAction.Binding(routeName)`, a new read-only snapshot available only after
successful finalization. Native Controller/Router binding validation remains the
single authority for installed associations; Grid has no route registry.

If Grid action metadata references the same Router that serves Grid, configure
Controller handlers as closures over an application-owned `*grid.Grid` variable.
Finalize all bindings/routes first, then construct the Grid and publish the finished
handler only after New succeeds. Never serve requests while that variable is nil.
The repository's compile-checked Employee API example exercises this setup order.

Application Controllers separately implement detail/create/update/delete with
request DTOs, their own field permissions and business validation. Grid does not
unmarshal bodies into ORM entities or dispatch methods by mode. Other-view flags
are reusable assistance, not permission to write. A Controller may combine Schema
and Query results explicitly when an initial combined response is useful.

`grid.HTTPError` maps invalid query input to Controller 400 problems and access
denial to 403. Source failures produce safe 500 problems; underlying SQL/credentials
remain private causes available to the configured OnError observer. Application
error handlers/renderers still control representation. Nothing catches internal
panics or alters Router 404/405/HEAD semantics.

For relation endpoints, delegate to `g.OptionsAction(c, "department")`. The field
is a server-authored identifier. This helper bounds/decodes OptionsRequest,
retrieves the same trusted principal via `authentication.From(c.Request)` as the
other Grid actions, and returns no-store safe responses. Missing or invalid Auth
middleware state becomes the zero anonymous principal. No identity/role claims
are accepted from JSON or headers. Install the existing Auth authentication
middleware before Router guards when integrating sessions; actual Secure and
RBAC Controller protections remain independent. Applications calling Options
directly should obtain the principal through that same authentication API.

## Custom Renderer and CSV export actions

Grid owns no CSV/PDF/Excel/XML generation or export route. An application can bind
a separate Controller action to any custom Renderer. Its action must authorize
the export operation independently, then call `ExportPage` with the same active
Request filters/sort and trusted principal.

```go
exportBinding, err := bindings.Bind("employees", "export",
    func(c *controller.Context) error {
        principal, _ := authentication.From(c.Request)
        // Route-level RBAC and business/source policy must already allow export.
        var request grid.Request
        if err := c.DecodeJSON(&request); err != nil { return err }
        page, err := employees.ExportPage(c.Request.Context(), principal, request)
        if err != nil { return grid.HTTPError(err) }
        return c.Render(http.StatusOK, page)
    }, controller.WithRenderer(applicationCSVRenderer{}))
```

`applicationCSVRenderer` implements the existing `controller.Renderer` contract:
`Render(http.ResponseWriter, *http.Request, int, any) error`. It accepts a Grid Page,
uses only its projected Values and formats them with standard encoding/csv. The
executed ExampleAction source includes a complete independent CSV Renderer and
validated export binding. Grid's public package imports no CSV/PDF engine.

Install the binding explicitly through Handle and finalize the collection; only
then can `Action{ID:"export", Placement:grid.Toolbar, Export:true, Enabled:true,
Binding:exportBinding, Route:"employees.export"}` advertise it. Renderer existence
never creates an endpoint or permission grant. For spreadsheet users, application
formatting must apply the application's formula-injection policy as well.

`ExportPage` requires fresh read/export field policy and the Export view allowlist,
retains active filters, validates sort/read access and uses the same source-level
row scope. It suppresses table action evaluation. Pagination remains bounded;
pageSize=-1 never becomes an export escape hatch. PublicPolicy grants no export.
Resource/action-level export authorization remains the independent endpoint's
responsibility; the field policy alone is not a Controller grant.

For large exports, an explicitly authorized Controller can stream a bounded number
of ExportPage chunks, enforcing an overall row/byte/time budget, cancellation and
fresh policy on each chunk. Reuse the same filter/sort, choose a permitted page
size and stop at HasNext=false. Offset consistency under concurrent writes remains
as documented in pagination; use a source-owned snapshot when required. Grid does
not promise resumable jobs, cursor export, unlimited results or cross-request
transactions. Once a streaming Renderer commits, Controller observes later errors
without rewriting a partial file; the application owns delivery semantics.

## Saved filter template contract

`Template` is serializable state, never a permission claim:

```json
{
  "version":"1",
  "gridId":"employees",
  "name":"Active employees",
  "schemaVersion":"current-authorized-schema-sha256",
  "query":{
    "page":1,"pageSize":25,
    "sort":[{"field":"first_name","direction":"asc"}],
    "filters":{"field":"status","operator":"eq","value":"active"}
  },
  "columns":["id","first_name","status"]
}
```

Use the actual `Schema.schemaVersion`, not the illustrative placeholder above.
`ApplyTemplate(ctx, principal, template)` checks version, Grid ID, bounded nonempty
name, exact current authorized schema hash, column availability/duplicates, then
calls the ordinary authorized Query pipeline. Template Columns choose the returned
projection/order metadata for the application's saved layout; only those column
values survive in rows. No query limit or field permission can be restored from a
template. A revoked field, changed schema or unavailable action changes schema
identity and fails closed; the application may explicitly ask users to revise it.

`GroupBy` is reserved serializable state but any nonempty value rejects in v1.
Aggregation/grouping is not implemented. Query holds active filters, sort and page
size, with no raw SQL/ORM expressions. Column widths/presentation remain the
immutable Grid configuration rather than arbitrary client CSS.

A future optional PresetStore can persist the same Template document with its
own authenticated owner, sharing rules and optimistic revisions. It must call
ApplyTemplate on every load/use, never persist effective grants, and reject or
explicitly migrate stale schemas. Grid v1 provides no PresetStore interface,
user-filter table, Atlas migration, mandatory database or history service.
Round-trip/reapply tests and permission-revocation tests cover this boundary.

Compatibility failures now expose `*grid.TemplateError` with a safe Code:
invalid_template, column_unavailable, filter_incompatible, sort_incompatible or
schema_changed. errors.Is still matches ErrQuery (and ErrDenied where applicable).
Current field types, choice values, operators and permissions are checked before
reporting hash drift; renamed/deleted/revoked fields remain unavailable. There is
no implicit field remapping, filter deletion or normalization. A schema mismatch
still requires explicit owner/client review, even when its conditions remain valid.
The HTTP Controller keeps its safe generic error envelope; applications may map
these safe codes in an independently defined response.

## Migration from Gofer Grid

The investigation read the local read-only Gofer grid implementation, its tests,
usage and historical grid guide, including grid.go, config.go, field.go, orm.go,
condition.go, pagination.go, filter.go, value.go and options/options.go. The
[upstream source](https://github.com/patrickascher/gofer/tree/master/grid) and
[historical documentation](https://patrickascher.github.io/gofer/reference/go/grid/)
remain historical references. Their website fetch was unavailable during this
implementation; the complete repository reference supplied the actual source.
Nothing under legacy is changed.

| Legacy feature | Gomnium v1 decision |
| --- | --- |
| Source abstraction / Orm(model) | Preserved as read-only Source and generated typed `Orm[T](client)` |
| Mutable cached Grid per Controller/action | Removed; explicit stable ID and immutable application-owned instance |
| Mandatory cache / global renderer discovery | Removed; no global cache or registry of live Grid instances |
| Field position/title/description/width/view hints | Preserved as typed validated metadata |
| NewValue table/detail/create/update/export modes | Preserved as explicit Views metadata; only table/export projection executes |
| Field sort/filter mappings | Narrow allowlisted source IDs and typed operators; no SQL fragments |
| Automatic quick/custom filtering | Explicit text search fields and bounded AND/OR AST |
| Pagination including limit=-1 | Positive bounded sizes, checked arithmetic, optional honest totals |
| CRUD/http-method/mode dispatch | Removed; independently bound Controller actions |
| Relation select/options | Explicit label/value fields, independent authorization and pagination |
| Recursive relation reflection / guessed second or third label field | Removed; nonrecursive edge descriptors, no implicit expansion |
| Frontend action flags | Explicit verified bindings, fresh RBAC and optional row/batch conditions |
| Built-in CSV export | Independent application Renderer and bounded ExportPage |
| UserGrid/UserGridFilter/UserGridSort/UserGridField persistence | Deferred; versioned Template round-trip/revalidation only |
| History/file-upload/delete callbacks | Removed from Grid ownership |
| Grouping hints | No grouping aggregates promised in v1 |

The historical docs advertised a CRUD backend, automatic frontend validation and
relation selectors. Source inspection showed important limits: Details was disabled
as unimplemented in the action documentation; relation sorting/filtering had TODOs;
label inference depended on struct field position; DATE filtering included an
unimplemented branch and driver-specific string SQL. Documented page-size defaults
also differed from code. The old Source required cache, lifecycle, CRUD and callback
methods even for a table-only source, and export removed pagination bounds.

Gomnium preserves the useful configuration/source concepts while using the actual
Ent engine, explicit source ownership, no runtime ORM mutation or client SQL,
backend field enforcement and documented wire types. Frontend validation remains
advisory. This is the framework successor's new contract, not a compatibility
layer for Controller modes, legacy ORM scopes or global mutable state.

## Employee Grid with secure row keys and conditional actions

This example uses the existing generated Employee/Department/Skill/Profile graph.
The complete JSON below is produced and compared by the executed wire-contract test
through the real generated Ent executor and unit SQL driver. The separate tagged
suite covers actual PostgreSQL/Auth/RBAC; it must run in trusted dev/CI.

### Authoritative model declarations

The immutable unique PublicID uses an already supported UUID field. Its database
default generates independent UUIDs; it is not an encoding of the private numeric ID.
Generate with Gomnium ORM's existing compiler, never a separate authored Ent schema.

```go
// Package models is the executed Grid integration fixture, not an application.
package models

import (
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"time"
)

type Employee struct {
	orm.Model    `orm:"table:grid_employees"`
	ID           int
	PublicID     uuid.UUID `orm:"default:new;unique;immutable"`
	FirstName    string    `orm:"required;minlen:1;maxlen:80" json:"first_name"`
	Status       string    `orm:"default:active"`
	Salary       int
	Active       bool `orm:"default:true"`
	BirthDate    *time.Time
	DepartmentID *int
	Secret       string      `orm:"sensitive"`
	Token        string      `orm:"writeonly"`
	Private      string      `json:"-"`
	Department   *Department `orm:"relation:belongsTo;ref:Employees;fk:DepartmentID"`
	Profile      *Profile    `orm:"relation:hasOne;ref:Employee"`
	Skills       []*Skill    `orm:"relation:manyToMany;ref:Employees"`
}
type Department struct {
	orm.Model `orm:"table:grid_departments"`
	ID        int
	Name      string      `orm:"unique"`
	Employees []*Employee `orm:"relation:hasMany;ref:Department"`
}
type Skill struct {
	orm.Model `orm:"table:grid_skills"`
	ID        int
	Name      string
	Employees []*Employee `orm:"relation:manyToMany;ref:Skills"`
}
type Profile struct {
	orm.Model  `orm:"table:grid_profiles"`
	ID         int
	EmployeeID int
	Bio        string
	Employee   *Employee `orm:"relation:belongsTo;ref:Profile;fk:EmployeeID"`
}
```

### Explicit configuration

The Controller edit/delete bindings are independently registered and finalized.
The application supplies the existing RBAC Authorizer and its explicit field maps.
No role or permission is created by Grid configuration.

```go
policy, err := grid.NewRBACPolicy(authorizer, "employees:read",
    map[string]map[grid.Operation]string{
        "first_name": {
            grid.Read:"employees.first_name:read",
            grid.FilterPermission:"employees.first_name:filter",
            grid.SortPermission:"employees.first_name:sort",
        },
        "status": {
            grid.Read:"employees.status:read",
            grid.FilterPermission:"employees.status:filter",
            grid.SortPermission:"employees.status:sort",
        },
        "public_id": {grid.IdentityPermission:"employees.public_id:identify"},
        // Add each other eligible field explicitly. Salary and numeric ID read
        // are deliberately absent for this role; there is no wildcard grant.
    },
    map[string]string{"edit":"employees:edit","delete":"employees:delete"},
)
if err != nil { return err }
source, err := grid.Orm[models.Employee](client)
if err != nil { return err }
employees, err := grid.New(grid.Config{
    ID:"employees", Title:"Employees", TitleKey:"models.employee.title",
    PageSize:25, AllowedPageSizes:[]int{10,25,50,100}, Policy:policy,
    Identity:&grid.Identity{
        Fields:[]string{"public_id"},
        Resolve:func(ctx context.Context, actor auth.Principal, row grid.Row)(string,error){
            return row["public_id"].(string),nil
        },
    },
    Fields:[]grid.FieldOptions{
        {ID:"id", Views:&grid.Views{}, Sortable:grid.Bool(false)},
        {ID:"first_name", Searchable:grid.Bool(true), Width:"180px",
            DefaultSort:&grid.DefaultSort{Direction:grid.Asc, Priority:1}},
        {ID:"status", Type:grid.Enum, Values:[]string{"active","archived"}},
    },
    Actions:[]grid.Action{
        {ID:"edit", Placement:grid.RowPlacement, Enabled:true,
            Binding:editBinding, Route:"employees.edit", Fields:[]string{"status"},
            DisabledReasonKey:"employees.archived",
            CanExecute:func(ctx context.Context, actor auth.Principal, action string,
                row grid.Row)(grid.Availability,error){
                return grid.Availability{Enabled:row["status"]!="archived"},nil
            }},
        {ID:"delete", Placement:grid.RowPlacement, Enabled:false,
            Binding:deleteBinding, Route:"employees.delete"},
    },
},source)
if err != nil { return err }
```

The complete wire fixture additionally maps the read/filter/sort keys for active,
birth_date, department_id and the three relation descriptors. It grants public_id
identify without normal public_id read. Salary and numeric ID are absent from
metadata and Values. Both remain subject to source policy; no identity permission
is inferred from model discovery. Tenant/ownership applications also inject the
ordinary source Scope. Public and protected examples use the same explicit source
contract; this example is protected through RBAC rather than a PublicPolicy.

### Generated schema

The configured row identity is available, first_name has a validated default ASC
sort, salary is denied, and no numeric ID column is offered. Status is explicitly
narrowed to an enum vocabulary without claiming a native ORM/database enum type.
The existing Locale keys/fallbacks remain model-owned.

```json
{
  "rowKey": true,
  "version": "1",
  "schemaVersion": "0910ff7e934d18725bdaaa1968f0d9bcbfa974ab6ac12a4dedc351e1ae7a1952",
  "grid": {
    "id": "employees",
    "title": "Employees",
    "titleKey": "models.employee.title",
    "subtitle": "Team directory",
    "subtitleKey": "grids.employees.subtitle",
    "description": "Find employees by name, status and department.",
    "descriptionKey": "grids.employees.description",
    "showTitle": true,
    "showDescription": true,
    "rowSelection": false,
    "rowActions": true,
    "pagination": true,
    "filtering": true,
    "advancedFilter": true,
    "quickSearch": true,
    "pageSize": 25,
    "allowedPageSizes": [
      10,
      25,
      50,
      100
    ],
    "maxPageSize": 100,
    "count": true
  },
  "fields": [
    {
      "jsonType": "string",
      "id": "first_name",
      "type": "string",
      "label": "First name",
      "labelKey": "models.employee.fields.first_name.label",
      "nullable": false,
      "required": true,
      "minLength": 1,
      "maxLength": 80,
      "sortable": true,
      "sortDirections": [
        "asc",
        "desc"
      ],
      "defaultSort": {
        "direction": "asc",
        "priority": 1
      },
      "filterable": true,
      "filterOperators": [
        "eq",
        "ne",
        "contains",
        "containsFold",
        "startsWith",
        "endsWith",
        "in"
      ],
      "searchable": true,
      "visible": true,
      "views": {
        "table": true,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 2,
      "width": "180px"
    },
    {
      "jsonType": "string",
      "id": "status",
      "type": "enum",
      "label": "Status",
      "labelKey": "models.employee.fields.status.label",
      "nullable": false,
      "default": "active",
      "values": [
        "active",
        "archived"
      ],
      "sortable": true,
      "sortDirections": [
        "asc",
        "desc"
      ],
      "filterable": true,
      "filterOperators": [
        "eq",
        "ne",
        "in"
      ],
      "visible": true,
      "views": {
        "table": true,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 3
    },
    {
      "jsonType": "boolean",
      "id": "active",
      "type": "boolean",
      "label": "Active",
      "labelKey": "models.employee.fields.active.label",
      "nullable": false,
      "default": true,
      "sortable": true,
      "sortDirections": [
        "asc",
        "desc"
      ],
      "filterable": true,
      "filterOperators": [
        "eq"
      ],
      "visible": true,
      "views": {
        "table": true,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 5
    },
    {
      "jsonType": "string",
      "id": "birth_date",
      "type": "datetime",
      "label": "Birth date",
      "labelKey": "models.employee.fields.birth_date.label",
      "nullable": true,
      "sortable": true,
      "sortDirections": [
        "asc",
        "desc"
      ],
      "filterable": true,
      "filterOperators": [
        "eq",
        "ne",
        "before",
        "after",
        "between",
        "in",
        "isNull",
        "isNotNull"
      ],
      "visible": true,
      "views": {
        "table": true,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 6
    },
    {
      "jsonType": "number",
      "id": "department_id",
      "type": "integer",
      "label": "Department id",
      "labelKey": "models.employee.fields.department_id.label",
      "nullable": true,
      "sortable": true,
      "sortDirections": [
        "asc",
        "desc"
      ],
      "filterable": true,
      "filterOperators": [
        "eq",
        "ne",
        "gt",
        "gte",
        "lt",
        "lte",
        "between",
        "in",
        "isNull",
        "isNotNull"
      ],
      "visible": true,
      "views": {
        "table": true,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 7
    },
    {
      "id": "department",
      "type": "relation",
      "label": "Department",
      "labelKey": "models.employee.fields.department.label",
      "nullable": true,
      "readOnly": true,
      "sortable": false,
      "filterable": false,
      "visible": false,
      "views": {
        "table": false,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 8,
      "relation": {
        "kind": "belongsTo",
        "target": "department",
        "valueType": "integer",
        "multiple": false
      }
    },
    {
      "id": "profile",
      "type": "relation",
      "label": "Profile",
      "labelKey": "models.employee.fields.profile.label",
      "nullable": true,
      "readOnly": true,
      "sortable": false,
      "filterable": false,
      "visible": false,
      "views": {
        "table": false,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 9,
      "relation": {
        "kind": "hasOne",
        "target": "profile",
        "valueType": "integer",
        "multiple": false
      }
    },
    {
      "id": "skills",
      "type": "relation",
      "label": "Skills",
      "labelKey": "models.employee.fields.skills.label",
      "nullable": false,
      "readOnly": true,
      "sortable": false,
      "filterable": false,
      "visible": false,
      "views": {
        "table": false,
        "detail": true,
        "create": false,
        "update": false,
        "export": false
      },
      "position": 10,
      "relation": {
        "kind": "manyToMany",
        "target": "skill",
        "valueType": "integer",
        "multiple": true
      }
    }
  ],
  "columns": [
    "first_name",
    "status",
    "active",
    "birth_date",
    "department_id"
  ],
  "defaultSort": [
    {
      "field": "first_name",
      "direction": "asc"
    }
  ],
  "actions": [
    {
      "id": "edit",
      "labelKey": "controllers.employees.actions.edit",
      "placement": "row",
      "route": "employees.edit",
      "enabled": true
    },
    {
      "id": "delete",
      "labelKey": "controllers.employees.actions.delete",
      "placement": "row",
      "route": "employees.delete",
      "enabled": false
    }
  ]
}
```

### Generated page

`Query(ctx, principal, grid.Request{Page:2})` has pageSize 25 and matching count 237.
The fixture returns one representative record; live pages contain up to 25 rows.
User sorting is first_name ASC; the source appends its private numeric PK ordering
for stability. That technical ordering grants no read/sort metadata or values.

```json
{
  "columns": [
    "first_name",
    "status",
    "active",
    "birth_date",
    "department_id"
  ],
  "version": "1",
  "gridId": "employees",
  "schemaVersion": "0910ff7e934d18725bdaaa1968f0d9bcbfa974ab6ac12a4dedc351e1ae7a1952",
  "rows": [
    {
      "key": "a0000000-0000-4000-8000-000000000042",
      "values": {
        "active": true,
        "birth_date": "1990-01-02T00:00:00Z",
        "department_id": 7,
        "first_name": "Anna",
        "status": "archived"
      },
      "actions": {
        "delete": {
          "enabled": false
        },
        "edit": {
          "enabled": false,
          "reasonKey": "employees.archived"
        }
      }
    }
  ],
  "pagination": {
    "page": 2,
    "pageSize": 25,
    "totalRows": 237,
    "totalPages": 10,
    "hasNext": true,
    "hasPrevious": true
  },
  "applied": {
    "page": 2,
    "pageSize": 25,
    "sort": [
      {
        "field": "first_name",
        "direction": "asc"
      }
    ]
  },
  "actions": [
    {
      "id": "edit",
      "labelKey": "controllers.employees.actions.edit",
      "placement": "row",
      "route": "employees.edit",
      "enabled": true
    },
    {
      "id": "delete",
      "labelKey": "controllers.employees.actions.delete",
      "placement": "row",
      "route": "employees.delete",
      "enabled": false
    }
  ]
}
```

The frontend uses Record.key for row tracking and route input. Edit is disabled for
the archived row; Delete is globally disabled. The executing Controller must still
recheck resource/field access, record selection, CSRF and business rules. A key is
not authority. Neither callback nor button configuration creates CRUD endpoints.

### Independent CSV Renderer action

The executed example in the Grid package independently binds an export Controller,
installs it through BoundAction.Handle, finalizes Router and attaches an application
CSV Renderer via controller.WithRenderer. It calls ExportPage with the trusted
principal and active Request, receiving only authorized export fields in bounded
pages. It does not export hidden identity keys automatically. See
[Controller setup](#explicit-controller-and-router-actions), [CSV/export integration](#custom-renderer-and-csv-export-actions),
[row identity](#secure-row-identity) and [type support](#field-types-and-frontend-assistance).


### Preserve presence when decoding a write

For a typed request struct, optional pointer fields with `omitempty` can represent supplied zero values. Use `json.RawMessage` or a nullable wrapper for fields that accept an explicit clear. Inside `UnmarshalJSON`, declare a local type without methods and pass it to `grid.DecodeInput`.

```go
func (in *Change) UnmarshalJSON(body []byte) error {
    type wire Change
    return grid.DecodeInput(body, (*wire)(in))
}
```

The decoder rejects unknown, duplicated or incorrectly cased top-level keys and values whose presence or null state the struct cannot preserve. Use it on a request DTO with an explicit field inventory. The controller still limits body size. The Grid still checks each submitted field in `PrepareWrite`.
