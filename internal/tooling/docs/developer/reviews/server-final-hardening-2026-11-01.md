# Server v1 final hardening — 2026-11-01

Status: implemented and locally verified; stop for owner source review. Real
PostgreSQL/Testcontainers execution remains a trusted dev/CI gate. Skeleton
Application and Gomnia CLI remain deferred. The workspace is a source export
without available Git metadata; no commit, merge, deployment or container was run.

## Startup protocol and readiness

No public API changed. Start finalizes existing bindings/Router, binds the real
listener, starts managed services and checks required dependencies. Its native
HTTP Serve goroutine must then complete an explicit listener accept/commit gate
before Running is published. A deadline-capable listener receives an expired
accept deadline; a timeout or real accepted connection confirms the probe, then
the deadline is cleared. A closed listener or fatal accept/deadline/reset error
fails startup with original errors.Is/As identity and no ready banner. An opaque
listener requires one real accepted connection, held until commitment. Startup
waits are bounded by caller context and server.init_timeout. Native TCP startup
needs no external request. No sleep, yield, polling proof or self-dial is used.

The expired deadline replaces/clears any previous accept deadline. Listener
ownership is exclusive: Options.Listener already explicitly transfers ownership
on successful New. Bare TLS/wrapper listeners that omit SetDeadline need a first
connection; the lifecycle guide shows explicit deadline forwarding when an
application wants request-independent startup. A probe cannot guarantee future
Accept operations, TLS handshakes or external reachability. Failure after
commitment remains a runtime failure, possibly concurrent with a ready snapshot.

Serve termination removes readiness under the lifecycle lock. Ready checks live
HTTP state both before and after dependency checks. Unexpected runtime failure
initiates cleanup even for Start-only applications. Run waits for failure;
Run/Shutdown preserve the serving error and joined cleanup errors. Startup rollback
drains any launched HTTP server before cleaning initialized workers/resources.
Native HTTP Shutdown remains the normal drain; force Close is only the fallback
on drain failure. Components/Scheduler/owned resources clean once in the existing
reverse order; borrowed database/cache/other infrastructure remains borrowed.
Concurrent Start/Run/Shutdown and repeated shutdown retain existing state contracts.

## Terminal output

The exact six-row Bold Gomnium artwork, cyan/blue/purple gradient, NO_COLOR and
custom-logo credit remain. Known widths too narrow for large art select fallback.
Full custom artwork is never wrapped, cropped or truncated. Only generated name
fallbacks, subtitles, metadata and credit wrap by Unicode grapheme display cells;
complete renderer SGR tokens are copied atomically. Below 12 measured columns a
minimal body shows name, explicit subtitle, address and short state; hidden failed
components still prevent success. Tests cover widths 4, 8, 20 and 40, every style,
colored/monochrome output, long Unicode text and fitting/nonfitting custom art.

Unknown dimensions use conservative fallback budgets; explicit unknown-width
large retains its existing 62-cell presentation. A single indivisible grapheme
wider than the physical terminal remains whole, potentially overflowing; fonts
and ambiguous-cell conventions can differ. At extreme widths even gomnium.dev
can wrap between graphemes, preserving all characters. No interactive appearance
or new platform/terminal support is claimed.

## Controller registration

Keep the existing API. The composition root gathers all package descriptors,
constructs one Server.NewBindings collection and passes it plus selected Router
groups/services to package registration functions. Each uses native Bind/Handle
with stable Controller/action IDs and resolved named routes. Executed people and
reports packages prove duplicate rejection, guards and finalization; unrelated
named routes cannot satisfy missing bindings. No new registry/helper, reflection,
DI container, route exposure or Auth/RBAC exception was introduced.

## Changed files

Production changes:

- server/server.go — serving state, rollback/drain integration, retained serving
  errors and documented Start semantics.
- server/http.go — handshake integration and live-loop readiness checks.
- server/serving.go (new) — accept/commit gate, serving termination and HTTP drain.
- server/banner.go — responsive body/fallback rendering and extreme-width summary.
- server/layout.go (new) — grapheme/SGR-safe generated text wrapping.
- server/logo.go — avoid invalid padding for an indivisible wide grapheme.

Tests/fixtures:

- server/serving_test.go, server/layout_test.go, server/packages_test.go (new).
- server/internal/testing/people/people.go and reports/reports.go (new executed
  private application registration fixtures).
- server/banner_test.go, server/logo_test.go and representative
  server/testdata/banner/compact.txt and plain.txt goldens.

Documentation:

- server/README.md, api.md, lifecycle.md, operations.md and routing.md.
- Matching generated docs/src/modules/server pages through existing allowlist.
- AGENTS.md, internal/tooling/docs/developer/status.md and this handoff.

No Router, Controller, Auth, ORM, Grid, Mailer or other core production package,
dependency version, verification exclusion rule, schema or migration changed.

## Executed verification

All following checks passed (Go 1.27.3 linux/arm64):

```sh
make verify MODULE=server
make coverage MODULE=server
go test -race ./server/... -count=1
go vet ./server/...
make verify MODULE=router
make verify MODULE=controller
make verify
go test -race ./server -run 'TestImmediately|TestOpaque|TestConcurrentStartRun|TestRunPropagates|TestStandard|TestOwnedNative|TestHandshakeProbe' -count=20 -timeout=90s
go test -race -tags=integration ./server/... -run '^$' -count=1
go vet -tags=integration ./server/...
go build -buildvcs=false -o internal/reports/server-final/minimal ./server/testdata/minimal
python3 internal/tooling/docs/docs.py sync
python3 internal/tooling/docs/docs.py check
python3 internal/tooling/docs/docs.py test
python3 internal/tooling/docs/docs.py build
python3 internal/tooling/docs/docs.py check-site
```

Handwritten production coverage: **server 1294/1348 statements, 95.99%**. The new
private internal/testing packages are executed by Server tests and excluded from
production instrumentation by the pre-existing general fixture policy. No new
coverage exemption was added. Full verification includes race, manifest/build and
dependency license policy checks. Docs: 35 regression tests, strict build with no
issues, 146 HTML pages/local links/assets checked. A private 127.0.0.1:8000
preview returned HTTP 200 with the updated lifecycle, routing and operations
sections; the preview process was then stopped. Scoped/full logs and coverage
artifacts live under ignored internal/reports/server-final and coverage/modules/server.

Tagged Go tests were compile-only: no integration test body was run. Actual
PostgreSQL/Testcontainers verification was not executed by restricted agent; no
Docker/sudo privileges were requested or changed. Unit tests exercise real native
HTTP/Router/Controller/Cache/Scheduler integration plus controlled listener/error
channels. Protocol goroutines and mock workers are joined explicitly; repeated
race stress passes without fragile sleep-based ordering assertions.
