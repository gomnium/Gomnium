# Controller

`github.com/gomnium/gomnium/controller` adapts typed application actions to native
HTTP handlers. Plain Go Controller structs hold shared injected dependencies;
each request receives its own `*controller.Context`. Router continues to own all
matching, middleware, security and finalization.

```go
employees := &EmployeeController{Service: employeeService}
r, err := router.New("stdlib", stdlib.Options{})
if err != nil { return err }
if err = r.GET("/employees", controller.Action(employees.List)); err != nil { return err }
if err = r.GET("/employees/{id}", controller.Action(employees.Detail)); err != nil { return err }
handler, err := r.Finalize()
```

Actions have the exact signature `func(*controller.Context) error`. They call
`ctx.JSON(status, value)`, `ctx.Text(status, text)`, `ctx.Render(status, value)`,
`ctx.NoContent(status)` or `ctx.Redirect(status, target)`. Return errors for the
central safe error handler. Use native `ctx.Writer` for specialized HTTP work.
Nothing is exposed automatically; no embedding or Controller registration is needed.
See the [complete example](#controller-getting-started).

## Action and Handler

`Handler(fn, options...)` returns `(http.HandlerFunc, error)` for checked setup.
It preserves the actual configuration cause, including errors from application
options. Built-in failures wrap ErrConfiguration and identify the invalid field.

```go
h, err := controller.Handler(employees.List, controller.WithRenderer(renderer))
if err != nil { return err }
if err = r.GET("/employees", h); err != nil { return err }
```

`MustAction(fn, options...)` returns a handler or **panics immediately with that
construction error**. `Action` is its initialization-time convenience alias,
preserving `r.GET("/employees", controller.Action(employees.List))`. Construct
these handlers during setup, before serving requests. They never silently return
nil or replace invalid configuration with an HTTP 500 handler. The returned
handler introduces no configuration panic during ordinary requests.

**Compatibility correction:** Action previously discarded errors and returned nil;
invalid construction now panics at setup. Use Handler when errors must be returned,
or MustAction to emphasize intentional fail-fast construction. Nil receivers hidden
inside nonnil bound methods still cannot be detected. Conflicting selected metadata
identities are rejected; renderer overrides retain their documented precedence.
There is no panic recovery in Controller; applications may use Router.Recovery.

## New, With and renderer precedence

`New(Options)` creates an immutable application configuration Adapter.
`adapter.With(options...)` derives a Controller configuration; both adapters have
`Action` and diagnostic `Handler` methods. No dependencies are created or closed.

```go
app, err := controller.New(controller.Options{Renderer: controller.JSONRenderer{}})
if err != nil { return err }
controllerScope, err := app.With(controller.WithRenderer(controller.TextRenderer{}))
if err != nil { return err }
h, err := controllerScope.Handler(employees.Export,
    controller.WithRenderer(CSVRenderer{}))
```

Renderer precedence is application → Controller scope → action override → explicit
`ctx.RenderWith(renderer, status, value)`. `ctx.JSON` and `ctx.Text` select their
built-in renderer explicitly, so use `ctx.Render` when overrides should apply.
Renderer implementations are injected directly; no renderer registry/global is needed.
See [renderers and a complete CSV implementation](#extensible-controller-renderers).

## Validated action metadata

For executable metadata, use the opt-in binding contract:

```go
bindings, err := controller.NewBindings(r, descriptor)
if err != nil { return err }
list, err := bindings.Bind("employees", "list", employees.List)
if err != nil { return err }
if err = list.Handle(nil, http.MethodGet, "/employees", router.RouteOptions{
    Name: "employees.list",
}); err != nil { return err }
handler, err := bindings.Finalize()
```

A nil group selects the Router root; pass an existing group for inherited policy.
The descriptor declares fully prefixed route names. Handle installs the bound
handler itself; Finalize rejects matching names installed through unrelated
handlers, incomplete bindings and conflicting associations before returning the
native Router handler. `adapter.NewBindings` uses injected renderer/Locale/strict
configuration. No method becomes a route automatically.

Configure the Router serially during binding registration and serve only the
Bindings.Finalize result. A post-registration mismatch requires rebuilding setup,
since Router has no route-removal API. The original Descriptor.Routes is name-only
inspection; WithMetadata attaches request metadata only. Neither verifies which
handler was installed. See [metadata](#controller-metadata-and-grid-bindings) for complete semantics and limits.

## Response completion

Returning nil without output preserves native empty HTTP 200 by default. Prefer
explicit Render/JSON/Text/NoContent. Opt in with `Options{StrictResponse: true}` to
report ErrMissingResponse through OnError and the existing safe error handler
when an action succeeds without committing final headers or output. This also
catches custom renderers that return nil without writing. Status-only responses,
HEAD, redirects, streaming/flushes and successful hijacks count as commitment.
Already committed errors are never rewritten. Native handlers registered separately
are unaffected. See [request/response semantics](#request-decoding-and-responses).

## Options

| Field | Default | Contract |
| --- | --- | --- |
| `Renderer` | `JSONRenderer{}` | Shared Renderer; typed nil rejected |
| `MaxBodyBytes` | 1 MiB | Positive bounded DecodeJSON read limit; negative rejected |
| `RejectUnknownFields` | false | Reject unknown JSON object fields when true |
| `StrictResponse` | false | Report successful actions without committed output through the safe error policy |
| `Validator` | nil | Explicit post-decode `func(context.Context, any) error` |
| `Locale` | nil | Injected initialized `*locale.Translator`; no DB calls |
| `Language` | `NegotiateLanguage` with Locale | Return one enabled canonical snapshot tag |
| `ErrorHandler` | Safe JSON Problem | Customize error format independently of success renderer |
| `OnError` | nil | Application observer for original errors, including partial responses |
| `Descriptor`, `ActionID` | absent | Optional immutable descriptor/authored action pair |

All injected functions and shared dependencies must support concurrency. Context,
Writer and decoded DTOs belong to one request; never retain them on a Controller.
No pools, sessions, caches, catalogs, loggers or workers are automatically created.

## Guides

- [Getting started](#controller-getting-started)
- [Defining actions and request ownership](#defining-controller-actions)
- [Router registration, Auth and RBAC](#controller-router-registration-and-security)
- [Request decoding and responses](#request-decoding-and-responses)
- [Error handling](#controller-error-handling)
- [Extensible renderers](#extensible-controller-renderers)
- [Locale integration](#controller-locale-integration)
- [Metadata and future Grid integration](#controller-metadata-and-grid-bindings)
- [Migration from Gofer](#migrating-gofer-controllers)

## Current limits

JSON encoding buffers the whole response; custom renderers may stream. Input is
bounded, but decoding is not transactional: discard partially decoded DTOs after
failure. Accept negotiation is application policy and does not change configured
renderers. No templates, generated CRUD, metadata HTTP endpoint, ORM binding,
permission grants, Grid or frontend is supplied. Post-commit failures are observed
without rewriting or automatically aborting the response. Recovery, logging,
request deadlines and dependency lifetimes remain application-owned.


## Detailed reference

- [Controller getting started](#controller-getting-started)
- [Defining Controller actions](#defining-controller-actions)
- [Controller Router registration and security](#controller-router-registration-and-security)
- [Request decoding and responses](#request-decoding-and-responses)
- [Controller error handling](#controller-error-handling)
- [Extensible Controller renderers](#extensible-controller-renderers)
- [Controller Locale integration](#controller-locale-integration)
- [Controller metadata and Grid bindings](#controller-metadata-and-grid-bindings)
- [Migrating Gofer Controllers](#migrating-gofer-controllers)

## Controller getting started

A Controller is a plain dependency-injected struct. This complete HTTP handler
construction uses the actual Router API and is compile-checked in `example_test.go`.
Applications supply an EmployeeService and explicitly start their HTTP server.
Action is an initialization-time convenience that panics with the original
construction error; MustAction is its explicitly named equivalent. Use Handler
when setup should return configuration errors instead.

```go
package application

import (
    "context"
    "net/http"

    "github.com/gomnium/gomnium/controller"
    "github.com/gomnium/gomnium/router"
    "github.com/gomnium/gomnium/router/stdlib"
)

type Employee struct {
    ID   string `json:"id"`
    Name string `json:"name"`
}

type EmployeeService interface {
    All(context.Context) ([]Employee, error)
    Find(context.Context, string) (Employee, error)
}

type EmployeeController struct { Service EmployeeService }

func (c *EmployeeController) List(ctx *controller.Context) error {
    employees, err := c.Service.All(ctx.Request.Context())
    if err != nil { return err }
    return ctx.Render(http.StatusOK, employees)
}

func (c *EmployeeController) Detail(ctx *controller.Context) error {
    employee, err := c.Service.Find(ctx.Request.Context(), ctx.Request.PathValue("id"))
    if err != nil { return err }
    return ctx.JSON(http.StatusOK, employee)
}

func NewHTTP(service EmployeeService) (http.Handler, error) {
    employees := &EmployeeController{Service: service}
    r, err := router.New("stdlib", stdlib.Options{})
    if err != nil { return nil, err }
    if err = r.GET("/employees", controller.Action(employees.List)); err != nil { return nil, err }
    if err = r.GET("/employees/{id}", controller.Action(employees.Detail)); err != nil { return nil, err }
    return r.Finalize()
}
```

These routes are explicitly application-chosen Public routes. Add
[Auth and RBAC](#controller-router-registration-and-security) for protected data. Translate application not-found or
conflict conditions into safe [HTTPError](#controller-error-handling) values; unexpected service
errors become generic 500 responses.

`Render` uses the selected renderer, JSON by default. `JSON` fixes this individual
response's format. No success envelope is added. Native net/http handlers coexist
on the same Router. Applications own services, shutdown and concurrency safety.

For checked setup, construct before registering:

```go
list, err := controller.Handler(employees.List)
if err != nil { return nil, err }
if err = r.GET("/employees", list); err != nil { return nil, err }
```

Use [Bindings](#controller-metadata-and-grid-bindings) for validated Controller/action route descriptors.
Optional `Options{StrictResponse: true}` diagnoses actions that return nil without
committing a response; the default retains native empty-200 behavior.

## Defining Controller actions

An action is `controller.Func`, with signature `func(*controller.Context) error`.
A bound method captures the original receiver and its injected dependencies:

```go
func (c *EmployeeController) Detail(ctx *controller.Context) error {
    id := ctx.Request.PathValue("id")
    employee, err := c.Service.Find(ctx.Request.Context(), id)
    if err != nil { return err }
    return ctx.JSON(http.StatusOK, employee)
}
```

There is one Context per request and no per-request Controller copy. The shared
Controller must not store requests, response data, principals, locales or errors.
Use local variables; protect any intentionally shared mutable service state.
Never retain Context or use its writer concurrently. For request-local helper
objects, construct them in the action or in explicit native middleware.

The native request supplies cancellation (`Request.Context()`), path parameters
(`PathValue`), queries (`URL.Query`) and headers (`Header`). Controller adds only
decoding, rendering, safe errors, translations and optional authored metadata.
No alternative general-purpose context API is introduced.

Return helper errors. Returning nil without writing leaves native HTTP's implicit
empty 200 response by default. Prefer explicit Render/JSON/Text/NoContent so an
omitted response is visible in source. With `Options{StrictResponse: true}`, an
action that returns nil without committing output instead reports ErrMissingResponse
through OnError and the existing safe error handler (generic 500 by default).
Headers staged with Header().Set alone do not commit. A renderer returning nil
without writing also fails strict mode, even though Render completed its call.
Final status headers, writes, flushes and successful hijacks count as responses;
HEAD and bodyless statuses remain valid. Cancellation doesn't become a missing
response, and ordinary action errors retain their original handling.
A successful response must have an explicit chosen status with Controller helpers. Returning an error after a committed response reports
it through OnError and does not replace that response. Panics propagate to the
application's recovery middleware or net/http.

Only methods explicitly passed to Router are endpoints. Stable metadata IDs are
authored separately from Go method names; renaming a method changes no persistent
translation identity. No reflection invokes or constructs Controllers. Reflection
is used only to reject typed-nil injected interface dependencies.

### Checked and initialization-time construction

Use `Handler(method, options...)` to return configuration errors during setup.
Use `MustAction` for explicit initialization-time fail-fast construction; Action
is the same convenience behavior with the original direct registration syntax.
Both panic with the actual error on invalid configuration during construction,
never return silent nil and add no request-time configuration failure handler.
Construct all actions before serving requests. For stable, validated route
associations use [Bindings](#controller-metadata-and-grid-bindings); WithMetadata alone attaches request state.

## Controller Router registration and security

Use the existing uppercase Router helpers:

```go
if err = r.GET("/employees", controller.Action(employees.List)); err != nil { return err }
if err = r.POST("/employees", controller.Action(employees.Create)); err != nil { return err }
if err = r.PATCH("/employees/{id}", controller.Action(employees.Update)); err != nil { return err }
if err = r.DELETE("/employees/{id}", controller.Action(employees.Delete)); err != nil { return err }
```

GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS and Handle accept the same native
http.Handler contract. Several actions on one Controller and different Controllers
can share a Router. There is no Controller route inventory, second matcher or
implicit exposure of exported methods. Duplicate routes and atomic Finalize remain
Router behavior. Use Handler instead of Action for detailed adapter configuration
errors. Action is the initialization-time alias of MustAction: invalid construction
panics immediately with the actual Controller error. Handler returns the error
for checked setup. Neither convenience silently passes nil to Router.

### Auth and RBAC

This function uses preconstructed application-owned Auth services and sessions;
its equivalent is compile-checked in `example_test.go`:

```go
func protectedEmployees(
    service *auth.Service,
    sessions *session.Manager,
    authorizer *rbac.Authorizer,
    employees *EmployeeController,
) (http.Handler, error) {
    aa, err := authentication.New(service, sessions)
    if err != nil { return nil, err }
    permissions, err := authorization.New(authorizer)
    if err != nil { return nil, err }
    r, err := router.New("stdlib", stdlib.Options{})
    if err != nil { return nil, err }
    if err = r.Use(aa.Middleware); err != nil { return nil, err }
    if err = r.SetGuard(aa); err != nil { return nil, err }
    api, err := r.SecureGroup("/api")
    if err != nil { return nil, err }
    v1, err := api.Group("/v1")
    if err != nil { return nil, err }
    if err = v1.GET("/employees", controller.Action(employees.List), router.RouteOptions{
        Name: "employees.list",
        Middleware: []router.Middleware{permissions.Require("employees:read")},
    }); err != nil { return nil, err }
    compiled, err := r.Finalize()
    if err != nil { return nil, err }
    return sessions.Middleware(compiled), nil
}
```

Import authentication from `auth/middleware/authentication`, authorization from
`auth/middleware/rbac`, policy rbac from `auth/rbac`, and session from `auth/session`,
all beneath `github.com/gomnium/gomnium`. Services/stores/providers and permission
grants are configured separately through their [Auth](../auth/README.md) and
[RBAC](../auth/rbac/README.md) contracts. Do not bootstrap from an HTTP handler.

The order remains global middleware → parent/child group middleware → Secure
guard → route middleware/RBAC → action. Put RBAC in RouteOptions.Middleware;
Group.Use executes before the guard. Read trusted principals with
`authentication.From(ctx.Request)`, checking its boolean result. Untrusted headers
and browser-session role snapshots are never authorization evidence.

Auth rechecks enabled ownership when resuming the session; RBAC uses current
policy through its Authorizer/Store. Missing state fails closed. Their 401/403/500
responses, no-store and no-referrer headers are preserved because the Controller
adapter never executes on rejection. Public metadata, Admin flags and Locale
labels grant no permissions. Public authentication endpoints continue using
session.NoStore and SCS keeps its Origin protections.

### Native behavior

Router retains GET/HEAD, ordinary OPTIONS, 405/Allow, PathValue, redirects,
security inheritance, CORS preflights, static files and SPA history fallback.
A Controller returning 404 is a matched handler response and cannot become an
SPA shell. Unknown preflights never dispatch an action. Global middleware still
wraps Router fallbacks; Controller configuration wraps only its explicit actions.
Controller does not start a listener, change route finalization or modify Router core.

### Validated metadata registrations

Ordinary routes retain direct `r.GET(path, controller.Action(method))` syntax.
For executable action descriptors use [Bindings](#controller-metadata-and-grid-bindings): Bind fixes one
Controller/action ID to a constructed handler, and BoundAction.Handle installs
that handler through native Router/Group.Handle. It forwards RouteOptions including
middleware and security unchanged. Call Bindings.Finalize and serve only its
result. Its complete-manifest validation happens before native compilation;
Secure guard validation and native provider conflicts remain Router behavior.
Configure Router serially while recording bindings. This optional setup helper
has no matcher, request dispatcher or automatic method exposure.

## Request decoding and responses

### DecodeJSON

Decode into a deliberately restricted input DTO. Do not decode request JSON into
an ORM model containing privileged fields, hashes, account state or role bindings.

```go
type CreateEmployeeRequest struct { Name string `json:"name"` }

func (c *EmployeeController) Create(ctx *controller.Context) error {
    var input CreateEmployeeRequest
    if err := ctx.DecodeJSON(&input); err != nil { return err }
    if strings.TrimSpace(input.Name) == "" {
        return &controller.HTTPError{
            Status: http.StatusUnprocessableEntity,
            Code: "name_required", Message: "Name is required",
        }
    }
    // Pass only explicitly allowed input fields to the application service.
    return ctx.JSON(http.StatusCreated, input)
}
```

The default maximum is 1 MiB. Configure `New(Options{MaxBodyBytes: ...,
RejectUnknownFields: true})` to tighten it. A whole bounded body is read, then one
JSON value is decoded; trailing values or garbage fail. Optional unknown-field
rejection uses encoding/json's native semantics, including its ordinary field
matching and duplicate-key behavior. This is not a custom JSON parser.

| Condition | Result |
| --- | --- |
| Valid JSON | Decode into caller-owned nonnil pointer |
| Empty/missing body or JSON null | 400 |
| Malformed JSON, type mismatch, rejected unknown field, trailing value | 400 |
| Body exceeds configured bytes | 413 |
| Missing/unsupported Content-Type, non-UTF-8 charset, compressed body | 415 |
| Invalid caller destination | Private 500; programming error |
| Explicit business validation | Application HTTPError, commonly 422 |
| Cancellation | Return context error; no new response is attempted |

`application/json` and `application/*+json` are accepted. UTF-8 parameters and
identity Content-Encoding are supported. Discard the destination after any
failure: fields may already have been assigned. The optional Validator runs only
after complete successful decoding. It receives native context and the DTO, and
may return a safe HTTPError. An unexpected validator error stays private.
Standard HTTP server deadlines still govern blocking network body reads; context
checks cannot interrupt an arbitrary application-provided reader's blocking Read.

### Responses

```go
return ctx.JSON(http.StatusOK, employee)
return ctx.Text(http.StatusAccepted, "queued")
return ctx.Render(http.StatusOK, result) // configured renderer
return ctx.NoContent(http.StatusNoContent)
return ctx.Redirect(http.StatusSeeOther, "/employees")
```

Helpers require a final status in 200–599. Redirect accepts 301/302/303/307/308;
validate untrusted destinations with application policy. JSON uses the native
encoder's escaping, buffers before commitment and emits a newline, correct MIME
type and Content-Length. Text accepts strings only. Both set nosniff. There is no
mandatory success envelope.

HEAD retains representation headers without writing a body. 204, 205 and 304
suppress bodies. Context's tracked Writer also suppresses custom/native body
writes for HEAD and returns http.ErrBodyNotAllowed for forbidden-status writes.
A completed helper or committed native response rejects subsequent helpers with
ErrCommitted. Set ordinary headers through `ctx.Writer.Header()` before writing.
Streaming/large output belongs in a [custom renderer](#extensible-controller-renderers) or the native
writer. Its standard optional interfaces are preserved by the already-used
httpsnoop dependency. Writing through an unwrapped writer bypasses tracking;
outer middleware must not commit and then continue into a Controller action.

### Successful actions without output

With default options, an action returning nil without writing produces native
HTTP's empty 200. Prefer explicit `NoContent(http.StatusNoContent)` for intentional
empty responses. A response renderer should write the requested final status even
if its representation is empty.

```go
adapter, err := controller.New(controller.Options{StrictResponse: true})
if err != nil { return err }
h, err := adapter.Handler(employees.List)
```

StrictResponse is opt-in, scoped through the immutable Adapter configuration.
It diagnoses successful return without tracked commitment as ErrMissingResponse:
OnError observes that error, and the configured safe ErrorHandler handles it
(generic JSON 500 by default). Header assignment alone is insufficient. The same
rule applies to a custom Renderer returning nil without writing. Explicit final
WriteHeader, NoContent, JSON/text/custom output, redirects, HEAD, streaming writes,
flushes and successful hijacks are accepted. No additional lifecycle protocol is
needed. Canceled requests produce no replacement response. Errors after committed
output retain their original response; strict mode never appends a second one.
Separately registered native http.Handler implementations keep their existing behavior.

## Controller error handling

Return errors from actions. HTTPError explicitly separates safe client messages
from private causes:

```go
return &controller.HTTPError{
    Status: http.StatusConflict,
    Code: "employee_conflict",
    Message: "An employee with this identifier already exists",
    Cause: err, // retained for the application observer, never serialized
}
```

Use 400 for invalid requests, 401/403 for explicit application conditions, 404 for
absence, 409 for conflicts and 422 for valid input that fails validation. Router,
Auth and RBAC retain their own guards/responses. An action's error policy runs
only after those middleware have allowed that action to execute.

HTTPError statuses must be 400–599; codes match `[a-z][a-z0-9_]{0,63}`. Wrapped
errors preserve this contract. Invalid HTTPError configuration and unexpected
errors return `{ "status": 500, "code": "internal_error", "message": "Internal Server Error" }`.
An omitted safe Message uses standard HTTP status text. Never put raw error text,
SQL, credentials or unvalidated client data into Message. Error() itself exposes
only status text; Unwrap preserves Cause for explicit application inspection.

### Custom format and observation

```go
adapter, err := controller.New(controller.Options{
    ErrorHandler: func(ctx *controller.Context, problem controller.Problem) error {
        return ctx.Text(problem.Status, problem.Code+": "+problem.Message)
    },
    OnError: func(req *http.Request, err error) {
        // Protect secrets: log controlled categories, not raw err.Error().
        applicationLogger.ErrorContext(req.Context(), "controller action failed")
    },
})
```

The custom handler receives only a safe Problem, independently of the successful
response renderer. Error responses set no-store. Uncommitted representation
headers are cleared before rendering errors; middleware/security headers remain.
A custom error-handler failure falls back once to generic JSON if uncommitted.
A failure after any write/flush/final headers/hijack is reported and never rewritten.
An OnError hook may observe more than one error (for example action, translation
and error-renderer failures). It must be concurrency-safe and protect raw causes.

JSON encoding errors occur before commitment and can produce a safe error.
Transport failures and custom renderer failures may occur after bytes or headers
were sent. Those responses may be incomplete; Controller neither appends another
JSON document nor promises to retract bytes, retry, or automatically abort the
connection. Applications own transport/recovery policy. Cancellation prevents a
new error response. Panics propagate to existing recovery middleware.

### Localized errors

HTTPError.MessageKey selects an existing Locale message using the request's pinned
catalog/language. Missing configuration, keys or formatting failures produce a
safe 500 and reach OnError. Use a literal safe Message when localization is not
configured. Translation failures are never silently treated as successful text.

### Construction errors and missing responses

Handler returns configuration errors before registration. MustAction and its
Action alias panic with that original error during initialization; they never
convert bad setup into request-time 500 responses. Nil actions/renderers, typed-nil
renderers and conflicting selected metadata identities fail here. Custom Option
errors preserve their causes for errors.Is/errors.As and startup diagnostics.

StrictResponse is a separate request behavior: an otherwise successful action
without committed output reports ErrMissingResponse through OnError and this
existing safe error policy. The diagnostic is not exposed as raw error text.
Errors from actions that already committed output are still observed without
rewriting, and strict mode doesn't replace an actual action error.

## Extensible Controller renderers

A response renderer implements one public method:

```go
type Renderer interface {
    Render(http.ResponseWriter, *http.Request, int, any) error
}
```

It receives the status, arbitrary result data and native request/writer, selects
Content-Type and writes the final status before bytes. Controller never assumes
a successful custom response is JSON. Renderers and borrowed dependencies must
be safe for concurrent use. Renderer selection uses explicit dependency injection,
without a global singleton, registration side effect or extra Registry.

### Defaults and overrides

```go
app, err := controller.New(controller.Options{Renderer: controller.JSONRenderer{}})
if err != nil { return err }
employeeScope, err := app.With(controller.WithRenderer(controller.TextRenderer{}))
if err != nil { return err }
if err = r.GET("/employees/export", employeeScope.Action(
    employees.Export, controller.WithRenderer(CSVRenderer{}),
)); err != nil { return err }
```

Application defaults are overridden by the Controller configuration scope, then
by action options. Within an action `ctx.RenderWith(CSVRenderer{}, status, rows)`
selects explicitly; `ctx.JSON` and `ctx.Text` use the same pipeline with the named
built-in renderer. An action using `ctx.Render` participates in configured format
selection. Nil/typed-nil overrides fail during checked Handler construction, or
panic immediately through MustAction/Action during initialization. No invalid
renderer is replaced with a runtime error handler.

JSONRenderer buffers JSON before committing. TextRenderer requires string data.
Both set the MIME type, nosniff and representation length and preserve HEAD and
bodyless statuses. ErrorHandler is independently configurable; see [errors](#controller-error-handling).

### Complete custom CSV renderer

This bounded example buffers CSV to catch encoding failures before commitment.
It imports only public APIs and can live in any application package.

```go
package application

import (
    "bytes"
    "encoding/csv"
    "errors"
    "net/http"
    "strconv"
)

type CSVRenderer struct{}

func (CSVRenderer) Render(w http.ResponseWriter, r *http.Request, status int, data any) error {
    if err := r.Context().Err(); err != nil { return err }
    if status == 204 || status == 205 || status == 304 {
        w.WriteHeader(status)
        return nil
    }
    rows, ok := data.([][]string)
    if !ok { return errors.New("CSV renderer requires [][]string") }
    var buffer bytes.Buffer
    encoder := csv.NewWriter(&buffer)
    if err := encoder.WriteAll(rows); err != nil { return err }
    if err := r.Context().Err(); err != nil { return err }
    w.Header().Set("Content-Type", "text/csv; charset=utf-8")
    w.Header().Set("X-Content-Type-Options", "nosniff")
    w.Header().Set("Content-Length", strconv.Itoa(buffer.Len()))
    w.WriteHeader(status)
    if r.Method == http.MethodHead { return nil }
    _, err := w.Write(buffer.Bytes())
    return err
}
```

The action chooses explicitly exported fields and returns `ctx.Render(200, rows)`.
CSV quoting does not prevent spreadsheet formula evaluation. Applications exporting
untrusted cells to spreadsheets must apply an appropriate cell policy themselves.
XML, templates, PDF and binary downloads can implement the same contract; these
formats are not built in. The external-package renderer tests demonstrate injection
without Gomnium internals.

### Streaming and native output

Large responses need not buffer. A renderer may write bounded chunks, check
Request.Context, and flush through `http.NewResponseController(w).Flush()`.
Context preserves supported Flusher, FlushError, Hijacker, ReaderFrom, StringWriter,
deadline and full-duplex capabilities. io.Copy passes through tracking rather than
bypassing HEAD/cancellation checks via the underlying writer's fast path.

Before commitment, validate all inputs and headers you can. After commitment a
failure can only be returned/observed; it cannot replace the response. Avoid
reading/generating large bodies for HEAD when your format permits it. Native
writer behavior remains available directly through `ctx.Writer`; Context adds no
second response buffer around a custom renderer. Don't unwrap to write.

Accept headers do not silently change configured formats. Applications may
implement explicit negotiation in actions/middleware and return a safe 406
HTTPError when their policy cannot supply a requested representation. Controller
does not supply a content negotiation framework or template engine.

With StrictResponse enabled, a successful renderer must commit final headers,
write/flush output or successfully hijack before returning. Returning nil after
only setting headers is diagnosed as a missing response. Intentional empty
formats can WriteHeader(status), and specialized actions can use NoContent.
Streaming and external implementations retain the same Renderer interface.

## Controller Locale integration

Controller uses the existing `locale.Descriptor`, `locale.Metadata`, Translator,
Snapshot and synchronization workflow. It has no second message registry.

### Source definitions and synchronization

```go
descriptor, err := controller.NewDescriptor(controller.Metadata{
    ID: "employees", SourceLanguage: "en",
    Title: "Employees", Subtitle: "Manage employee records",
    Description: "Employee administration", Menu: "People",
    Public: true,
    Actions: []controller.ActionMetadata{
        {ID: "list", Label: "List employees", Public: true,
            RouteNames: []string{"employees.list"}},
    },
})
if err != nil { return err }
manifest := &locale.Metadata{}
if err = manifest.Register(descriptor.LocalizationDescriptors()...); err != nil { return err }
// Also register all model, other Controller and application descriptors here.
report, err := localeService.Sync(ctx, trustedOperator, manifest)
```

Sync is an explicit privileged operation on a **complete** application manifest.
Omitting keys marks them obsolete. Registering a descriptor or constructing an
action never writes the database. Duplicate keys, including equal definitions,
are atomically rejected by Locale.Metadata.Register. NewDescriptor also rejects
duplicate action IDs and route names before returning its immutable snapshot.
For executable associations, register with [Bindings](#controller-metadata-and-grid-bindings) and finalize
successfully before treating route metadata as validated. Locale registration
itself is still independent and supports metadata-only definitions. Binding never
changes translation keys, publication eligibility or the complete Sync contract.

Identifiers are authored, case-sensitive lower-case single segments:

```text
controllers.employees.title
controllers.employees.subtitle
controllers.employees.description
controllers.employees.menu
controllers.employees.help
controllers.employees.actions.list
controllers.employees.actions.list.help
```

Only provided text generates a message. Title and action Label are required;
SourceLanguage is a canonical Locale BCP 47 tag. Definitions use Locale's native
Other form; applications needing plural source metadata register additional
Locale descriptors with explicit Forms. Owner is the Controller ID; Origin is
locale.Controller. Public/External defaults are false. Action eligibility requires
both Controller and action flags. Translation content, review, publication and
source revisions remain administered by Locale.

### Request translation

```go
adapter, err := controller.New(controller.Options{Locale: translator})
if err != nil { return err }
h := adapter.Action(func(ctx *controller.Context) error {
    title, err := ctx.Translate("controllers.employees.title", nil)
    if err != nil { return err }
    return ctx.JSON(http.StatusOK, map[string]string{"title": title})
})
```

Translator is explicitly injected and may be built from an in-memory snapshot;
HTTP execution never queries a Locale database. Each request pins one immutable
snapshot before the action. Refresh is explicit and affects subsequent requests.
Without Locale, actions work normally; calling Translate returns the key and
ErrLocaleUnavailable. Missing/formatting errors are always returned.

NegotiateLanguage validates Accept-Language (at most 8192 bytes/64 parsed tags),
then matches only enabled Locale languages. Absent/unmatched preferences choose
the configured default. Malformed input returns 400. A custom LanguageSelector can
implement a validated tenant/profile policy; its result must be an exact enabled
canonical snapshot tag. Arbitrary unchecked query/header strings are rejected.
Language() returns the selected tag or empty when Locale is absent. Responses
whose translations affect cache content need application-owned Vary/cache policy
(for example `Vary: Accept-Language`); Controller does not silently change it.

`TranslatePlural(key, count, data)` delegates to Locale's CLDR/interpolation rules.
Count is an integer or decimal string, not a floating-point count. Supply
`locale.Data{"Name": "Ada", "Count": 2}` explicitly if the source uses those
placeholders; selecting a plural count does not insert Count automatically.
Fallback forms use their effective language. No template expressions or second
plural syntax are introduced.

### JSON filesystem publisher and client formatting

Obtain a committed snapshot through Locale.Service.PublicationSnapshot with a
trusted Publish actor, then call the existing [filesystem Publisher](../locale/filesystem/README.md)
with an application-owned os.Root. Eligible Controller messages are exported
alongside other published/source messages into the same hash-addressed catalogs
and revision manifest. Drafts/private action labels are excluded. The existing
[neutral client](../locale/client/README.md) consumes these exact flat identifiers,
message forms and effective-language metadata with no Controller-specific adapter.
The Controller tests execute sync/edit/review/publish, HTTP translations and real
filesystem JSON publication. They use a transactional in-memory test Store;
Locale's existing PostgreSQL suite remains a separate trusted dev/CI gate.

## Controller metadata and Grid bindings

Metadata is optional authored application information. NewDescriptor validates
and copies it; its accessors return owned copies. Locale descriptors and existing
message identifiers remain unchanged. No HTTP discovery endpoint or runtime
function-name scanner exists.

### Bind authored actions to native registrations

For executable metadata, use one Bindings collection for the Router's complete
executable Controller descriptor manifest. Bind fixes an authored Controller/action
ID to one checked typed function. BoundAction.Handle installs that exact constructed
handler through native Router/Group.Handle; the registration never accepts a
separate handler that could accidentally disagree with the binding.

```go
r, err := router.New("stdlib", stdlib.Options{})
if err != nil { return err }
v1, err := r.Group("/api/v1", router.GroupOptions{NamePrefix: "api.v1"})
if err != nil { return err }
d, err := controller.NewDescriptor(controller.Metadata{
    ID: "employees", SourceLanguage: "en", Title: "Employees",
    Subtitle: "Manage employee records", Resource: "employees",
    Navigation: "administration", Admin: true,
    Actions: []controller.ActionMetadata{
        {ID: "list", Label: "List", Resource: "employees", Admin: true,
            RouteNames: []string{"api.v1.employees.list"}},
    },
})
if err != nil { return err }
bindings, err := controller.NewBindings(r, d)
if err != nil { return err }
list, err := bindings.Bind("employees", "list", employees.List)
if err != nil { return err }
if err = list.Handle(v1, http.MethodGet, "/employees", router.RouteOptions{
    Name: "employees.list",
}); err != nil { return err }
compiled, err := bindings.Finalize()
if err != nil { return err }
associations, err := d.Routes(r)
```

A nil group passed to Handle selects the Router root. Non-nil groups must belong
to that Router. Methods, paths, middleware, security inheritance, guards and native
compilation remain Router behavior. Handle forwards RouteOptions without changing
these policies. `adapter.NewBindings(r, descriptors...)` uses injected application
or Controller-scope renderer/Locale/StrictResponse defaults, and Bind accepts the
same action options as Handler. A binding's metadata identity cannot be overridden.

Bind an action once, then call its Handle for each explicitly declared route name.
Several methods/paths can execute that same action. Duplicate action bindings fail
without replacing the first handler. The authored identity is the Controller/action
pair, so different Controllers may each define `list`. Duplicate Controller IDs
or route-name declarations across descriptors fail NewBindings. Existing
NewDescriptor validation rejects duplicate action IDs within a Controller.
The total descriptor message count is bounded by Locale.MaxMessages.

### Validation and freezing

Serve only the handler returned by Bindings.Finalize. Before native Router
compilation it verifies every declared executable action has route names and that
every referenced route exists and was installed by that action's BoundAction.
Existing routes with matching names installed by unrelated native handlers do
**not** satisfy validation. A list binding installed under a delete action's name
is rejected. Missing routes preserve Router.ErrNotFound; invalid associations
wrap ErrConfiguration. Native finalization conflicts/security errors retain their
Router contracts. No partial handler is returned on failure.

Configure Router serially while registering bindings. The current Router exposes
appended immutable route snapshots, not group ownership or handler inspection.
The helper records the newly appended resolved registration after installing its
own handler; unexpected append counts or a group from another Router reject setup.
A mismatch discovered after native registration leaves a recorded failure and
blocks finalization and further binding changes. Router has no removal API, so
rebuild that setup. Missing-registration validation and native compilation errors
can instead be corrected and retried before success. Application middleware
panics propagate; Controller adds no recovery mechanism.

Successful Finalize freezes Bind and Handle with ErrFinalized, and subsequent
Finalize calls return the stored native handler. Calls made during compilation
also return ErrFinalized. The compiled handler, descriptors and returned metadata
snapshots support concurrent requests/inspection. No per-request registry lookup,
route scan or lock is introduced by Bindings.

### What is and isn't established

The helper establishes which explicitly bound handler it installed on each declared
native registration. It does not inspect function names, pointers or implementation
semantics. If the application declares `Bind("employees", "delete", employees.List)`,
it has explicitly mislabeled the function; Gomnium cannot infer that List should
mean something else. Trusted middleware can also alter execution, as with every
native route. The contract covers installation by this collection, not arbitrary
external handler identity or semantic correctness.

`WithMetadata(d, id)` remains a request-labeling option, and `Descriptor.Routes(r)`
remains **name-only inspection**, for compatibility. They do not prove installation
of a handler. Call Routes after successful Bindings.Finalize for the checked frozen
inventory. Do not replace Bindings.Finalize with an independent Router.Finalize
when relying on these checks. Non-Controller/native routes remain supported.
Metadata-only Locale definitions do not need executable bindings or route names.

### Read-only metadata and future UI

Controller IDs and action IDs are bounded lower-case single segments (up to 64
characters). A descriptor accepts up to 256 actions and 64 explicit route names
per action; names and Resource/Navigation text are bounded to 240 bytes. Locale
validates messages, source languages, text and placeholders. Context.Metadata
returns the immutable descriptor and selected authored action ID.

Inspection includes private metadata for trusted application use. Never serialize
Metadata or Routes indiscriminately into a public endpoint. Public/External flags
filter Locale messages and do not publish the entire descriptor. Bindings never
synchronizes a catalog, publishes JSON or grants access.

```text
ORM defines data → RBAC defines access → Locale defines translated labels
→ Controller defines actions → Grid supplies authorized schemas/pages → application frontend renders UI
```

Resource, Navigation and Admin convey UI intent only. They never grant permission
or bypass ownership, field authorization, tenancy or backend checks. Auth/RBAC
configuration remains explicit. Controller adds no role names, ORM schema hooks, automatic CRUD routes or
field-permission engine. The separate Grid module enforces its schema/query
policy; frontend rendering remains application-owned.

### Grid action references

After successful `Bindings.Finalize`, `BoundAction.Binding(routeName)` returns a
detached native route snapshot only if that route was installed by this binding.
Grid uses this read-only proof before publishing executable action descriptors.
Unfinalized bindings and unrelated names fail setup. It introduces no permissions,
new matcher, handler invocation or route mutation. See [Grid actions](../grid/README.md#standard-custom-and-conditional-actions).

`BoundAction.Identity()` additionally returns the immutable authored ControllerID and
ActionID after successful finalization. Grid validates these against its configured
owner/action, with explicit aliases only. This does not require every Controller
action to appear in a Grid and does not infer function semantics.

### Framework-independent HTTP consumption

Actions accept ordinary HTTP requests and return JSON, text or an explicitly
injected Renderer. Locale keys, Controller/action IDs and native route names are
stable authored strings. Route inspection supplies native HTTP methods and path
patterns, not client router objects. Applications resolve path parameters and
choose their own navigation/rendering. No frontend initialization is required.

Controller metadata is trusted inspection, not a public wire DTO. If an application
exposes it, select safe fields and define a versioned response envelope (for example
`{"version":"1","id":"employees","actions":[{"id":"list","method":"GET","url":"/api/v1/employees"}]}`).
Do not serialize private metadata indiscriminately. Renderer selection, strict
response handling, binding identity and Auth/RBAC checks remain backend responsibilities.

## Migrating Gofer Controllers

The local read-only references are Gofer's controller, controller/context, router,
Controller/Router tests and `docs/reference/go/controller.md` / `router.md`.
The requested directory-style documentation paths correspond to these Markdown
files in this checkout. Public historical references are the
[Gofer source](https://github.com/patrickascher/gofer/tree/master/controller) and
[Controller reference](https://patrickascher.github.io/gofer/reference/go/controller/).
The implementation investigation used the complete local copies; those public
pages were unavailable to the browsing tool during this milestone.

Gofer's Router initialized a Controller instance and extracted a method name from
runtime.FuncForPC in NewMapping (or accepted a string). Controller.ServeHTTP used
reflection to allocate a fresh zero-valued receiver and look up that name with
MethodByName. The shared Base held mutable context, action, render-type and error
state; new receivers did not preserve injected application dependencies. Method
mapping mistakes reached HTTP runtime. Rendering resolved named global factories
and legacy JSON error output could expose raw errors.

Gomnium keeps direct method registration with a compile-time checked function:

```go
// Gofer:
// r.AddSecureRoute(router.NewRoute("/user", &myController,
//     router.NewMapping([]string{http.MethodGet}, myController.User, nil)))

// Gomnium:
if err := r.AddSecureRoute(http.MethodGet, "/user",
    controller.Action(myController.User), router.RouteOptions{}); err != nil {
    return err
}
```

### Intentional changes

| Gofer | Gomnium |
| --- | --- |
| Mandatory embedded Base and Initialize | Plain Go struct with injected dependencies |
| `func()` action with mutable receiver request state | `func(*controller.Context) error` with request-local state |
| Reflection constructs/looks up Controller methods | Direct bound-function invocation; no receiver copy |
| Runtime Go method names become action IDs | Optional authored stable metadata IDs |
| NewRoute/NewMapping method-to-string dispatch | Native Router GET/POST/Handle registration |
| Mutable render data map / automatic render-after-action | Explicit typed DTO response and status |
| Global named renderer factories | Injected Renderer interface and scoped overrides |
| JSON error may include raw err.Error | Safe Problem; private causes only reach application observer |
| Broad request wrappers/combined parameter maps | Native Request.Context/PathValue/URL.Query/Header |
| Unbounded raw body/form convenience | Bounded explicit DecodeJSON and caller-owned DTO |
| T/TP best-effort strings | Translate/TranslatePlural return explicit Locale errors |
| Implicit raw Accept-Language/localizer defaults | Validated enabled-language negotiation and pinned snapshot |
| JWT context helper | Existing trusted authentication.From request API |
| Ad-hoc cancellation response | Native cancellation propagation; no invented 499 write |

Legacy renderer interchangeability remains: JSON/text are built in, and external
packages implement CSV/XML/templates/downloads using the small Renderer contract.
Rendering state, errors, headers and negotiated language cannot leak through a
shared Controller because that state lives only in the fresh Context. Services
and Controller dependencies must themselves be safe concurrently.

No Grid CSV generator, HTML/template engine, persistence layer, permission store,
auto-exposed methods or second Router was ported. See [renderers](#extensible-controller-renderers)
and [Router security](#controller-router-registration-and-security) for the supported replacements.

### Controller v1 source-review corrections

Valid direct Action registrations are unchanged. Invalid Action construction now
panics immediately with the original error instead of silently returning nil.
Choose Handler for checked setup or MustAction for explicit initialization-time
fail-fast behavior. No configuration error becomes a runtime HTTP 500 handler.
Selected metadata identities cannot be overridden with conflicting options.

WithMetadata and Descriptor.Routes remain request labeling and name-only
inspection. Use NewBindings/Bind/BoundAction.Handle/Bindings.Finalize to validate
actual installation of explicitly bound actions before serving. This does not
infer semantic meaning from Go methods. StrictResponse optionally detects missing
output; native empty-200 behavior remains the default. Renderer interfaces and
Locale message identifiers are unchanged.
