# Gomnium Development Rules

## Current documentation decision

Maintain module and provider reference documentation beside the Go source.
The Zensical site in `docs/` contains the framework landing page and introductory
guides. Link to the canonical module READMEs for API details. Configure the site
in `zensical.toml`. Historical website rules below are superseded by this layout.

## 1. Project and authority

Gomnium is an open-source, lightweight, modular and extensible Go framework. It is the modern successor to Gofer, **not a direct port**.

Gomnium's original code is MIT-licensed, Copyright (c) 2026 Patrick Ascher.
The root `LICENSE` is authoritative; see §15 for dependency policy.

**Official Go module:** `github.com/gomnium/gomnium`.

- Use this import path consistently in new Gomnium code, examples, tests and documentation. The GitHub repository does not have to exist yet.
- Public APIs are still under development. Improve them deliberately; do not preserve accidental compatibility with unfinished code.
- The current user-approved design and this file take precedence over older planning documents. Report material conflicts instead of silently following outdated rules.
- Maintain a small, understandable, idiomatic Go API. Prefer correctness, security, clarity and extensibility to implementation speed.
- **Gomnium core modules must be frontend-framework independent.** Never introduce Vue, React, Angular, Svelte or other frontend framework runtime dependencies, adapters, helpers, fixtures, build requirements or lifecycle/state assumptions into core modules. Expose ordinary documented/versioned HTTP and JSON contracts. Clients choose their own UI, routing and state; backend authorization and validation remain authoritative. Optional presentation hints must be semantic, ignorable and independent of UI libraries. Generic dependency-free ECMAScript utilities may format/validate contracts without DOM or framework requirements; isolate their tests from Go verification.

## 2. Historical reference (external)

