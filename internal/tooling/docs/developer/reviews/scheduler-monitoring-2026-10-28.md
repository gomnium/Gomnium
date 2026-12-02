# Scheduler monitoring and final improvements — 2026-10-28

The existing Scheduler was extended, without rewriting its scheduling engine or
provider registration. It is ready for production use within its documented
in-process contract, subject to maintainer source review. Cache, Config, Registry,
legacy, dependency manifests, licensing policy and verification tooling were not
changed. No Git actions, publication or other module implementation occurred.

## Architecture review

The core still defines provider-neutral contracts. The independently imported
gocron provider uses the existing typed factory Registry and Options. Each
instance owns its state and lifecycle. No global scheduler/default, configuration
loader, Logger dependency, new engine, provider or external dependency was added.
All previous schedule types, timezone rules, IDs/tags/names, singleton/global
limits, removal, start/stop/restart, error observation and panic recovery remain.

Adding Info extends scheduler.Provider: third-party implementations must now
implement that method. Existing application method signatures and all original
JobInfo fields remain. ShuttingDown is appended as value 5, preserving Created=0,
Running=1, Stopping=2, Stopped=3 and Closed=4; ScheduleKind identities are unchanged.
Cooperative cancellations deliberately move from FailureCount to CancellationCount.
These compatibility changes are documented and contract-tested.

## Final public monitoring API

```go
type JobInfo struct {
	ID                JobID
	Name              string
	Tags              []string
	Schedule          ScheduleKind
	Singleton         bool
	LastStarted       time.Time
	LastCompleted     time.Time
	NextRun           time.Time
	Running           uint64
	RunCount          uint64
	FailureCount      uint64
	CancellationCount uint64
	LastOutcome       RunOutcome
	LastError         string
	LastFailedAt      time.Time
	LastDuration      time.Duration
}

type SchedulerInfo struct {
	Status           Status
	TotalJobs        int
	ActiveJobs       int
	ActiveExecutions uint64
	NextRun          time.Time
}

type RunOutcome uint8

const (
	OutcomeUnknown   RunOutcome = iota // No task has completed.
	OutcomeSuccess                     // The task returned nil, even if cancellation was signalled.
	OutcomeFailed                      // The task returned an application error or panicked.
	OutcomeCancelled                   // The task reported the cancellation of its execution context.
)

// Added to scheduler.Provider:
Info() (SchedulerInfo, error)

// All three implement fmt.Stringer:
func (s Status) String() string
func (k ScheduleKind) String() string
func (o RunOutcome) String() string

const MaxErrorMessageBytes = 2048

// Added to gocron.Options:
ErrorMessage func(error) string
```

String names are created/running/stopping/stopped/shutting_down/closed,
interval/cron/daily/weekly/monthly/once and unknown/success/failed/cancelled.
Invalid enum values safely stringify as unknown. Before completion, LastOutcome
is OutcomeUnknown and result timestamps/duration are zero.

Info returns Status, registered TotalJobs, distinct registered ActiveJobs,
all ActiveExecutions (including removed jobs still draining) and earliest reliable
future NextRun. A Running scheduler with zero ActiveExecutions is idle.
A registered job with three overlapping wrappers counts as one ActiveJob and
three ActiveExecutions. Once removed, that job is no longer registered/active in
the map, but its still-owned executions continue contributing to ActiveExecutions.

Info is available even during ShuttingDown and after Closed. Closed Info has
zero counts and NextRun. Job/Jobs remain inspectable during permanent drain and
return ErrClosed after Closed. Returned tags remain owned snapshots. Engine next
runs are serial observations rather than one global atomic schedule snapshot;
inspection errors return zero data with ErrProvider, never partial information.
NextRun is zero outside Running, for exhausted/started one-time jobs, or whenever
an engine-provided future time is unavailable. No past/due timestamp is fabricated
as a future occurrence, including the known busy-singleton bookkeeping case.

## Execution results and failure tracking

- RunCount increments once at callback admission.
- A nil task return is Success, even if its context was cancelled.
- An application error or recovered task panic is Failed and increments
  FailureCount exactly once. Panics report ErrPanic and retain only that safe
  diagnostic by default, with no arbitrary panic payload.
- Cancelled requires a returned error matching the execution context's non-nil
  Err observed at completion. Wrapping is supported. Mixed cancellation/application
  multi-errors remain Failed. A bare context.Canceled with an active execution
  context is Failed; an unrelated application error during shutdown stays Failed.
- CancellationCount separately increments for cooperative cancellation. It does
  not increment FailureCount or replace failure history. ErrorHandler still
  receives every non-nil result, including cancellation, preserving error identity.
