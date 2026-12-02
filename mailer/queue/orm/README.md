# PostgreSQL ORM queue store

Import `github.com/gomnium/gomnium/mailer/queue/orm` (commonly queueorm) and
`github.com/gomnium/gomnium/mailer/queue/orm/migrate`. Supply an application-owned
*sql.DB from Gomnium Database's PostgreSQL provider. Only Dialect "postgres" is
supported. New borrows the pool and performs no network I/O or migration.

```go
runner, err := migrate.New(db)
if err != nil { return err }
// Explicit deployment step, never package import or request startup magic.
versions, err := runner.Up(ctx)
if err != nil { return err }
_ = versions
store, err := queueorm.New(queueorm.Options{DB: db, Dialect: "postgres"})
```

The independent Atlas ledger is gomnium_mailer_atlas_revisions; the only queue
table is public.gomnium_mailer_jobs. The versioned history and atlas.sum are committed.
00002_payload_limit.sql widens only the payload CHECK to 45 MiB serialized JSON;
the initial migration bytes remain unchanged. Existing pending data is retained.
Apply the forward migration explicitly before enqueueing larger jobs.
Existing important data must use Runner.Check against a separately migrated
reference before any explicit baseline; never reset/drop or call Schema.Create.
See the [Database migration contract](../../../database/README.md#atlas-versioned-migrations).

Options.MaxPayloadBytes defaults to 2 MiB encoded MIME, with a 32 MiB ceiling.
Configure it together with queue.Options.MaxPayloadBytes and the direct Mailer
limits; workers inherit the store limit on reload. Pre-decode serialized-length
checks and post-decode MIME/envelope limits prevent malformed rows from reaching
transport. The TEXT column, entities, transactions and ledger are unchanged.

models/models.go plus internal/tooling/mailerorm's reviewed metadata are the sole
authored entity declarations. Gomnium ORM generates native Ent schemas/client
and the typed facade. All ordinary job persistence uses that facade. Native Ent
provides transactions and row locks; SELECT clock_timestamp() is the single narrow
SQL boundary to obtain database lease time in the same actual transaction. There
is no handwritten SQL storage engine. Claim uses SKIP LOCKED; token/expiry fencing
protects stale completions. No transaction stays open during SMTP work.

Generate/check from the root with make orm-generate / make orm-check. make ent-check
includes the same compiler pipeline, and make atlas-check verifies snapshot bytes
and immutable history checksums. The build-time Atlas tool supports OWNER=mailer
for explicit reviewed diffs against disposable empty databases in trusted dev/CI.

Unit tests execute generated facade paths through sqlmock to exercise transaction
errors and safe status handling; these do not certify PostgreSQL locking or SQL
behavior. Tagged Testcontainers tests cover actual Atlas application/reference
comparison, independent clients, durable attachments, idempotency, retry limits,
concurrent claims, lease recovery, stale completion, cancellation and shutdown.
Additional cases parse and verify five durable attachments (two named PDFs, CSV,
Unicode PDF and inline CID), deleted files, restart, retry, configured boundaries,
concurrent larger sends, the 32 MiB configuration, malformed/over-limit reloads and
forward migration of a pending v1 job.
They must run in trusted dev/CI:

```sh
go test -race -tags=integration ./mailer/... -count=1 -timeout=15m
make coverage MODULE=mailer INTEGRATION=1
```

Restricted agent work may compile these tests with -run '^$' but must not run
containers or claim integration success. Generated production code remains in raw
coverage; only the standard generated-header files are exempt from the handwritten
threshold. Models have no handwritten production statements. [Status, ownership,
privacy and retry contract](../README.md).
