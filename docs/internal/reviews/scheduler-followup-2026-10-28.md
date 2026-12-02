# Scheduler follow-up review — 2026-10-28

Implemented the five focused Scheduler improvements. Provider registration, the
provider-neutral API shape, factory ownership, all other framework modules,
legacy, licensing policy and central verification tooling remain unchanged.
No Git actions, deployment, system changes or additional module work occurred.
This report supplements the historical implementation/monitoring reviews without
rewriting their original dependency versions or executed results.

## P1 — uncertain engine stop failures

The provider no longer publishes Stopped after StopJobsWithContext returns an
error merely because its own callbacks have drained. It reports ErrProvider
wrapping that error, retains definitions and stays in Stopping. Start/Add/Remove
remain blocked by ErrTransition; monitoring remains available with zero NextRun.
A later explicit Stop retries the engine operation. Only a successful stop plus
callback drain establishes Stopped and permits restart. Shutdown remains available
for permanent cleanup. Concurrent callers join the existing in-flight transition;
a concurrent Shutdown can promote it as before. There is no automatic retry loop,
new lifecycle state, silent deletion or automatic close on temporary stop failure.
Already-cancelled admission contexts still cause no state change.

Regression tests deliberately fail an engine stop without actually stopping its
executor, proving that empty callback counts do not incorrectly permit restart.
They cover successful explicit retry, choosing Shutdown instead, promotion of an
in-flight failing Stop to Shutdown, wrapped errors and repeated shutdown results.
The production engine remains gocron; only the error seam is injected in tests.

## P2 — monitoring contention and snapshot consistency

Benchmarked the existing implementation before changing its locking. A monitoring
reader repeatedly calls Info while an unrelated writer adds/removes jobs. The
engine job query optionally injects a 1 ms delay. For an apples-to-apples comparison,
the original provider source was also run in an isolated temporary module against
the same v2.23.0 pin and benchmark source as the final provider. No shared caches
or original source files were altered to construct that comparison.

Three 200 ms samples per case, Go 1.27.3 linux/arm64, 8 reported workers:

| Query condition | Original provider, same v2.23.0 (median add/remove pair) | Updated provider (median add/remove pair) |
| --- | ---: | ---: |
| No injected delay | 14.267 µs | 11.562 µs |
| Injected 1 ms delay | 2.112 ms | 5.485 µs |

These are targeted synthetic contention measurements, not an end-to-end scheduler
performance guarantee. Monitoring itself still waits for its own queries; delayed
queries run less frequently than undelayed readers, affecting contention patterns.
The original v2.22.0 baseline showed the same blocking effect (about 2.055 ms).

Info, Job and Jobs now capture immutable engine handles under the provider lock,
read NextRun outside the lock, then take the final provider-owned metadata snapshot
under the lock. A revision increments for lifecycle admission and successful job
registration/removal. If it changed, captured times and errors are discarded and
current metadata is returned with zero (unknown) NextRun. This prevents reuse of
old timestamps across stop/restart, or claiming a globally earliest time when new
jobs appeared during enumeration. Removed Job lookup returns ErrNotFound; closed
Job/Jobs return ErrClosed; Info still reports the current Closed snapshot.

For unchanged observations, existing zero-result/ErrProvider behavior is preserved.
Once-job execution and future-time checks are revalidated against current metadata
and the final snapshot time. Per-call query data is not cached globally or shared
between readers. No query worker pool, goroutine, cache or public context/monitoring
API was added. Provider-owned state/counts remain coherent; engine times remain
serial observations rather than a global atomic transaction. Under sustained
membership churn, NextRun can be unknown; a later query can obtain a fresh value.

Synchronized regressions block Info, Job and Jobs inside the engine read and prove
that registration, task result bookkeeping and Stop can complete independently.
Further tests exercise stop/restart, new registration, removal and completed
shutdown while a stale query is held, including stale error invalidation.
Concurrent monitoring/lifecycle stress and the full race suite pass.

## P2 — canonical timezone validation

Removed reflect.DeepEqual from the gocron provider. A supplied Location name is
loaded canonically. Public Zone/ZoneBounds observations at the same current instant
must agree; host Local and unknown/empty names remain invalid. The canonical
loaded object supplies the provider's actual rules, including future transitions.
This avoids depending on Go's private location tables, caches or field layout.

Fixed zones impersonating Europe/Vienna, CET, Asia/Kolkata or Etc/GMT+2 are rejected
even if their supplied offset matches the current offset. Equivalent UTC/fixed-rule
aliases with identical public behavior are harmless and accepted; the API does not
attempt to infer which constructor created an otherwise equivalent location.
Tests confirm canonical ownership and representative DST/future offsets for UTC,
Vienna, New York, Kolkata and fixed IANA zones. No timezone loader or parser was
reimplemented, and the existing Location option and UTC default remain intact.

## P3 — diagnostic visibility

The monitoring example and READMEs now explicitly warn that FailureCount and
LastOutcome can be visible while LastError is still empty/previous and LastFailedAt
is zero/previous, until ErrorMessage returns. Error preparation remains outside
the provider lock; execution accounting is not delayed by application formatting.
The two diagnostic fields still publish together and completion guards still
prevent old formatters from overwriting newer failures.

