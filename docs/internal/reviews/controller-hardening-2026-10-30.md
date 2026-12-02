# Controller v1 final hardening — 2026-10-30

All three owner-review findings are addressed. All requested available Go gates
and the separate documentation gates pass. Stop for owner source review. The
approved Controller architecture, native Router, Renderer contract, Locale
identifiers and Auth/RBAC boundaries remain intact.

## Final action construction API

```go
controller.Handler(fn, options...)    // (http.HandlerFunc, error): checked setup
controller.MustAction(fn, options...) // http.HandlerFunc: panic with original error
controller.Action(fn, options...)     // initialization-time alias for MustAction
```

Each form is also available on an explicitly configured Adapter. Valid direct
registrations retain their existing signature and syntax:

```go
if err := r.GET("/employees", controller.Action(employees.List)); err != nil {
    return err
}
```

Checked construction is appropriate in setup functions returning errors:

```go
h, err := controller.Handler(employees.List, controller.WithRenderer(renderer))
if err != nil { return err }
if err = r.GET("/employees", h); err != nil { return err }
```

No constructor silently discards configuration errors. Handler returns the actual
cause from application options; MustAction/Action panic with that error at
construction, before Router registration. Built-in invalid configurations wrap
ErrConfiguration and name the invalid field/condition. Nil actions, invalid and
typed-nil renderers, nil options and conflicting selected metadata identities fail
here. Errors remain usable with errors.Is/errors.As. Custom options cannot mutate
an already selected descriptor/action identity to another valid identity.

The compatibility change is deliberately limited: an invalid Action previously
returned nil and lost its cause; it now panics during initialization. Construct
conveniences before serving requests. Valid construction introduces no request-time
configuration panic, runtime 500 placeholder or reflection-based invocation. A nil
receiver captured by a nonnil bound method remains an application construction
limitation. Renderer override precedence remains unchanged.

## Explicit validated metadata binding

New optional setup APIs:

```go
controller.NewBindings(r, descriptors...) // (*Bindings, error)
app.NewBindings(r, descriptors...)        // same, using injected Adapter options
bindings.Bind(controllerID, actionID, fn, options...) // (*BoundAction, error)
bound.Handle(group, method, path, routeOptions)       // error; nil group = root
bindings.Finalize()                                  // (http.Handler, error)
```

Example (descriptor declares the fully prefixed name `api.v1.employees.list`):

```go
bindings, err := app.NewBindings(r, employeesDescriptor)
if err != nil { return err }
list, err := bindings.Bind("employees", "list", employees.List)
if err != nil { return err }
if err = list.Handle(v1, http.MethodGet, "/employees", router.RouteOptions{
    Name: "employees.list",
    Middleware: []router.Middleware{permissions.Require("employees:read")},
}); err != nil { return err }
handler, err := bindings.Finalize()
if err != nil { return err }
```

Bind constructs exactly one handler for the authored Controller/action pair.
Handle installs that handler itself through native Router/Group.Handle; it accepts
no separate function that could accidentally disagree with the binding. One bound
action can be explicitly registered on several declared method/path/name pairs.
The collection owns no matcher, request dispatcher, global registry or dependency
lifecycle. Ordinary direct Action routes remain fully supported.

Validation detects duplicate Controller IDs, duplicate action bindings, conflicting
route-name declarations, missing native routes, incomplete bindings and a binding
installed under another action's route name. Existing unrelated handlers with
matching names are insufficient. Descriptor validation still detects duplicate
action IDs. Finalize requires every executable declared route to have an installation
record from its bound action before calling native Router.Finalize. Missing routes
preserve Router.ErrNotFound; inconsistent associations wrap ErrConfiguration.
No handler is returned on validation/compilation failure. Application option callbacks
run outside the setup lock and state is rechecked before a binding is published.

The existing public Router API exposes appended route snapshots, not handler
identity or group ownership. Configure Router serially while binding registration
records the newly appended resolved native route. A group from another Router or
an unexpected append count rejects setup. Post-registration mismatches leave a
stored failure that blocks further registration/finalization; Router cannot remove
the already added route, so rebuild that setup. Missing registrations and native
compilation errors permit correction/retry. Application middleware compilation
panics propagate and restore setup state without adding a recovery mechanism.

