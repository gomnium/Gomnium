# Locale filesystem publishing, Vue integration and field inventory

> Historical verification record. The framework adapter described here was retired
> on 2026-10-31. Its paths, dependencies and commands are no longer supported.
> Use the [current neutral client](../../../../../locale/client/README.md) and
> [replacement review](frontend-independence-2026-10-31.md). Original test evidence
> below describes the old milestone only.


Completed under the explicit Locale follow-up request. Stop for owner source
review. The ORM store, Registry, metadata collection, formatting engine, machine
provider abstraction, Auth/RBAC grants and all Atlas histories remain intact.

## Public APIs and publication contract

`filesystem.New(root *os.Root) (*Publisher, error)` borrows an application-owned,
already-open output directory. `Publisher.Publish(ctx, snapshot) (Manifest, error)`
publishes all enabled languages from one immutable committed snapshot. Constructors
perform no I/O. `Service.PublicationSnapshot(ctx, actor)` checks the existing exact
Publish permission and loads a committed snapshot; no new grants or defaults exist.
The snapshot-to-filesystem operation is explicit and not atomic with database/RBAC
transactions. Later database commits need later publication.

Native `locale.Catalog` JSON remains unchanged: version, language, enabled languages,
message forms and per-message effective languages. Current approved translations
and public source defaults/fallbacks are included; drafts, stale/obsolete/private
metadata and administration fields are excluded. Files have deterministic compact
JSON plus a final newline and SHA-256 filenames. The manifest shape is:

```json
{
  "format":"gomnium.locale.v1",
  "revision":"7",
  "default_language":"en",
  "catalogs":{
    "en":{
      "file":"en.7f95ee475127aafa8e528125374c3a7cd008dc9b9d6f76c36d4d5d843a12b3b4.json",
      "sha256":"7f95ee475127aafa8e528125374c3a7cd008dc9b9d6f76c36d4d5d843a12b3b4",
      "bytes":713
    }
  }
}
```

That entry is copied from actual generated output, not a placeholder. The full
ignored example is `internal/reports/locale-filesystem-example/manifest.json`,
with four enabled language files and a second publication under `next/` for
revision 8. These are static compatibility fixtures, not production database data.

Publishers serialize across instances/processes through a persistent advisory lock.
New files stage/sync/close and install without replacement. Existing hash files
must have identical bytes. Referenced directory entries sync before the manifest
is staged and atomically renamed last. Older revisions reject; equal revisions
must match exactly. No old catalogs or unrelated content are deleted. Failures
before rename retain the old manifest. Final directory-fsync failure returns
ErrUncertain with a potentially visible new manifest; rollback would violate
monotonic visibility. Process interruption releases locks and can leave harmless
unreferenced hash/staging files. Retry is safe; no garbage collector is implemented.

All paths are generated basenames, Root-confined and opened no-follow with regular
file checks. Output-directory/lock ownership excludes hostile filesystem writers.
Linux execution passed; macOS/BSD APIs are implemented but runtime-unverified here.
Other platforms explicitly return ErrUnsupported. Local coherent advisory locks,
hard links, atomic rename and directory fsync are required; network filesystems
and faulty-storage power-loss behavior are not certified by these tests.

`make locale-publish` uses the existing trusted operator-session command with
LOCALE_OUTPUT and existing session/permissions/database configuration. It checks
Publish, reads current storage and writes the configured existing directory.
It does not synchronize metadata, approve translations, migrate or bootstrap roles.
LOCALE_PUBLISH_PACKAGE supports a separately selected application command while
existing LOCALE_SYNC_PACKAGE behavior stays unchanged.

## Vue adapter and integration example

`locale/vue/adapter.mjs` exports `toVueMessages`, `resolveMessage`, `localeT`,
`loadPublication` and LocaleError. Vue I18n receives message functions with exact
flat-key lookup. Native text is never interpreted as pipe choices, linked messages
or Vue template source. Per-message Intl.PluralRules preserves effective-language
fallback. Scalars/placeholders/Unicode are bounded; unsupported numeric precision,
absent selected categories and missing data fail explicitly. Native formatting
semantics were not changed. An inaccurate older machine-translation documentation
claim about best-effort Other fallback was corrected to match observed behavior.

The Vue README includes the full application-owned createI18n/reload example:

```js
const loaded = await loadPublication(baseURL, 'de', {previousRevision})
i18n.global.setLocaleMessage('de', loaded.messages)
i18n.global.locale.value = 'de'
const text = localeT(i18n.global, 'common.items', {Name: 'Ada', Count: 2}, 2)
```

Configure `messageResolver: resolveMessage`, `legacy: false`, `fallbackLocale: false`.
Serialize reload/install, as shown in the guide. Load first revalidates the manifest,
then loads a same-base immutable file and checks its size/hash before returning a
complete result. Failed loads do not mutate a composer. Hashes verify file/manifest
integrity, not independent authenticity; production hosting still needs HTTPS.
Manifest cache policy is no-cache; hashed files are immutable. No app, Grid, form
generator or administration screen is implemented.

Tests use pinned Vue 3.5.44 and vue-i18n 11.4.16 on verified official Node.js
24.22.2. The separate gate compares 50 expected result/error vectors from the real
Go engine/publication against real Vue I18n. It covers Arabic/Russian categories,
visible decimal zeros, German fallback to English, native missing-category errors,
literal pipes/braces/linked-message syntax, Unicode, Vue SSR escaping, prototype
path safety, cancellation, response/hash failures and actual revision 7→8 reloads.
No browser UI was exercised. Browser ICU/CLDR version differences and documented
safe numeric/revision limits still require application deployment validation.

