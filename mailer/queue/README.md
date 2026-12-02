# Optional reliable Mailer queue

Import `github.com/gomnium/gomnium/mailer/queue` only when durable asynchronous
submission is needed. It is independent of direct sends. The production
[ORM store](orm/README.md) uses PostgreSQL with generated Gomnium ORM models,
native Ent transactions and independent Atlas history. No scheduler, worker,
database or connection is created implicitly.

## New and Enqueue

```go
store, err := queueorm.New(queueorm.Options{DB: db, Dialect: "postgres"})
if err != nil { return err }
outbox, err := queue.New(queue.Options{Mailer: mail, Store: store})
if err != nil { return err }
job, err := outbox.Enqueue(ctx, mailer.Message{
    To: []string{"john@example.com"}, Subject: "Your invoice", Text: "Attached.",
    Attachments: []mailer.Attachment{{Filename: "invoice.pdf", Data: pdfBytes}},
}, "invoice:123:v1")
```

DB is an application-owned native SQL pool; Mailer prepares messages using the
same default From and limits as direct sends. The queue renders nothing later:
call mail.RenderTemplate before Enqueue for templated email. Enqueue snapshots
encoded MIME, envelope, Date, Message-ID and attachment bytes before returning.
No temporary paths or template identifiers are persisted. Restarting or editing
a source template/file cannot change a queued message. SMTP credentials are
never part of its payload.

Enqueue success means durable database acceptance, not SMTP acceptance. A commit
or connection error may leave enqueue outcome uncertain: retry with the same
idempotency key. Empty keys opt out. Keys are at most 200 bytes and are SHA-256
hashed before storage. Repeating a key with identical original Message fields
and resolved sender returns the original status; different content conflicts.
The hash uses the original Message representation (including list order and
filename/type/content), not the generated Date/MIME boundary/Message-ID. Rendered
content is part of that representation. Key matching is exact and case-sensitive.
Changing limits/templates does not create a second job for an existing key.
Deleting a terminal job releases its key. Hashes are not encryption.

MaxPayloadBytes defaults to 2 MiB and accepts 1 byte through 32 MiB; zero selects
the default, while negative or larger values return ErrInvalid. The public
constants DefaultMaxPayloadBytes and MaxPayloadBytes expose the default and upper
ceiling. This is the size of the **encoded MIME snapshot**, including headers,
boundaries, text/HTML encoding and attachment base64, before storage serialization.
Oversized messages return mailer.ErrLimit before insertion, with no partial job.
The direct Mailer's MaxMessageBytes and MaxAttachmentBytes remain independent:
the composer, queue and store must each allow the intended message.

```go
const limit = 16 << 20
store, err := queueorm.New(queueorm.Options{
    DB: db, Dialect: "postgres", MaxPayloadBytes: limit,
})
if err != nil { return err }
outbox, err := queue.New(queue.Options{
    Mailer: mail, Store: store, MaxPayloadBytes: limit,
})
```

Configure mailer.Options.MaxMessageBytes to at least the same intended MIME bound
and set an appropriate per-attachment bound. All workers must use ORM stores with
matching sufficient limits. Store defaults also remain 2 MiB. An existing job that
exceeds the current worker store limit is failed before transport, with no partial
submission; do not lower worker limits while larger jobs are pending. Malformed
rows cannot bypass the configured decoded-MIME bound, recipient/metadata bounds
or the pre-decode serialization bound.

For N attachment bytes, base64 emits approximately 4*ceil(N/3) bytes plus CRLF
line wrapping; MIME overhead also includes filenames, boundaries and alternative
bodies. Two 5 MiB PDFs need roughly 14 MiB of MIME, not 10 MiB. Stored Delivery JSON
base64-encodes the whole MIME snapshot again: reserve about another 4/3 expansion.
The store checks serialized length before decoding against
4*ceil(MaxPayloadBytes/3) + 1 MiB of bounded envelope/JSON escaping headroom. Its
schema has an absolute 45 MiB (47,185,920-byte) TEXT CHECK, widened by the explicit
00002_payload_limit.sql forward migration. Apply it before using larger payloads;
00001_mailer.sql is unchanged and pending messages survive the migration.

Multiple PDF/CSV/Unicode-named attachments and inline CIDs are snapshotted with
all MIME bytes. Source file deletion and worker restart cannot remove them;
retries reuse the identical payload/Message-ID, not reconstructed attachments.
Normal attachments retain their relative order; inline related parts form their
own MIME group. File paths are never the durable payload.

Preparation, hashing, JSON/base64 serialization and decoding require multiple
bounded in-memory buffers. Input attachment buffers are read without a per-input
copy during composition; store encoding avoids an extra full Marshal-to-string
copy. The limit is per message, not a process memory ceiling. Keep application
worker/send concurrency bounded and budget for MIME, JSON and decoded buffers,
particularly near 32 MiB. Object/blob storage and transactionally enqueueing with
arbitrary application graph writes remain outside v1. Enqueue and a separate
business update are not atomic; use stable keys and application retry policy.

## Status, Cancel and Delete

```go
status, err := outbox.Status(ctx, job.ID)
err = outbox.Cancel(ctx, job.ID)
err = outbox.Delete(ctx, job.ID)
```

| State | Meaning |
| --- | --- |
| pending | Durably queued, no claim yet |
| processing | One leased attempt owns the job |
| retry_scheduled | Transient/uncertain attempt completed; due at NextAttemptAt |
| accepted | Transport confirmed acceptance; AcceptedAt set |
| failed | Permanent/security/authentication failure or attempts exhausted |
| cancelled | Pending/retry job cancelled before the next claim |

