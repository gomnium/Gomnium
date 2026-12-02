# CORS Middleware

`github.com/gomnium/gomnium/router/middleware/cors` provides optional CORS policy
using standard `func(http.Handler) http.Handler` middleware. It validates exact
HTTP(S) origins, methods and requested headers, supports credentials, and handles
preflights against Gomnium's actual route table before guards. It has no Registry,
Auth/JWT/RBAC or concrete routing-provider dependency. Nothing is enabled by import.

## Quick start

```go
crossOrigin, err := cors.New(cors.Options{
    AllowedOrigins: []string{"https://app.example"},
    AllowedMethods: []string{"GET", "HEAD", "POST"},
    AllowedHeaders: []string{"Authorization", "Content-Type", "X-Request-ID"},
    ExposedHeaders: []string{"X-Request-ID"},
    AllowCredentials: true,
    MaxAge: 10 * time.Minute,
})
if err != nil { return err }
if err = r.Use(crossOrigin); err != nil { return err }
```

Imports are time, Gomnium router and router/middleware/cors. Construct r using
[Router.New](../../README.md#quick-start), configure its guard/routes and Finalize.
The [complete executable example](example_test.go) demonstrates **204 preflight,
401 actual request** with an intentionally rejecting guard and no credential secret.

`New(Options) (router.Middleware, error)` validates and snapshots options. Invalid
fields return ErrInvalidOptions through errors.Is without printing configured
values. No I/O, worker, global policy/default, provider registration or new
third-party CORS dependency is introduced. A middleware value may be reused by
independent routers; configuration maps/slices are private and immutable.

## Configuration reference

| Field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| AllowedOrigins | []string | none | Exact HTTP(S) origins, scheme + host + optional port; empty denies all Origin-bearing requests |
| AllowedMethods | []string | GET, HEAD | Explicit uppercase HTTP tokens; no TRACE, CONNECT or wildcard; GET does not implicitly grant CORS HEAD |
| AllowedHeaders | []string | none | Case-insensitive names allowed in Access-Control-Request-Headers; explicit Authorization/Content-Type for bearer/JSON requests |
| ExposedHeaders | []string | none | Additional response headers available to browser JavaScript; Set-Cookie/Set-Cookie2 and wildcards rejected |
| AllowCredentials | bool | false | Permit browser credential mode, only with exact origins |
| MaxAge | time.Duration | 0 (omitted) | Preflight permission cache duration, whole seconds, 0 through 24h; browsers may impose shorter limits |

Origin matching never uses substring, regex or suffix wildcard rules. DNS case
is canonicalized; scheme, authority, port and a trailing DNS dot must otherwise
match the configured origin. Port omission differs from an explicit port; configure
the serialized Origin that the browser sends. ASCII/punycode DNS names and bracketed
IPv6 are accepted. Paths (including a trailing /), userinfo, query, fragment,
opaque `null`, invalid hosts/ports and IPv6 zones are rejected. Plain HTTP is
supported for explicit deployments such as `http://localhost:5173`; production
transport/security policy remains application-owned.

A sole AllowedOrigins `[]string{"*"}` explicitly permits valid HTTP(S) origins
without credentials. Combining it with credentials or other origins fails
construction. Method/header/exposed-header wildcards are deliberately unsupported.
Headers are canonicalized and deduplicated; option slices are not retained.

## Global, group and nested usage

Global CORS wraps every registered route and appropriate actual error responses:

```go
if err := r.Use(crossOrigin); err != nil { return err }
```

For API-only policies, install on groups instead. No duplicate OPTIONS routes are
needed:

```go
api, err := r.Group("/api")
if err != nil { return err }
v1, err := api.Group("/v1")
if err != nil { return err }
v2, err := api.Group("/v2")
if err != nil { return err }
if err = v1.Use(versionOneCORS); err != nil { return err }
if err = v2.Use(versionTwoCORS); err != nil { return err }
users, err := v1.SecureGroup("/users")
if err != nil { return err }
if err = users.GET("", listUsers); err != nil { return err }
```

Ordinary child groups inherit middleware. A deeper group may add another policy;
all applicable policies must allow the origin, method and requested headers.
Policies combine conservatively rather than overriding an outer decision:

- Credentials require every policy to permit credentials.
- Exposed response headers are the intersection of each policy's list.
- MaxAge is the minimum, including zero (omit).
- Allow-Origin is `*` only when every applicable policy is wildcard; otherwise it
  reflects the single validated request Origin.

An empty-origin policy on a child group denies cross-origin access there, including
preflight, even beneath a globally permissive policy. It is a CORS scope exclusion,
not a backend authentication boundary. Paths outside configured CORS scopes cannot
obtain a successful preflight grant. Sibling version policies remain independent.

Install the returned middleware directly with Router.Use or Group.Use. Hiding it
inside an opaque custom middleware wrapper can hide the private preflight capability;
requests then fail closed. RouteOptions.Middleware runs after authentication and
cannot handle preflight safely, so Finalize rejects CORS installed there.

## Genuine preflight and native routing

A genuine preflight has OPTIONS, a nonempty Origin and a nonempty
Access-Control-Request-Method. Router's private middleware capability enables
requested-method matching using the same compiled provider. It does not register
catch-all/duplicate OPTIONS routes, create another matcher or change Provider or
Registry interfaces. Group middleware observes OPTIONS with the target route's
metadata and native PathValue parameters. Guards and route/application middleware
never run during handled preflights.

CORS validates Origin, requested method and requested header names. Every inherited
middleware must reach the matched route's terminal boundary; only then can the
response carry a grant. A premature 2xx infrastructure short circuit cannot fabricate
a successful grant when the CORS middleware is participating.

| Outcome | Status / headers |
| --- | --- |
| All policies allow a real matching route | 204, no body, CORS grant |
| Disallowed origin/method/requested header, or no policy on selected route | 403, no permissive CORS headers |
| Invalid/multiple Origin, invalid/multiple requested method, malformed requested header list | 400 when validation is reached, no grant |
| Unknown requested path | Native 404, no grant, no custom NotFound or SPA fallback invocation |
| Path exists but requested method does not | Native 405 and Allow, no grant |
| Noncanonical/subtree-root request | Native 307 redirect, no grant; use the canonical URL |
| Ordinary OPTIONS missing Origin or requested method | Existing OPTIONS handler/guard or native 405; no CORS grant |

Matching can reject a request before a group policy runs, so malformed requests
to unknown group paths may retain native 404/405 instead of a policy 400/403.
Native Allow can include methods supplied by overlapping parameterized routes;
CORS does not replace ServeMux's precedence or method computation.

A route pattern is not a resource-existence or business-permission check. A matching
wildcard can pass preflight even when its handler would later return 404/403. Router
does not execute that handler, read static files or run Auth to discover those
outcomes during preflight. Scope APIs using explicit registered paths and policy.
No enabled CORS middleware means ordinary native routing is unchanged. Standalone
actual-request wrapping works with net/http, but genuine preflights outside
Gomnium Router fail closed because path/method existence cannot be verified.

## Actual requests and response headers

For Origin-bearing actual requests, malformed origins return safe 400; disallowed
origins/methods return 403 before inner handlers. Permitted requests continue
through the existing guards and application. Authentication failures keep their
401/403 status and carry the allowed CORS headers so the frontend can read them.
Missing Origin does not imply an authentication exemption: it passes through
normal routing/guards without a CORS grant. Origin-bearing requests are checked
even when the origin equals the backend address; list that origin explicitly if
your same-origin browser operations send Origin. No proxy-header trust is inferred. Ordinary OPTIONS also keeps its normal
HTTP behavior without permission headers, even if it includes Origin.

Successful preflight emits the validated Origin (or explicit wildcard), optional
Allow-Credentials `true`, the single requested/registered method, only requested
allowed header names, and optional Max-Age in seconds. Actual responses emit
Allow-Origin, optional Allow-Credentials and configured Expose-Headers; they do
not emit preflight-only method/header/max-age grants. AllowedHeaders constrains
preflight requests, not ordinary browser-managed HTTP headers on actual requests.

Vary includes Origin, and OPTIONS adds Access-Control-Request-Method and
Access-Control-Request-Headers. Existing Vary tokens and `Vary: *` are preserved
without adding duplicate tokens. Inherited policies share one response owner,
which clears stale/conflicting Access-Control-* fields and writes a single
consistent result at header commit. Denied requests never receive those grants.
Do not combine this middleware with manual or independent CORS header writers.

The already-pinned httpsnoop response wrapper preserves optional writer interfaces,
streaming, io.ReaderFrom, flushing, upgrades and ResponseController unwrapping.
It does not isolate application panics or control headers manually written to a
hijacked connection. No requests, bodies, credentials or policy values are logged.

## Middleware ordering

Configure global recovery/correlation/logging outside CORS, then inherited CORS
policies, then the existing guard and route middleware:

1. Recovery and request correlation; optionally safe RequestLog.
2. CORS and route-aware preflight handling.
3. Authentication and authorization in Guard.Check.
4. Route middleware that assumes a validated identity.
5. Application handler.

All existing global/parent/subgroup wrapping order is preserved. Valid preflight
terminates at a private boundary before steps 3–5. Actual requests execute them
normally. Use SetGuard for authentication/authorization; an authentication
middleware placed outside group CORS would still run before that group policy. Outer middleware is trusted infrastructure and must not serve protected
data or commit responses before its inner policy/guard layers.

## Browser fetch example

For a frontend at `https://app.example` calling `https://api.example`, list the
frontend Origin exactly. Development can use a separate explicit policy for
`http://localhost:5173`; do not enable arbitrary origins for production.

```js
const response = await fetch('https://api.example/api/v1/users', {
  method: 'POST',
  credentials: 'include',
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ displayName: 'Example' }),
})
if (response.status === 401) {
  // Show the application's sign-in flow. CORS success did not authenticate.
}
```

Configure POST and Content-Type on the backend policy; allow credentials only
when the frontend needs cookies or another credentialed fetch mode. Browser cookie
SameSite/Secure rules still apply. Bearer tokens need explicit Authorization in
AllowedHeaders; that does not itself validate a token or require cookie credentials.
[SPA history fallback](../../README.md#spa--frontend-history) remains separate: it never supplies HTML or
permissions for CORS preflights, including unknown extensionless API paths.

## CORS, CSRF and security limits

CORS controls browser access to cross-origin responses. It does not protect an
endpoint from nonbrowser clients, authenticate users, validate JWTs or enforce
business authorization. Never use Origin as an identity or permission claim.
Actual Secure requests always require their configured guard.

Cookie-based authentication still needs an appropriate CSRF policy, for example
native [http.CrossOriginProtection](https://pkg.go.dev/net/http#CrossOriginProtection),
SameSite and application checks. Cross-origin credential permission is not a CSRF
solution, and CORS preflight caching is not authentication caching. Bearer APIs
and cookie sessions have different threat models. Wildcard credentials, opaque
origins and permissive substring matching are intentionally unavailable.

See the [Fetch CORS protocol](https://fetch.spec.whatwg.org/#http-cors-protocol)
for browser semantics. Browser-enforced forbidden headers remain unavailable even
when a server tries to expose them. PNA/Access-Control-Allow-Private-Network and
WebSocket Origin policies are not implemented by this HTTP CORS middleware.

## Verification

Reusable routertest contracts exercise global/group/nested usage, independent
version policies, actual guard rejection, route/method validation, wildcard
parameters, native redirects/Allow, unknown paths, SPA isolation and parallel
requests. Local tests add configuration, exact origins/ports, credentials,
wildcards, response ownership, Vary and streaming/interface checks.

```sh
make verify MODULE=router
make coverage MODULE=router
go test -race ./router/...
make verify
```

CORS and private preflight coordination are production code and remain in the
per-package coverage denominator. Routertest/private fixtures execute but are
excluded from instrumentation. No Docker or external service is needed.
