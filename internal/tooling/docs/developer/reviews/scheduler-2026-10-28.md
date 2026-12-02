# Scheduler implementation review — 2026-10-28

Scheduler is implemented and verified, ready for manual source review before
future modules consume it. No Git actions or publication were performed. Cache,
Config, Registry and legacy sources retain their public APIs and behavior.
The explicit Scheduler task supersedes the older deferral in AGENTS.md.

## Architecture and API

The provider-neutral `scheduler` package uses the existing generic Registry of
factories. `scheduler/gocron` is the only implementation and registers in init,
without creating resources. Every New creates an independent instance; no Manager,
service locator, global scheduler or shared default exists. The creator owns
Shutdown even if Start is never called. gocron owns scheduling, timers, cron
parsing and concurrency limits; the adapter owns admission, lifecycle coordination,
metadata and invocation-boundary cancellation/recovery.

```go
type Task func(context.Context) error
type Provider interface {
    Start() error
    Stop(context.Context) error
    Shutdown(context.Context) error
    Add(JobSpec, Task) (JobID, error)
    Remove(JobID) error
    Jobs() ([]JobInfo, error)
    Job(JobID) (JobInfo, error)
    Status() Status
}
```

Factories: Register[O], MustRegister[O], Providers, New. Registration uses the
same signatures, typed constructors and optional map decoder as Cache/Config.
Nil and typed-nil results are rejected; Registry errors retain identity.

Schedules: Interval, Cron, CronWithSeconds, DailyAt, WeeklyAt, MonthlyAt, OnceAt;
calendar value types additionally support Every 1–1000. Validation occurs at Add.
Task arguments use closures. Specs contain Name, Schedule, Tags and Singleton.
JobInfo contains opaque ID, owned tags, schedule kind, singleton flag, observed
start/completion/next times, active execution count, admitted count and failure
count. Enumeration is sorted by ID. One-time metadata is retained until removal.

Lifecycle is Created → Running → Stopping → Stopped, with permanent Closed
admission on Shutdown. Start/Stop are idempotent in Running/Stopped respectively.
A deadline can expire while drain continues; restart is prevented until admitted
callbacks and observers finish. Shutdown can promote an ongoing Stop. The context
bounds both admission and draining waits. Jobs remain inspectable during temporary
stop. All job operations and Start/Stop reject Closed. Repeated Shutdown joins the
original result. Cancellation is cooperative; user goroutines cannot be killed.

Singleton and the optional scheduler-wide MaxConcurrent both skip busy occurrences,
using gocron's own controls. Returned errors and recovered panics increment failure
counters and invoke a concurrency-safe observer. The default slog output omits raw
task errors and panic payloads. Observer panics are contained. Inspection can be
called from callbacks/observers; they must not synchronously await their own stop.

## Usage

```go
s, err := scheduler.New(gocron.Name, gocron.Options{Location: time.UTC})
if err != nil { return err }
_, err = s.Add(scheduler.JobSpec{
    Name: "cleanup", Schedule: scheduler.Interval(5*time.Minute), Singleton: true,
}, func(ctx context.Context) error { return cleanup(ctx) })
if err != nil {
    _ = s.Shutdown(context.Background())
    return err
}
if err := s.Start(); err != nil {
    _ = s.Shutdown(context.Background())
    return err
}
// The application eventually calls s.Shutdown with its shutdown context.
```

Full runnable programs are in the canonical READMEs; example tests compile and
execute the public API without waiting for real scheduled intervals.

## Legacy review and changes

Reviewed local Gofer source and docs and fetched the requested original source
and website. There were no Scheduler tests in the preserved Gofer tree. Useful
calendar/interval scheduling, tags, names, singleton skipping, lifecycle and
counters were retained. Independent typed schedule values replace the mutable
scheduler builder. IDs directly associate metadata with jobs instead of parallel
name slices. Options now validate timezone and concurrency configuration. Explicit
errors, cancellation, permanent shutdown, removal, cron/one-time schedules,
owned snapshots, failure observation and panic recovery address legacy weaknesses.
No legacy code or historical review was rewritten.

