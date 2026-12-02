# Skeleton integration hardening — 2026-11-01

## A. Outcome and boundaries

Framework fixes are implemented in `/srv/gomnium` and pass the final full
verification and unit coverage gates. The external Skeleton consumer was updated
and tested in a writable mirror, **not in `/srv/gomnium-skeleton`**. This session's
writable roots are `/srv/gomnium` and `/tmp`; the actual Skeleton source is read-only.
Its integration changes are supplied as a 21-file unified patch at
`internal/reports/integration-hardening/skeleton.patch`. GNU patch dry-run against
the actual checkout passes. No commits, deployment, permission changes, new Go
dependencies or migration-history changes were made. Git metadata is inaccessible
in the framework and absent in Skeleton, so Git working-tree review was unavailable;
existing files were inspected and changes were limited to the requested integration.
Skeleton has no AGENTS.md or nested instruction file. Framework root AGENTS.md is
authoritative; its new narrow integration paragraph records the durable conventions.

This is not full task acceptance: the actual Skeleton checkout still needs the
patch, real PostgreSQL execution requires trusted dev/CI, and the installed Air
binary cannot execute as agent. Those limits were not replaced with mock evidence.

## B. Framework issues

| Issue | Previous limitation | Implemented public behavior | Tests/status |
| --- | --- | --- | --- |
| F1 | Single-file helpers reject trailing slash including `/`; Server rejects root file mounts | Router.AddPublicFile("/", root, "index.html") registers GET /{$}, including HEAD, without redirect/catch-all. Server HTTP.Static accepts a root file and does not exclude all SPA history paths. Other trailing-slash file mounts remain invalid. | Reusable provider ExactRootStaticFile contract covers body/status/no Location, HEAD, API/health/unknown routes, group root, middleware, existing file hosting, invalid traversal and disappearance. Server composed hosting test covers root/HEAD/405 plus SPA/CORS/Secure behavior. Framework resolved; Skeleton update staged. |
| F2 | sensitive/json-excluded business fields cannot participate in explicitly authorized Grid operations | orm.Exposure and exposure:protected/private classification; ProtectedPolicy opt-in plus valid Auth principal and existing per-operation grants. RBACPolicy implements the capability. AuthorizeField checks current field grants before explicit Controller DTO writes. | Grid protected/default/unknown/anonymous/policy-error/read-without-write/filter/sort/export/selector regressions; compiler inventory/privacy/localization tests and compiled generated-field proof. Skeleton real generated-source Salary fixture verifies actual Ent SQL projection and Decimal predicates. Framework resolved; live database gate outstanding; consumer staged. |
| F3 | Every configured action requires a finalized binding, including permanently disabled metadata | Permanently disabled, nonexecutable descriptors may omit bindings. Execution configuration, callbacks, routes, aliases, export and dependencies retain full binding/identity validation. No endpoint is created. | Disabled serialization/omitted route, enabled/conditional/invalid bindings, policy denial, existing runtime guard/RBAC contracts and staged Skeleton native 405 tests. Framework resolved; Skeleton update staged. |

### Field architecture and compatibility

Normal fields have the compatible zero classification orm.Public. Inventory is
not a grant. Protected fields retain exact generated types, decoder and loaded
projection, but ordinary policies/PublicPolicy cannot expose them even if their
allowlist accidentally includes a protected name. ProtectedPolicy.ProtectedFields
is an explicit capability declaration, not an authorization decision; Allow or
AllowMany still evaluates every resource/operation for the actual Auth principal.
RBAC uses existing exact keys, principal continuity and inherited-role handling;
there is no role name in ORM/Grid, new identity model, store or decision cache.

Private, sensitive, write-only, password and json-excluded fields remain absent
from generated public inventory/decoding/projection and cannot be restored by
configuration. Private custom-source classifications reject Grid construction.
Private fields lose localization inventory too; protected labels stay private
and cannot enter public/external translation catalogs. Both explicit scalar
classifications retain native Ent sensitivity. Non-string native builders use
a generated wrapper around Ent's public field Descriptor, because those builders
lack the Sensitive convenience method. Ent remains responsible for persistence.

