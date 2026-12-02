# Scheduler

In-process scheduling through independent provider instances. Import
`github.com/gomnium/gomnium/scheduler` and the [gocron provider](gocron/README.md).
The core uses the shared [Registry](../registry/README.md); it imports no scheduling
engine. Each application process schedules its own jobs independently. There is
no shared default, persistence, exactly-once guarantee, or offline recovery.

## Getting started: New and Add

```go
package main

import (
    "context"
    "log"
    "os/signal"
    "syscall"
    "time"

    "github.com/gomnium/gomnium/scheduler"
    "github.com/gomnium/gomnium/scheduler/gocron"
)

func main() {
    s, err := scheduler.New(gocron.Name, gocron.Options{Location: time.UTC})
    if err != nil { log.Fatal(err) }
    _, err = s.Add(scheduler.JobSpec{
        Name: "cleanup", Schedule: scheduler.Interval(5 * time.Minute),
        Tags: []string{"maintenance"}, Singleton: true,
    }, func(ctx context.Context) error {
        // Capture dependencies and arguments in a closure. Respect cancellation.
        return ctx.Err()
    })
    if err == nil { err = s.Start() }
    if err != nil {
        _ = s.Shutdown(context.Background())
        log.Fatal(err)
    }
    ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer cancel()
    <-ctx.Done()
    shutdown, release := context.WithTimeout(context.Background(), 10*time.Second)
    defer release()
    if err := s.Shutdown(shutdown); err != nil { log.Print(err) }
}
```

`New(name string, options any) (Provider, error)` invokes a registered factory each
time. Names are case insensitive; options are provider-owned typed values or an
optionally decoded `map[string]any`. Untyped nil is invalid. A normal provider
import exposes its option types; a blank import activates registration for dynamic
options. Registration creates no scheduler, starts no workers and performs no I/O.
Construction creates gocron's control goroutine, but schedules no executions.
Always call `Shutdown`, even if you never call `Start`. The creator owns lifecycle.
The tested [examples](example_test.go) also show construction and inspection.

## Scheduling jobs

`Add(spec JobSpec, task Task) (JobID, error)` registers an independent definition
before or after Start. `Task` is `func(context.Context) error`; nil is invalid.
Definitions and tags are snapshotted at Add. Do not modify input slices concurrently
with Add. Names are optional, case sensitive and need not be unique.

| Schedule | Example | Validation and behavior |
| --- | --- | --- |
| Elapsed interval | `scheduler.Interval(5*time.Second)` | Positive duration; first occurrence one interval after Start. Seconds, minutes and hours use `time.Duration`. |
| Five-field cron | `scheduler.Cron("0 8 * * MON-FRI")` | Minute/hour/day/month/weekday; parsed synchronously by the provider. |
| Six-field cron | `scheduler.CronWithSeconds("*/5 * * * * *")` | Explicit seconds opt-in; exactly six fields. |
| Daily | `scheduler.DailyAt(scheduler.TimeOfDay{Hour:3, Minute:30})` | Local time, every calendar day. |
| Weekly | `scheduler.WeeklyAt(scheduler.TimeOfDay{Hour:8}, time.Monday, time.Friday)` | At least one weekday, Sunday through Saturday. |
| Monthly | `scheduler.MonthlyAt(scheduler.TimeOfDay{Hour:9, Minute:30}, 15, 31)` | At least one day, 1–31; short months skip absent days. |
| One-time | `scheduler.OnceAt(time.Now().Add(time.Hour))` | Absolute instant strictly in the future at registration. |

Use value types `DailySchedule{Every:2, At:...}`, `WeeklySchedule{Every:2,
Days:..., At:...}` or `MonthlySchedule{Every:2, Days:..., At:...}` for calendar
intervals greater than one. Every must be 1–1000. The engine anchors these
intervals to initial scheduling, rather than a persistent epoch. TimeOfDay uses
Hour 0–23, Minute and Second 0–59; no leap seconds or fractional calendar seconds.
Duplicate calendar days are harmless. Pass schedule values, not pointers.

