# Auth v1 final hardening — 2026-10-29

Focused hardening preserves the existing Registry, provider capabilities, Local/OIDC/GitHub/LDAP implementations, application UserStore boundary, SCS session engine and Router classification. No dependencies or unrelated module APIs changed. This delivery stops for owner source review; it does not certify live identity-provider interoperability or deploy anything.

## 1. Exact issues fixed

- `recentUser` previously fetched only the account by ID; an enabled account could leave an old principal usable after its authenticating identity was removed. It now uses normal Service.Resume validation: current identity ownership, enabled status and optional store policy.
- Credential and browser verification can involve slow I/O. Linking now rechecks recency/identity/policy after that verification, before mutation.
- A separate read cannot protect a write from concurrent unlink/revocation. UserStore Link/Unlink now receive the authorizing SessionRecord. Their mandatory contract checks that actor atomically with the mutation, including ownership, enabled state, uninterrupted authorization/revocation history and unlink/relink of the same key. The test store implements those checks; production stores must implement equivalent transactional guarantees.
- Browser linking previously retained only a target account ID. Its transaction now retains the original actor and requires the same user, identity and authentication time at callback. Reauthentication or switching identity cannot silently authorize an older link flow. Timestamp comparisons use Time.Equal so serialized shared transactions do not fail due to monotonic-clock/location representation differences. Failed/revoked callbacks remain consumed.
- Local/LDAP-only services no longer require Transactions. Nil/typed-nil transaction stores are accepted at construction, while Begin/BeginLink/Complete return an actionable error wrapping ErrConfiguration: browser operations require Transactions. State, S256, nonce, expiry and atomic one-use consumption remain unchanged for configured browser flows.
- Session middleware no longer imposes no-store/no-referrer globally on unrelated safe Public assets. Public authentication endpoints explicitly use session.NoStore, including errors before session establishment. The Auth Secure guard, session changes, CSRF rejections and SCS backend errors retain no-store protection. Cookie and Origin restrictions remain unchanged.

## 2. Files modified or added

Runtime contracts and implementation:

- auth/auth.go
- auth/store.go
- auth/flow.go
- auth/provider.go
- auth/session/session.go
- auth/middleware/authentication/authentication.go

Fixtures, contracts, regression tests and compile-checked examples:

- auth/authtest/contract.go
- auth/internal/testing/memstore/store.go
- auth/internal/testing/example/example.go
- auth/auth_test.go
- auth/flow_internal_test.go
- auth/example_test.go
- auth/local/local_test.go
- auth/ldap/ldap_test.go
- auth/session/session_test.go
- **New:** auth/hardening_test.go
- **New:** auth/session/revocation_test.go
- **New:** auth/middleware/authentication/caching_test.go

Canonical documentation and instructions:

- auth/README.md
- auth/identity.md
- auth/linking.md
- auth/sessions.md
- auth/security.md
- auth/router.md
- auth/local/README.md
- auth/ldap/README.md
- auth/oauth.md
- auth/getting-started.md
- auth/custom-providers.md
- AGENTS.md
- This private review and the appended developer status entry.

Zensical pages were regenerated from the existing explicit allowlist. Generated pages remain ignored. No publication/navigation expansion or parallel documentation system was added. The existing root MIT license, dependency allowlist, go.mod/go.sum, provider algorithms/protocols, Router implementation and legacy source were preserved. Git metadata is unavailable to this execution environment; the file list comes from task-tracked edits, not an asserted Git diff. Runtime baseline/diff and verification logs are ignored under internal/reports/auth-hardening/.

## 3. New security regression tests

