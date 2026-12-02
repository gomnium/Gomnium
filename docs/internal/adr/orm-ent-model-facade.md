# ORM v1: authoritative structs and generated Ent facade

Decision date: 2026-10-29. Owner source review remains required after delivery.

## Decision

Application Go structs embedding orm.Model are the source of truth for the
supported declaration subset. orm/generate reads Go syntax at build time, validates
metadata, emits Ent schemas and invokes pinned Ent v0.14.6 generation. It also
emits typed CRUD, query, conversion and association methods beside the original
models. There are no competing manually edited schema definitions. Runtime
reflection compares detached scalar snapshots and rejects typed-nil executors; it never maps models into an
independent SQL execution path.

Ent owns SQL builders/execution, edges/FKs, database constraints, scalar validation,
hooks/interceptors, bulk insertion and transactions. Database remains independent
and owns SQL pools, providers, health, statistics and lifecycle. Atlas remains the
versioned migration infrastructure. ORM imports no database provider and opens no
pool. The small orm/ent.Borrow helper protects application-owned pool lifetime.

## Exact public API boundary

For generated models.User and models.Client:

- models.NewClient(*sql.DB, dialect string, ...ent.Option) (*models.Client, error).
- user.Create(context.Context, *models.Client, ...string) error. Names force scalar
  zero values over declared defaults; they are not a create-only field mask.
- user.First(context.Context, *models.Client, ...orm.Condition) error.
- user.CreateGraph(ctx, client, func(*models.Client, *models.User) error) error: explicit parent/child transaction; parent receiver publishes only after commit.
- user.Update(context.Context, *models.Client, ...string) error. Names are an exact
  update mask; without names only changed loaded scalar fields are written.
- user.Delete(context.Context, *models.Client) error, and explicitly permanent Purge.
- client.QueryUser() *orm.Selection[models.User], or `orm.Query[models.User](client)`.
- Selection.Where, Select, With, OrderBy, Limit, Offset, Page, WithDeleted,
  DeletedOnly, All, First, Count and Exists. Query branches are immutable.
- Collection edges: AddOrders/RemoveOrders/ReplaceOrders(ctx, client, ...targetID).
  Unique edges: SetAddress(ctx, client, targetID); zero explicitly clears.
- client.Begin(ctx, *sql.TxOptions), Tx.Client(), Commit, Rollback, and
  client.WithTx(ctx, options, func(*models.Client) error) error.
- client.Client exposes the complete native graph. Native hooks, interceptors,
  builders, mutation metadata, locking and SQL execution remain available.
- orm.Model.Loaded(name) distinguishes unloaded fields/edges from loaded zero/nil.
- Optional model Validate(context.Context) error supplies application validation.
- generate.Generate(Options) and generate.Check(Options) own build artifacts.

The condition vocabulary is validated Go field names plus exact concrete values,
translated to native Ent predicates. Unknown fields/options are errors, not SQL.
String expressions/raw interpolation are deliberately absent. Generic Query checks
its graph at runtime; generated QueryUser supplies compile-time client typing.

## Relationship and state ownership

Both inverse edges and BelongsTo FK fields are explicit. This avoids Gofer's
ambiguous field-name inference and preserves real FK integrity. M2M ownership is
deterministic by lexical Model.Field order. Ent batches explicitly included edges;
nesting is bounded at 16. Partial scalar selection combined with includes is
rejected rather than claiming invisible FK fields were loaded.

Create refuses nonempty relationship fields. CreateGraph creates the parent and
runs caller-owned child creates/associations inside one Ent transaction. It never
traverses or synchronizes relationship fields; WithTx remains available for custom
isolation/default selection. Update never
interprets an omitted/filtered slice as destructive intent. Replace explicitly
changes associations and never deletes child entities. Required FKs cannot be
cleared. Delete does not invent graph cascade/orphan behavior. Physical deletion
is subject to restrictive database FKs; soft deletion is opt-in and non-cascading.

Snapshots detach supported pointers and byte slices. Loaded scalar comparisons
capture false, zero, empty strings and nil correctly. Unloaded writes require an
explicit field mask. A successful update refreshes scalars and invalidates eager
snapshots, discarding pending local edits outside an explicit mask. An unchanged
stale field is not overwritten; same-field competing changes remain last-writer
wins. Models are mutable request-owned values, not concurrent shared instances.
Rollback does not rewind Go objects: discard callback-produced values on failure.

## Legacy source review

Reviewed legacy/gofer/orm model.go, scope.go, field.go, relation.go, permission.go,
default.go, snapshot.go, validator.go, eager create/select/update/delete strategies,
model and strategy tests, and legacy documentation. The supplied upstream source
and Ent code-generation/template documentation were also inspected.