Cron accepts neither descriptors such as `@daily` nor timezone prefixes. Use the
provider timezone for all calendar schedules. Invalid cron syntax, impossible
cron schedules (such as February 31), invalid calendar values and nonpositive
intervals fail at Add with `ErrInvalidSchedule`; failed registration leaves no job.
`scheduler.Validate(schedule, now)` checks the common constraints; engine-specific
cron parsing still happens at Add. A 24-hour interval measures elapsed time and
can shift local time at DST; use DailyAt for a calendar day.

## Job management: Job, Jobs and Remove

`Job(id) (JobInfo, error)` inspects one job. `Jobs() ([]JobInfo, error)` returns
owned snapshots sorted lexically by opaque JobID, with a non-nil empty slice.
Modifying returned tags cannot alter scheduler state. IDs remain stable during a
registration's lifetime; they are not persistent identities across process restarts.

JobInfo contains ID, Name, Tags, Schedule kind, Singleton, LastStarted,
LastCompleted, NextRun, Running, RunCount, FailureCount, CancellationCount,
LastOutcome, LastError, LastFailedAt and LastDuration. No task arguments or
callback values are exposed. All monitoring is per-instance, in memory, and lost
at removal, Shutdown or process exit; it is not persistent job history.

### Execution results and failure history

| Field | Meaning |
| --- | --- |
| Running | Active task wrappers, including message preparation and error observation; zero after complete drain. |
| RunCount | Increases exactly once when a task is admitted, including eventual failures/cancellations. |
| FailureCount | Increases exactly once for an application error or recovered task panic. Cooperative cancellations are excluded. |
| CancellationCount | Increases for a task reporting the cancellation of its actual execution context. |
| LastStarted | Latest observed task start; zero before any start. |
| LastCompleted | Completion timestamp of the latest finished task; zero before any completion. |
| LastOutcome | `unknown`, `success`, `failed` or `cancelled`; describes the latest completed task. |
| LastDuration | Elapsed callback duration using Go's monotonic clock; excludes scheduling delay, message formatting and error observation. Zero before any completion. |
| LastError | Prepared diagnostic of the most recent failure, at most MaxErrorMessageBytes (2048) bytes of owned valid UTF-8; initially empty. |
| LastFailedAt | Completion timestamp paired with LastError; zero before any failure diagnostic is prepared. |

A nil return is Success, even if cancellation was signalled. A non-nil application
error is Failed. A recovered panic is Failed and stores the safe `scheduler:
task panicked` diagnostic by default, never its arbitrary payload. Every failure
increments FailureCount once; a callback/formatter panic does not count the task
failure twice. The scheduler continues to run other jobs.

A task is Cancelled only when it reports the non-nil error of its own execution
context as observed at task completion (possibly wrapped). Stop, Shutdown and
Remove can cancel that context. A bare `context.Canceled` returned while the
execution context remains active is a failure. A genuine application error during
shutdown remains a failure; a joined error containing both cancellation and an
application error also remains Failed. Nil still means success. Cancellation
increments CancellationCount and does not change failure history.

This refines the initial module's counter policy: previously **every** non-nil
return increased FailureCount. Cooperative cancellations now have a separate
counter. The error callback still receives every non-nil result, including
cancellation, with its original error identity.

LastOutcome and LastError answer different questions. After a failure followed
by success, LastOutcome is Success, while LastError and LastFailedAt still show
the previous failure. Starting another run does not clear either field. Another
failure replaces the diagnostic pair. An explicit formatter may store an empty
message; use LastFailedAt/FailureCount to distinguish that from never failing.

Overlapping executions can finish in a different order from their starts.
LastCompleted, LastOutcome and LastDuration belong to the most recently completed
task, while LastError and LastFailedAt belong to the most recently failed task by
completion order. Real monotonic timestamps guard publication so a slow earlier
formatter cannot overwrite a later result or newer failure. Result counters and
outcome publish before formatting; the prepared error/timestamp pair publishes
together afterwards. While formatting is in progress, the previous diagnostic
pair can remain visible. Hooks execute outside the internal lock.

