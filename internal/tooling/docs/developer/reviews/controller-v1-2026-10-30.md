# Controller v1 owner source review — 2026-10-30

Controller v1 is implemented and all requested available verification passes on
Go 1.27.3 linux/arm64. Stop for owner source review. No subsequent module,
frontend, generator, deployment or Git action is authorized by this completion.

## Public API and exact registration

The new package is `github.com/gomnium/gomnium/controller`.

```go
func (c *EmployeeController) List(ctx *controller.Context) error {
    employees, err := c.Service.All(ctx.Request.Context())
    if err != nil { return err }
    return ctx.Render(http.StatusOK, employees)
}

employees := &EmployeeController{Service: employeeService}
if err = r.GET("/employees", controller.Action(employees.List)); err != nil { return err }
if err = r.GET("/employees/{id}", controller.Action(employees.Detail)); err != nil { return err }
if err = r.GET("/employees/export", controller.Action(employees.Export,
    controller.WithRenderer(CSVRenderer{}))); err != nil { return err }
```

Router uses uppercase GET/POST/PUT/PATCH/DELETE/HEAD/OPTIONS. Native HTTP handlers
remain supported. Controller changes no Router code or matcher behavior.

- `Func`: `func(*Context) error`.
- `Action`: returns a directly registerable http.HandlerFunc; invalid configuration
  returns nil, rejected by Router. `Handler` returns detailed configuration errors.
- `New(Options)`: immutable Adapter, with diagnostic Handler and convenient Action.
- `Adapter.With(options...)`: derived optional Controller configuration scope.
- `WithRenderer`, `WithMetadata`: explicit action/scope configuration overrides.
- Context exposes native Writer and Request plus DecodeJSON, Render, RenderWith,
  JSON, Text, NoContent, Redirect, Committed, Metadata, Language, Translate and
  TranslatePlural.
- `Renderer.Render(http.ResponseWriter, *http.Request, int, any) error`:
  interchangeable external implementation contract. JSONRenderer/TextRenderer
  are built in; direct injection needs no global/named registry.
- `HTTPError`: safe authored status/code/message/optional Locale key and private
  Cause. Problem is the safe DTO passed to an independently configured ErrorHandler.
  OnError is the application-owned observation hook; no logger/recovery is created.
- `NewDescriptor(Metadata)`: immutable Controller/action snapshot with Metadata,
  Action, LocalizationDescriptors and explicit Routes associations.

Renderer precedence is application configuration → derived Controller scope →
action override → explicit response selection. ctx.JSON/ctx.Text select their
renderer explicitly, so ctx.Render should be used when configurable selection is
desired. No Accept header silently replaces configuration; applications can return
an explicit 406 under their own negotiation policy.

## Legacy investigation and deliberate differences

Read-only investigation covered legacy Controller/Base, context request/response,
renderer implementations/tests, Router mappings and middleware, Controller/Router
reference Markdown, and uses by legacy Auth, Locale and Grid renderers. The
requested directory-style local docs paths are actual `controller.md`/`router.md`
files here. Both supplied public historical pages were attempted with browsing
but unavailable; complete local sources supplied the implementation evidence.

Gofer initialized a shared Base, extracted method names using runtime.FuncForPC,
then reflected a fresh zero-valued Controller and MethodByName per request. This
lost injected receiver dependencies, coupled dispatch to runtime names and let
mapping errors reach HTTP execution. Gomnium directly invokes a typed bound
method on the original dependency-injected receiver. It neither copies arbitrary
structs nor constructs Controllers reflectively. Reflection only rejects typed-nil
injected interface values. There is no mandatory Base, implicit endpoint exposure,
string method lookup or Controller route registry.

Request/response convenience, direct methods, explicit redirects and interchangeable
renderers survive. Mutable result maps, automatic render-after-action, broad
parameter wrappers, implicit session/JWT access, globals and raw-error output do
not. Metadata identities are authored; translations return explicit errors instead
of hiding failures. No Grid renderer internals or Auth/Locale CRUD Controllers were
ported.

## Lifecycle, requests and responses

Controllers and their shared dependencies must support concurrent access. A fresh
Context holds all request-local response/error/locale state; it is neither pooled
nor retained. Native Request.Context, PathValue, URL.Query and Header stay intact.
Applications construct and own all services, pools, sessions, loggers and shutdown.

