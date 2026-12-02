# gocron Scheduler provider

Import `github.com/gomnium/gomnium/scheduler/gocron`. It registers `gocron.Name`
(`"gocron"`) using the shared Scheduler Registry. This is the only initial provider,
built on pinned `github.com/go-co-op/gocron/v2 v2.23.0` (Go 1.22 minimum).

## New

```go
package main

import (
    "context"
    "log"
    "time"

    "github.com/gomnium/gomnium/scheduler"
    "github.com/gomnium/gomnium/scheduler/gocron"
)

func main() {
    location, err := time.LoadLocation("Europe/Vienna")
    if err != nil { log.Fatal(err) }
    s, err := gocron.New(gocron.Options{
        Location: location,
        MaxConcurrent: 4,
        ErrorHandler: func(f scheduler.Failure) {
            log.Printf("scheduled job %s failed", f.JobID)
        },
    })
    if err != nil { log.Fatal(err) }
    // Register jobs and Start when the application is ready.
    if err := s.Shutdown(context.Background()); err != nil { log.Print(err) }
}
```

Direct New and `scheduler.New(gocron.Name, options)` both return a
`scheduler.Provider`. Every call creates an independent instance. Constructors
create an engine control goroutine but execute no jobs until Start. The creator
must call Shutdown, even without Start. Import registration itself has no workers.
See the [compile-tested example](example_test.go).

## Options

| Field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| Location | `*time.Location` | UTC when nil | Nil uses UTC. Otherwise load a named IANA timezone; the name selects canonical loaded rules. Local, unknown names and public offset/transition mismatches are rejected, including fixed zones impersonating Europe/Vienna. Equivalent UTC/fixed-rule aliases are accepted without private-structure comparisons. |
| MaxConcurrent | `int` | 0 (unlimited) | Nonnegative scheduler-wide limit. Busy occurrences are skipped with gocron LimitModeReschedule. |
| ErrorHandler | `func(scheduler.Failure)` | Safe standard slog logging | Retained function; must be concurrency safe and return promptly. Every non-nil task result, including cancellation, retains its identity; panic payloads are omitted. |
| ErrorMessage | `func(error) string` | Error's message, with safe empty fallback | Prepare/redact before retaining LastError. Output is copied and capped at 2048 bytes of valid UTF-8. Explicit empty output suppresses the message; panics use a fixed safe fallback. |

Options are validated on both typed and dynamic construction. Invalid options
support `errors.Is(err, registry.ErrInvalidOptions)`. Mutable caller slices (job
tags and calendar day sets) are copied during registration. Callback closures and
observer state remain application-owned and must be synchronized by the application.
A supplied Location must follow the immutable time.Location contract.

## Dynamic options and blank import

With `_ "github.com/gomnium/gomnium/scheduler/gocron"` imported:

```go
s, err := scheduler.New("GOCRON", map[string]any{
    "location": "Europe/Vienna", // nonempty, loadable IANA name, or UTC
    "max_concurrent": 4,         // Go int, not a string or floating-point number
})
```

Both keys are optional. Unknown keys and invalid types are rejected; error-handler and error-message
functions are available through typed Options only. Dynamic failures redact option
values. The decoder is registered through Registry's existing optional map decoder.
Applications can decode configuration with Config and construct typed Options;
there is no implicit configuration I/O or Config dependency here.

## Scheduling, inspection and lifecycle

See the canonical [Scheduler reference](../README.md) for the full schedule API,
Start/Stop/Shutdown state table, metadata, timezones, concurrency and migration.
The adapter translates schedules directly to gocron definitions, IDs to opaque
JobID strings, and singleton/global limits to skip-and-reschedule options. No
worker pool, parser, execution queue or scheduling engine is reimplemented.

