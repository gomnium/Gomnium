# Framework independence — 2026-10-31

## Inventory before edits

The existing Locale catalog is already neutral: flat stable keys, CLDR forms,
message_languages provenance and a numeric publication version. The publisher
uses deterministic JSON, immutable hash files, manifest-last replacement and
cooperating process locks. Preserve these behaviors and add a catalog format ID.
The adapter contains reusable scalar interpolation, per-message plural rules,
bounded HTTP loading and hash verification. Replace its framework lifecycle glue
with locale/client, a direct ECMAScript module with no package dependencies.
Grid's version 1 schema/page/template contracts and Controller bindings/Renderer
are already neutral; preserve runtime/security behavior and review contract tests.
ORM generation does not depend on a frontend. No CI frontend dependency was found.

Affected source/tooling/documentation files found before edits:

- `AGENTS.md`
- `Makefile`
- `README.md`
- `controller/locale.md`
- `docs/src/_sources/router/spa_example_test.go`
- `docs/src/frontend/index.md`
- `docs/src/modules/controller/locale.md`
- `docs/src/modules/grid/field-types.md`
- `docs/src/modules/grid/frontend-schema.md`
- `docs/src/modules/grid/index.md`
- `docs/src/modules/index.md`
- `docs/src/modules/locale/export.md`
- `docs/src/modules/locale/filesystem/index.md`
- `docs/src/modules/locale/frontend.md`
- `docs/src/modules/locale/index.md`
- `docs/src/modules/locale/machine-translation.md`
- `docs/src/modules/locale/vue/index.md`
- `docs/src/modules/manifest.json`
- `docs/src/modules/router/files.md`
- `docs/src/modules/router/index.md`
- `docs/src/modules/router/middleware/cors/index.md`
- `docs/src/modules/router/spa.md`
- `docs/src/modules/router/stdlib/index.md`
- `docs/zensical.toml`
- `grid/README.md`
- `grid/field-types.md`
- `grid/frontend-schema.md`
- `internal/scripts/locale-vue-test.sh`
- `internal/tooling/docs/developer/reviews/controller-v1-2026-10-30.md`
- `internal/tooling/docs/developer/reviews/grid-hardening-2026-10-31.md`
- `internal/tooling/docs/developer/reviews/grid-v1-2026-10-31.md`
- `internal/tooling/docs/developer/reviews/locale-filesystem-vue-2026-10-30.md`
- `internal/tooling/docs/developer/reviews/locale-v1-2026-10-30.md`
- `internal/tooling/docs/developer/status.md`
- `internal/tooling/docs/docs.py`
- `internal/tooling/docs/test_docs.py`
- `internal/tooling/localevue/main.go`
- `locale/README.md`
- `locale/catalog.go`
- `locale/export.md`
- `locale/filesystem/README.md`
- `locale/frontend.md`
- `locale/machine-translation.md`
- `locale/vue/README.md`
- `locale/vue/adapter.mjs`
- `locale/vue/adapter.test.mjs`
- `locale/vue/package-lock.json`
- `locale/vue/package.json`
- `router/README.md`
- `router/files.md`
- `router/middleware/cors/README.md`
- `router/spa.md`
- `router/spa_example_test.go`
- `router/stdlib/README.md`

Also remove the three framework license notices under internal/tooling/licenses
when their dependencies are removed. Retain other dependency notices. Update
filesystem and catalog tests, neutral helper tests, documentation regression
tests, generated site pages/navigation and this review record.

Legacy sources and historical review evidence remain read-only/reference material;
old review commands are historical, not supported current tooling. User-supplied
root ZIP bundles are preserved as unrelated input archives, outside live source,
build and documentation. Ignored caches/environments are not source dependencies.
Git metadata is unreadable in this environment: git status reports no repository.
A pre-edit text snapshot under /tmp supports final source comparisons.

Downloaded Node/npm tools remain generic development tools, not project runtime dependencies.

The old adapter's ignored `locale/vue/node_modules` and its dedicated
`internal/tools/.install.locale-validation/npm-cache` were also removed after
inspection. The generic Node distribution (including its own npm CLI) remains
available as a development runtime; Gomnium has no npm manifest or lockfile.