DecodeJSON reads at most the configured limit (1 MiB default), accepts JSON and
application/*+json with UTF-8, rejects unsupported content encoding, empty/null
bodies, malformed input, unknown fields when configured and trailing values.
Failures map to safe 400/413/415; programmer destination errors remain private 500.
Validator runs after complete successful decoding; explicit HTTPError permits 422
business failures. Decode into deliberate DTOs, discard partial values on error,
and pass only allowed fields into persistence. No ORM binding/mass assignment is
implemented. Native server deadlines govern blocking input reads.

JSON buffers encoding before commitment, emits native escaped JSON plus newline,
and adds no success envelope. Text accepts strings. Custom renderers may stream
without a second output buffer. Native optional writer interfaces remain supported
through the already-present httpsnoop dependency. Tracked writes include
ReaderFrom, StringWriter, flush and successful hijack. Helpers reject duplicate
responses; HEAD and 204/205/304 bodies are suppressed. Explicit statuses and
redirect policy stay application-owned.

Safe errors include stable codes; unexpected errors contain no raw causes.
ErrorHandler customizes error format independently of success format. Errors
retain security headers and set no-store; stale uncommitted representation headers
are cleared. A failed custom error formatter falls back once to safe JSON only
before commitment. Transport/custom renderer failures after commitment are observed,
never overwritten; partial output can remain incomplete. Cancellation prevents a
new response. Panics propagate to existing application recovery.

## Locale metadata and frontend

NewDescriptor validates/copied authored IDs and labels; all inspection returns
owned copies. It emits the existing locale.Descriptor contract with Origin
locale.Controller and Owner equal to Controller ID. Registration uses the same
locale.Metadata, with atomic duplicate rejection and no I/O. Synchronization is
an explicit privileged complete-manifest operation, not route registration.

For ID `employees`, generated keys are:

```text
controllers.employees.title
controllers.employees.subtitle
controllers.employees.description
controllers.employees.menu
controllers.employees.help
controllers.employees.actions.list
controllers.employees.actions.list.help
```

Optional empty text is omitted. Title/action label are required. Public/External
are explicit; action labels require both Controller and action eligibility flags.
Metadata/route inspection remains private to trusted application use, without a
new public endpoint. Routes resolves exact fully prefixed authored Router names;
applications must keep those associations aligned with actual function registration.

Injected Translator snapshots are pinned per request; enabled-language negotiation
is bounded and validated. A custom selector must return an exact canonical enabled
tag. No Locale DB access occurs during action execution. TranslatePlural reuses
native Locale CLDR/scalar semantics and requires explicit Count placeholder data.
Unconfigured/missing/invalid translations return errors; a failing error MessageKey
produces safe 500 and observer events.

The tests execute real Locale Service sync/edit/review/publish and actual filesystem
Publisher output. Public source/current published Controller messages appear in
existing immutable catalog JSON with effective-language metadata; private actions
remain excluded. The unchanged Vue adapter consumes that exact contract. Catalog
propagation, Vary/cache policy and filesystem lifecycle remain application-owned.
No frontend code, Locale persistence model or migration was changed.

## Auth/RBAC and Router behavior

Real Auth Service, authentication adapter, SCS manager, Router guard, RBAC Authorizer
and route middleware compose before actions. Tests prove Public access, Secure
authorization, missing Principals, disabled accounts, RBAC denial/revocation in an
existing browser session, forged-header rejection and metadata's lack of authority.
Authentication.From remains the trusted Principal API; no session permissions are
cached. Existing no-store/no-referrer and SCS Origin checks survive unchanged.

Other real Router composition tests cover multiple methods at one path, multiple
Controllers, concurrent requests, nested groups/middleware order, PathValue,
HEAD/ordinary OPTIONS/405/Allow, duplicate/frozen routes, CORS preflights, static
files, native redirects and matched-404 versus SPA fallback.

## Files created and changed

Created production:

- controller/controller.go — typed actions, immutable configuration and validation.
- controller/context.go — request ownership, writer tracking and response helpers.
- controller/decode.go — bounded JSON decoding and explicit Validator hook.
- controller/render.go — Renderer contract and JSON/text implementations.
- controller/errors.go — safe typed errors, formatting and observation.
- controller/locale.go — negotiated/pinned request translation.
- controller/metadata.go — immutable descriptors and explicit Router associations.

Created tests/examples: controller/controller_test.go, render_test.go,
integration_test.go and example_test.go. All tests are external-package tests and
use only public APIs; they include a custom external renderer.

Created documentation: controller/README.md plus getting-started.md, actions.md,
router.md, requests-responses.md, errors.md, renderers.md, locale.md, metadata.md
and migration.md. The renderer guide includes a complete custom CSV example.

Updated AGENTS.md, root README.md, internal/tooling/docs/developer/status.md,
internal/tooling/docs/docs.py and test_docs.py, three authored public overview
pages (docs/src/index.md, concepts/index.md, frontend/index.md), and generated
Zensical navigation/pages/manifest under docs/zensical.toml and docs/src/modules/.
This private handoff records the completed milestone. Private fixtures/reports
are excluded from public publication. Ignored verification artifacts are under
internal/reports/controller-v1 and the standard scoped coverage directory.

Router/Auth/RBAC/Locale/Registry/ORM/Database production, go.mod/go.sum, Atlas
history and legacy sources were not modified. No runtime dependency was added.
Git metadata is inaccessible to this agent; verification used the tooling's
existing source-export discovery. No Git configuration/history action occurred.

## Executed verification

All commands below completed successfully (initial development failures were
corrected before these final results). Writable temporary Go caches were used
because the default cache/module paths were read-only. No permissions changed.

```sh
make verify MODULE=controller
make coverage MODULE=controller
go test -race ./controller/...
go vet ./controller/...
make verify MODULE=router
make verify MODULE=auth
make verify MODULE=locale
go test ./controller/... -run 'Test(Metadata|Locale|Security|Middleware|Direct)' -count=1 -v
make verify
python3 -B internal/tooling/docs/docs.py sync
python3 -B internal/tooling/docs/docs.py check
python3 -B internal/tooling/docs/docs.py test
python3 -B internal/tooling/docs/docs.py build
python3 -B internal/tooling/docs/docs.py check-site
python3 -B internal/tooling/docs/docs.py serve
```

The preview bound only 127.0.0.1:8000. HTTP smoke requests returned 200 for the
Controller overview, renderers and Locale pages. The server was stopped and a
socket check confirmed no listener remained.

| Handwritten production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| controller | 337 / 350 | 96.29% |

Controller has no generated/helper production package exclusions. Coverage runs
all selected external tests; composition tests run without the integration build
tag. The Make coverage result is **unit/offline**, not PostgreSQL combined coverage.
The full gate passed formatting, read-only tidy/vet, unit tests, races, default and
integration-tagged dependency license graphs, and build. Docs passed 32 regressions,
strict Zensical build and validation of 109 HTML pages/links/anchors/assets/search.
Exact command logs are retained in ignored internal/reports/controller-v1/;
standard raw/HTML scoped coverage remains under internal/reports/coverage/ and
internal/reports/coverage-controller.out / .html.

## Limitations and owner actions

- Review source/API before accepting the module. No subsequent implementation is
  started. Grid/Admin, automatic CRUD, templates, content-negotiation engines,
  Skeleton and Gomnia CLI remain out of scope.
- JSON buffers response data. Large output should use a custom streaming renderer;
  action/dependency concurrency and input field policy remain application-owned.
- Bound methods can hide nil receivers. Caller construction is responsible; nil
  action functions/typed-nil renderer dependencies are rejected without invocation.
- Native writer unwrapping bypasses tracking; outer middleware must not commit and
  then call an action. Post-commit errors cannot replace output and do not trigger
  a new recovery or automatic connection abortion.
- Metadata is descriptive, with explicit authored route-name association. It is not
  permission, public discovery, field enforcement or a generated UI schema.
- No PostgreSQL/Testcontainers tests were run or needed for Controller. Real services
  were tested with injected offline stores and actual filesystem publication.
  Existing Auth/RBAC/Locale/Database/ORM trusted dev/CI database gates remain
  unchanged; these results do not certify live database security/concurrency.
- No Docker, sudo, permission changes, migrations, publishing, commit or push occurred.