- `TestStalePrincipalSensitiveOperations`: unlink, same-key relink, reassignment, application revocation and disabled status; stale principals cannot link/unlink/begin a link; fresh verification can proceed where appropriate.
- `TestAtomicActorCheckAgainstConcurrentUnlink`: deterministic channel barriers put revocation after Service prechecks but before credential-link, unlink or browser-link writes. Store checks reject each stale actor and preserve the remaining method. Two Services share the same logical test store; no Service mutex supplies the guarantee.
- `TestBrowserLinkRevocation`: revocation before callback, during exchange, changed authentication and callback replay. No identity is linked on failure.
- `TestCredentialRevocationDuringVerification`: post-provider checks deny a principal revoked during credential verification.
- `TestOptionalSessionValidation`: policy success, revocation, provider/store outage and sanitized unexpected errors.
- `TestSerializedBrowserLinkSession`: JSON transaction round-trip preserves legitimate actor binding.
- `TestBrowserConfigurationRequired`: nil and typed-nil stores permit credential-only construction but every browser operation fails clearly.
- `TestLocalOnlyService` / `TestLDAPOnlyService`: actual Local and simulated-directory provider verification with no Transactions.
- Public reusable `authtest.RevokedActor`: atomic Link/Unlink reject a removed actor and reject it after same-key relinking. Existing store contracts now pass explicit actors and account for authorizing-identity removal during concurrent unlink.
- `TestConcurrentSCSRevocationSemantics`: deterministic logout and renewal tests, each with ordinary last-write-wins storage and with an application-advanced validation barrier. Tests demonstrate deleted-token denial before a stale commit, record resurrection after that commit, next-request barrier denial, token rotation and fresh-session behavior.
- `TestResponseCachingBoundaries`: Public assets with/without cookies, login success/failure, Public callback failure, missing/valid Secure sessions, logout, token replay, hostile/missing Origin and cookie restrictions.
- Existing SCS backend failure test additionally checks no-store. Existing complete simulated-OIDC/local/Router flows and all provider security regressions remain in the executed suite.

Normal tests need no live Google/Microsoft/GitHub/AD access or Docker. LDAP continues to exercise real local LDAPS/StartTLS handshakes alongside fake directory operations; OIDC continues to verify real local signatures and PKCE.

## 4. Public API changes and migration

```go
// Previous bare target ID becomes the trusted authorizing actor.
Link(context.Context, auth.SessionRecord, auth.Claims, time.Time) error
Unlink(context.Context, auth.SessionRecord, auth.Key) error

// Optional capability implemented alongside UserStore.
type SessionValidator interface {
    ValidateSession(context.Context, auth.SessionRecord) error
}

// Explicit HTTP caching policy for Public authentication endpoints.
func session.NoStore(http.Handler) http.Handler
```

Transactions is now optional in auth.Options for credential-only use. Browser Transaction adds `LinkSession auth.SessionRecord`. Preserve it in shared transaction serializers. Restart pending link transactions written by older versions; missing actor evidence fails closed. Regular session record fields and provider signatures are unchanged. Stores must migrate Link/Unlink implementations; no non-atomic compatibility fallback is provided. Store decorators must forward SessionValidator when required, since embedding only UserStore hides optional capabilities.

## 5. Remaining application-store requirements

Atomic Link/Unlink must serialize account enabled-state, actor ownership/continuity/revocation, target identity uniqueness/ownership and last-method/recovery checks against all competing mutations. Retain revocation/generation history across unlink/relink; do not revive an old actor when the same key is attached again. Use database transactions/locks/versions and unique constraints across replicas. The shipped single-process fixture mutex demonstrates a logical store, not a multi-instance persistence implementation.

Optional SessionValidator supplies read-time application policy after normal enabled ownership checks. Applications must advance durable revocation policy when required on logout/password changes and choose whether user-wide logout is appropriate. Timestamp policies require authoritative clocks/order. Across replicas, use transactionally ordered database state or authentication snapshots tied to durable generation/version state; do not trust unrelated skewed application clocks. Sync receives authentication time for snapshot correlation. No mandatory SQL/session provider or schema was introduced.