The package-lock pins 29 development packages with reviewed licenses: 26 MIT,
one BSD-2-Clause, one BSD-3-Clause and one ISC. Existing policy/Go scanner exceptions
are unchanged; Vue/Vue I18n notices are retained under internal/tooling/licenses.
Actual license texts were checked for all 29 packages. The @vue/devtools-api 6.6.4
npm archive omits its license file; the MIT notice was verified against
https://raw.githubusercontent.com/vuejs/vue-devtools/v6.6.4/LICENSE and retained
as vue-devtools-api-LICENSE without modifying downloaded dependencies.
`npm audit --json` reported zero known vulnerabilities at execution. That is a
separate npm check, not a claim that the Go scanner audits frontend dependencies.
No Node dependency is added to production Go or its ordinary verification gate.

## ORM metadata inventory

Opt-in ModelLocalization.DiscoverFields derives private source labels and IDs from
existing discovered safe scalar fields. Title derives only when omitted in this
mode. Optional overrides select stable IDs, label/help, eligibility and Exclude.
New fields remain private/external-ineligible without explicit field AND model
flags. Sensitive/write-only/excluded fields and relations do not automatically
contribute descriptors. Explicit unsafe references still fail. Existing explicit
mode is retained. Authored IDs survive Go renames; derived IDs follow Go names.

Generation tests compile and execute complete inventories, check options remain
unchanged, cover exclusions/conflicts and cross the actual generator→Metadata→Sync
boundary: removed fields become obsolete while stored translations remain.
No runtime filesystem/Go struct scanner, duplicate schema or persistence engine
was introduced. Existing generated Auth/RBAC/Locale/fixture artifacts remain valid
under the unchanged Ent/Atlas generation/history checks.

## Files added and modified

Added:

- `locale/filesystem/{publish,lock_unix,lock_other}.go`, fault/concurrency/process/
  example tests and README.
- `locale/vue/{adapter.mjs,adapter.test.mjs,package.json,package-lock.json,README.md}`.
- `locale/export.md`.
- `orm/generate/{discovery_test.go,inventory_sync_test.go}`.
- `internal/scripts/locale-vue-test.sh`, `internal/tooling/localevue/main.go` and
  operator-command input tests under `internal/tooling/localesync`.
- Vue/Vue I18n/Vue Devtools license texts and this private review record.

Modified:

- `locale/service.go` and its tests; Locale README/metadata/frontend/administration/
  machine-translation guides.
- `orm/generate/localization.go`, `orm/code-generation.md`.
- Existing operator command/script, Makefile and .gitignore (node_modules).
- Explicit docs allowlist/navigation/regressions, authored frontend overview,
  root README, AGENTS and private status. Generated documentation stays ignored.

No production ORM store/model/Ent/Atlas migration files changed, and legacy stays
read-only. Git metadata is inaccessible; no Git mutations were performed. Task
caches/portable Node and generated reports remain ignored, without changes to
shared home caches, Docker permissions or system packages.

## Verification and actual coverage

Executed successfully:

```sh
make orm-check
make ent-check
make atlas-check
make verify MODULE=locale
make coverage MODULE=locale
go test -race ./locale/...
make verify MODULE=orm
make coverage MODULE=orm
make verify
make test-tools
go test -tags=integration ./locale/... -run '^$'
npm --prefix locale/vue ci --ignore-scripts --no-audit --no-fund
make locale-vue-test
npm --prefix locale/vue audit --json
python3 -B internal/tooling/docs/docs.py sync
python3 -B internal/tooling/docs/docs.py check
python3 -B internal/tooling/docs/docs.py test
python3 -B internal/tooling/docs/docs.py build
python3 -B internal/tooling/docs/docs.py check-site
```

| Handwritten code | Covered / statements | Coverage |
| --- | ---: | ---: |
| locale | 557 / 566 | 98.41% |
| locale/filesystem | 166 / 180 | 92.22% |
| locale/store/orm | 181 / 182 | 99.45% |
| locale/store/orm/migrate | 5 / 5 | 100.00% |
| orm | 188 / 188 | 100.00% |
| orm/ent | 4 / 4 | 100.00% |
| orm/generate | 856 / 914 | 93.65% |

The JS adapter has 100% Node line/function/branch coverage across seven tests.
Generated code remains compiled, generation-checked, executed and in raw Go
coverage, classified by standard generated headers. There is no new broad package
exemption. Central reports remain ignored under internal/reports. Tooling tests
pass 41 verification + 10 Go-tooling regressions; docs pass 31 regressions and
strict build/link/anchor/asset/search validation for 99 HTML pages. A stopped
private preview returned HTTP 200 for filesystem/Vue guides and frontend overview.

Real PostgreSQL/Testcontainers integration and combined coverage were NOT executed
by the restricted agent. Tagged `-run '^$'` is compilation only. Trusted dev/CI
must still run the existing Locale/ORM/Auth/Database integration gates, including:

```sh
go test -race -tags=integration ./locale/... -count=1 -timeout=15m
make coverage MODULE=locale INTEGRATION=1
```

Storage syscall error tests are real local filesystem tests with narrow failure
injection; they do not certify all hardware/filesystems or physical power-loss
durability. Vue compatibility tests run Node/SSR, not every browser ICU release.
Root/output ownership, retention/cleanup, hosting headers and propagation scheduling
remain application responsibilities. Stop for owner code review.