The adapter owns only lifecycle admission, task-boundary cancellation/recovery,
metadata counters and safe snapshots. gocron creates timers and schedules work.
Callbacks receive a new context per invocation, derived from the engine job
context and cancelled when the invocation exits. Stop/Shutdown cancel tasks;
Remove cancels that job's tasks without waiting for them.

Draining uses `StopJobsWithContext` and permanent cleanup uses
`ShutdownWithContext`. One internal transition owns the engine response; caller
contexts bound waiting while cancellation continues. Restart is prevented until
all admitted callbacks return, including callbacks of removed jobs. If the
engine's internal ten-second stop timeout expires, the eventual transition
reports ErrProvider wrapping its error; the adapter still waits for callbacks.
A temporary Stop with an engine error stays in Stopping even after callback drain,
blocking restart and mutations until a later explicit Stop confirms success.
Definitions are retained. Shutdown is available instead; no automatic retry or
silent destruction of definitions is introduced.
ShuttingDown blocks new work and remains visible until admitted wrappers finish
and the engine shutdown call returns; only then does Status become Closed, even
if the call failed. Closed means permanently unusable, not guaranteed successful
cleanup. Shutdown returns ErrProvider wrapping engine stop/shutdown failures,
preserving both errors if both operations fail.
Concurrent/repeated Shutdown calls join the same managed transition, including
after a caller times out, and retain its final result without retrying engine
cleanup. Stop remains restartable after Stopped. A permanently
closed instance cannot restart. Context cancellation cannot kill
uncooperative application code.

Completed or missed one-time job metadata stays available until explicit removal
or Shutdown. No past one-time occurrence is replayed. Other jobs retain their
engine definitions while paused. Engine failures during inspection return zero
results with ErrProvider; nothing is fabricated. NextRun is unavailable before
Start, while paused/draining, after exhaustion, or temporarily when the engine
retains an elapsed occurrence while a singleton is busy. Metadata is per instance and
not persisted. Shutdown drops retained job references after task wrappers drain.
The engine has no public control-goroutine join for a stopped scheduler; Closed
means the owned drain and public engine cleanup calls completed. Its final
control goroutine may briefly unwind afterwards; eventual exit is regression-tested.

## Runtime monitoring and execution results

`Info()` exposes SchedulerInfo through the provider-neutral interface, including
in ShuttingDown and Closed. Status Running with ActiveExecutions 0 means idle.
TotalJobs counts registered definitions; ActiveJobs counts registered jobs with
active wrappers; ActiveExecutions also counts removed jobs still draining. Each
wrapper includes task execution, diagnostic preparation and observation, preserving
the original Running semantics. One job can have several overlapping executions.
Overall NextRun is the earliest reliable future engine time; all non-Running
states return zero. Counts are synchronized; serial engine observations are not
one atomic transaction across all future schedules. NextRun queries execute outside
the provider lock. A slow monitoring read no longer holds registration, task
bookkeeping or lifecycle admission. The read still waits for its own engine calls.
Lifecycle/membership revisions invalidate crossed reads: times and stale errors
are discarded, and current metadata is returned with zero NextRun. Unchanged
reads retain the existing ErrProvider error contract.

Job and Jobs expose the full owned JobInfo snapshot. LastOutcome and LastDuration
refer to the latest completed **task**, independent of start order. LastDuration
uses real monotonic time and excludes scheduling delay and hooks, even when tests
inject a fake schedule clock. LastError and LastFailedAt instead retain the latest
failure and survive later successful/cancelled runs. Counters and results publish
before application hooks; prepared diagnostics publish afterwards, as a paired
message/completion timestamp. Earlier slow formatters cannot replace newer data.
For example, FailureCount may already be 1 and LastOutcome Failed while LastError
is still empty and LastFailedAt is zero during the first formatter call. On later
failures, the previous diagnostic pair can remain visible until preparation ends.
Monitoring code must not treat an empty LastError as proof that no task failed.