Successful finalization freezes Bind/Handle with ErrFinalized and returns the
stored native handler on subsequent Finalize calls. Calls while native compilation
is in progress also return ErrFinalized. There are no per-request binding lookups,
route scans or locks. Serve only the Bindings.Finalize result when relying on the
validation contract. Use one collection for the Router's executable descriptor
manifest; unrelated native routes can coexist.

This validates explicit installation, **not semantic interpretation of Go code**.
`Bind("employees", "delete", employees.List)` is an authored mislabel that cannot
be inferred or rejected by examining method semantics. No Go function name,
reflection or function pointer derives persistent identity. Trusted middleware
retains its normal ability to change execution. Arbitrary external handlers are
not introspected or certified.

For compatibility, WithMetadata attaches request labels only, and Descriptor.Routes
is name-only inspection. Neither substitutes for checked bindings. Metadata-only
Locale definitions remain supported without executable registration. Locale keys,
source labels, public/private publication eligibility and complete-manifest Sync
remain unchanged. Actual Locale sync/review/publication/filesystem tests now start
from descriptors whose executable registrations have passed binding validation.

## Missing-response behavior

Default behavior is unchanged: an action returning nil without output leaves
native HTTP's implicit empty 200. Documentation encourages explicit Render, JSON,
Text or NoContent. Separately registered native handlers are unaffected.

`Options.StrictResponse` is an opt-in immutable Adapter configuration. When an
action returns nil without tracked final-header/output commitment, it reports
ErrMissingResponse through OnError and the existing safe ErrorHandler (generic
500 by default). This catches a custom renderer returning nil without writing,
even though its Render call otherwise completed. Merely assigning headers does
not commit a response. Applications can customize the safe error format as before.

Final WriteHeader, NoContent, JSON/text/external formats, HEAD, bodyless statuses,
redirects, streaming writes, flushes and successful hijacking count as commitment.
Cancellation does not become a missing response. Actual action errors retain the
original error policy; committed errors are observed without a second response.
No additional request state machine or recovery layer was introduced.

## Renderer and security compatibility

Renderer.Render has exactly its existing signature. JSON/text implementations,
application defaults, derived Controller scopes, action overrides and explicit
RenderWith are unchanged. External-package CSV tests exercise configured/explicit
rendering and the binding/strict paths. Native writer capabilities and streaming
continue through existing Context tracking; no additional response wrapper or
renderer registry was added.

The real Auth/SCS/RBAC integration test now uses bound registrations and strict
mode for applicable protected actions. Missing Principals, disabled accounts,
current-policy denial/revocation, forged headers, Public/Secure inheritance and
no-store/no-referrer behavior still pass. Binding metadata grants no authority.
Router core, Locale runtime and Auth/RBAC production code were not changed.
No ORM, Atlas, database or dependency changes were needed.

## Exact changed source files

Production (one new file, two changed files):

- `controller/bindings.go` — new explicit installation/validation helper.
- `controller/controller.go` — checked/fail-fast construction, diagnostics,
  immutable selected identities and optional strict completion.
- `controller/metadata.go` — GoDoc distinguishing inspection from binding validation.

Tests/examples:

- `controller/bindings_test.go` — new binding setup/finalization/immutability tests.
- `controller/hardening_test.go` — new construction/completion/renderer tests.
- `controller/controller_test.go` — update the former silent-nil expectations.
- `controller/integration_test.go` — checked binding in Locale and Auth/RBAC flows.
- `controller/example_test.go` — compile-checked runnable binding example.

Canonical Controller documentation:

- `controller/README.md`
- `controller/getting-started.md`
- `controller/actions.md`
- `controller/router.md`
- `controller/requests-responses.md`
- `controller/errors.md`
- `controller/renderers.md`
- `controller/locale.md`
- `controller/metadata.md`
- `controller/migration.md`

Synchronized public documentation:

