# Locale ORM Store

`github.com/gomnium/gomnium/locale/store/orm` is Locale's relational Store.
It borrows an application-owned PostgreSQL `*sql.DB`; PostgreSQL is the only
supported v1 dialect. `New(Options{DB: db, Dialect: "postgres"})` validates without
connecting, migrating or registering a default. The pure Locale engine works
independently of this package and its database dependency.

`models/models.go` is authoritative for Language, Message, Translation,
TranslationRevision and CatalogState. Associated reviewed build-time constraints
live in `internal/tooling/localeorm`. The shared Gomnium ORM compiler generates
the facade, native Ent graph and schemas. There is no authored competing Ent
schema or custom SQL persistence layer. Ordinary persistence uses generated
facades; native Ent owns transactions and shared/exclusive catalog-row locking.

## Schema and publication

Languages have unique canonical tags, name, enablement, one enabled default and an
optional FK fallback. Messages have a unique stable key, source-language FK,
bounded serialized Descriptor, source fingerprint and obsolete marker.
Translations have a unique message/language FK pair, draft/review/publish status,
source revision, timestamp and bounded serialized working/approved content.
JSON is ordinary typed payload storage behind the generated ORM scalar; it is
never a second mapping or query engine. Translator context, origin, plural forms
and explicit public/external eligibility remain in the authoritative descriptor.

Every content edit/approval is appended to TranslationRevision with actor/action
and timestamp. CatalogState's singleton row is created only by the explicit Atlas
migration. Readers acquire a shared row lock; all administration writers acquire
an exclusive lock, read a consistent bounded aggregate, validate it, persist only
changes and increment its version in the same actual Ent transaction. Independent
processes therefore cannot mix catalog versions or publish an obsolete edit.
No-op synchronization does not advance the version. Reads load neither history
nor private record values. Public requests use immutable snapshots and make no
per-field SQL calls. Native raw graph access is trusted and can bypass this protocol.

The service checks RBAC before its business transaction; authorization is not
atomically coupled to RBAC's distinct policy transaction. An already-authorized
Locale operation may finish after a concurrent permission revocation. Failed
transactions roll back, uncertain commits return safe errors and require reload,
and no automatic write retry occurs. PostgreSQL timestamps are normalized to
microseconds before persisting the typed content and indexed timestamp together.

## Atlas ownership

Explicitly construct `migrate.New(db)` and invoke its `Up(ctx)` using deployment
DDL credentials. Locale owns `migrate/migrations/00001_locale.sql`, `atlas.sum`,
the exact desired `schema.sql`, initial lock-row SQL and
`gomnium_locale_atlas_revisions`. No automatic Schema.Create/reset/drop, shared
Auth ledger or Auth/SCS history changes are used. Existing important Locale tables
require verified schema comparison to a migrated reference before explicit
baseline, using the standard Database migration runner. No baseline is automatic.
Locale's graph has no FK to Auth and can be migrated independently; RBAC-based
administration still needs configured Auth/RBAC stores.

Use root `make orm-generate`/`make orm-check` and `make ent-check` to maintain
generated artifacts; `make atlas-generate` compiles snapshots offline and
`make atlas-check` validates exact snapshots/checksums. New reviewed migrations
use trusted `make atlas-diff OWNER=locale NAME=...` against an explicitly disposable
database. Never rewrite applied history. The initial snapshot test compiles Ent's
PostgreSQL schema through Atlas offline and compares exact DDL bytes.

The integration suite applies and replays Atlas, compares a reference schema,
uses real Auth/RBAC grants, exercises source invalidation and retained approvals,
tests two-pool publication visibility, optimistic concurrent edits, uniqueness/FKs,
history and borrowed-pool ownership. Trusted dev/CI must run it and combined
coverage; restricted-agent offline checks are separate evidence.