Discovery/values require read. Filter, sort, search participation, options and
export additionally require their independent operation grants before SQL. The
selector's dedicated bulk path applies the same classification checks to parent,
target and active filter fields. Output is projected again. Create/update grants
do not imply read or each other. AuthorizeField also respects configured
create/update views and read-only metadata; it does not bind inputs or authorize
records, tenancy, CSRF, transactions or execute CRUD. No automatic write endpoint,
Form/Detail generator or general ORM authorization hook was introduced.

Skeleton explicitly changes Salary from sensitive/json-excluded to protected
with json:salary and regenerates through the existing compiler. That is an
intentional authored-struct serialization change: whole models must never be
serialized/logged. Existing sensitive/json-excluded declarations keep their old
exclusions; combining them with protected exposure rejects generation. Internal
facade CRUD remains available to trusted application logic. No SQL migration is
needed solely for classification. Future Form/Detail integrations must reuse
these descriptors and operation checks, explicit DTO binding and record policy.

## C. Other integration fixes

- OptionsAction(c, field) decodes the bounded request and obtains the effective
  principal through existing authentication.From, honoring its success flag.
  Missing/invalid middleware state is anonymous. Client IDs/roles/headers do not
  establish identity. Controlled tests use real Auth Service resumption; no
  runtime fake authentication exists.
- Skeleton production routes remain deliberately public, read-only synthetic-data
  demos. Fixed field allowlists omit Salary; detail services select fixed scalars.
  Seed names/dates/salaries/projects are fictional and use example.test addresses.
  README lists every public endpoint and the production Auth/SCS/RBAC/row-scope
  work required. No write handlers or confidential public fixtures were added.
- Runner.LatestVersion reads the immutable Atlas directory without I/O.
  Runner.CheckReady checks complete revisions, hashes and Atlas pending history
  without creating a ledger or applying migrations. ErrNotApplied, ErrPending
  and ErrIncomplete distinguish fresh, older and failed/partial history;
  integrity/operational errors propagate. Actual schema drift still uses Check.
  Existing transactional Up failures roll back history and leave fresh/pending
  readiness. Skeleton removes the version==1 assumption. Unit tests cover fresh,
  empty, complete, pending, partial/failed, tampered and error histories, and a
  later numeric version. Existing Testcontainers lifecycle tests now assert
  fresh/pending/ready states, forward upgrade and failed-execution rollback.
- Air includes CSS while retaining Go/HTML/template/config watches. The staged
  smoke test adds a real CSS reload assertion and creates its temporary directory
  on a fresh checkout. Credential variants/test binaries stay ignored. Existing
  ignored binaries/caches were preserved. No frontend build system was added.
- Canonical Router/Server, ORM, Grid and Database documentation is updated through
  the existing Zensical allowlist, including security and compatibility notes.
  FRAMEWORK_ISSUES.md preserves historical findings with explicit resolutions,
  implementation/test references, staged-consumer status and remaining gates.

## D. Files changed

### Framework

**Router**

- `router/README.md`
- `router/files.go`
- `router/files.md`
- `router/routertest/contract.go`

**Server**

- `server/config.go`
- `server/hosting.md`
- `server/http.go`
- `server/http_test.go`

**ORM**

- `orm/README.md`
- `orm/fields-and-tags.md`
- `orm/generate/discovery_test.go`
- `orm/generate/generate.go`
- `orm/generate/inventory.go`
- `orm/generate/inventory_test.go`
- `orm/generate/localization.go`
- `orm/generate/schema.go`
- `orm/generate/types.go`
- `orm/metadata.go`

**Grid**

- `grid/README.md`
- `grid/actions.go`
- `grid/actions.md`
- `grid/authorization.go`
- `grid/config.go`
- `grid/controller-actions.md`
- `grid/disabled_actions_test.go`
- `grid/exposure_test.go`
- `grid/http.go`
- `grid/internal/testing/models/orm_gen.go`
- `grid/orm-integration.md`
- `grid/orm.go`
- `grid/policy.go`
- `grid/relations.go`
- `grid/security.md`
- `grid/types.go`