### NextRun

A nonzero NextRun is an observed future occurrence supplied by the engine.
It is zero before Start, in Stopped/Stopping/ShuttingDown, after a one-time job
has started, or when no reliable future occurrence is available. gocron can
retain an elapsed occurrence while a singleton is busy; that past time is not
reported as NextRun. A lifecycle or membership change concurrent with the read
also makes NextRun unknown for that snapshot; query again for a fresh observation.
After Closed, Job/Jobs return ErrClosed; Info remains
available with a Closed state and zero counts/NextRun. Live enumeration is not
one atomic transaction across all engine schedules.

`Remove(id) error` cancels running executions cooperatively and prevents admission
of future callbacks. It does not wait for a running callback. Stop and Shutdown
still wait for callbacks removed while running. Unknown IDs return ErrNotFound.
Adding and removing jobs works while Running; invalid registrations do not disturb
existing jobs. Completed or missed one-time jobs retain metadata until Remove or
Shutdown; they never replay on restart. Long-lived applications should remove
exhausted one-time definitions when their metadata is no longer needed.

## Overall monitoring: Info and idle activity

`Info() (SchedulerInfo, error)` returns Status, TotalJobs, ActiveJobs,
ActiveExecutions and NextRun. It is available in every state, including Closed.
TotalJobs counts registered definitions, including exhausted one-time jobs until
Remove. ActiveJobs counts distinct **registered** jobs with Running > 0;
ActiveExecutions also includes wrappers of removed jobs still draining. One job
with three overlapping invocations has ActiveJobs 1 and ActiveExecutions 3. If
that job is removed while executing, TotalJobs and ActiveJobs become 0, while
ActiveExecutions remains 3 until those invocations finish.

NextRun is the earliest reliable future occurrence observed among registered
jobs, with the same zero-time rules as JobInfo. Provider-owned counts and state
form a coherent snapshot under synchronization. Engine next-run queries are
serial observations, not a fully atomic view of gocron internals. Engine queries
run outside the provider lock, so a slow query does not block registration,
execution bookkeeping or lifecycle transitions. The caller still waits for its
own queries. A revision check discards times and errors if lifecycle or registered
membership changes during a read, returning current provider metadata with zero
NextRun. A new query can obtain a fresh time. For an unchanged revision, inspection
failures return a zero result and ErrProvider, without partial statistics.

Lifecycle Running means scheduling is enabled; it does not mean a task is
currently executing. Idle means Running with ActiveExecutions == 0:

```go
info, err := s.Info()
if err != nil { return err }
idle := info.Status == scheduler.Running && info.ActiveExecutions == 0
```

The following complete program prints overall and per-job monitoring data. Jobs
can also be enumerated using `jobs, err := s.Jobs()`. The
[example tests](example_test.go) demonstrate deterministic output with this API.

