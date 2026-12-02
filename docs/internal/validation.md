# Verification, licensing and coverage

Run `make verify` after a coherent implementation and after final fixes. This is
the same command used by GitHub Actions and required for Codex. Focused commands
are useful during development; only the complete gate verifies a module.

## Prerequisites and commands

Use the supported Go version from `go.mod` (currently 1.27.0 or later), Make,
Bash 4.4+ and normal Linux utilities (find, sort, mktemp). Race tests require a
supported native Go race platform, CGO and a C compiler. The VM and hosted Ubuntu
Actions runners already supply these prerequisites; agents must not install
system packages. CI selects Go with `go-version-file: go.mod`; use the same
toolchain locally when comparing results. No global scanner installation is needed.

| Command | Behavior |
| --- | --- |
| `make fmt-check` | Read-only gofmt check of project-owned source. |
| `make vet` | Read-only `go mod tidy -diff` validation and Go vet. |
| `make test` | All unit tests in every discovered active module, `-count=1`. |
| `make test-race` | Race detector for every active module, `-count=1`. |
| `make license-check` | Strict allowlist, including tests and integration-tagged dependencies. |
| `make license-report` | Atomic, sorted, deduplicated CSV under internal/reports/. |
| `make check`, `make verify`, `make build` | Same full gate, with one build at the end. |
| `make test-tools` | Verification failure-path tests and coverage tooling regressions, using native Go tests. |
| `make integration` | Real Valkey/PostgreSQL integration with race detection and tagged vet; requires dev/CI. |
| `make coverage` | Unit-only statement coverage and HTML artifacts; native Go tooling, no Docker access. Supports MODULE. |
| `make coverage INTEGRATION=1` | Unit coverage, Docker availability/access check, tagged vet and integration-tagged tests with race detection; enforce >80% combined coverage per production package. Supports MODULE. |

The six full-gate stages are formatting, static analysis, unit tests, race tests,
license compliance and build. A failure preserves command diagnostics and stops
later stages. `make build` cannot bypass the gate and does not duplicate its build.
The shell scripts resolve their own checkout location: direct invocations such
as `/path/to/gomnium/internal/scripts/check.sh all` work from another directory;
for Make use `make -C /path/to/gomnium verify`.

## Module-specific development checks

Use `MODULE` to select a repository-relative package directory and every
subpackage during development:

```sh
make verify MODULE=scheduler
make verify MODULE=config
make test MODULE=cache
make test-race MODULE=scheduler
make vet MODULE=config/koanf
make fmt-check MODULE=registry
make license-check MODULE=cache
make build MODULE=config
make coverage MODULE=scheduler
make coverage MODULE=cache
make verify
```

The final command is required before declaring a module complete. With `MODULE`
omitted or empty, every command retains its project-wide behavior. `verify`,
`check` and `build` run the same six stages for the selected package tree; `build`
still builds once after its checks. Direct scripts accept the same environment
variable, such as `MODULE=config internal/scripts/check.sh all`.

The current framework modules are package trees inside one Go module, so
`MODULE=cache` uses `./cache/...` from the root. An independent nested Go module
is run from its own manifest, and independent modules underneath a selected
directory are included separately. Sibling modules are excluded. A selector
inside a nested module uses its nearest owning manifest. Go package loading must
succeed and identify active packages; an empty directory is not a valid selector.

Selectors must be literal relative directory paths. An optional leading `./` and
trailing `/` are accepted. Absolute paths, `..`, repeated separators, wildcards,
Go `...` patterns, symlink components, ignored output and historical/passive
directories are rejected. Existing ownership/ignore rules still apply. Formatting
checks only selected project-owned Go files and never rewrites them.

Scoped license checks include reachable dependencies outside the selected tree,
test dependencies and both default/integration contexts. They use the identical
pinned scanner and strict allowlist. They do not restrict the dependency graph to
the selected directory or approve additional licenses.

`go mod tidy -diff` is inherently manifest-wide. A scoped gate runs it only for
whole independent Go modules; selecting part of a shared module reports that
shared-manifest tidy validation requires full-project verification. Go vet still
runs for every selected package. No manifest is changed. `make license-report`
is a project-wide artifact and explicitly rejects `MODULE`. Coverage and
`make integration` accept package selection; scoped coverage reports cannot
overwrite the full-project reports.
GitHub Actions continues to call full-project `make verify` without `MODULE`.

CLI, Codex, CI and the [GoLand run configurations](goland.md) use these same Make
targets. IDE configurations must not duplicate package discovery or test flags.

## Layout and read-only behavior

The small root Makefile delegates to Bash entry points under `internal/scripts/`.
`common.sh` discovers every project-owned go.mod, excluding historical legacy,
vendor, passive testdata, generated docs and tool/report directories. Each active
module is checked independently with GOWORK=off: nested modules are not silently
missed, and workspace-only dependencies must be declared in their own manifests
or verification fails. There is one active module today and no go.work.