The original framework and documentation are maintained in the separate
[Gofer repository](https://github.com/patrickascher/gofer). The reviewed historical
revision is `99ed68644d97742315ca57194d5c90971df9c6ed`.

The repository owner authorized removal of the top-level `legacy/` checkout on
2026-11-12. Do not recreate or vendor that checkout or add it as a submodule.
When a migration task needs historical behavior, consult the corresponding
upstream source, documentation and tests as read-only reference. Preserve useful
behavior, identify defects and breaking changes, and explain the Gomnium design.
Do not blindly copy old libraries, code, vulnerabilities or unnecessary abstractions.

This decision applies only to the top-level historical checkout. Preserve
`auth/store/orm/internal/testing/legacy/`: its SQL files are active test fixtures.


## 3. Terminology and provider architecture

Provider extensibility is a defining Gomnium principle, but only where interchangeable implementations offer meaningful value.

- **Provider:** a concrete implementation of a module's public contract.
- **Provider interface:** the capabilities applications can use regardless of implementation; name it idiomatically for the module rather than forcing the literal name `Interface` everywhere.
- **Factory:** a constructor function that creates a provider from its own options.
- **Registry:** stores and resolves named provider factories, **not live instances**.
- **Register / MustRegister:** adds a factory; `Must` is the explicitly panicking initialization-time convenience variant.
- **Manager:** an optional user-facing component that delegates to a provider and adds genuine module policy where useful.
- **Options / New:** standard names for configuration and constructors.

Use this terminology consistently without inventing generic `Engine`, `Plugin`, `Adapter`, `Backend` or `Driver` labels for the same role. Established library terminology (for example an Ent SQL driver) is not prohibited.

A provider-based module should allow built-in and third-party implementations of the same interface. Provider packages may register a factory with `init()`, and users may activate them via blank import (`_ ".../provider"`). A normal import works too when access to provider-specific option types is needed. Avoid circular imports. Registration must not start connections, background workers or provider instances.

Prefer module-scoped registries of factories and explicit registry instances. Do not build a global application service locator or universal module interface. Public provider packages must remain importable by external projects; do not hide them in an inaccessible `internal/` tree.

### Provider-specific options

Every provider may define its own typed `Options`. The already-approved Registry supports a typed factory with an optional `map[string]any` decoder. Reuse that mechanism instead of implementing an independent registry or repeating untyped assertions in every module. Dynamic configuration is optional and should not require Registry to know TOML, JSON, Koanf or any provider's fields. Validate both typed and dynamically decoded options.

## 4. Registry — approved and stable

The existing `registry/` module is the approved foundation for provider discovery and construction. **Do not redesign or extend it during Cache development without first reporting a concrete blocker.**

Its existing public API includes:

- `registry.New[P]()` — creates an independent registry; the zero value also works.
- `registry.Register[P, O](r, name, factory, decode)` — registers a typed constructor and optional decoder.
- `registry.MustRegister[P, O](...)` — panics for invalid initialization-time registration.
- `r.Create(name, options)` — calls the selected factory each time; does not cache returned instances.
- `r.Has(name)` and `r.Names()` — inspect available factories.

Provider registration names are **case-insensitive** by design: normalize names to canonical ASCII lowercase consistently for registration, lookup, `Has`, duplicate detection and `Names`. Reject registrations that only differ by case, and return sorted canonical names. Do not normalize cache keys, namespaces or provider option values. Treat any remaining gap between code and this agreed contract as a focused Registry correction, not permission to redesign its architecture.

Preserve the existing API, error contracts and concurrency behavior unless a necessary, reviewed correction is approved. Existing `registry/internal/testing/` packages test genuine cross-package `init()` and blank-import behavior. The Registry does **not** own provider lifetime or application defaults.

## 5. Shared runtime instances and optional defaults

**Factory registration and shared runtime instances are different concerns.** A factory may be registered once while the application creates one or several independent instances. A Memory cache shared by an HTTP server and scheduler must be the **same instance**, not a fresh instance returned by each call to `Create`.

For modules with shareable long-lived runtime instances (such as Cache, Database, Logger, Scheduler when appropriate), adopt a consistent, **optional** default-instance convention:

- `SetDefault(instance)` — explicitly publishes an already constructed instance as the process-local default.
- `Default()` — retrieves that same instance, without constructing a new one. Access before configuration must fail predictably; never return an unexplained nil or silently initialize an unrelated instance.
- Keep ordinary `New(...)` construction and explicit dependency injection fully supported. Defaults are convenience, **not mandatory singletons**.
- A default is shared within a **single application process**, not across machines, processes or distributed services.
- Setting a default must not silently close a previous instance or transfer lifecycle ownership. The creating application owns `Close`/shutdown. Document what happens on repeated `SetDefault` calls, replacement and shutdown; prefer explicit, non-surprising behavior.
- Access and configuration must be concurrency-safe. Avoid data races and unsafe replacement of an instance in active use. Ensure tests can be isolated without exposing dangerous production mutation APIs solely for tests.
- Default registration must not occur implicitly in provider `init()` functions.
- Do **not** add `SetGlobal(true)`, cache instances in Registry or force all packages through one global manager.

Use consistent names across applicable modules, but **do not impose an artificial global default where the module has no sensible runtime instance**. In particular, typed Config values, reloadable snapshots and distinct application configurations need a separate design review before a default API is finalized. `SetDefault`/`Default` are a framework convention, not an instruction to implement every module now.

Current Cache default sharing API (the creator retains Close ownership):

```go
c, err := cache.New("memory", memory.Options{})
if err != nil { return err }
cache.SetDefault(c)
shared, err := cache.Default() // same instance; not a new cache
```

## 6. General engineering rules

- Favor the standard library where practical. Choose maintained, secure, appropriately licensed third-party libraries for real value; justify dependencies.
- Do not recreate mature libraries' routing, ORM, cron, decoding or storage engines.
- Use small capability-specific interfaces, explicit dependency injection, and composition. Do not add a Manager, Provider or wrapper when it adds no value.
- Consistent public APIs, errors, options, inspection and lifecycle matter more than identical internal implementations.
- Handle nil/invalid providers and typed-nil interface values thoughtfully. Define contracts explicitly; avoid unnecessary reflection or unsafe conversions.
- No automatic background work, filesystem access or network connections from package imports.
- Do not add `context.Context` automatically to constructors, registration, local parsing or pure validation. Use it for cancellable work, I/O, request operations and graceful shutdown. Common provider interfaces may need context even if the memory implementation does not.
- Keep inspectability read-only and bounded; never expose cached values, secrets or sensitive keys through statistics or inspection.
- Auth v1 and its ORM-backed UserStore are approved and implemented as specified in §8. Do not introduce unapproved Auth features, application controllers or Skeleton App functionality. RBAC v1 is separately authorized below; business grants remain explicit application policy.

## 7. Cache — approved design and validation status

Cache is the first real consumer of the Registry and is developed and reviewed module-by-module. Review the upstream Gofer `cache/` implementation, its docs and tests when changing migrated Cache behavior. Do not change Cache during unrelated tooling work. The 2026-10-27 cleanup explicitly authorized the focused namespace-only correction; further behavior changes require separate authorization.

Current approved Cache contract and decisions:

- Public Provider interface and a Manager/View only where they add real functionality; Memory and Valkey are the built-in provider implementations to evaluate against the same contract. Third-party providers register with Registry, including `init()` and blank imports.
- Provider-owned typed options, optional dynamic decoding/validation through Registry, and manager-specific policy kept separate from provider options.
- Distinct `New` instances are allowed. An optional concurrency-safe `SetDefault(instance)` / `Default()` makes one explicitly created runtime instance available to other modules without recreating it. The application retains lifecycle ownership.
- `Get`, `Set`, `Delete`, namespace-local `All`, namespace-local `DeleteAll`, `Namespaces`, expiration/TTL, useful `Item` metadata and meaningful statistics. Preserve useful existing capabilities not explicitly removed.
- **Namespaces are the primary grouping mechanism.** `All()` enumerates only the selected namespace. `Namespaces()` enumerates distinct, sorted namespaces that currently contain valid entries, including `""` when it contains entries. An empty namespace means the default namespace, **not** a wildcard.
- Provider storage operations are `All(namespace string) ([]Item, error)` and `DeleteAll(namespace string) (int, error)`. Manager views expose `All()` and `DeleteAll() (int, error)`. Deletion counts report acknowledged live deletions even on partial failure; remote command outcomes can remain unknown.
- **Do not reintroduce `Prefix()`, `DeletePrefix()` or `ListAll()`.** Cache keys and namespaces remain **case-sensitive** even though Registry provider names are case-insensitive.
- A Valkey provider may use a private configured key-prefix to isolate Gomnium-managed keys from other Valkey clients; **that key prefix is not the removed Cache Prefix API**. Never run `FLUSHDB`/`FLUSHALL` or delete unrelated keys; use safe bounded/incremental operations, and document eventual/non-atomic listing limitations.
- Memory can retain arbitrary Go values; describe reference ownership and thread safety. Network-backed Valkey requires explicit encoding/decoding and cannot promise arbitrary Go runtime type fidelity without a documented codec contract.
- Concurrency-safe TTL/expiration, consistent errors, provider cleanup, and read-only bounded inspection that does not leak cached values or secrets.
- Keep provider interfaces realistically implementable across Memory and Valkey; identify genuine interface weaknesses from working implementations instead of adding speculative wrappers.
- Provider contract tests must exercise both implementations where semantics should match, and Valkey needs **real container-backed integration tests**, not mocks alone.

Significant Cache API/ownership changes still require separate review. The historical Cache-to-Config handoff is complete; Config and subsequent modules received their own authorization. Do not treat Cache work as permission to change unrelated modules.

## 8. Approved module architecture and deferred decisions

### Config (approved and implemented)

Use Koanf v2. Support JSON and TOML; YAML only when justified. **No INI and no Viper configuration library.** `github.com/go-viper/mapstructure/v2` is a distinct decoder and may legitimately be used by Koanf. Provide defaults, files, environment overrides, explicit overrides, typed decode and full validation. Avoid context for purely local loading. Consider optional source providers only if they improve on existing Koanf capabilities. Reloads, if implemented, must publish complete validated snapshots. Consider shared defaults carefully because generic typed configurations need coherent type/lifecycle rules; do not force an unsafe universal singleton.

### Database (approved and implemented)

The final Database architecture uses Registry factories returning native `*sql.DB`
and pgx/v5/stdlib PostgreSQL pooling. Database core is ORM-independent. ORM is the public generated model layer powered by Ent. Auth relational persistence uses the sole `auth/store/orm` UserStore with
generated models; Ent models must not appear in Auth core interfaces. Preserve the existing native Database API and SCS
session engine. Reuse application-owned pools; Ent clients must explicitly borrow
or own their driver, and borrowed Close must not close shared SQL/SCS resources.
Use Ent transactions for ORM work and supported Ent transaction SQL integration
for narrow receipt/continuity operations. Preserve account locks, constraints,
credential revisions, tombstones, stale-actor/ABA and revocation guarantees.

Use Atlas versioned migrations with atlas.sum, pinned/reproducible Ent generation,
and explicit application. No active Goose history remains for Auth/SCS tables.
Existing important data requires verified schema comparison against a migration
reference before explicit Atlas baseline; no reset/drop/automatic Schema.Create.
Keep framework Ent graphs distinct from application graphs and explain that pool
sharing does not merge generated entities. Raw coverage retains generated production code. The handwritten coverage gate
exempts only files identified by Go's standard leading generated marker;
handwritten files in mixed packages remain included. Run scoped/full gates
and generation/integrity checks; real container validation requires trusted dev/CI,
never Docker permissions for agent. RBAC v1 is separately authorized below.

### ORM (authorized implementation)

`github.com/gomnium/gomnium/orm` is the public model layer. Ent owns SQL execution,
query generation, graph persistence, constraints, hooks and actual transactions.
Database owns Registry factories, native SQL pools, health and lifecycle; it never
depends on ORM. Atlas owns reviewed versioned migrations. No global database
singleton, hidden pool or separate handwritten/reflection SQL persistence engine.

Supported application structs embedding orm.Model are authoritative. Build-time
`orm/generate` emits Ent schemas, native clients and typed facade methods. Never
maintain competing handwritten schemas for those same models. Keep generated
ownership headers, commit artifacts and verify with generate.Check/make orm-check.
`Options.Source` selects a package directory (deterministic authored-file discovery
and cross-file relations) or an explicit Go file. Ignore generated/test sources;
reject model aliases/generics, mixed packages, duplicates and host-dependent models.
Stage schemas, native Ent output and facade, then compile through a Go build
overlay before publication. Ordinary publication failures restore owned artifacts;
report rollback failures with retained recovery copies. Multiple paths are not
crash-atomic: serialize generators and quiesce readers. Preserve handwritten files.
Use make orm-generate / make orm-check from the root; the fixture go:generate uses
its whole directory. Do not manually maintain competing Ent schema definitions.

Imports perform no I/O, generation or migration. Generated application production
code remains compiled, generation-checked, executed and present in raw coverage.
Only standard generated-header files are exempt from the handwritten coverage
threshold. This repository's private sample graph remains an executed fixture.

Use explicit borrowed-pool ownership through orm/ent.Borrow. Closing a facade/native
borrowed client must not close application SQL/SCS pools. Use native Ent Tx and
its sql/execquery feature for atomic ORM/raw-SQL operations. Sharing a pool does
not merge independent graphs or transactions. Snapshot dirty tracking covers only
loaded scalars, including zero/nil values; unloaded writes require explicit names.
Relation changes are explicit; omitted/filtered slices never delete child rows.
CreateGraph creates the parent and executes caller-owned graph writes inside one
native Ent transaction, publishing its parent receiver only after successful
commit. Reload the captured original created key inside that same transaction
after the callback, discard unsaved callback edits, and publish only refreshed
readable scalar state/snapshots. Refresh failure rolls back; do not read after
commit or copy the callback's mutable parent into the result. Returned relations
are unloaded. It never traverses relation fields or synchronizes omitted graph values.
Use WithTx for custom isolation/default selection; reject nil clients/executors
without swallowing operational errors or unexpected internal panics.
Soft deletion is opt-in facade policy and is bypassable by trusted native access.

Auth uses Gomnium ORM for all ordinary relational persistence. The duplicate
PostgreSQL UserStore, authored Ent schemas and separate generator were removed
after trusted dev security/concurrency verification. Preserve account-first locks,
constraints, stale-actor/ABA, credential revisions and revocation guarantees.
Identifier-only schema namespaces/collations and native Ent sensitivity metadata
are supported. Every model in a qualified graph must specify its namespace.
Sensitive metadata is distinct from write-only persistence; facade serialization
and logging remain application-owned. The Auth migration preparation additionally
supports assigned/shared immutable UUID keys, exact owning-edge FK symbols,
typed PostgreSQL text/timestamptz and clock defaults, reviewed build-time named
CHECK/partial-index metadata and optional native conditional upserts. Model
structs plus associated build-time metadata are authoritative; SQL expressions
are never unrestricted tags or runtime configuration. Shared-key facade edges
are read-only associations; create dependents with the assigned owner key.

Gomnium ORM is the standard persistence layer for supported relational framework
entities and application domain models: entity declarations, CRUD, queries and
relations use its generated facade; Ent remains the engine. New modules must not
independently reimplement ordinary ORM persistence or duplicate authored Ent
schemas. Database owns connections/lifecycle/raw SQL. Auth and RBAC follow
this convention only within verified capabilities. Narrow reviewed exceptions
are composite receipt persistence/continuity and bounded cleanup, migration
infrastructure, SCS session storage, and specialized database operations requiring
an explicit reviewed escape hatch. Security SQL and facade operations must share
one actual Ent-backed transaction with account-first locks. Dialect capabilities
remain isolated; unsupported dialects fail explicitly.

`auth/store/orm` is the sole production relational Auth UserStore. Its model
structs and associated build-time metadata generate the Ent graph and facade.
Auth-owned Atlas history and receipt DDL live under `auth/store/orm/migrate`;
preserve SQL bytes, versions, checksums and `gomnium_auth_users_atlas_revisions`.
SCS remains under `auth/session/postgres`. There is no `auth/store/postgres`
implementation or separate authored graph. `make orm-check` covers Auth and the
general fixture; `make ent-check` uses the same Auth compiler pipeline. Atlas
checks exact snapshots/history integrity. Trusted dev verified Auth integration
before retirement; repeat the final fixture/tooling layout in trusted dev/CI.
The restricted agent does not execute containers or claim post-cleanup live
verification. Read `orm/ent-integration.md` for evidence and current boundaries.
The separately authorized RBAC module owns its own generated Gomnium ORM graph
and Atlas history referencing existing Auth UUIDs; it never duplicates Auth User. Existing migration
ledgers/baseline transition rules remain unchanged; no live reset or Schema.Create.

Run make orm-check, make verify MODULE=orm, make coverage MODULE=orm, Database/Auth
scoped gates, race tests and full make verify. Each handwritten ORM production package must
exceed 90% meaningful statement coverage. Exclude ormtest and internal/testing
fixtures from instrumentation, never execution. PostgreSQL Testcontainers tests
require trusted dev/CI; restricted agents never run Docker or change permissions.
An explicitly disposable local PostgreSQL proof is separate evidence, not a
replacement for the trusted container gate. Publish only the ORM README and the
sixteen authorized ORM guides through the explicit Zensical allowlist/navigation.

### HTTP

Router v1 uses native Go 1.27 `net/http.ServeMux` through `router/stdlib`.
Do not add Chi, Julien Schmidt or another matching engine without separate approval. HTTP server setup/shutdown must be explicit. A server module must not automatically create global caches or database clients; consume injected dependencies or explicitly selected defaults.

### Scheduler and logging

Prefer gocron/v2 for scheduling and `log/slog` for structured logging. Do not wrap their entire APIs. Shared defaults are optional where they genuinely help. Respect cancellation, lifecycle, data privacy and read-only status.

### Logger (authorized implementation)

Logger uses module-scoped Registry factories returning native `*slog.Logger`;
the standard `slog.Handler` is the provider contract. The built-in public provider
is `logger/slog`, with typed options, native JSON/text handlers, optional LevelVar,
source output and configurable redaction. Imports register factories only.
Construct independent instances and inject them; no mandatory/global Logger or
change to the standard library default. Prefer native slog methods over wrappers.
Keep `logger/loggertest` public and reusable, test init/blank imports in separate
packages, and run `make verify MODULE=logger`, `make coverage MODULE=logger`, then
full `make verify`. Production packages must each exceed 90% meaningful coverage;
exclude loggertest and private testing fixtures from instrumentation, not execution.
Keep module/provider READMEs and the reviewed getting-started/custom-provider/pipeline
guides synchronized into Zensical. Document the Gofer migration explicitly,
including native attributes, atomic levels, independent factories, timers and
removal of automatic panic behavior. Never modify legacy source.

Logger v1.1 composes destinations with native `slog.NewMultiHandler` (available
in the supported Go toolchains), without a new registry or composition wrapper.
A provider constructs a configured instance; handlers process records; destinations
send them; pipelines combine policies and handlers. Apply the selected redaction
policy independently to every branch, including inherited fields and future
collectors. Key redaction does not inspect arbitrary objects or message text;
prefer controlled error codes over disabling error-value redaction. Custom handlers
must use standard `testing/slogtest` in addition to `logger/loggertest`, retain
policy through derivation and clone records before modification/retention.
LogValuer may resolve per destination; native fan-out gives no global ordering.
Reject nil and typed-nil handler results during construction. Returned destination
errors are joined by native MultiHandler but discarded by native Logger methods;
blocking handlers and panics are not isolated. No mandatory/global logger changes.
Managed file/email/database/remote destinations, workers and SDK dependencies
remain deferred. The precise optional future Shutdown ownership contract and
bounded delivery requirements live in `logger/pipelines.md`; no managed lifecycle
or metrics API is implemented. Supplied writers remain application-owned, and
children never own cleanup. Keep source review separate from future implementation.

### Router (authorized implementation)

Router uses module-scoped Registry factories with typed provider options;
`Provider.Compile` matches flattened route definitions and returns a native
`http.Handler`. The public layer owns groups/subgroups, naming, metadata,
standard `func(http.Handler) http.Handler` middleware, fail-closed guards and
atomic Finalize. No global router, server startup, Auth/JWT/RBAC/controller engine
or second Registry is added. Stdlib is the initial public provider; use modern
Go 1.27 ServeMux semantics, including GET/HEAD, native 307 redirects, wildcard
PathValue and 405/Allow. Convert expected registration panics only at compilation.

Groups inherit prefixes, copied metadata/name prefixes, middleware and security.
Versioned APIs use sibling /api/v1 and /api/v2 groups, not a versioning engine.
Secure groups cannot have Public descendants or route exceptions. Missing guards
fail finalization; rejection must stop route middleware/handlers. Middleware order
is global, parent-to-child groups, guard, route middleware, handler. Outer
infrastructure is trusted. Compiled routes/groups are immutable and concurrent;
failed compilation publishes no handler. No per-request table scans or locks.

Keep router/routertest public and reusable; exclude it and private testing fixtures
from production coverage instrumentation, not test execution. Cover rejecting
guards, Public downgrade attempts, inherited security, HEAD/OPTIONS, wildcard and
redirect behavior, metadata copies, sibling isolation, static-file confinement,
atomic/concurrent finalization and request races. Disk assets use application-owned
os.Root; embedded assets use embed.FS. Preserve writer capabilities in optional
slog request logging. Each production package must exceed 90% meaningful coverage.
Run `make verify MODULE=router`, `make coverage MODULE=router`,
`go test -race ./router/...`, `go vet ./router/...`, then full `make verify`.
Router needs no Docker or external server. Keep module/provider READMEs and ten
Router guides synchronized through the explicit Zensical allowlist/navigation;
validate sync, regression tests, strict build, site links/search and private preview.
Stop for owner source review after completion; future modules remain deferred.

SPA/frontend history is an explicitly authorized Router feature, not permission
to build a frontend application. Preserve SetNotFound. SetSPAFallback snapshots a
validated bounded index from trusted fs.FS, freezes with Finalize and uses only
the provider's unmatched-404 hook, never a catch-all route or response-wide 404
rewrite. GET/HEAD HTML navigation only; reserve /api and /assets (also under the
frontend prefix), add segment-aware exclusions for every other API/asset namespace,
and reject dotted/ambiguous paths and fetch/subresource requests. Native 405/Allow,
HEAD, redirects, matched-handler/static 404s and Secure enforcement must survive.
The SPA shell is public and never substitutes for backend Auth/RBAC. Global
middleware wraps fallback; group middleware still requires a matched route. Only
the configured index is read; URL paths never select FS resources. Document root
and prefixed browser history deployment, trusted os.Root/FS ownership, immutable
snapshots and conservative navigation limits. Extend reusable contracts and run
scoped verification/coverage then full make verify; publish the SPA guide through
the existing explicit Zensical allowlist/navigation. No frontend-tooling Go dependency.

Optional CORS lives in router/middleware/cors and uses standard HTTP middleware,
validated typed origins/method/header/credential/max-age options and no new CORS
dependency. Empty origins deny all; wildcard credentials and substring origin
matching are forbidden. Register directly through global/group Use, including
nested versions; route middleware is after Auth and is rejected for CORS.
Private middleware coordination uses the existing compiled provider to match
preflights by requested method, then runs inherited policy and stops before guards
and application handlers. No Registry/Provider API, new matcher, public OPTIONS
exception or duplicate OPTIONS route is introduced. Ordinary OPTIONS, native
404/405/Allow/redirects and actual Secure guards must survive. Unknown preflights
must not reach SPA/custom NotFound or obtain grants. Applicable policies intersect,
Vary is preserved, conflicting response headers are cleared, and request writer
capabilities remain intact. CORS is browser response access policy, not Auth/RBAC
or CSRF. Cover scopes, credentials, exact origins/ports, denial, unknown methods,
SPA, concurrency and real Router integration in reusable contracts. Include CORS
and private coordination in production coverage and publish its README through
the explicit Zensical allowlist/navigation. Use the existing Router quality gates.

### Auth v1 (authorized implementation)

Auth uses module-scoped Registry factories and separate CredentialProvider and
BrowserProvider capabilities. Imports only register factories; independent
instances have no mandatory global default. Providers verify mechanisms; Service
owns orchestration and private-field principals; UserStore owns internal accounts
and application persistence. Router never imports Auth. The optional Auth Router
adapter installs trusted typed request state before the existing Secure guard;
missing middleware/session, disabled users and unlinked identities fail closed.

Stable identity keys are exact provider/issuer/subject triples: local internal ID,
validated OIDC issuer+sub (tenant-specific issuer for Microsoft), trusted GitHub
instance+numeric ID, configured LDAP directory+entryUUID/objectGUID. Never merge
or link automatically by email. Provider profiles may synchronize on login but
must never overwrite application contact data, roles or disabled state.

Provisioning defaults to denied. Invitations/approval and unique identity ownership
must be enforced transactionally in UserStore. Linking derives its target from a
trusted recently authenticated principal, verifies the new mechanism, consumes
one-use browser-bound transactions and atomically rejects ownership conflicts.
Unlinking must atomically preserve a usable method or separately verified recovery.
Sensitive operations revalidate the Principal's authenticating identity and enabled
ownership, including after provider I/O. UserStore Link/Unlink receive the actor's
SessionRecord and must atomically serialize authorization/revocation checks with
the mutation, including unlink/relink history. Optional SessionValidator supplies
application-backed read-time revocation policy; wrappers must forward it when used.
Transactions are optional for credential-only services; all browser entry points
require them. Public authentication handlers use session.NoStore; Secure guard,
state-change and error responses retain no-store protection without imposing it
on unrelated safe Public assets. SCS late-commit resurrection is tested/documented;
no strict immediate revocation or automatic policy advancement is promised.
Local credentials cannot be transferred between internal user IDs.

#### Auth relational persistence — final ORM architecture

`auth/store/orm` is the **only production relational Auth UserStore**. It implements
`auth.UserStore`, `auth.CredentialStore`, `auth.VersionedCredentialStore` and
`auth.SessionValidator`, as well as trusted account/credential/status operations.
The previous `auth/store/postgres` UserStore, its handwritten Ent schemas and its
independently generated Ent client are retired. **Do not recreate them**, add an
Auth store per SQL dialect, or introduce an alternate handwritten ORM engine.
Auth core, providers and its public interfaces remain independent of Ent and
Database. App-specific admission, roles and business authorization are not Auth
persistence responsibilities.

Instantiate `ormstore.New(ormstore.Options{DB: db, Dialect: "postgres"})` using
an application-owned `*sql.DB`; `Logger` is optional and may emit only safe fixed
reason codes. `New` does not connect, migrate, start background work or install a
global default. The generated Auth model client borrows the SQL pool; closing a
facade must not close application-owned Database or SCS resources. PostgreSQL is
the **only verified Auth storage dialect in v1**. Missing/unsupported dialect
capabilities fail explicitly; adding a database driver alone is not support.

`auth/store/orm/models/models.go` is the authoritative source for User, Identity
and Credential, with reviewed build-time metadata under `internal/tooling/authorm`.
Regenerate the native Ent graph and typed facade through the **shared** Gomnium
ORM generator (`make orm-generate`, `make orm-check`, `make ent-check`). Ordinary
account CRUD, identity/credential relations and profile/status writes must use
Gomnium ORM. Native Ent/SQL escape hatches belong only in the narrow reviewed
`auth/store/orm/internal/security` dialect capability. Account-sensitive writes
share **one actual generated Ent transaction**, with account-first database row
locks across independent Store instances. Never split receipt/credential/identity
checks into separately committed operations or weaken constraints for portability.

Preserve exact provider/issuer/subject uniqueness, invitation/provisioning policy,
no email-based merging, identity tombstone revisions, local credential ownership,
last-login-method protection, authenticated actor continuity, stale-Principal/ABA
rejection, hash revision compare-and-swap, account session-version revocation and
fail-closed session validation. PostgreSQL receipts intentionally retain the deployed
composite `(identity_id, authenticated_at)` primary key via parameterized SQL
within the same Ent transaction; ordinary entity persistence still uses ORM.
Receipt cleanup is bounded, explicit and not scheduled automatically.

Auth's **unchanged Atlas SQL history**, checksums, revision table
`gomnium_auth_users_atlas_revisions`, receipt DDL and schema snapshot are owned by
`auth/store/orm/migrate`. Migrations are explicitly application-run; do not drop,
reset, rewrite old migration files or invoke automatic `Schema.Create`. Preserve
existing user UUIDs, passwords, account contact details, identity tombstones,
receipts and SCS data through upgrades. `auth/session/postgres` is a distinct SCS
session-storage implementation and remains supported; its presence does not mean
there is a second Auth UserStore.

The normal Auth unit/verification suite needs no Docker. Real PostgreSQL
migration, contract, transition, concurrency and session integration tests must
be executed by **trusted `dev` or CI**, not restricted Codex `agent`; a passing
compilation of integration tests is not equivalent. In addition to §16, run
`go test -race -tags=integration ./auth/... -count=1 -timeout=15m`,
`make coverage MODULE=auth INTEGRATION=1`, the ORM/Database integration gates,
`make orm-check`, `make ent-check`, `make atlas-check` and full `make verify` after
an Auth persistence change. Raw generated Ent code is still compiled/tested and
present in raw coverage, but only **handwritten** production code is subject to
the >90% per-package coverage threshold; use the §16 generated-header rules.

Use maintained Argon2id, go-oidc, oauth2, go-ldap and SCS libraries. Bound password
parameters/concurrency, network work, response sizes and transaction storage.
OAuth/OIDC requires exact trusted HTTPS callbacks, state, PKCE S256, nonce for
OIDC, signature/issuer/audience/expiry/issuance/tenant validation and replay
rejection. No arbitrary discovery, insecure validation switches or JWT issuance.
LDAP requires certificate/hostname-validated LDAPS or StartTLS and escaped,
bounded searches; no plaintext fallback. LDAP is not Kerberos/desktop SSO.

Application sessions are separate from provider tokens, using an application-owned
SCS store, secure HttpOnly cookies, rotation, expiry, logout and exact unsafe-method
Origin checks. Shared replicas require shared durable transaction/session stores.
Document concurrent session-store revocation limits explicitly. Native optional
slog emits safe reason codes, never credentials/tokens/raw claims. The separately
injected RBAC module evaluates application-selected grants; external groups never
confer roles automatically.

Keep `auth/authtest` public and capability-specific. Exclude `authtest` and
`internal/testing` from coverage instrumentation, not execution. Test real local
OIDC signatures, GitHub API simulations, LDAP operation fakes plus real local TLS,
account conflicts/replay and actual Router/SCS end-to-end flows. The Auth ORM
store adds PostgreSQL-backed migration, schema compatibility, concurrency,
credential/receipt continuity, revocation and SCS integration tests. Enforce the
>90% **handwritten production-package** coverage gate (see §16); generated Ent
files remain compiled, generation-checked and included in raw profiles. Run
`make verify MODULE=auth`, `make coverage MODULE=auth`, `go test -race ./auth/...`,
`go vet ./auth/...` and full `make verify`, plus trusted dev/CI integration checks
listed above. Normal tests require no Docker/live provider credentials. Live
provider interoperability is a deployment validation limitation, not a silently
skipped test. Publish only reviewed Auth/ORM/SCS docs through the existing
explicit Zensical allowlist/navigation; keep tests and fixtures private. Stop
for owner source review. RBAC has its own explicit authorization and review below.

### RBAC v1 (implemented; owner review and trusted PostgreSQL gates required)

The 2026-10-29 explicit RBAC request supersedes the older deferred/proposal scope
for this module only. `auth/rbac` provides `New(Store)`, `Authorizer.Check`,
`CheckAll` and `CheckAny` for Auth-created private-field Principals, never raw user
IDs or provider claims as authentication evidence. Default deny, exact additive
grants and empty-set denial apply. Keys are case-sensitive lowercase ASCII:
roles `[a-z][a-z0-9._-]{0,63}`, permissions exactly two such components separated
by `:`. No normalization, wildcard, implicit admin role or superuser bypass.

`auth/rbac/store/orm` owns authoritative Role, Permission, UserRole,
RolePermission and singleton PolicyLock declarations in `models/models.go`.
`internal/tooling/rbacorm` uses the existing Gomnium ORM compiler to generate the
facade, schemas and native Ent graph; never independently author those schemas
or create another persistence engine. UserRole references the existing Auth UUID
through RBAC-owned cross-graph FK DDL. Users and roles are many-to-many with unique
pairs. Each role has **zero or one parent**, not many-to-many inheritance; multiple
levels and children are supported. Direct, ancestor and multiple-role grants
combine by union. Reparenting affects descendants on subsequent checks. Deleting
a role atomically removes its assignments/grants and detaches children without
adopting its parent. Application-owned pools are borrowed and never closed here.

Dotted field permission namespaces such as `employees.salary:read`, `:create`
and `:update` already fit this exact-key model and the same RolePermission table.
The future backend contract composes resource AND field-operation permission;
resource grants never implicitly cover all/new fields, and write never implies
read. New/unclassified fields deny by default; sensitive fields require explicit
field grants, while metadata-ineligible/private Auth fields, secrets and hashes
must never appear in generated UI metadata, regardless of grants. Future stable
resource/field identity, type, validation and UI/query eligibility metadata is
independent of roles, labels and Go/SQL names; no role names in ORM tags, Ent
schemas or UI definitions. Filtering, sorting, counts/pagination, export, relation
loading/editing, validation and serialization are disclosure surfaces requiring
backend checks. Frontend visibility is only presentation. Record ownership and
tenant constraints remain additional checks. `CheckAll` can compose exact keys
today; automatic field policy/metadata enforcement, grids/forms, UI schema
endpoints, field-policy frontend, ABAC and multi-tenancy are not implemented or
authorized by this requirement. No effective role/field cache without a reviewed
cross-instance invalidation/revocation design. See `auth/rbac/field-authorization.md`.

V1 uses a minimal exact-key evaluator, **not Casbin**. Casbin would add policy
representation/synchronization without removing the transactional identity and
administration requirements. No decision cache, policy session snapshot, external
adapter or competing policy state is implemented.

Every ordinary administration/inspection API requires a trusted actor with the
explicit constructor `ManagementPermission`. It is persisted permanently on
bootstrap and must match across instances. Account locks and shared Auth receipt
continuity validation run in the same actual Ent transaction as policy reads and
writes. `auth/internal/continuity` shares the existing Auth PostgreSQL receipt
query; it owns no pool/transaction. The isolated RBAC PostgreSQL security boundary
locks Auth accounts in UUID order with FOR SHARE before locking the policy row.
Auth account-first FOR UPDATE mutations conflict with these locks. Policy reads
hold a shared row lock; administration holds an exclusive row lock and rechecks
current management grants before writing. This serializes concurrent hierarchy
edits/cycle checks and administrative revocation across processes. Ordinary CRUD,
queries and relationships use generated Gomnium ORM facades. PostgreSQL is the
only implemented dialect; unsupported dialects fail explicitly. Rollback and
uncertain-commit failures fail closed without automatic retries or raw SQL errors.

`Bootstrap` is an explicit one-use **operator** capability selecting an existing
enabled Auth UUID and a role; never call it at import, unattended startup, login,
callback or from an HTTP handler. It grants only the configured management
permission, with no application-permission bypass. Its permanent marker survives
all role deletion. Managers can delegate complete policy administration and can
also remove the last usable management grant. Recovery requires a separately
reviewed operator migration; no implicit first-user admin or reset API exists.
No audit ledger, management frontend/API or approval workflow is supplied.

`auth/middleware/rbac` injects an Authorizer through `New`; use `Require`,
`RequireAll` and `RequireAny` in RouteOptions.Middleware on Secure routes, including
nested groups. Authentication middleware runs before the Secure guard; RBAC
requires both its trusted Principal and successful guard identity for the same
account. Group/global RBAC placement runs too early and denies. Public routes
cannot become privileged. Preserve generic 401/403/500 responses, no-store and
no-referrer; Router core is unchanged. RBAC does not replace SCS Origin/CSRF,
resource ownership or tenant isolation.

Checks read current primary-database policy and Auth receipt revisions on every
call. Post-commit revocations affect subsequent checks across instances, without
logout or stale session permissions. Already-authorized handlers can continue;
a separate business write is not atomically coupled to a previous Check. Existing
Auth/SCS revocation limitations remain. Trusted raw ORM/SQL access bypasses the
Store's administration/cycle protocol; do not expose it to untrusted callers.
Policy limits are 4096 roles, 4096 permission definitions, 256 direct roles/user
and 64 keys/check; overflow fails closed. Role deletion batches associations.

RBAC owns `auth/rbac/store/orm/migrate/migrations/00001_rbac.sql`, `atlas.sum`,
`schema.sql`, `integrity.sql` and `gomnium_rbac_atlas_revisions`. Apply Auth history
first, then RBAC explicitly. Preserve existing Auth/SCS SQL bytes, versions,
checksums, ledgers and baseline rules. No automatic Schema.Create/reset/drop.
`make orm-check`, `make ent-check` and `make atlas-check` include RBAC. Publish
only its three canonical READMEs and seven reviewed guides through the existing
explicit Zensical allowlist/navigation; private models/fixtures remain excluded.

Available restricted-agent verification passed: generation/integrity checks,
`make verify MODULE=auth`, `make coverage MODULE=auth`, Auth race tests, tooling
regressions and full `make verify`. New handwritten unit coverage: core 100%,
Router middleware 100%, ORM store 98.89%, migrations 100%, shared continuity 100%;
every Auth handwritten production package exceeds 90%. Generated files remain
compiled, generation-checked and in raw coverage; model declarations have no
runtime statements and are not directory-exempted. These are **unit/offline**
results, not certification of PostgreSQL behavior or combined coverage.

Trusted dev/CI must run `go test -race -tags=integration ./auth/... -count=1
-timeout=15m` and `make coverage MODULE=auth INTEGRATION=1`, plus existing
Database/ORM integration requirements. The tagged RBAC suite covers migrations,
constraints, rollback, concurrent bootstrap/assignments/grants/hierarchy edits,
cross-instance and browser-session revocation, store/pool reconstruction and
stale/disabled/deleted actors. Restricted agent only compiles tagged tests and
never runs containers, sudo or changes Docker permissions. Stop for owner code
review and these release gates; CLI, Skeleton and controllers remain deferred.

### Locale v1 (implemented; owner review and trusted PostgreSQL gates required)

The 2026-10-30 Locale request authorizes `locale` as the shared localization
system. Application-owned `Metadata` accepts the same explicit Descriptor contract
for generated ORM labels, future Controller/page/actions and application/system
messages. Registration is atomic, deterministic and duplicate-rejecting, with no
descriptor registration or I/O from imports. Controller v1 consumes the same
descriptor contract, as specified below; there is no second runtime scanner. Existing ORM package discovery plus associated
`ModelMetadata.Localization` generates `LocalizationDescriptors()` in the owned
facade. Stable authored model/field IDs survive Go/file renames. Public/external
eligibility is explicit at model AND field level; sensitive/write-only fields
cannot acquire localization descriptors. Labels never authorize record access.

`locale/store/orm` owns Language, Message, Translation, TranslationRevision and
CatalogState declarations, generated through the shared compiler. All ordinary
persistence uses generated Gomnium ORM facades and actual Ent transactions. Native
Ent shared/exclusive catalog-row locks serialize bounded aggregate reads/writes
across processes. PostgreSQL is the only implemented storage dialect; pools remain
application-owned. Locale owns its independent Atlas history, exact snapshot,
initial catalog row and `gomnium_locale_atlas_revisions`; Auth/SCS/RBAC histories
and baseline rules remain unchanged. No automatic migration, reset or Schema.Create.

Synchronization is explicit, complete-manifest and idempotent: absent keys become
obsolete; changed sources invalidate fingerprints without deleting translations.
Working drafts and approved content are separate and history is append-only.
Read, language management, sync, edit, review, publish and machine actions require
seven distinct application-selected RBAC keys; no roles/grants/default admin are
created. Optimistic catalog versions protect edit/review/publish. The ordinary
RBAC check precedes the separate Locale business transaction; already-authorized
operations may finish after a concurrent revocation. Machine actions recheck after
provider I/O. Do not claim cross-graph atomic authorization that is not implemented.

The filesystem/client contract uses `locale/filesystem` and the small neutral
`locale/client/locale.mjs` helper, without changing the ORM store or Atlas
history. The 2026-10-31 framework-independence request supersedes earlier optional
frontend adapter approval; that implementation, dependencies and tooling are removed. `Service.PublicationSnapshot` checks the existing Publish grant and
loads one committed snapshot. The application passes it to a Publisher borrowing
its own trusted `os.Root`. All enabled languages export the native public catalog
as deterministic `tag.<sha256>.json` files; the decimal-string revision manifest
commits atomically last. Same-directory staging, fsync, no-replace hard links,
no-follow regular-file opens and a persistent advisory lock protect publication.
Separate publishers/processes serialize; older revisions reject, equal revisions
must be identical, and previous hash files/unrelated content are never deleted.
Root ownership/lifetime and storage/hosting policy remain application-owned.
Linux/macOS/BSD locking is implemented; unsupported platforms fail explicitly.
Final manifest fsync failure returns ErrUncertain with the potentially visible
new Manifest; do not roll back over a committed newer publication. No automatic
cleanup or startup/lookup filesystem writes. `make locale-publish` uses the trusted
operator-session command; it never bootstraps, synchronizes or migrates.

Opt-in `ModelLocalization.DiscoverFields` inventories supported safe scalars from
the existing ORM declaration, deriving private labels/IDs. Field overrides supply
stable authored IDs, labels/help, explicit Public/External flags or Exclude.
Unclassified fields remain private; sensitive/write-only/excluded fields never
acquire automatic descriptors. Existing explicit mode is unchanged. Derived IDs
follow Go field names; authored overrides preserve identity through Go renames.
Removed fields become obsolete only through complete explicit synchronization.

The canonical catalog contract carries `format: "gomnium.locale.v1"`, independently
of its numeric uint64 publication `version`. Preserve exact flat stable IDs,
canonical BCP 47 tags, explicit CLDR forms, bounded literal `{{.Name}}` interpolation
and `message_languages` fallback provenance. Serialize deterministic JSON; never
emit UI framework message syntax or executable callbacks. Existing manifest format
and decimal-string revision remain unchanged. Adding the marker changes catalog
hashes: advance the committed Locale revision before republishing an existing
directory; equal-revision different content must continue to reject with ErrConflict.

The neutral `createTranslator(catalog)` returns `t(key, data, count)` with copied
forms and per-message effective-language Intl.PluralRules. Missing keys return IDs;
malformed catalogs, missing selected forms/variables and unsupported precision fail
explicitly. Output is plain text; applications own contextual escaping. The explicit
HTTP `loadPublication` bounds responses, rejects redirects, confines filenames,
checks size/hash/revisions and returns a complete catalog/translator before any
application installation. Applications serialize refresh or reject late results;
failures retain the previously installed translator. Browser ICU/CLDR/numeric
limits are documented; never silently round unsupported values or change languages.
`make locale-client-test` uses real Go publication/CLDR fixtures and Node >=24's
standard test runner without npm or external libraries. Core Go verification and
filesystem generation never require JavaScript tooling. There is no general SDK,
npm publishing pipeline, automatic initialization, UI component library or app.

The database-independent engine uses MIT go-i18n/v2 v2.7.0 with CLDR plural forms,
bounded simple scalar placeholders and immutable published snapshots. Explicit
Refresh atomically swaps complete versions and retains the last valid snapshot on
failure. Replicas see publication, language disabling and invalidation only after
their own refresh; applications own propagation policy. Export includes only
explicitly public active source/current published messages, with each effective
message language for correct fallback plural evaluation. No drafts, contexts,
private model schema, history or machine metadata belong in public catalog DTOs.

The injected machine workflow sends only explicitly External source definitions,
one bounded batch of at most 50 messages/64 KiB per action, with a 30-second provider
deadline and one billed call per Service at a time. Adapters must enforce wire,
cancellation and account-level monetary limits; there is no universal price model.
Results validate placeholders/plurals, become drafts, and never overwrite existing
translations. Partial errors, retries, source races and cancellation preserve
existing content. Optional named factories reuse Registry. No external adapter,
network translation call, background worker or automatic public-request translation
is implemented. The manifest/session-based `make locale-sync` developer command
does not bootstrap privileges or implement Gomnia CLI.

Locale READMEs and five guides are explicitly published through Zensical; generated
models and private tooling remain excluded. Scoped/full verification, generation,
Atlas integrity, races, coverage and documentation checks are required after changes.
Every handwritten Locale production package exceeds 90% unit coverage; generated
code stays instrumented and exercised under the existing header classification.
Tagged real PostgreSQL migration/persistence/RBAC/concurrency tests are committed
and compile, but MUST run in trusted dev/CI with combined coverage before acceptance.
Restricted agents never execute Docker or change permissions. See the private
`internal/tooling/docs/developer/reviews/locale-v1-2026-10-30.md` for actual evidence.
Controller HTTP v1 is separately authorized below; generated CRUD, Grid/forms/UI
applications, record-content translation, frontend editor, Skeleton and external adapters remain deferred. Stop for owner source review.

### Controller v1 (implemented; owner source review required)

The 2026-10-30 Controller request and renderer correction authorize the optional
`controller` module. Actions are compile-time checked
`func(*controller.Context) error` functions registered directly through existing Router handlers:
`r.GET("/employees", controller.Action(employees.List))`. Plain injected
Controllers are shared concurrently; only Context is per-request. No reflective
construction/invocation, runtime method-name discovery, embedded Base, receiver
copy, implicit endpoint exposure, second matcher or route registry is used.
Typed-nil dependency validation alone uses reflection. The final source-review
hardening preserves Action's signature as an initialization-time alias of
MustAction: invalid construction panics immediately with the original error,
never a silent nil or runtime HTTP 500 handler. Handler is the checked constructor
and preserves option error causes. Built-in errors wrap ErrConfiguration with
field diagnostics. Construct conveniences before serving requests. Selected
metadata identity cannot be overridden by conflicting options; renderer override
precedence is unchanged. A nil receiver captured by a nonnil bound method cannot
be detected. Action panics still propagate to existing application recovery.

New(Options) configures an immutable Adapter; With derives Controller defaults
and action options override them. Renderer.Render receives native writer/request,
status and arbitrary data. JSONRenderer and TextRenderer are built in; external
renderers are injected without a registry/global. Context.Render uses configured
selection, RenderWith selects explicitly, and JSON/Text select their built-ins
through the same path. ErrorHandler independently receives a safe Problem;
OnError observes private causes under application logging policy. No owned
workers, dependencies, defaults or lifecycle services are created.

DecodeJSON bounds complete reads (default 1 MiB), validates media type/UTF-8 and
one non-null JSON value, optionally rejects unknown fields, rejects trailing
values and supports explicit Validator integration. Use caller-owned input DTOs;
never map untrusted JSON automatically to ORM models. Discard partial input on
failure. JSON buffers encoding before commitment; custom renderers may stream.
The existing httpsnoop dependency preserves writer capabilities while tracking
headers/writes/flush/hijack, HEAD and forbidden bodies. Helpers reject duplicate
responses. Errors after commitment are observed without rewriting or automatic
connection abortion. Default nil-without-output behavior remains native empty
200. Opt-in Options.StrictResponse diagnoses successful actions/custom renderers
without tracked commitment as ErrMissingResponse through OnError and the existing
safe ErrorHandler. Explicit final headers, NoContent, HEAD, redirects, bodyless
responses, streaming/flushes and successful hijacks count as commitment. Strict
mode never replaces an action error, a committed response or cancellation, and
never changes separately registered native handlers. Native/unwrapped output
ownership and deadlines remain application policy; outer middleware must not
commit then call an action.

NewDescriptor snapshots authored bounded Metadata/ActionMetadata and emits
LocalizationDescriptors for the existing explicit locale.Metadata registration
and complete privileged Sync workflow. Keys are `controllers.<id>.title`,
subtitle/description/menu/help and `controllers.<id>.actions.<action>` plus
optional `.help`. IDs never derive from Go names. Controller and action flags
must both permit public/external action-label eligibility. Locale administers
content and its unchanged filesystem publisher/neutral client consume these keys.
No descriptor registration writes a database. Requests optionally pin an injected
Locale snapshot; bounded Accept-Language negotiation selects enabled languages,
and custom selectors must return an exact canonical enabled tag. Translation
errors are returned explicitly. Unconfigured execution requires no Locale DB.

Executable metadata uses optional NewBindings(r, descriptors...) (also available
on Adapter), Bind(controllerID, actionID, fn, options...), BoundAction.Handle and
Bindings.Finalize. Bind fixes a typed handler to authored IDs; Handle installs
that handler through native Router/Group.Handle and records its resolved appended
route snapshot. All Router configuration must be serialized during recording;
Router exposes no public handler/group-owner inspection. Duplicate Controller IDs,
action bindings and conflicting route declarations reject setup. Finalize requires
every declared executable route to exist AND have been installed by its own bound
action. Matching names installed through unrelated handlers are insufficient.
A mismatch after native registration blocks the collection permanently; rebuild
setup because Router has no removal API. Missing registrations/native compilation
failures permit correction and retry. Success freezes bindings with ErrFinalized;
only the finalized native handler should be served. Setup middleware panics
propagate without recovery and do not leave binding state frozen.

This validates explicit installation, never semantic meaning of Go methods or
arbitrary external handler identity. Mislabeled Bind("delete", List) declarations
cannot be inferred. No reflection, function pointer or Go name derives IDs.
WithMetadata labels requests only; Descriptor.Routes remains name-only trusted
inspection, not an alternative to binding validation. Metadata-only Locale
descriptors remain supported independently. No metadata HTTP endpoint or implicit
permission grant exists. Resource, Navigation and Admin describe intent only.
Router core is unchanged and retains
all matching, security, middleware/CORS, 405/HEAD, static and SPA policies. Auth
Principal access remains authentication.From; Secure guards and route-level RBAC
must authorize before actions execute. Existing no-store/no-referrer survive.
No persistence, session mechanism, permission engine, ORM/schema/migration change,
automatic CRUD, Grid, frontend generator, Skeleton or Gomnia CLI is implemented.

Available verification passes Controller/Router/Auth/Locale scoped gates,
Controller coverage after final hardening (479/492 statements, 97.36%), explicit
race/vet with uncached Controller race execution, focused real
component composition tests and full make verify. Documentation publishes only
the README and nine authorized guides via explicit allowlist/navigation; 32
regressions, strict build, 109-page site validation and stopped loopback preview
pass. Controller tests need no Docker; the composition tests use real Router,
Auth/SCS/RBAC/Locale services with offline test stores and actual filesystem
publication. They do not certify PostgreSQL policy/concurrency. Existing trusted
dev/CI database gates remain unchanged. See the private [Controller handoff](internal/tooling/docs/developer/reviews/controller-v1-2026-10-30.md)
for the original milestone. The [final hardening handoff](internal/tooling/docs/developer/reviews/controller-hardening-2026-10-30.md)
records the three reviewed corrections, exact changed files, verification and
remaining limits. Stop for owner source review.

### Grid v1 (implemented; owner review and trusted PostgreSQL gates required)

The explicit 2026-10-31 Grid request supersedes older deferred Grid statements
for this backend module only. `grid.New(Config, Source)` freezes validated table
configuration, source capabilities, field/view metadata, layouts, default sorting
and explicitly bound actions. No global Grid/default cache, service locator,
Controller mode dispatcher, CRUD endpoint or alternate ORM is introduced.
`grid.Orm[T](client, optional OrmOptions[T])` borrows the existing generated facade
client; the application retains client/pool lifetime. Sources are trusted concurrent
read-only Describe/Fetch dependencies; Counter is optional. Both count and fetch
must apply identical source-owned tenant/ownership scopes and filter semantics.

The shared ORM compiler now emits safe read-only `ORMMetadata`, exact typed
`ORMDecode` and loaded-scalar `ORMRow` methods from the authoritative declarations.
Sensitive/write-only/json-excluded fields and binary values do not become Grid
fields. Locale identities/fallbacks reuse the existing associated metadata.
Inventory is never a grant. No runtime source-directory scan or handwritten SQL
query engine is used. Existing Auth/RBAC/Locale graphs were regenerated through
the same compiler; migration SQL, checksums and ownership remain unchanged.
Controller's narrow `BoundAction.Binding(name)` inspection succeeds only after
Bindings.Finalize for a route installed by that exact binding. Grid verifies this
before advertising any executable action, including configured disabled actions.

Frontend JSON is version "1": separate Schema and Page, deterministic authorized
schema hashes, ordered columns, typed values, pagination/applied query state and
Record.values separated from Record.actions. Config supports title/subtitle/help,
Locale keys, visibility/layout, filtering/search/pagination, row selection and
explicit standard/custom/export actions. View flags describe table/detail/create/
update/export presentation; only table and bounded export queries execute here.
All ordinary supported ORM scalars advertise appropriate source-supported filters
and sorting. Field overrides only narrow capabilities; unknown/duplicate fields,
unsupported operators, invalid defaults/directions and duplicate sort priorities
fail setup. Hidden table fields lose default query eligibility; explicit source-
supported opt-ins still require independent current read/filter/sort grants.

Queries use a bounded typed AND/OR AST (64 nodes, depth 4, 100 values), 512-byte
text searches, at most eight sorts, checked one-based offset pagination and a
technical unique tie-breaker. Configured page maximum is at most 1000; no -1 or
unlimited export escape exists. Count-unavailable mode omits totals. Grid projects
again at output, bounds individual value JSON to 64 KiB and page values to 8 MiB.
Sources must also bound oversized values before allocation. ORM filtering,
sorting, counting and pagination run in Ent/SQL; client identifiers/expressions
never become SQL. Explicit Source mappings are server-authored field IDs only.

Grid requires an explicit Policy. NewRBACPolicy composes the existing Authorizer's
exact resource and field-operation keys without roles, persistence or global
permission caching. Missing classifications deny; read is additionally required
for filter/sort/export. PublicPolicy is an explicit field-allowlisted read-only
choice, never an action/export grant. Sensitive fields stay ineligible regardless
of policy. Source-level restrictions and independent executing Controller security
remain mandatory. Denied actions precede all developer predicates. Globally disabled
actions do not execute callbacks. Request, row and one-call-per-page batch predicates
receive trusted principals and declared dependency projections only. Internal-only
dependencies require explicit policy and never enter public metadata/values.
Errors/wrong batch lengths fail closed; cancellation aborts. Predicate reason keys
must belong to the configured safe vocabulary, with an authored fallback. UI
availability never authorizes the underlying Controller action.

Relations describe belongsTo/hasOne/hasMany/manyToMany without recursive expansion.
V1 table expansion bound is zero: show safe scalar foreign keys or custom source
scalars; relation columns/nested collections are not implicitly loaded. Selectors
use explicit nonnullable unique value/text-label fields, a finalized route binding
and a separately authorized/scoped target Grid. ORM relationship filters require
explicit target-authorizing scopes and opt-in field filtering, and compile to
native Ent edge predicates. There are no guessed labels, arbitrary traversal,
unbounded dropdowns or N+1 action lookups. Native ORM Date/Time/Decimal/Enum/Set/JSON semantics are generated as specified below;
custom Sources remain supported. Legacy string narrowing does not change storage.

Exports are independently registered Controller actions with application Renderers;
Grid only supplies fresh read/export projection and bounded ExportPage queries.
Template is versioned serializable state revalidated against current schema,
permissions and ordinary queries on every application; no saved-filter database,
PresetStore, audit history, grouping aggregates, cursor engine or frontend app is added.
Publish only the Grid README and seventeen authorized guides through the explicit
Zensical allowlist/navigation. The private Employee/Department/Skill/Profile graph
is generated/executed and checked by make orm-generate/orm-check; it is not a
production persistence module. Tagged PostgreSQL tests use a disposable container,
existing Auth/RBAC Atlas histories and real policy revocation, plus fixture-only
Schema.Create. Restricted agents compile/vet but never run Docker. Run scoped
Grid/Controller/Locale/Auth/Database/ORM gates, handwritten coverage, race tests,
generation/Atlas integrity and full make verify; trusted dev/CI must run the tagged
suite and combined integration coverage before acceptance. Stop for owner review.

### Grid v1 final hardening (2026-10-31; owner/trusted PostgreSQL review required)

The Grid source-review follow-up adds bounded `rbac.Check{Match, Keys}` and
`Authorizer.CheckMany`, plus optional BulkStore. The ORM store implements the batch
with one existing account-first, receipt-validated, shared-policy-lock Ent
transaction and one effective hierarchy/grant load. Check delegates to that same
path. Existing stores retain safe individual-call fallback. MaxChecks=4096,
MaxCheckKeys=16384 total references and the existing 64-key per-check limit apply.
Empty/missing grants deny; failed/malformed batches return no usable decisions.
No roles, negative ACL semantics, global cache or persistence schema is added.

Grid retains Policy.Allow and adds optional BulkPolicy.AllowMany. RBACPolicy uses
CheckMany; Grid keeps its immutable boolean decisions only inside one operation,
bound to the exact trusted Auth SessionRecord. Every independent public operation
starts fresh even when given the same caller context. Related target Grids each
get a snapshot; template/selector internal helpers share their operation scope.
Existing custom policies keep individual calls. Already-authorized in-flight
operations may finish during revocation; subsequent operations revalidate.
The 48-field/25-row test measures 284 schema / 287 query individual store calls
versus one bulk call each. These are unit measurements, not live PostgreSQL timing.
Tagged real-store instrumentation and concurrent revocation/continuity tests must
run in trusted dev/CI; the restricted agent only compiles/vets them.

Controller BoundAction.Identity returns finalized authored ControllerID/ActionID.
Grid validates that identity plus the binding-owned route, including for disabled
actions. Config.ControllerID defaults to Grid ID; per-action ControllerID is an
explicit override. Action.AliasFor deliberately names a different bound authored
action, never inferred from route/Go names. Duplicate Controller/action/route
mappings reject. Ordinary non-Grid Controller actions remain independent.

Config.Identity explicitly enables dedicated Record.key, independent of Values,
column visibility and Actions. Dependency fields require read OR explicit identify
permission; neither discovery nor technical sorting permits key disclosure.
A configured resolver can return a stored immutable public UUID without normal
read access to either identifier field. Nil Identity emits no keys. Enabled row/
selection actions and row-selection UI require identity configuration, and current
key denial suppresses those actions/UI before predicates. Callbacks still use
separately declared read/internal dependencies. Canonical keys are transparent
typed integer/string/UUID/composite representations, not secret credentials or
obfuscation. Sources/resolvers guarantee global uniqueness and stability; bounded
page/lookahead duplicate/missing-key checks fail closed. No global identity cache.
An executing Controller must independently authorize every referenced record.

Description.StableOrder declares a source-owned unique tuple (single unique Primary
is a compatible shorthand); it never requires public Sortable/read/sort authority.
Criteria.Sort is only validated user/default ordering; Criteria.StableOrder is
technical and never appears in schema or applied sorting. The ORM adapter appends
its own generated key ordering independently of client input. Hidden PKs,
Sortable(false), absent Sort grants and string/composite custom source keys are
supported. Sources without a deterministic contract reject setup. User directions,
mappings and defaults remain constrained by actual source capabilities.

The native-types milestone below supersedes the earlier hardening matrix's deferred
scalar decisions. Private wide/public-UUID proofs remain generated fixtures;
production migration SQL/history and pool ownership remain unchanged. Preserve
scoped/full gates, meaningful per-package coverage and trusted integration limits.
Stop for owner source review; no next module is authorized.

### Native ORM logical types and Grid completion (2026-10-31)

The explicit native-types request authorizes associated FieldMetadata.Type,
Precision/Scale, Values, ValueLabelKeys and MinSelections/MaxSelections. Keep model
structs authoritative and resolve metadata at build time only. Stable logical
names are string/text/password/integer/float/decimal/boolean/date/time/datetime/
enum/set/uuid/json. Existing time.Time fields keep their storage; explicitly
selecting TypeDateTime maps timestamptz and needs migration review for existing data.

Public immutable orm.Date/Time/Decimal/Set/JSON values implement SQL Scanner/Valuer
and JSON codecs through Ent String.GoType/SchemaType. Graphs adopting these logical
metadata declarations currently require PostgreSQL; generated facade construction
rejects other dialects while legacy graphs retain their existing support. Date is civil YYYY-MM-DD;
Time is civil HH:mm:ss with up to six fractional digits, without timezone/date
conversion, leap seconds or 24:00. Decimal is an exact string, parsed using the
existing pgx Numeric codec, with explicit numeric(p,s), exact optional bounds and
no rounding or float conversion. Native ints retain exact numeric JSON spelling;
clients outside JavaScript's safe range need lossless parsing. Arbitrary custom
GoType fields remain unsupported, rather than adding a reflection ORM.

Enums are string columns with finite vocabularies, generated validators and named
CHECKs. Sets are distinct sorted string-array JSON with JSONB storage, bounded
vocabularies/counts, generated validation and shape/vocabulary/count CHECKs; not
relations or comma-separated values. Constructors/decoders reject duplicates;
trusted raw SQL can bypass canonical-order/duplicate validation. Empty Set is [];
nil *Set is SQL NULL. JSON zero is JSON null; nil *JSON is SQL NULL, both public
null but SQL-null filtering remains distinct. Membership uses bounded parameterized
Ent sqljson predicates. JSON and Set are not sortable. All scalars retain pointer
nullability and existing immutable/read-only/default policy. No historical Atlas
migration is rewritten or automatically applied. Review forward conversions and
backfills when changing existing storage, precision or vocabularies.

Password classification is sensitive/write-only and omitted entirely from safe
inventory and Grid, regardless of overrides/policy. Generated facade/native Ent
writes reject supplied credential values rather than persisting plaintext or
inventing hashing. An omitted optional credential is allowed. Use the existing
Auth credential service/store for actual credentials; existing Auth models are
not silently reclassified. No generic password writer/form/mass assignment is
introduced. Whole authored-model serialization/logging and trusted SQL remain
application-owned; never marshal or log credential-bearing structs indiscriminately.

Generated ORMMetadata/ORMDecode/ORMRow carry safe type/JSON/validation/default/
choice/Locale metadata automatically into Grid. Existing values arrays stay
compatible; additive choices objects contain value/labelKey, and jsonType describes
wire representation. Choice phrases register through existing Locale metadata,
not a new persistence path. Relationship metadata retains real Ent cardinality,
target, ownership, optional/required state and internal FK; localized edge labels
share model localization. No recursive table expansion or implicit CRUD. Polymorphic
relations remain deferred pending target integrity, resolution and deletion design.

Grid Options uses a dedicated bounded value/label source query, checking parent
resource/edge/options and target resource/read/active-filter permissions. It never
builds table schema or executes row/request actions or public identity resolvers.
Source scopes, count/fetch filters, stable ordering, limits and cancellation remain
mandatory. Bulk authorization plans contain only selector checks. RBAC's existing
transactional effective-grant loader is retained: narrower graph loading has not
been proven equivalent/beneficial against trusted PostgreSQL and must not bypass
integrity, inheritance, principal freshness or continuity locks. No cross-request
permission cache exists.

Saved templates retain exact authorized schema hashes and current query checks;
TemplateError provides safe invalid_template/column_unavailable/filter_incompatible/
sort_incompatible/schema_changed codes. No silent remapping or condition removal.
Renames/deletions/type/operator/choice drift and revoked grants fail closed, with
no persistence added. Publish native field reference and compiled Employee example
through the explicit Zensical allowlist/navigation; keep JSON framework-independent.
Owner source review and trusted dev/CI PostgreSQL execution remain required.
Final native-type/Grid validation passed: scoped ORM/Grid/Auth/Controller/Locale
verification, ORM/Ent/Atlas checks, race suites and full make verify. Handwritten
unit coverage is ORM 99.53%, ORM Ent 100%, generator 93.86%, Grid 93.91%. Tagged
integration compilation/vet does not certify database execution; none ran as agent.
The detailed evidence is in internal/tooling/docs/developer/reviews/orm-native-grid-2026-10-31.md.

### Skeleton integration hardening (2026-11-01)

The explicit integration task supersedes earlier blanket Grid inventory/action
statements for these additions. ORM exposure:protected retains typed source
metadata; default/zero exposure remains public eligibility, never a grant.
Exposure:private and existing sensitive/write-only/password/json-excluded fields
remain permanently ineligible for generated public interfaces. Protected exposure
cannot override those exclusions. Private labels are not localization inventory;
protected labels never publish in public/external catalogs. Native Ent sensitivity
and authored-struct serialization are distinct: never marshal/log whole models.
Grid requires a valid Auth Principal and an explicit ProtectedPolicy capability,
then independent current operation grants through the existing evaluator. RBACPolicy
supports this without role names, new persistence or policy caches. Create/update
do not imply read. AuthorizeField is an explicit Controller DTO authorization
helper, not automatic CRUD or record/transaction/CSRF authorization. OptionsAction
uses the existing trusted authentication.From principal, including safe anonymous
behavior, and enforces classifications throughout selector bulk authorization.
Permanently disabled actions may omit bindings only without any execution config;
all executable/conditional/bound declarations retain finalized identity checks.
Exact-root static files use Router AddPublicFile and Server HTTP.Static without
redirect/catch-all; SPA mount exclusions must preserve unrelated history routes.
Migration LatestVersion/CheckReady inspect immutable Atlas history without applying
it; preserve explicit migration execution and existing SQL/checksums/ledgers.
No Gomnia CLI, full Form/Detail generator, automatic writes or new Auth mechanism
is authorized by these changes. Trusted dev/CI still owns real PostgreSQL testing.

### Mailer v1 (implemented; owner review and trusted PostgreSQL gates required)

Mailer composes outgoing email through `mailer.New(Options)` and
`mail.Send(ctx, Message)`. It has no global instance or mandatory Database,
Config, Locale, Scheduler or workers. Addresses are individual strings with
optional international display names; ASCII envelope mailboxes only. Preserve
To/Cc header list order and duplicates, deduplicate exact envelope mailboxes
without case folding, and never serialize Bcc headers. Validate header controls,
addresses, filenames and media types; enforce bounded bodies, attachment count,
per-attachment and encoded-message sizes. Sender defaults are instance-owned.

The small public Transport.Send(ctx, Delivery) contract consumes a prepared MIME
snapshot and private envelope, with application-owned lifecycle and cooperative
cancellation. SMTP uses reviewed MIT go-mail v0.8.1 MIME/protocol support, explicit
required STARTTLS (default), implicit TLS or explicitly unauthenticated plaintext.
Never infer TLS from port, downgrade required TLS, disable certificate/hostname
verification, or send credentials without TLS. Each send owns/closes one socket;
there is no SMTP pool or Close method. AUTH PLAIN is the default; explicit
`AuthMechanism: smtp.AuthLogin` selects the existing go-mail LOGIN implementation.
Both require verified TLS and the selected advertised mechanism, including on
localhost. Never automatically fall back/probe with credentials. Unsupported
authentication, rejection and challenge errors remain safe; cancellation covers
the exchange. No OAuth/provider-specific auth or new dependency is added.
Nil means transport/SMTP acceptance, never mailbox delivery. Safe Failure categories/codes omit raw replies/secrets.

Immutable named templates use text/template for subject/text and html/template
for HTML; missing variables/errors prevent sending. Load only explicit bounded
FS files, including embed.FS/os.Root.FS, never identifier-derived paths or scans.
Use application-selected locale names without another translation store. Do not
mark untrusted HTML safe. AttachmentFile reads one application-authorized regular
file through a trusted FS and closes it; bytes are bounded/snapshotted, and paths
are never reopened implicitly. Inputs remain caller-owned during preparation.

SendTemplate establishes one Mailer timeout before template selection and carries
it through subject/text/HTML rendering, preparation and submission. Never reset
this budget or extend a shorter caller deadline. Rendering is synchronous and
checks cancellation between stages, at writes and on completion; it never abandons
unbounded goroutines. Arbitrary application template methods/functions cannot be
forcibly interrupted: they must be bounded or observe an application-supplied
context. RenderTemplate/Render use their caller context as separate operations.
Direct Send retains its deadline behavior and must not submit after cancellation.

MessageIDDomain is an optional validated dotted ASCII DNS name (punycode allowed,
253 bytes total / 63 per LDH label; no IP literals, trailing dots, ports, controls
or arbitrary headers). Canonicalize ASCII case. Empty retains gomnium.local for
compatibility; never infer an internal hostname or a domain from untrusted From.
One fresh UUID ID belongs to all recipients; durable retries keep the original
ID and MIME snapshot, including jobs created before configuration changes.

Optional `mailer/queue` accepts a self-contained rendered MIME/envelope snapshot
(2 MiB encoded default, configurable through MaxPayloadBytes up to 32 MiB)
and hashed idempotency key. Queue and ORM Store options independently enforce
this bound; configure sufficient consistent store limits on every worker and
retain the independent direct Mailer/per-attachment limits. Oversize enqueue
returns mailer.ErrLimit before insertion; over-limit/malformed stored jobs cannot
reach transport. Bound serialized length before JSON decoding, then validate
decoded MIME and envelope metadata. The TEXT CHECK is 45 MiB serialized JSON,
widened only through forward migration 00002_payload_limit.sql; never rewrite
applied 00001_mailer.sql. MIME/base64/JSON expansion and concurrency require
multiple bounded buffers; input attachment data is read without extra per-input
copies and storage serialization avoids a full Marshal-to-string copy.

Multiple ordinary/Unicode-named PDF/CSV and inline-CID attachments survive file
deletion, restart and retry byte-for-byte. Preserve ordinary attachment order
within its MIME group; inline related parts are grouped separately. Never persist
only filesystem paths or regenerate content/IDs on retry. Its production
`mailer/queue/orm` store uses its own authoritative Gomnium ORM model graph,
generated Ent client/facade and explicit Atlas history/ledger
`gomnium_mailer_atlas_revisions`. Ordinary persistence uses the facade; native
Ent owns transactions/row locks. SELECT clock_timestamp() is the sole narrow SQL
boundary for host-clock-independent leases. No transaction spans SMTP I/O.
Explicit ProcessOnce claims with SKIP LOCKED, increments bounded attempts and
commits a unique lease token. Worker contexts expire before the lease; stale or
expired completions cannot publish. Recovery requires later explicit worker calls.
No hidden goroutines, daemon, broker, dashboard or Scheduler dependency.

Statuses are pending/processing/retry_scheduled/accepted/failed/cancelled. Status
contains safe timestamps/attempts/categories/Message-ID, never payload/envelope.
Cancel pending/retry only; Delete terminal only and releases its idempotency key.
Clear live payload at terminal transitions; retain metadata until explicit Delete.
Applications authorize inspection, protect PostgreSQL/WAL/backups and own retention.
Use bounded exponential equal jitter, maximum attempts and delay caps; 4xx/network
errors retry, permanent/authentication/TLS policy failures terminate. Interrupted
DATA/unknown transport errors are uncertain. At-least-once submission can duplicate
mail after lost acceptance/crashes/failed persistence; stable Message-ID and enqueue
keys cannot guarantee remote deduplication. Do not claim delivered/read status.

Keep the core/SMTP/queue/store references and invoice example synchronized through
the explicit Zensical allowlist/navigation. Run scoped Mailer verification,
coverage/races, ORM/Ent/Atlas generation integrity, ORM/Database/Scheduler gates
and full make verify. Every handwritten production package must exceed 90%
meaningful coverage; generated Ent remains in raw profiles. Real PostgreSQL
Testcontainers execution and combined coverage require trusted dev/CI, never agent
Docker/sudo access. Stop after Mailer for owner review; no next module is
authorized. Final local Mailer/scoped/full verification, race, ORM/Ent/Atlas integrity, license and docs
gates passed after the 2026-11-01 hardening. Handwritten unit coverage is core
97.93%, SMTP 98.06%, queue 98.89%, ORM store 97.86% and migrations 100%.
Tagged compile/vet does not establish
PostgreSQL execution; real integration and combined coverage remain trusted
owner/CI gates. Detailed evidence is in internal/tooling/docs/developer/status.md.

### Server v1 (implemented; owner source review and trusted PostgreSQL gate required)

The 2026-11-01 Server request authorizes the instance-based `server/` application
bootstrapper. It orchestrates existing modules; it is not a Router, Config engine,
ORM, service locator or reflection-based dependency container. `DefaultConfig`,
`Load(koanf.Options)`, `New(Options)` and `NewFromFile` snapshot private configuration.
Use the existing Config/Koanf YAML/JSON/TOML parsers, strict `koanf` tags, nested
source defaults and existing environment conventions. Precedence is Server defaults,
caller defaults, ordered files, present environment bindings, explicit overrides.
No shell-style secret interpolation, global Server or live reload is implemented.

The explicit lifecycle is New -> Init -> application registration -> Start/Run ->
Shutdown. States are Created, Initialized, Starting, Running, Stopping, Stopped and
Failed. Init constructs logging, sorted named SQL pools/caches, configured Router
hosting and optional Mailer/Scheduler, then declaration-order Component.Init hooks.
Dependencies are available before application Controller construction. Providers
reuse module Registry factories/decoders; postgres's typed-only options are converted
locally without extending Registry or Database. Defaults are instance-local named
references and never call module SetDefault. Disabled optional modules are not created.

Application routes use Router directly. Server.NewBindings constructs one native
Controller binding collection on that same Router. Start validates its Finalize,
then Router.Finalize, binds HTTP, starts explicitly managed background services,
checks required dependencies, completes the serving-loop accept handshake and
publishes Running before the optional startup banner.
No routes may be registered after finalization. Every registration error must be
handled; Server cannot discover ignored errors from application code. Grid/source/
Controller construction, Auth stores, RBAC grants and business jobs stay explicit.

Server owns created resources. Injected Database/Cache references are borrowed
unless their resource entry sets Owned; Scheduler is borrowed unless OwnScheduler
is explicit. Ownership transfers on successful New, including shutdown before Init.
An injected Listener explicitly transfers listener lifetime; writers, Auth, Locale,
Mailer transports and native Router asset roots remain application-owned. Never
supply the same owned object under multiple aliases/instances. ORM facades must
borrow shared SQL pools through the existing ORM contract. No implicit migrations,
Atlas baselines, schema creation or translation publication occur.

Failure is terminal and rolls back attempted Components in reverse order, managed
Scheduler, then owned resource closers in reverse order, joining original and safe
cleanup errors. Stop tolerates partial initialization. Shutdown immediately removes
readiness, cancels setup, uses native HTTP Shutdown to drain, force-closes remaining
HTTP connections only after drain failure, then runs cleanup once. Concurrent callers
share cleanup results with bounded waits. Owned Scheduler shutdown is always
initiated even after an exhausted HTTP budget, with a separately bounded caller
wait; its native drain may continue. Callbacks/checks must honor contexts;
uncooperative callbacks, non-context Close methods, hijacked connections and native
Scheduler draining beyond the caller deadline retain their documented limitations.
Start's context bounds startup only; unexpected Serve termination independently
initiates cleanup. Run owns signal/context waiting and ordinary automatic shutdown.

Static files/directories use Router's confined os.Root APIs and dedicated trusted
asset trees; private/root mistakes reject. Embedded assets use native AddPublicFS.
SPA uses only the existing bounded immutable index snapshot and unmatched-404 hook:
HTML GET/HEAD navigation only, conservative paths, reserved API/assets and configured
mount exclusions. Applications exclude every additional backend namespace. Secure
routes, native 405/redirects and matched-handler errors must survive unchanged.

Public configuration is an explicit primitive tree only, bounded to 64 KiB/depth
16/2048 nodes, atomically published through an optional no-store JSON endpoint with
format `gomnium.public.v1`. Arbitrary Go objects/custom marshalers and credential
key names reject; applications must still classify every value. Never expose the
private Config or environment. No filesystem export API is implemented.

Auth/session/RBAC, injected Locale, SMTP Mailer and idle Scheduler compose through
actual module APIs. Queue workers use explicit application jobs/Component callbacks;
no hidden polling, sends, grants or endpoints exist. Locale hosting never publishes.
Optional safe liveness/readiness endpoints expose status only; SQL PingContext and
explicit cooperative Checks contribute readiness. Health endpoints create no
separate listener.

The approved Bold Gomnium banner uses the exact immutable six-row/62-cell Unicode
G/O/M/N/I/U/M artwork and GO APPLICATION FRAMEWORK subtitle. BannerConfig adds
Style (auto/large/compact/plain; empty old typed style means auto) and
ShowComponents (true through DefaultConfig/Load). Existing Enabled/Color remain.
RenderBanner(writer, BannerInfo, BannerConfig) is presentation-only: safe explicit
identity/version, actual allocated address and observed component states, no service
probes/initialization, port opening, application mutation, globals or goroutines.
Server.WriteBanner supplies a detached snapshot and preserves explicit manual
rendering independent of automatic enablement. Automatic startup stays after
successful checks/binding; failures never print a ready success banner.

Gradient uses horizontal rune/cell columns, exact cyan #67E8F9 / blue #60A5FA /
purple #A78BFA anchors, advertised truecolor or bright ANSI 96/94/95 fallback.
Metadata is unstyled; status colors are green/yellow/red. NO_COLOR (any presence),
TERM=dumb and color off suppress ANSI. Color auto never styles redirected output;
explicit on is the opt-in override for custom/redirected writers.

Auto width comes only from the real output descriptor's Unix window-size ioctl,
never Linux/COLUMNS/CI/Docker guesses. At least 62 measured columns and a UTF-8
terminal select large; narrow/unknown-width UTF-8 terminals select compact;
redirected, unknown-encoding, dumb, unsupported-platform or ambiguous CJK locales
select ASCII. Explicit styles override Unicode heuristics. Blocks/box art uses
known single-cell glyphs; fixed status labels are ASCII, avoiding byte-width or
ANSI padding mistakes. Very narrow boxes are omitted; generated metadata wraps
by grapheme display cells, with a minimal summary below 12 measured columns.
Fonts/encoding/color environment hints cannot prove display support; plain/off
are always available. No new styling dependency was introduced (existing x/sys).

Only meaningful components appear: Database/Cache initialized after Init,
Router ready only while Running, Auth/Locale/Mailer configured, native Scheduler
status. Hidden failed component rows still suppress a ready footer. No credentials,
routes, arbitrary diagnostics, fictional version or private Config is emitted.
The focused Bold-banner handoff is
`internal/tooling/docs/developer/reviews/server-bold-banner-2026-11-01.md`.

Custom application branding extends the same BannerConfig: Logo is CustomLogo
(Text or File, exclusive, plus empty/auto/gradient/plain Color), with optional
single-line Subtitle. No source retains Bold Gomnium. Options.BannerFS borrows a
trusted fs.FS/embed.FS resource root; otherwise File resolves under confined cwd.
Paths are relative, without parent/absolute/drive/scheme/backslash traversal;
observed symlinks/nonregular files reject. New validates shape/inline text without
I/O. Enabled Init snapshots a configured file before logging/infrastructure;
invalid/missing content aborts and never grants readiness. Disabled automatic
banners skip file I/O and output. Source snapshots never reload during rendering.

Artwork is valid printable UTF-8, at most 16 KiB raw, 32 lines and 256 display
cells per line. CRLF normalizes to LF with one final terminator omitted. Tabs,
ESC/CSI/OSC/C0/C1 controls, bidi/hidden format controls, Unicode line separators
and isolated zero-width clusters reject. Visible combining/ZWJ emoji clusters are
supported. Pinned MIT github.com/rivo/uniseg v0.4.7 supplies Unicode 15 grapheme
segmentation/width, with no transitive runtime requirements; do not replace it
with handwritten cluster logic or mutate its global ambiguous-width setting.

Custom art that fits is preserved; overly wide/unsupported/unknown-auto art falls
back to an application-name banner without line truncation. Explicit compact
always chooses that fallback; explicit large/plain use a conservative 31-cell
budget at unknown width. Plain substitutes ASCII text for Unicode art/header,
while preserving actual identity in metadata. Custom subtitles default to the
application name. Global color policy/NO_COLOR remains authoritative; logo plain
only disables artwork styling.

Every standard custom presentation ends with one subtle framework credit:
Built with Gomnium · gomnium.dev (ASCII hyphen instead of middle dot in plain).
It remains in monochrome, prefers word boundaries (grapheme wrapping at extreme
widths), and uses muted gray plus a small
cyan Gomnium accent when colored. It is branding, not license enforcement or
runtime security; there are no hyperlinks, network fetches or extra probes.
RenderBanner accepts prepared Logo.Text only. WriteBanner resolves file snapshots
from successful enabled Init; it never performs hidden file reads. Optional FS
implementations/resource trees remain trusted/application-owned and must return
promptly; text validation cannot classify secrets deliberately selected as art.

The custom-branding milestone passed scoped/full verification, uncached races,
license checks, 96.59% handwritten Server coverage (1160/1201), 35 docs regressions,
strict build and 146-page validation. Exact evidence and limitations are in
`internal/tooling/docs/developer/reviews/server-custom-branding-2026-11-01.md`.
No other module/lifecycle/security contract or migration changed. Stop for review;
the Skeleton Application remains deferred.

The final source-review hardening adds a private accept/commit handshake without
new public APIs. A deadline-capable listener is probed with an already expired
accept deadline and reset; an opaque listener must successfully accept its first
real connection, held until commitment. Start waits under ctx/InitTimeout. Fatal
startup errors prevent a ready banner and roll back initialized owned resources;
Running requires a confirmed live serving loop. Future Accept failures remain
possible after commitment; readiness is withdrawn when Serve terminates and
Start-only applications also initiate bounded cleanup. Run/Shutdown retain the
original safe wrapped serving error; repeated Shutdown does not duplicate cleanup.
Native temporary-accept retry semantics remain. TLS wrappers may forward the
underlying SetDeadline capability explicitly; otherwise startup requires a client
connection. No self-dial, sleep, polling proof or future-health promise is used.

Known narrow widths wrap only generated text/metadata/credit by uniseg display
cells, preserving complete ANSI SGR tokens and graphemes. Widths below 12 show
name/explicit subtitle/address/short status; hidden failed components still deny
success. Measured large artwork that cannot fit falls back as a whole. Custom art
is never reflowed/cropped. Unknown dimensions use conservative fallback budgets.
A single indivisible grapheme wider than the terminal remains whole and may
physically overflow; font/cell conventions remain terminal limitations.

Multiple packages contribute descriptors upfront to one Server.NewBindings, then
register actions with the same native Bindings.Bind/Handle and application-chosen
groups. Executed private people/reports packages prove stable IDs, duplicate and
named-route validation, Secure guards and post-finalization rejection. No helper,
second registry, Controller/Router core change or DI container was necessary.

Final hardening passed requested scoped/full verification, uncached races/vet,
20 repeated race handshake runs, 95.99% handwritten Server coverage (1294/1348),
tagged compile/vet only, 35 docs regressions, strict build and 146-page validation.
Details/changed files/limits live in
`internal/tooling/docs/developer/reviews/server-final-hardening-2026-11-01.md`.
No real containers/PostgreSQL, external SMTP, schema changes, dependency updates,
commit or deployment were performed. Owner source review and trusted integration
execution remain required; Skeleton/Gomnia CLI remain deferred.

Public documentation includes the README and ten guides through the explicit
Zensical allowlist/navigation. Local scoped/full verification, race tests (including
child-process SIGINT/SIGTERM and expired-budget Scheduler cancellation), 94.54%
handwritten coverage (796/842 statements), 35 documentation regressions and strict
146-page site validation passed; exact evidence is recorded in the private
Server handoff. Real PostgreSQL integration is tagged and compile/vet checked only;
trusted dev/CI execution remains required and must not run as restricted agent.
Stop for owner source review. The Skeleton Application and Gomnia CLI remain deferred.

### Authentication and applications

Authentication and RBAC remain separate optional modules. Application ownership/tenant policies, frontend and the future Skeleton App are out of scope. Controller v1 is separately authorized above.

### Development tooling

Air may be used for development hot reload if compatible and justified; it is never a mandatory runtime dependency.

## 9. Module-by-module workflow

1. Read the corresponding legacy source, documentation and tests, plus current Gomnium code.
2. Identify reusable concepts, legacy bugs, API inconsistencies, current maintained alternatives and missing functionality.
3. Define a small module-level API and provider contract; report **material unresolved** decisions before building incompatible abstractions.
4. Implement **only the authorized module**. Preserve unrelated packages, working code and historical documentation.
5. Add meaningful automated tests; verify concurrency, provider contracts, edge cases, failure paths and cleanup.
6. Document the actual implementation in the module's `README.md` and GoDoc; keep examples compile-checked where practical.
7. Run relevant verification and report exact results, coverage and remaining limitations.
8. **Stop** for manual source review. Do not automatically begin the next module.

The roadmap is not blanket authorization for all v1 features. Major unrelated refactoring requires approval. Prefer code and tests over lengthy proposals or status-only work.

## 10. Testing and quality gates

**Every newly completed module must exceed 90% meaningful statement coverage**, aiming for 100% when practical. Report coverage for the module's production packages and explain helper/fixture exclusions; a single aggregate figure must not conceal poorly tested production packages.

- Use standard Go `testing` and Testify `assert`/`require` where useful.
- Test normal behavior, invalid input, boundary conditions, error wrapping, duplicates, default initialization, option validation and resource ownership.
- Use reusable provider contract tests. Test `init()`/blank-import registration using real separate packages.
- Test concurrent registration/use, default access and lifecycle; run the race detector.
- Include fuzz tests and benchmarks where valuable, not merely to inflate the test count.
- Use Testcontainers Go and real PostgreSQL for database integration/migration tests; prefer rootless Podman. Never use production/developer databases or silently substitute SQLite.
- Do not mark unrun tests as passing and do not hide integration skips or environmental blockers.

After any coherent module implementation or change, run `make verify` as required
by §16. When Cache implementation/refactoring is explicitly authorized, also run
the real integration and per-package coverage gate:

```sh
make verify
make coverage INTEGRATION=1
```

`make coverage` alone is unit-only. Real Docker integration runs require an
authorized human/CI environment; the restricted `agent` user must not run them.
When that restriction applies, run unit coverage and explicitly report real
integration tests as not executed. Never change Docker socket permissions or add
`agent` to the Docker group to make a check pass.

Focused Go commands are useful during development; they do not replace the full
quality gate. Distinguish existing failures from regressions. Format edited source
with `gofmt`; verification only checks formatting and never rewrites files.

## 11. Documentation conventions: module READMEs

Every public module has one canonical `README.md` beside its source. Independently
configured providers/adapters keep their own README. The root README is the
project/module index, not a second copy of every package reference.

- Start with purpose, import path and a working quick start. Use searchable
  headings for public operations such as New, Get, Set, Delete and Stats.
- Describe arguments, return/errors, defaults, validation and complete examples
  where practical. Use option tables where they clarify configuration.
- Cover registration/blank imports, typed/dynamic options, ownership, cleanup,
  concurrency and known limits. Document implemented behavior only.
- Keep GoDoc and executable examples aligned with the README. Retain useful
  API/security/migration details as sections instead of separate guide pages.
- Use normal repository-relative Markdown links and heading anchors. Update
  incoming links when combining sections or renaming headings.
- The relational Auth store reference is `auth/store/orm/README.md`;
  `auth/session/postgres/README.md` separately documents SCS sessions.
- Preserve contributor notes and historical review evidence under internal/.
  Historical site-build instructions do not authorize recreating a website.

There is no documentation generation or publication pipeline. Read and edit the
README directly; review links and examples. Do not require a Python documentation
venv, sync, strict site build, preview tunnel, DNS or Pages configuration.
Coverage policy and verification regression tests use Go; Python is not required.
See `internal/tooling/docs/developer/documentation.md` for the current convention.

## 12. Repository root and directory policy

**A clean repository root is an architectural requirement.** Root is reserved for public Go modules, required metadata, the authoritative LICENSE and the small central Makefile. Implementation scripts, tools and reports belong under internal/.

Target layout (show only directories that actually exist; do not create empty placeholder modules):

```text
gomnium/
├── .github/                  # GitHub workflows/config (must stay at root)
├── cache/                    # Public Go module
├── config/                   # Public Go module and Koanf provider
├── controller/               # Typed HTTP actions, extensible renderers and Locale metadata
├── grid/                     # Authorized ORM-aware table schemas, queries and action metadata
├── registry/                 # Public Go module
├── server/                   # Instance-owned application bootstrap and HTTP lifecycle
├── scheduler/                # Public scheduling module and gocron provider
├── logger/                   # Public slog factory module and provider
├── router/                   # Public Router module and stdlib provider
├── auth/                     # Auth core; store/orm is the sole relational UserStore
│   ├── store/orm/            # ORM-backed users/identities/credentials and Atlas history
│   ├── session/postgres/     # Separate SCS session persistence
│   └── rbac/                 # Independent authorization API and ORM policy graph
├── database/                 # Native SQL connectivity, PostgreSQL and Atlas integration
├── orm/                      # Public model API, generator and Ent integration
├── locale/                   # Localization metadata, catalogs and ORM administration
├── internal/
│   ├── scripts/              # All shell entry points and shared shell logic
│   ├── tools/                # Pinned local tools; bin/ is ignored
│   ├── reports/              # Generated reports/evidence; ignored
│   └── tooling/              # Generators, contributor notes, coverage and verification
├── .gitignore
├── AGENTS.md                 # Agent rules; required at repository root
├── README.md                 # Main project README
├── LICENSE                   # Authoritative MIT license for original code
├── Makefile                  # Delegates to internal/scripts/
├── go.mod
└── go.sum
```

### Placement rules

- Public Go module APIs and publicly imported provider packages belong in appropriate root-level module directories (`cache/`, `cache/valkey/`, `registry/`, etc.). Never put public providers under an inaccessible `internal/` path.
- Keep reusable private Go implementation and private test support under `internal/` where sensible. Go enforces special import restrictions for the `internal` name. Do not create a generic `pkg/` directory.
- All shell scripts belong under `internal/scripts/`. Other project-specific tooling and Go tooling helpers/tests remain under `internal/tooling/`. Installed development tools belong under `internal/tools/`; generated reports under `internal/reports/`. Respect Go's `internal` import visibility rules.
- Keep `.github/`, `.gitignore`, `AGENTS.md`, `README.md`, `LICENSE`, `Makefile`, `go.mod` and `go.sum` at root. The Makefile is the central developer command interface and delegates implementation to internal/scripts/.
- **No root-level** `scripts/`, `tools/`, `.tools/`, `reports/`, temporary directories, `zensical.toml`, `requirements-docs.txt`, `HELPER.MD`, `site/`, `.venv-docs/` or `.cache/` as part of the target layout. Preserve useful content by relocating it and updating references; do not delete unverified files or working environments merely for appearances.
- Move useful `HELPER.MD` material into a developer guide under `internal/tooling/docs/developer/`, outside the public source tree. Keep the Makefile small; do not duplicate script implementation there.
- Python virtual environments and caches should live outside the repository (for example, under the `agent` home) where practical. If sandbox permissions prevent migration, leave them safely ignored/excluded, document the manual action required, and do not create insecure permissions. Do not delete shared Go caches.
- Ignore/exclude generated `docs/site/`, Python bytecode/environments, Go build caches and temporary coverage artifacts. `.gitignore` alone does not untrack already tracked files.
- Keep the top-level `legacy/` checkout absent. Consult upstream Gofer when historical reference is needed; do not confuse its removal with deleting active legacy SQL compatibility fixtures.
- Separate standalone sample applications under `_examples/` only when justified; `cmd/` is for real executable entrypoints when needed. Avoid unnecessary root-level package proliferation.

### Repository cleanup validation

A relocation is complete only after affected README links, contributor notes,
agent instructions, tests and CI references are updated. Review Markdown links
and preserve executable examples; use the existing Go gates when code or tooling
changes. There is no documentation-site build or preview gate. Keep cleanup
focused and do not change unrelated APIs. Preserve historical review evidence
without treating its old website commands as current requirements.

## 13. Security, Codex execution and Git

- Repository work belongs within the checkout; treat upstream historical sources as **read-only reference**. Explicitly authorized backups, validation output and review packages may live outside it in a writable temporary directory. Never copy unrelated files or credentials.
- VM-specific operating rule: Codex runs from `/srv/gomnium` as the unprivileged `agent` account, never as root or the sudo-capable `dev` account. `sudo` may be used by the human administrator **outside Codex** for authorized VM maintenance; the agent must never use sudo.
- VM-specific human setup (not permission to change an active session): the current user-approved interactive Codex launch is `--sandbox workspace-write --ask-for-approval never -c 'sandbox_workspace_write.network_access=true'`, from `/srv/gomnium`. Approval policy and network setting are not a substitute for sandbox restrictions. **Verify `/srv/gomnium` is an actual writable sandbox root** before starting a write task; otherwise stop and report the environment problem rather than claiming work was completed. Do not use `danger-full-access` or bypass safety protections.
- Never access Mac host files, private LAN services, unrelated credentials or secrets. Network access is for authorized public dependency and documentation services required by the current task, not arbitrary data exfiltration.
- Do not install system packages, alter OS/network configuration or change file permissions broadly without explicit human authorization.
- Never change Git configuration/history; never commit, push, publish or deploy. The repository owner handles Git actions.
- Never change downloaded module caches to work around permissions, or use `chmod -R 777` or similar workarounds.
- Avoid hard-coded credentials and leaks through logging, inspection or generated documentation.
- Documentation-only and tooling-only tasks must not change unrelated framework APIs or runtime dependencies.

## 14. Roadmap, current authorization and completion reporting

Relevant existing references:

- Root and module/provider `README.md` files — current public documentation.
- `internal/tooling/docs/developer/README.md` — developer guides and validation commands.
- `internal/tooling/docs/developer/status.md` — current scope and deferred architecture.
- `internal/tooling/docs/developer/reviews/cache-2026-10-27.md` — historical Cache review, with original outcomes.
- [Gofer reference documentation](https://github.com/patrickascher/gofer/tree/99ed68644d97742315ca57194d5c90971df9c6ed/docs/reference/go) — external, read-only historical reference.

Priorities: explicit current user instructions; this `AGENTS.md`; the current approved module/task design; older roadmaps; historical Gofer materials. Report substantial conflicts rather than silently following outdated rules. Preserve historical audit findings accurately.

Completion reports must concisely identify changed files, API or tooling behavior, any deviations from Gofer, test commands actually executed, real coverage where applicable, limitations and remaining manual actions. Update status honestly and stop for source review. Do not declare the entire framework complete because an individual module passes.

**Current Server milestone:** Server v1 is implemented under the 2026-11-01 request;
local verification evidence and coverage live in
`internal/tooling/docs/developer/reviews/server-final-hardening-2026-11-01.md`
(the earlier Server handoffs remain historical evidence). Owner source
review and trusted PostgreSQL execution remain outstanding. This does not authorize
Skeleton Application or Gomnia CLI implementation or declare framework acceptance.

**Historical review baseline:** the 2026-10-27 user request authorized removal of the
preserved deferred Database experiment, the focused namespace-only Cache API
correction, dependency cleanup, documentation publication restrictions, CI and
full validation/review artifacts. The final external report records executed
checks, coverage and environmental limits. This is not implementation approval
for future modules. Config and Scheduler were subsequently explicitly authorized and implemented.
Logger, Router, Auth, Database and ORM were also separately authorized in later
milestones. The Auth ORM migration retired the duplicate PostgreSQL UserStore;
§8 and the actual source are the current architecture, not the older Database
experiment or a proposed second Auth store.

**Scope of the historical verification task:** licensing, central tooling, CI integration
and developer instructions only; it grants no module API/behavior changes or
new framework modules. Later explicit user approvals superseded that historical
scope **only for the modules actually approved**. Current framework work must
follow the user's latest specific task, preserve unrelated modules, complete its
quality gates and stop for manual source review. **Gomnia CLI and Skeleton App remain unauthorized. RBAC v1 was separately
authorized by the 2026-10-29 implementation request; Auth/ORM alone grants no
future-module authorization.**

## 15. Licensing & Dependency Policy

Gomnium uses the complete MIT License in root `LICENSE` with
`Copyright (c) 2026 Patrick Ascher`. It is authoritative for original Gomnium code.
Do not add per-file copyright or SPDX headers or an unnecessary NOTICE file.
Never change the MIT License without explicit maintainer approval; never apply
Gomnium's copyright to third-party code or change third-party notices.

Automatically allowed dependency licenses:

| License | Policy |
| --- | --- |
| MIT | Allowed |
| Apache-2.0 | Allowed |
| BSD-2-Clause | Allowed |
| BSD-3-Clause | Allowed |
| ISC | Allowed |

Every other license requires explicit maintainer approval, including GPL-2.0 /
GPL-3.0, AGPL, LGPL, MPL-2.0, SSPL, BSL or other source-available licenses,
proprietary/custom/missing/unknown licenses, non-commercial/restricted-use terms,
and any additional obligations needing review. This is Gomnium's policy, not a
claim that all such licenses are legally incompatible with MIT. Permissive
dependencies still have their own notice and redistribution requirements.

Explicitly approved scoped exceptions (2026-10-29 Ent/Atlas finalization):

| Module | Reviewed resolved version | Exception license |
| --- | --- | --- |
| github.com/hashicorp/hcl/v2 | v2.18.1 | MPL-2.0 |
| github.com/apparentlymart/go-textseg/v15 | v15.0.0 | Unicode-DFS-2016 |

These are not global license allowances. The checker examines every scanner CSV
row against resolved module metadata, requires the exact reviewed module/version
and license, rejects replacements/unapproved nested modules, and scans default and
integration-tagged tests. All other libraries retain the original allowlist.
Review/document version changes before updating these records. Preserve upstream
copyright/license notices. Binaries containing MPL-covered code need the covered
source (including covered modifications), MPL terms and source-access information;
this does not relicense Gomnium's separate original MIT files. Retain the Unicode
copyright/permission notice with copies or associated distribution documentation.
Retained upstream notices live in internal/tooling/licenses/.
See internal/tooling/docs/developer/licensing.md for distribution guidance.

- Prefer the standard library and avoid unnecessary dependencies.
- Inspect licenses before introducing dependencies and recheck on upgrades.
  Include relevant reachable transitive dependencies and test-only dependencies.
- Public source availability is not proof of open-source licensing.
- Preserve required third-party license text, copyright, notices and attribution;
  never relicense third-party source without authorization.
- Report unapproved dependencies before introducing them. Never bypass checks,
  silently ignore violations, or automatically expand the allowlist/exclusions to
  obtain a passing build. Exceptions require explicit maintainer approval.
- The same policy applies to every current and future Gomnium module.

`internal/scripts/license-check.sh` owns the single allowlist and pins Google's
go-licenses/v2 to v2.0.1. Install/reuse only the verified local binary under
internal/tools/bin/, never an arbitrary PATH scanner or global installation.
Check both normal and integration-tagged Go test dependency graphs. The Go scan
does not cover Python/frontend/other ecosystems, other platforms/build tags,
or dependencies hidden in assembly/C; report these limits honestly.

## 16. Verification & Quality Gates

After implementing, modifying or finalizing any Gomnium module, Codex MUST run:

```sh
make verify
```

The root Makefile delegates to `internal/scripts/check.sh`. The identical local,
GitHub Actions and Codex gate runs read-only gofmt, Go vet/static checks (including
read-only tidy validation), unit tests, race tests, dependency license compliance
and build validation, in that order. `make check` and `make build` use the same
gate; build does not bypass checks or rebuild redundantly.

Run the full gate at coherent completion points and after final fixes, not after
every file edit. During development, use module-specific verification, for example
`make verify MODULE=scheduler`, `make test MODULE=config` or
`make test-race MODULE=cache`. `MODULE` selects an existing repository-relative
package directory and all its subpackages, including independent Go modules
underneath it; it is not an import path or wildcard. Traversal, symlinked paths,
ignored/private tooling outputs and directories without active packages fail.
Formatting, vet, tests, race, build and dependency license checks share this
selection. License checks still traverse all selected packages' dependencies and
tests, including the integration-tagged graph, under the unchanged policy.
Shared-manifest tidy validation is project-wide; a scoped gate checks tidy only
when selecting a whole independent Go module. License reports remain project-wide
and reject `MODULE`. Coverage supports the same package-tree selection, with
scoped reports separate from full-project reports.
After scoped development checks, Codex MUST run full-project `make verify` without
`MODULE` before declaring a module complete. Codex MUST:

1. Fix failures caused by its changes, then rerun the complete gate.
2. Report actual commands/results and explain every unresolved check.
3. Never claim verification succeeded when a required check failed; a module is
   only verified when the whole quality gate passes.
4. Never disable checks, ignore license violations or introduce silent skips to
   make verification pass.
5. Never commit temporary artifacts, installed binaries or generated reports.
6. Update module documentation/examples according to existing conventions.

Keep documentation validation separate. `make coverage` runs unit coverage only,
without enabling the integration build tag or contacting Docker. It supports
`MODULE=scheduler`, `MODULE=cache`, etc. `make coverage INTEGRATION=1` additionally
checks Docker availability/access, then runs tagged vet and the integration-tagged
suite with race detection. Missing Docker or access denial must fail clearly;
never change Docker permissions/group membership or turn failures into skips.
Do not run real Docker integration tests as the restricted `agent`; the coverage
script must refuse that path before Docker access and explain that dev or CI is
required. Explicitly report real integration tests as not executed.

Discover all selected production packages for coverage instrumentation rather
than maintaining a package allowlist. Production code under internal/registration
and internal/noprovider belongs in the denominator. Exclude cachetest, configtest,
schedulertest, loggertest, routertest, authtest, databasetest, internal/testing and development-only tooling from instrumentation
and totals, while still executing their selected tests. Test-only packages have
no production statements; do not report them as untested production code.
Unit coverage reports actual results without imposing the combined integration
threshold. The opt-in combined report retains the implemented >80% per-handwritten-production-package
gate (`--minimum 80`). Earlier generic text stated >90%; module-specific >90%
acceptance requirements remain separate and still apply. Generated code remains instrumented in raw profiles. Classify files by the
standard `// Code generated ... DO NOT EDIT.` leading line-comment header before
the package clause, never by a models directory or filename alone. Mixed-package
handwritten files remain enforced. Save source inventories, reject unknown or
conflicting classifications, and use the same filtering for unit/integration
profiles, union summaries and exported HTML. Generated code still compiles, runs
in selected tests and passes generation checks; generated-only packages are
exempt only from the handwritten threshold. No broad models-package exclusion. Unit-only coverage never certifies remote behavior. Reports stay under
internal/reports/coverage/, with separate unit/integration profiles and scoped
reports under modules/<MODULE>/. Preserve module-specific real integration
requirements. `make test-tools` exercises the existing verification scripts and
coverage tooling. No watchers/daemons.

The Makefile and its internal scripts are the single coverage source for CLI,
Codex, CI and GoLand. IDE run configurations invoke Make rather than duplicating
package lists or test flags. Stable GoLand-importable standard Go profiles and
HTML are internal/reports/coverage-unit.out / .html,
internal/reports/coverage-integration.out / .html (combined unit + integration),
and internal/reports/coverage-scheduler.out / .html. Other MODULE scopes use the
documented scoped naming convention. Preserve separate raw unit/tagged profiles
and never publish unit data as a successful integration suite. Keep reports ignored.
Use documented GoLand project-shareable configuration controls and external-suite
import. Do not modify JetBrains private files or invent IDE automation APIs.
Reliable automatic external-suite refresh is unverified in GoLand 2026.2; use the
manual remove/reimport procedure in internal/tooling/docs/developer/goland.md.
Do not claim IDE percentages or source highlighting were observed without an
actual GoLand UI check; report any remaining manual validation explicitly.

## 17. Repository Structure & Clean Root

- All shell scripts: internal/scripts/; all installed development tools:
  internal/tools/; all generated reports: internal/reports/.
- Keep tool binaries, reports and temporary output out of Git. Temporary
  verification fixtures may use a system temporary directory; never commit them.
- Keep the root Makefile as the small central interface and workflows under
  .github/workflows/. Do not create duplicate root tooling/report directories.
- Reuse existing internal/tooling/ support and preserve public package layout,
  private package boundaries and Go's internal visibility behavior.