- LastCompleted, LastOutcome and LastDuration describe the latest completed task,
  regardless of start order. LastDuration measures real elapsed callback time
  with Go's monotonic clock; it excludes scheduling delay, formatter and observer.
- LastError and LastFailedAt describe the most recent failure by completion order.
  They change together after message preparation. Success, cancellation and new
  starts retain them. Another failure replaces them. While a formatter is active,
  the previous prepared pair can remain visible; counters/outcome publish first.
- Running preserves the original active-wrapper semantics, including task,
  diagnostic preparation and error observation. Info uses the same definition.

Default error text is useful but can contain secrets. ErrorMessage prepares it
before retention; the original error still goes separately to ErrorHandler.
Messages are capped at 2048 bytes, made valid UTF-8 and copied to prevent retaining
a huge backing string. Empty default messages use "job execution failed";
explicitly empty formatter output intentionally suppresses the diagnostic while
retaining LastFailedAt. Formatter/Error panics use "job error message unavailable"
without falling back to unsafe original text. Panic formatters receive ErrPanic,
never the panic payload. No raw task error/diagnostic is automatically logged.
The existing safe default failure log remains; cancellations use Debug logging.

## Lifecycle

Stop moves Created/Running through Stopping to Stopped, retaining definitions and
restartability. Concurrent Stop calls join the same transition. Shutdown closes
admission immediately by moving to ShuttingDown, promotes an in-flight Stop if
needed, and becomes Closed only after all admitted wrappers drain and the public
engine shutdown call returns. Start/Add/Remove/Stop reject ShuttingDown with
ErrClosed; monitoring remains available with zero future schedules.

Caller contexts bound admission and waiting, not user-code lifetime. A timeout
leaves the managed transition continuing in ShuttingDown; subsequent Shutdown
calls join that transition, returning its eventual result. No extra cleanup
worker mechanism or scheduling goroutines were introduced. Closed is terminal.
Cooperative tasks and hooks that return promptly are required for full cleanup.