Status contains ID, stable MessageID, State, CreatedAt, LastAttemptAt,
NextAttemptAt, AcceptedAt, Attempts and a safe Failure category. Nil timestamps
mean the event/schedule does not exist. It never returns envelope, recipients,
subject, body, attachment data, payload hashes, keys or lease tokens. Authorize
access before exposing IDs/status through application routes; there is no HTTP
endpoint or dashboard. Accepted is not delivered and has no read/open tracking.

Cancel is allowed only for pending/retry; repeated cancellation is idempotent.
Processing, accepted and failed jobs return ErrConflict. It cannot recall an
already submitted message. Delete removes terminal jobs only; active jobs conflict.
Malformed IDs fail ErrInvalid; absent jobs fail ErrNotFound. Storage failures are
ErrUnavailable without raw SQL or payload data.

## NewWorker and ProcessOnce

```go
worker, err := queue.NewWorker(queue.WorkerOptions{
    Store: store, Transport: transport, // same transport used by the direct Mailer
    Logger: logger, // optional native *slog.Logger
})
if err != nil { return err }
worked, err := worker.ProcessOnce(ctx)
```

ProcessOnce claims at most one job; schedule repeated calls or use an
application-owned loop. It starts no goroutines and has no Run/Close daemon
lifecycle. It returns false for an idle queue or a claim that only terminalized
an exhausted/corrupt row. The application decides when to call again. SMTP
failures become status changes; storage/shutdown errors are returned. Cancel the
worker context at shutdown, wait for outstanding ProcessOnce calls, then close
application transports and the database. A detached, bounded five-second cleanup
context attempts to persist the last outcome even after cancellation.

| Worker option | Default | Constraint |
| --- | --- | --- |
| Store, Transport | required | Non-nil and context-cooperative |
| MaxAttempts | 5 | 1–100; counts claims, including process crashes |
| Lease | 2m | At most 24h; at least SendTimeout + 5s |
| SendTimeout | 30s | Positive; includes claim time |
| MinDelay | 1m | Positive initial exponential delay bound |
| MaxDelay | 24h | At least MinDelay, at most 30 days |
| Logger | nil | Native slog; job ID/attempt/state/category/duration only |

All workers consuming one queue must use consistent retry/lease policy. Use one
scheduled ProcessOnce per desired bounded concurrency; different processes can
share the queue. Scheduler integration is ordinary application composition:

```go
_, err := schedules.Add(scheduler.JobSpec{
    Name: "outgoing-email", Schedule: scheduler.Interval(5*time.Second), Singleton: true,
}, func(ctx context.Context) error {
    _, err := worker.ProcessOnce(ctx)
    return err
})
```

Scheduler is not imported by queue production code. Start/Shutdown the supplied
Scheduler explicitly as described in its own documentation. No separate daemon,
message broker or Redis service is needed.

## Retries and leases

The initial retry uses equal jitter in [MinDelay/2, MinDelay]; the bound doubles
for each attempt up to MaxDelay. Integer-nanosecond rounding applies. SMTP 4xx and
network failures retry; 5xx, authentication and TLS policy/certificate failures
are terminal. Unknown custom transport errors and interrupted/uncertain sends
are conservatively uncertain and retry up to MaxAttempts. There are no infinite
retry loops. A process crash on the last claim becomes failed/uncertain when an
explicit later ProcessOnce reaps it.

Claim uses native Ent FOR UPDATE SKIP LOCKED and database time. It atomically
increments Attempts, records LastAttemptAt, and commits a new unique lease token
and expiry before Send. Transactions are closed during network I/O. Completions
lock the same row and verify the current unexpired token; stale processes cannot
publish a result after another claim. Worker contexts begin before claiming and
expire at least five seconds before the lease, independently of host clock skew.
Expired leases are recoverable after a crash. Transport implementations **must**
honor cancellation; a non-cooperative transport or a process suspended beyond a
lease can still submit after ownership has expired. Fencing protects database
state, not a remote SMTP server. If persistence fails after acceptance, a later
retry may duplicate a submitted message.

This is at-least-once submission. A lost final DATA reply, process crash or failed
status commit can cause duplicates. Stable Message-ID and enqueue idempotency
reduce application duplicates but cannot force remote deduplication or guarantee
exactly-once delivery. No per-recipient outcomes or actual mailbox-delivery status
are claimed. [Invoice example](../README.md#invoice-email-templates-pdf-and-optional-queue).

## Privacy, retention and deletion

Pending, processing and retry rows contain complete private MIME/envelope data in
PostgreSQL. Restrict database access, use transport/storage encryption and set
application retention policies. Terminal accepted/failed/cancelled transitions
erase the live payload immediately, including recipients, bodies and attachments.
Status metadata, Message-ID, hashed key/hash and timestamps remain until explicit
Delete; no automatic retention worker or public listing endpoint exists. Reaping
abandoned jobs also requires explicit worker calls. Applications should retain IDs
and delete terminal records at an appropriate age. Backups, replicas, WAL and MVCC
versions may retain earlier payloads; live-row erasure is not secure media erasure.
Do not log records, delivery values, bodies, credentials or variables. Built-in
worker logging emits only bounded operational categories and IDs.

The Store interface is a narrow persistence boundary for application tests and
future storage implementations. Record/Claim contain private payloads and are not
safe HTTP responses. Production v1 ships only the PostgreSQL ORM store. Native
ORM models are trusted persistence capabilities, not authorization boundaries.