## Implementation and removals

Removed all five authored files under `locale/vue/`: `adapter.mjs`,
`adapter.test.mjs`, `package.json`, `package-lock.json` and `README.md`, along with
that directory's installed dependencies. Removed `internal/scripts/locale-vue-test.sh`;
replaced the fixture command `internal/tooling/localevue/main.go` with
`internal/tooling/localeclient/main.go`. Removed `vue-LICENSE`,
`vue-i18n-LICENSE` and `vue-devtools-api-LICENSE` from `internal/tooling/licenses`.
The generated old Locale adapter page and old public navigation/search references
were pruned by the documentation synchronizer/build. No CI frontend step existed.

`make locale-vue-test` is removed, without an alias. `make locale-client-test`
invokes Go fixtures and Node's standard runner directly; it has no npm install,
manifest or dependency lock. `locale-publish`, ordinary verification/coverage and
Go filesystem tests remain independent of Node/npm. The existing `.gitignore`
already ignores node_modules, docs output and reports; it needed no change.

The two direct dependencies were vue 3.5.44 and vue-i18n 11.4.16. Removing the sole
project npm lock removes the complete following 29-package dependency tree (no
replacement runtime dependencies):

- `@babel/helper-string-parser@7.29.11`
- `@babel/helper-validator-identifier@7.29.7`
- `@babel/parser@7.29.12`
- `@babel/types@7.29.11`
- `@intlify/core-base@11.4.16`
- `@intlify/devtools-types@11.4.16`
- `@intlify/message-compiler@11.4.16`
- `@intlify/shared@11.4.16`
- `@jridgewell/sourcemap-codec@1.6.0`
- `@vue/compiler-core@3.5.44`
- `@vue/compiler-dom@3.5.44`
- `@vue/compiler-sfc@3.5.44`
- `@vue/compiler-ssr@3.5.44`
- `@vue/devtools-api@6.6.4`
- `@vue/reactivity@3.5.44`
- `@vue/runtime-core@3.5.44`
- `@vue/runtime-dom@3.5.44`
- `@vue/server-renderer@3.5.44`
- `@vue/shared@3.5.44`
- `csstype@3.2.3`
- `entities@7.0.1`
- `estree-walker@2.0.2`
- `magic-string@0.30.21`
- `nanoid@3.3.20`
- `picocolors@1.1.1`
- `postcss@8.5.32`
- `source-map-js@1.2.2`
- `vue@3.5.44`
- `vue-i18n@11.4.16`

## Contracts, compatibility and security

`locale.CatalogFormat` and exported Catalog.Format identify `gomnium.locale.v1`;
filesystem.Format aliases the same constant. Existing version/language/languages,
messages and message_languages fields retain their names, types and meaning.
Go's canonical export test fixes exact JSON bytes, fallback provenance and private
filtering, and verifies detached repeat exports. Existing publication tests now
also require the format marker. Their atomic failure, subprocess locking, integrity,
immutable hash and manifest-last tests still pass. No storage engine, ORM model,
Atlas SQL/checksum, Auth policy, Registry or Cache behavior was changed.

This additive marker changes catalog hashes. Advance the committed Locale revision
through authorized workflows before republishing into an existing directory.
Equal-revision changed bytes still fail with ErrConflict; do not rewrite old files,
remove locks or bypass revision protections. Old unknown-field-tolerant JSON clients
retain the same message semantics. The new helper requires the explicit format ID;
breaking future semantics need a new ID. Numeric catalog revisions retain the old
wire type; the small helper explicitly rejects values beyond safe JS integers.

`createTranslator` validates/copies catalog data and returns `t(key, data, count)`.
It performs literal named substitution, exact flat-ID lookup and per-message
Intl.PluralRules using fallback provenance. Missing forms/variables and unsupported
numeric precision fail explicitly. `loadPublication` revalidates manifest, checks
size/SHA-256 and language/revision inventories, confines file URLs and rejects
redirects before returning `{manifest, catalog, translate}`. It starts no lifecycle
work, owns no application state and requires no DOM or external libraries. Consumers
install only complete results and serialize refreshes or reject late responses.
Strings are never compiled, evaluated or injected as HTML.

