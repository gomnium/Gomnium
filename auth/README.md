# Auth

`github.com/gomnium/gomnium/auth` authenticates verified external identities and resolves them to application-owned users. Local, OIDC, GitHub and LDAP providers are independent Registry factories. Router enforces Secure boundaries; the separate [RBAC module](rbac/README.md) decides additive permissions.

## Quick start

Construct an application `UserStore`, providers and `Service` explicitly. Browser flows additionally require bounded `Transactions`; Local/LDAP-only services do not. Imports register factories only; no connections, users, sessions, global defaults or HTTP routes are created by imports.

```go
// Function body; store implements auth.UserStore and auth.CredentialStore.
service, err := auth.NewService(auth.Options{
    Store: store, // provisioning denied by default; no browser storage needed
})
if err != nil { return err }
p, err := auth.New("local", local.Options{Store: store})
if err != nil { return err }
principal, err := service.Authenticate(ctx, p.(auth.CredentialProvider),
    auth.Credentials{Identifier: login, Password: password})
if err != nil { return err }
return sessions.Establish(ctx, principal)
```

Imports for this body are `github.com/gomnium/gomnium/auth`, `github.com/gomnium/gomnium/auth/local` and the standard context package. The local account and Argon2id credential must already exist. See [Getting Started](#auth-getting-started) for the complete executable demo and [Local](local/README.md) for hashing. API snippets are compile-checked in `auth/example_test.go`; the complete HTTP flow is executed by the middleware tests.

## New, Register, MustRegister, Providers

`auth.New(name, options) (Provider, error)` calls Registry every time, validates nonnil results and canonical provider names, and never shares live instances. Names are ASCII case-insensitive; identity issuer/subject and login identifiers remain exact and case-sensitive. Each instance must be safe concurrently. No mandatory singleton exists.

`Register[O](name, func(O) (Provider,error), decode)` and `MustRegister` reuse Registry's typed factories and optional map decoder. Built-ins accept typed options only. `Providers()` returns a sorted owned snapshot. Normal imports expose options; blank imports only register factories. Registry's invalid name, invalid factory, duplicate, unknown and option-type error identities are preserved. Factory configuration errors use `auth.ErrConfiguration`. Third-party providers are public packages; see [Custom Providers](#custom-auth-providers).

## Provider capabilities

| Contract | Operations | Responsibility |
| --- | --- | --- |
| `Provider` | `Name()` | Canonical mechanism namespace |
| `CredentialProvider` | `Verify(ctx, Credentials)` | Verify local or directory credentials |
| `BrowserProvider` | `FlowID`, `AuthorizationURL`, `Exchange` | Code exchange and verified external identity |
| `Service` | `Authenticate`, `Begin`, `Complete`, `Resume` | Trusted principals and account resolution |

`Claims` are provider evidence, not an authenticated application principal. `Claims.Validate` checks shape only. Applications cannot construct a usable `Principal` using public fields. Service accepts evidence only from trusted providers it invokes, never from HTTP claim JSON or arbitrary headers. Providers and persistence/session adapters are trusted application code. Go package visibility cannot protect an application from malicious code it imports.

## Identity and UserStore

A `Key{Provider, Issuer, Subject}` is a comparable triple. Store its components separately with a unique constraint, not with ambiguous delimiter concatenation. Subjects must be nonempty, at most 512 bytes; issuer at most 2048. Profile fields are bounded; groups are at most 128 entries of 2048 bytes. Profiles and principals defensively copy group slices. Arbitrary claim objects and tokens are excluded.

Stable keys use local internal user ID, exact validated OIDC issuer + subject, trusted GitHub instance + decimal numeric ID, or exact configured directory + stable directory ID. [Identity and UserStore](#identity-and-userstore-1) specifies transactions and metadata ownership. No lookup or merge by email occurs. A mutable email/username does not change the internal user or roles.

## NewService and options

| Field | Type | Default | Validation / meaning |
| --- | --- | --- | --- |
| Store | `UserStore` | required | Nonnil, concurrency-safe application persistence |
| Transactions | `Transactions` | nil | Optional for Local/LDAP; browser operations require bounded, expiring atomic consumption |
| Provision | `ProvisionPolicy` | nil: deny | Explicit application approval; `AutomaticProvisioning` opts in |
| Logger | `*slog.Logger` | nil | Optional injected native logger |
| RecentAge | `time.Duration` | 5 minutes | Positive, at most 15 minutes |

`NewService` does no I/O. Credential/network operations take context. Provider constructors perform explicit configuration work; OIDC discovery has a bounded timeout. Instances have no owned workers; optional third-party `io.Closer` resources remain application-owned. Session stores are application-owned and never silently closed.

## Authenticate, Begin, Complete, Resume

`Authenticate` verifies credentials, finds by stable key, checks account state and synchronizes provider metadata before returning a principal. Unknown identities are denied unless a provisioning policy explicitly permits creation. No email-based linking is attempted.

`Begin`, `BeginLink` and `Complete` return `ErrConfiguration` when Transactions is nil or typed-nil. Configure `auth.NewMemoryTransactions` explicitly for a single process, or an equivalent shared store for replicas. `Begin(ctx, browser, binding)` returns an authorization URL. Binding must come from server-side browser state (`session.Manager.Binding`), not HTTP parameters. State, verifier and nonce are random, server-side and expire in five minutes. `Complete(ctx, browser, binding, query, current)` consumes once before exchanging a code. Failed callbacks cannot be retried with the same transaction. Exact provider-instance flow identity prevents cross-provider mix-up. Login uses a zero current principal; linking uses the resumed current principal.

`Resume` checks identity ownership and current disabled status on every request, then invokes optional `UserStore` capability `SessionValidator.ValidateSession` when implemented. Sensitive-operation prechecks use the same validation and recheck after provider I/O. Store Link/Unlink also receive the authorizing `SessionRecord` and must validate it atomically with their mutation. Session records contain only internal ID, external key and authentication time. Resumed principals intentionally do not carry cached provider profile/groups; read current application data through an authorized policy service. Session lifetime/revocation belongs to the session backend.

## Provisioning, linking and unlinking

Creation defaults to disabled. Invitation-only and application-approved policies use `ProvisionPolicy` plus transactional approval consumption in `UserStore.Provision`. Explicit `AutomaticProvisioning` permits separate accounts, even with identical emails. [Account Linking](#account-linking) describes recent authentication, one-use browser binding, conflicts and last-method protection.

## Errors and HTTP behavior

Use `errors.Is`. Safe sentinels cover credentials, unknown identity, disabled account, provider unavailable, state, expiration, token, account conflict, linking required, provisioning denied, recent authentication, last method, configuration and internal failure. Provider/store error text is discarded at Service boundaries. Never send raw errors to clients.

The [Router adapter](#router-authentication-middleware) returns generic 401 for missing/invalid/disabled sessions. Router maps infrastructure errors to its existing safe 500. An application may return 503 on its own login/callback endpoints. Authorization failure is a separate policy decision (`router.ErrForbidden`, 403). Callbacks should use safe fixed destinations and generic flow messages.

## Gofer migration

Gofer coupled authentication to ORM schemas, controllers, global provider instances, email-like login identity and JWT/RBAC machinery. Gomnium uses independent factories, capability-specific verification, stable identity triples, application-owned stores and SCS session integration. Password reset, profile editing, controllers, automatic JWT issuance, and email matching are deliberately absent. RBAC is an independently injected module. Legacy source remains untouched.

## Guides and verification

[Architecture](#auth-architecture), [Sessions](#application-sessions), [Security](#auth-security-and-deployment-review), [OAuth and OIDC](#oauth-and-oidc), [Google](#google-oidc), [Microsoft](#microsoft-entra-id-and-ad-fs), [GitHub](github/README.md), [LDAP/AD](ldap/README.md).

```sh
make verify MODULE=auth
make coverage MODULE=auth
go test -race ./auth/...
go vet ./auth/...
make verify
```

Production packages must exceed 90% meaningful statement coverage. `authtest` and `internal/testing` are excluded from instrumentation, not execution. Normal tests simulate external providers and need no Docker or live credentials. No live Google/Microsoft/GitHub/AD interoperability certification is claimed; see [Security](#auth-security-and-deployment-review).

## Hardening API migration

Application stores now implement `Link(ctx, actor auth.SessionRecord, claims, at)` and `Unlink(ctx, actor auth.SessionRecord, key)` instead of receiving a bare target user ID. `actor.UserID` identifies the target; its key/authentication time must be checked atomically with the write, including revocation and unlink/relink history. This is a deliberate contract correction, not a fallback to non-atomic prechecks.

Browser Transaction adds LinkSession to preserve the original actor. Shared serializers must retain it; pending link transactions written by older versions should be restarted after upgrade (missing evidence fails closed). No browser-provider method signature or Router classification changes. Services may now omit Transactions for Local/LDAP-only use. Optional SessionValidator and explicit session.NoStore add read-time policy/caching controls without new dependencies.

## PostgreSQL persistence

The optional [ORM UserStore](store/orm/README.md) implements the existing
store contract with native Database/pgx pools, generated Gomnium ORM persistence and explicit Atlas migrations, stable
identity keys and transactionally checked authentication receipts. Auth core does
not import Database. [Persistent sessions](session/postgres/README.md) reuse SCS's
established PostgreSQL store. [The runnable example](#runnable-postgresql-auth-example) composes
Local, simulated external identities and Secure Router endpoints.

Optional `VersionedCredentialStore` lets Local carry an opaque credential revision
in Claims.CredentialVersion; Sync checks it atomically to reject password
replacement during verification. Ordinary CredentialStore remains supported.
Wrappers must preserve this capability and SessionValidator when used by their
underlying store. No raw hash is carried in claims or session records.

[Schema](#postgresql-user-schema), [identity mapping](#persistent-identity-mapping),
[local credentials](#persistent-local-credentials), [atomic linking](#atomic-postgresql-account-linking)
and [revocation](#postgresql-session-revocation) describe the actual SQL implementation
and its limits. [RBAC](rbac/README.md) uses stable Auth UUIDs and shares receipt continuity checks.

## ORM persistence architecture

`auth/store/orm` is the single production relational Auth UserStore. Its User,
Identity and Credential structs plus reviewed `internal/tooling/authorm` metadata
generate the facade, Ent schemas and client. Ordinary persistence uses Gomnium
ORM; Ent provides the execution engine and actual transactions. Database owns
application-supplied SQL pools. No global store or connection is required.

The earlier PostgreSQL-specific UserStore, authored schemas and generated graph
were retired following trusted dev PostgreSQL security/concurrency verification.
Auth-owned Atlas history remains under `auth/store/orm/migrate` with identical
SQL, versions, checksums and `gomnium_auth_users_atlas_revisions` ownership. SCS
remains separate under `auth/session/postgres`. UUIDs, credentials, tombstones,
revision counters, named constraints and RESTRICT foreign keys are unchanged.

Narrow PostgreSQL security capabilities still supply account locks, conditional
identity upserts, hash compare-and-swap and composite-receipt SQL in the same
ORM/Ent transaction. Unsupported dialects fail explicitly. Tests retain deployed
schema/data continuity using frozen-layout SQL fixtures instead of a second
UserStore. Trusted integration must be repeated after test/tooling changes;
restricted-agent compilation is never reported as PostgreSQL execution. RBAC owns a separate
[ORM graph and migration history](rbac/README.md#rbac-migrations-and-generation).


## Detailed reference

- [PostgreSQL User Schema](#postgresql-user-schema)
- [Persistent Identity Mapping](#persistent-identity-mapping)
- [Persistent Local Credentials](#persistent-local-credentials)
- [Atomic PostgreSQL Account Linking](#atomic-postgresql-account-linking)
- [PostgreSQL Session Revocation](#postgresql-session-revocation)
- [Runnable PostgreSQL Auth Example](#runnable-postgresql-auth-example)
- [Auth Getting Started](#auth-getting-started)
- [Auth Architecture](#auth-architecture)
- [Identity and UserStore](#identity-and-userstore-1)
- [OAuth and OIDC](#oauth-and-oidc)
- [Google OIDC](#google-oidc)
- [Microsoft Entra ID and AD FS](#microsoft-entra-id-and-ad-fs)
- [Account Linking](#account-linking)
- [Application Sessions](#application-sessions)
- [Router Authentication Middleware](#router-authentication-middleware)
- [Auth Security and Deployment Review](#auth-security-and-deployment-review)
- [Custom Auth Providers](#custom-auth-providers)

## PostgreSQL User Schema

The optional [ORM UserStore](store/orm/README.md) owns prefixed public-schema tables.
SQL references public explicitly so a different search_path cannot redirect Auth
queries or version tracking into application schemas. Runtime roles need USAGE
on public, DML on the Auth tables and no CREATE on public. IDs use UUID, timestamps use TIMESTAMPTZ, and provider/login text uses exact `C`
collation. Application roles and permission tables do not exist in this milestone.

| Table | Responsibility | Constraints and indexes |
| --- | --- | --- |
| gomnium_auth_users | internal account, enabled/disabled state, independent display/contact fields, session_version | UUID primary key; constrained status, positive revision, bounded metadata; no unique contact email |
| gomnium_auth_identities | exact stable external/local key, owner, active/tombstone, revision, bounded provider profile, link/authentication times | UUID primary key; UNIQUE(provider, issuer, subject); nonempty bounded key; user FK RESTRICT; partial active-owner index; local subject equals owner UUID |
| gomnium_auth_local_credentials | one exact local identifier, encoded Argon2id hash, opaque credential revision, password/create/update times | user UUID primary key/FK RESTRICT; UNIQUE(login_identifier); bounded nonempty identifier/hash; no mandatory row for external users |
| gomnium_auth_authentications | successful Sync receipt mapping exact nanosecond timestamp to identity/account revisions | PRIMARY KEY(identity_id, authenticated_at); user and identity FKs RESTRICT; expiration index; 24h expiry |
| gomnium_auth_sessions | opaque SCS serialized data, hashed token, expiry | token primary key; bounded token/data; expiry index; no UserStore FK because anonymous browser binding is also supported |

Users have many identity records, at most one credential record, and many
short-lived authentication receipts. Multiple identities from one provider are
allowed when issuer/subject differ. Tombstones retain a single unique identity
triple; reactivation/reassignment advances its revision instead of erasing history.
Receipt revision comparison rejects earlier authority. Account-level revocation
increments session_version; no process-local counter supplies consistency.

The existing CredentialStore exposes one identifier lookup and no identifier
administration interface. v1 deliberately combines the one-login identifier and
credentials instead of adding a redundant local_logins table. Identifiers are
case-sensitive exact strings; application normalization is an explicit boundary.

Only provider email, email-verification and display name are persisted. No JSONB
metadata blob, raw claims, groups, provider tokens, provider passwords, application
roles or implicit administrator flag is stored. General User/Profile reads never
select a password hash. Provider metadata updates never change application contact,
status, password, other identities or session revision.

Foreign keys use RESTRICT because account deletion needs a separate reviewed
policy. Unlink is an explicit transaction and tombstone transition, with explicit
local credential removal. There is no implicit cascading account deletion. Expired
receipts and sessions have explicit bounded cleanup; index-backed lookups avoid
account-wide scans. No redundant status index is added without a status-listing
query requiring one; unique constraints already index identity/login lookup.

[Account migration history](../database/README.md#atlas-versioned-migrations) and session migration history
are independent. [RBAC](rbac/README.md#rbac-migrations-and-generation) references `gomnium_auth_users(id)`
from its own independently versioned migration history.

### Schema authority and generation

Gomnium ORM structs in `auth/store/orm/models/models.go` and reviewed build-time
metadata generate the entity schemas, facade and Ent client. Credential ID maps
to the existing user_id primary/foreign key. `auth/store/orm/migrate/receipts.sql`
retains the composite receipt key as an audited SQL exception. SCS owns its
separate SQL representation. The deployed Atlas history is the compatibility reference; no duplicate authored
entity graph remains.
`make atlas-generate` compiles a desired-schema snapshot without modifying applied
migrations. Reviewed `make atlas-diff NAME=...` produces a new version from a
trusted disposable PostgreSQL database. `make ent-check atlas-check` verifies
reproducibility and migration integrity; real schema drift tests additionally
require PostgreSQL. See [migration workflow](../database/README.md#atlas-versioned-migrations).

A shared pool does not merge this generated Auth graph with application-owned Ent
models. RBAC owns a separate graph and migration history and references stable
Auth UUIDs through a database FK. No automatic grants derive from directory or OIDC groups.

### ORM persistence architecture

`auth/store/orm` is the single production relational Auth UserStore. Its User,
Identity and Credential structs plus reviewed `internal/tooling/authorm` metadata
generate the facade, Ent schemas and client. Ordinary persistence uses Gomnium
ORM; Ent provides the execution engine and actual transactions. Database owns
application-supplied SQL pools. No global store or connection is required.

The earlier PostgreSQL-specific UserStore, authored schemas and generated graph
were retired following trusted dev PostgreSQL security/concurrency verification.
Auth-owned Atlas history remains under `auth/store/orm/migrate` with identical
SQL, versions, checksums and `gomnium_auth_users_atlas_revisions` ownership. SCS
remains separate under `auth/session/postgres`. UUIDs, credentials, tombstones,
revision counters, named constraints and RESTRICT foreign keys are unchanged.

Narrow PostgreSQL security capabilities still supply account locks, conditional
identity upserts, hash compare-and-swap and composite-receipt SQL in the same
ORM/Ent transaction. Unsupported dialects fail explicitly. Tests retain deployed
schema/data continuity using frozen-layout SQL fixtures instead of a second
UserStore. Trusted integration must be repeated after test/tooling changes;
restricted-agent compilation is never reported as PostgreSQL execution. The separate
[RBAC store](rbac/store/orm/README.md) does not redefine this Auth graph.

## Persistent Identity Mapping

An internal UUID identifies an application account. Authentication resolves exact
`auth.Key{Provider, Issuer, Subject}` values, never an email address. The
[Auth key contract](#identity-and-userstore-1) remains provider-neutral and case-sensitive.

| Mechanism | Stable mapping supplied by the existing verifier |
| --- | --- |
| Local | local / local / internal user UUID |
| Google OIDC | oidc / validated Google issuer / sub |
| Microsoft OIDC | oidc / tenant-specific validated issuer / sub |
| GitHub OAuth | github / verifier's trusted instance / numeric ID |
| LDAP / AD | ldap / configured directory identifier / entryUUID or objectGUID |

The database stores what the trusted verifier returns after protocol-specific
normalization. It does not lowercase keys, discover issuers or reinterpret GUIDs.
Multiple identities from the same mechanism are allowed. Same-email identities
remain separate accounts until explicitly linked through a recently authenticated
Principal. Provider email is optional metadata, never a foreign key or login alias.

For Google sub 123456789, changing `john.old@example.com` to
`john.new@example.com` updates provider metadata on Sync. Find still returns the
same UUID. Contact email, disabled status, password and unrelated methods remain
unchanged. The [runnable simulation](#runnable-postgresql-auth-example) demonstrates this and
GitHub authentication to the explicitly linked account; real OIDC still requires
the existing trusted provider and one-use browser transaction flow.

Unlink retains a tombstone and advances revision. Relinking the identical key,
or assigning a released external key to a different account, cannot make an old
receipt authoritative again. Local identity subjects are always their owner's
internal UUID and cannot be transferred between accounts.

## Persistent Local Credentials

Use the existing `auth/local` provider to hash/verify passwords. PostgreSQL persists
only bounded encoded Argon2id hashes, an opaque credential revision and one exact
local identifier per user. External-only accounts need no credential row.

`CreateLocal(ctx, identifier, encodedHash)` is trusted provisioning: one transaction
creates a UUID account, unique identifier, hash and owned local identity. A duplicate
identifier returns `auth.ErrConflict`; invalid identifiers/hashes return
`ErrConfiguration`. No automatic merging or transfer occurs. The adapter validates
PHC shape and Local's accepted resource limits without hashing again.

`Credential` returns User/hash for the existing interface. Local prefers optional
`VersionedCredential`, which also returns a random opaque revision. Successful
verification carries `Claims.CredentialVersion`; UserStore.Sync compares it under
the account lock before inserting a session receipt. This additive capability
prevents an old password verification from establishing a new session after a
concurrent password replacement. It contains no PostgreSQL-specific type or hash.
Wrapper stores must forward this capability and SessionValidator.

`SetLocal(ctx, actor.Session(), identifier, hash)` attaches or replaces the actor's
local method after an atomic current-actor check. It changes credential revision
and account session_version. Unique identifier ownership is enforced by PostgreSQL;
changing it cannot take another user's identifier. All previous account sessions
are revoked. Reauthenticate to establish a new Principal afterward.

`UpgradeHash(ctx, userID, previouslyVerifiedHash, replacementHash)` is a trusted
compare-and-swap for rehashing the same successfully verified password. It keeps
credential/session revision and rejects a stale previous hash with ErrConflict.
It is not a password-change or password-recovery API. Auth's `Rehash` evidence and
Local.NeedsRehash still inform application policy; no automatic upgrade silently
stores a password. Never log either hash or place it in claims/session data.

Identifiers remain exact: no trimming, case folding, Unicode normalization or
email equivalence is assumed. If applications canonicalize identifiers, they must
apply the same reviewed policy before every create/update/lookup, including Local
credential submission. Altering canonicalization is a migration/policy decision.
Passwords retain Local's existing length/concurrency/memory protections.

Unlinking a local identity deletes its credential row in the same transaction,
retains the identity tombstone and rejects the operation if it removes the last
usable method. Reattaching a local method uses SetLocal, never an external identity
transfer. See [atomic linking](#atomic-postgresql-account-linking) and [the example](#runnable-postgresql-auth-example).

Ent persists the credential with user_id as its shared primary/foreign key and
loads the associated user explicitly for enabled-state validation. The generated
password-hash field is Sensitive; do not enable query debug logging or expose
generated credential entities in HTTP responses. Hash verification remains Local.

## Atomic PostgreSQL Account Linking

[Auth linking](#account-linking) still requires a trusted recent Principal and verified
mechanism. The PostgreSQL store supplies the mandatory atomic authorization check,
not a separate account-linking service. Provider I/O occurs before database locks.

Every account mutation starts an Ent Read Committed transaction and locks its user row
with FOR UPDATE. It then checks enabled state, active authenticating-key ownership,
and a persisted successful-Sync receipt whose identity and account revisions still
match. Link inserts an exact new triple or reactivates an inactive tombstone with
an incremented revision. A unique triple constraint arbitrates different accounts
competing for the same identity; one succeeds and the other returns ErrConflict.
No existing active owner is overwritten, including the same user.

Unlink validates that same original actor, checks target ownership, and counts
active usable methods under the same account lock. A local method counts only
when its credential row exists. Removing the last method returns ErrLastMethod;
v1 has no recovery override. Unlink advances target revision and marks it inactive,
removing local credentials explicitly when applicable. Other identities' sessions
remain valid. Two unlink requests cannot remove the last two methods concurrently.

Identity A's old receipt is rejected after A is unlinked. Relinking A does not
restore it: the identity revision changed. If a released identity later moves to
another user, the stored owner and receipt owner also differ. Neither wall-clock
comparisons nor process mutexes implement this ABA protection.

Disable, password changes and account revocation acquire the same user-row lock.
A mutation already committed before revocation remains committed; one ordered
behind it must observe the new state. Sensitive mutations cannot pass a stale
precheck and then commit using an invalid actor. A successful authentication after
revocation receives a new receipt; old receipts are not rewritten or upgraded.

Acquire account locks first, then identity/credential/receipt rows. Do not acquire
a second account lock implicitly. PostgreSQL still may abort transactions with
deadlock/serialization errors; these are sanitized and classified as retryable,
never reported as success. No arbitrary automatic retry occurs. A network failure
at Commit may have unknown outcome; use an authoritative read to reconcile.

[Integration tests](../database/README.md#database-integration-testing) exercise independent SQL
pools, competing owners, last-method removal, password replacement, disabled users,
stale actors and ABA. Compilation/mocks do not certify these PostgreSQL guarantees;
trusted container execution is required before production acceptance.

Ent supplies generated mutations and queries; PostgreSQL still supplies row locks,
unique keys and atomic commit. The receipt check and creation use supported Ent
transaction SQL access, so authorization and mutation share one actual transaction.

## PostgreSQL Session Revocation

The store implements the existing optional SessionValidator. Service.Resume still
checks current identity ownership and enabled status; validation then checks the
receipt issued by successful Sync against current account/identity revisions and
its 24-hour expiry. It performs an authoritative database read for each resumed
request; no revocation cache or process-local counter is involved.

`RevokeSessions(ctx, userID)` increments session_version under the account lock.
SetDisabled (both directions) and SetLocal do the same. Unlink advances only the
target identity's revision. Relinking an identical key never restores old receipts.
Successful reauthentication creates a new receipt; existing receipts never advance
with an account version. Local credential revision checks prevent password
replacement during verification from using the previously verified password.

The unchanged SessionRecord has no exported revision field. Persisted receipts map
its exact authenticating key/user/timestamp to store revisions instead. Only
Service.Authenticate/Complete after successful Sync can establish such sessions;
manual fabrication with time.Now fails closed. Revocation ordering does not depend
on application clock comparisons. Clocks still need ordinary synchronization for
Auth recency/future-time checks and session lifetime. A receipt expires 24 hours
after Sync, possibly earlier than a subsequently established SCS cookie.

Deleting an SCS token logs out that token under ordinary store semantics, but a
request loaded earlier can save later and recreate it. Authoritative revocation
makes the resurrected record fail on its next Secure request. The example's logout
explicitly performs account-wide RevokeSessions before SCS Destroy. Token-only
logout is a different application policy and cannot promise that guarantee.

Neither read validation nor database locks cancel a handler already authorized.
A request can pass validation immediately before a concurrent revocation; sensitive
Link/Unlink/SetLocal must and do recheck in the same transaction as their mutation.
No strict immediate cancellation, globally atomic HTTP response or guaranteed
session-store save/delete ordering is promised.

All replicas must share the same authoritative user/session database and retain
the VersionedCredentialStore/SessionValidator capabilities through wrappers. Browser
OIDC/OAuth transactions are a separate Auth.Transactions contract: multi-replica
browser flows also need an application-supplied shared durable one-use transaction
store; this milestone does not silently substitute process-local state. The demo
uses local login and trusted CLI simulation, not a distributed OAuth callback flow.

Schedule bounded expired-receipt and session cleanup explicitly. Availability
failures fail closed; never treat database errors as successful authorization.
Backups include revocation state; after restoring old data, invalidate stored
sessions and advance account revisions before reopening traffic. [RBAC](rbac/README.md#security-and-revocation-limits)
uses internal UUIDs, revalidates Auth receipt continuity and reads current roles
and permissions on every check. Provider groups never grant roles.

## Runnable PostgreSQL Auth Example

The repository command `auth/internal/testing/postgresdemo` compiles with ordinary
Go tests and demonstrates Router → Auth → Gomnium ORM UserStore / PostgreSQL SCS → Database.
It has no frontend, public claim-ingestion endpoint or embedded production secret.
The underlying example application is reused by real PostgreSQL integration tests.

The example explicitly selects `auth/store/orm` with `Dialect: "postgres"`.
Its migration command uses the Auth-owned history under `auth/store/orm/migrate`.
The preceding PostgreSQL UserStore has been retired following trusted dev
security/concurrency tests. Selecting a store in code does not deploy an application.


### Configure and migrate explicitly

Supply configuration through the environment (use a secret manager in production):

```sh
# Set DATABASE_URL to your isolated PostgreSQL database URL without printing it.
# Production URLs must validate TLS, e.g. sslmode=verify-full.
export GOMNIUM_LOGIN=demo
# Set GOMNIUM_PASSWORD to a supplied passphrase of at least 15 bytes.
export GOMNIUM_ORIGIN=http://127.0.0.1:8080

go run ./auth/internal/testing/postgresdemo -mode migrate
go run ./auth/internal/testing/postgresdemo -mode seed
go run ./auth/internal/testing/postgresdemo -mode simulate
go run ./auth/internal/testing/postgresdemo -mode serve
```

Use DDL credentials only for migrate; runtime needs table DML. Seed fails on an
existing identifier, rather than resetting credentials. Simulate is an explicit
trusted CLI demonstration and should run once: it authenticates the local user,
links fixed simulated Google/GitHub identities, authenticates via GitHub and changes
the Google email while checking the same internal UUID. No real token is minted,
no provider claim is accepted from HTTP, and this simulation is not real OAuth
interoperability validation. Existing OIDC/GitHub/LDAP providers supply real
verification in applications. Their stable keys use the same store.

Serve binds only 127.0.0.1:8080, starts no migrations/users, and drains HTTP on
interrupt before closing the application-owned pool. Production deployment uses a
trusted HTTPS reverse proxy and matching exact GOMNIUM_ORIGIN, with normal ingress
rate/admission controls; this development example is not an Internet deployment.

### Routes and browser protections

- POST `/auth/login`: bounded JSON `{ "Identifier": "demo", "Password": "..." }`;
  requires exact configured Origin, verifies Local, rotates the session, returns 204.
- POST `/auth/logout`: Secure, exact Origin, account-wide persistent revocation
  followed by SCS Destroy, then 204.
- GET `/api/v1/profile`: Secure, returns the internal ID and current disabled flag;
  anonymous, disabled or revoked sessions are denied.

For local requests use a cookie jar and explicitly send
`Origin: http://127.0.0.1:8080` on POST. Supply JSON from a protected local input
file/stdin rather than putting passwords into shell history. Auth's production
cookie/CSRF/no-store protections remain unchanged. NoStore wraps public login;
Secure guard and unsafe operations retain sensitive-response headers.

Administrative commands require `GOMNIUM_USER_ID` from trusted account administration:

```sh
go run ./auth/internal/testing/postgresdemo -mode disable
go run ./auth/internal/testing/postgresdemo -mode revoke
go run ./auth/internal/testing/postgresdemo -mode cleanup
```

Disable does not erase identities, reset passwords or grant roles. Revoke invalidates
all earlier account receipts. Cleanup removes a batch of expired receipts/sessions;
schedule repeated bounded calls as needed. There are no public admin, password reset,
invitation or RBAC endpoints. [Integration testing](../database/README.md#database-integration-testing)
checks durable managers, Secure routing and logout/late-save behavior with real SQL.

### Existing schema transition

For a database previously migrated with Goose, first back up and rehearse the
[migration transition](../database/README.md#atlas-versioned-migrations). Create a separate disposable
reference database, apply the current Atlas histories there with `-mode migrate`,
then supply its secret URL as `GOMNIUM_REFERENCE_DATABASE_URL` and the existing
application URL as `DATABASE_URL`:

```sh
go run ./auth/internal/testing/postgresdemo -mode baseline
```

Baseline verifies the complete reference history and actual owned schemas before
writing Atlas revision metadata. It preserves users, hashes, identity/session
revisions, SCS records and frozen legacy metadata; mismatches fail closed. It does
not apply missing legacy DDL or repair drift. After successful baseline, ordinary
`-mode migrate` applies future versions. Stop every old Goose deployment job.

## Auth Getting Started

Start with explicit dependencies: application account store, credential store, transaction store, providers, Service, session manager and Router adapter. Do not expose verification claims as login JSON or store provider tokens in browser storage.

### Run the local example

From the checkout, set `GOMNIUM_DEMO_PASSWORD` to a disposable passphrase of at least 15 bytes, then run:

```sh
go run ./auth/internal/testing/demo
```

The server binds only `127.0.0.1:8080`. Its test-only account store, SCS memory store and simulated signed OIDC issuer are ephemeral. No real provider secrets or Docker are needed. The login identifier is `demo`. This is a backend protocol demonstration, without frontend login screens. The simulated issuer automatically approves its one test identity and must never be used in production.

For a JSON client, POST `/auth/local/login` with an exact `Origin: http://127.0.0.1:8080`, save the returned HttpOnly cookie, and send:

```json
{"Identifier":"demo","Password":"the disposable passphrase you configured"}
```

GET `/api/v1/profile` with that cookie. It returns internal user `42`. POST `/auth/link/oidc` with the cookie and exact Origin. Follow the authorization and callback redirects using the same cookie jar. The Secure link route requires recent authentication and the callback links the simulated identity to user `42`. POST `/auth/logout` invalidates the session. GET `/auth/oidc/login` then authenticates the same internal user through the linked identity. Unlinked OIDC login is denied because provisioning is disabled.

The complete flow is executable and regression-tested in `auth/middleware/authentication`. It also tests email synchronization, callback replay, session renewal, concurrent Secure requests and disabled-user enforcement. The test fixture deliberately uses SCS memory storage for short-lived execution; restart discards all state. Supply a maintained shared SCS store with capacity, expiry and revocation controls for production.

### Production setup

Implement the [UserStore contract](#identity-and-userstore-1) with transactional uniqueness and account status checks. Replace the simulated issuer with a trusted provider, configure HTTPS callbacks and an application-owned session store, and wrap the finalized Router with session middleware. Wrap login and callback handlers with session.NoStore and register them explicitly Public; profile/link/logout explicitly Secure. Protect state-changing cookie requests using the session manager's exact-origin policy.

Provider code never registers HTTP routes. Applications choose prefixes, response formats, generic errors and fixed post-login destinations. Run [verification](#guides-and-verification) before source review.

## Auth Architecture

Auth separates mechanisms, accounts, sessions and authorization. There is no application service locator, default Auth instance, mandatory database or independent JWT issuer.

```mermaid
flowchart TD
  HTTP[HTTP request] --> Session[Application session middleware]
  Session --> Adapter[Auth Router adapter]
  Adapter --> Guard[Router Secure guard]
  Guard --> Handler[RBAC route middleware and application handler]
  Adapter --> Service[Auth Service]
  Login[Public login / callback] --> Service
  Service --> Mechanism[Local / OIDC / GitHub / LDAP]
  Service --> Accounts[Application UserStore]
  Accounts --> Persistence[Application persistence]
```

Router never imports Auth. The optional `auth/middleware/authentication` and `auth/middleware/rbac` adapters import Router. Provider packages import Auth and register factories; Auth core imports Registry, not concrete providers. Session integration is a separate `auth/session` package using SCS.

A provider returns verified external evidence (`Claims`). Service validates bounded shape, resolves stable keys, checks the internal user's status, synchronizes provider-owned profile metadata and returns a private-field `Principal`. Application sessions contain only references to that account and identity, not provider tokens or arbitrary claims. Each Secure request rechecks account state and identity ownership.

Application profile, roles and permission policy remain independent of authentication method. LDAP groups and OIDC profile data never confer administrator access. [RBAC](rbac/README.md) checks the trusted principal, current receipt continuity and authoritative additive grants; profile groups never become policy.

No lifecycle wrapper is imposed on providers without resources. Built-ins own no workers or persistent connections: LDAP connects per attempt; browser providers use bounded HTTP requests. Supplied HTTP transports, session stores, loggers and persistence remain application-owned. Do not mutate options/dependencies after construction.

Compared with Gofer, persistence and controller coupling, shared live provider caches, and JWT issuance are removed from authentication. RBAC is a separate persistent permission module. Native net/http, slog, Registry and small capability interfaces provide clear boundaries for third-party implementations.

## Identity and UserStore

An external identity is not an application user. One user may own several identity triples, while preserving one internal account, roles and application data.

| Mechanism | Provider / issuer / subject |
| --- | --- |
| Local | `local` / `local` / internal user ID |
| OIDC (Google, Microsoft, generic) | `oidc` / exact validated issuer / `sub` |
| GitHub | `github` / trusted instance without trailing slash / positive decimal numeric ID |
| LDAP / AD | `ldap` / exact configured Directory / entryUUID or canonical objectGUID |

Provider namespaces are canonical lowercase ASCII. Issuer and subject are exact opaque strings. Do not trim, lowercase, email-normalize or concatenate triples ambiguously. Store each column using case-sensitive/binary uniqueness rules. Changing issuer/directory configuration is an account migration, not a cosmetic setting. Microsoft tenant-specific issuer scopes identities; `AllowedTenants` can impose a second `tid` restriction. OIDC does not switch between subject strategies on different logins.

### UserStore operations

| Method | Required behavior |
| --- | --- |
| User(ctx, id) | Read current internal ID/status; unknown returns ErrUnknownIdentity |
| Find(ctx, key) | Resolve stable external key to current account/status |
| Provision(ctx, claims) | Atomically create account and identity, uniqueness enforced; no email merge |
| Sync(ctx, id, claims, at) | Atomically check enabled/ownership; update provider metadata/authentication snapshots, preserving application fields |
| Link(ctx, actor, claims, at) | Atomically validate authorizing SessionRecord and unique target identity |
| Unlink(ctx, actor, key) | Atomically validate authorizing SessionRecord, target ownership and a remaining usable method/recovery |
| Credential(ctx, identifier) | Separate CredentialStore capability: internal user, PHC hash, error |

Stores must return owned snapshots and be safe concurrently. Returning an empty user on success is invalid. Local identity subject must equal the owning internal user ID; it cannot be moved to another account through linking. `Claims.Validate` checks data shape only; do not make a public HTTP endpoint that accepts claims and writes them to the store.

### SQL implementation requirements

Use a unique constraint on `(provider, issuer, subject)`, a foreign key to the internal user, and a transaction for create+identity. Link/Unlink receive `actor auth.SessionRecord`, containing internal user ID, authenticating identity key and original authentication time. In the same transaction as the write, lock/check the account, current actor identity ownership, revocation/continuous-link state and target identity. Serialize against unlink, relink, reassignment, disable and application revocation. Check usable methods inside unlink transactions. Prevent concurrent unlink operations from both removing the last two methods. Duplicate identities must never be silently reassigned. Removing and later relinking the same triple must not restore an older principal: retain generation/not-before history or an equivalent authoritative authentication snapshot. Returning ErrCredentials for revoked actors must take precedence over applying the mutation; target conflicts use ErrConflict. A separate Service lookup cannot close this write race. `Provision` returning `ErrConflict` causes Service to re-read the winning stable identity; other errors are not treated as success.

Invitation/application approval must be consumed inside `Provision`'s transaction, with identity-bound one-use authorization. A policy callback by itself is not a durable invitation-consumption boundary. Recovery eligibility must be separately verified and store-owned. A process mutex is only suitable for a single test process, never distributed SQL uniqueness.

Auth core implements no SQL driver or migrations. The optional [ORM UserStore](store/orm/README.md) owns account/identity/credential migrations and successful-Sync revision receipts; [Database](../database/README.md) supplies SQL pools and optional Atlas integration. No role table is implemented. Deterministic `auth/internal/testing/memstore` exists only for tests and the runnable local example; it is not a public durable storage provider.

### Email changes and synchronization

After provider verification, Service finds by key and calls Sync. A changed provider email remains attached to the same internal user. Sync must preserve disabled status, contact/billing/security email, locally managed profile fields, roles and permissions. Empty email is valid; verification status is distinct. GitHub public email and LDAP mail are not automatically verified. There is no email lookup for merging or linking.

Provider email must be a bounded bare mailbox; picture URLs must be absolute HTTP(S) without credentials. Profile strings are still untrusted display data: escape them when rendering and never fetch picture URLs server-side without a separate SSRF policy. Principals defensively copy groups. Session resumption rechecks ownership/status without retaining full profile or groups. Applications needing fresh directory group authorization must define their own freshness, completeness and policy rules.

### Optional store-backed session validation

A UserStore may also implement `auth.SessionValidator`:

```go
type SessionValidator interface {
    ValidateSession(context.Context, auth.SessionRecord) error
}
```

Service.Resume invokes it after its normal enabled-account and identity-ownership checks. Sensitive-operation prechecks use Resume too. Errors fail closed and raw backend errors are sanitized. Store decorators must explicitly forward SessionValidator when the wrapped store supplies required revocation policy; embedding only the UserStore interface hides optional capabilities. Applications requiring this policy should assert the capability at construction/compile time. Use it to reject an older record after logout/password changes or after unlink/relink of the same identity. The test store demonstrates continuous-link and per-account not-before checks; it is still single-process test support, not a distributed revocation implementation.

Applications own policy advancement: SCS Logout alone does not advance a UserStore barrier. A high-security logout may advance a durable user/identity revocation policy before destroying the SCS session, accepting success only when both application operations succeed according to its chosen semantics. A user-wide barrier logs out other sessions too; choose that policy deliberately. Freshly verified authentication may create a new valid record; merely rotating a stale token must not refresh authentication time.

Timestamp policies require authoritative clocks/order. Across replicas, use transactionally ordered database timestamps or record authentication snapshots against durable generation/version state (Sync receives the original authentication time). Do not compare unrelated skewed application clocks or discard revocation history on relink. Stores need not implement this optional read capability, but the atomic Link/Unlink actor checks are mandatory in every implementation. Without the read capability, ordinary Resume checks present ownership/status and cannot detect a same-owner unlink/relink cycle by itself.

This hook validates each request at a point in time. It does not interrupt already-authorized handlers or serialize arbitrary application writes. Sensitive business transactions may need the same application-owned atomic authorization policy.


### Optional local credential revisions

A CredentialStore may additionally implement VersionedCredentialStore. Local then
calls VersionedCredential(ctx, identifier), receiving user, encoded hash and an
opaque revision. Claims.CredentialVersion carries that revision after verification;
UserStore.Sync must compare it atomically before issuing an authentication snapshot.
This prevents password replacement during slow verification from issuing a new
session using old evidence. Existing stores remain supported; wrappers of stores
that require version checks must forward this optional capability. See
[Persistent Local Credentials](#persistent-local-credentials).

## OAuth and OIDC

Use `Service.Begin` and `Service.Complete` around a `BrowserProvider`. Browser operations require an explicitly configured Transactions store and return ErrConfiguration without one; credential-only services can omit it. The state store is separate from the application session, and provider tokens are separate from both.

1. The application loads a server-side browser session and obtains its Binding.
2. Begin stores random state, PKCE verifier and nonce for five minutes, bound to that browser and exact configured provider flow.
3. AuthorizationURL sends state and S256 challenge; OIDC also sends nonce.
4. The configured Public callback passes its query and the same server-side binding to Complete.
5. Complete validates state and atomically consumes the transaction before any exchange; failures spend it.
6. The provider exchanges the code using the exact configured callback and verifier. OIDC validates the signed ID token; GitHub calls the trusted authenticated-user API.
7. Service resolves the account and syncs metadata. The application establishes/renews its own session, then redirects to a fixed destination.

`MemoryTransactions` has a configured 1..100000 capacity and no worker. Insert prunes expired entries and refuses overload. Take compares browser binding and provider scope atomically and rejects expired/spent transactions. Replicas require a shared bounded store with equivalent compare-and-consume semantics; no fallback to independent per-replica memory is safe. Transaction secrets must never appear in logs, browser storage or exception messages.

Use a different exact callback route for each provider configuration. Do not infer callback host from untrusted forwarding headers, accept arbitrary discovery URLs, let a query parameter select a token endpoint, or allow arbitrary post-login redirects. Provider `FlowID` includes mechanism, trusted issuer/instance, client and callback. State cannot be exchanged through a different configuration.

S256 is mandatory for both providers. The authorization server must enforce it; unsupported enterprise installations fail rather than downgrading. OAuth denial, token/API downtime and malformed tokens never produce principals. The caller owns safe status/redirect behavior; raw upstream errors and tokens are discarded. No offline scope, refresh-token store or provider-API client delegation is implemented.

[OIDC options and validation](oidc/README.md) · [GitHub](github/README.md) · [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700)

## Google OIDC

Configure the generic [OIDC provider](oidc/README.md) with Google discovery and an exact OAuth web-client callback:

```go
p, err := oidc.New(oidc.Options{
    Issuer: "https://accounts.google.com",
    ClientID: googleClientID, ClientSecret: googleClientSecret,
    RedirectURL: "https://app.example/auth/google/callback",
    Scopes: []string{"email", "profile"},
})
```

This function body is compile-checked in `auth/example_test.go`. Use only operator-managed client secrets. Register the same callback in Google's client configuration. Route `/auth/google/login` and `/auth/google/callback` explicitly Public, then use Service Begin/Complete and the session manager as described in [OAuth](#oauth-and-oidc).

The key is `oidc` + exact validated issuer + `sub`. Email/name/picture may change without creating another internal account. Do not use email, hosted-domain display hints or profile names as permissions. Existing local accounts with matching emails remain separate until [explicit linking](#account-linking).

Exact issuer, signature, audience, expiration, issuance time, nonce and authorized-party checks remain enabled. This provider intentionally requires the configured exact issuer spelling, including Google's HTTPS issuer form. No live credentials are used by normal tests; deployment administrators must validate their client configuration.

## Microsoft Entra ID and AD FS

Use a tenant-specific issuer with the generic [OIDC provider](oidc/README.md):

```go
p, err := oidc.New(oidc.Options{
    Issuer: "https://login.microsoftonline.com/" + tenantID + "/v2.0",
    ClientID: clientID, ClientSecret: clientSecret,
    RedirectURL: "https://app.example/auth/microsoft/callback",
    AllowedTenants: []string{tenantID}, Scopes: []string{"profile", "email"},
})
```

This function body is compile-checked. Tenant ID and all URLs are trusted operator configuration. Register the exact callback in Entra. Use exact issuer + `sub` as the permanent account key. This v1 does not switch to `tid`+`oid`; the tenant-aware issuer provides the namespace. Subject mapping can differ between client registrations, so changing client IDs requires deliberate identity migration/relinking.

`common`, `organizations` and arbitrary tenant discovery are not accepted by disabling issuer checks. For a finite multi-tenant application, explicitly construct one provider per approved tenant, each with its own exact issuer/callback and optional `AllowedTenants` restriction. The application chooses among approved configurations and must preserve transaction flow binding. No arbitrary Microsoft tenant is trusted just because a token has a Microsoft signature.

AD FS is supported only when its actual issuer/discovery, S256 and signing algorithms satisfy the same standards contract. Configure its exact issuer and callback; do not weaken TLS/signature/audience checks. On-premises password bind is a separate [LDAP provider](ldap/README.md), not Windows Integrated Authentication.

Group claims can be incomplete or overage indicators. Auth v1 does not synchronize Microsoft Graph groups or map provider groups to application roles. Roles and disabled-account policy remain application-owned. Email can be absent or mutable and never identifies the user.

## Account Linking

Linking adds a verified identity to an already authenticated internal account. It never chooses the target by client `user_id`, email matching or provider profile fields.

### Browser linking

Inside a Secure, CSRF-protected handler, retrieve the trusted principal with `authentication.From(r)` and call:

```go
raw, err := service.BeginLink(r.Context(), browserProvider,
    sessions.Binding(r.Context()), current)
```

Redirect to raw only on success. The transaction stores the target internal ID and the original authorizing SessionRecord server-side. The callback must preserve that identity and authentication time, not merely the same internal user ID. Timestamp equality survives transaction-store serialization. The Public callback uses `Service.Complete(..., current)` with the same session binding and resumed current principal. Complete spends the transaction, revalidates the current identity, verifies provider evidence, then rechecks recency/revocation after provider I/O and calls UserStore.Link with the authorizing SessionRecord. Revocation before callback or during token exchange prevents linking; a failed callback remains spent. Changing to another authenticated session while linking cannot silently authorize the old transaction. The returned principal remains the original account; do not switch to an unrelated external account's ID. Renew the browser session after completion.

Recent authentication defaults to five minutes and is configurable up to fifteen. Resume does not refresh authentication time. Reauthenticate/step up when expired; high-risk applications may impose stricter application policy. No generic MFA engine is supplied. Changing the session or losing its current principal invalidates a linking transaction. Callback replay and conflicting concurrent links fail.

### Credentials and unlinking

`LinkCredentials(ctx, current, provider, credentials)` verifies the new LDAP/credential identity before linking. A local identity belongs to its internal user ID and cannot be attached to a different account. Adding/changing a local password on an existing account is an application credential-store transaction, not a transfer of somebody else's local credentials.

`Unlink(ctx, current, key)` also requires recent authentication. UserStore must atomically revalidate the actor identity, account and revocation state, reject identities owned by another user and prevent removing the last usable method unless separately verified recovery is available. Concurrent unlinks require transaction-level account locking. A stale Principal whose authenticating identity was removed cannot authorize further link/unlink operations even if its account is enabled and its timestamp recent. Atomic store checks must prevent concurrent revocation after Service prechecks from permitting a write. Unlink/relink must not revive old authorization. See [store guarantees](#sql-implementation-requirements). Sessions referencing an absent identity stop resolving on their next request; continuous-link/revocation checks on ordinary Resume require optional SessionValidator. Invalidating other sessions/password-change sessions remains application/session-store policy.

Existing identities, even on the same account, return `ErrConflict` rather than silently overwriting ownership. Service emits safe provision/link/unlink events through an optional native slog logger. For durable security audit requirements, the application's store should write an outbox/audit record in the same database transaction; slog delivery alone is not a transactional audit ledger.

### Provisioning

Nil policy denies unknown identities. `AutomaticProvisioning` explicitly permits separate account creation. Invitation/application-approved policies return an error unless authorized, and must consume one-use approval inside UserStore.Provision. Identical verified emails never merge users. Applications can show an explicit safe linking/recovery flow without querying or revealing whether an email belongs to another account.


### PostgreSQL implementation

[Atomic PostgreSQL Linking](#atomic-postgresql-account-linking) describes the optional built-in
store's account locks, identity uniqueness, revision receipts and last-method
checks. Password attachment/replacement uses SetLocal and revokes older account
sessions. [Integration tests](../database/README.md#database-integration-testing) exercise independent
connections rather than relying on the single-process test fixture.

## Application Sessions

`auth/session` uses [SCS v2](https://github.com/alexedwards/scs) rather than implementing cookie/session cryptography. Supply an application-owned initialized `*scs.SessionManager`; no mandatory database or global session manager exists.

```go
sessions, err := session.New(session.Options{
    Manager: scsManager, Origin: "https://app.example",
})
```

This function body is compile-checked. The manager must have nonnil Store and Codec. The store must support server-side expiration, invalidation and concurrency. Manager/store lifecycle, capacity, cleanup and infrastructure remain application-owned. Configure SCS before passing it to New, then use it exclusively through the Auth adapter. New copies configuration and enforces cookie/security settings without creating or stopping workers. The application constructs SCS explicitly (for example `scs.New()`, whose memory cleanup worker belongs to the application). The built-in SCS memory store is appropriate for disposable single-process examples, not durable multi-instance deployments.

| Option | Type | Default | Meaning |
| --- | --- | --- | --- |
| Manager | *scs.SessionManager | required | Initialized application-owned SCS manager with nonnil Store/Codec |
| Origin | string | required | Exact HTTPS origin without path/query/credentials |
| Lifetime | time.Duration | 8 hours | Positive, at most 24 hours |
| AllowLocalhost | bool | false | Literal loopback HTTP development only |
| Logger | *slog.Logger | nil | Optional safe session-invalidation event |

Cookies are HttpOnly, Secure, path `/`, host-only, SameSite=Lax and named `__Host-gomnium` in HTTPS deployments. Development uses `gomnium-dev`. SCS uses secure random opaque tokens; store tokens are hashed. Idle expiry is thirty minutes. Authentication state is server-side: internal user ID, external identity triple and authentication timestamp. External access/ID/refresh tokens are never session contents and never shown to JavaScript.

Wrap the finalized Router with `sessions.Middleware`. This loads/saves SCS and requires exact Origin for every unsafe method, including local login/link/logout. It no longer imposes no-store/no-referrer on unrelated safe Public resources. Missing Origin is rejected too. It deliberately supports same-origin browser flows, not unrestricted cross-origin cookie APIs. GET/HEAD must remain free of application mutations except state-protected OAuth callbacks. CORS cannot replace CSRF protection; nonbrowser/API-token authentication is a separate future path.

`Establish(ctx, principal)` rotates the session token and browser binding. Only a valid private-field Auth principal is accepted. `Logout(ctx)` destroys server-side state and expires the cookie; it does not revoke a Google/GitHub login or external token. `Binding` is created only in trusted loaded session context. All operations require the enclosing SCS middleware; calling them without it violates the adapter contract.

The Router adapter calls Service.Resume on every request, checking current account status/identity ownership and optional application SessionValidator policy. Existing in-flight handlers cannot be retroactively stopped by disable/logout. SCS stores using last-write-wins commits can race a concurrent logout/renewal against an older request; deployments needing strict cross-request revocation must use store/application revocation epochs or tombstones and serialize/check commits. This v1 does not promise transactional all-device logout or password-change revocation. Expiration and store cleanup/capacity must be operationally monitored.

### Response caching

Apply `session.NoStore(handler)` to every Public authentication endpoint, including login and callback failure paths before any session method is called. Use the same wrapper on Public account recovery/other sensitive responses if supplied by the application. Example function body (`localLogin` is an application http.Handler):

```go
err := r.AddPublicRoute("POST", "/auth/local/login",
    session.NoStore(localLogin), router.RouteOptions{})
```

NoStore sets `Cache-Control: no-store` and `Referrer-Policy: no-referrer` without wrapping/reducing ResponseWriter capabilities. Router's Auth adapter automatically applies these headers when its Secure guard runs, including rejected requests. Binding/Establish/Logout also mark their own responses sensitive; CSRF rejection and SCS store errors remain no-store. Session operations must happen before response headers/body are written. Downstream application code must not override the sensitive headers.

Unrelated safe Public static resources retain application cache/referrer headers, with or without an authenticated cookie; anonymous assets create no session cookie. SCS still applies its own Vary: Cookie and cookie-refresh/cache headers when a session is loaded. To avoid session loading, idle renewal or cookie variation entirely for truly shared assets, compose those assets outside the session middleware. No path-prefix heuristic or automatic Secure-route bypass is introduced.

### Tested logout and renewal limits

Sequential logout deletes the server record, expires the cookie, and denies subsequent old-token requests. Renewal deletes the old token, creates a new one and rotates browser binding; ordinary old-token requests fail before any concurrent stale commit.

SCS's thirty-minute idle timeout marks even a read-only loaded session modified. A request loaded before logout/renewal can later commit its snapshot to a last-write-wins store, recreating the deleted old token. Deterministic channel-coordinated tests demonstrate this for both logout and renewal, without sleeps or skipped assertions. This module deliberately does not claim strict immediate revocation from SCS Delete alone.

With an application-advanced durable revocation barrier and optional `auth.SessionValidator`, the next Service.Resume can reject the resurrected old record. Tests show this separate store-backed policy denying stale records while allowing fresh authentication. It is optional application policy, not a new SCS/session engine, a mandatory database, or automatic all-device logout. It cannot cancel a handler that already passed authentication; sensitive writes still require atomic application/store checks.


### PostgreSQL persistence

[The PostgreSQL session adapter](session/postgres/README.md) reuses established SCS
persistence with explicit migrations, sanitized errors and bounded scheduled
cleanup. [PostgreSQL revocation](#postgresql-session-revocation) maps successful Sync to
authoritative identity/account revisions without changing SessionRecord. The
[runnable example](#runnable-postgresql-auth-example) explicitly chooses account-wide logout.
Multi-replica browser transactions additionally require a shared one-use
Auth.Transactions store; durable SCS storage alone does not provide that capability.

## Router Authentication Middleware

`github.com/gomnium/gomnium/auth/middleware/authentication` integrates Auth with Router's existing Secure guard. Router itself does not import Auth and its Public/Secure classification is unchanged.

```go
adapter, err := authentication.New(service, sessions)
if err != nil { return err }
if err = r.SetGuard(adapter); err != nil { return err }
if err = r.Use(adapter.Middleware); err != nil { return err }
err = r.AddSecureRoute("GET", "/api/v1/profile", http.HandlerFunc(
    func(w http.ResponseWriter, req *http.Request) {
        principal, ok := authentication.From(req)
        if !ok { http.Error(w, "Unauthorized", 401); return }
        _, _ = w.Write([]byte(principal.User().ID))
    }), router.RouteOptions{})
if err != nil { return err }
handler, err := r.Finalize()
if err != nil { return err }
_ = sessions.Middleware(handler) // pass this handler to the application HTTP server
return nil
```

The function body is compile-checked in `auth/example_test.go`. Register Public login and callback endpoints explicitly outside Secure groups; register link/logout as Secure. No provider adds routes or starts a listener.

Session middleware must wrap the finalized handler; adapter.Middleware belongs in Router.Use (or trusted inherited scope), before the guard. Route middleware runs after the guard and is too late to authenticate. Omitting adapter middleware fails closed. Authentication failures are retained for Secure routes while Public endpoints remain reachable; no Secure content falls back to public login handlers.

The guard returns internal user ID as native `router.Identity.Subject`; `authentication.From(req)` returns the richer typed principal. Neither accessor trusts headers. Native Router route metadata, method and name remain available to [RBAC route middleware](rbac/README.md#router-authorization-middleware). Resumed principals include the trusted identity source, not stale role/group claims. Add explicit application permission checks after authentication and return `router.ErrForbidden` for authorization denial where a composed guard is used.

Missing, expired, disabled, removed-identity and invalid sessions yield generic 401. Infrastructure errors yield Router's existing safe 500; session backend load/save failures yield safe 503. Router's rejection prevents route middleware and handlers from running. Public callbacks use generic failures and fixed destinations, not raw provider errors or user-controlled redirects. See the complete tested executable flow in [Getting Started](#auth-getting-started).

The Auth guard marks Secure responses (including 401/500) no-store/no-referrer before dispatch. Wrap Public login/callback handlers in `session.NoStore` to cover success and failure responses; global session loading does not impose no-store on unrelated safe Public assets. The guard continues to fail closed and typed context access is unchanged. Optional UserStore SessionValidator runs through Resume; it adds application revocation policy but does not cancel already-authorized requests.

## Auth Security and Deployment Review

Auth v1 uses maintained protocol libraries and explicit trust boundaries. Automated tests are necessary but do not replace deployment review, provider interoperability validation or independent source review.

### Controls

- Verified identities reach Service only through trusted injected providers. HTTP claims and headers cannot construct a principal. Shape checks are not proof of provenance.
- Stable issuer/directory-scoped subjects replace email/username keys. No automatic email linking, role assignment, application profile overwrite or disabled-account reset occurs.
- Browser transactions use random state, nonce and verifier, S256, five-minute TTL, bounded capacity and one-use atomic consumption bound to the server-side browser session and provider configuration.
- OIDC signature, exact issuer, audience, expiration, issuance time, nonce, authorized party and optional tenant restrictions are mandatory. Accepted algorithms are restricted to RS256/ES256/PS256. GitHub identity comes from its authenticated numeric-ID API.
- Trusted URLs, exact callbacks, denied HTTP redirects, timeouts and response limits bound external HTTP work. Post-login destinations are application-fixed; discovery cannot come from users.
- LDAP requires LDAPS/StartTLS, certificate/hostname validation, escaped filters, restricted bounded search, context deadlines and connection cleanup. No plaintext/verification bypass option exists.
- Local verification uses the established Argon2id library, bounded PHC parameters, random salts, constant-time derived-key comparison, dummy work and finite immediate admission.
- Sensitive link/unlink operations revalidate their authenticating identity and enabled status, repeat checks after provider I/O, and pass the original SessionRecord into mandatory atomic store mutation checks. Browser linking remains bound to that original authentication.
- Session rotation, HttpOnly/Secure/SameSite cookies and exact unsafe-request origins reduce fixation, login CSRF and state-changing CSRF. Sessions remain distinct from external tokens.
- Slog events carry only static reason codes and provider names. No password/hash/code/token/bind details/session secrets/raw claim objects are logged. Raw upstream/store errors are replaced with safe sentinels.

### Application responsibilities and deliberate limits

Choose appropriate shared transactional account/session/transaction stores with capacity limits, expiry, infrastructure security and revocation semantics. Memory stores in tests are not durable and do not coordinate replicas. Persist transaction secrets securely; no bearer transaction values belong in logs. Account disable/current identity ownership is checked at request resumption; optional SessionValidator adds continuous-link and application revocation checks. Sensitive-operation writes additionally require atomic UserStore actor validation. None of these can retroactively stop an already running authorized handler. Strict concurrent logout requires store-level tombstone/revocation policy; see [Sessions](#application-sessions).

Add ingress/body/header limits, rate limiting, credential-stuffing protection, sensitive-operation step-up and monitoring. Per-instance Argon2 bounds do not bound all instances/processes. Benchmark hashing on deployment hardware. Library verification is constant-time for derived keys, not for complete login requests. Avoid leaking enumeration details in API responses, timing-sensitive custom stores or audit logs.

Supply exact externally visible HTTPS origin/callback configuration behind trusted proxies; never infer it from arbitrary Host/X-Forwarded headers. Enforce HTTPS at deployment. HTTP exceptions require explicit opt-in and literal loopback hosts. Do not mutate supplied transports, stores, roots or options concurrently. Applications and custom providers are trusted Go code; malicious in-process dependencies are outside package visibility guarantees.

Provisioning approvals and uniqueness belong inside database transactions. Native slog is optional operational logging, not a durable transactional audit record; use an application outbox for that requirement. No mandatory logger/global default is installed.

No live Google, Entra, AD FS, GitHub Enterprise or corporate AD credentials are exercised by normal tests. LDAP tests combine fake operations with real local TLS/StartTLS; OIDC tests verify real signatures from local test keys. The optional PostgreSQL persistence suite uses real isolated containers under the integration build tag; restricted agents compile it but must leave execution to trusted dev/CI. Live-provider interoperability testing remains required. There is no Docker permission workaround.

Deferred features: MFA/passkeys, SAML/Kerberos, SCIM/directory/Graph sync, nested directory groups, managed secrets, password recovery emails, frontend screens, automatic global logout/password-change policy, JWT/API-token issuance and authorization-server functionality. External groups never become application permissions automatically.

### Authoritative review references

[OWASP Authentication](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html), [OWASP Password Storage](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html), [OWASP OAuth2](https://cheatsheetseries.owasp.org/cheatsheets/OAuth2_Cheat_Sheet.html), [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700), [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html), [go-oidc](https://github.com/coreos/go-oidc), [oauth2](https://pkg.go.dev/golang.org/x/oauth2), [go-ldap](https://github.com/go-ldap/ldap), [argon2id](https://github.com/alexedwards/argon2id), [SCS](https://github.com/alexedwards/scs).

Dependency versions/licenses and vulnerability-scan results are recorded in the delivery report under ignored `internal/reports/`. The repository license allowlist is unchanged. The Go license gate covers reachable Go graphs (including integration-tagged tests), not all operating systems, assembly/C, documentation dependencies or arbitrary future build tags.

### Store guarantees and caching boundaries

Link/Unlink must transactionally check the original actor identity, enabled account, uninterrupted authorization/revocation history, target uniqueness/ownership and last-method constraints. Concurrent unlink/relink (including same-key ABA) must serialize against mutation. A Service precheck and a process mutex are insufficient across replicas. The optional [ORM UserStore](store/orm/README.md) implements these database invariants using account locks, uniqueness and persisted revision receipts. Its real PostgreSQL integration execution remains a release gate. The in-memory fixture remains test-only; other stores must implement the guarantees in [Identity and UserStore](#identity-and-userstore-1).

Optional SessionValidator supports a store-backed revocation policy on Resume, but the application must advance it on logout/password changes and choose authoritative ordering. SCS last-write-wins resurrection is explicitly exercised in tests for both renewal/logout, and the optional policy's denial of a resurrected record is separately tested. No strict immediate cross-request revocation is claimed.

Public login/callback responses require explicit session.NoStore wrappers, including error paths. Secure guard responses and session state changes/CSRF/store errors receive no-store protection. Unrelated safe Public assets keep their application cache policy; SCS cookie variation/idle refresh remains. Do not override sensitive headers downstream. Cookie and exact-Origin defenses remain enforced.

These checks cover revocations recorded by application stores/policy. Logging out at an upstream OIDC/GitHub site or revoking a remote grant does not automatically revoke Gomnium sessions; providers do not introspect every request. Applications must ingest the relevant revocation signal and advance their own policy when required.

[RBAC](rbac/README.md#security-and-revocation-limits) provides separate persistent additive authorization and
revalidates Auth continuity; ownership, tenant isolation and application approval
workflows remain application responsibilities.

## Custom Auth Providers

Providers implement `auth.Provider.Name` plus either CredentialProvider or BrowserProvider. Use a canonical lowercase Registry name and immutable/concurrency-safe configured instances. Import-time registration must not connect or start workers.

```go
// Function body in the custom provider package:
auth.MustRegister("company", func(o Options) (auth.Provider, error) {
    return New(o)
}, nil)
```

This registration shape is compile-checked in `auth/example_test.go`; application-defined Options/New are conceptual names. New must validate typed options, including nil dependencies. An optional Registry decoder can support dynamic maps without making Auth depend on a config format. Registration names are case-insensitive; identities remain case-sensitive. `auth.New` rejects nil/typed-nil results and a mismatched Name.

Credential providers verify submitted credentials against a trusted source and return bounded Claims with a stable key. Browser providers generate an authorization URL from the supplied Transaction and verify the callback exchange using existing maintained protocol libraries. FlowID must uniquely bind mechanism, issuer/instance, client and exact callback configuration; never include secrets. Browser Exchange must not claim to consume transactions: Service owns atomic state/browser/provider binding and one-use consumption.

Only return claims after verifying provenance. `Claims.Validate` verifies shape, not authenticity. Do not expose endpoints that turn arbitrary claim JSON into authenticated results. Return safe Auth sentinels; no raw credentials/provider errors in diagnostics. Never add permission decisions, automatic email linking, account persistence or session creation inside providers. Optional lifecycle interfaces are application-owned and must be documented; constructors, not imports, perform bounded I/O.

### Reusable contracts

Use public `auth/authtest.Credentials` for credential fixtures and `auth/authtest.Browser` with a simulated authorization server that actually verifies signatures/tokens. `authtest.Store` tests ownership, stable keys, metadata changes, conflicts and last-method behavior. `authtest.RevokedActor` tests that removed/relinked authenticating identities cannot authorize Link/Unlink. `authtest.ConcurrentStore` tests simultaneous provisioning uniqueness and last-method unlink protection; database providers should also exercise separately connected clients sharing the same test database. Provider-specific tests must cover cryptographic, TLS, timeout, malformed-input, replay and concurrency risks beyond the common contract.

Run the contract suite with `-race`. Test init/blank imports in separate packages, as Auth does in its private registration fixtures. Add meaningful failure-path tests and exceed 90% coverage for each production package. Test helpers are excluded only from instrumentation, never test execution. Do not replace real protocol validation with a fake provider success stub in protocol tests.
