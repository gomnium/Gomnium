# Current scope and deferred work

Registry, Cache, provider-based Config, Scheduler, Logger, Router, Auth, RBAC, Database, ORM, Locale, Controller, Grid, Mailer and Server are active. The 2026-10-27 baseline
cleanup restores the
namespace-only Cache API, restricts public docs and updates validation workflows.
The external review report contains the exact results; no old review is rewritten
as new evidence. Stop for owner review before beginning another module.

The unfinished `internal/database` experiment and generated Ent/SQL fixtures were
preserved outside the checkout before removal. That historical removal is preserved. The 2026-10-29 Database milestone explicitly
established native database/sql and pgx/stdlib connectivity. The final owner-approved
architecture adds Ent for Auth persistence and Atlas for schema migrations while
keeping Database ORM-independent.
Database, Ent-based PostgreSQL Auth adapters and explicit Atlas migrations are implemented;
real container execution/combined coverage and owner source review remain required.

Config was explicitly authorized after acceptance of the source cleanup. It uses
the public Config.Provider contract with factory registration, provider-owned
options and a separately importable Koanf implementation. Koanf provides
JSON/TOML/YAML and strict decoding, RFC3339/text-unmarshaled application fields,
and optional schema-derived environment names; Config adds optional typed
application validation with safe field/reason diagnostics. Null remains rejected
consistently; missing pointer fields can remain nil.
See [the decision record](design/config.md). It does not add watchers, a shared default
or a service consumer. The initial direct-Koanf implementation was rejected and
replaced with the framework's provider architecture. AGENTS.md retains its older authorization
wording; the
new explicit user request supersedes that paragraph without weakening its rules.

Scheduler was subsequently explicitly authorized. It uses the shared Registry,
a provider-neutral contract and gocron/v2 v2.23.0 with typed options. It adds
independent typed schedules, explicit temporary stop/permanent shutdown, stable
IDs and metadata, cancellation and failure/panic observation, without a global
default or distributed/durable scheduling. Its canonical references are
[scheduler](../../../../scheduler/README.md) and
[gocron](../../../../scheduler/gocron/README.md). The Scheduler request supersedes
the older authorization paragraph in AGENTS.md. Stop for manual source review.

Scheduler monitoring was explicitly authorized as a follow-up. It adds Info,
per-job outcomes/durations and bounded prepared failure diagnostics, separate
cooperative cancellation counts, enum names and a truthful ShuttingDown state.
Existing numeric status/schedule identities and factory registration remain
unchanged. Info extends third-party provider implementations; FailureCount now
excludes matching cooperative cancellations. Source review remains required.

The follow-up Scheduler review keeps uncertain engine stop failures in Stopping
until an explicit successful retry (or permanent Shutdown). Monitoring reads
engine timestamps outside the admission lock and discard results across lifecycle
or membership revisions. Named timezone validation uses public offset/transition
behavior and canonical loaded rules, without internal representation equality.
gocron v2.23.0 is pinned after release/license review; original historical reviews
retain their original versions and results. The diagnostic-publication contract
test now waits for prepared failure metadata rather than only the failed outcome.

Scheduler is architecturally complete following the owner's final review. Engine
shutdown failure now has an explicit regression: Closed means permanently
unusable after callback drain and return of the engine shutdown call, including
failure. It does not guarantee successful cleanup. Repeated Shutdown calls retain
the same final error without retrying cleanup; combined stop/shutdown failures
remain discoverable through ErrProvider. No lifecycle state or runtime behavior
was added. Monitoring snapshot semantics and error publication remain as reviewed.
Full make verify and documentation validation passed; Scheduler production
coverage is 100.00% and gocron 98.04%. See the
[final review](reviews/scheduler-final-2026-10-28.md) for executed checks and limits.
Stop for manual source review of this final regression and documentation change.

The earlier Chi v5 preference was superseded by the explicitly authorized Router v1
using native Go 1.27 ServeMux; server lifecycle remains deferred.
Logger was subsequently authorized and implemented as described below. Authentication and
frontend remain out of scope. Stop for manual source review.

The coverage workflow now defaults to unit tests, supports the existing MODULE
selection, discovers production packages and keeps scoped reports separate.
Helper/tooling exclusions affect instrumentation and totals, not test execution.
INTEGRATION=1 opts into a Docker access check, tagged vet and race-enabled tagged
tests; CI now requests that explicitly. Combined coverage still enforces >90%
per production package. Full make verify, make coverage, make coverage
MODULE=scheduler and 44 tooling regressions passed for this change. Real Docker
integration tests were not executed as the restricted agent; the opt-in path was
tested only with local fixtures and a fake Docker CLI. No module APIs, Docker
permissions or group memberships changed. See [validation](validation.md) for
commands and report paths. Historical review results above retain their original
coverage workflow and executed checks.

The unified CLI/Codex/CI/GoLand workflow now publishes stable standard Go `.out`
profiles and HTML under internal/reports/ (unit, combined integration and module
scopes). GoLand Makefile run configuration recipes, external import and manual
refresh are documented in [GoLand coverage](goland.md); no IDE-private files or
automatic-refresh APIs are used. Coverage explicitly refuses Docker integration
as agent and directs it to dev or CI. Full make verify, unit coverage for the full
project and Cache/Config/Scheduler/Registry scopes, standard Go source rendering,
and 46 tooling regressions passed. The actual INTEGRATION=1 command was checked
only for its expected agent refusal; real Docker integration was not executed.
GoLand visual import, percentages and gutter highlighting remain pending a UI
check because this environment has no GoLand/IDE-control session. No automatic
external-suite refresh guarantee was found in the 2026.2 documentation.

The owner has selected MIT for Gomnium's original code, Copyright (c) 2026 Patrick
Ascher. Root LICENSE is authoritative; legacy and dependency notices remain their
own. Central `make verify` runs the shared local/CI/Codex quality and dependency
licensing gates. Generated reports and pinned local tool binaries are ignored
under internal/reports/ and internal/tools/bin/.