```go
package main

import (
    "context"
    "fmt"
    "time"

    "github.com/gomnium/gomnium/scheduler"
    "github.com/gomnium/gomnium/scheduler/gocron"
)

func main() {
    if err := run(); err != nil { panic(err) }
}

func run() error {
    s, err := scheduler.New(gocron.Name, gocron.Options{})
    if err != nil { return err }
    defer func() {
        if err := s.Shutdown(context.Background()); err != nil { panic(err) }
    }()
    jobID, err := s.Add(scheduler.JobSpec{
        Name: "cleanup", Schedule: scheduler.Interval(5*time.Minute),
    }, func(ctx context.Context) error { return ctx.Err() })
    if err != nil { return err }
    if err := s.Start(); err != nil { return err }
    info, err := s.Info()
    if err != nil { return err }
    fmt.Println("Scheduler status:", info.Status)
    fmt.Println("Total jobs:", info.TotalJobs)
    fmt.Println("Active jobs:", info.ActiveJobs)
    fmt.Println("Active executions:", info.ActiveExecutions)
    fmt.Println("Next scheduled execution:", info.NextRun)
    fmt.Println("Idle:", info.Status == scheduler.Running && info.ActiveExecutions == 0)
    job, err := s.Job(jobID)
    if err != nil { return err }
    fmt.Println("ID:", job.ID)
    fmt.Println("Name:", job.Name)
    fmt.Println("Next run:", job.NextRun)
    fmt.Println("Last started:", job.LastStarted)
    fmt.Println("Last completed:", job.LastCompleted)
    fmt.Println("Currently executing:", job.Running > 0)
    fmt.Println("Run count:", job.RunCount)
    fmt.Println("Failure count:", job.FailureCount)
    fmt.Println("Cancellation count:", job.CancellationCount)
    fmt.Println("Last outcome:", job.LastOutcome)
    // Failure accounting publishes before ErrorMessage finishes. These fields
    // may still describe an earlier prepared failure, or be empty/zero while
    // the first diagnostic is being prepared. LastOutcome is independent.
    fmt.Println("Last error:", job.LastError)
    fmt.Println("Last failed at:", job.LastFailedAt)
    fmt.Println("Last duration:", job.LastDuration)
    return nil
}
```

Status, ScheduleKind and RunOutcome implement String. Known values use stable
lowercase names (including `shutting_down`); unknown numeric values print
`unknown`. Existing Status and ScheduleKind numeric identities are unchanged.

## Lifecycle: Start, Stop, Shutdown and Status

`Status()` returns a typed state, without I/O. All methods are concurrency safe.

| Operation / state | Result |
| --- | --- |
| New | Created; definitions may be registered but cannot execute. |
| Start in Created or Stopped | Running; nonblocking scheduling start. |
| Start while Running | Nil; no duplicate executor. |
| Stop in Created or Running | Stopping; cancel callbacks, retain jobs, then Stopped after a confirmed successful engine stop and callback drain. |
| Stop while Stopping | Join an in-flight stop; after an engine stop failure, a later call retries. |
| Stop while Stopped | Nil. |
| Start/Add/Remove while Stopping | ErrTransition. Inspection still works, with zero NextRun. |
| Shutdown before Closed | ShuttingDown immediately; stop admission, cancel and drain callbacks, then attempt engine cleanup and become Closed even if cleanup fails. May promote an ongoing Stop. |
| Repeated Shutdown | Join the same shutdown; return its final result without retrying cleanup. |
| Start/Add/Remove/Stop in ShuttingDown | ErrClosed; no restart. Job/Jobs/Info remain inspectable, with zero NextRun. |
| Start, Stop or job operations after Closed | ErrClosed; Info still returns Closed with zero counts. |

Stop and Shutdown accept a non-nil context. An already cancelled context returns
its error without changing state. Once admitted, a transition continues even when
the caller's wait expires. A later Stop/Shutdown can wait again. ShuttingDown
remains visible while task wrappers, message formatters or observers are draining. Closed is published only
after all admitted wrappers have returned and the engine shutdown call has
returned, including when it returns an error. Closed means permanently unusable;
it does not certify successful resource cleanup. Shutdown reports engine stop
and shutdown failures under ErrProvider, preserving both if both fail. Repeated
Shutdown calls return the same final result without another engine cleanup attempt.
If gocron's internal ten-second stop timeout expires, the
adapter still drains callbacks and reports that failure. A failed engine stop
leaves Status at Stopping and keeps Start/Add/Remove blocked: drained callbacks
alone do not establish that the engine stopped safely. A later Stop explicitly
retries and reaches Stopped only on success; Shutdown remains available for
permanent cleanup. No automatic retry loop is started.

Each invocation receives a fresh context derived from the engine's job context.
Stop, Shutdown and Remove signal cooperative cancellation. A completed invocation's
context is also cancelled. Go cannot terminate arbitrary user goroutines: callbacks,
formatters and observers that do not return can prevent full cleanup. Caller
deadlines bound waiting, not user code lifetime. The scheduler owns no goroutines created by tasks.