Without the optional capability, normal Resume checks present ownership/status but cannot by itself detect a same-owner unlink/relink cycle or an application revocation epoch. Atomic mutation checks remain mandatory regardless of the optional capability. Applications must also protect their own sensitive business transactions; this Auth contract covers link/unlink writes, not arbitrary application persistence.

## 6. Session guarantees and limitations

Sequential logout deletes the server record and expires the cookie. Renewal deletes the old token, creates a new one and rotates browser binding without treating mere rotation as fresh authentication. Cookies remain Secure/HttpOnly/host-only/path=/SameSite=Lax with __Host naming in HTTPS deployments; exact unsafe-method Origin checks remain.

SCS idle timeout marks even loaded read-only requests modified. A request loaded before logout/renewal can later commit its old snapshot and recreate a deleted token in a last-write-wins store. Tests intentionally assert this limitation for both operations; it is not silently treated as strict revocation. Optional UserStore validation rejects that resurrected record on the next Resume only when the application advances an appropriate barrier. SCS Logout alone does not advance application policy. Neither policy nor store deletion cancels a handler that already passed authentication.

No new session engine, JWT engine, mandatory database or automatic all-device logout was added. Store-level tombstones/serialized commits or application policy may be needed for stricter behavior. Revocation recorded by application persistence is distinct from upstream Google/Microsoft/GitHub logout/grant revocation; external signals are not automatically ingested.

Public assets retain explicit application cache policy. SCS still adds Cookie variation and may refresh existing session cookies due to idle expiry. Mount truly shared assets outside session loading to avoid that work/variation entirely. Public login/callback handlers must use session.NoStore, session operations must precede response commit, and downstream code must not override sensitive headers.

## 7. Verification

Final required commands passed:

```sh
make verify MODULE=auth
make coverage MODULE=auth
go test -race ./auth/...
make verify
```

Full verification includes formatting, read-only tidy/vet, all unit tests, race tests, normal/integration-tagged dependency license graphs and build. No dependencies were added. Documentation sync/check, 27 regression tests, strict Zensical build and built-site validation passed (48 HTML pages). Six Auth pages returned HTTP 200 in a private 127.0.0.1:8000 preview; that server was stopped. No documentation was published.

Reports/logs: internal/reports/auth-hardening/. Scoped standard coverage profile and HTML: internal/reports/coverage-auth.out and .html; per-package summary: internal/reports/coverage/modules/auth/unit-summary.md. Shared cache permissions and VM isolation were unchanged; the existing ignored task-local validation cache configuration was reused. No Docker-dependent/live-provider tests were executed or claimed as passing.

## 8. Auth production coverage

| Production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| auth | 229 / 230 | 99.57% |
| auth/github | 55 / 58 | 94.83% |
| auth/internal/flow | 36 / 36 | 100.00% |
| auth/ldap | 117 / 129 | 90.70% |
| auth/local | 60 / 63 | 95.24% |
| auth/middleware/authentication | 24 / 25 | 96.00% |
| auth/oidc | 50 / 52 | 96.15% |
| auth/session | 71 / 73 | 97.26% |

Each production package exceeds 90%. Public authtest and private internal/testing fixtures are excluded from instrumentation, not execution. Test-only registration/import fixtures have no production statements. Provider security coverage remains meaningful and unchanged; the added tests exercise actor revocation, transactions, actual SCS behavior and actual Router caching/security boundaries.

## 9. Remaining risks and source review

Production correctness depends on application-store atomic authorization and optional revocation-policy implementations, authoritative ordering, shared backend availability/capacity and explicit NoStore use for Public authentication endpoints. In-flight handlers and last-write-wins SCS storage do not provide strict immediate revocation. Upstream provider revocation notifications, all-device logout and password-change policy remain application responsibilities. Live Google, Microsoft, AD FS, GitHub Enterprise and corporate AD interoperability was not tested. No permissions were changed, no commits/pushes/deployments were performed, and no next module or RBAC implementation was started. Stop for owner source review.