Logger was explicitly authorized on 2026-10-28 and is implemented, verified and
pending manual source review. It uses Registry factories returning native
`*slog.Logger`, with `slog.Handler` as the provider contract and a separately
importable `logger/slog` provider. Typed options select native text/JSON handlers,
fixed or application-owned atomic levels, optional source and configurable key/
error-value redaction. Independent construction, immutable native children,
explicit context methods, LevelTrace and monotonic non-resetting timers replace
the legacy mutable manager. No global/default logger or new dependency was added.
Existing module APIs and legacy sources were not changed.

Final checks passed: `make verify MODULE=logger`, `make coverage MODULE=logger`
and full `make verify`, including race tests and both normal/integration-tagged
license graphs. Production coverage is 100.00% for logger (13/13 statements) and
logger/slog (44/44); loggertest and private fixtures are excluded from the
denominator. All 46 verification/coverage tooling regressions and 25 documentation
regressions passed. The four complete documentation programs compile; executable
Go examples pass. Strict Zensical build, rendered links/anchors/assets/search,
synchronization drift check and loopback preview smoke test passed. Benchmarks
record zero allocations for disabled Debug in both formats.

Commands used `GOCACHE=/tmp/gomnium-logger-go-build` because the default shared
cache is read-only in the sandbox. An initial full gate failed on temporary
compiled-documentation source copies in reports; those copies now use `.go.txt`
and the complete gate passed after correction. No environment permissions were
changed. Logger needs no Docker; real existing Valkey integration tests were not
executed as agent. License scans retain their assembly/C/platform/ecosystem limits.
Evidence is under ignored `internal/reports/logger/` and the scoped coverage
profiles. Canonical references: [Logger](../../../../logger/README.md),
[slog provider](../../../../logger/slog/README.md),
[Getting Started](../../../../logger/README.md#logger-getting-started) and
[Custom Providers](../../../../logger/README.md#custom-logger-providers). Read the documented
native slog error, source-capture and redaction limitations before deployment.
Stop for manual source review; no next module is authorized by this delivery.


Logger v1.1 was explicitly authorized for final review and future destination
architecture. The existing Registry factory API and native *slog.Logger result
are preserved. One runtime validation bug is fixed: typed-nil handlers now return
ErrInvalidProvider instead of being accepted and potentially panicking later.
Reflection runs during construction only. The public provider contract test no
longer assumes exactly one LogValuer evaluation; native fan-out may resolve it
per destination, while disabled records must still avoid evaluation.

Native slog.NewMultiHandler composition is documented and tested, with independent
levels, shared per-branch privacy policy, inherited fields/groups, contexts and
caller PCs, record isolation, concurrency and joined writer failures. Standard
testing/slogtest additionally checks configured/composed handlers and the custom
test forwarding handler. Shared redaction configuration remains a construction
policy for every branch; a raw sibling handler is not sanitized by the console.
Default key/error-value redaction is unchanged. Safe structured error codes are
shown and tested. No public API or dependency was added, and no existing module
API, Registry implementation or toolchain minimum changed.

The new [pipeline guide](../../../../logger/README.md#logger-pipelines-and-destinations) defines provider,
handler, destination and pipeline responsibilities, failures and a precise future
optional Shutdown ownership contract. Managed file/email/database/exporter
providers, workers, queues, lifecycle/metrics APIs, rotation and tracing remain
unimplemented and require separate authorization. Applications own writers and
resource cleanup; derived loggers never become independent resource owners.

Executed checks passed using Go 1.27.3 and the writable temporary Go build cache:
make verify MODULE=logger, make coverage MODULE=logger, full make verify, explicit
Logger race tests, benchmarks, 46 tooling regressions, 25 documentation regressions,
strict build, rendered site checks (19 HTML pages), five independently compiled
complete documentation programs and the loopback pipeline preview smoke test.
Production statement coverage is logger 17/17 (100.00%) and logger/slog 44/44
(100.00%), excluding public contract/private test fixtures as before. Disabled
Debug benchmarks allocate zero bytes in single and multi-destination cases.
Evidence is under ignored internal/reports/logger-v1.1/ and the existing scoped
coverage profiles. Docker integration was not executed as agent; Logger requires
none. Native blocking/panic behavior, per-destination order differences, redaction
limits and factory responsibility for nested handler graph validation remain
explicit. Stop for manual source review; no future destination implementation is
authorized by this review.


## Router v1

Router is explicitly authorized using native Go 1.27 ServeMux, superseding the
older Chi preference. The provider-neutral layer owns nested groups, inherited
middleware/security, named route metadata and atomic finalization. Stdlib supplies
matching; Auth, RBAC, Controller and server lifecycle remain deferred. Dedicated
contract, security, static-file and concurrency tests require no external services.
Router READMEs and nine guides are explicitly published through existing Zensical
tooling. Final validation evidence belongs under internal/reports/router-v1.md;
owner source review is still required before work on another module.


Router v1 verification on Go 1.27.3 passed the scoped and full Make gates,
explicit race/vet checks, repeat-run and executable example tests. Production
coverage is router 97.34% (402/413), stdlib 100% (36/36); shared contract helpers
remain excluded from instrumentation. Documentation synchronization, 26 regression
tests, strict Zensical build, 30-page link/anchor/asset/search validation and private
preview smoke passed; the preview was stopped. Verification/coverage tooling
regressions passed (39 + 7 tests). Final fuzz run executed 398,486 cases. Evidence
and complete benchmark medians are in internal/reports/router-v1.md and router-v1/.
The restricted agent used a writable /tmp Go cache; real Docker/Valkey integration
was not run. Owner source review remains pending.


## Router v1 final hardening

Secure GET and explicit Public HEAD registrations now reject every overlapping
path set with ErrSecurity in either order, including differing specificity and
nested groups. Configuration-only native ServeMux conflict probes replace the
former pattern-identity comparison. Global RequestLog observes matched metadata
through request-local atomic publication; group logging and middleware/security
ordering are preserved. Native-default dispatch performs one ServeHTTP call while
keeping the mutable mux private; custom NotFound retains its prior lookup path.
Static-file docs clarify confinement versus concurrent in-root modification.

Final scoped/full Make verification, explicit race/vet, repeat-run tests,
26 documentation regressions, strict build, 30-page link/anchor/asset/search
validation and private preview smoke passed. Coverage: router 97.69% (423/433),
stdlib 100% (36/36). Five-sample benchmark medians: static 212.30 → 171.80 ns/op;
parameterized 283.60 → 212.60 ns/op, allocations 4 → 3. Shared VM native baselines
varied about 3–4%; these are descriptive measurements. Evidence and remaining
limits: internal/reports/router-hardening/report.md. Real Docker/Valkey integration
was not run as the restricted agent. Owner source review remains required.


## Router SPA / frontend history fallback

SetSPAFallback(SPAOptions) is an explicit opt-in unmatched-404 policy composed
with preserved SetNotFound behavior. It snapshots a validated bounded HTML index
from trusted fs.FS; only eligible GET/HEAD HTML navigation inside its frontend
prefix can render the public shell. Reserved /api and /assets namespaces and
additional segment-aware exclusions, conservative asset/request filtering,
matched-handler/static 404s, native 405/Allow/redirects and Secure guards are
covered by reusable contracts. No catch-all, alternate matcher or dependency was
added; the existing stdlib unmatched hook is reused unchanged. Backend Auth/RBAC
remains mandatory and separate from frontend routing.

Scoped verification/coverage, full make verify, race/vet, repeat-run and embedded
example tests passed. Production coverage is router 98.12% (521/531), stdlib 100%
(36/36); new SPA functions are fully covered. Documentation sync/check, 26
regressions, strict build, 31-page link/anchor/asset/search validation and private
preview smoke passed; preview stopped. Full API, limits, security tests and raw
evidence are in internal/reports/router-spa/report.md and adjacent logs. Owner
source review remains required; no next module was started.


## Router optional CORS middleware

router/middleware/cors now provides typed, immutable exact-origin CORS policy
with deny-all empty origins, explicit methods/headers, exposed fields, credentials
and bounded whole-second max-age. It installs as ordinary Router/Group middleware,
including nested/versioned groups. Private middleware coordination validates genuine
preflight against the same compiled provider and ends before guards/application
code; Registry/Provider interfaces and stdlib matching implementation are unchanged.
Unknown paths/method mismatches/redirects receive no grant, SPA is never invoked by
preflight, and actual Secure requests remain guarded. Policies intersect; Vary,
response header ownership and writer capabilities are covered. No dependency was
added. CORS remains separate from Auth/RBAC and CSRF.

Scoped/full Make verification, coverage, explicit race/vet, repeat-run and executable
example checks passed. Coverage: router 98.14% (581/592), internal/preflight 100%
(9/9), middleware/cors 100% (213/213), stdlib 100% (36/36). Production coordination
is included in the denominator; test helpers remain excluded only from instrumentation.
Documentation synchronization, 26 regressions, strict build, 32-page link/anchor/
asset/search validation and private preview smoke passed; preview was stopped.
Evidence/API/limitations are in internal/reports/router-cors/report.md and adjacent
logs. Real Docker/Valkey integration was not run as the restricted agent. Owner
manual source review remains required; no next module was started.

## Auth v1 — 2026-10-28

The explicit Auth v1 request supersedes earlier historical statements deferring
Auth. Provider-neutral account orchestration, independent Registry factories,
Local Argon2id, generic OIDC (Google/tenant-specific Microsoft), GitHub OAuth/API,
TLS LDAP/AD, explicit recent-authentication linking, SCS sessions and the existing
Router Secure guard integration are implemented. Application persistence, roles
and permission policy remain separate; no email-based merging or mandatory global
instances were introduced. Legacy and existing module APIs remain unchanged.

Final scoped verify/coverage, explicit Auth race/vet, full make verify and full
unit coverage passed. Every Auth production package exceeds 90% (90.70–100%).
Auth is discovered in project-wide coverage; helpers are excluded only from
instrumentation. Documentation sync/check, 27 regressions, strict build, 48-page
site validation and private stopped-after-use preview passed. Tooling regressions
and license report passed. Govulncheck found no reachable Auth vulnerabilities;
the unused x/crypto/openpgp module-only advisory is recorded explicitly.

See [Auth v1 review handoff](reviews/auth-v1-2026-10-28.md) for API, dependency,
coverage and security details. No live-provider/Docker integration was executed.
Durable/shared stores, strict concurrent logout revocation semantics and real
provider interoperability require deployment validation. Stop for owner source
review; full RBAC and future modules remain deferred.

## Auth v1 final hardening — 2026-10-29

Sensitive operations now revalidate the authenticating identity and enabled status,
repeat checks after provider I/O, and pass an actor SessionRecord into atomic
UserStore link/unlink operations. Browser transactions preserve that original
actor. Optional SessionValidator supplies application-backed read-time revocation
policy, while credential-only services can omit OAuth transaction storage.
Caching policy now protects explicit Public authentication endpoints and Secure
responses without imposing no-store on unrelated safe Public assets.

Scoped verification/coverage, Auth race tests and full make verify passed. Auth
production coverage is 99.57%; every production package exceeds 90%. Docs sync,
27 regressions, strict build/site validation and a stopped private preview passed.
Deterministic SCS tests explicitly demonstrate late-commit resurrection after
logout/renewal and next-request denial under an application-advanced policy;
strict immediate revocation is not claimed. No dependencies, unrelated modules,
Docker permissions or legacy source changed; no live provider tests were run.

See [hardening review and API migration](reviews/auth-hardening-2026-10-29.md).
Applications must migrate UserStore Link/Unlink to the actor-aware contract and
restart pending link transactions lacking LinkSession. Stop for source review.


## Database v1 / PostgreSQL Auth persistence — 2026-10-29

The explicitly authorized milestone uses native database/sql factory results,
pgx/stdlib, typed pool/TLS/timeouts, optional first-publication default, independent
Atlas histories, Ent PostgreSQL UserStore/credential adapters, SCS sessions and a runnable
Local/Router example. Successful Sync receipts map unchanged SessionRecords to
identity/account revisions, avoiding timestamp-order ABA checks. Optional
VersionedCredentialStore/Claims.CredentialVersion closes concurrent password
replacement between verification and Sync without breaking existing stores.

Auth core and Router remain database-independent. Identity tombstones, unique
triples, user-row locks and revision checks implement the SQL consistency design.
No Gofer ORM/schema, Auth replacement, public admin frontend or RBAC tables exist.
The private RBAC proposal is in design/rbac.md. Unit/scoped gates and integration
compilation are recorded in the Database review; Docker execution remains for
trusted dev/CI. Do not mark SQL correctness or combined >90% coverage accepted
until that run and source review. Future implementation is deferred.


Database delivery evidence: [Database v1 / PostgreSQL Auth review](reviews/database-v1-2026-10-29.md).
Full ordinary verification passes. Final UserStore unit coverage is 80.43%; its
real PostgreSQL execution and combined >90% gate remain pending trusted dev/CI.
No SQL correctness or production acceptance is certified from unit results.

## 2026-10-29 Auth ORM retirement and coverage policy

Auth ORM is the sole production relational UserStore. Trusted dev verified the
preceding security/concurrency suite, and the duplicate PostgreSQL UserStore,
authored schemas, native graph and separate generator have been removed. Atlas
history remains byte-identical under auth/store/orm/migrate; SCS remains separate.
Final fixture/tooling changes require repeat execution in trusted dev/CI.
The restricted agent reports only local verification and tagged compilation.

Coverage now classifies standard leading generated-file headers individually.
Raw profiles still instrument generated code; handwritten model files and every
handwritten runtime package remain in the >90% combined threshold. Unit-only
reports remain diagnostic; unrelated network-backed modules keep their existing
trusted integration gates. The Auth migration package has source-failure and
corrupt-history regression tests instead of an untested filesystem error branch.

## RBAC v1 and future field authorization — 2026-10-30

The explicitly authorized RBAC milestone implements persistent additive exact-key
permissions, many-to-many user roles, one optional parent per role, current
Auth-principal/receipt validation, privileged administration and Secure Router
route middleware. Its authoritative Gomnium ORM structs generate a separate
facade/Ent graph without duplicating Auth User; independent Atlas history
references the existing UUID. The minimal evaluator adds no Casbin/dependency,
policy cache, global manager or Auth/Router core API redesign.

The follow-up field contract uses existing dotted permission keys and the same
RolePermission association. Future backend enforcement composes resource AND
field grants with independent read/create/update and safe new-field denial.
Metadata identity/eligibility remains independent of roles, sensitive/private Auth
fields never become UI metadata, and query/export/relation paths need server-side
checks. No frontend generator, dynamic forms, schema endpoint, field admin UI,
ABAC or multi-tenancy is implemented by this design requirement.

Available verification passed generation/integrity checks, Auth/ORM/Database
scoped gates, Auth and additional scoped unit coverage, Auth race tests, tagged
race compilation/vet, 51 tooling regressions and full make verify. All handwritten
Auth packages exceed 90%; new core/middleware/migrations/shared continuity are
100%, and RBAC ORM store is 98.89%. Docs pass 30 regressions, strict build, 90-page
site/link/search validation and a stopped loopback preview.

Real PostgreSQL/Testcontainers execution and combined integration coverage were
**not run** by restricted agent and remain required from trusted dev/CI, together
with owner source review. No production SQL/concurrency certification is inferred
from unit/offline results. [The completion handoff](reviews/rbac-v1-2026-10-30.md)
records APIs, models/artifacts, security protocol, exact commands, per-package
coverage and limitations. Older deferred/proposal entries above are historical
and superseded only for this explicitly requested RBAC milestone. CLI, Skeleton,
controllers and model-driven UI implementation remain deferred.

## Locale v1 — 2026-10-30

The explicitly authorized Locale milestone implements one application-owned
descriptor collection, generated ORM labels with stable explicit IDs and safe
publication eligibility, persistent Language/Message/Translation/history models,
explicit idempotent synchronization, immutable go-i18n catalogs and refresh,
RBAC-separated edit/review/publish administration, filtered frontend exports and
bounded injected machine translation drafts. Locale owns an independent generated
Gomnium ORM graph and Atlas history; ordinary persistence uses the facade and
native Ent transactions. Model package discovery remains the existing compiler's.

Available verification passes Locale/ORM/Auth/Database scoped gates, generation
and Atlas checks, races, 51 tooling and 31 documentation regressions, strict docs
build/site validation and full make verify. Locale handwritten unit coverage is
98.21% core, 99.45% ORM store and 100% migrations; ORM generation is 93.52%.
These are offline results. The committed PostgreSQL integration suite compiles;
real container execution and combined coverage require trusted dev/CI. See the
[Locale handoff](reviews/locale-v1-2026-10-30.md) for exact evidence and limits.

Catalog propagation is explicit per instance; failed refresh retains the prior
snapshot. RBAC checks precede separate business transactions. Machine adapters
must enforce wire/account budgets, and no external adapter is supplied. The
frontend/Controller contracts remain data contracts: no Controller HTTP execution,
CRUD/Grid/form generator, Vue/editor, record-content translation or worker system
was added. The developer manifest sync command does not implement Gomnia CLI.
Stop for owner source review and trusted PostgreSQL validation.

## Locale filesystem and Vue follow-up — 2026-10-30

Explicit filesystem publication now exports all enabled public catalogs to
immutable SHA-256 filenames and atomically commits a revision manifest last.
Application-owned os.Root and cross-process advisory locking confine/serialize
writes; older revisions reject and previous hash files/unrelated content remain.
Service.PublicationSnapshot reuses the existing Publish grant, and the developer
command is `make locale-publish`. No import/lookup/startup writes or store/schema
redesign were added.

At that historical milestone, the now-retired adapter used native catalogs, exact flat keys, message functions
and each message's effective-language CLDR rules. It verifies bounded/hash-addressed
loads before explicit installation and documents browser numeric/ICU limits.
Opt-in ORM DiscoverFields derives private safe-field label inventories with stable
authored overrides; sensitive/write-only fields remain excluded. Existing explicit
metadata mode and persistence/Atlas history stay unchanged.

Scoped/full Go gates, generation/integrity, races, documentation and real Vue I18n
compatibility tests pass. Unit coverage: Locale 98.41%, filesystem 92.22%, ORM
store 99.45%, migrations 100%, ORM generation 93.65%; JS adapter 100% line/function/
branch. A seven-test Node suite compares 50 native Go vectors and actual publication
reloads. PostgreSQL execution/combined coverage and owner review remain required.
See the [follow-up handoff](reviews/locale-filesystem-vue-2026-10-30.md) for APIs,
actual JSON, changed paths, test evidence and remaining platform/deployment limits.


## Controller v1 — 2026-10-30

The explicitly authorized Controller milestone implements direct typed method
registration (`r.GET("/employees", controller.Action(employees.List))`) through
unchanged Router. Shared plain Go Controllers hold injected dependencies; every
request gets a fresh Context. No reflective dispatch/construction, automatic
method exposure, embedded Base, global Controller or second routing system exists.

Injected Renderer implementations support application defaults, derived Controller
scopes, action overrides and explicit response selection. JSON/text are built in;
external CSV/custom streaming renderers implement the public contract. Safe typed
HTTP errors and custom error formats preserve committed responses. Bounded JSON
input and explicit validation use caller-owned DTOs, with no ORM mass assignment.

Immutable authored Controller/action descriptors join existing Locale metadata,
explicit complete sync, review/publication, filesystem JSON and the neutral catalog contract.
Request snapshots and validated enabled-language negotiation provide translation
without HTTP database lookups. Router/Auth/SCS/RBAC guards and current policy keep
their existing ordering and response protections. Metadata never authorizes.

All requested available gates pass: Controller scoped verification and coverage,
explicit Controller race/vet, Router/Auth/Locale scoped verification, focused
component composition and full make verify. Controller is the sole new production
package: 337/350 meaningful statements, 96.29%; no helper/generated exclusions.
Docs pass 32 regressions, strict build, 109-page link/anchor/asset/search validation
and stopped private preview. No production dependencies, ORM artifacts or Atlas
history changed. The [Controller handoff](reviews/controller-v1-2026-10-30.md)
records the API, files, evidence and limitations.

Offline tests use real public components with injected account/policy/catalog test
stores and actual filesystem publication; no PostgreSQL/container execution or
combined database coverage is claimed. Existing trusted dev/CI database gates
remain required for those modules. JSON buffering, explicit DTO/route association
policy and application-owned cancellation/logging/recovery/lifecycle remain
intentional limits. Prior Controller-deferred entries above are historical.
Stop for owner source review. Grid/Admin/CRUD generators, frontend application,
Skeleton and Gomnia CLI remain deferred.


## Controller v1 final source-review hardening — 2026-10-30

Three review findings are addressed without changing Router, Renderer or Locale
contracts. Handler returns original construction errors; MustAction fails fast
at initialization with that error, and Action preserves direct registration as
its convenience alias. Invalid Action calls no longer silently return nil. This
invalid-configuration behavior change is documented; valid registrations retain
their signature. Conflicting selected metadata identities reject setup.

Optional Bindings associates authored Controller/action IDs with exactly one
constructed handler and installs it through BoundAction.Handle on native Router
or groups. Its Finalize validates complete declared route installation, rejects
unrelated same-name handlers/conflicts and returns only native Router's finalized
handler. IDs are never inferred from function names/pointers. Setup recording
requires serialized Router configuration; post-registration mismatches require
rebuilding setup. Semantic mislabeling of a Go method cannot be inferred.
WithMetadata remains request labeling and Descriptor.Routes remains name-only
inspection; neither substitutes for checked bindings. Locale synchronization and
publication keep the existing identifiers and public/private rules.

Default successful no-output actions retain native empty 200. Opt-in immutable
Options.StrictResponse reports ErrMissingResponse through the existing safe error
policy. Status-only, JSON/text/external formats, HEAD, redirects, flush/streaming
and hijacks remain valid; committed errors/cancellation never cause a second
response. Native handlers are unaffected. Actual Auth/SCS/RBAC and Locale workflows
now exercise bound registrations/strict mode where applicable.

All requested scoped/full gates and explicit race/vet pass. Controller is the
single handwritten production package: 479/492 statements, 97.36%; the new binding
paths are fully exercised. Docs pass 32 regressions, strict build, 109-page site
validation and stopped private preview. No new dependencies, Router core changes,
ORM/Atlas work or real database/container execution. See the [hardening handoff](reviews/controller-hardening-2026-10-30.md)
for exact files, commands/results and limitations. Older Controller reports above
retain their historical evidence. Stop for owner source review; Grid/Admin UI,
Gomnia CLI and subsequent modules remain out of scope.


## Grid v1 — 2026-10-31

Grid is explicitly authorized and implemented as an ORM-aware backend table data
and frontend-metadata layer. This supersedes older deferred Grid references above
for this module only; Vue/admin screens, generic CRUD, Skeleton and Gomnia CLI
remain deferred. The immutable public API provides New, Orm[T], Schema, Query,
Options, ExportPage, ApplyTemplate and optional Controller functions. Source
Describe/Fetch plus optional Counter supports custom application repositories.
The shared compiler emits safe runtime inventories/typed decoding/loaded row
projections; Controller adds finalized binding inspection. Existing ORM execution,
Auth/RBAC persistence, Locale publication and migration histories remain intact.

Fresh exact-key field policy, source row restrictions, bounded AST/filter/search,
per-field sorting/default priorities and unique-key pagination protect every table
query. Typed JSON schema and Record.values/actions envelopes support the future
frontend. Explicit bound standard/custom actions have globally disabled, resource
RBAC and request/row/batch availability stages. Safe declared dependencies and
authored reason vocabularies prevent accidental projection/reason disclosure.
Selectors use authorized target Grids and bounded pages. Relations have no nested
row expansion; optional ORM edge predicates require target-authorizing scopes.
Exports remain independent Controller Renderers; templates have no persistence.

The README and seventeen guides are published by the explicit documentation
allowlist with actual deterministic Employee JSON examples. Source-review evidence,
exact verification/coverage and remaining trusted PostgreSQL gates are recorded in
[the Grid handoff](reviews/grid-v1-2026-10-31.md). Owner code review and real
PostgreSQL/Testcontainers execution/combined coverage remain required. Do not
continue to another module automatically.


## Grid v1 final source-review hardening — 2026-10-31

The four reviewed fixes are implemented: request-scoped bulk RBAC, explicit
Controller binding identity, secure dedicated row keys and source-owned technical
ordering separate from user sorting. Existing Grid configuration/query/action,
Locale, export Renderer and template capabilities remain. No new persistence or
ORM type system was added. The type-support matrix records the separate follow-up
requirements. The 48-field proof compares 284 schema / 287 query individual store
calls with one bulk call; PostgreSQL instrumentation is committed but its runtime
results remain a trusted dev/CI gate. See the [hardening handoff](reviews/grid-hardening-2026-10-31.md)
for exact API/compatibility changes, coverage, executed checks and remaining limits.
Stop for owner source review before any other module.


## Frontend-framework independence — 2026-10-31

The previous optional frontend adapter is removed. Core modules now explicitly
require framework-independent HTTP/JSON contracts; no UI framework dependencies,
components, directives, client router/state objects or executable callbacks belong
in them. Locale catalog `format: "gomnium.locale.v1"` is independent of its existing
publication version. The dependency-free `locale/client/locale.mjs` preserves
literal interpolation, source-language fallback plural rules and verified HTTP
publication reloads. Its isolated target is `make locale-client-test` with no npm.
The filesystem publisher's commit, locking, immutable-file and integrity semantics
are retained. Grid/Controller runtime and security semantics are unchanged.

Requested scoped verification, Locale/Grid coverage, Controller verification plus
coverage, ORM/Ent checks, Atlas integrity, full verification and tooling tests pass.
The first full run exhausted /tmp during race compilation; rerunning with workspace
temporary storage and reduced build concurrency passed all checks. Handwritten
unit coverage: Locale 98.41%, filesystem 92.22%, ORM store 99.45%, migrations 100%,
Grid 95.00%, Controller 97.46%. Ten neutral JS tests report 100% line/function/branch
coverage. Documentation sync/check, 33 regressions, strict build, 128-page site
validation and stopped private preview pass. These are offline/runtime results;
container-backed PostgreSQL gates remain for trusted dev/CI. Owner review required.
See the [complete change/removal and verification record](reviews/frontend-independence-2026-10-31.md).


## Native ORM field types and Grid completion — owner review

Native Date/Time/Decimal/Set/JSON values, associated Text/Enum/Password metadata,
generated Ent storage/validation/CHECKs and safe Grid discovery are implemented.
Existing framework migration histories and storage mappings remain intact. Grid
relation selectors use dedicated authorized value/label queries, including hidden
target columns with Read/explicit search permissions; table actions/identity do
not execute. Templates expose safe compatibility codes without rewriting filters.
Existing request-scoped bulk RBAC loading is retained pending trusted PostgreSQL
equivalence/performance evidence for narrower graph loading.

Scoped ORM/Grid/Auth/Controller/Locale verification, race tests, generation/Ent/
Atlas checks, tagged compile/vet and docs gates passed. Unit handwritten coverage:
ORM 99.53%, ORM Ent 100%, generator 93.86%, Grid 93.91%. Actual PostgreSQL tests and
DB benchmarks remain unexecuted for trusted dev/CI. The final full verification passed after intermediate failures in concurrently
introduced Mailer queue ORM tests were resolved outside this task. Only its
existing dependency classification in go.mod was corrected here; no Mailer
implementation was changed.

See the [complete native-types/Grid report](reviews/orm-native-grid-2026-10-31.md)
for APIs, storage/type matrix, JSON, benchmarks, files, exact evidence and limits.
No next module or deployment was started. Stop for owner source review.


## Mailer v1 — implemented; verification and owner review

The final planned outgoing-email core module is implemented with an independent
Mailer instance, a small prepared-MIME Transport contract and explicit SMTP TLS.
The core has no Database/ORM/Scheduler dependency. It supports individual/multiple
To/Cc/Bcc/ReplyTo addresses, sender defaults, MIME alternatives, safe international
names/subjects, immutable escaped templates and bounded byte/authorized-FS
attachments. The complete invoice example covers direct or queued submission.

The optional queue uses generated Gomnium ORM/Ent PostgreSQL persistence and its
own Atlas ledger/history. Explicit ProcessOnce uses SKIP LOCKED, database time,
finite attempts and fenced leases without network work inside transactions.
Rendered MIME and attachments are durable snapshots; terminal transitions erase
live payloads. Safe status, pending/retry cancellation, terminal deletion, hashed
enqueue idempotency, bounded exponential jitter and native slog observations are
implemented. SMTP acceptance is not delivery; uncertainty/crashes can duplicate
submission. There is no automatic background work or mail service/dashboard.

The restricted agent can verify unit/race, generated artifacts, schema snapshots,
license graphs, documentation and tagged compilation. Real PostgreSQL/container
execution and combined integration coverage must run in trusted dev/CI before
acceptance. Final executed commands and percentages are recorded below.
Stop for owner source review; Gomnia CLI, Skeleton and all new modules remain
unauthorized.


Mailer final local verification passed: `make verify MODULE=mailer`,
`make coverage MODULE=mailer`, explicit `go test -race ./mailer/... -count=1`,
`make orm-check`, `make ent-check`, `make atlas-check`, scoped `make verify` for
ORM/Database/Scheduler, and full `make verify` after the final encoding fixes.
`make test-tools` passed 41 verification + 10 coverage regressions. Integration-tagged
race compilation with `-run '^$'` and tagged vet passed; no PostgreSQL container
suite or combined integration coverage was executed. SMTP protocol/TLS fixtures
ran locally without an external email account or sending any external mail.

Final handwritten unit coverage: mailer 212/214 (99.07%), mailer/smtp 89/91
(97.80%), mailer/queue 89/90 (98.89%), mailer/queue/orm 167/169 (98.82%) and
mailer/queue/orm/migrate 5/5 (100%). Authoritative model declarations contain no
handwritten statements. All 21 generated ORM/Ent Go files remain compiled and
instrumented in raw profiles; only standard generated headers exempt them from
the handwritten threshold. No helper exclusion was added for Mailer.

Documentation passed sync/check, 34 regressions, strict Zensical build and
135-page link/anchor/asset/search validation. All five Mailer pages returned HTTP
200 through a temporary private loopback preview, which was stopped. Dependency
license gates passed normal and integration-tagged graphs; upstream go-mail MIT
notice is retained. Scanner limits for assembly/non-Go transitive code remain.
The environment lacks usable Git metadata, so existing source-export discovery
was used; no commit or deployment was attempted. Caches/TMPDIR used ignored,
disk-backed workspace storage. Legacy files and unrelated module APIs were not
changed. Source review and trusted PostgreSQL execution remain required.


## Mailer v1 final improvements — 2026-11-01

The approved architecture is preserved. SendTemplate now shares one operation
deadline across selection, rendering, MIME preparation and transport; shorter
caller deadlines are retained. Rendering remains synchronous, with no detached
or forced-cancel template goroutines. Application methods/functions must be
bounded/cooperative; separate RenderTemplate calls use their caller context.

Queue.Options.MaxPayloadBytes retains a 2 MiB default and now accepts through
32 MiB. ORM Options.MaxPayloadBytes independently applies the same defaults and
ceiling to persistence/claims; configure consistent sufficient worker limits.
Decode first enforces a serialized bound (base64 encoded limit + 1 MiB bounded
metadata headroom), then MIME/envelope bounds. Oversize enqueue returns ErrLimit
before insertion. Store encoding uses a string builder to avoid an additional
full Marshal-result/string copy. Forward 00002_payload_limit.sql widens only the
TEXT payload CHECK to 45 MiB (47,185,920 bytes); initial migration SHA-256 remains
bfdc33a418070835929e356fc5b5e851d88d72aaa8542eb94d1b42def7d3f273.
No entity columns, SQL pool ownership, queue engine or transaction/lease policy changed.

Mailer.Options.MessageIDDomain accepts validated dotted ASCII DNS names,
canonicalized to lowercase, with gomnium.local retained as the empty-option
compatibility fallback. No untrusted From/server-host inference occurs. UUID IDs
are unique per message and durable retries retain the same bytes/Message-ID.
SMTP AuthMechanism defaults to AuthPlain; opt-in AuthLogin uses the existing
pinned library. Both must be advertised and run inside verified TLS, with no
mechanism downgrade, OAuth or new dependency.

Unit tests cover deterministic operation deadlines/cancellation (including a
bounded method that outlasts a deadline), concurrent templated attachments,
domain validation/uniqueness, MIME/base64 thresholds, serialization/retry fidelity,
prewrite/claim bounds, malformed rows and LOGIN negotiation/failure/cancellation.
The private MIME checker is excluded as test support and executed by unit tests.
PostgreSQL scenarios compile for five attachments (PDFs, CSV, Unicode filename and
inline CID), deleted files, restart/retry/acceptance, near-limit payloads, forward
migration of an existing pending job, concurrent larger jobs, corrupt/over-limit
reloads and the 32 MiB configuration. Real execution is still a trusted dev/CI gate.

Passed: make verify MODULE=mailer, make coverage MODULE=mailer, explicit Mailer
race tests, make orm-check, make ent-check, make atlas-check, ORM/Database/Scheduler scoped
verification and full make verify. Tagged race compilation with -run '^$' and
integration-tagged vet passed without executing PostgreSQL tests. Final handwritten
unit coverage: core 236/241 (97.93%), SMTP 101/103 (98.06%), queue 89/90 (98.89%),
ORM store 183/187 (97.86%) and migrations 5/5 (100%). Model declarations have no
handwritten statements; generated code remains in raw profiles.

One-shot queue preparation/hash benchmarks ran for two 128 KiB attachments and
two 3 MiB attachments: about 0.67 ms / 2.26 MB allocated and 17.1 ms / 61.0 MB
allocated respectively on this ARM64 VM. These are local single-iteration
observations with a fake store, not PostgreSQL, peak-RSS or throughput guarantees.
Near-ceiling deployments must budget for multiple MIME/JSON/decode buffers and
bound concurrency; real PostgreSQL resource results remain unverified here.

Documentation sync/check, 34 regressions, strict build and 135-page validation
passed. Existing five-page Mailer navigation is unchanged. Disk-backed workspace
TMPDIR/build caches were used. No Docker, sudo, external email, new module,
commit or deployment was attempted. SMTP acceptance still does not establish
inbox delivery, and at-least-once retries can duplicate submissions. Stop for
owner source review after trusted PostgreSQL execution/combined coverage.


Changed/new files for this hardening:

- Runtime: mailer/mailer.go, mailer/template.go, mailer/smtp/smtp.go,
  mailer/queue/queue.go and mailer/queue/orm/store.go.
- Examples/tests: mailer/example_test.go, new mailer/hardening_test.go,
  mailer/smtp/smtp_test.go, mailer/queue/queue_test.go, new
  mailer/queue/limits_test.go, mailer/queue/orm/store_test.go,
  mailer/queue/orm/schema_test.go, mailer/queue/orm/store_integration_test.go,
  new mailer/queue/orm/limits_test.go, new
  mailer/queue/orm/hardening_integration_test.go, and new private
  mailer/internal/testing/mimecheck/mime.go.
- Generated persistence policy: internal/tooling/mailerorm/main.go,
  mailer/queue/orm/models/schema/models.go,
  mailer/queue/orm/models/ent/migrate/schema.go and
  mailer/queue/orm/migrate/schema.sql. Authoritative model fields are unchanged.
- History: new mailer/queue/orm/migrate/migrations/00002_payload_limit.sql and
  updated atlas.sum in that directory; 00001_mailer.sql is unchanged.
- References: mailer/README.md, mailer/invoice.md, mailer/smtp/README.md,
  mailer/queue/README.md, mailer/queue/orm/README.md, the Mailer section of
  AGENTS.md and this development status record. Existing public pages were
  resynchronized; no new navigation entry or dependency was needed.


## Server v1 — 2026-11-01

Server application bootstrap, private central Config/Koanf configuration, named
infrastructure, instance ownership, explicit lifecycle, native HTTP hosting,
Router/Controller finalization, static/SPA/CORS, explicit public JSON, safe health
checks and colored startup output are implemented. This supersedes historical
Server-deferred statements above for this module only. The Skeleton Application
and Gomnia CLI remain deferred. Stop for owner source review.

The [Server handoff](reviews/server-v1-2026-11-01.md) records actual API/examples,
configuration precedence, initialization/shutdown order, files and exact checks.
Final Server handwritten unit coverage is 796/842 (94.54%). Full and requested
scoped verification passed, including the deadline correction that always initiates
owned Scheduler shutdown after an exhausted HTTP budget. Uncached races include
SIGINT/SIGTERM child processes; tagged PostgreSQL compile/vet passed. Documentation
sync/check, 35 regressions, strict build, 146-page validation and a stopped private
preview passed. The standalone minimal main compiled, served real Controller/public
configuration/readiness requests and exited 0 on SIGTERM. Real PostgreSQL execution is
not claimed: trusted dev/CI must execute the tagged container gate. No Docker,
sudo, migration application, commit or deployment occurred.


## Bold Gomnium startup banner — 2026-11-01

The focused visual update replaces the prior ASCII wordmark with the exact approved
six-row/62-cell Unicode GOMNIUM logo, horizontal truecolor/bright ANSI gradient,
compact and plain fallbacks, terminal width/encoding heuristics and component-row
configuration. A standalone RenderBanner receives safe immutable information;
Server ownership, initialization, finalization and graceful shutdown are unchanged.

Scoped Server/full make verify, uncached race tests and coverage passed. Final
handwritten Server coverage is 947/988 (95.85%). Golden outputs, exact glyph bounds,
ANSI-stripped alignment, all style/color choices, unknown/redirected/CJK/dumb
capabilities, failed startup, actual port 0 allocation, snapshot/concurrent rendering
and secret omission are tested. Docs sync/check, 35 regressions, strict build and
146-page validation passed. No interactive terminal appearance was observed;
font/Unicode/color hints and narrow metadata wrapping remain documented limits.

See [the focused handoff](reviews/server-bold-banner-2026-11-01.md). No other core
module runtime, dependency version or migration changed. PostgreSQL gates are
unchanged and were not run for this presentation-only task. Stop for owner review;
the Skeleton Application remains deferred.


## Custom application banner branding — 2026-11-01

Existing BannerConfig now supports CustomLogo.Text/File/Color and Subtitle;
Options.BannerFS supplies an optional borrowed resource root. Enabled Init reads
one validated confined bounded regular UTF-8 file before infrastructure; subsequent
rendering only uses its immutable snapshot. Default Bold Gomnium remains unchanged.
Custom output ends in a muted Built with Gomnium · gomnium.dev credit, with ASCII
punctuation fallback, wrapping and no network dependency. Responsive application-
name fallbacks preserve the artifact instead of truncating it. Unicode display
width/gradient positions use pinned MIT uniseg v0.4.7, without transitive runtime
modules, a styling engine or mutation of its ambiguous-width setting.

Passed scoped/full make verify, race tests, dependency license gate, Server
coverage 1160/1201 (96.59%), docs sync/check, 35 regressions, strict build and
146-page site validation. File/Go/embed sources, cache-free rendering snapshots,
controls/UTF-8/size/line/cell validation, file errors/symlinks/traversal, narrow/
unknown/plain fallbacks, combining/CJK/emoji gradients, credit styling/deduplication,
disabled output, failure/readiness and concurrency are tested. No other core
runtime, schema, migration or lifecycle behavior changed. No containers, external
SMTP, commit or deployment was run. Interactive font/console appearance remains
unobserved. See [the custom branding handoff](reviews/server-custom-branding-2026-11-01.md).
Stop for owner review; Skeleton/Gomnia CLI remain deferred.


## Server v1 final source-review hardening — 2026-11-01

Start now waits for an explicit accept/commit handshake. Native deadline-capable
listeners complete a bounded expired-deadline probe without external requests;
opaque listeners require one successful real accept. Immediate closed/fatal
listeners cannot publish Running or a ready banner. Recorded runtime Serve
failure removes readiness and initiates cleanup for Start-only applications;
Run/Shutdown retain original serving errors. Owned resources/workers clean once,
borrowed infrastructure remains application-owned, and native graceful HTTP drain
is preserved. Future network health cannot be guaranteed at a startup checkpoint.

Generated banner metadata/fallbacks/credit wrap by grapheme display cells, with
whole ANSI tokens, at widths 4/8/20/40. Below 12 columns the body is a minimal
identity/subtitle/address/state summary. Custom artwork never reflows or truncates;
too-wide art falls back as a whole. Single graphemes wider than a physical terminal
remain indivisible. Framework credit, gradient and NO_COLOR remain intact.

The existing Controller API needs no extension: collect descriptors before one
NewBindings, then let each package call native Bind/Handle on that shared
collection. Executed private package fixtures verify IDs, named routes, duplicate
rejection, Secure guards and finalization boundaries.

Passed make verify MODULE=server/router/controller, make coverage MODULE=server,
go test -race ./server/... -count=1, go vet ./server/... and full make verify.
Handwritten Server coverage: 1294/1348 (95.99%). Handshake race stress passed 20
runs; tagged Server race compile and tagged vet passed without executing tests.
Docs sync/check, 35 regressions, strict build, 146-page validation and private
preview smoke checks passed. The minimal application also compiled.
Real PostgreSQL/Testcontainers integration was not run as restricted agent;
trusted dev/CI execution and owner source review remain outstanding. No unrelated
module/dependency/schema changes, commit, deployment or Skeleton work occurred.
See [the final hardening handoff](reviews/server-final-hardening-2026-11-01.md).
