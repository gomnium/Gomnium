# stdlib Router Provider

`github.com/gomnium/gomnium/router/stdlib` registers the `stdlib` factory. Each
construction returns an independent compiler using native Go 1.27 ServeMux.
No third-party matching library, matching tree or network server is introduced.

## New and Options

```go
r, err := router.New(stdlib.Name, stdlib.Options{})
if err != nil { return err }
if err = r.GET("/users/{id}", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
    fmt.Fprint(w, req.PathValue("id"))
})); err != nil { return err }
h, err := r.Finalize()
if err != nil { return err }
_ = h // inject into an application-owned http.Server
```

See [Router quick start](../README.md#quick-start) for complete imports.

| Option | Type | Default | Validation |
| --- | --- | --- | --- |
| Options | struct{} | zero | Typed options only; maps/nil/wrong types rejected by Registry |

`stdlib.New(Options{}) (router.Provider, error)` constructs a compiler directly.
Ordinary import enables typed options; blank import also registers its factory.
Provider names are case-insensitive. No import constructs a router instance.

## Compile and errors

The provider's single operation is
`Compile([]router.Definition, notFound http.Handler) (http.Handler, error)`.
Definitions have Method, Pattern and already-policy-wrapped Handler. Grouping,
metadata, identity and middleware stay in the provider-neutral package.
A nil notFound selects native 404 behavior; a nonnil handler customizes unmatched
paths only. Router.New passes nil unless SetNotFound was called.
Compilation creates a fresh ServeMux. Expected invalid/conflicting Handle
registration panics become returned configuration errors; arbitrary handler
panics propagate during requests. Failed compilation exposes no partial mux.

## Native HTTP semantics

| Pattern | Behavior |
| --- | --- |
| GET /health | GET plus HEAD |
| HEAD /health | Overrides implicit HEAD; cannot downgrade Secure GET |
| GET /users/{id} | One segment, available as req.PathValue("id") |
| GET /files/{path...} | Remaining subtree; wildcard must be last |
| GET /users/ | Whole subtree, including its root |
| GET /users/{$} | Exact trailing-slash root |
| OPTIONS /users | Explicit handler; no implicit CORS grant |

Escaped path components follow native segment-unescaping behavior: an escaped
slash may be part of one parameter. Native static/wildcard precedence decides
which explicitly classified route is selected. Distinct overlapping patterns may
conflict when neither is more specific. Different methods can share a pattern.
Unknown paths return 404; known paths with unsupported methods return 405 and
native Allow. OPTIONS is not synthesized to invoke GET or protected handlers.

Go 1.27 ServeMux redirects subtree roots and noncanonical paths with **307**,
preserving method/body. Redirects do not execute a route guard or application
handler; following the redirect performs matching and guard checks again.
An existing exact match can prevent an otherwise expected subtree redirect.
The provider requires modern mux behavior; do not set GODEBUG=httpmuxgo121=1.
See [native ServeMux documentation](https://pkg.go.dev/net/http#ServeMux).

Without SetNotFound, SPA fallback or route-aware CORS, Compile dispatches directly to a private ServeMux.ServeHTTP.
The returned handler keeps the mutable mux inaccessible after finalization.
Every request uses one native dispatch, preserving PathValue, method mismatches, Allow
headers, canonical redirects and native 404s without a preliminary Handler lookup.

Custom NotFound replaces only the native unmatched 404. Its optional dispatch
wrapper still uses Handler followed by ServeHTTP for matches, preserving native
PathValue rather than reconstructing captures. Only native unmatched/error/
redirect responses use the small interception writer; matched application
responses are never wrapped by it, and application/file 404s remain untouched.
The extra lookup is confined to custom-NotFound configurations. No second matcher,
route scan or global request mutex was introduced.

The provider-neutral layer rejects every Secure GET/Public HEAD path overlap
before compilation, in either order, using native registration probes. This
additional security configuration rule does not change normal ServeMux matching.
Global RequestLog obtains matched metadata through a request-local collector;
404/405/redirect responses remain distinguishable by empty route fields.

## Tests and benchmarks

The suite runs `routertest.Run` plus provider-boundary and panic tests. It covers
native HEAD, OPTIONS, wildcard/escaped segments, subtree semantics, precedence,
405, redirects, failed compilation and security invariants. FuzzPatterns exercises
registration/finalization. Benchmarks include direct ServeMux baselines, Public,
Secure, parameters, inherited middleware and constant-time metadata access.

```sh
go test -race ./router/...
go test ./router/stdlib -run '^$' -bench BenchmarkRouting -benchmem
```

The application owns handlers, filesystem roots, logger and server lifecycle.
No Close method, listener, background task or external service is needed.


## SPA unmatched-path integration

SetSPAFallback composes a provider-neutral navigation filter with the existing
unmatched NotFound hook. The stdlib provider needs no alternate matcher or
catch-all registration: only its native unmatched 404 invokes that hook. Method
mismatches/Allow, native 307 redirects, static/handler-generated 404s and Secure
route denials remain intact. Opt-in SPA uses the existing custom-NotFound lookup
path; disabled SPA keeps the single-dispatch default. See
[SPA / Frontend History](../README.md#spa--frontend-history) for options, public-shell security limits,
strict request filtering and browser history deployment examples.


## Route-aware CORS preflight

Optional [CORS middleware](../middleware/cors/README.md) is compiled and coordinated
by Router independently of this provider. Genuine preflight uses the requested
method for native matching; the selected route restores OPTIONS before inherited
middleware and stops before guards/route handlers. No synthesized OPTIONS route
or alternate matching engine is added. Native parameters, precedence, 405/Allow
and redirects remain authoritative. Unknown preflights use safe 404 rather than
custom NotFound or SPA. Ordinary OPTIONS and actual requests keep their behavior.
CORS opt-in uses the existing unmatched hook path; disabled routers keep their
existing default dispatch. Provider and Registry APIs are unchanged.