Git's tracked/untracked inventory applies standard ignore rules when metadata is
readable. Source exports and this VM's restricted .git use a conservative fallback
supporting the repository's simple root ignore rules. Advanced negations, `**`,
multi-component wildcards, escapes/trailing spaces or nested ignore files require readable Git metadata and
fail closed in fallback mode. This avoids pretending to implement Git wildmatch.
Tracked project source is never reformatted; ignore rules do not untrack files.

The scripts never run gofmt -w or a mutating tidy. Go commands use `-mod=readonly`
and `-buildvcs=false`; the latter avoids test-binary Git stamping in source exports
without disabling dependency/license traversal. Tools only write their ignored
installation paths, temporary output and reports. No source packages are changed.

Use Go's normal build/module caches; never clear shared caches or change their
permissions. If sandbox home caches are read-only, choose writable temporary
GOCACHE/GOMODCACHE/GOPATH locations in the invocation environment. No VM-specific
usernames, home paths or cache paths are embedded in the scripts.

When reusing the pinned scanner with a different Go toolchain, explicitly match
its standard-library root to the Go command in use: `export GOROOT="$(go env GOROOT)"`.
The scanner classifies standard-library files using its runtime GOROOT; a binary
built in another toolchain location can otherwise report missing module metadata
for standard packages. Select the repository toolchain before resolving GOROOT.
This does not change dependency exclusions or the license policy.

## Dependency license policy and report

Gomnium's root [LICENSE](../../LICENSE) is MIT, Copyright (c) 2026 Patrick
Ascher. [AGENTS.md](../../AGENTS.md) contains the permanent dependency policy.
Only MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause and ISC are automatically allowed;
every other/missing/unknown license needs explicit maintainer approval. These are
project policy restrictions, not assertions of universal incompatibility with MIT.

`internal/scripts/license-check.sh` is the single allowlist/version source. It
installs Google's `go-licenses/v2@v2.0.1` under internal/tools/bin/ when missing
or mismatched. Cache identity comes from `go version -m`, not PATH or an untrusted
version marker. Installation stages locally and preserves an old binary if
installation fails; an already matching binary is reused. No new Go module or
runtime dependency is added for the tool.

The scanner receives the active Go command's GOROOT for each module. This keeps
standard-library detection correct when a cached scanner was compiled under a
different supported Go version; no standard-library/dependency ignore prefixes
or licensing exceptions are used as a workaround.

Both default and `integration` build contexts use `--include_tests`. The second
includes Testcontainers/Moby dependencies used by tagged Valkey tests. No package
ignore prefixes are used, even for first-party packages: Gomnium's own MIT license
is checked too. Missing/forbidden licenses, graph-loading failures and scanner
installation/execution failures fail the check. Never expand the allowlist to fix
a failure; report it to the maintainer.

`make license-report` produces internal/reports/licenses.csv using the scanner's
three CSV columns: library/package path, license URL and detected identifier.
One library can produce multiple rows when several licenses apply. The native Go
CSV helper preserves quoting, deduplicates exact rows across modules/contexts and
sorts deterministically. Unknown identification or malformed/failed output leaves
an existing successful report intact. The final file is replaced atomically only
after all scans succeed. Reports are generated and Git-ignored, never committed. Auth delivery records
under `internal/reports/` include dependency versions, licenses and vulnerability-scan results.

Compliance and reporting are separate: a complete report can inventory a known
restricted license even when compliance fails. Unknown/missing identification is
incomplete and fails reporting. Scanner license URLs are best effort, can be
Unknown and are not evidence of URL reachability. First-party development versions
can be reported as HEAD; no release/version is invented. Obtain dependency versions
from resolved Go module metadata when auditing. Preserve all applicable license,
copyright, attribution and NOTICE requirements on redistribution; the scan does
not collect those texts or replace their obligations.

The scan covers reachable Go package graphs in the current GOOS/GOARCH and the two
named tag contexts. It does not audit Python/frontend ecosystems, other
build tags/platforms, Go toolchain licensing or dependencies hidden inside assembly,
C or external binaries. Scanner warnings remain visible and require review.

## Unit and opt-in integration coverage

Registry cross-package registration, Cache blank imports, shared provider tests,
Memory ownership/workers, Config strict decoding/validation and real Valkey tests
are preserved. Ordinary make verify does not require a container runtime.

Unit coverage requires no container runtime and never enables the integration tag:

```sh
make coverage
make coverage MODULE=scheduler
make coverage MODULE=cache
```

To additionally run the integration-tagged suite, an authorized human or CI uses:

```sh
make coverage INTEGRATION=1
make coverage MODULE=cache INTEGRATION=1
```