Grid's existing version "1" schema/page/template contracts, logical field types,
relationship descriptors, explicit row keys, filter/pagination rules, RBAC batching
and action identity/availability tests are retained. Golden JSON fixtures remain
byte-identical. Existing optional `component` hints are documented as ignorable
semantic names, never UI library components. Controller retains direct methods,
JSON/text/custom Renderers, strict response handling, Locale metadata, checked
bindings and Auth/RBAC behavior. Its metadata remains trusted inspection; application
HTTP DTOs explicitly select safe IDs and HTTP method/path descriptors and own their
version envelope. No new Grid feature or metadata endpoint was implemented.

SPA documentation uses browser History API navigation and generic public asset
bases at / and /app. CORS examples use standard fetch. Runtime Router behavior is
unchanged. Documentation covers field JSON types, decimal precision, RFC 3339/date/
time representations, enum/set values, relations, saved filter state, action hints,
backend authority and client rendering/refresh responsibilities. AGENTS.md was
updated after the implementation checks passed and explicitly prohibits future
frontend framework coupling in core modules.

## Executed verification

All of the following completed successfully:

- `make verify MODULE=locale` and `make coverage MODULE=locale`.
- `make verify MODULE=grid` and `make coverage MODULE=grid`.
- `make verify MODULE=controller` and additional `make coverage MODULE=controller`.
- `make orm-check`, `make ent-check`, `make atlas-check`.
- Full `make verify` (format, vet/tidy, uncached unit tests, uncached races,
  default/integration dependency license graphs, build).
- `make test-tools`: 41 verification and 10 Go tooling regression tests.
- `make locale-client-test`: 10 tests, native Go publication/CLDR vectors, neutral
  module loading with browser APIs and without DOM/Node imports.
- Documentation `sync`, `check`, `test` (33 regressions), strict `build`, `check-site`
  (128 HTML pages, links/anchors/assets/search) and a stopped loopback preview.
  Neutral client, frontend, Grid, Controller and SPA pages returned HTTP 200;
  the removed adapter URL returned HTTP 404.

Verification used Go 1.27.3 linux/arm64 and the already installed Node 24.22.2.
Default Go build-cache writes were denied, so runs used writable workspace caches.
The first full verify exhausted the /tmp tmpfs during race compilation; that run
failed. A complete rerun with TMPDIR/GOTMPDIR under ignored workspace reports and
GOFLAGS=-p=2 passed. No system permissions, Docker access or Git settings changed.
Logs/results and snapshot comparison diffs are under ignored
`internal/reports/frontend-independence/`.

| Handwritten production package | Covered / statements | Unit coverage |
| --- | ---: | ---: |
| locale | 557 / 566 | 98.41% |
| locale/filesystem | 166 / 180 | 92.22% |
| locale/store/orm | 181 / 182 | 99.45% |
| locale/store/orm/migrate | 5 / 5 | 100.00% |
| grid | 1274 / 1341 | 95.00% |
| controller | 498 / 511 | 97.46% |

The ECMAScript runner reports 100% lines/functions/branches. Generated Go production
code remains instrumented in raw reports; only standard-header generated files are
excluded from handwritten percentages. Fixtures are executed under the existing
coverage policy. Locale model declarations have no runtime statements.

## Boundaries and owner review

Container-backed PostgreSQL/Valkey tests and combined integration coverage were not
executed: this restricted agent must not run Docker. Existing trusted dev/CI gates
remain required. VM module tests demonstrate standard ECMAScript/browser API
compatibility, not a live matrix of browsers/ICU versions; documented safe numeric
and supported-language restrictions remain explicit. No live application publication,
database migration or site deployment was performed.

Live code, project dependencies, tooling and public documentation contain no
frontend framework integration. Historical private reviews and read-only legacy
references remain as evidence, with the old adapter review explicitly marked retired.
The supplied `gomnium-locale.zip` input archive retains archived old code/dependencies
(842 matching archive paths); it is not consumed by the build/runtime/site and was
not rewritten or deleted. Other supplied source ZIPs are also untouched. Git
metadata is inaccessible, so comparison uses a pre-edit file snapshot instead of
claiming a Git diff/status review. Stop for owner source review.