- `docs/src/modules/controller/index.md`
- `docs/src/modules/controller/getting-started.md`
- `docs/src/modules/controller/actions.md`
- `docs/src/modules/controller/router.md`
- `docs/src/modules/controller/requests-responses.md`
- `docs/src/modules/controller/errors.md`
- `docs/src/modules/controller/renderers.md`
- `docs/src/modules/controller/locale.md`
- `docs/src/modules/controller/metadata.md`
- `docs/src/modules/controller/migration.md`
- `docs/src/modules/manifest.json`

Architecture/status/handoff:

- `AGENTS.md`
- `internal/tooling/docs/developer/status.md`
- `internal/tooling/docs/developer/reviews/controller-hardening-2026-10-30.md`

The existing publication allowlist/navigation was sufficient; no new guides or
private fixtures were published. Generated site, logs and coverage are ignored
validation artifacts. Git metadata is inaccessible to this agent; this inventory
records the explicit authored writes and deterministic documentation regeneration.
Legacy source and historical completion reports remain unchanged. No Git action,
permission change or deployment occurred.

## Verification actually executed

All required commands completed successfully on Go 1.27.3 linux/arm64:

```sh
make verify MODULE=controller
make coverage MODULE=controller
go test -race ./controller/... -count=1
go vet ./controller/...
make verify MODULE=router
make verify MODULE=locale
make verify MODULE=auth
make verify
```

The final Controller/full gates were rerun after the final callback-lock hardening.
Scoped verification covers formatting, vet, unit tests, races, default/integration
license dependency graphs and build under the existing root tooling. Full
verification also checks the shared manifest with read-only tidy validation.
Writable temporary Go caches were used because default cache paths are read-only;
no downloaded source or permissions were altered to bypass checks.

| Handwritten production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| controller | 479 / 492 | 97.36% |

The new bindings.go paths each have 100% statement coverage. Controller is the
only handwritten production package; no generated/helper exclusions were added.
Tests check observable invalid setups, real registration/HTTP behavior, concurrent
request isolation and errors, setup callback reentrancy, freezing/retry after
native errors or middleware panic, and renderer/Locale/security integration.
Coverage is unit/offline coverage, not a PostgreSQL combined integration claim.

Documentation commands also passed:

```sh
python3 -B internal/tooling/docs/docs.py sync
python3 -B internal/tooling/docs/docs.py check
python3 -B internal/tooling/docs/docs.py test
python3 -B internal/tooling/docs/docs.py build
python3 -B internal/tooling/docs/docs.py check-site
python3 -B internal/tooling/docs/docs.py serve
```

Results: 32 regression tests; strict build without issues; validation of 109 HTML
pages, links, anchors, assets and search. Private preview smoke requests returned
200 with the expected MustAction/Bindings/StrictResponse documentation. The preview
was stopped and a socket check confirmed no listener on 127.0.0.1:8000 remained.
Logs are retained under ignored `internal/reports/controller-hardening/`. Standard
scoped coverage is `internal/reports/coverage-controller.out` / `.html` with detailed
evidence under `internal/reports/coverage/modules/controller/`.

## Remaining limits and review boundary

- Action is retained as a documented initialization-time panicking alias; checked
  setup must use Handler. Hidden nil receivers remain undetectable without execution.
- Strict mode is opt-in; default empty 200 remains intentional native behavior.
  Renderers returning nil without output must commit a status to satisfy strict mode.
- Binding recording requires serialized Router configuration and serving only the
  validated finalization result. Post-registration mismatches require rebuilding
  setup. Name-only inspection cannot audit arbitrary handlers or semantic labels.
- Controllers/dependencies remain application-owned and concurrency-safe by contract.
  Existing native writer unwrapping and post-commit error limits remain unchanged.
- No PostgreSQL/Testcontainers execution was needed or performed for this task.
  Real public components were composed with injected offline stores and actual
  filesystem publication. Existing trusted dev/CI database gates remain unchanged.
- Stop for owner source review. No Grid, Admin UI, Gomnia CLI, Skeleton, frontend
  generator or subsequent module was started.
