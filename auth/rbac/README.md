# RBAC

`github.com/gomnium/gomnium/auth/rbac` authorizes trusted Auth principals with
persistent, additive permission grants. Authentication identifies an account;
authorization decides whether that account may perform an operation.

```go
store, err := rbacorm.New(rbacorm.Options{
    DB: pool, Dialect: "postgres", ManagementPermission: "policy:manage",
})
if err != nil { return err }
authorizer, err := rbac.New(store)
if err != nil { return err }
allowed, err := authorizer.Check(ctx, principal, "shipments:read")
if err != nil { return err } // Fail closed on operational or authentication errors.
if !allowed { return rbac.ErrDenied }
```

Here `pool` is the application-owned `*sql.DB`, and `principal` comes from
`auth.Service.Authenticate`, `Resume`, or trusted authentication middleware.
Import `rbacorm` from `github.com/gomnium/gomnium/auth/rbac/store/orm`. Complete
construction and Router examples are compile-checked in `example_test.go`.
Apply [migrations](#rbac-migrations-and-generation) and perform explicit operator
[bootstrap](#bootstrap) before authorization can grant access.

## New, Check, CheckAll and CheckAny

`New(Store)` validates an explicitly injected concurrent store, including typed
nil values. Independent authorizers share the supplied runtime store; there is
no Registry, global manager, implicit database connection or default instance.
The small `Store.Check` contract allows other trusted implementations, which must
preserve principal revalidation, consistent policy and failure behavior.

`Check(ctx, principal, key)` checks one permission. `CheckAll` requires every key;
`CheckAny` requires at least one. Empty requests deny, including ALL. Requests
contain at most 64 keys. Keys are exact lowercase ASCII `resource:action` values,
for example `users:read` and `shipments:create`. Unknown keys deny; ANY may still
allow through another known granted key. Malformed keys return `ErrInvalid`.
There is no case folding, trimming, wildcard, implicit administrator or superuser.
Dotted field keys such as `employees.salary:read` are accepted as distinct exact
grants; see the [future field authorization contract](#field-authorization-and-model-driven-ui).
No model-driven UI or automatic field enforcement layer is implemented.

Users may have many roles; each role has zero or one parent. Direct grants,
ancestor grants and all user roles combine by union. See [models](#roles-permissions-and-inheritance).
Revocations are read from the database on subsequent checks across instances;
sessions carry no authorization grants and permission decisions are not cached.

## Administration and inspection

The [ORM store](store/orm/README.md) exposes `CreateRole`, `UpdateRole`,
`DeleteRole`, `CreatePermission`, `AssignRole`, `RevokeRole`, `GrantPermission`,
`RevokePermission`, `SetParent` and `Inspect`. Every ordinary administrative call
requires a trusted principal with the explicitly configured management permission,
rechecked inside the mutation's transaction. `Inspect` lists sorted direct roles,
effective roles and permissions only for authorized administrators.

The management permission controls the complete RBAC policy, including delegation.
Treat it as sensitive. Role names have no special authority. Removing the final
management grant is allowed and can cause administrative lockout; bootstrap
cannot be replayed to recover it. Read the [administration guide](#administration-and-bootstrap).

## Errors

| Result | Meaning |
| --- | --- |
| `false, nil` | Permission denied, no roles, unknown permission or empty request |
| `ErrUnauthenticated` | Missing, disabled, deleted, unlinked or revoked actor |
| `ErrDenied` | Administrative permission missing |
| `ErrInvalid` | Invalid keys, UUIDs, metadata or request bounds |
| `ErrNotFound` | Administrative target does not exist |
| `ErrConflict` | Unique association/key or referential constraint conflict |
| `ErrCycle` | Requested hierarchy would contain a cycle |
| `ErrInitialized` | Bootstrap already used or policy already populated |
| `ErrConfiguration` | Missing dependency, unsupported dialect or management-key mismatch |
| `ErrIntegrity`, `ErrLimit` | Corrupt or excessive policy; never a partial allow |
| `ErrUnavailable` | Database/transaction failure, including uncertain commit |

Use `errors.Is`. Storage errors remove database details while retaining safe
Database categories and cancellation. No automatic transaction retries occur.

## Router and security

Use [Router middleware](#router-authorization-middleware) only inside Secure route options, after the
Auth guard. It requires both a trusted Auth principal and a successful Secure
guard for that same internal account. Public routes and middleware installed
before the guard cannot become privileged through RBAC.

RBAC does not implement ownership rules, tenant isolation, CSRF defenses or an
administration frontend/API. Applications enforce those separately. Read
[security and revocation limits](#security-and-revocation-limits) before deployment.

## Gofer migration and evaluation engine

Gofer authorized route patterns/methods from JWT role claims and a process-wide
route map. Gomnium uses exact permission keys independent of HTTP, Auth's private
principal boundary and authoritative persistent policy on every decision.
No legacy code or documentation is modified. The [engine decision](#evaluation-engine)
uses a small additive evaluator without Casbin or another dependency.

## Bounded bulk authorization

`Authorizer.CheckMany(ctx, principal, []rbac.Check)` accepts indexed exact-key
ALL/ANY checks and returns `[]bool` in the same order. Each Check has Match and Keys;
empty keys deny. The API validates the entire bounded batch and trusted principal
before store I/O. BulkStore optionally implements CheckMany; the production ORM
store resolves current effective grants once in the existing account-first,
receipt-validated, shared-policy-lock Ent transaction. No result survives an error.

```go
decisions, err := authorizer.CheckMany(ctx, principal, []rbac.Check{
    {Match:rbac.All, Keys:[]string{"employees:read","employees.first_name:read"}},
    {Match:rbac.All, Keys:[]string{"employees:read","employees.salary:read","employees.salary:export"}},
})
```

This is not a permission export, session cache or new role model. MaxChecks is 4096,
MaxCheckKeys is 16384 total key references, and each individual request retains the
existing 64-key bound. Missing grants/decisions never allow. Existing stores retain
individual Check fallback; that fallback preserves prior semantics but cannot
promise a single policy snapshot or one transaction. Wrappers should explicitly
forward BulkStore when supported. Independent calls always revalidate.


## Detailed reference

- [Field authorization and model-driven UI](#field-authorization-and-model-driven-ui)
- [Getting started](#getting-started)
- [Roles, permissions and inheritance](#roles-permissions-and-inheritance)
- [Router authorization middleware](#router-authorization-middleware)
- [Administration and bootstrap](#administration-and-bootstrap)
- [Security and revocation limits](#security-and-revocation-limits)
- [RBAC migrations and generation](#rbac-migrations-and-generation)

## Field authorization and model-driven UI

This is the shared field-authorization contract. Grid now consumes it for table
schemas and queries; generated write forms remain separate. RBAC v1 stores
and checks exact keys such as `employees:read`, `employees.salary:read`,
`employees.salary:create` and `employees.salary:update`. RBAC itself owns no Grid/form generator, model inventory, UI schema endpoint,
projection engine or field-policy administration frontend. Grid provides its own
authorized table-specific consumer without changing RBAC persistence.

### Stable permission identifiers

Resource actions and field actions have distinct identifiers and meanings:

| Key | Meaning |
| --- | --- |
| `employees:read` | Enter the employees read operation |
| `employees:create` | Enter the employees create operation |
| `employees:update` | Enter the employees update operation |
| `employees.salary:read` | Read the registered salary field |
| `employees.salary:create` | Supply salary when creating an employee |
| `employees.salary:update` | Modify salary on an existing employee |

The part before `:` is a stable permission namespace; dots are already accepted
by the current key grammar and PostgreSQL CHECK constraint. RBAC treats the
entire key as opaque and exact. A resource grant does not match dotted keys, and
a field grant does not imply its resource grant. There are no wildcard grants,
prefix matching or automatic create/update/read implications.

Metadata consumers must associate each identifier with an explicit
resource action or field action, rather than guessing its meaning by splitting
an arbitrary string. It must reject ambiguous or duplicate bindings. Stable
resource and field IDs are application schema identities, independent of Go
field names, SQL columns, labels or translations. Renaming a display label must
not reassign authority to another field. Changing a stable identifier requires
reviewed metadata/permission migration; no automatic grant migration is assumed.
The existing 64-byte limit on each side of `:` also applies to dotted namespaces.

All keys remain ordinary Permission records, granted by the existing
RolePermission association. User-to-role cardinality stays many-to-many, and
Role keeps its single optional parent. No role-to-field ACL table, role name in
ORM tags/Ent schemas/UI definitions, or inheritance redesign is needed.

### Resource and field policy composition

The safe default for backend consumers is **resource permission AND the exact
field-operation permission**, subject to metadata eligibility and application
record constraints. Resource permission alone never opens every field.

| Grants | Backend consequence |
| --- | --- |
| `employees:read` only | Resource read boundary allowed; no field is thereby readable |
| `employees.salary:read` only | Resource read boundary still denied |
| Both resource read and salary read | Salary may be projected if eligible and record access allows it |
| Resource update and salary update, without salary read | A write may be permitted; reading the stored salary remains denied |
| Any existing resource/field grants, but no grant for a new field | New field denied until explicitly approved and granted |

Sensitive fields must retain the explicit field-grant requirement even if a
future presentation convenience offers defaults for ordinary fields. Such
conveniences may describe a reviewed finite set of existing fields; they must
never expand a resource grant to newly discovered fields. Metadata can prohibit
a field from generic UI use entirely; an RBAC grant cannot override that
prohibition. These are additional eligibility checks, not negative role grants
or an allow/deny precedence engine. Additive union semantics remain unchanged.

The existing backend API can enforce a resource-plus-field requirement today:

```go
allowed, err := authorizer.CheckAll(ctx, principal,
    "employees:read", "employees.salary:read",
)
if err != nil { return err }
if !allowed { return rbac.ErrDenied }
// Return only an explicitly authorized projection, after ownership/tenant checks.
```

`Check("employees.salary:read")` checks that one key only; it does not silently
add the resource prerequisite. The application service composes the checks.
Metadata enforcement layers must do that composition consistently for
reads and writes, independently of HTTP or frontend components.

### Independent model metadata and safe defaults

Model/schema metadata consumers must provide stable resource/field IDs,
types, relation identity, validation and operation/UI eligibility separately from
role assignments. Model registration alone grants no permission. New or
unclassified fields are ineligible and denied until deliberately classified;
a migration adding a field must not silently broaden an existing role.

Never expose private authentication fields, secrets or credential hashes through
generated UI metadata, including their schema descriptions or values. Do not
automatically publish framework Auth graphs by reflecting their structs or Ent
schemas. Use explicit approved application projections and eligibility allowlists.
Native Ent sensitivity and write-only persistence are distinct concerns; neither
is a complete serialization or UI authorization policy. Sensitive metadata,
validation diagnostics and logging must not leak secret fields. No role names
belong in model declarations or generated schema/UI artifacts.

Read, create and update eligibility and permission are independent. A write-only
field can be supplied without granting read access; read-only fields cannot be
modified merely because they are displayed. Backend validation must reject or
safely ignore unauthorized input according to a documented service contract;
it must never mass-assign a raw request into the native ORM model.

### Disclosure surfaces beyond visible columns

Server-side authorization must cover requested projections and mutations before
they are executed. Removing a column from a frontend component is insufficient.
A future query/projection layer must also account for:

- Filtering and sorting: hidden values can be inferred from selection, ordering,
  counts and pagination. Require field read permission and explicit query
  eligibility before using a field in a filter/order expression.
- Export: require its resource operation (for example `employees:export`) and
  each exported field's read permission. Bulk output must not bypass projections.
- Relations: authorize the source relation, target resource and target fields,
  along with record restrictions. Foreign keys, existence, counts, eager loading
  and relation editors can disclose data even without a visible target field.
- Validation and serialization: reject unknown/private fields and avoid echoing
  unauthorized values through errors, aggregates, logs or full native entities.

UI field visibility is only the presentation consequence of backend authority.
A caller bypassing the UI must meet the same checks. Clients cannot assert
roles, authorized columns, schema eligibility or trusted permission results.

No effective role/field permission cache is introduced. Cross-instance
revocation follows the existing authoritative transaction protocol; future caches
require a separately reviewed invalidation/revocation design. Resource and field
checks remain additional to record ownership and tenant restrictions, composed
with AND. No ABAC language, record-policy engine or multi-tenancy is implemented.

### Grid v1 consumer

[Grid](../../grid/README.md#resource-field-and-action-security) now implements the authorized table-specific consumer
of this exact-key contract. Its `NewRBACPolicy` composes the existing Authorizer's
resource and field-operation checks; it creates no policy persistence or roles.
Other generated forms/CRUD remain separate. Grid's per-request metadata, filters,
sorts, export projection and relationship selectors require explicit grants.
Presentation visibility and row-action availability do not authorize endpoints.

### Grid request snapshots and row identity

Grid's optional BulkPolicy groups its exact resource/field/action checks into one
Authorizer.CheckMany call per involved Grid. The production ORM BulkStore uses the
same actor/receipt validation, account-first locks and shared policy lock as Check.
Inherited roles and multiple-role grants are read once; concurrent hierarchy/grant
writers cannot produce mixed decisions inside the batch. Empty/unknown grants deny,
store errors discard every decision, and additive semantics remain unchanged.

The private decision map is bound to one Grid operation and trusted Auth session.
No decision is stored on a process-wide Grid or reused by the next HTTP request.
Already-authorized in-flight operations may finish during a concurrent revocation;
executing Controllers still independently enforce their own policy/business rules.

The exact key `employees.public_id:identify` can permit use of a stored public UUID
by an explicitly configured row-key resolver without granting normal field read,
filter, sort or export. It is separate from InternalPermission for callback data.
Neither a row key nor frontend action availability proves authorization. See
[the row identity contract](../../grid/README.md#secure-row-identity).

## Getting started

Use the completed [Auth module](../README.md) to obtain a trusted principal and
an application-owned PostgreSQL pool. The RBAC ORM store borrows that pool and
never owns shutdown. Construction performs no connection, migration or bootstrap.

```go
policyStore, err := rbacorm.New(rbacorm.Options{
    DB: pool,
    Dialect: "postgres",
    ManagementPermission: "policy:manage",
})
if err != nil { return err }
authorizer, err := rbac.New(policyStore)
if err != nil { return err }
```

Import `rbac` from `github.com/gomnium/gomnium/auth/rbac` and `rbacorm` from
`github.com/gomnium/gomnium/auth/rbac/store/orm`. All instances using the same
policy must configure the same management permission. It is persisted by the
one-use operator bootstrap; a mismatch fails closed.

A deployment applies Auth history first and RBAC history second using explicit
DDL credentials. Ordinary application startup uses the already-migrated schema.
See [migrations](#rbac-migrations-and-generation). An operator then explicitly selects an existing
enabled Auth UUID and runs [bootstrap](#bootstrap), outside the
login flow. Merely authenticating, including the first successful login, never
initializes RBAC or grants a role.

With the operator's authenticated principal, register permission definitions,
create roles, grant permissions and assign roles to internal user UUIDs:

```go
permission, err := policyStore.CreatePermission(ctx, operator, "shipments:read", "Read shipments")
if err != nil { return err }
role, err := policyStore.CreateRole(ctx, operator, rbac.RoleInput{
    Key: "dispatch", Name: "Dispatch operators",
})
if err != nil { return err }
if err = policyStore.GrantPermission(ctx, operator, role.ID, permission.ID); err != nil { return err }
if err = policyStore.AssignRole(ctx, operator, userID, role.ID); err != nil { return err }
```

Each administrative operation is individually atomic. Applications decide how
to present multi-operation provisioning and handle partial completion between
calls. No bulk provisioning transaction or management HTTP API is included.

Check business operations using the user's principal:

```go
allowed, err := authorizer.CheckAll(ctx, principal, "shipments:read", "shipments:update")
if err != nil { return err }
if !allowed { return rbac.ErrDenied }
// Apply resource ownership and tenant checks before performing the operation.
```

The example grants only `shipments:read`, so the ALL request above denies until
an authorized manager explicitly registers and grants `shipments:update` too.
Use `CheckAny` when any one supplied permission is sufficient. Both methods deny
empty requests. HTTP applications install the [Router adapter](#router-authorization-middleware).

## Roles, permissions and inheritance

The authoritative structs are `auth/rbac/store/orm/models/models.go`, compiled by
Gomnium ORM into schemas, a native Ent graph and typed facade methods. Auth keeps
its existing User graph. RBAC references that account's internal UUID; email,
provider subjects and profile groups cannot grant roles.

| Model/table | Identity and integrity |
| --- | --- |
| Role / `gomnium_rbac_roles` | Generated UUID, unique exact immutable key, name, description, created/updated timestamps, optional parent UUID |
| Permission / `gomnium_rbac_permissions` | Generated UUID, unique exact immutable key, description |
| UserRole / `gomnium_rbac_user_roles` | Generated association UUID, Auth UUID FK, role FK, unique `(user_id, role_id)`, creation timestamp |
| RolePermission / `gomnium_rbac_role_permissions` | Generated association UUID, role/permission FKs, unique `(role_id, permission_id)` |
| PolicyLock / `gomnium_rbac_policy` | Database-owned singleton synchronization row; permanent management-key bootstrap marker |

The extra association UUIDs support the existing generated scalar-key facade;
the unique pairs enforce the required cardinality. These do not introduce a
second identity system. All FK deletions use RESTRICT. The cross-graph Auth FK
lives in RBAC's separately versioned [migration](#rbac-migrations-and-generation).

### Exact keys

Role keys match `[a-z][a-z0-9._-]{0,63}`. Permission keys contain exactly two such
components separated by `:`. No normalization or wildcard interpretation occurs.
Dotted namespaces such as `employees.salary:read` use the same Permission and
RolePermission models. Resource and field permissions remain distinct exact keys;
see [future field policy composition](#field-authorization-and-model-driven-ui).
Human names are required, at most 256 bytes. Descriptions are optional, at most
2048 bytes. API metadata rejects NUL, CR and LF. Database constraints additionally
enforce key grammar, length bounds, uniqueness and direct self-parent rejection.
Keys are immutable; changing a display name never changes grants.

### Cardinality and direction

Users have zero, one or multiple roles; a role can belong to many users. A role
has zero or one parent; a parent can have multiple children. Inheritance has
multiple levels. A child's effective permissions include its own grants plus
its parent's grants and all ancestor grants. A parent does not inherit from its
children. Multiple assigned roles combine by union.

`SetParent(ctx, actor, roleID, parentID)` replaces the optional parent. Pass
`uuid.Nil` as parentID to remove inheritance. The API rejects self-parenting,
missing parents and indirect cycles, including conflicting concurrent changes.
An exclusive database policy-row lock serializes every hierarchy mutation.
Checks hold a shared lock while reading roles, ancestors and grants. No separate
process mutex, role closure cache or session snapshot affects these decisions.

Changing an ancestor affects every descendant on the next check. Removing a
single role/grant does not deny a permission still supplied through another role
or ancestor. `DeleteRole` atomically removes its assignments and grants and
clears its children's parent pointer; children keep their own permissions and
never automatically adopt the deleted role's parent.

### Bounded inspection

V1 supports at most 4096 roles, 4096 permission definitions and 256 directly
assigned roles per user. Requests check at most 64 permission keys. Overflow or
corrupt ancestry fails closed without returning partial authorization results.
The bounded hierarchy read favors correctness over large-policy throughput;
benchmark before proposing a different storage/evaluation strategy.

`Inspect(ctx, manager, userID)` requires management authority even for the
manager's own account. It returns detached metadata sorted by key, with direct
and effective roles distinguished. Callers own returned values; changes to them
never mutate the database. No inspection HTTP endpoint is supplied.

## Router authorization middleware

Import the adapter as `authorization` from
`github.com/gomnium/gomnium/auth/middleware/rbac`. Inject an authorizer explicitly:

```go
authenticationAdapter, err := authentication.New(service, sessions)
if err != nil { return err }
permissions, err := authorization.New(authorizer)
if err != nil { return err }
r, err := router.New("stdlib", stdlib.Options{})
if err != nil { return err }
if err = r.Use(authenticationAdapter.Middleware); err != nil { return err }
if err = r.SetGuard(authenticationAdapter); err != nil { return err }
api, err := r.SecureGroup("/api")
if err != nil { return err }
v1, err := api.Group("/v1")
if err != nil { return err }
if err = v1.GET("/shipments", handler, router.RouteOptions{
    Middleware: []router.Middleware{permissions.Require("shipments:read")},
}); err != nil { return err }
compiled, err := r.Finalize()
if err != nil { return err }
httpHandler := sessions.Middleware(compiled)
```

`sessions` is the configured Auth SCS manager; `service` uses the existing Auth
UserStore. The complete construction example in `example_test.go` is compile-checked.
`RequireAll` and `RequireAny` accept multiple keys and snapshot the supplied slice.
An empty or malformed requirement fails closed with a safe server error.

### Ordering and groups

Router executes global middleware, parent-to-child group middleware, Secure
guard, route middleware, then the handler. Install authentication globally and
RBAC in **RouteOptions.Middleware**. For nested groups, place the requirement on
each protected route or use an application registration helper that supplies
these route options. Ordinary `Group.Use` runs before the guard and cannot install
authorization that depends on successful guard execution.

The adapter requires `authentication.From(req)`, `router.IsSecure(req)` and
`router.IdentityFrom(req)` for the same account. A Public route with RBAC attached
does not gain privileges: it is denied. An RBAC middleware placed globally or in
`Group.Use` also denies. Missing guards still fail Router finalization. Existing
Secure inheritance and rejection of Public descendants remain unchanged.

### Responses

| Condition | HTTP status |
| --- | --- |
| Missing/invalid/disabled/revoked authentication | 401 |
| Insufficient or unknown permission | 403 |
| Public route, absent successful guard or mismatched account | 403 for an authenticated caller |
| Missing authorizer, invalid requirement, database/transaction failure | 500 |

Responses contain generic HTTP status text, never role names, account details or
SQL. RBAC responses set `Cache-Control: no-store` and `Referrer-Policy: no-referrer`;
the existing Auth guard keeps its protections when it rejects before RBAC runs.
RBAC preserves the writer and does not buffer or wrap responses.

SCS's exact Origin checks still protect unsafe browser requests. RBAC does not
replace CSRF protection, CORS, application ownership rules or tenant isolation.
No authorization metadata comes from client headers, role names or JWT claims.

## Administration and bootstrap

All ordinary administrative APIs live on `auth/rbac/store/orm.Store`. Every call
accepts an Auth-created actor and rechecks its enabled account, authenticating
identity/receipt continuity and current management permission inside the same
transaction as the policy operation. Passing a target UUID never proves authority.

| API | Behavior |
| --- | --- |
| `CreateRole(ctx, actor, RoleInput)` | Create an empty, unassigned role |
| `UpdateRole(ctx, actor, id, name, description)` | Update labels; preserve stable key |
| `DeleteRole(ctx, actor, id)` | Revoke assignments/grants and detach children atomically |
| `CreatePermission(ctx, actor, key, description)` | Register a unique definition; grant nothing |
| `AssignRole(ctx, actor, userID, roleID)` | Add unique direct assignment to an existing Auth account |
| `RevokeRole(ctx, actor, userID, roleID)` | Remove direct assignment |
| `GrantPermission(ctx, actor, roleID, permissionID)` | Add a unique association between existing records |
| `RevokePermission(ctx, actor, roleID, permissionID)` | Remove direct grant |
| `SetParent(ctx, actor, roleID, parentID)` | Replace single parent; zero UUID removes it |
| `Inspect(ctx, actor, userID)` | Sorted assigned/effective roles and permissions |

Missing records return `ErrNotFound`; duplicate keys/associations return
`ErrConflict`. Assignments to disabled accounts grant no usable authority while
disabled; reenabling follows Auth's session revocation rules. Disabled target
accounts can still be inspected and have assignments removed by a valid manager.

The configured management permission controls **all policy administration**,
including assigning it to another account or oneself. Ordinary authenticated
users cannot escalate. Applications that require separation of duties or approval
workflows must place their trusted administrative service in front of these APIs.
No implicit role called `admin`, protected role name or special bypass exists.

### Bootstrap

Bootstrap is an explicit **operator-only process capability**. Never call it from
login, callback, provisioning, a public endpoint or an unattended startup hook.

1. Explicitly apply Auth and RBAC migrations with deployment DDL credentials.
2. Verify the intended existing, enabled Auth internal UUID through a trusted
   operational channel. Email and provider groups are insufficient selection rules.
3. Construct the store with the chosen exact `ManagementPermission`.
4. From a one-off trusted operator program, execute:

   ```go
   role, err := policyStore.Bootstrap(ctx, selectedAuthUUID, rbac.RoleInput{
       Key: "policy-operators", Name: "Policy operators",
   })
   if err != nil { return err }
   ```

5. Authenticate as that account normally. Its principal can now manage RBAC.
   Register application permissions and grant them explicitly as needed.
6. Retain the operational record of the selected account, role and permission;
   RBAC v1 supplies no persistent administrative audit ledger.

Bootstrap creates only the selected role, the management permission and their
assignment/grant, in one transaction. It grants no application permissions.
Concurrent attempts serialize; the permanent policy marker allows exactly one
successful initialization. The marker remains even if every role is later removed.
An existing/populated policy cannot be adopted or reset through Bootstrap.

Removing the last usable management grant can lock out policy administration.
Recovery requires a separately reviewed, audited operator database migration
under maintenance controls; no recovery bypass or reset API is provided. Runtime
applications must not expose raw model clients, database credentials or Bootstrap
to untrusted callers. They are deliberate trusted persistence/operator capabilities.

## Security and revocation limits

### Trusted identity and default deny

Authorization accepts an `auth.Principal`, whose trusted fields have no public
constructor. A string user UUID, external provider Claims, browser header or role
name is not authentication evidence. The ORM store verifies the principal's
current enabled account and Auth receipt continuity for every check and mutation.
Disabled/deleted accounts, unlink/relink history, account session-version changes,
expired receipts and stale actors fail closed. Auth owns authentication policy;
RBAC never changes it or populates sessions with permissions.

Exact additive grants combine by union. Missing roles and unknown permissions
deny. External emails, OIDC/LDAP groups and GitHub organization membership grant
nothing. Administrators use the configured management permission; no role name
or account ID is implicitly privileged. Inspection requires management authority.

### Transaction protocol

Each operation opens one real generated Ent transaction on the borrowed pool,
using PostgreSQL READ COMMITTED. It locks the actor and any target Auth accounts
in UUID order with `FOR SHARE`, before acquiring the singleton policy row. Auth's
account-first `FOR UPDATE` mutations conflict with these locks. The existing Auth
receipt SQL is shared through `auth/internal/continuity`; it executes inside
RBAC's transaction rather than through a separate Auth pool/transaction.

Checks hold a shared policy-row lock throughout the bounded hierarchy/grant
read. Administration holds an exclusive policy-row lock, re-evaluates the
actor's current management permission, then writes with Gomnium ORM in that
same transaction. Concurrent hierarchy updates therefore cannot combine into a
cycle, and revoking a manager prevents subsequent administrative writes from
using its previous grants. Duplicate associations and FK integrity are additionally
protected by database constraints. Failures/panics roll back; uncertain commits
return failure and are never automatically retried.

The narrow PostgreSQL-specific code performs cross-graph account locking and
Auth receipt continuity. Native Ent row locks synchronize the RBAC policy row.
Ordinary role/permission/association CRUD, queries and relationships use generated
Gomnium ORM facades. Unsupported dialects fail construction explicitly.

The policy lock is intentionally coarse: concurrent checks can proceed together,
while administrative writes serialize. Large changes may block checks until
completion; use contexts/deadlines and measure throughput for the deployment.
The hierarchy is bounded to 4096 roles; effective grants to 4096 permissions;
user assignments to 256 roles. Exceeding bounds returns an error and never a
partial authorization result.

### Revocation and in-flight work

No decision cache, session permission list, process snapshot, watcher or event bus
participates. A check beginning after an acknowledged policy commit sees that
revocation through the authoritative PostgreSQL primary. Do not direct policy
reads to asynchronously replicated read replicas. A request that already passed
its check may continue; RBAC cannot cancel an authorized handler or atomically
couple a later business write to that earlier check. Application operations with
stronger needs require their own reviewed transaction and ownership/tenant policy.

Auth's existing SCS late-commit/session resurrection limitations remain. RBAC
revalidates receipt revisions and does not promise logout alone advances Auth
revocation policy. Follow [Auth revocation](../README.md#postgresql-session-revocation).

Native ORM/Ent clients and direct SQL are trusted escape hatches. Changes made
outside this Store's locking protocol can bypass cycle, bounds and administration
rules; database FK/unique/self-parent constraints still apply. Use Store APIs for
runtime policy changes and quiesce traffic for reviewed corrective migrations.

No audit ledger, explicit deny precedence, ABAC language, tenant system, ownership
engine, frontend or administrative HTTP service is implemented.

### Future resource and field authorization

The [field authorization contract](#field-authorization-and-model-driven-ui) reserves distinct
resource/field actions, explicit resource AND field checks, safe denial for new
fields and independent read/create/update grants. Future metadata must classify
fields independently of roles and exclude private Auth fields/secrets. Filtering,
sorting, exporting, relation loading, validation and serialization are disclosure
surfaces. UI visibility never substitutes for server-side authorization. These
requirements add no frontend generator, metadata endpoint, separate ACL table,
ABAC engine, tenant system or permission cache to v1.

### Evaluation engine

Casbin supports RBAC role hierarchies and separates policy persistence through
[adapters](https://casbin.apache.org/docs/adapters/); distributed policy changes
also require deliberate synchronization, such as its
[watchers](https://casbin.apache.org/docs/watchers/).
For this exact-key additive model with one parent per role, a bounded union and
ALL/ANY membership test is sufficient. Using Casbin would add a second policy
representation and synchronization work without removing Auth continuity,
transactional administration or hierarchy integrity responsibilities. RBAC v1
therefore uses the small evaluator in `auth/rbac`, keeps Gomnium ORM authoritative,
and adds no Casbin dependency, adapter or competing policy state.

## RBAC migrations and generation

RBAC has its own Atlas history under `auth/rbac/store/orm/migrate/migrations`:
`00001_rbac.sql` and `atlas.sum`, with desired `schema.sql` and reviewed
`integrity.sql`. Its revision table is `gomnium_rbac_atlas_revisions`.
Auth's existing migration bytes, versions, checksums and revision table remain
unchanged. SCS also retains its independent history.

### Explicit application

Apply Auth migrations first because RBAC's user assignment FK references
`public.gomnium_auth_users(id)`. Sharing a pool does not merge Ent graphs or
transactions. Use deployment DDL credentials and call the runners explicitly:

```go
accounts, err := authorm.Migrations(pool)
if err != nil { return err }
if _, err = accounts.Up(ctx); err != nil { return err }
policy, err := rbacorm.Migrations(pool)
if err != nil { return err }
if _, err = policy.Up(ctx); err != nil { return err }
```

Import `authorm` from `github.com/gomnium/gomnium/auth/store/orm` and `rbacorm`
from `github.com/gomnium/gomnium/auth/rbac/store/orm`. Runtime construction and
package imports never run migrations or `Schema.Create`. No reset/drop/Down API
is provided. Existing important schemas need verified comparison with a migrated
disposable reference before explicit Atlas Baseline; never guess a baseline.

The initial RBAC history creates roles, permissions, both associations and the
singleton synchronization row. It creates no role, permission or administrator
account. `integrity.sql` adds the cross-graph Auth FK and the empty policy row;
it does not duplicate Auth model declarations or schema ownership.

### Authoritative generation

`models/models.go` and the reviewed metadata in `internal/tooling/rbacorm`
generate `models/schema`, `models/ent` and `models/orm_gen.go` through the existing
Gomnium ORM compiler. Commit these generated artifacts and use:

```sh
make orm-generate
make orm-check
make ent-check
make atlas-check
```

`orm-check` and `ent-check` include both Auth and RBAC graphs. `atlas-check`
compares offline compiled snapshots and validates all three Atlas histories.
Generated production code stays compiled and instrumented in raw coverage.
Only files with Go's standard leading generated marker are exempt from the
handwritten coverage threshold. The declarations directory is not excluded.

For a reviewed future schema change, regenerate/review the desired snapshot
with `make atlas-generate`. A trusted developer can use
`make atlas-diff OWNER=rbac NAME=reviewed_description` against an explicitly empty
disposable PostgreSQL database through `GOMNIUM_DEV_DATABASE_URL`. Diff replay
includes Auth prerequisites in each rolled-back transaction. Never edit an applied
history file or refresh checksums to hide drift. New history and snapshot changes
need owner review before deployment.

### Verification boundaries

Restricted agents run offline generation/integrity checks, unit/scoped/full
verification, race tests and unit coverage. The integration sources can be
compile-checked with `go test -tags=integration ./auth/... -run '^$'`; this does
not execute or verify PostgreSQL behavior.

Trusted `dev` or CI must execute:

```sh
go test -race -tags=integration ./auth/... -count=1 -timeout=15m
make coverage MODULE=auth INTEGRATION=1
```

The container suite covers migrations/schema comparison, foreign keys, unique
associations, hierarchy races, cross-instance grants/revocation, rollback,
store/pool reconstruction, stale/disabled actors and an existing browser session.
Do not grant restricted `agent` Docker/sudo access. Unit coverage is never
reported as successful PostgreSQL verification.