## Dependency and environment verification

Pinned gocron v2.22.0 was available from proxy.golang.org, verified through Go's
normal checksum database, and requires Go 1.22, compatible with this module's Go
1.26.0 requirement. Sources: [release go.mod](https://github.com/go-co-op/gocron/blob/v2.22.0/go.mod)
and [MIT license](https://github.com/go-co-op/gocron/blob/v2.22.0/LICENSE).
clockwork v0.5.0 is Apache-2.0; robfig/cron/v3 v3.0.1 is MIT; Google UUID v1.6.0
is BSD-3-Clause. These were inspected before adding the dependency. No v1 gocron,
second provider, runtime dependency for another module, or allowlist exception
was introduced. Existing third-party notices remain with their original modules.

The checkout is writable by the unprivileged agent user. Git metadata is
unavailable, so verification used the established source-export discovery.
Shared home Go caches are read-only. Validation used temporary writable caches:

```sh
export GOPATH=/tmp/gomnium-scheduler-go
export GOMODCACHE="$GOPATH/pkg/mod"
export GOCACHE="$GOPATH/build"
export GOTOOLCHAIN=go1.26.0
export GOROOT="$(go env GOROOT)"
make verify
```

The initial VM toolchain was Go 1.27.3. The reused pinned scanner was built with
Go 1.26.0 and used a different compiled-in GOROOT; it consequently treated standard
library packages as missing-module packages. Initial full gates failed at
licensing. Source inspection of the scanner's isStdLib confirmed its GOROOT-based
classification. Explicitly matching GOROOT to the active Go 1.26.0 toolchain fixed
this environment issue. No scanner version, license policy or check was altered.
Full verification then passed all six stages: formatting, tidy/vet, unit tests,
race tests, licenses and build. Both default and integration-tagged license graphs
passed with --include_tests. Scanner assembly/non-Go warnings remain visible;
other platforms/tags, hidden C/assembly dependencies and non-Go ecosystems are
outside the scan. Remote GitHub Actions was not executed from this session.

## Executed tests and documentation checks

- `make verify`: PASS, all six stages, Go 1.26.0 linux/arm64 with matched GOROOT.
- `go test -race ./scheduler/... -count=10 -timeout=60s`: PASS on the VM Go 1.27.3.
- `make coverage`: PASS with the configured rootless Podman socket and
  TESTCONTAINERS_RYUK_DISABLED=true; tagged vet, real Valkey tests, race detection
  and the extended per-package >90% production gate all ran.
- `go test ./scheduler -run '^$' -fuzz=FuzzValidateSchedule -fuzztime=3s -parallel=2`:
  PASS on Go 1.26.0; 229,270 executions, no failures.
- `make test-tools`: PASS, 16 verification and 5 coverage-tool regression tests.
- Both complete README Go programs: extracted and compile-checked with `go test`;
  PASS. Package example tests also passed in make verify.
- Docs `sync`, `check`, `test`, `build`, `check-site`: PASS; 23 regression tests,
  strict Zensical build and 14 HTML pages checked for links/anchors/assets/search.
- Private preview smoke test: PASS, HTTP 200 for /modules/scheduler/ on the
  already-running 127.0.0.1:8000 server. No replacement server was launched and
  the existing preview was preserved.

The contract suite exercises independent instances, lifecycle/idempotency, invalid
registrations, schedule variants, metadata ownership, cancellation/deadlines,
singleton, failure isolation and concurrent operations. Provider tests additionally
exercise private engine-clock injection, timezone/DST calculations, short months,
leap years, elapsed durations, missed/finished one-time jobs, returned errors,
panics, observer reentrancy/panics, global limits, removal cancellation and resource
release over repeated construction/shutdown. No production test clocks are exposed.

Statement-weighted combined coverage (deduplicated across test binaries):

| Production package | Statements covered | Coverage |
| --- | ---: | ---: |
| registry | 62 / 62 | 100.00% |
| cache | 38 / 38 | 100.00% |
| cache/memory | 145 / 145 | 100.00% |
| cache/valkey | 321 / 326 | 98.47% |
| config | 78 / 79 | 98.73% |
| config/koanf | 391 / 399 | 97.99% |
| scheduler | 58 / 58 | 100.00% |
| scheduler/gocron | 218 / 225 | 96.89% |

`scheduler/schedulertest` and `scheduler/internal/testing/provider` are test support
and registration fixtures, excluded from production totals but exercised by tests.
Unit-only gocron coverage was 216/225 (96.00%); the combined run covered two additional
concurrent lifecycle blocks. Generated evidence is ignored under
internal/reports/coverage/. Verification, coverage and fuzz logs are also under
internal/reports/scheduler/. No integration skips were used.

## Documentation and files

Created files:

- scheduler/scheduler.go
- scheduler/errors.go
- scheduler/job.go
- scheduler/schedule.go
- scheduler/scheduler_test.go
- scheduler/schedule_test.go
- scheduler/example_test.go
- scheduler/README.md
- scheduler/gocron/gocron.go
- scheduler/gocron/options.go
- scheduler/gocron/schedule.go
- scheduler/gocron/gocron_test.go
- scheduler/gocron/schedule_test.go
- scheduler/gocron/example_test.go
- scheduler/gocron/README.md
- scheduler/schedulertest/contract.go
- scheduler/internal/noprovider/registration_test.go
- scheduler/internal/registration/registration_test.go
- scheduler/internal/testing/provider/provider.go
- internal/tooling/docs/developer/reviews/scheduler-2026-10-28.md (this report)

Modified existing files:

- go.mod, go.sum (pinned engine and its dependency graph)
- README.md (public module index)
- docs/src/index.md, docs/src/getting-started/index.md, docs/src/concepts/index.md
- docs/zensical.toml (regenerated Scheduler → Overview/gocron navigation)
- internal/tooling/docs/docs.py (explicit README publication allowlist/navigation)
- internal/tooling/docs/test_docs.py (publication regression fixtures/assertions)
- internal/tooling/docs/developer/documentation.md
- internal/tooling/docs/developer/validation.md
- internal/tooling/docs/developer/status.md
- internal/scripts/coverage.sh
- internal/tooling/go/coverage.py
- internal/tooling/go/test_coverage.py

Generated/ignored outputs were synchronized, not hand-edited: the two Scheduler
module pages, backend overview and manifest under docs/src/modules/, referenced
example/contract sources under docs/src/_sources/scheduler/, and docs/site/.
The two canonical READMEs cover getting started, scheduling, management, lifecycle,
concurrency, timezone/DST rules, errors, provider development and Gofer migration.
No duplicate navigation or unrelated website redesign was introduced.

## Limits and deliberate deferrals

No persistence, retry engine, distributed locking, background config watcher,
RunNow/Update, second provider, global scheduler or additional framework module
was implemented. Multiple application processes can independently execute the
same definitions. There is no offline replay or exactly-once delivery promise.

UTC is the default; use UTC or a time.LoadLocation IANA value. Custom fixed zones
and host-local time are rejected so cron and calendar rules agree. Spring gaps
are explicitly skipped. Repeated calendar times use Go time.Date's selected
offset; pinned gocron cron suppresses duplicate wall-clock timestamps. Tests pin
Vienna 2026, but no universal earlier/later-offset selector is promised. Use UTC
or an absolute OnceAt instant for that requirement.

NextRun is honestly zero when unavailable, including when gocron temporarily
retains an elapsed occurrence for a busy singleton. One-time metadata remains
until removal. Observers must be concurrency safe and return promptly. Tasks must
respect cancellation; a caller timeout cannot terminate arbitrary application
code. Full cleanup can remain pending until uncooperative callbacks return.

Stop here for manual source review. Database, HTTP, authentication, logging and
frontend implementation remain separate, unauthorized work.