Do not synchronously call Stop/Shutdown from a callback, formatter or observer
that those operations must wait for. Hand lifecycle requests to the application instead.
Job inspection and nonblocking management calls from callbacks are supported.
gocron does not expose a control-goroutine join after shutdown of a stopped
engine; Closed guarantees the provider-owned drain and completion of its public
engine shutdown calls, while the engine's final control goroutine may still be
unwinding briefly. The resource-release regression tests verify eventual exit.

## Concurrency

By default a job may overlap itself. `JobSpec.Singleton: true` uses gocron's
skip-and-reschedule mode for that job: a busy occurrence is skipped, never queued.
It applies within one scheduler instance. It provides no cross-process lock.
The gocron provider's `MaxConcurrent` optionally limits all jobs in an instance,
also by skipping busy occurrences. A per-job singleton and a scheduler-wide limit
solve different problems. There is no custom worker pool or retry queue.

## Timezones and daylight saving time

The provider defaults explicitly to UTC and accepts UTC or an IANA `time.Location`
from `time.LoadLocation`, such as Europe/Vienna. The name selects the provider's
own canonical loaded rules. Host-local time and unknown names are rejected. Public
current zone names, offsets and transition bounds must agree with that canonical
zone, rejecting fixed-zone impersonations such as a fake Europe/Vienna even when
its current offset matches. Observably equivalent UTC/fixed-rule aliases are
harmless; validation does not inspect Go's private timezone representation.
Timezone data comes from the Go runtime/host; install zoneinfo or import Go's
`time/tzdata` in the application where needed.

The gocron provider explicitly skips nonexistent spring-forward calendar times.
For Vienna, a daily 02:30 on 2026-03-29 is skipped; the next run is March 30.
Weekly and monthly schedules similarly wait for the next valid occurrence.
Short months skip absent month days rather than normalizing into another month.

During fall-back, daily/weekly/monthly schedules run once at the occurrence
selected by Go's `time.Date`. Go does not guarantee which offset for every zone;
Vienna's 2026 daily 02:30 chooses CET (the later occurrence). gocron v2.23.0 cron
suppresses consecutive duplicate wall-clock timestamps: the tested daily 02:30
cron chooses CEST (the earlier occurrence) and skips the repeated CET time. There
is no universal earlier/later-offset selector in this API. Use UTC or an explicit
OnceAt instant when choosing a particular offset is essential. OnceAt is an
absolute instant, independent of the scheduler timezone.

Definitions live in memory. Restarts require registration again. Pausing and
restarting resumes from engine-calculated future occurrences, skipping elapsed
ones; intervals can resume their existing cadence. Jobs missed while the process
is offline are not recovered. This is best-effort in-process scheduling, not a
durable queue or delivery guarantee.

## Error handling and panic recovery

Registration and lifecycle errors support `errors.Is`. Common categories are
ErrInvalidJob, ErrInvalidSchedule, ErrNotFound, ErrTransition, ErrClosed,
ErrInvalidContext, ErrInvalidProvider and ErrProvider. Registry lookup, duplicate
and option errors retain Registry's error identity. Task panics are recovered
only at the invocation boundary and reported as ErrPanic, without their payload.
Panics in unrelated goroutines remain the application's responsibility.

Set `gocron.Options.ErrorHandler` to receive `scheduler.Failure{JobID, Err}`.
Returned task errors retain their identity; the application controls redaction
when logging them. Observers execute inline, may run concurrently, must return
promptly, and must not wait for their own scheduler to stop. Observer panics are
contained and logged with no payload. With no observer, standard slog records
the job ID and failure category, omitting task error text and panic values.
Failures increment metadata counters and do not stop other jobs. Cooperative
cancellation still reaches ErrorHandler; default logging records that category
at Debug rather than as an application failure. No raw error text is logged
by the provider. No Logger module or event bus is required.

### Error-message preparation and sensitive data

