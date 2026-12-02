# GoLand coverage through Make

CLI, Codex, CI and GoLand all use the root Makefile and internal/scripts/coverage.sh.
Package discovery, helper exclusions, test flags, merging and thresholds live
there. GoLand runs Make normally, then imports the resulting Go coverage profile.

## Shareable run configurations

In **Run | Edit Configurations**, add three **Makefile** configurations using
the following fields. The official [Makefile configuration reference](https://www.jetbrains.com/help/go/makefile-target-configuration.html)
documents these controls and project-relative macros.

| Name | Targets | Arguments | Equivalent command |
| --- | --- | --- | --- |
| Gomnium — Unit Coverage | coverage | empty | `make coverage` |
| Gomnium — Integration Coverage | coverage | INTEGRATION=1 | `make coverage INTEGRATION=1` |
| Gomnium — Scheduler Coverage | coverage | MODULE=scheduler | `make coverage MODULE=scheduler` |

For all three, set **Makefile** to `$PROJECT_DIR$/Makefile` and **Working directory**
to `$PROJECT_DIR$`. Use the supported Go toolchain in the execution environment.
Keep ambient MODULE and INTEGRATION variables unset. Disable parallel instances
and avoid running configurations against the same report at the same time.
Use ordinary **Run**: coverage collection is already performed by Make.

Enable **Store as project file** and save each configuration under
`internal/tooling/ide/goland/` when creating it in GoLand. The UI can create that
directory; no empty placeholder is required. These documented recipes are the
shareable configuration specification; no hand-authored IDE XML or private
workspace files are required. The Makefile template permits a project directory
outside .idea, which is ignored here. Saved configurations contain only Make
targets/arguments and project-relative paths, never a package list or Go test
flags. Keep user-specific environment values out of shared files.

Integration coverage requires an authorized **dev** execution environment or CI.
A backend running as **agent** completes unit coverage and then refuses Docker
integration before contacting Docker. Do not change account groups or socket
permissions, use sudo, or put privilege escalation in the run configuration.

## Stable profiles and HTML

| Command | Importable Go profile | HTML |
| --- | --- | --- |
| `make coverage` | internal/reports/coverage-unit.out | internal/reports/coverage-unit.html |
| `make coverage INTEGRATION=1` | internal/reports/coverage-integration.out | internal/reports/coverage-integration.html |
| `make coverage MODULE=scheduler` | internal/reports/coverage-scheduler.out | internal/reports/coverage-scheduler.html |

The integration profile is the union of unit and integration-tagged production
coverage, published only after the combined gate succeeds. Its raw tagged-only
profile stays at `internal/reports/coverage/integration.cover`. Failed integration
runs retain any previous stable integration report; they never label unit results
as integration results. Unit runs do not refresh integration artifacts.

Other scopes use `internal/reports/coverage-<MODULE>.out` and `.html`; slashes in
nested scopes remain directory separators. Scoped combined profiles use
`internal/reports/coverage/modules/<MODULE>/combined.out` and `.html`. The reserved
scope names unit/integration use their scoped report directory for unit aliases
to avoid replacing the full-project suites. Detailed logs, summaries and raw
profiles remain at the [documented report paths](validation.md#unit-and-opt-in-integration-coverage).

Profiles use the standard `mode: atomic` Go text format with normal import paths
and source coordinates. One-module HTML embeds the source using Go's renderer;
multiple independent modules get a stable HTML index linking their Go reports.
Profiles and HTML remain ignored under internal/reports/.

## Import and manual refresh in GoLand 2026.2

Open the matching source checkout in GoLand and wait for project indexing. After
the Make configuration succeeds, open **Run | Manage Coverage Reports…**, choose
**Add**, and select its `.out` file. Select that suite and **Show Selected**.
JetBrains documents external import and selection in [Managing code coverage suites](https://www.jetbrains.com/help/go/switching-between-code-coverage-suites.html).

After rerunning Make, remove the old suite entry with **Remove**, add the same
stable `.out` path again, and select it. Leave unrelated suites unselected so
their coverage is not merged into the displayed result. Remove retains the file;
avoid Delete when retaining generated artifacts.

Research checked the GoLand 2026.2 suite-management, coverage and
[coverage-settings documentation](https://www.jetbrains.com/help/go/configuring-code-coverage-measurement.html)
on 2026-10-28. No documented reliable automatic re-import on file change was
found, so this workflow uses the manual refresh above. The coverage settings
describe handling results from IDE coverage runs; they do not establish an
external-profile watcher. Automatic refresh remains unverified and is not
configured. No IDE-internal API, plugin, cache or workspace manipulation is used.

For the remaining visual acceptance check, verify that the imported suite shows
package/file percentages, open scheduler/scheduler.go and scheduler/gocron/gocron.go,
and confirm coverage gutter markers on executable lines. Compare line locations
with the HTML report. The [GoLand coverage guide](https://www.jetbrains.com/help/go/code-coverage.html)
documents percentages and editor markers. GoLand's line percentages can differ
from Make's statement-weighted summaries. Keep the source revision identical to
the profile. For import failures, use a patched 2026.2 build; JetBrains lists the
earlier coverage.out import regression GO-20241 among its [2026.2 fixes](https://www.jetbrains.com/help/go/release-notes-goland.html).

This session has no GoLand executable or IDE-control connection. Standard Go
profile parsing, source resolution and HTML generation can be verified here;
opening the suite and observing GoLand percentages/gutter highlighting still
requires the visual check above. Docker integration coverage requires dev or CI
and is not executed as agent.
