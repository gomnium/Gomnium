# ORM

`github.com/gomnium/gomnium/orm` provides a Go model API powered by generated Ent
builders. Structs and their reviewed build-time metadata are the authoritative schema. Gomnium generates Ent schemas,
the native Ent graph, and typed facade methods; applications do not maintain a
second schema by hand. There is no reflection-based SQL executor or global pool.

See [native field types](#native-field-types) and the [complete Employee model](#native-employee-example)
for exact decimals, civil dates/times, choices and credential safety.

## Quick start

Declare models in one application file, for example `models/models.go`:

```go
package models

import "github.com/gomnium/gomnium/orm"

type User struct {
    orm.Model
    ID     int
    Name   string `orm:"required;maxlen:80"`
    Email  string `orm:"unique"`
    Orders []*Order `orm:"relation:hasMany;ref:User"`
}

type Order struct {
    orm.Model
    ID     int
    UserID *int
    Total  float64 `orm:"min:0"`
    User   *User `orm:"relation:belongsTo;ref:Orders;fk:UserID"`
}
```

Models may be declared across several Go files in that package.
Run a build-time generator using the public [generate](#code-generation) package.
For application module `example.com/shop`, the complete generator program is:

```go
//go:build ignore

package main

import (
    "log"
    "github.com/gomnium/gomnium/orm/generate"
)

func main() {
    err := generate.Generate(generate.Options{
        Source: "models",
        SchemaTarget: "models/schema",
        EntTarget: "models/ent",
        EntPackage: "example.com/shop/models/ent",
        Output: "models/orm_gen.go",
    })
    if err != nil { log.Fatal(err) }
}
```

Save it as `generate.go` at the application root and run `go run generate.go`.
Use the application's Ent version pinned in `go.mod`; this framework tests Ent
v0.14.6. Generated artifacts belong in version control.

## NewClient

The generated package exports `NewClient(db *sql.DB, dialect string,
options ...ent.Option) (*Client, error)`. Obtain `db` from the existing Database
module, then call `models.NewClient(db, dialect.Postgres)`. Construction performs
no I/O or migration. `Client.Close` never closes the borrowed pool. The application
drains work and closes its pool last. Independent clients can share that pool.

The native Ent graph is embedded as `client.Client`. Its ordinary methods,
entity clients, hooks, interceptors and SQL transaction features remain available.
No Database provider is imported by ORM; PostgreSQL is the verified dialect.
MySQL/SQLite driver wrapping is available but their database behavior is unverified.

## Create, First, Update and Delete

Inside application code with a live `ctx` and generated `client`:

```go
user := models.User{Name: "John", Email: "john@example.com"}
if err := user.Create(ctx, client); err != nil { return err }
// user.ID is populated; model state now has a scalar snapshot.
if err := user.First(ctx, client, orm.Eq("ID", user.ID)); err != nil { return err }
user.Name = "John Smith"
if err := user.Update(ctx, client); err != nil { return err }
return user.Delete(ctx, client)
```

These are generated pointer methods. Nil receivers, clients and underlying
Ent clients return `orm.ErrConfiguration`; query executors also reject typed nils. All operations take context and an explicit
client. `First` replaces the receiver only on success. Empty `First` returns
`orm.ErrNotFound`; empty `All` returns an empty slice. `Update` and `Delete` reject
zero or changed primary keys. Ent constraint/validation errors remain inspectable
with the generated `ent.IsConstraintError`/`ent.IsValidationError` helpers.

## All, Count and query conditions

```go
users, err := client.QueryUser().
    Where(orm.Gt("ID", 10), orm.Contains("Name", "John")).
    OrderBy(orm.Asc("Name")).Page(1, 20).All(ctx)
count, err := orm.Query[models.User](client).Where(orm.Gt("ID", 10)).Count(ctx)
```

The generated `QueryUser` checks the graph at compile time. Generic `Query[T]`
checks graph/model compatibility at runtime and returns `ErrConfiguration` on a
mismatch. Conditions validate exact Go field names and concrete value types;
unknown names never become SQL. Count ignores pagination and counts the filtered
root set. First defaults to primary-key order. Queries are immutable branches;
construct them before concurrent use and treat supplied values as immutable.

## Changed fields and explicit writes

A successful load/create stores detached scalar snapshots. Update compares only
loaded fields, including intentional empty strings, false, zero and nil pointers.
There is no interception of Go assignment. `Select("Name")` also loads ID and does
not mark other fields loaded. Unloaded changes require explicit selection:

```go
partial := models.User{ID: 42, Name: ""}
err := partial.Update(ctx, client, "Name") // explicit write; validation still applies
```

`Update` without a snapshot or explicit names fails with `ErrUnloaded`. Native
Ent writes may bypass facade snapshots. Successful Update refreshes scalars and
invalidates relation snapshots; unselected pending local edits are discarded.
Unchanged stale fields are not written, but competing edits to the *same* field
remain last-writer-wins. Use transactions/Ent predicates for optimistic locking.
Mutable model instances are not safe for concurrent mutation. Copying a model
shares its pointer/slice field values in normal Go fashion; snapshots are detached.

## Relations

Declare both inverse edges and an explicit `fk` on BelongsTo. Relationship fields
are `*Model` or `[]*Model`. HasOne, HasMany, BelongsTo, ManyToMany, nullable FKs and
self-referencing edges use native Ent relations and database constraints.

```go
users, err := client.QueryUser().With(
    orm.With("Orders").Where(orm.Gt("Total", 10.0)),
).All(ctx)
err = user.AddOrders(ctx, client, order.ID)
err = user.ReplaceOrders(ctx, client) // explicitly clear associations
```

Relations are never inferred from omitted slices during Update. Create rejects
nonempty relationship fields. `user.CreateGraph(ctx, client, callback)` creates the
parent and runs explicit child/association writes in one Ent transaction. The
original created ID is reloaded inside the transaction after the callback;
the receiver is assigned from that persisted scalar state only after commit
succeeds. Unsaved callback edits (including changed IDs) are discarded. Saved
parent updates are retained; returned relations are unloaded. A failed refresh
rolls back the graph. Use `WithTx` directly when custom
isolation or parent default-field selection is required. Generated Add/Remove/Replace methods operate on existing IDs; unique
edges have Set methods, where the zero ID explicitly clears the edge. Required
FKs cannot be cleared. No operation implicitly deletes child rows. Check
`model.Loaded("Orders")` to distinguish unloaded from loaded empty relations.
Eager loading is explicit, batched by Ent, nested to depth 16 and filterable;
partial scalar selection combined with eager loading is rejected. See
[relations](#relations-1) and [eager loading](#eager-loading).

## Fields, defaults and validation

See [fields and tags](#fields-and-tags) for the exact grammar, supported scalar
types, integer/UUID primary keys, compound indexes and permission rules. Scalar
constraints become Ent validators/indexes. Implement `Validate(context.Context)
error` for model-level rules; it sees the in-memory model, including zero values
of unloaded fields. Prefer native Ent hooks for rules about the mutation itself.
Declared defaults apply on Create when a field is zero; passing its name explicitly
to Create forces its scalar zero value. `sensitive` retains readable values while
marking native Ent serialization as sensitive; authored facade values need their
own serialization/logging policy. Defaults on nullable pointers are rejected
because explicit-null creation would otherwise be ambiguous.

## Soft deletion, hooks and transactions

Opt in with `DeletedAt *time.Time` tagged `orm:"softdelete"`. Normal queries exclude
deleted roots and eager children. `WithDeleted`/`DeletedOnly` change root selection.
`Delete` sets the timestamp; `Purge` explicitly requests irreversible deletion.
Soft deletion does not release unique values or cascade to children. Native Ent
access can bypass facade policy and must be reviewed accordingly.

Use native per-client Ent hooks/interceptors; after-mutation is not after-commit.
Soft Delete is an Ent UpdateOne mutation. Generated `Begin(ctx, *sql.TxOptions)`
and `WithTx(ctx, options, func(*Client) error)` use real Ent transactions. Raw SQL
on the callback client participates in the same transaction. SQL on the original
pool does not. See [transactions](#transactions) for rollback and ownership.

## Generation and migration ownership

The generator accepts one package directory or an explicit source file, with explicit fields/edges,
int or UUID ID, scalar literals/defaults, and named single/composite indexes.
Unknown/conflicting options fail. Generated directories reject authored Go source
and symlinks. The complete schema, native graph and facade are staged and
compiled before publication. Validation failures preserve previous artifacts;
publication errors roll back replacements. Multiple paths are not crash-atomic;
see [generation guarantees](#code-generation). `generate.Check` compares all artifacts
without rewriting them. `make orm-check` protects the framework fixture in CI.

Atlas migration histories remain application-owned, reviewed and explicitly
applied. ORM construction never invokes Schema.Create. Test-only schema creation
is confined to disposable databases. Existing Auth/Session migrations and data are
unchanged. See [migrations](#migrations).

## Limits and Gofer migration

Unlike Gofer, there is no Init/Scope metadata cache, global builder, automatic
graph save/delete, arbitrary SQL-string conditions or loading-strategy registry.
Generated field maps replace database inspection. Query caching is application
policy with explicit invalidation; Cache is not mandatory. Polymorphic edges,
arbitrary embedded fields, arbitrary Scanner/Valuer custom types, composite primary
keys, custom join columns, arbitrary SQL expressions and unreviewed PostgreSQL-specific
schema annotations are not supported by the struct compiler. Use a separately owned
native Ent graph for such schemas; this release does not generate facade methods
for arbitrary authored Ent graphs.

The complete [Auth ORM store](../auth/store/orm/README.md) uses this generated
facade for ordinary persistence, with explicit dialect capabilities for locking,
conditional identity upserts, hash compare-and-swap and receipt SQL in one actual
Ent transaction. The earlier native PostgreSQL adapter has been retired after trusted dev
security/concurrency verification. Framework/application
graphs and their transactions remain independent even when sharing a pool.

## Verification

`make verify MODULE=orm`, `make coverage MODULE=orm`, `make orm-check`, then full
`make verify`. `orm/ormtest` supplies a reusable CRUD contract. Unit tests run with
no database or Docker. The tagged PostgreSQL suite uses Testcontainers and must
run in trusted dev/CI; the restricted agent never runs Docker. Generated example
graphs and contract helpers execute in tests but are excluded from production
instrumentation under the existing private-fixture/helper policy. The raw profiles retain generated production code. The handwritten coverage
threshold excludes only files with Go's standard leading generated marker;
handwritten files in mixed model packages remain included.

The Auth store models in `auth/store/orm/models` exercise assigned/shared UUID
keys, exact FK names, PostgreSQL types/defaults, named checks, partial indexes and
native conditional upserts. Their compiled DDL is compared against the
immutable deployed history and Atlas snapshot offline. Trusted dev verified PostgreSQL schema/data/security behavior before retirement;
rerun the final test layout in dev/CI; see [Ent integration](#ent-integration).

Public interface eligibility is separate from internal ORM access. Use
`orm:"exposure:protected"` for business fields requiring explicit server-side
field grants and a valid Auth principal; `exposure:private` permanently excludes
fields from generated public inventories. Existing sensitive/write-only/password/
json-excluded fields retain their exclusions. Regenerate models when adopting
classification; no DDL migration is needed solely for it. See
[fields and tags](#fields-and-tags) and [Grid security](../grid/README.md#resource-field-and-action-security).


## Detailed reference

- [Getting Started](#getting-started)
- [Models](#models)
- [Native field types](#native-field-types)
- [Native Employee example](#native-employee-example)
- [Fields and Tags](#fields-and-tags)
- [CRUD](#crud)
- [Querying](#querying)
- [Relations](#relations-1)
- [Eager Loading](#eager-loading)
- [Validation](#validation)
- [Soft Delete](#soft-delete)
- [Hooks](#hooks)
- [Transactions](#transactions)
- [Ent Integration](#ent-integration)
- [Code Generation](#code-generation)
- [Migrations](#migrations)

## Getting Started

Define the application structs shown in the [overview](README.md), run the public
`generate.Generate` program, review the output and generate an Atlas migration.
Apply that reviewed migration explicitly before serving requests.

Create the pool through `database.New("postgres", postgres.Options{...})`, then
construct your generated `models.NewClient(db, dialect.Postgres)`. Inject that
client into application services. No ORM import opens a connection or starts work.
Close the application pool after all consumers, including SCS, have drained.

The framework's compile-checked declarations are in its private test graph; the
public documentation examples use application-owned `example.com/shop/models`.
The exact generator program in the overview is complete, while CRUD snippets
belong inside functions with `ctx` and `client` already available.

## Models

Embed `orm.Model` by value and declare an exported `ID int` for an auto-increment
key. Alternatively use `ID uuid.UUID` tagged `orm:"default:new"`, importing
`github.com/google/uuid`. Without `default:new`, a UUID ID is assigned by the
caller: Create rejects the zero UUID. UUID IDs accept `column`, `immutable` and
`default:new` only. Relationship FKs match the exact target key type.

Use one package directory for related models. Files such as `user.go`, `order.go`,
`address.go`, `role.go` and `permission.go` participate in one generation run:
`generate.Options{Source: "models", ...}`. Explicit file selection is also supported.
See [generation](#code-generation) for deterministic discovery and failure rules.

The embedded Model accepts `orm:"table:application_users"`; otherwise Ent chooses
its table name. `orm:"schema:public;table:application_users"` additionally qualifies
the SQL namespace. Ent requires an explicit namespace on **every model** in such
a graph; mixing qualified and implicit models is rejected. Namespaces and table
names are validated identifiers. No arbitrary SQL is accepted in these options.

Model types and persisted fields must be exported. Arbitrary embedding, generics,
aliases/derived model types and host-dependent model declarations are unsupported.
Types without orm.Model are ignored. `orm:"-"` excludes an exported application
field from persistence. Unknown/conflicting options fail generation.

The declarations are authoritative. Edit them, regenerate, review the migration,
and apply it separately. Never maintain a competing generated Ent schema by hand.
Model instances are mutable request-owned values. Model.Loaded distinguishes
unloaded fields/edges from loaded zero/nil/empty values without exposing snapshots.
Generated CRUD/query/association methods reject nil model/client configuration;
First never mutates a receiver on failure. Nil Tx.Client returns nil; passing it
to facade operations yields orm.ErrConfiguration. Native unexpected failures and
operational errors remain visible.

### Assigned shared primary keys

A dependent zero-or-one entity can use its owner's UUID as both its primary and
foreign key. Declare its ID with `orm:"column:user_id;immutable"`, its belongsTo
relationship with `fk:ID`, and the owner's inverse with hasOne. Create the owner
first, assign that exact ID to the dependent, and create both in one WithTx when
atomicity is needed. No duplicate FK field or random dependent key is generated.

Only assigned immutable UUID keys with a matching UUID owner and hasOne inverse
are supported. Relationship eager loading, predicates and traversal work normally;
the facade omits association mutation methods for both shared-key ends. Changing
ownership would change the primary key. Native access remains trusted. Composite
receipt keys are outside the supported model grammar; see [Ent integration](#ent-integration).

[Generation metadata](#trusted-build-time-schema-metadata)
can add reviewed PostgreSQL constraints and storage details to the same declarations.

## Native field types

Go declarations and associated `generate.FieldMetadata` are the source of truth.
Generation produces Ent schemas, builders, validators, storage mappings and safe
`ORMMetadata`/`ORMDecode`/`ORMRow` methods. No runtime source scanning occurs. Internal FieldDescriptor.Storage identifies
the Go representation; DatabaseType records explicit PostgreSQL mappings (empty
means Ent owns the default), and JSONType records the wire kind. DatabaseType and
internal Go names are not copied into Grid frontend descriptors.

| Logical type | Go declaration | PostgreSQL | JSON | Scalar sorting |
| --- | --- | --- | --- | --- |
| string | string | Ent varchar, or explicit text | string | yes |
| text | string + TypeText | text | string | yes |
| password | string + TypePassword | optional sensitive text | absent from safe inventory | never |
| integer | int/int8…int64, uint…uint64 | Ent integer/bigint mapping | integer | yes |
| float | float32/float64 | real/double precision | number | yes |
| decimal | orm.Decimal + Precision/Scale | numeric(p,s) | decimal string | yes |
| boolean | bool | boolean | boolean | yes |
| date | orm.Date | date | YYYY-MM-DD | yes |
| time | orm.Time | time without time zone | HH:mm:ss[.ffffff] | yes |
| datetime | time.Time + optional TypeDateTime | timestamptz when explicit | RFC 3339 with offset | yes |
| enum | string + TypeEnum/Values | varchar plus named CHECK | permitted string | yes |
| set | orm.Set + Values | jsonb plus named CHECK | sorted distinct string array | no |
| uuid | uuid.UUID | uuid | UUID string | yes |
| json | orm.JSON | jsonb | JSON value | no |

Graphs adopting these logical metadata declarations currently require PostgreSQL;
the generated facade constructor rejects other dialects. Legacy graphs keep their
existing dialect support. Do not bypass this check with a manually assembled native
client and expect equivalent storage semantics.

Pointers express nullable scalars; pointer defaults and `required` remain invalid.
`required`, `min/max`, `minlen/maxlen`, `default`, `unique`, `immutable`, `readonly`,
`writeonly`, `sensitive` and Locale overrides retain their existing meanings.
Decimal min/max use exact rational comparisons, without float conversion. Bounds
on other numeric Go types retain native Ent behavior. Native ints retain lossless
numeric wire spelling: clients needing values beyond JavaScript's safe integer
range must use a lossless JSON parser. Unsigned storage remains subject to the
supported database's signed range. No unsigned PostgreSQL integer is promised.

Existing time.Time declarations keep their previous Ent storage mapping. Explicit
TypeDateTime selects timestamptz and requires migration review on existing columns.
It represents an instant; JSON preserves its offset and PostgreSQL preserves the
instant, not the original timezone name. Date and Time never convert timezones.
A Date scanner extracts the civil date in the SQL value's own location. Time
accepts zero through 23:59:59.999999, rejecting offsets, leap seconds, 24:00:00 and
higher precision. PostgreSQL `time` permits 24:00:00; such pre-existing values need
explicit cleanup before adopting this narrower application type.

Use `ParseDate`, `ParseTime`, `ParseDecimal`, `ParseJSON` and `NewSet`. Their values
implement Scanner/Valuer and JSON codecs. Decimal uses the existing pgx Numeric
codec for validation, rejects exponent/NaN/infinity input and never rounds excess
scale. A direct conversion such as `orm.Decimal("1.001")` still undergoes generated
Ent validation. Precision is 1–1000, scale is 0–precision; limits apply before SQL.
No new decimal dependency or arithmetic API is introduced.

Set uses immutable canonical JSON text internally, with an array wire format.
`NewSet("sql", "go")` returns `["go","sql"]`; duplicates are rejected. JSON decoding
and database scanning canonicalize order. Direct noncanonical conversions fail
validation. Allowed values and optional MinSelections/MaxSelections are validated
by Ent; PostgreSQL CHECKs enforce array shape, vocabulary containment and count.
Duplicate/canonical-order enforcement belongs to the generated write boundary;
trusted raw SQL can bypass it. Empty Set is `[]`; nil *Set is SQL NULL. JSON's zero
value is JSON null; nil *JSON is SQL NULL. Both JSON null and SQL NULL serialize as
null, but SQL isNull filters test SQL NULL. JSON shape/depth validation beyond
syntax belongs to the application. Grid bounds output sizes.

Enum uses constrained strings rather than native PostgreSQL ENUM, avoiding global
type lifecycle management. `Values` supplies 1–256 distinct nonempty stored values.
Defaults must belong to the vocabulary. `ValueLabelKeys` references existing Locale
keys. Alternatively `FieldLocalization.Values` supplies source phrases: generation
registers models.<model>.fields.<field>.values.<value> through the existing Locale
metadata path. Values used in derived keys must be valid Locale key segments;
otherwise supply explicit keys. Labels never become stored values.

Password classification is intentionally restrictive: generic facade and native
Ent writes reject supplied passwords/hashes; an absent password is allowed. Grid
cannot discover the field, expose it in any view, query it or override it back
into visibility. Existing Auth credential models/services retain their reviewed
hashing and persistence boundary and are not silently reclassified. This release
adds no generic credential writer, password form or automatic hashing. Do not
marshal/log whole authored models: application-owned serialization and trusted
raw SQL are outside Grid's projection guarantee. Use Auth for credentials and
independently authorize explicit create/update actions.

See the [compiled Employee example](#native-employee-example), [generation](#code-generation),
[validation](#validation) and [migration rules](#migrations).

## Native Employee example

This complete model package is exercised through the shared compiler and real
Ent query builders by Grid's private fixture. Auth credentials should normally
remain separate; Password below demonstrates rejected generic writes.

```go
package models

import (
	"github.com/gomnium/gomnium/orm"
	"github.com/google/uuid"
	"time"
)

// NativeEmployee exercises the application model API, not authored Ent schemas.
type NativeEmployee struct {
	orm.Model
	ID           int
	Name         string `orm:"required;maxlen:80"`
	Description  string
	Password     string
	Age          int         `orm:"min:0;max:150"`
	Salary       orm.Decimal `orm:"default:0.00"`
	Active       bool        `orm:"default:true"`
	BirthDate    *orm.Date
	WorkStart    orm.Time  `orm:"default:00:00:00"`
	CreatedAt    time.Time `orm:"default:now"`
	Status       string    `orm:"default:active"`
	Skills       orm.Set   `orm:"default:[]"`
	PublicID     uuid.UUID `orm:"default:new;unique;immutable"`
	Extra        *orm.JSON
	DepartmentID *int
	Department   *Department      `orm:"relation:belongsTo;ref:NativeEmployees;fk:DepartmentID"`
	Projects     []*NativeProject `orm:"relation:manyToMany;ref:Employees"`
}

// NativeProject is a relationship target; Skills above remains a finite Set.
type NativeProject struct {
	orm.Model
	ID        int
	Name      string
	Employees []*NativeEmployee `orm:"relation:manyToMany;ref:Projects"`
}

 type Department struct {
 orm.Model
 ID int
 Name string
 NativeEmployees []*NativeEmployee `orm:"relation:hasMany;ref:Department"`
}
```

In the generator's existing `generate.Options.Metadata`, associate:

```go
map[string]generate.ModelMetadata{
    "NativeEmployee": {
        Localization: &generate.ModelLocalization{
            ID: "native_employee", Language: "en", Title: "Employees",
            Public: true, DiscoverFields: true,
        },
        Fields: map[string]generate.FieldMetadata{
            "Description": {Type: orm.TypeText},
            "Password": {Type: orm.TypePassword},
            "Salary": {Precision: 12, Scale: 2},
            "CreatedAt": {Type: orm.TypeDateTime},
            "Status": {
                Type: orm.TypeEnum, Values: []string{"active", "archived"},
                ValueLabelKeys: map[string]string{
                    "active": "employees.status.active",
                    "archived": "employees.status.archived",
                },
            },
            "Skills": {Values: []string{"go", "sql", "python"}},
        },
    },
}
```

The generator imports `github.com/gomnium/gomnium/orm` and
`github.com/gomnium/gomnium/orm/generate`. Use your real application module's Ent
package and output paths as in the [generation guide](#code-generation).
Set Skills is a finite vocabulary without foreign keys. Projects is an actual
Ent ManyToMany edge to independently stored records; the two are not interchangeable.
Department is a nullable BelongsTo with an actual foreign key and inverse HasMany.

After generating, pass the existing facade client to `grid.Orm[models.NativeEmployee]`.
For example, inside an application that already owns `client` and a trusted `policy`:

```go
source, err := grid.Orm[models.NativeEmployee](client)
if err != nil { return err }
employees, err := grid.New(grid.Config{
    ID: "native_employees", PageSize: 25, Policy: policy,
    Fields: []grid.FieldOptions{
        {ID: "id", Views: &grid.Views{}, Sortable: grid.Bool(false)},
        {ID: "name", DefaultSort: &grid.DefaultSort{Direction: grid.Asc, Priority: 1}},
    },
    Identity: &grid.Identity{
        Fields: []string{"public_id"},
        Resolve: func(ctx context.Context, p auth.Principal, row grid.Row) (string, error) {
            return row["public_id"].(string), nil
        },
    },
}, source)
```

Import `grid`, `auth`, context and your generated models. The policy must explicitly
grant Identify for public_id, resource Read and each allowed field operation. Deny
salary Read to omit its schema and values. Hiding id does not affect the private
ORM pagination tie-breaker. The existing [Employee action example](../grid/README.md#employee-grid-with-secure-row-keys-and-conditional-actions)
shows conditional Edit, globally disabled Delete, finalized Controller bindings
and an independently supplied CSV Renderer; those actions apply unchanged here.

## Fields and Tags

The `orm` tag uses semicolon-separated options. Keys and names are case-sensitive;
unknown keys, duplicates, conflicts and unsupported types cause generation errors.

| Option | Meaning |
| --- | --- |
| `schema:namespace` (embedded Model) | Qualify every model in the graph with an explicit SQL namespace |
| `column:database_name` | Explicit scalar column; identifier only |
| `required` | Ent NotEmpty for strings; other nonnullable fields remain required |
| `minlen:N`, `maxlen:N` | Ent string byte-length validators |
| `min:N`, `max:N` | Ent numeric inclusive bounds |
| `default:value` | Literal scalar default; `now` for time, `new` for UUID |
| `collation:identifier` | Native Ent column collation on a string field, for example `C` |
| `sensitive` | Native Ent sensitive metadata; preserves internal facade access, permanently excluded from public inventory |
| `exposure:protected` | Public interface candidate requiring explicit server authorization and a valid Auth principal |
| `exposure:private` | Permanently excluded from generated public interfaces, retains internal facade access |
| `unique` | Single-field Ent unique constraint |
| `index:name` | Named index; repeat name on fields for a compound index |
| `unique:name` | Named compound unique index; repeat name on its fields |
| `immutable` | Writable during Create; Update rejects changes |
| `readonly` | Readable; facade never writes; optional Ent field/server default |
| `writeonly` | Writable, excluded from facade reads, predicates and snapshots |
| `softdelete` | One nullable time field; controlled by Delete |
| `-` | Excluded from persistence |

Supported fields: string, bool, int/int8/int16/int32/int64,
uint/uint8/uint16/uint32/uint64, float32/float64, time.Time, uuid.UUID,
[]byte, orm.Date, orm.Time, orm.Decimal, orm.Set, orm.JSON and nullable pointers to supported scalars except []byte. Primary keys are
int or UUID only. Pointer defaults and pointer required tags are rejected.
Integers/unsigned values remain subject to Ent/SQL dialect range limits.
Nullable values are pointers; set a loaded pointer to nil to clear the field.
Write-only updates need explicit names because no readable snapshot is retained.
Readonly here is a persistence rule, not user authorization. Native Ent/SQL remains
an advanced bypass; serialization tags do not supply database write permissions.
The reviewed native value types use generated Ent GoType mappings. Arbitrary custom
Scanner/Valuer/GoType fields and computed SQL expressions remain deferred.
See [native types](#native-field-types) for typed build-time metadata and storage rules.
PostgreSQL storage types, named CHECKs, partial indexes and DB clock defaults use
[typed build-time metadata](#trusted-build-time-schema-metadata),
not unrestricted SQL tags. Assigned UUID IDs may map their column and be immutable;
[shared primary keys](#assigned-shared-primary-keys) have explicit rules.

Schema/collation names accept identifiers only; SQL expressions are not tag values.
Collation availability/behavior is dialect-specific; PostgreSQL `C` is integration
tested. `sensitive` and `writeonly` are different: sensitive native Ent values are
omitted from native Ent JSON/String output, while readable facade fields remain
ordinary authored Go fields. Use `json:"-"` and safe logging policies on those
fields; do not log whole models. Neither tag grants user authorization.

### Public interface classification

`orm.Exposure` is shared source metadata, independent of roles, labels and UI
libraries. `orm.Public` is its compatible zero value: ordinary fields remain
candidates for explicitly configured public policies. `orm.Protected` requires
`orm:"exposure:protected"`; `orm.Private` uses `orm:"exposure:private"`.
Both explicit classifications mark native Ent fields Sensitive to keep values
out of native Ent JSON/String output. They do not change storage, schema DDL,
internal facade CRUD or trusted SQL permissions.

Existing `sensitive`, `writeonly`, password and `json:"-"` fields stay excluded
from `ORMMetadata`, `ORMDecode` and `ORMRow`. No policy can restore them. Combining
protected exposure with any of those restrictions rejects generation; binary
fields cannot opt into protected exposure. Ordinary `json:"-"` still excludes a
field even when it has no ORM classification. Private fields/relations cannot
acquire public interface localization descriptors. Protected label descriptors
remain in private Locale inventory and are never public/external catalog entries.

For a deliberately permission-controlled business field, migrate its declaration
explicitly and regenerate (no database migration solely for classification):

```go
Salary orm.Decimal `orm:"exposure:protected;min:0;default:0.00" json:"salary"`
PasswordHash string `orm:"sensitive" json:"-"`
```

Removing `json:"-"` is an intentional serialization change. Authored model structs
remain ordinary Go structs; these classifications do not intercept `json.Marshal`
or application logging. Never serialize whole models. Grid projects approved
loaded scalars and repeats projection at output. Internal ORMRow is an inventory
projection, not an authorization decision. See [Grid field policy](../grid/README.md#resource-field-and-action-security)
for the server-enforced resource/field contract. Future forms/detail/write
integrations must reuse this classification and operation grants, bind explicit
input DTOs, and authorize before database operations. No mass assignment or
universal ORM authorization hook is introduced.

## CRUD

Generated pointer methods are `Create(ctx, client, fields ...string) error`,
`First(ctx, client, conditions ...orm.Condition) error`, `Update(ctx, client,
fields ...string) error`, `Delete(ctx, client) error`, and `Purge(ctx, client) error`.
Create populates ID and scalar defaults. First leaves the receiver unchanged on
failure. All/Count live on `client.QueryUser()` or `orm.Query[User](client)`.

Update automatically writes only changed loaded scalars, including intentional
zero values. For a detached model, explicitly name fields: `user.Update(ctx,
client, "Name")`. An explicit field list is exact and bypasses dirty comparison;
validation and immutable rules still apply. A no-change automatic Update performs
no SQL. Refresh on success discards unselected pending local edits.

Missing First returns orm.ErrNotFound; empty All returns an empty slice. Native
Ent errors retain validation/constraint classifications. Duplicate keys are
constraint errors, never an implicit upsert. Cancellation propagates through Ent.
Delete follows the model's opt-in soft-delete policy; Purge always requests a
physical delete. Both reject missing/changed primary keys and honor FK constraints.

CreateGraph(ctx, client, callback) adds an explicit transaction around parent
Create and callback-owned child/association mutations. It reloads the original
created key before commit, discards unsaved callback edits, and returns refreshed
readable scalars/snapshots with relations unloaded. Saved parent updates remain.
It preserves the parent's receiver on failure and does not infer persistence from relation fields. See the
[relation guide](#creategraph). Nil receivers/clients/native graphs
return orm.ErrConfiguration before CRUD or callback execution.

## Querying

Use Eq, Ne, Gt, Ge, Lt, Le, In, NotIn, IsNull, IsNotNull, Contains, Like,
And, Or, Not and Has. Field names are exact Go names, independent of column names.
Values require their exact declared base type: a float64 Total condition uses
`orm.Gt("Total", 10.0)`, while an int ID uses `orm.Gt("ID", 10)`.

`client.QueryUser().Where(orm.Or(orm.Eq("Name", "John"),
orm.Eq("Name", "Jane"))).OrderBy(orm.Desc("ID")).Page(2, 20).All(ctx)` is a
function-body expression. Asc/Desc validate fields. Page is one-based; negative
limits/offsets and overflow fail. No Limit means unbounded; apply application
bounds for public endpoints. First applies limit one; Count ignores pagination.
Exists reports false for empty results. In(empty) is false; NotIn(empty) is true,
using Ent predicates. Empty And/Or is rejected to avoid accidental broad filters.

Select("Name") always also loads ID. Unknown fields and wrong types fail before
SQL. Nullable conditions use IsNull rather than Eq(nil). Like supports SQL wildcard
patterns as bound values; Contains delegates to Ent. Has("Orders", condition)
uses generated Ent edge predicates and excludes soft-deleted related rows.
Raw expressions, aggregate reports and dialect-specific operators use native Ent.

## Relations

Relationships require explicit inverse names; ambiguous foreign keys are never
inferred from a field name. The overview shows a complete User/Order pair.

| Kind | Declaration | Inverse |
| --- | --- | --- |
| HasOne | `Address *Address` | BelongsTo |
| HasMany | `Orders []*Order` | BelongsTo |
| BelongsTo | `User *User` with `fk:UserID` | HasOne/HasMany |
| ManyToMany | `Roles []*Role` | ManyToMany |

All relation fields have `relation:kind;ref:Inverse`. BelongsTo additionally names
an explicit scalar FK, nullable or required, with the target's key type.
ManyToMany join tables can use `join:application_role_users` on the owning edge.
Ownership is deterministic: the lexically smaller `Model.Field` owns an M2M
edge. HasOne/HasMany own their edges. Self-referencing inverse pairs are supported.

Generated collection Add/Remove/Replace methods accept target IDs. Replace with
no IDs explicitly clears associations. Unique Set methods accept an existing ID;
zero clears an optional edge. Required FK constraints reject clearing. Ent owns
junction updates and FK operations. Replacing an occupied unique association may
require an explicit clear and set in one transaction; Ent constraints arbitrate.
No mutation deletes related entities or performs automatic orphan cleanup.

Create rejects nonempty relation fields; Update ignores them. Use CreateGraph or WithTx to create
nodes, set FK values or call association methods. An omitted slice is unchanged.
An eagerly loaded empty slice is distinguishable with Model.Loaded. Successful
writes invalidate eager snapshots. Deleting a parent neither soft-deletes nor
physically deletes child rows; restrictive FKs apply to physical deletion. The
Role/Permission/self-parent patterns are tested without implementing RBAC.

### Address and role declarations

This is a complete alternative declaration file. It demonstrates optional
one-to-one addresses, user roles, role permissions and role-parent relationships.
It defines no permission-evaluation behavior. The owner of Role.Users is Role;
the owner of the self-edge is Role.Children by lexical order.

```go
package models

import "github.com/gomnium/gomnium/orm"

type User struct {
    orm.Model
    ID int
    Name string
    Address *Address `orm:"relation:hasOne;ref:User"`
    Roles []*Role `orm:"relation:manyToMany;ref:Users"`
}

type Address struct {
    orm.Model
    ID int
    UserID *int
    City string
    User *User `orm:"relation:belongsTo;ref:Address;fk:UserID"`
}

type Role struct {
    orm.Model
    ID int
    Name string
    Users []*User `orm:"relation:manyToMany;ref:Roles;join:application_role_users"`
    Permissions []*Permission `orm:"relation:manyToMany;ref:Roles"`
    Parents []*Role `orm:"relation:manyToMany;ref:Children"`
    Children []*Role `orm:"relation:manyToMany;ref:Parents"`
}

type Permission struct {
    orm.Model
    ID int
    Name string
    Roles []*Role `orm:"relation:manyToMany;ref:Permissions"`
}
```

### CreateGraph

Every generated model has `CreateGraph(ctx, client, func(tx *Client, parent *Model)
error) error`. It creates the parent using ordinary Create defaults, then invokes
the callback with the populated primary key. In an application function:

```go
user := models.User{Name: "John", Email: "john@example.com"}
return user.CreateGraph(ctx, client, func(tx *models.Client, parent *models.User) error {
    order := models.Order{UserID: &parent.ID, Total: 12.5}
    if err := order.Create(ctx, tx); err != nil { return err }
    role := models.Role{Name: "Reader"}
    if err := role.Create(ctx, tx); err != nil { return err }
    return parent.AddRoles(ctx, tx, role.ID)
})
```

This snippet assumes the combined User/Order/Role graph, with Email on User.
Each individual declaration example above is an alternative graph, not an
instruction to declare User twice. The private integration graph compile-checks
all these relationships together.

Child creation, FK assignment and association writes remain explicit. The helper
never traverses pointers/slices, re-saves preexisting nodes or synchronizes a graph.
Callbacks must use the transaction client for every atomic write. After the
callback succeeds, the helper reloads the original created ID through that same
Ent transaction, then commits once and publishes the refreshed parent. The
callback's mutable parent is a working value: assignments are not saved merely
because the callback returns nil. Call Update (or another explicit transaction
write) to persist scalar edits. Unsaved scalar, ID and relation assignments are
discarded from the returned model; the captured created ID selects the parent
even if the callback overwrites its ID. Legitimate saved updates, including
zero-value updates and transaction SQL, are reflected by the reload.

The returned model has fresh readable scalars and change snapshots. Write-only
fields remain unreadable, and relations return unloaded; query With explicitly
for an eager graph. The refreshed model does not alias retained callback pointers.
The reload includes a legitimately soft-deleted parent, preserving its marker.
If the original row was physically deleted/re-keyed or the reload fails, the
helper returns an error and rolls back the graph before commit. There is no
post-commit read that could turn a committed graph into an apparent read failure.
The returned data is the transaction's final parent read, not a promise that later
concurrent writes cannot change it.

Callback errors/panics roll back; the
parent scalar receiver is not published. Supported mutable scalar fields are
detached before validation. Discard child values retained from a failed callback.
External side effects are not rolled back, and failed commits can have unknown
remote outcomes. No automatic retry, nested transaction or after-commit delivery
is promised. Use WithTx for custom isolation or explicit parent default selection.

Replacing an occupied optional one-to-one edge requires an explicit clear and
set inside WithTx; a direct Set may fail its unique constraint. Clear operations
remove associations, not child records. An unloaded/omitted/filtered relation
remains unchanged during Update; Remove/Set-zero explicitly detach, and Replace
explicitly replaces the association set. All entity deletion remains explicit.

### Metadata and deferred polymorphism

Generated relation descriptors include stable edge ID, target model ID, kind,
cardinality, nullability, owning side, required status and internal foreign-key name.
Grid publishes safe cardinality/target data and separately bound selectors; it
does not expand collections. No recursive/cyclic serialization is introduced.
Polymorphic relations remain deferred: a future design must choose normalized
join tables or discriminated targets with enforceable integrity, explicit target
resolution and deletion rules. An arbitrary type/id foreign key is not supported.

## Eager Loading

Use `With(orm.With("Orders", orm.With("User")))` for nested loading and
`orm.With("Orders").Where(orm.Gt("Total", 10.0))` for child-specific filtering.
Ent issues batched edge queries rather than a query per parent. There is no
implicit lazy loading and no loader-strategy registry.

The generated integration graph verifies query counts for multiple parents,
nested HasMany/BelongsTo and ManyToMany relationships. Include depth is bounded
at 16. Duplicate/unknown includes fail. Partial Select plus With is rejected
because hidden FK selection would make loaded-field semantics ambiguous.
Per-edge pagination and alternate loading strategies use the native Ent graph.
Root WithDeleted does not opt child edges into deleted rows; children keep the
ordinary live filter. Filtered eager collections are a view and never imply a
replacement or deletion when a model is saved.

## Validation

Required strings, length and numeric bounds become native Ent field validators;
unique/compound indexes remain database constraints. Validation errors are
inspectable with the generated ent.IsValidationError helper. Constraints are
inspectable with ent.IsConstraintError. Race-safe uniqueness belongs to the DB,
not a preflight existence query.

Implement `Validate(context.Context) error` on a model for custom field/model
rules. Create and Update invoke it before mutation. It observes the in-memory
model, including zero values of unloaded fields and before Ent default expansion.
Use Model.Loaded for partial-state rules, or native Ent mutation hooks to validate
the actual changed-field set. Do not log invalid secret values in errors.

Defaults apply during Ent Create. A zero field with a declared default omits the
setter; `user.Create(ctx, client, "Active")` explicitly writes false instead.
Nullable defaults are rejected. Raw SQL bypasses application validators and hooks;
put critical invariants in reviewed schema constraints. ORM validation is not RBAC.

## Soft Delete

Opt in with `DeletedAt *time.Time` tagged `orm:"softdelete"`. This is the only
supported soft-delete marker type; each model may have one marker. Normal Delete
sets its UTC timestamp through Ent UpdateOne. Repeated Delete returns NotFound.
Purge explicitly requests physical deletion and retains native Ent hooks and
foreign-key behavior.

Ordinary root queries, eager children and Has relation filters exclude deleted
rows. WithDeleted and DeletedOnly change root selection. Native Ent access bypasses
this facade policy; it is an advanced, trusted API rather than a security boundary.
Native privacy policies still apply to the underlying mutation/query.

Unique values remain reserved after soft deletion. Reuse requires an explicit,
dialect-specific reviewed migration/policy; no partial unique index is invented.
Associations remain intact. Children do not automatically disappear when their
parent is soft-deleted, and soft deletion is never silently cascaded. Restoration
is currently a native Ent clear-marker operation under application policy.

## Hooks

Register native hooks before sharing a client: `client.User.Use(hook)` for one
entity or `client.Use(hook)` for the graph. Hooks accept context and ent.Mutation,
including its Type/Op and changed-field metadata. Native Intercept supplies query
interception. There is no process-global hook registry.

A native hook wraps next.Mutate: logic before that call is before mutation;
successful return permits after-mutation logic. Errors propagate to the caller.
After-mutation is not a guaranteed after-commit notification. A later transaction
failure can roll the mutation back; external side effects need an application
outbox or native Ent transaction commit hook with documented failure handling.
Soft Delete is OpUpdateOne, not OpDeleteOne. Purge is a physical delete mutation.
Model Validate runs before Ent mutation hooks. Native Ent access retains Ent hooks
but bypasses model-level facade validation and default soft-delete filters.

## Transactions

The generated Client.Begin(ctx, *sql.TxOptions) returns a Tx embedding native
Ent Tx. Commit and Rollback are native Ent operations. Tx.Client() returns the
facade using that exact transaction. WithTx rolls back callback errors/panics,
joins rollback errors on callback failure and commits successful callbacks once.
Commit errors remain visible and may represent an unknown remote outcome.

Within a function holding ctx/client:

```go
return client.WithTx(ctx, nil, func(tx *models.Client) error {
    user := models.User{Name: "John", Email: "john@example.com"}
    if err := user.Create(ctx, tx); err != nil { return err }
    order := models.Order{UserID: &user.ID, Total: 12.5}
    return order.Create(ctx, tx)
})
```

`tx.ExecContext`/`tx.QueryContext` on that callback facade use Ent's sql/execquery
feature in the same transaction. `db.ExecContext` uses the pool and is not part
of it. Never combine separate transactions and claim atomicity. Independent Auth
and application Ent graphs sharing a pool do not merge transactions.
Context cancellation follows native Ent/database/sql behavior. Do not reuse a Tx
client after Commit/Rollback. Discard models mutated inside a rolled-back callback;
Go object values/snapshots are not rewound. No automatic retries or cross-service
transaction guarantees are provided. Keep external network work outside locks.

For a parent plus explicit related creates, generated CreateGraph supplies this
same boundary, reloads the original parent key after the callback inside that
transaction, and publishes the refreshed readable scalar state only after a
successful commit. Unsaved callback assignments are not persistence operations.
A failed refresh rolls back before commit; there is no post-commit reload. Saved
parent updates and graph writes remain in the same native Ent transaction.
See [graph creation](#creategraph). A nil transaction/client causes
facade operations to return ErrConfiguration; Commit/Rollback reject nil Tx.
Tx.Client returns nil for an unconfigured Tx. Completed transactions still return
native transaction errors on I/O; they never silently start a new transaction.

## Ent Integration

Ent owns persistence, SQL generation, edges, mutation validation, constraints,
hooks/interceptors and actual transactions. Gomnium owns declarations, generated
facade conversion, loaded snapshots and a validated query vocabulary. Runtime
reflection is limited to scalar snapshot equality and typed-nil executor checks;
it never constructs SQL mappings or an independent persistence engine.

The generated client embeds its native graph. Native entity clients remain
available as client.User/client.Order; client.Client exposes the graph itself.
Use native predicates, CreateBulk, aggregates, modifiers, locking and traversal
for advanced work. Ent types stay inside application persistence layers. Native
access is trusted: it can bypass facade policies such as default soft-delete filters.

### Auth schema compatibility

The complete [Auth ORM store](../auth/store/orm/README.md) uses the existing
candidate relocated to `auth/store/orm/models`. Its User, Identity and Credential
structs plus `internal/tooling/authorm` metadata generate its facade, schemas and
native graph. Ordinary CRUD/queries/relationships use the facade; security
capabilities receive the actual generated Tx for account locking, conditional
identity reactivation, hash compare-and-swap and receipt continuity SQL.

Auth has one production relational UserStore under `auth/store/orm`. The old
PostgreSQL UserStore and separately authored/native graph were retired after
trusted dev PostgreSQL security/concurrency verification. Atlas history, desired
snapshot and receipt DDL remain byte-identical under `auth/store/orm/migrate`,
with the same revision-table name. Examples and SCS integration select this store.

| Auth requirement | Compiler support and boundary |
| --- | --- |
| Generated or assigned UUID keys | `default:new` generates UUIDs; without that default Create requires a nonzero assigned UUID |
| Credential shared PK/FK | Assigned immutable `ID uuid.UUID` with `column:user_id`, belongsTo `fk:ID`, and hasOne inverse; validated Ent generation hook binds the FK to ID |
| Relationships | User has many identities and zero-or-one credential; normal identity FK is required; shared-key facade relationships are readable but have no reassignment methods |
| Exact FK symbols / RESTRICT | `Options.Metadata` ForeignKeys on owning hasOne/hasMany edges; identifier validation; no cascade substitution |
| PostgreSQL text / timestamptz | Typed FieldMetadata overrides, checked against the Go scalar type |
| DB clock defaults | Reviewed `ClockTimestamp` enum, paired with model `default:now`; application and DB defaults both retained |
| Named CHECK constraints | Trusted build-time ModelMetadata.Checks, emitted as native Ent annotations; expression text is reviewed code, never a struct tag or runtime configuration |
| Composite / partial indexes | Tag-defined composites retain field order; IndexMetadata supports explicit ordered fields and native trusted IndexWhere expressions |
| Exact C collations / sensitive hash | Existing collation/sensitive tags; authored facade hash field also uses json exclusion |
| Conditional upserts | `Options.Upsert` enables native Ent sql/upsert; adapter owns conflict predicates and revision policy; no automatic facade upsert |
| Revision counters / credential UUID | Ordinary int64/UUID fields; increments under the account lock, conditional identity upserts and native hash compare-and-swap |
| Account-first locking and raw SQL in one transaction | Existing generated Begin/WithTx wraps actual Ent transactions; native ForUpdate/ExecContext remain available |
| Receipt composite PK (identity_id, authenticated_at) | Remains a narrow native SQL boundary, not an ORM entity with a fabricated surrogate ID |
| Receipt expiry / atomic INSERT SELECT / revision continuity / bounded SKIP LOCKED cleanup | Retain the existing parameterized SQL and Atlas definition in the same locked Ent transaction |
| SCS storage | Established SCS PostgreSQL store remains library-owned and separate |

Ent's composite IDs apply to edge schemas whose IDs are edge fields. A receipt's
nanosecond timestamp is a domain scalar, not an edge. Treating receipts as an
artificial relationship would change key and relationship semantics. The compiler's
scalar-ID facade also depends on ID for snapshots and mutation/query methods.
Receipts therefore remain the approved SQL exception; no extra entity or fake key
is introduced. See [Ent edge schemas](https://entgo.io/docs/schema-edges/#edge-schema).

#### Verification evidence and ongoing checks

`TestORMOfflineDDL` compiles the generated graph through Ent/Atlas and compares
exact bytes against the reviewed snapshot and immutable initial migration, with
unchanged receipt DDL. `TestORMPostgresCompatibility` executes the compiled DDL
in disposable PostgreSQL, compares inspected schema with the existing history,
and checks constraints, shared keys, references, zero/partial updates and rollback.
RESTRICT assertions require PostgreSQL 23001 and the exact identity FK name, and
verify protected users/identities remain unchanged.

`TestORMUserStorePostgres` executes the shared security/credential/concurrency
suite across independent pools. `TestORMExistingAccountsAndReceiptContinuity`
seeds the deployed pre-ORM row layout directly in a disposable database, including
noninitial revisions and an existing receipt, before ORM access. It verifies
UUID/hash/revision/receipt continuity, profile rollback and session revocation.
No second UserStore or authored Ent schema remains as a test dependency.

Trusted dev verified the preceding full store suite before retirement. The final
fixture/tooling changes must be rerun in dev/CI; local tagged compilation is not
execution. `make orm-check` covers the general fixture, Auth and RBAC graphs;
`make ent-check` checks the Auth and RBAC ORM-generated artifacts and `make atlas-check`
verifies exact snapshots and unchanged history integrity. Generated code remains
compiled, tested and instrumented in raw profiles. Only standard generated-header
files are exempt from the handwritten per-package coverage gate.

### RBAC graph and transactions

[RBAC](../auth/rbac/README.md) uses its own authoritative model structs and the same
compiler, without duplicating the Auth User. Its independently versioned Atlas
history adds an FK to the existing Auth UUID. Native Ent transactions hold Auth
account locks and shared receipt validation alongside policy locks, generated
facade queries and mutations. Pool sharing alone never merges the two graphs.
`make orm-check`, `make ent-check` and `make atlas-check` include RBAC artifacts.
Real PostgreSQL/RBAC concurrency and revocation validation requires trusted dev/CI.

### Gofer comparison

Gofer Scope/metadata/cache machinery becomes generated metadata and explicit
queries. Automatic graph synchronization becomes explicit association operations
and opt-in CreateGraph callbacks. Conditions become Ent predicates. Custom loader
strategies, polymorphism and arbitrary SQL fields are not implemented by creating
a second persistence engine.

## Code Generation

Use `generate.Options{Source, SchemaTarget, EntTarget, EntPackage, Output}` with
`generate.Generate` to publish or `generate.Check` to verify. The
[overview](README.md) contains a complete build-time generator program.

### Package directories and explicit files

`Source: "models"` selects the authored Go files directly in that package
directory. Put User, Order, Address, Role and Permission in separate files; their
relations resolve into one Ent graph. Subpackages are separate graphs and are
never recursively merged. `Source: "models/user.go"` retains explicit-file mode;
every target model needed by that file must be declared in the selected file.
Output paths stay inside the source Go module and EntPackage must match EntTarget's
actual import path. Constructors still perform no generation or I/O.

Discovery sorts filenames, preserves each file's import scope, resolves the full
graph, and sorts models by name. Aliases for the known ORM, time and UUID imports
are supported. Generated files, `_test.go`, hidden files and underscore-prefixed
files are excluded. Build-constrained helper programs without models are ignored.
Build-constrained/platform-specific models, duplicate declarations, mixed packages,
model aliases/derived model types, generic models and unsupported types are rejected.
Application model declarations and their associated reviewed build-time metadata
remain the single schema source.

### Localization descriptors

Optional `ModelMetadata.Localization` binds stable model and field IDs, source
labels/help, language and explicit publication eligibility to those discovered
declarations. The compiler validates each referenced scalar and rejects sensitive
or write-only fields. It emits `LocalizationDescriptors()` into the same generated
facade; applications explicitly register its returned values in their shared
`locale.Metadata`. Unconfigured graphs acquire no Locale runtime import or
registration. Source packages remain independently selectable; there is no global
model directory, runtime scanner or second schema. See
[Locale metadata](../locale/README.md#localization-metadata) for the complete contract and rename policy.

Opt-in `ModelLocalization.DiscoverFields` derives private labels for the complete
safe scalar inventory from the same declarations. Its optional field overrides
select stable authored IDs, labels/help and explicit publication eligibility;
sensitive/write-only fields remain excluded. Existing explicit configuration is
unchanged when discovery is false. New fields never become frontend-public by
default. No generated persistence schema or model source is duplicated.

### Staging, validation and publication

Generate follows this sequence:

1. Validate declarations and output ownership. No handwritten file is overwritten.
2. Emit schemas into a private staging directory in the source package and load
   the graph through native Ent. Native generation writes only to staging.
3. Compile the complete resulting application model package and Ent graph through
   a Go build overlay, including additions and removal of obsolete generated Go
   files. Canonical schema imports name final paths, never temporary directories.
4. Prepare all new files and backups, then replace owned files with same-directory
   atomic file renames. Preserve handwritten non-Go files and prune obsolete owned
   Go artifacts. Reject authored Go files in generated directories and symlinks.

Model, Ent generation and build-validation failures leave the prior artifact set
unchanged. Ordinary publication failures restore already replaced files and
permissions. Rollback failures are returned together with the publication error;
recovery copies remain at the reported paths for owner recovery. Concurrent edits to an owned
output are rejected before replacement. Model sources must remain stable for the run. No database is used or migrated.

The multi-directory set is **not** a filesystem transaction: a process crash,
forced termination, filesystem failure during rollback or concurrent readers can
observe an intermediate state. Quiesce readers and run one generator per output
set. Successful Generate and Check validate the complete resulting Go artifact
set. Check uses the same staging/build path but never publishes. No generator can
make multiple independent filesystem paths crash-atomic with ordinary renames.

### Commands and ownership

Framework fixture commands from the repository root:

```sh
make orm-generate
make orm-check
make verify MODULE=orm
make coverage MODULE=orm
```

The fixture's go:generate selects its whole model directory. For internal graphs,
run from within the permitted internal import parent: native Ent compiles a
scratch loader in the working directory. Calls are serialized within this process;
independent processes must use independent working directories and output sets
because Ent uses that directory's `.entc` scratch space.

Keep generated ownership headers and commit schema, facade and native Ent output.
Do not hand-edit generated schemas. Keep Ent generator/runtime versions identical;
the repository pins v0.14.6. CI runs orm-check alongside Auth Ent/Atlas integrity
checks. Generated application production code remains application production
instrumentation; only the framework's private sample graph has fixture status.

### Trusted build-time schema metadata

`Options.Metadata` maps declared Go model names to `generate.ModelMetadata`.
Keep this metadata in the authored generation program with the model declarations;
never hand-edit generated Ent schemas or load this policy from runtime config.
Unknown models/fields/relationships, incompatible storage types, duplicate index
names/fields and malformed identifiers fail before publishing any artifact.
Metadata constraint/index symbols are limited to 63 ASCII bytes to prevent
PostgreSQL from silently truncating an exact reviewed name.

- `Fields` maps Go field names to FieldMetadata. PostgresType accepts only
  PostgresText for strings or PostgresTimestampTZ for time.Time. Default accepts
  only ClockTimestamp on nonnullable time fields also declaring `default:now`.
- `Checks` maps validated constraint symbols to trusted PostgreSQL expressions,
  emitted as native entsql.Checks. Application validation cannot replace DB checks.
- `Indexes` declares Name, ordered Go Fields, Unique and optional trusted Where,
  emitted through Ent indexes and entsql.IndexWhere. Tag-defined and metadata
  indexes cannot duplicate names. Ordinary tag composites remain supported.
- `ForeignKeys` maps owning hasOne/hasMany Go relationship names to exact symbols.
  Generated FKs retain RESTRICT. Many-to-many FK naming is outside this extension.

Checks and partial-index predicates are explicit native DDL expression boundaries:
review their text as executable migration code. The compiler validates references
and quotes generated Go strings; it does not parse or sanitize SQL expressions.
Never accept user input, external configuration or unrestricted SQL struct tags.
Type/default choices use closed typed selectors rather than arbitrary SQL strings.

`Options.Upsert: true` enables native Ent conditional conflict builders. It adds
no facade conflict policy or implicit merge. Use native Ent conflict predicates
inside the same transaction for audited security-specific operations.

The Auth store is a compile-checked consumer of the complete metadata API.
From the root, `make orm-generate` generates the private general fixture and
`auth/store/orm/models` plus RBAC's `auth/rbac/store/orm/models`;
`make orm-check` checks all three. The Auth generator runs
within `auth/store/orm`; `internal/tooling/rbacorm` runs within
`auth/rbac/store/orm`. Both use this compiler, with no separately authored Ent
schemas. The former private candidate was relocated, not copied
into another independently maintained schema. Production Auth model artifacts
remain in coverage reporting. Generation does not select a store, apply migrations
or rewrite Atlas history. See [the promotion gate](#ent-integration).

### Runtime inventory consumers

The compiler also emits `ORMMetadata`, `ORMDecode` and `ORMRow` for each model.
They describe safe scalars/edges, decode exact typed predicate values and project
loaded safe scalars for consumers such as [Grid](../grid/README.md#orm-integration).
Discovery uses the same authoritative declarations and associated Locale IDs;
there is no runtime source scan or second schema. Sensitive/write-only/json-excluded
fields and binary values do not become Grid fields. Inventory is not authorization.
Regenerate existing application facades before using the Grid ORM adapter.

### Native logical field metadata

`FieldMetadata.Type` accepts orm.TypeString, TypeText, TypePassword, TypeInteger,
TypeFloat, TypeDecimal, TypeBoolean, TypeDate, TypeTime, TypeDateTime, TypeEnum,
TypeSet, TypeUUID and TypeJSON, subject to compatible Go declarations. Dedicated
Date/Time/Decimal/Set/JSON Go types infer their logical type. Decimal requires
Precision/Scale; Enum/Set require Values. Optional ValueLabelKeys references existing
Locale keys; FieldLocalization.Values registers source labels through Locale.
MinSelections/MaxSelections bound Set counts. Inapplicable/conflicting constraints
fail generation. Password is private/write-only and rejects generic credential writes.

The same staged pipeline emits Ent GoType/SchemaType, native validators, literal
defaults, deterministic choice CHECKs, facade codecs and safe inventory. Changing
metadata changes generated artifacts and is caught by generate.Check. Existing
models retain storage unless explicitly reclassified; review Atlas diffs before
publication. [Native Employee](#native-employee-example) supplies the complete API example.

## Migrations

Atlas versioned migrations remain the schema deployment mechanism. ORM does not
own a universal migration ledger. Each application owns its generated desired Ent
schema, reviewed Atlas diff, migration directory and atlas.sum. Never edit an
applied history, drop Auth tables, reset a live DB or infer a baseline from an
unverified schema.

Follow the existing [Database migration reference](../database/README.md#atlas-versioned-migrations).
The current framework Auth/SCS ledgers, transition comparison checks and baseline
rules remain unchanged; `make atlas-check` validates their deterministic sources
and integrity. ORM has no production tables or applied migration history of its
own. The private User/Order/Role graph is a disposable validation fixture.

NewClient only wraps the borrowed pool. It never runs Schema.Create or applies
migrations. Automatic schema creation appears only in the disposable database
scenario suite. Generate/diff/apply explicitly in trusted deployment tooling.
PostgreSQL-specific checks, expression/partial indexes, type overrides and database
default expressions still require native Ent schema support beyond the compiler.
Identifier-only namespaces/collations and native sensitivity metadata are supported;
see the [Auth compatibility matrix](#auth-schema-compatibility).
Do not manually maintain a competing generated schema to work around a limitation.

### Adopting native types

New declarations generate date, time without time zone, numeric(p,s) and jsonb
columns plus Enum/Set CHECKs in the existing Ent/Atlas schema. No framework-owned
Auth/RBAC/Locale migration history changes for this addition. Applications generate
and review their own forward Atlas migration; no automatic migration runs.

Replacing text/float/timestamp columns requires explicit conversion/backfill and
validation against existing values. Float-to-decimal cannot recover lost precision.
Timestamp-to-date/time needs an authored timezone policy. Added Enum values widen a
CHECK; renamed/removed values require data migration before narrowing it. Set
vocabulary/count changes similarly require cleanup first. Reducing decimal precision
or scale must reject/convert incompatible data under an explicit policy. Never edit
applied history or silently accept Atlas destructive changes. See [types](#native-field-types).