The pinned [gocron shutdown implementation](https://github.com/go-co-op/gocron/blob/v2.22.0/scheduler.go)
does not expose a final control-goroutine join for stopped engines. Closed
truthfully guarantees the provider-owned callback drain and completed public
engine cleanup calls; the engine control goroutine may briefly finish unwinding
thereafter. Repeated construction/stop/restart/shutdown tests verify eventual
engine resource exit. No unsafe introspection or speculative lifecycle wrapper
was added to claim a stronger upstream guarantee.

## Concurrency and ownership

Provider state, counts and retained metadata are synchronized with the existing
admission lock. Real monotonic task completion stamps guard latest-result and
latest-failure updates, so an earlier slow formatter cannot overwrite a later
completion, duration or diagnostic. Independent counts ensure each run and failure
is counted once even when executions complete out of order. Wrapper counters
are decremented on exit and shutdown waits for all admitted work, including removed
jobs. Counter updates do not depend on registration order.

Neither ErrorMessage nor ErrorHandler runs under the lock. Both can inspect
Job/Jobs/Info, and their panics cannot crash the scheduler or double-count a task
failure. Application hook state must be concurrency safe; hooks must return
promptly and must not synchronously wait for their own Stop/Shutdown. Info avoids
copying tags for aggregate counts; job snapshots copy tags as before. Engine next
queries occur only in Running under admission synchronization, so lifecycle drain
cannot start concurrently with those queries. Draining monitoring performs no
engine RPC that could wait for a callback inspecting its own scheduler.

## Executed validation

Environment: unprivileged agent account, writable /srv/gomnium, Go 1.26.0
linux/arm64 for full gates, writable Go caches under /tmp/gomnium-scheduler-go.
Git metadata remains unavailable; the established source-export discovery ran.
The existing license script aligns scanner GOROOT with the selected Go command.
No scanner/policy changes or skips were made.

```sh
export GOPATH=/tmp/gomnium-scheduler-go
export GOMODCACHE="$GOPATH/pkg/mod"
export GOCACHE="$GOPATH/build"
GOTOOLCHAIN=go1.26.0 make verify
```

PASS: read-only formatting, tidy validation/vet, all unit tests, all race tests,
both normal and integration-tagged dependency-license graphs including tests,
and build. The original pinned go-licenses/v2 v2.0.1 binary and unchanged license
allowlist were used. No dependencies were added. Scanner limitations remain:
non-Go/assembly/C internals, non-Go ecosystems and other tags/platforms are outside
its Go graph scan; its non-Go warnings remain visible.

Additional executed checks:

- `go test ./scheduler/... -count=1 -covermode=atomic -coverprofile=/tmp/gomnium-scheduler-monitoring.cover -timeout=60s`: PASS.
- `go test -race ./scheduler/... -count=10 -timeout=60s`: PASS, Go 1.27.3;
  scheduler/gocron completed in 8.334s in the recorded repeated run.
- `make coverage`: PASS with the existing rootless Podman socket and
  TESTCONTAINERS_RYUK_DISABLED=true. Tagged vet, real Valkey integration and race
  tests ran; every production package exceeded 90% combined coverage.
- Three complete README programs extracted and compile-checked using Go: PASS.
  The monitoring and sanitizer example tests also ran in the full gate.
- Documentation sync/check/test/build/check-site: PASS, 23 regression tests,
  strict Zensical build, 14 HTML pages checked for links/anchors/assets/search.
- Existing private 127.0.0.1:8000 preview: HTTP 200 with LastOutcome/ShuttingDown
  content at /modules/scheduler/; no server was replaced or restarted.

| Scheduler production package | Combined covered / statements | Coverage |
| --- | ---: | ---: |
| scheduler | 79 / 79 | 100.00% |
| scheduler/gocron | 295 / 302 | 97.68% |

The same full coverage target's unit run covered gocron 297/302 (98.34%). Small
concurrency/error branches vary by scheduling between independent executions;
no test was skipped to obtain either result. schedulertest and internal testing
fixtures are executed but excluded from production package totals. Full evidence
is under ignored internal/reports/coverage/ and internal/reports/scheduler-monitoring/.
Remote GitHub Actions was not run from this session.

Tests cover never-run values; successive successes/failures and retained history;
original observer errors; safe panics; empty/redacted/truncated/invalid-UTF-8
messages; formatter/observer panics and unlocked reentrant inspection; exact
failure timestamps and monotonic duration; lifecycle cancellation, unrelated/mixed
errors during cancellation, and cancellation errors without a cancelled context;
reverse-order overlapping tasks; slow formatters overtaken by success or failure;
all overall activity states, future schedules and removal accounting; concurrent
monitoring/registration/removal; repeated/concurrent shutdown and resource exit.

The existing provider contract was extended rather than replaced. Real-time
contract intervals were raised to 25ms, one-time execution slack to 250ms, and
waits use synchronization plus generous bounded timeouts rather than requiring
callbacks to start within milliseconds. New provider execution tests drive the
real engine's private job RunNow capability on long-interval registrations, so
outcome/overlap tests do not depend on short wall-clock intervals. No public
RunNow API was added. Calendar/zone tests retain the existing fake schedule clock.

## Files created

- scheduler/outcome.go
- scheduler/monitoring_test.go
- scheduler/gocron/result.go
- scheduler/gocron/result_test.go
- scheduler/gocron/monitoring_test.go
- internal/tooling/docs/developer/reviews/scheduler-monitoring-2026-10-28.md (this report)

## Files modified

- scheduler/scheduler.go
- scheduler/job.go
- scheduler/schedule.go
- scheduler/example_test.go
- scheduler/gocron/gocron.go
- scheduler/gocron/options.go
- scheduler/gocron/gocron_test.go
- scheduler/gocron/example_test.go
- scheduler/schedulertest/contract.go
- scheduler/README.md
- scheduler/gocron/README.md
- internal/tooling/docs/developer/status.md

Regenerated, ignored documentation: docs/src/modules/scheduler/index.md,
docs/src/modules/scheduler/gocron/index.md, docs/src/modules/manifest.json and
referenced examples/contract sources under docs/src/_sources/scheduler/; docs/site/
was rebuilt. The existing Scheduler backend navigation is unchanged; no parallel
pages, new publication rules or website redesign were introduced. Historical
reviews and all legacy files remain unchanged.

## Deferred improvements and assessment

No persistent history, metrics exporters, retries, distributed execution/locks,
new providers, global scheduler, event bus or unrelated module was implemented.
NextJobID is deliberately omitted: earliest reliable time is sufficient, without
another ordering contract. Engine schedule queries are not globally atomic, and
zero future times remain honest when unavailable. No global earlier/later DST
selector or stronger engine goroutine-join guarantee is invented.

Scheduling and useful runtime monitoring are complete for the documented
in-process module. LastError remains a bounded per-job summary, not a log; all
metadata is lost with removal, completed shutdown or process exit. Production
applications must provide safe error messages/redaction, synchronize hook state,
and honor cooperative cancellation. Ready for maintainer source review before
use by future framework modules. No next-module implementation was started.