FailureCount increments once for application errors and recovered panics.
CancellationCount increments for cooperative cancellation matching the non-nil
execution context error observed at completion. A nil task result is Success.
A cancellation error with an active execution context, an unrelated application
error during shutdown, or a mixed application/cancellation error is Failed.
This deliberately refines the initial all-errors FailureCount behavior. The
existing ErrorHandler still receives every non-nil result, including cancellation,
with its original identity. Default cancellation logging is Debug; no raw error
text is automatically logged.

### LastError redaction

Application error strings can contain secrets. The default retains useful error
text; return safe errors or configure a typed formatter before constructing the
provider. For example:

```go
s, err := gocron.New(gocron.Options{
    ErrorMessage: func(err error) string { return "maintenance operation failed" },
    ErrorHandler: func(f scheduler.Failure) {
        // f.Err remains the original error. Choose logging/redaction explicitly.
    },
})
```

Both hooks execute outside locks, may run concurrently, and must return promptly.
They may inspect the scheduler; they must not wait for their own Stop/Shutdown.
A recovered task panic supplies only ErrPanic, never its raw payload. The stored
message is capped at scheduler.MaxErrorMessageBytes (2048), safely repaired and
truncated as UTF-8, and copied to avoid retaining a huge original string. Empty
default messages use `job execution failed`; an explicitly empty formatter output
suppresses the message while retaining LastFailedAt. Error/formatter panics use
`job error message unavailable`. The provider never falls back to raw text after
a redactor panics. Observer panics are contained separately and do not double-count
failures. Limits cover storage; hook allocations and execution time are owned by
the application.

See the [monitoring example](../example_test.go) and
[typed sanitizer example](example_test.go). All monitoring is per-instance,
in-memory and lost after removal, completed Shutdown or process exit. There is
no persistent history or metrics subsystem.

## Calendar rules

UTC is explicit and independent of the host's local timezone. All recurring
calendar schedules use the configured location; cron timezone prefixes and
shorthand descriptors are rejected. Seconds require CronWithSeconds. Spring
DST gaps use gocron DaylightSavingsTimeSkip for daily, weekly, monthly and cron
jobs. Missing month days are skipped.

For repeated local times, calendar schedules follow Go time.Date's choice of
offset, while gocron v2.23.0 cron suppresses successive duplicate wall-clock times.
Tests pin Vienna 2026: daily 02:30 chooses the later CET occurrence; the equivalent
cron chooses the earlier CEST occurrence and does not run twice. A universal
earlier/later policy is not exposed. Use UTC or an absolute OnceAt when this
choice matters. Calendar and elapsed-duration schedules are different across DST.

## Version review

The pinned v2.23.0 release was published on 2026-10-26. It retains Go 1.22 as its
minimum version and the MIT license. Its fixes cover singleton cancellation cleanup,
stale next runs on restart, calendar/DST boundaries, monthly schedule termination,
and related timing correctness. See the [upstream release notes](https://github.com/go-co-op/gocron/releases/tag/v2.23.0).
The new WithStartAtGrace option remains disabled; missed one-time jobs are not
replayed. No advanced engine option is added to the core interface by this upgrade.

## Validation and limits

Tests run the shared provider contract plus fake-clock schedule calculations,
Vienna DST transitions, leap years and short months, task errors/panics, observer
panics, option decoding, overlap/global limits, concurrent management and deadlines.
Tests use gocron's clock injection privately; production uses its real clock.

This provider is in-process and memory-only. Independent application instances
can execute identical jobs. There is no cross-instance singleton, persistence,
durable queue, retry engine, exactly-once execution, or catch-up after downtime.
Advanced gocron controls are deliberately excluded from the small core interface.

Dependencies: gocron and robfig/cron/v3 are MIT; clockwork is Apache-2.0 and
Google UUID is BSD-3-Clause. Their original license texts remain with their modules;
redistributors must preserve applicable notices. Repository license verification
includes both normal and integration-tagged Go test graphs.