| Gofer concept | Gomnium decision |
| --- | --- |
| Embedded Model and model CRUD | Preserve through generated typed receiver methods |
| Init, database inspection, Scope and mandatory cache | Replace with build-time validated metadata and explicit clients |
| Conditions | Native Ent predicates with validated names/types |
| Field tags/permissions | Bounded compiler grammar; persistence rules, not authorization |
| Defaults/validation | Native Ent scalar defaults/validators, DB constraints and optional model validator |
| Snapshots | Detached original loaded values, avoiding interface inequality on slices |
| Automatic FK/relation save | Explicit FK/edges and transactional association operations |
| Eager/custom strategies | Native Ent eager batching/traversal; no second strategy engine |
| Soft deletion | Opt-in facade policy; explicit physical deletion; native hooks retained |
| Custom SQL fields | Native Ent escape hatch; no raw-expression tag |
| Polymorphism | Deferred; no fake FK across unrelated tables |
| Self-referencing edges | Native Ent inverse edges; role-parent graph verified |
| Cache integration | Application-owned caching/invalidation; no mandatory/global cache |

Legacy create skipped zero values, making default versus intentional zero
ambiguous. Legacy snapshots compared interface values directly, which cannot
reliably compare slices; graph-diff code also contained explicit TODOs and physical
child deletions that could bypass model soft-delete behavior. None is copied.
The explicit facade rules trade implicit graph saves for reviewable mutations.

## Auth reuse decision

Auth-specific users, identities, credentials and receipt/revocation semantics
remain in its persistence layer. It now consumes orm/ent.Borrow instead of owning
a duplicate borrowed-driver implementation. Its existing native Ent graph,
builders, account locks, exact stable identity triples, identity/credential
revisions, tombstones, authentication receipt SQL and SCS integration stay intact.

The struct compiler supports UUID keys, but cannot yet preserve Auth's PostgreSQL
check/type/default-expression annotations, partial indexes, explicit FK symbols
and the shared Credential ID/FK custom generation hook exactly. Qualified schema
names, identifier-only collations and native sensitivity are now compiler features. A migration now would
require weakening constraints or editing two schemas. Therefore the permitted
safe fallback is to retain the functioning adapter; ordinary Auth entity facade
migration is not claimed complete. Moving generated files would not solve this.
Future extension must prove byte/semantic migration equivalence and real container
security contracts before replacing the graph. No RBAC production tables exist.

## Migration and lifetime safety

No Auth/SCS migration or applied history changes. No production Schema.Create,
automatic baseline, reset, pool close or import-time I/O. Only the disposable
private test graph uses automatic schema creation. Existing Atlas generation,
atlas.sum and baseline comparison checks remain authoritative and verified.
Native raw SQL through the Ent transaction client shares that exact transaction;
SQL on the pool or independent graphs does not. After-mutation hooks are not
promised to be after-commit delivery.

## Scope limits

One package directory or explicit model file per graph; int/UUID IDs; supported native scalar types,
pointers and bytes. Arbitrary embedded/custom Scanner/Valuer/GoType fields,
composite keys, custom join columns, polymorphic associations, expression/partial
indexes and dialect-specific schema annotations beyond namespace/collation/sensitive
metadata remain unsupported. Compiler
errors identify unsupported declarations. Advanced native Ent access is available,
but no facade is generated from arbitrary authored Ent graphs in this release.
Other SQL dialects are accepted by the borrowing helper but unverified at DB level.

Generation/checking must run serially per working directory because native Ent
uses a shared .entc scratch directory. Generated schemas/clients/facades are
committed. Check compares all artifacts without rewriting authored sources.
Generated directories reject symlinks and authored Go files. Application production
generated code stays in application coverage; the framework's generated sample
is an executed private fixture, following established test-helper policy.

## Source review finalization amendment

Directory discovery is deterministic, file-local imports stay scoped, relations
resolve across files and models sort by name. Generated/test files are ignored;
ambiguous aliases/generics/build-dependent models are rejected. The framework
fixture now declares each model separately in one package.

Generate stages the entire Ent graph/schema/facade and compiles a Go overlay
before publishing. Pre-publication failures preserve all owned outputs. Ordinary
publication failures roll back; rollback failures retain recovery files and are
reported. Multiple paths are not crash-atomic; serialize generators and quiesce
readers. Check builds and validates the same complete resulting artifact set.

First and other generated methods consistently reject nil model/client/native
configuration. Nil transaction completion and typed-nil executors fail predictably;
unexpected internal panics remain visible. The Auth compatibility assessment in
orm/ent-integration.md is the current feature-by-feature migration boundary. No
Auth schema, adapter transaction or applied migration is rewritten by these fixes.