Only INTEGRATION=0 (the default) and INTEGRATION=1 are accepted. The opt-in path
first completes unit coverage. It refuses Docker integration as `agent`, directing
the user to dev or CI before any Docker access. For authorized users it checks
that `docker info` succeeds against the already configured Docker endpoint.
Missing CLI, daemon failure or access
denial stops the command with a clear error before tagged vet/tests. It never
changes Docker socket permissions or group membership, selects a different runtime
or turns a failure into a skip. The restricted `agent` user must not run real
Docker integration tests; report them as **not executed** and leave that check to
an authorized human/CI. Do not add `agent` to the Docker group. CI uses the hosted
Ubuntu runner's existing Docker API and normal cleanup. Do not connect tests to
an existing developer/production cache or configure a runtime from these scripts.

Coverage uses the existing `common.sh` scope discovery, including nested Go
modules. `go list -json` discovers production source in the selected default build
context and, when opted in, the integration context. Every selected production
package is instrumented, including production code under `internal/registration`
and `internal/noprovider`; there is no fixed package allowlist. Only contract
helpers (`cachetest`, `configtest`, `schedulertest`), `internal/testing` and
development-only `internal/tooling`, tool/report trees are excluded from the
denominator. Their selected tests still execute. A package containing only tests
has no production source; a production package with no executable statements is
shown as N/A rather than a false 0% failure.

The Go coverage helper (`internal/tooling/coverage`) unions duplicate statement blocks and weights
statements per production package. Unit-only runs report actual unit coverage
without enforcing the combined integration threshold. Unit-only Valkey coverage
does not certify remote operations. The integration-tagged suite also includes
ordinary tests, and runs with race detection; its profile is kept separately.
The shared script requires the union of unit and tagged profiles to exceed 80%
for **each** handwritten production package with statements. This preserves the
implemented `--minimum 80` gate. Earlier text said 90%; module-specific >90%
acceptance requirements remain separate and are not certified by the shared gate.

Full-project artifacts stay under `internal/reports/coverage/`; scoped artifacts
use `internal/reports/coverage/modules/<MODULE>/`. Each run writes `unit.cover`,
`unit-summary.md`, `unit-packages.txt`, `unit.log`, function coverage and
`unit-<index>.html` per owning Go module. Opt-in runs additionally write matching
`integration.*` artifacts and `combined.cover` / `combined-summary.md`. Raw profiles
are under `raw/`. Profiles are deduplicated across test binaries and owning Go
modules; source paths for HTML/function reports resolve within each owning module.
An existing integration report is historical until a new opt-in run succeeds;
a unit-only run neither refreshes it nor claims integration success. Reports are
ignored and must not be committed.

Stable external-suite files are `internal/reports/coverage-unit.out` and `.html`
for full unit coverage, `coverage-integration.out` and `.html` for the successful
combined unit/integration run, and `coverage-scheduler.out` and `.html` for
`MODULE=scheduler`. Other scopes publish `coverage-<MODULE>.out` / `.html`, with
slashes retained for nested scopes; reserved names unit/integration use their
scoped report directory to preserve the full suites. Scoped combined runs publish
`combined.out` / `.html` in their scope directory. Profiles retain standard Go
import paths and `mode: atomic`; completed files replace stable outputs atomically.
For multiple independent Go modules the stable HTML is an index linking Go's
per-module source reports. GoLand imports the stable `.out` via its external-suite
UI; [setup, manual refresh and visual verification](goland.md) are documented.

## GitHub Actions

The existing Go workflow runs make verify, then generates/uploads a valid license
CSV even if verification failed, without erasing that failure. It runs the shared
tooling/coverage targets as supplemental validation. Push jobs use the event's
actual default branch; PR/manual runs are preserved. Actions remain immutable
reviewed pins, read-only permissions, timeouts and superseded-run cancellation.
The Ubuntu runner already supplies Make/Bash/native build tools; no new installer
action, token or deployment is added. Remote CI must be observed, never inferred
from local success. [README review](documentation.md) remains separate; no documentation site is built.

## Generated source and handwritten coverage

Coverage still compiles and executes every selected package and instruments its
production graph. Raw profiles under `raw/` retain generated statements. Per-file
inventories inspect Go's standard `// Code generated ... DO NOT EDIT.` marker in
leading line comments, before the package clause. Paths and `_gen.go` filenames
alone grant no exemption. Generated-only packages are absent from the handwritten
summary; handwritten declarations/functions in mixed `models` packages remain.
Missing/conflicting source classifications fail closed. Unit and integration use
the same filter and union semantics, and the existing >80% combined per-handwritten-
package threshold is unchanged. Unit-only reporting remains diagnostic. Published
profiles, HTML and summaries use the handwritten denominator; raw profiles and
classification inventories retain the complete audit trail. Generation checks and
real integration requirements are unchanged.
