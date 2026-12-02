# ORM RBAC store

`github.com/gomnium/gomnium/auth/rbac/store/orm` implements authoritative RBAC
checks and privileged administration through Gomnium ORM and real Ent transactions.

```go
store, err := rbacorm.New(rbacorm.Options{
    DB: pool, Dialect: "postgres", ManagementPermission: "policy:manage",
})
if err != nil { return err }
authorizer, err := rbac.New(store)
if err != nil { return err }
```

| Option | Required value / ownership |
| --- | --- |
| `DB *sql.DB` | Existing application-owned PostgreSQL pool; never closed by this store |
| `Dialect string` | Exactly `"postgres"`; no unverified dialect fallback |
| `ManagementPermission string` | Valid exact permission key; must match all instances and the bootstrapped policy |

Construction performs no I/O, migration, worker startup or bootstrap. `Migrations`
configures an independent Atlas runner; apply Auth history first. The role,
permission, user-role and role-permission structs in `models` generate the native
Ent graph and facade through the existing ORM compiler. No Auth user model or
independent Ent persistence engine is maintained here.

`Check` implements `rbac.Store`; ordinarily call it through `rbac.Authorizer`.
Administration uses the explicit methods documented in the
[administration guide](../../README.md#administration-and-bootstrap). All ordinary calls require a
trusted actor with the configured management permission. `Bootstrap` is a distinct
one-use operator capability and must never be exposed by a request or login flow.
`Inspect` lists direct roles, inherited roles and effective permissions only to
managers. No raw principal can be manufactured from a target UUID.

The database policy row synchronizes reads and edits across independent pools.
Checks revalidate Auth receipt continuity and read fresh grants under a shared
policy lock. Mutations revalidate the actor and its current management permission
under an exclusive lock in that same transaction. Every role has zero or one
parent; concurrent reparenting cannot introduce cycles through the Store API.
No policy decision cache exists. Read the
[security protocol and limits](../../README.md#security-and-revocation-limits), [model rules](../../README.md#roles-permissions-and-inheritance)
and [migration guide](../../README.md#rbac-migrations-and-generation).

Run `make verify MODULE=auth`, `make coverage MODULE=auth`, generation checks and
full `make verify`. The real PostgreSQL/Testcontainers suite and combined >90%
per-handwritten-package coverage gate require trusted dev/CI. Restricted-agent
compilation is not PostgreSQL execution.

CheckMany implements the optional RBAC BulkStore contract. One bounded batch uses
one actual Ent transaction and one actor/receipt validation, shared policy lock and
bounded effective-role/grant load. Single Check delegates to that same path. Locks,
principal/tombstone/revision checks, inheritance, error sanitization and application
pool ownership are unchanged. No schema/migration or stored permission cache is
introduced. Tagged tests compare bulk/single decisions, concurrent revocations and
stale/disabled/deleted principals; trusted PostgreSQL execution remains required.