By default, returned error text becomes LastError. Error strings can contain
passwords, tokens or personal data. Applications must return safe errors or
configure `gocron.Options.ErrorMessage func(error) string` to redact before
storage. This is separate from ErrorHandler, which still receives the original
error. The formatter runs concurrently and outside locks; it must return promptly.
It may inspect Job/Jobs/Info, but must not await its own scheduler's shutdown.

Prepared diagnostics are capped at `scheduler.MaxErrorMessageBytes` (2048),
repaired/truncated as valid UTF-8 and copied so a small stored prefix cannot retain
a large backing string. The limit bounds retention, not application allocations
or arbitrary work inside Error/formatter methods. A default empty error message
becomes `job execution failed`. An explicitly empty formatter result suppresses
LastError while retaining LastFailedAt. A panic in Error/formatter yields
`job error message unavailable`, never a fallback to raw possibly sensitive text.
Recovered task panics pass ErrPanic to the formatter, never the panic payload.
Formatter/observer panics do not change the task outcome or count a second failure.

```go
s, err := scheduler.New(gocron.Name, gocron.Options{
    ErrorMessage: func(err error) string {
        // Use application-approved categories instead of possibly secret text.
        return "maintenance operation failed"
    },
})
```

These diagnostics are a single in-memory failure summary per registered job,
not an error history, persistent log or metrics exporter.

## Provider development

Implement the small `scheduler.Provider` lifecycle, job management and inspection
contract, including Info. Adding Info extends the initial Provider interface:
third-party implementations must supply this method. Existing application call
signatures are preserved. Keep engine-specific types private. Providers own construction, typed
Options, optional dynamic decoding, validation and cleanup. Registration uses the
existing generic Registry, not live instances:

```go
// In a provider package, with a constructor returning (scheduler.Provider, error):
func init() {
    scheduler.MustRegister(Name, New, decodeOptions)
}
```

`scheduler.Register[O](name, factory, decode)` returns registration errors;
MustRegister panics at initialization for invalid/duplicate registration. Pass nil
for decode to support typed options only. Registration must perform no I/O or
resource construction. The provider is responsible for returning a usable non-nil
instance or cleaning up partial construction on error. The core rejects nil and
typed-nil factory results. No Manager wrapper or default instance is needed.
Run [schedulertest.Run](schedulertest/contract.go) with a fresh provider factory,
then add tests for engine-specific options, timezone behavior and failure hooks.
The core's schedule value set is deliberately bounded; new kinds need a contract
review shared by providers.

Config integration uses application-decoded values passed to Options. Scheduler
imports no Config package, reads no environment or files, and loads no documents.

## Migration from Gofer

| Gofer operation | Gomnium equivalent / improvement |
| --- | --- |
| `New(scheduler.GoCron, nil)` | `scheduler.New(gocron.Name, gocron.Options{})`; explicit provider import and validated options. |
| `Every(5).Second()` / `.Minute()` | `Interval(5*time.Second)` / `Interval(5*time.Minute)`; typed durations. |
| `Every(2).Day().At("03:30")` | `DailySchedule{Every:2, At:TimeOfDay{Hour:3, Minute:30}}`; independent value. |
| `.Week()` or `.Monday()` etc. | WeeklyAt with explicit weekdays; no implicit weekday assumption. |
| `.Month(15)` | MonthlyAt with day 15; explicit local time. |
| `.Name().Tag().Singleton().Do(fn, args...)` | One JobSpec plus Task closure; no shared builder or reflection-based arguments. |
| String status / Start / Stop | Typed Status and explicit Start, cancellable Stop, permanent Shutdown with errors. |
| Jobs indexed against a name slice | Stable IDs, owned snapshots and direct metadata association. |
| Run count / last / next time | Admitted/failed execution counters, start/completion times and honest zero NextRun. |

New behavior includes cron and one-time schedules, removal, cancellation, bounded
shutdown waiting, panic recovery, failure observation, timezone options and
concurrency safety. gocron v1 is not used. No legacy sources were changed.