A race run exposed the exact previously implicit assumption in the reusable
ResultHistoryAndActivity contract test: it waited only for a Failed outcome before
asserting the prepared diagnostic. The test now waits for the failure timestamp
before checking its paired message. A provider regression explicitly checks that
failure accounting is visible while a blocked first formatter has not published
either diagnostic field. No production execution-result semantics were changed.

## P3 — gocron v2.23.0 review and upgrade

Verified the [upstream release](https://github.com/go-co-op/gocron/releases/tag/v2.23.0)
and module proxy timestamp: 2026-10-26T09:50:04Z. The module remains Go 1.22 minimum
and MIT licensed; it is compatible with Gomnium's Go 1.26.0 requirement. Reviewed
the released go.mod, MIT text, scheduler stop/shutdown methods and relevant fixes.

The release includes singleton cancellation cleanup, stale next-run cleanup on
restart, timing/reschedule correctness, calendar/DST boundaries, monthly-search
termination and related fixes. The opted-in WithStartAtGrace behavior remains
disabled, preserving the no-replay policy for missed one-time jobs. Gomnium retains
its own real monotonic callback duration measurement despite upstream clock fixes.

Pinned v2.23.0 in go.mod/go.sum. The root manifest diff is only that version change;
root sums replace the two gocron hashes. Runtime transitive versions are unchanged,
and the updated upstream test dependency versions are already present in Gomnium.
MIT, Apache-2.0 and BSD-3-Clause notices remain with their original modules. No
license exception, scanner change, second provider or new dependency was added.

## Executed verification

All required gates passed after the implementation and documentation fixes.
Environment: unprivileged agent, writable /srv/gomnium, Go 1.26.0 linux/arm64 for
full gates, temporary writable caches under /tmp/gomnium-scheduler-go. Git metadata
is unavailable; the existing source-export discovery ran. The existing license
script aligns GOROOT to the selected Go command without policy changes.

```sh
export GOPATH=/tmp/gomnium-scheduler-go
export GOMODCACHE="$GOPATH/pkg/mod"
export GOCACHE="$GOPATH/build"
GOTOOLCHAIN=go1.26.0 make verify
```

PASS: read-only gofmt, tidy/vet, unit tests, race tests, dependency licenses and
build. Both default and integration-tagged Go test dependency graphs passed using
the existing pinned go-licenses/v2 v2.0.1 scanner and unchanged allowlist. Scanner
warnings for assembly/non-Go internals remain visible; this scan does not cover
other ecosystems, hidden C/assembly dependencies or untested platforms/build tags.

Additional executed checks:

- `go test -race ./scheduler/... -count=10 -timeout=90s`: PASS (Go 1.27.3,
  scheduler/gocron 7.845s in the recorded run).
- Focused injected engine-stop failure regressions: PASS.
- `go test ./scheduler/gocron -run '^$' -bench '^BenchmarkMonitoringContention$' -benchtime=200ms -count=3`:
  PASS; baseline/final logs retained, including the original source with v2.23.0.
- `make coverage`: PASS using the existing rootless Podman socket and
  TESTCONTAINERS_RYUK_DISABLED=true; real Valkey integration, tagged vet, race tests
  and the per-production-package >90% gate ran without skips.
- Three complete Scheduler README programs extracted and compile-checked: PASS.
  Package examples also ran in make verify.
- Docs sync/check/test/build/check-site: PASS, 23 regression tests, strict build,
  14 HTML pages checked for local links/anchors/assets/search.
- Existing private preview /modules/scheduler/gocron/: HTTP 200 with v2.23.0 and
  revision-consistency documentation. No preview server was replaced or restarted.

| Scheduler production package | Combined covered / statements | Coverage |
| --- | ---: | ---: |
| scheduler | 79 / 79 | 100.00% |
| scheduler/gocron | 353 / 358 | 98.60% |

Unit-only coverage was gocron 351/358 (98.04%). The shared schedulertest contract
and private registration fixtures run but are excluded from production totals.
All other production packages also exceeded 90% in the combined coverage gate.
Evidence is ignored under internal/reports/coverage/ and internal/reports/scheduler-review/.
Remote GitHub Actions was not executed from this session.

## Changed files

Created:

- scheduler/gocron/inspection_benchmark_test.go
- scheduler/gocron/inspection_test.go
- scheduler/gocron/lifecycle_failure_test.go
- scheduler/gocron/location.go
- scheduler/gocron/location_test.go
- internal/tooling/docs/developer/reviews/scheduler-followup-2026-10-28.md

Modified:

- scheduler/README.md
- scheduler/example_test.go
- scheduler/gocron/README.md
- scheduler/gocron/gocron.go
- scheduler/gocron/monitoring_test.go
- scheduler/gocron/options.go
- scheduler/job.go
- scheduler/scheduler.go
- scheduler/schedulertest/contract.go
- go.mod
- go.sum
- internal/tooling/docs/developer/status.md

Regenerated, ignored documentation: the existing Scheduler overview/gocron module
pages, manifest, referenced example/contract sources under docs/src/_sources/scheduler/
and docs/site/. Navigation/publication rules are unchanged. Historical reports and
all unrelated framework APIs remain unchanged.

The review improvements are complete for manual source review. No next module,
persistent history, distributed scheduling, retries or metrics exporter was added.