**Database/migrations**

- `database/README.md`
- `database/migrate/migrate.go`
- `database/migrate/migrate_integration_test.go`
- `database/migrate/readiness_test.go`
- `database/migrations.md`

**Instructions and handoff**

- `AGENTS.md`
- `internal/tooling/docs/developer/reviews/skeleton-integration-hardening-2026-11-01.md`

Generated public website files are synchronized and ignored; the explicit publication allowlist is unchanged. Only the private Grid fixture facade changed during framework regeneration (private label inventory correction). Native Ent artifacts were never edited manually.

### Skeleton — staged patch only

**Routing, configuration and principal propagation**

- `config.json`
- `router/router.go`
- `controller/employees.go`

**Model, Grid and migrations**

- `models/employees.go`
- `models/orm_gen.go`
- `grid/employees.go`
- `grid/policy.go`
- `migrations/migrations.go`

**Regression tests and JSON contracts**

- `main_test.go`
- `tests/actions_test.go`
- `tests/grid_test.go`
- `tests/protected_test.go`
- `tests/postgres_integration_test.go`
- `tests/testdata/employees-schema.json`
- `tests/testdata/employees-page.json`

**Development and documentation**

- `.air.toml`
- `.gitignore`
- `air_smoke_test.go`
- `README.md`
- `FRAMEWORK_ISSUES.md`
- `VERIFICATION.md`

The mirror uses an absolute local module replacement only for verification.
The patch excludes go.mod/go.sum and keeps the application's existing relative
replacement. Migration SQL, atlas.sum and ledgers are unchanged. The public JSON
fixtures change only for intentionally added disabled action metadata/schema hash.

## E. Actual verification

All framework commands used the existing Go 1.27.3 linux/arm64 toolchain, existing
Makefile and pinned license checker. Writable invocation paths were
GOMODCACHE=/srv/gomnium/.cache/gomod and GOCACHE=/srv/gomnium/.gocache. Standalone Go
commands used GOFLAGS=-buildvcs=false because usable Git metadata is unavailable;
the standard Make gate sets this itself. No default-path permissions were changed.

| Check | Actual result |
| --- | --- |
| Final make verify | Passed: read-only formatting, tidy/static/vet, unit, race, license and build gates |
| Final make coverage | Passed; full-project unit-only report generated |
| Scoped make verify MODULE=router/grid/orm/database/auth | Passed |
| Scoped make coverage MODULE=router/grid/orm | Passed; unit-only |
| make orm-generate / make orm-check | Passed; shared compiler only |
| make ent-check atlas-check | Passed; generation/integrity only |
| Framework tagged integration compile with race, run '^$' | Passed compilation; no PostgreSQL tests executed |
| Framework tagged go vet | Passed |
| Updated Skeleton mirror go test ./... -count=1 | Passed |
| Updated Skeleton mirror go test -race ./... -count=1 | Passed |
| Updated Skeleton mirror tagged compile/race and vet | Passed compilation/static checks; no PostgreSQL tests executed |
| Updated Skeleton model and migration generator -check | Passed |
| Original Skeleton checkout unit and race commands | Failed two historical F1/F3 rejection assertions; the patch updates them |
| Air smoke with added CSS assertion | Blocked by fork/exec permission denied for existing /srv/gomnium-skeleton/tmp/bin/air; Air-tagged tests compile |
| Real PostgreSQL/Testcontainers suite | Not executed: Docker CLI exists, but framework AGENTS.md explicitly prohibits restricted agent execution; daemon was not contacted |
| Docs sync/check, 35 regression tests, strict build, site check | Passed; 146 rendered pages plus local links/anchors/assets/search validation |
| Brief private docs preview | HTTP 200 for Router files, Grid security and Database migrations; server stopped afterward |
| Skeleton patch dry-run against original checkout | Passed, read-only |

Final affected handwritten unit coverage:

| Package | Covered / statements | Unit coverage |
| --- | --- | --- |
| database/migrate | 167 / 289 | 57.79% |
| grid | 1429 / 1530 | 93.40% |
| orm | 424 / 426 | 99.53% |
| orm/ent | 4 / 4 | 100.00% |
| orm/generate | 1149 / 1223 | 93.95% |
| router | 584 / 594 | 98.32% |
| router/stdlib | 36 / 36 | 100.00% |
| server | 1298 / 1353 | 95.93% |

Database/migrate unit coverage does not cover most actual Atlas execution,
schema comparison or baseline paths. Its required combined >90% handwritten
coverage remains a trusted integration gate; unit success does not certify it.
Generated production code remains in raw coverage and only standard generated
headers are exempt from handwritten reporting. Test helpers/fixtures remain
executed but excluded from production instrumentation through existing tooling.

Early failures were corrected and rerun: default dependency-cache paths were
read-only (switched invocation to existing writable cache), a missing gofmt was
fixed, expected schema/page fixtures were reviewed and refreshed, Server's root
validation/SPA exclusions were corrected, numeric Ent sensitivity compilation
was corrected, and a test-only Salary variable collision was renamed. An early
parallel verify/coverage run collided in Ent's working-directory scratch files;
final full gates ran sequentially. Nothing was skipped or weakened for a green
result. Logs, source inventories and patch are under
`internal/reports/integration-hardening/`; coverage profiles/HTML remain under
the standard `internal/reports/coverage*` paths. No report is committed.

## F. Compatibility

- No existing constructor/method is removed. Public JSON remains version 1 with
  additive exposure metadata only for authorized protected fields.
- Root file support and unbound permanently disabled descriptors are additive.
  Bound disabled actions retain full prior validation and callback suppression.
- Existing sensitive/json-excluded/password/write-only fields remain private;
  their exclusion cannot be widened by the new protected classification.
- RBAC create/update field grants no longer implicitly require field read. This
  is the intentional independent-operation semantics requested here; neither
  read nor write implicitly grants the other. Schema hints still require read.
- Adopting exposure tags requires regeneration. Moving Salary from sensitive and
  json exclusion is explicit, and requires auditing any whole-struct serializers.
  Internal ORM/native trusted access remains outside Grid's authorization boundary.
- Private/json-excluded fields can no longer acquire localization descriptors.
  Regeneration may remove those formerly discoverable labels. Framework's Grid
  fixture artifact reflects this privacy tightening.
- Protected scalar native redaction uses Ent descriptors where its builders lack
  a Sensitive method. Storage, constraints, connection ownership and SQL histories
  are unchanged. No schema/data migration or deprecation is introduced.
- The Skeleton update refreshes its intentional action/schema contract snapshots,
  root status assertions, issue records and documentation. Existing apps should
  use CheckReady instead of comparing a hardcoded GetDBVersion result.

## G. Remaining work and completion state

1. Apply the supplied patch with a session/operator authorized to write Skeleton:

   ```sh
   patch -p1 -d /srv/gomnium-skeleton < /srv/gomnium/internal/reports/integration-hardening/skeleton.patch
   ```

   Then run the unit/race/generation checks in that actual checkout. The patch's
   dry-run was verified against this session's original source. Preserve/review
   later external edits before applying it.
2. Trusted dev/CI must execute the existing real PostgreSQL suite in both checkouts,
   including `go test -race -tags=integration ./... -count=1 -timeout=10m`, plus
   required combined coverage. No alternate integration infrastructure was added.
3. Run the updated Air smoke with a properly executable operator-provided Air
   binary. The agent did not alter the existing binary's permissions.
4. Owner source/API review remains required. Full production Auth/SCS/RBAC policy,
   resource/record write authorization, form/detail generation and future forward
   migration-planning tooling remain outside this integration task.

Framework F1/F2/F3 and the reusable integration APIs are implemented and verified
locally. The task's definition of done is **not fully met** until the consumer
patch is applied and the remaining infrastructure gates are completed. The actual
Skeleton checkout is intentionally not represented as updated or passing.
