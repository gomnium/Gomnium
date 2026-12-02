# RBAC v1 implementation decision — 2026-10-29

The explicit owner request authorized this module and supersedes the earlier
proposal's deferred scope. [The public reference](../../../../../auth/rbac/README.md)
and [security protocol](../../../../../auth/rbac/README.md#security-and-revocation-limits) describe the actual
implementation. No CLI, controllers, Skeleton or management frontend are authorized.

The evaluator is a bounded additive union of exact permission keys, with explicit
ALL/ANY requests and empty-set denial. Casbin is not introduced: a second policy
representation would add work without solving transaction/identity continuity.

The authoritative Gomnium ORM structs generate a separate RBAC facade/Ent graph.
UserRole has a database FK to existing Auth UUIDs, not a duplicated User entity.
User/role and role/permission pairs are unique many-to-many associations; each role
has one optional parent. Global policy-row locking serializes writes and cycle
checks across processes. Reads hold a shared lock while resolving current grants.
Auth account locks and the shared receipt-continuity SQL execute inside that same
RBAC Ent transaction. No pool sharing assumption or separate Auth transaction
substitutes for this boundary.

Every ordinary administrative API requires current management permission in that
transaction. Bootstrap is a distinct operator-only one-use capability. Role names
have no special powers; provider emails/groups never confer grants. Native clients
and direct SQL remain trusted escape hatches. No audit ledger or approval workflow
is supplied; resource ownership/tenancy remain separate application concerns.

Independent Atlas history and explicit Auth-first migration order preserve Auth
and SCS history. See [the completion evidence](../reviews/rbac-v1-2026-10-30.md)
for executed checks and coverage. Real PostgreSQL/Testcontainers concurrency,
revocation and combined coverage remain required from trusted dev/CI; restricted
agent tagged compilation is not live verification. Stop for owner source review.

The follow-up [field authorization contract](../../../../../auth/rbac/README.md#field-authorization-and-model-driven-ui)
uses the existing exact dotted keys and associations. Future backend enforcement
composes resource AND field grants, independent read/create/update, metadata
eligibility and record restrictions. Newly introduced fields default deny, secret
Auth metadata never enters generic UI generation, and query/export/relation paths
are disclosure surfaces. No generator, schema endpoint, field administration UI,
ABAC, tenancy or permission cache is implemented by this follow-up.
