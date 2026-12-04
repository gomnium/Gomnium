# Router

`github.com/gomnium/gomnium/router` builds independent HTTP routers with named
Public/Secure routes, nested groups and immutable metadata. The initial
[stdlib provider](stdlib/README.md) matches with Go 1.27 `http.ServeMux`.
Gomnium owns policy and grouping; providers own matching. No listener, global
router, automatic authentication or background worker is created.

## Quick start

```go
package main

import (
    "fmt"
    "log"
    "net/http"
    "time"

    "github.com/gomnium/gomnium/router"
    "github.com/gomnium/gomnium/router/stdlib"
)

func main() {
    r, err := router.New(stdlib.Name, stdlib.Options{})
    if err != nil { log.Fatal(err) }
    err = r.AddPublicRoute("GET", "/health", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
        fmt.Fprintln(w, "healthy")
    }), router.RouteOptions{Name: "health"})
    if err != nil { log.Fatal(err) }
    handler, err := r.Finalize()
    if err != nil { log.Fatal(err) }
    server := &http.Server{Addr: "127.0.0.1:8080", Handler: handler, ReadHeaderTimeout: 5*time.Second}
    log.Fatal(server.ListenAndServe())
}
```

See [Getting Started](#router-getting-started) for the complete, compile-tested
versioned API and application-owned server integration.

## Register, MustRegister, Providers and New

Import `router/stdlib` normally for typed `stdlib.Options{}`; blank import
`_ "github.com/gomnium/gomnium/router/stdlib"` also registers its factory.
`router.New("stdlib", options)` calls that factory each time. Provider names
are ASCII case-insensitive; routes, names and metadata remain case-sensitive.
`Providers()` returns sorted canonical names in an owned slice.

`Register[O](name, func(O) (Provider, error), decode)` and `MustRegister[O]`
reuse Gomnium Registry. The optional decoder accepts `map[string]any`; validation
belongs in the constructor on both typed and decoded paths. Stdlib deliberately
accepts only typed options. Nil options, unknown providers, duplicate or invalid
names and nil factories retain Registry errors through `errors.Is`.
Nil and typed-nil provider/compiled handler results fail with `ErrInvalidProvider`.
See [Custom Providers](#custom-router-providers).

## Handle, GET, POST, PUT, PATCH, DELETE, HEAD and OPTIONS

`Handle(method, path, http.Handler, ...RouteOptions) error` registers one method.
The convenience methods have `(path, handler, ...RouteOptions) error` signatures.
At most one options value is allowed. Always check the returned error. Function
handlers use `http.HandlerFunc`. Custom uppercase HTTP tokens are supported;
TRACE and CONNECT registrations are rejected. Methods are opt-in per route;
there is no global allow-method mutable policy.

`AddPublicRoute(method, path, handler, RouteOptions) error` and
`AddSecureRoute(...) error` explicitly classify a registration. Root routes and
ordinary groups default to Public. `Handle` and method helpers inherit the group
policy unless `RouteOptions.Access` is explicit. See [security](#public-and-secure-routes).

Routes use complete native path patterns, without host or method syntax in the
path argument: `/users/{id}`, `/files/{path...}`, `/root/{$}`. No controller
action mapping, parameter reflection or provider-specific request objects exist.
Read parameters with `req.PathValue("id")`.

## Group and SecureGroup

`Group(prefix, ...GroupOptions) (*Group, error)` and `SecureGroup(...)` create
independent scopes, recursively. Groups expose the same registration, static-file
and middleware methods as Router. There is no fixed nesting-depth limit.

An empty route path selects the exact group prefix: users.GET("", ...) registers
`GET /users`. A slash selects the subtree: users.GET("/", ...) registers
`GET /users/`. These paths have intentionally different matching behavior.
Group creation with `""` or `"/"` keeps the current prefix; other group prefixes
must begin with `/` and have no trailing slash. Repeated separators, dot segments,
escapes, wildcards, whitespace, backslashes, queries and fragments are rejected
in prefixes. Route patterns retain valid native wildcard/escape semantics;
malformed patterns and overlaps fail at Finalize.

See [Groups and Subgroups](#groups-and-subgroups) and [API Versioning](#api-versioning).

## Options

| RouteOptions field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| Name | string | empty | Optional dot-separated name; gains group prefix; unique per router |
| Description | string | empty | Public inspection text; never put secrets here |
| Access | AccessPolicy | Inherit | Public or Secure; cannot downgrade a Secure group |
| Tags | []string | nil | Appended to group tags, copied |
| Middleware | []Middleware | nil | Route wrappers inside security; nil entries rejected, copied |

| GroupOptions field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| NamePrefix | string | empty | Dot-separated name components appended to parent prefix |
| Version | string | inherited | Nonempty value replaces inherited version |
| Tags | []string | inherited | Appended to parent tags, copied |
| Access | AccessPolicy | Inherit | Resolved at creation; Public below Secure rejected |

Names/prefixes use letters, digits, `_`, `-` and single dot separators; no leading,
trailing or repeated dots. Unnamed routes remain unnamed even in a named group.
Metadata is application-supplied public information, not configuration secrets.

## Use and middleware order

`Use(...Middleware) error` appends `func(http.Handler) http.Handler` wrappers.
The first registered wrapper is outermost. Execution enters:

1. Router global middleware, covering all requests.
2. Parent through innermost group middleware, covering matched descendants.
3. Mandatory Secure guard, if classified Secure.
4. Route middleware.
5. Application handler.

Response unwinding reverses that order. Group Use calls before Finalize also
apply to routes registered earlier. Chains are compiled once. Nil middleware or
nil returned handlers fail configuration. Outer middleware is trusted application
infrastructure: it must not independently serve protected content. Route
middleware cannot replace the guard. See [Middleware](#middleware).

## CORS middleware

Optional [router/middleware/cors](middleware/cors/README.md) provides typed exact-
origin policy and route-aware preflight through ordinary HTTP middleware.
`cors.New(cors.Options{...})` returns `(Middleware, error)` for Router.Use or
Group.Use, including nested/versioned APIs. Empty origins deny all; explicit
wildcard plus credentials is rejected. No CORS behavior is enabled by import.

Genuine OPTIONS/Origin/requested-method preflights match the existing compiled
route table, run applicable infrastructure policies and stop before Guard and
route/application middleware. Unknown paths/method mismatches/redirects retain
native errors without CORS grants; SPA and custom NotFound cannot authorize them.
Ordinary OPTIONS is unchanged. Actual Secure requests still pass the guard.
Install recovery/correlation before CORS and keep identity-dependent middleware
inside the guard. RouteOptions.Middleware is too late for CORS and Finalize rejects
that placement. Provider/Registry interfaces are unchanged; integration is private
middleware coordination, not another matching engine.

## SetGuard and SetErrorHandler

A concurrency-safe `Guard.Check(*http.Request, Route) (Identity, error)` handles
both authentication and authorization. The route is an immutable metadata copy.
`GuardFunc` adapts a function. A successful identity requires nonempty Subject.

| Guard outcome | Response |
| --- | --- |
| ErrUnauthenticated, including wrapped errors | 401 |
| ErrForbidden, including wrapped errors | 403 |
| Other error or empty successful Subject | 500 |
| Valid identity and nil error | Continue; IdentityFrom(req) exposes principal |

A Secure route without a guard makes Finalize fail. Guard rejection never invokes
route middleware or handlers. `SetErrorHandler(func(w, req, status)) error`
customizes safe security responses without receiving sensitive error strings.
Public requests do not invoke the guard. Production guards must be trusted;
Router cannot detect an allow-everyone guard. No Auth, JWT or RBAC is implemented.

## Finalize

`Finalize() (http.Handler, error)` is explicit and required. Configure, register,
then finalize before handing the returned handler to an application-owned server.
Successful repeated calls return the same handler. Concurrent calls join the
in-flight attempt and see its result. Mutation while compiling or after success
returns `ErrFinalized`. No partially compiled handler is returned.

Failed compilation leaves configuration available for correction and retry;
there is no removal API, so rebuild a router for invalid routes already added.
A missing guard can be corrected with SetGuard. Provider conflicts are compiled
into a fresh matching table. Middleware constructors and provider code must not
recursively call Finalize on their own router; arbitrary application panics
propagate and the configuration unfreezes. Requests take no configuration lock.

## Routes, RouteByName and RouteByPattern

`Routes() []Route` returns registration-order copies, including copied tags.
`RouteByName(name) (Route, error)` looks up a fully prefixed name.
`RouteByPattern(method, completePattern) (Route, error)` uses the pair, not pattern
alone. Missing entries return `ErrNotFound`; lookup does not emulate HTTP matching.

`Route` contains Method, Pattern, Name, Description, Access, Group, Version and Tags.
`RouteInfo(req) (Route, bool)`, `RouteName(req)`, `RoutePattern(req)` and
`IsSecure(req)` expose the matched route without scanning a table. Metadata is
available to group middleware, guards and handlers. Global middleware runs
outside matching; ordinary RouteInfo helpers there still see empty metadata.
Global RequestLog separately collects the first matched route after dispatch, so
its records contain names/patterns without moving middleware inside the guard.
Unmatched paths, 405 responses, redirects and pre-match short circuits retain
empty route fields. Group-scoped RequestLog continues to work directly. `IdentityFrom(req) (Identity, bool)`
is available only downstream of a successful Secure guard. Copies cannot mutate
compiled metadata; handler/middleware/guard closures remain application-owned.

## SetNotFound and native errors

`SetNotFound(http.Handler) error` customizes unmatched paths; it does not intercept
404s returned by application handlers or file handlers. Native 405 responses and
Allow headers remain intact. Explicit OPTIONS does not imply CORS permission; optional CORS middleware handles
genuine preflight separately without invoking the OPTIONS application handler.
GET also matches HEAD unless explicitly overridden; a Public HEAD cannot replace
any Secure GET whose path set overlaps it, regardless of specificity or
registration order. This includes static/parameter, exact/subtree and wildcard
aliases. Registration returns ErrSecurity without adding the rejected route;
nonoverlapping Public HEAD endpoints remain valid. Native ServeMux registration
probes validate overlap during configuration, without a custom pattern parser or
request matcher. Use a Secure HEAD handler or a disjoint Public endpoint instead. Native redirects run without invoking the route
handler or guard; the destination route still enforces security. Go 1.27 uses
307 for native canonical-path/subtree redirects, preserving method and body.
Native subtree matching is intentional, not an exact match. See
[Path Parameters](#path-parameters) and [stdlib](stdlib/README.md).

## SetSPAFallback

`SetSPAFallback(SPAOptions) error` explicitly enables SPA HTML5 history fallback.
Supply a trusted `FS fs.FS`; Index defaults to index.html, Prefix to /, and
ExcludePrefixes adds absolute namespaces. The index must be a readable nonhidden
regular file, 1 byte–1 MiB, and is copied during configuration. Missing/invalid
sources fail with ErrInvalidRoute; configuration freezes with Finalize.

Only unmatched GET/HEAD HTML navigation to extensionless paths inside Prefix
qualifies. `/api` and `/assets` (also beneath Prefix) are always excluded; add
all other backend/asset namespaces explicitly. Missing files, fetch/API requests,
405/Allow, redirects and errors from already matched handlers keep their original
handling. SetNotFound remains the delegate for noneligible unmatched requests,
regardless of setter order. The public shell is served internally with HTTP 200,
without changing the URL; HEAD returns headers only. Global middleware still wraps
these responses. This is not authentication or authorization.

See [SPA / Frontend History](#spa--frontend-history) for full options, strict navigation filters,
embedded/os.Root examples and browser history deployment at `/` and `/app`. No frontend
or routing dependency is added to Go. A root GET `/` catch-all would be a matched
handler and prevent unmatched fallback; use explicit assets and exact root routes.

## Public files, directories and favicon

`AddPublicFile(pattern, *os.Root, name)` (including exact `/` for a homepage), `AddPublicDir(prefix, *os.Root)` and
`SetFavicon(*os.Root, name)` register explicit Public GET routes with HEAD support.
`AddPublicFS(prefix, embed.FS, subdirectory)` mounts embedded assets. The application
owns disk root lifetime. There are no listings or automatic directory indexes.
Unsafe filenames, hidden components and traversal are rejected; symlinks are
rejected when inspected. os.Root confines opens to the designated tree, but is
not an immutable snapshot or a guarantee against concurrent changes within that
tree. A file can change after inspection, including being replaced by an in-root
hidden-target alias. Use a dedicated trusted assets tree, never an adversarially
writable directory or the project root. See [Static Files](#static-files) for constraints and ownership.

## Errors and concurrency

Registration errors support `errors.Is`: ErrInvalidRoute (invalid paths, methods,
nil handlers/middleware/options), ErrConflict (duplicate names/method+patterns or
provider matching conflicts), ErrSecurity (downgrades/missing guard), ErrFinalized,
ErrInvalidProvider and ErrNotFound. Constructor errors retain Registry identity.
Safe HTTP errors never serialize guard error text, identity or credentials.
Application panics are not route-registration errors. Optional Recovery logs a
safe event then aborts the HTTP stream, avoiding corrupt partial responses.

Configuration, inspection, finalization and compiled serving support concurrent
calls. Router owns snapshots of slices/metadata but does not deep-copy application
closures, the injected logger or filesystem resources. Those remain trusted and
must support concurrent requests. No implicit shutdown or lifecycle ownership
transfer occurs. Auth, Controller, Server, RBAC, OpenAPI and validation remain
separate future modules.

## Verification and migration

```sh
make verify MODULE=router
make coverage MODULE=router
go test -race ./router/...
go vet ./router/...
make verify
```

`router/routertest.Run` is reusable by future providers. Helpers and private
fixtures execute but are excluded from production coverage. No external service
or Docker is needed. Benchmarks live in `stdlib/benchmark_test.go`; run
`go test ./router/stdlib -run '^$' -bench BenchmarkRouting -benchmem` on the same
machine to compare with direct ServeMux. See [Migration from Gofer](#migration-from-gofer-router).


## Detailed reference

- [Router Getting Started](#router-getting-started)
- [Public and Secure Routes](#public-and-secure-routes)
- [Groups and Subgroups](#groups-and-subgroups)
- [API Versioning](#api-versioning)
- [Middleware](#middleware)
- [Path Parameters](#path-parameters)
- [Static Files](#static-files)
- [SPA / Frontend History](#spa--frontend-history)
- [Custom Router Providers](#custom-router-providers)
- [Migration from Gofer Router](#migration-from-gofer-router)

## Router Getting Started

Import `router` and `router/stdlib`, construct with
`router.New("stdlib", stdlib.Options{})`, check every configuration error and call
`Finalize()` before serving. See the [complete quick start](#quick-start).

### Complete versioned application

[The compiled example and HTTP tests](example_test.go) build the full application:

| Method | URL | Access / name |
| --- | --- | --- |
| GET | /health | Public, health |
| GET | /api/v1/status | Public, api.v1.status |
| POST | /api/v1/auth/login | Public, api.v1.auth.login |
| GET | /api/v1/users | Secure, api.v1.users.list |
| GET | /api/v1/users/{id} | Secure, api.v1.users.get |
| POST | /api/v1/users | Secure, api.v1.users.create |
| DELETE | /api/v1/users/{id} | Secure, api.v1.users.delete |
| GET | /api/v1/admin/reports | Secure, api.v1.admin.reports |
| GET | /api/v1/admin/settings | Secure, api.v1.admin.settings |
| GET | /api/v2/status | Public, api.v2.status |
| GET | /api/v2/users | Secure, api.v2.users.list |
| POST | /api/v2/users | Secure, api.v2.users.create |

The example uses Gomnium Logger's native `*slog.Logger`, parent request logging,
version-specific response middleware, route middleware after authentication,
named routes, PathValue, inspection and an application-owned `http.Server` with
explicit timeouts. Its `httptest` suite checks Public access, guard denial,
permissions, every endpoint and version isolation without starting a listener.

The demonstration guard trusts `X-Demo-Identity`, a caller-controlled value. It is
**not production authentication** and contains no credentials or token secret.
Replace it with a trusted Auth implementation before deploying an application.
The `demo-admin` value only illustrates authorization against route names.

### Server ownership

Assign the finalized handler to `http.Server.Handler`. The application's main
calls `ListenAndServe` or serves its own listener, manages TLS and invokes
`server.Shutdown(ctx)` when appropriate. Router does not implement server startup,
shutdown, sockets, transport protocols or lifecycle workers.

Do not discard registration errors or serve before Finalize succeeds. Groups and
routes are immutable after success; build a fresh Router for a new routing table.

## Public and Secure Routes

Public is the root default. Explicit `AddPublicRoute` and `AddSecureRoute` make
classification discoverable; method helpers inside a SecureGroup inherit Secure.
No configured middleware is treated as proof of authentication.

### Guard contract

Set a trusted, concurrency-safe Guard with `SetGuard` before Finalize. Its Check
method receives the request (including actual HTTP method and PathValue) plus an
owned Route snapshot. Return a nonempty `Identity.Subject` and nil only after
successful authentication **and authorization**. Return wrapped or direct
`ErrUnauthenticated` for 401, `ErrForbidden` for 403, and any other error for a safe
500. Empty identities fail closed. Downstream code uses `IdentityFrom(req)`.

Secure routes without a guard fail finalization. Denial returns immediately;
route middleware and application handlers do not execute. Public routes never
call the guard. Router does not validate JWTs, refresh tokens, maintain sessions,
implement roles or infer permissions. Future Auth/RBAC can consult Route.Name,
Method, Tags and the request while preserving this small contract.

### Inheritance and downgrades

A Public parent can create Public or Secure descendants. A Secure group and all
ordinary children remain Secure. Explicit Public child or route options below a
Secure parent return `ErrSecurity`. Router v1 has no Public exceptions inside a
Secure group. Put login and refresh endpoints in a separate Public group.

One guard serves a Router; group-specific policies are expressed through inherited
Tags, Version and NamePrefix metadata. For example a guard can enforce a stronger
permission for names beginning `api.v1.admin.`. Sibling metadata is copied, so a
v2 policy cannot mutate v1's configuration.

### Boundary and HTTP details

Global/group infrastructure wraps security and is trusted. It may add tracing,
CORS or context, and may short-circuit, but must not serve protected content on
its own. Route middleware runs after the guard and cannot remove it.

Secure GET's implicit HEAD invokes the same guard. **Any overlap between a
Secure GET path and an explicit Public HEAD path is rejected with ErrSecurity**,
even when the HEAD path is more specific or the protected GET would otherwise
win. This conservative rule does not depend on registration order or whether
the routes came from sibling/nested groups. It covers `/users/{id}` versus
`/users/admin`, exact slash roots versus subtrees, catch-all wildcards, equivalent
wildcard names and escaped literal aliases. Rejected registrations leave the
route table unchanged. A disjoint Public HEAD such as `/health` remains valid.

The validation asks native ServeMux to compare registrations: identical methods
expose equal/incomparable intersecting path sets, and opposite GET/HEAD method
specificities expose either strict-subset direction. These configuration-only
probes do not dispatch requests, copy Go's parser or introduce another matching
engine. Actual request matching and precedence stay native. Register a Secure
HEAD handler when it serves any protected GET resource.

Explicit Secure HEAD can override GET subject to native conflict rules. Ordinary
OPTIONS without a registered handler returns native 405; a Secure OPTIONS route
requires a valid guard. With optional [CORS middleware](middleware/cors/README.md),
a genuine preflight instead validates the requested route/method and all inherited
CORS policies, then ends before the guard and application handlers. That 204 grants
only browser cross-origin access, not authentication. Actual Secure requests
remain guarded, and unknown paths/method errors receive no preflight grant. If deliberately registering Public preflight
outside Secure groups, it must return only preflight information, not resources.
A successful preflight is not authentication and grants no CORS policy by itself.

Native redirects serve no protected handler. A follow-up request is matched and
secured anew. Native path precedence determines the selected classification;
review intentionally overlapping Public/Secure patterns and never register a
Public handler that reveals a protected resource. Repeated/escaped URL components
follow ServeMux semantics rather than custom authorization path normalization.

### Custom security errors

`SetErrorHandler` receives only the response writer, request and safe status. The
default uses standard HTTP status text. Avoid including credentials, guard errors,
role tables or identity details. A guard that allows everyone remains a security
bug in that guard; the mandatory rejecting-guard contract tests verify only the
Router boundary. Production guards require their own security review and tests.

For cookie authentication, assess CSRF using native
[`http.CrossOriginProtection`](https://pkg.go.dev/net/http#CrossOriginProtection),
SameSite cookies and appropriate application policy. Bearer APIs and browser
cookie sessions have different threat models. CORS is separate from authorization.


### SPA shells and backend protection

[SPA history fallback](#spa--frontend-history) serves an explicitly public HTML shell only after
native routing yields an unmatched 404. It never replaces an existing Secure
route, its guard, a method mismatch or an error produced by a matched handler.
Frontend navigation guards do not authenticate or authorize API access. Keep all
backend namespaces excluded, including application-specific namespaces beyond the
reserved /api default. Navigation headers are client-controlled hints, not proof
of authentication. An unknown URL under a registered group does not itself gain
a route guard; namespace exclusions keep those API misses out of the frontend.

## Groups and Subgroups

Groups are provider-neutral configuration scopes. They flatten to complete
method/path/handler definitions before provider compilation; a future provider
does not need a second group builder.

```go
api, err := r.Group("/api", router.GroupOptions{NamePrefix: "api"})
if err != nil { return err }
v1, err := api.Group("/v1", router.GroupOptions{NamePrefix: "v1", Version: "v1"})
if err != nil { return err }
admin, err := v1.SecureGroup("/admin", router.GroupOptions{NamePrefix: "admin"})
if err != nil { return err }
reports, err := admin.Group("/reports")
if err != nil { return err }
err = reports.GET("/daily", handler, router.RouteOptions{Name: "reports.daily"})
if err != nil { return err }
```

This registers `GET /api/v1/admin/reports/daily`, name
`api.v1.admin.reports.daily`, Version `v1`, Access Secure. There is no fixed
nesting-depth limit. Prefixes need not equal name prefixes.

### Prefix resolution

| Parent | Group/route input | Result |
| --- | --- | --- |
| root | Group("/") | Root scope |
| /api | Group("/v1") | /api/v1 |
| /api/v1 | Group("/admin") | /api/v1/admin |
| /api/v1/users | GET("") | /api/v1/users, exact path |
| /api/v1/users | GET("/") | /api/v1/users/, subtree |
| /api/v1/users | GET("/{$}") | /api/v1/users/{$}, exact slash root |

Group `""` and `"/"` keep the current prefix. Other group prefixes are literal,
start with `/`, and exclude trailing slashes, repeated separators, escapes,
wildcards, dot segments, whitespace, backslashes, queries and fragments. Invalid
input returns ErrInvalidRoute, rather than being cleaned into a different URL.
Route patterns may include native wildcards and escapes; Finalize validates them.

### Middleware and metadata

Use appends middleware. Parent middleware wraps child middleware, then Secure
guard, then route middleware. First registration within a scope is outermost.
Late Use calls before Finalize apply to previously registered descendants too.
Middleware never runs twice because of inheritance and never leaks into siblings.

Tags append by copy. Nonempty Version replaces its inherited value; NamePrefix
appends with a dot. An unnamed route stays unnamed. `Route.Group` records the
complete innermost group prefix. Introspection returns snapshots without mutable
links to groups. See [the option tables](#options).

### Security and freezing

SecureGroup fixes the group's policy to Secure; ordinary descendants inherit it.
Public downgrades return ErrSecurity. Separate Public login scopes from Secure
resources. Siblings remain independent; no changeable security-policy map exists.

Prefix, name, metadata and access policy are fixed at group creation. Middleware
and route registration freeze while Finalize runs and permanently after success.
Group methods then return ErrFinalized. After failed compilation configuration
unfreezes; existing invalid registrations require rebuilding a Router.

## API Versioning

Versioning is path grouping. There is no version negotiation engine.

```go
api, err := r.Group("/api", router.GroupOptions{NamePrefix: "api"})
if err != nil { return err }
for _,version := range []string{"v1", "v2"} {
    v, err := api.Group("/"+version, router.GroupOptions{NamePrefix: version, Version: version})
    if err != nil { return err }
    users, err := v.SecureGroup("/users", router.GroupOptions{NamePrefix: "users"})
    if err != nil { return err }
    if err = users.GET("", listUsers, router.RouteOptions{Name: "list"}); err != nil { return err }
    admin, err := v.SecureGroup("/admin", router.GroupOptions{NamePrefix: "admin"})
    if err != nil { return err }
    if err = admin.GET("/reports", reports, router.RouteOptions{Name: "reports"}); err != nil { return err }
}
```

Routes include `/api/v1/users`, `/api/v2/users`, `/api/v1/admin/reports` and
`/api/v2/admin/reports`. Names include `api.v1.users.list` and
`api.v2.users.list`. Version metadata is explicit application information; it need
not match the URL. Parent `/api` middleware is shared. Middleware added to v1
never runs for v2. Each version can use different handlers, middleware and
metadata-driven guard policies. Authentication implementations remain independent
of Router; a single guard can inspect Name, Version and Tags.

Use separate sibling groups for Public status/auth endpoints and Secure resource
scopes. Do not create Public exceptions inside Secure parents. See the
[full tested v1/v2 example](#router-getting-started) and [inheritance rules](#groups-and-subgroups).

## Middleware

`type Middleware func(http.Handler) http.Handler` accepts ordinary Go middleware.
No concrete provider types, controller reflection or custom request wrappers are
required. Always check Use and route registration errors.

### Ordering and context

Global → parent group → subgroup → Secure guard → route middleware → handler.
The first registered wrapper in each scope is outermost; response unwinding is
reversed. Group middleware executes only for matched descendants. Global
middleware also covers 404, 405 and native redirects. Guards and application
handlers see request context enrichment from inherited middleware.

Chains are constructed during Finalize, not per request. All captured state must
be concurrency-safe. A middleware returning nil fails finalization. Configuration
slices are copied; mutable application closures are still the application's
responsibility. A short circuit skips inner middleware and handlers.

### RequestLog and Gomnium Logger

`RequestLog(*slog.Logger) Middleware` accepts native loggers returned by
`logger.New("slog", logslog.Options{...})`. Nil disables logging. Register it on a
group for descendant requests, or globally for every request:

```go
if err := r.Use(router.RequestLog(log)); err != nil { return err }
```

Global RequestLog records the matched route name and pattern after downstream
dispatch, including guard rejections and application-generated 404s. Native
unmatched 404s, method mismatches, redirects and infrastructure short circuits
before matching retain empty route fields. An unnamed matched route still has a
nonempty route_pattern. Group-scoped logging remains useful for per-group loggers
or policies; the complete example uses `/api` logging.

A small request-local collector publishes immutable metadata atomically across
context clones. It is allocated only by logging outside matching; there is no
global request map or metadata scan. Nested logging wrappers share a collector;
the first matched route wins when an application delegates to another router.
Group loggers use the route already matched in their own scope. RequestLog does
not mutate the caller's request or expose collected metadata through ordinary
RouteInfo accessors outside matching. Middleware entry order and the security
boundary are unchanged, and status/duration/bytes still wrap the full downstream
operation.

Fields are method, route_pattern, route_name, status, duration and response_bytes.
No request bodies, tokens, cookies, query strings, raw parameter values or
identities are logged. Metadata must itself contain no secrets. `httpsnoop`, an
already pinned MIT dependency promoted to direct use, measures output while
preserving optional writer interfaces and Unwrap for ResponseController. Bytes
count response body writes, excluding transport headers/direct connection writes.
No worker, output destination or logger default is created.

### Recovery

`Recovery(*slog.Logger) Middleware` is opt-in. On panic it records a safe event
without panic text or stack, then panics with `http.ErrAbortHandler`. net/http
closes the connection or resets the stream. This avoids appending a misleading
500 body after partial output. Existing ErrAbortHandler is preserved silently;
nil logger suppresses logging. With httptest direct invocation, callers testing
panic paths must expect ErrAbortHandler. Ordinary unexpected guard errors still
produce safe 500 responses. Recovery does not catch registration errors.

### CORS and CSRF

Use optional [router/middleware/cors](middleware/cors/README.md) with typed
options and explicit exact origins. New returns standard middleware; register it
directly with Router.Use or Group.Use, including nested/versioned groups. Empty
origins deny all cross-origin requests; wildcard credentials are rejected.
Applicable policies combine restrictively. No CORS policy is enabled by import.

Recommended entry order: Recovery and request correlation/logging → CORS → Guard
(authentication and authorization) → route middleware → application. Router's
existing global/parent/subgroup order remains intact. Private opt-in preflight
dispatch uses the requested method with the same compiled provider, reaches all
inherited middleware and terminates before guards/application code. It requires
no duplicate OPTIONS routes or public exceptions in Secure groups. Unknown paths,
method mismatches, redirects and unconfigured scopes cannot receive a preflight
grant. Ordinary OPTIONS keeps native behavior. Do not hide the returned CORS
handler in an opaque composite wrapper; install each middleware separately.

For cookie-based authentication evaluate native
[`http.CrossOriginProtection`](https://pkg.go.dev/net/http#CrossOriginProtection),
SameSite and application CSRF policy. Browser CORS permission is neither
identity nor CSRF protection. Actual Secure requests still authenticate; clients
without Origin still follow normal guards. Frontend history fallback is separate
and never substitutes for CORS, Auth or backend authorization.

## Path Parameters

Native pattern syntax is shared through the provider contract:

| Pattern | Value |
| --- | --- |
| /users/{id} | req.PathValue("id") |
| /files/{path...} | req.PathValue("path"), including remaining slashes |
| /users/current | Static route, more specific than /users/{id} |
| /users/{$} | Exact trailing-slash root |

Use standard `http.Handler` and Request.PathValue; no chi.URLParam or
httprouter.Params is exposed. ServeMux unescapes individual path segments, so
`/users/a%2Fb` can produce id `a/b`. Do not perform a second URL decode and assume
parameters contain no slash. Validate application resource identifiers explicitly.
Malformed URL escapes are rejected by Go's HTTP URL parser; malformed registered
wildcards are returned as configuration errors from Finalize.

GET includes HEAD unless an explicit HEAD route wins. Unsupported methods return
405 with native Allow; OPTIONS is explicit and does not call GET. `/users/` is a
subtree and may redirect `/users`; use `/users/{$}` for an exact slash root.
Root `/` is also a subtree. Group empty route path preserves the exact prefix,
whereas `"/"` adds subtree behavior. Native Go 1.27 canonical redirects use 307.
An existing matching route may avoid the redirect entirely.

Use `Router.UseMatched` to install shared authentication middleware that needs the resolved route name, template or tags. It runs before inherited group middleware and the security guard for each registered route. For example, an application can tag machine-accessible secure groups and keep its remaining routes on browser sessions.

Matched RouteInfo metadata is attached once before group middleware. RouteName,
RoutePattern and IsSecure read typed context without route-table scans. RouteInfo
returns an owned Tags slice. Global middleware runs outside matching and has no
matched metadata through ordinary accessors. Global RequestLog collects matched
metadata separately after dispatch; unmatched/405/redirect records have empty
route fields. See [the provider's HTTP contract](stdlib/README.md).

## Static Files

Static resources are explicitly Public. Secure groups reject these helpers rather
than silently making an exception. GET includes HEAD; standard ServeContent
provides content types, conditional requests and byte ranges.

### Confined disk roots

```go
root, err := os.OpenRoot("./public")
if err != nil { return err }
// The application closes root only after all requests finish.
if err = r.AddPublicDir("/assets", root); err != nil { root.Close(); return err }
if err = r.AddPublicFile("/", root, "index.html"); err != nil { root.Close(); return err }
if err = r.AddPublicFile("/download", root, "guide.pdf"); err != nil { root.Close(); return err }
if err = r.SetFavicon(root, "favicon.ico"); err != nil { root.Close(); return err }
```

`AddPublicFile("/", root, "index.html")` serves GET/HEAD `/` directly with no
redirect. It registers the exact-root pattern `/{$}`, never a subtree or
catch-all. On a group it matches only that group's trailing-slash root. API,
health, unknown routes, native 405 and unmatched SPA behavior remain independent.
Other trailing-slash single-file patterns still reject registration.

The creating application owns `root.Close()` after server shutdown. Router never
closes or replaces it. Files are opened and closed per request; single files are
also checked at registration. Missing/unreadable files become safe 404 responses
at request time; invalid registration returns ErrInvalidRoute.

Disk helpers require `*os.Root`, not os.DirFS. Root confines access to the
designated filesystem tree, including attempts to escape through symlinks. It
does not freeze file contents or guarantee protection against every concurrent
modification inside that tree. Router rejects symlink components when inspected,
but that inspection and the subsequent open are separate operations: an attacker
with write access could replace an inspected regular file with an alias to a
hidden file still inside the root, or change its contents. Root confinement alone
cannot prevent that in-root disclosure. The router serves live files, not content
snapshots.

Keep the asset tree controlled by trusted application code. Root also does not
protect against privileged mount changes or secrets deliberately hard-linked
inside it. Never expose an adversarially writable tree or the project root.
See [os.Root guarantees](https://pkg.go.dev/os#Root).

### Directory and file policy

Mount prefixes are nonroot literal group prefixes without a trailing slash.
`/assets` redirects natively to `/assets/` (307), but `/assets/` returns 404.
Directory listings and automatic index.html are disabled. Explicit
`/assets/sub/index.html` is allowed. Hidden components (including .env and .git),
dot traversal, backslashes and invalid fs paths are denied; symlinks are denied
when inspected, subject to the concurrent-modification limits above. Escaped
separators are evaluated after native URL decoding and cannot escape the root.
Regular files only are served. `X-Content-Type-Options: nosniff` is set.

Native canonical redirects may clean literal `..` before the static handler;
they serve no file. Encoded traversal is rejected by the static path checks.
Missing static resources use the standard 404, not the router-level unmatched
SetNotFound handler. Static mounts inherit ordinary global/group middleware.
TLS/HSTS policy belongs to the application, not an unconditional file helper.

### Embedded files

`AddPublicFS(prefix, embed.FS, subdirectory) error` uses an embedded asset tree.
Empty subdirectory selects its root; a nonempty subdirectory must be a safe fs
path. The same hidden-file, listing and index policy applies. The API deliberately
accepts embed.FS rather than arbitrary filesystem implementations with unknown
confinement guarantees. Embedded data has no Close lifetime. To explicitly serve
one embedded file at a special URL, register a Public handler using native
ServeContent and a controlled embedded resource; there is no asset framework.


### SPA navigation and missing files

Use [SetSPAFallback](#spa--frontend-history) for client-side history navigation.
It is separate from static serving and does not replace SetNotFound. Register
actual files/assets explicitly; unknown extensionless HTML navigation may then
receive the configured index, internally with 200, only when no route matched.
Missing JavaScript, CSS, images, dotted filenames and excluded asset prefixes
never receive the SPA shell. A static mount that matched but could not find its
file returns its own 404, even for an extensionless path with Accept text/html.
Do not mount a root catch-all file server and expect its 404 to trigger fallback.
The fallback snapshots one validated index from a trusted fs.FS during
configuration; static file routes continue reading live assets as documented above.

## SPA / Frontend History

`SetSPAFallback(SPAOptions) error` opts into a public HTML shell for client-side
navigation, using the standard browser History API. It composes with the existing
SetNotFound hook without adding a catch-all route or changing route precedence.
Ordinary unmatched requests keep their existing behavior unless this method is
called successfully before Finalize.

### SetSPAFallback and options

```go
err := r.SetSPAFallback(router.SPAOptions{
    FS: frontend, // fs.FS rooted at the built frontend distribution
    Prefix: "/app", // empty or "/" deploys at the site root
    ExcludePrefixes: []string{"/rpc", "/metrics", "/app/downloads"},
})
if err != nil { return err }
```

| Field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| FS | fs.FS | required | Trusted source such as embed.FS, fs.Sub, or os.Root.FS; nil/typed-nil rejected |
| Index | string | index.html | Relative nonhidden regular file, readable, 1 byte–1 MiB; no traversal, absolute path or backslash |
| Prefix | string | / | Literal frontend scope; other prefixes begin with / and have no trailing slash, wildcard, escape, dot segment, query or fragment |
| ExcludePrefixes | []string | additive | Absolute URL namespaces; same literal prefix rules; empty/root exclusions rejected |

`/api` and `/assets` are always excluded. With Prefix `/app`, `/app/api` and
`/app/assets` are also always excluded. Explicit exclusions add to these defaults;
they cannot remove them. Matching respects segment boundaries: `/api` excludes
`/api` and `/api/users`, while `/apiary` remains eligible. `/app` includes `/app`
and `/app/users`, while `/application` is outside the frontend scope.

Configuration reads only Index, with a 1 MiB bound, and copies its contents and
exclusion options. Missing, unreadable, empty, oversized, hidden or nonregular
indexes fail with ErrInvalidRoute. Symlinks are rejected when the FS supports
ReadLinkFS inspection. Source errors are reported without filesystem path details.
Failed configuration preserves a previous valid snapshot. Repeated successful
calls replace it before finalization; calls during/after Finalize return
ErrFinalized. No file, worker or server lifetime is transferred to Router.

The snapshot is immutable after configuration. No filesystem is consulted during
requests, and changes to the source files do not reload the compiled shell.
SetSPAFallback holds no router mutex while calling application filesystem code;
if Finalize wins during that read, publishing the late snapshot is rejected.

### HTML navigation eligibility

All of these conditions must hold:

- The provider found no route for the request, with a native 404 outcome.
- Method is GET or HEAD.
- The path is inside Prefix and outside every exclusion.
- The decoded path is extensionless: no dot anywhere in its components, percent
  residue, backslash, control character or repeated separator. Encoded separators
  are rejected. This deliberately excludes dotted client-side route names too.
- Accept explicitly permits text/html with a positive quality, preferred over any
  JSON/+json or text/event-stream alternative. Wildcards alone do not qualify;
  invalid or contradictory HTML qualities decline fallback.
- If present, Sec-Fetch-Mode is navigate and Sec-Fetch-Dest is document or iframe.
  X-Requested-With is absent. Fetch, AJAX and subresource requests do not qualify.

For eligible navigation the configured index is written internally with status
**200**, `Content-Type: text/html; charset=utf-8`, nosniff, no-cache and the full
Content-Length. HEAD has identical headers without a body. No redirect or request
URL mutation occurs: `/app/users/42?tab=profile` stays that URL in the browser.
Range and conditional request headers do not turn this shell response into a
partial response or 304; it is a complete navigation response.

Requests that do not qualify delegate to the current SetNotFound handler, or
standard HTTP 404 if none was configured. A custom NotFound handler remains
responsible for its own status/body. SetNotFound can be called before or after
SetSPAFallback; neither setter replaces the other's configuration.

### Unmatched paths versus matched-handler 404s

Fallback is invoked only by the provider's unmatched 404 hook. It never rewrites:

| Request outcome | Behavior |
| --- | --- |
| GET /app/users/42, HTML navigation, no matching backend route | Internal index, 200 |
| GET /api/unknown | Normal/custom unmatched 404 |
| GET /missing.js or /assets/missing | Normal/custom unmatched 404, never the SPA shell |
| POST/PUT/PATCH/DELETE to an unknown URL | Normal/custom unmatched 404 |
| Unsupported method on a registered URL | Native 405 and Allow |
| Matched backend handler returning 404 | That handler's response remains intact |
| Matched static-file handler missing an extensionless file | Static 404 remains intact |
| Matched Secure route denying authentication/authorization | Original 401/403/500, guard and policy unchanged |
| Native canonical-path or subtree redirect | Native 307 remains intact |

A GET `/` route is a ServeMux subtree. If it matches all frontend paths and then
returns 404, the fallback cannot run. Use exact `/{$}` when defining an exact root
route, and mount assets at explicit paths such as `/assets/`. Do not add another
Public catch-all to implement history fallback. Client routes containing dots
need another explicit application strategy; do not weaken missing-asset handling
by treating all requests as navigation.

Global middleware wraps fallback responses, including global RequestLog and
application security headers. Group middleware still applies only to matched
registered routes, not unmatched frontend scope prefixes. SPA does not fabricate
route metadata; global logs have empty route_name/route_pattern and the actual
200/404/etc. status. Sensitive URLs, queries, credentials and bodies are not logged.

### Browser history at the site root

Client applications can navigate with the browser History API. They own URL
matching and rendering after loading the public shell:

```js
history.pushState({}, '', '/employees')
// Render the corresponding view and handle popstate in application code.
```

In Go, embed an already-built distribution. Static HTML and plain JavaScript work
without a build step; the Go module requires no frontend tooling:

```go
//go:embed dist
var built embed.FS

func frontendRouter() (http.Handler, error) {
    frontend, err := fs.Sub(built, "dist")
    if err != nil { return nil, err }
    r, err := router.New(stdlib.Name, stdlib.Options{})
    if err != nil { return nil, err }
    if err = r.AddPublicFS("/assets", built, "dist/assets"); err != nil { return nil, err }
    if err = r.SetSPAFallback(router.SPAOptions{
        FS: frontend,
        ExcludePrefixes: []string{"/rpc", "/metrics"},
    }); err != nil { return nil, err }
    return r.Finalize()
}
```

Imports are embed, io/fs, net/http, Gomnium router and router/stdlib. Keep the
actual generated frontend assets in the application's dedicated distribution
root. Other public files such as favicon.ico need explicit static routes; missing
file requests are never filled with the shell.

### Browser history under /app

Configure client navigation and the public asset base to
`/app/` so script, stylesheet and image URLs resolve under that prefix. Set Go's
Prefix to `/app` and mount assets at `/app/assets`:

```go
if err := r.AddPublicFS("/app/assets", built, "dist/assets"); err != nil { return nil, err }
if err := r.SetSPAFallback(router.SPAOptions{
    FS: frontend,
    Prefix: "/app",
    ExcludePrefixes: []string{"/app/rpc"},
}); err != nil { return nil, err }
```

`/app` and `/app/` can both render the shell without changing the requested URL.
Use absolute build-base URLs, not relative assets that depend on the current
nested navigation path. The [compiled embedded example](spa_example_test.go)
verifies status, response type and URL preservation.


### Filesystem-backed distributions

```go
root, err := os.OpenRoot("./public-dist")
if err != nil { return err }
if err = r.SetSPAFallback(router.SPAOptions{FS: root.FS()}); err != nil {
    root.Close()
    return err
}
// The shell has been copied; if no static routes also use root, it can close now.
if err = root.Close(); err != nil { return err }
```

Use an application-owned os.Root for disk containment, rather than assuming
os.DirFS is a sandbox. Arbitrary fs.FS implementations are trusted inputs, not a
security boundary. Only the fixed validated index name is read; request paths
are never filesystem paths. Root does not freeze in-root data or prevent every
concurrent modification during configuration. If asset routes share that root,
keep it open until requests finish. See [Static Files](#static-files).

### Security and limitations

The SPA shell is explicitly **public**. Client navigation guards and client-side
routes do not authenticate users or authorize backend operations. Keep APIs in
explicit backend namespaces and exclude every custom namespace, including unknown
URLs under it. Request headers are navigation hints, not proof of identity;
Router cannot infer arbitrary extensionless API URLs outside configured
exclusions. Matched backend routes always take priority and keep their guards.

With opt-in SPA configuration the stdlib provider uses the existing unmatched
hook, which retains an extra native lookup on matched requests just like custom
NotFound. Disabled SPA retains the existing single-dispatch default path. No
matching engine, Auth provider, asset framework or frontend application is added.
Client-side unknown navigation paths intentionally receive 200 and should render
a frontend NotFound view; there is no server-side client route manifest or SSR.


### CORS interaction

[Optional CORS](middleware/cors/README.md) validates preflight against registered
backend route/method patterns and stops before Auth/application handlers. Unknown
preflights return native errors with no grant; they never invoke this fallback,
even when Accept permits HTML and the path is extensionless. Valid preflight does
not authenticate the subsequent API request. Register explicit API routes, retain
their guards and keep all backend namespaces excluded from frontend navigation.

## Custom Router Providers

Implement one small interface:

```go
type Provider interface {
    Compile([]router.Definition, http.Handler) (http.Handler, error)
}
```

The second argument customizes unmatched paths; nil selects native 404 behavior. Definition has Method, Pattern
and Handler. Gomnium has already resolved group prefixes, security, middleware,
identity publication and route metadata. Do not add a second group API, guard
system, Registry or dependency injection container.

### Registration

Your public provider package defines its own Options and constructor:
`New(Options) (router.Provider, error)`. Register the typed factory from init with
`router.MustRegister("provider-name", New, decode)`. Decode may be nil; otherwise
it converts map[string]any to Options without framework knowledge of TOML/JSON.
Validate both typed and decoded values in New. Imports must not construct runtime
instances, start workers, open files or establish connections. Factories must
support concurrent independent construction. Nil and typed-nil results are rejected.

Users normally import your package for typed options, or blank import it when
provider-specific types are unnecessary. Constructor and decoder errors preserve
their errors.Is identity through Registry. See the
[stdlib implementation](stdlib/stdlib.go) as the minimal working provider.

### Compilation contract

Compile into a fresh table and publish only on complete success. Do not mutate
or retain the input definitions slice. Return configuration errors, not panics,
for invalid or conflicting patterns. Recover only the matching library's expected
registration panic at the boundary; never reclassify application handler panics.
Do not start a listener or background tasks. Returned handlers must be safe for
concurrent requests and must preserve native request contexts.

Preserve the shared modern method/path contract: native parameter syntax with
Request.PathValue, GET including HEAD, explicit HEAD/OPTIONS, subtree versus exact
slash roots, precedence/conflicts, redirects, 404 and 405 with Allow. Custom
NotFound must not swallow method mismatches. Host-specific patterns are not part
of Router v1. Any future unavoidable deviations need design review and explicit
documentation rather than silently changing policy.

### Reusable tests

Call `routertest.Run(t, func(t *testing.T) *router.Router { ... })` with a fresh
router factory. This exercises routing, groups, inheritance, rejecting guards,
HEAD/OPTIONS, metadata, files, atomic finalization and concurrency. Add your own
option validation, invalid/conflicting pattern, writer capability and provider
panic-boundary tests. Test init/blank imports from separate packages.

Run the race detector and per-production-package coverage. Routertest and
private testing fixtures execute but are excluded from production instrumentation.
There is no provider-owned shutdown contract in v1; do not introduce resources
requiring managed teardown without a separate design review.

## Migration from Gofer Router

Historical references remain available at
[Gofer router source](https://github.com/patrickascher/gofer/tree/master/router)
and [Gofer router documentation](https://patrickascher.github.io/gofer/reference/go/router/).
The read-only local legacy implementation, provider, middleware and tests were
reviewed for this module. Gomnium does not depend on or copy Gofer's implementation.

### API mapping

| Gofer concept | Gomnium Router v1 |
| --- | --- |
| router.New(JSROUTER, nil) | router.New("stdlib", stdlib.Options{}) |
| Provider registration with manager and interface{} | Typed Registry factory returning Provider |
| AddPublicRoute(NewRoute(...)) | AddPublicRoute(method, path, http.Handler, RouteOptions) |
| AddSecureRoute(NewRoute(...)) | AddSecureRoute(...), or helpers in SecureGroup |
| SetSecureMiddleware | SetGuard with explicit identity/rejection/error result |
| AllowHTTPMethod | Explicit registration per method; no mutable global method toggle |
| NewMapping / method-action reflection | Native handlers, closures and explicit method registration |
| Route-specific middleware chain | RouteOptions.Middleware with standard http.Handler signature |
| NewMiddleware / Append / Prepend | Use in wrapping order; first middleware is outermost |
| AddPublicFile / AddPublicDir | Same names with confined application-owned os.Root |
| SetFavicon | SetFavicon(root, name) |
| SetNotFound | SetNotFound returning configuration error; 405 preserved |
| Routes | Owned Route snapshots without mutable internal definitions |
| RouteByPattern(pattern) | RouteByPattern(method, completePattern) |
| ActionByPatternMethod | RouteByName or typed Route metadata; no controller dependency |
| Handler() | Finalize() (http.Handler, error), explicit atomic compilation |
| String context PATTERN / PARAMS / ACTION | Typed RouteInfo helpers and Request.PathValue |
| Catch-all key/value guessing | Native {path...} string; application validates its format |
| Per-request linear action lookup | Metadata attached once; constant-time context access |
| JWT/refresh middleware | Separate future Auth implementation of Guard |
| RBAC coupled to JWT claims | Separate future policy in Guard using named metadata |
| Request logger Manager + custom writer | Injected native slog + capability-preserving httpsnoop |
| Missing groups/versioning | Arbitrarily nested Group/SecureGroup and sibling versions |

### Deliberate changes

Native ServeMux replaces Julien Schmidt's router because Go 1.27 already provides
method routing, wildcards, path parameters and documented precedence. No third-party
matching dependency or custom routing tree is needed. Native subtree/redirect/HEAD
semantics differ from Gofer and are documented and regression-tested. In Go 1.27
canonical/subtree redirects use 307. OPTIONS is explicit rather than automatically
forwarded to a handler or treated as authentication.

Gofer exposed mutable route slices and string context keys, coupled routes to
controller reflection, guessed wildcard key/value pairs and looked up actions by
scanning patterns during requests. Gomnium uses copied metadata, typed context,
standard handlers and a frozen compiled table. Duplicate names and method/path
pairs return errors; conflicting registrations cannot publish a partial router.

Gofer's required secure middleware becomes a fail-closed Guard contract with
nonempty identities, safe 401/403/500 mapping and a rejecting-guard suite. Secure
group descendants cannot downgrade to Public. Authentication and authorization
stay separate from matching; no JWT cookie refresh or production RBAC is copied.
Outer middleware remains trusted, and merely installing middleware is never
proof that authentication happened.

Gofer's file helper used http.Dir with path-based listing suppression and
unconditional HSTS/frame headers. Gomnium confines disk access using os.Root,
rejects hidden/traversal/symlink paths, disables directories/indexes, supports
embed.FS and leaves TLS/security-header policy to the application. Root ownership
and asset-tree constraints are explicit. Logger output omits raw URLs, addresses,
credentials and panic values. No automatic panic-to-client response is installed.


### Descriptions in the route catalog

Supply `router.RouteOptions{Description: "List registered jobs"}` when registering a handler. Controller-bound routes also report their controller ID. If the route omits a description, the controller binding uses the action help text, falling back to its label. The role editor shows the description beside its HTTP method and grid operation in the Description column.
