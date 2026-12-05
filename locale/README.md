# Locale

`github.com/gomnium/gomnium/locale` provides application-owned localization
metadata, immutable published catalogs, RBAC-protected administration and an
explicit machine translation workflow. Formatting uses MIT-licensed
[go-i18n/v2](https://github.com/nicksnyder/go-i18n) v2.7.0 for CLDR plurals and
template rendering. It requires no database, Router, Controller or global state.

Persistence is provided by the [Gomnium ORM store](store/orm/README.md), using
generated declarations, native Ent transactions and an independent Atlas history.
Applications own SQL pools, authentication, permissions and refresh scheduling.
Constructors and imports never connect, migrate, register messages or start workers.

## Load application dictionaries

An application can embed its public text in a directory containing
`publication.json` and one `<tag>.json` file per language. The publication
file declares `default` and `revision`. Each language file contains
`name` and a map of message keys to strings named `messages`.

```go
source := func() (locale.State, error) {
    return locale.ReadDictionaries(files, locale.DictionaryOptions{
        Owner: "inventory",
        Bundles: []func(*locale.State) error{systemtext.Import},
    })
}
```

Here `files` implements `fs.FS`. The optional `locale/systemtext`
package supplies English defaults and German translations for `ui.*` and
`actions.*` where German is installed. Application source definitions take
precedence. Individual language files can override translations supplied by
a bundle. Set `External` to permit machine translation of application messages.
The `Classify` callback can assign a more specific origin and owner to a key.

Use [filesystem.Catalog](filesystem/README.md#editable-catalogs) to import this
source into an editable store and publish it independently of an editor UI.

## Register and render

```go
metadata := &locale.Metadata{}
err := metadata.Register(locale.Descriptor{
    Key: "common.save", SourceLanguage: "en",
    Source: locale.Forms{Other: "Save {{.Name}}"},
    Origin: locale.Application, Owner: "common", Public: true,
})
if err != nil { return err }
state := locale.EmptyState()
state.Languages["en"] = locale.Language{
    Tag: "en", Name: "English", Enabled: true, Default: true,
}
for _, d := range metadata.Descriptors() {
    state.Messages[d.Key] = locale.Message{Descriptor: d, Revision: d.Revision()}
}
snapshot, err := locale.NewSnapshot(state)
if err != nil { return err }
text, err := snapshot.Translate("en-US", "common.save", locale.Data{"Name": "Ada"}, nil)
```

`Forms` supports zero, one, two, few, many and mandatory other. Pass an integer or
decimal string as `Translate`'s count argument. Interpolation accepts a named
`Data` map of strings, booleans and numeric scalars. Count and `Data["Count"]` are
explicit independent arguments; supply both when the text uses `{{.Count}}`.
Simple `{{.Name}}` substitutions are the only permitted template actions.
Functions, methods, nested objects, loops and arbitrary expressions are rejected.
Text is plain text; HTML callers must apply contextual escaping. Missing keys
return the key with `ErrNotFound`; malformed data/templates return the key and a
safe error, without partial rendered content.

Exact enabled tags win. Unknown regional tags first try their registered parents,
then deterministic CLDR matching among enabled variants of the same base language,
then the default. For a matched language, lookup follows its explicitly configured
fallback chain, the default chain and finally the message's enabled source language.
Configure a registered regional language's fallback explicitly, for example
`de-AT → de → en`. Cycles and enabled languages with disabled fallback targets
are rejected. Source language tags and stored language tags are canonical BCP 47.

## Persistent workflow

1. Explicitly apply the Locale Atlas history and construct its borrowed-pool Store.
2. Construct `locale.NewService` with that Store, a real `rbac.Authorizer` and
   seven distinct application-selected permission keys.
3. Add an enabled default language and every source/target language using
   `SetLanguage`. No default language or grant is implicitly created.
4. Explicitly register the complete application metadata and call `Service.Sync`.
5. Use `List` to obtain message revisions and the current catalog `Entry.Version`.
   `Edit`, `Transition(..., Reviewed)` and `Transition(..., Published)` use
   optimistic catalog versions. Reload after `ErrStale`.
6. Load the Store, call `NewSnapshot`, then `locale.New(snapshot)`. Call
   `Translator.Refresh` explicitly after approved changes on every instance.
7. For filesystem output, obtain `Service.PublicationSnapshot`, then explicitly
   publish with the application-owned [filesystem exporter](filesystem/README.md).
   All enabled languages get immutable `tag.<sha256>.json` files; the atomic
   `manifest.json` commits last. [Publication workflow](#explicit-filesystem-publication) documents RBAC,
   `make locale-publish`, failure recovery and static hosting.

[Metadata](#localization-metadata), [administration](#translation-administration),
[machine translation](#automatic-translation-foundation) and the
[frontend contract](#frontend-catalog-contract) explain the boundaries in detail. The tested
[neutral ECMAScript client](client/README.md) consumes the native contract without converting
CLDR forms into incompatible pipe-separated choices.

## Developer synchronization command

`make locale-sync` runs a private developer command. It consumes a COMPLETE JSON
array of `Descriptor` values, not a directory or a runtime model scan. An
application can produce this manifest with `json.Encoder.Encode` over registered
`metadata.Descriptors()`, including generated `models.LocalizationDescriptors()`.

Set these environment variables before invoking it:

| Variable | Value |
| --- | --- |
| `LOCALE_METADATA` | Path to the complete application descriptor manifest (maximum 16 MiB) |
| `LOCALE_SESSION` | Protected file containing an existing trusted `auth.SessionRecord` JSON object |
| `LOCALE_PERMISSIONS` | File containing the application's seven `locale.Permissions` keys |
| `LOCALE_RBAC_MANAGEMENT` | Exact previously configured RBAC management permission |
| `LOCALE_DATABASE_URL` | Application database URL, supplied through protected environment configuration |

The command resumes the existing Auth session through the production ORM UserStore
and checks the actor's current explicit Sync grant through RBAC. It never accepts
a raw user ID as authority, bootstraps privileges, applies migrations or creates
languages. Existing Auth/RBAC/Locale histories and source languages must already
be configured. Session files are trusted operator credentials; restrict their
access and never commit them or put them in public request bodies. JSON input
rejects unknown fields, excess size and trailing documents. Output is the sync
report. The command times out after one minute.

For application-owned initialization or a different persistence setup, use
`make locale-sync LOCALE_SYNC_PACKAGE=./path/to/your/sync-command`; that explicit
command should register the same complete descriptors and invoke `Service.Sync`
with a trusted principal. No Gomnia CLI or server integration is installed.

## Limits, failures and verification

V1 bounds a catalog to 64 languages, 10,000 messages, 100,000 translation pairs,
16 MiB of aggregate source/translation text, and 8 KiB across a message's forms.
Administrative inspection uses an explicit limit of 1–1000. These are catalog
limits, not silent truncation. The ORM store performs bounded aggregate reads
under a catalog row lock; this favors a small understandable v1. It is not intended
for arbitrarily large content-translation datasets. History grows append-only
with explicit administrative writes and is not loaded in snapshots.

Database failures fail administration and refresh safely; existing snapshots keep
serving their last valid version. This also means language disabling, source
invalidation and publication do not take effect on an instance before refresh.
Applications select their refresh interval or explicit invalidation delivery;
there is no promised maximum propagation delay without that policy. Initialization
without a valid snapshot fails. Provider failures retain existing content and may
return partial committed draft results. No automatic billing retries occur.

Run `make orm-check`, `make ent-check`, `make atlas-check`,
`make verify MODULE=locale`, `make coverage MODULE=locale`,
`go test -race ./locale/...`, ORM/Database/Auth checks after compiler changes, and
full `make verify`. The separate dependency-free client gate is `make locale-client-test`
using Node.js >=24; npm is unnecessary. Trusted dev/CI must additionally run
`go test -race -tags=integration ./locale/... -count=1 -timeout=15m` and
`make coverage MODULE=locale INTEGRATION=1`.
Offline SQL-boundary tests and exact DDL comparison do not certify PostgreSQL.

## Gofer migration and implemented scope

Gofer's global translator, implicit raw-message registration, reflective Controller,
automatic file cleanup/reload and deletion of obsolete translations are replaced
with owned metadata, explicit synchronization, retained history and immutable
catalog publication. Plural behavior and useful model/page/action labels remain.
Duplicate definitions now fail atomically instead of silently disappearing.

Implemented: descriptors, ORM compiler integration, generated relational graph,
Atlas history, synchronization, formatting/fallback, service administration,
publication, public export, explicit filesystem publishing, a tested neutral ECMAScript
formatter/loader, opt-in safe scalar field inventories and bounded injected machine workflow.
Controller execution, automatic CRUD, generated Grid/forms, UI components,
administration HTTP handlers/screens, record-content translation, background workers
and external provider adapters remain integration contracts or deferred features.


## Detailed reference

- [Explicit filesystem publication](#explicit-filesystem-publication)
- [Localization metadata](#localization-metadata)
- [Translation administration](#translation-administration)
- [Automatic translation foundation](#automatic-translation-foundation)
- [Frontend catalog contract](#frontend-catalog-contract)

## Explicit filesystem publication

Approving a Translation in the database and publishing a filesystem catalog are
two explicit actions. Database approval preserves the existing draft/review/publish
workflow. `Service.PublicationSnapshot(ctx, actor)` checks the existing exact
Publish permission, loads one committed catalog aggregate, validates it and
returns an immutable snapshot. It creates no grant, background work or files.

The application then calls the [filesystem Publisher](filesystem/README.md).
Each export uses one point-in-time committed revision. Database commits occurring
after snapshot loading require a subsequent explicit publication; filesystem
publication cannot be atomically committed with a SQL transaction. The existing
RBAC authorization-to-business-write revocation window still applies. Ordinary
translation lookups and frontend language selection trigger no database or
filesystem writes.

```go
// Imports: locale/filesystem, os, plus your existing service dependencies.
snapshot, err := service.PublicationSnapshot(ctx, principal)
if err != nil { return err }
root, err := os.OpenRoot(config.LocaleOutputDirectory)
if err != nil { return err }
defer root.Close()
publisher, err := filesystem.New(root)
if err != nil { return err }
manifest, err := publisher.Publish(ctx, snapshot)
if err != nil { return err } // handle filesystem.ErrUncertain by reconciliation
_ = manifest.Revision
```

### Developer command

`make locale-publish` reuses the existing trusted operator-session command. Set
`LOCALE_SESSION`, `LOCALE_PERMISSIONS`, `LOCALE_RBAC_MANAGEMENT` and
`LOCALE_DATABASE_URL` as described in the [Locale README](README.md), plus
`LOCALE_OUTPUT` pointing to an existing application-owned output directory.
`LOCALE_METADATA` is unnecessary: publication reads committed messages, not a
fresh/partial source manifest. The actor must already possess the configured
Publish permission. Database histories/languages/translations must already exist.

```sh
# Configure protected environment/session files outside version control first.
mkdir -p /path/chosen/by/your/application/locales
LOCALE_OUTPUT=/path/chosen/by/your/application/locales make locale-publish
```

No database migration, role bootstrap, synchronization or translation approval is
performed. The command prints the committed publication manifest and has the
existing one-minute administrative deadline. For an application-specific command,
set `LOCALE_PUBLISH_PACKAGE=./path/to/your/publish-command`; it receives
`LOCALE_ACTION=publish`. Existing `LOCALE_SYNC_PACKAGE` behavior remains separate.

### Serving and refreshing

Serve only the explicitly public output through application-owned static hosting.
Revalidate `manifest.json` (`Cache-Control: no-cache`, with ETag if available).
Serve hashed catalog files with `Cache-Control: public, max-age=31536000, immutable`.
Do not cache the manifest as immutable. Keep older files while clients/CDNs may
reference them. There is no automatic file deletion policy.

The [neutral client](client/README.md) explicitly fetches/revalidates the manifest,
loads only a filename confined to the configured base URL, bounds responses,
verifies byte length/SHA-256 and prepares a complete catalog before application
installation. Failure retains the application’s current installed catalog when
the documented reload pattern is used. Manifest visibility is immediate on that
filesystem after commit; browser/CDN propagation depends on hosting revalidation
and the application's explicit reload policy. Server Translator.Refresh remains
independent of these filesystem/browser steps.

## Localization metadata

`locale.Metadata` is the single application-owned descriptor collection for
model, Controller, application and system messages. Its zero value works.
`Register` validates the whole batch before mutation, rejects every duplicate key,
and returns deterministic sorted copies through `Descriptors`. No `init` function
registers descriptors. Machine factory registration uses the existing Gomnium
Registry separately; factories never own message metadata or runtime instances.

Keys and owners are case-sensitive lowercase ASCII dot-separated identifiers.
Keys have a 240-byte limit and owners 128 bytes. A descriptor has source forms,
canonical source language, optional translator context, origin, stable owner,
explicit public eligibility and separate external-translation eligibility.
Neither flag conveys a field permission or permission to translate record values.
The source fingerprint includes forms, language and translator context. Key,
origin and owner identify the message; reusing a stored key for a different origin
or owner conflicts. Changing publication eligibility is a catalog change too.

### Authoritative ORM declarations

Use the existing `generate.Options.Source` package discovery and associate labels
with discovered models through `ModelMetadata.Localization`. No second schema is
authored. Referenced scalars must exist in the discovered package; removed fields
with retained metadata fail generation. Sensitive and write-only fields cannot
have localization descriptors, including private ones. Relations and excluded
fields are not accepted as scalar label definitions in v1.

```go
options.Metadata = map[string]generate.ModelMetadata{
    "Employee": {Localization: &generate.ModelLocalization{
        ID: "employee", Language: "en", Title: "Employees",
        Description: "Manage employees", Public: true,
        Fields: map[string]generate.FieldLocalization{
            "FirstName": {ID: "first_name", Label: "First name",
                Help: "Given name", Public: true},
            "Salary": {ID: "salary", Label: "Salary", Public: true},
        },
    }},
}
```

The compiler emits `models.LocalizationDescriptors()` in the existing generated
facade when labels are configured. Explicitly register its returned descriptors
alongside application and future Controller descriptors. Model-level `Public`
and field-level `Public` must both permit a field's publication. The same AND
rule applies to `External`. There is no inference from field existence or naming.
Private and security-sensitive fields cannot become UI-visible because of RBAC
grants. A developer must also classify safe fields for future UI use.

Stable authored IDs generate `models.employee.title`, `.description`,
`models.employee.fields.first_name.label`, `.help`, and
`models.employee.fields.salary.label`. Moving files or renaming Go/SQL symbols
does not rename keys when these IDs remain unchanged. An intentional ID rename
creates a new key; synchronization marks the old key obsolete and preserves its
translations. There is no heuristic translation transfer between renamed fields.
Generator tests compile and execute descriptor registration, check regeneration,
and reject missing/private/duplicate fields.

### Complete field inventories without repeated declarations

Set `ModelLocalization.DiscoverFields: true` to inventory supported scalar fields
from the SAME discovered ORM declaration. Each readable, non-sensitive scalar gets
a private label descriptor, with a derived snake-case field ID and sentence-style
label (`FirstName → first_name → First name`). IDs/read-only scalars are inventoried
too; no record values or structural schema are exposed. Sensitive/write-only
scalars, `orm:"-"` fields and relations are excluded. Explicit overrides of a
sensitive/write-only scalar still fail; `Exclude: true` can explicitly suppress
another otherwise supported scalar.

```go
generate.ModelLocalization{
    ID: "employee", Language: "en", DiscoverFields: true,
    Title: "Employees", Description: "Manage employees", Public: true,
    Fields: map[string]generate.FieldLocalization{
        "FirstName": {ID: "given_name", Public: true},
        "Salary": {Label: "Annual salary", Help: "Gross annual amount", Public: true},
        "InternalNote": {Exclude: true},
    },
}
```

The authored model ID remains mandatory. Title is derived from the Go model name
only if omitted in discovery mode; Description is optional authored text. The
`Fields` map becomes an optional override map: omitted ID/Label values derive
defaults, while explicit IDs retain stable identities through Go renames. No
unclassified scalar becomes public or External just because discovery is enabled,
even when model Public/External is true. Publication still requires the explicit
field AND model flags. Applications can therefore inventory all safe labels while
reviewing only the subset eligible for a future frontend.

Without `DiscoverFields`, existing explicit ID/Label validation and generated
behavior are preserved. Derived IDs are stable through file/SQL-column moves but
change when the Go field is renamed; author an ID override when rename continuity
is required. Derived IDs must satisfy Locale's ASCII key grammar; use an ASCII
ID override for non-ASCII Go identifiers. Added fields add keys; removed/renamed derived IDs disappear from the
generated inventory and become obsolete on the next complete synchronization,
preserving stored translations. Overrides referring to removed fields fail
generation until corrected. Tests exercise this actual compiler-to-Service flow.

### Future Controllers and components

A future Controller supplies the SAME `[]locale.Descriptor`, for example:

```go
locale.Descriptor{
    Key: "controllers.employees.actions.create", SourceLanguage: "en",
    Source: locale.Forms{Other: "Create employee"},
    Origin: locale.Controller, Owner: "employees", Public: true,
}
```

Title, subtitle, description, navigation and action labels differ only in stable
keys such as `controllers.employees.title`, `.subtitle`, `.description`,
`.navigation` and `.actions.create`. Controllers retain those keys, and request
localized text from a supplied Snapshot. They need no knowledge of SQL, languages'
storage, administration or provider configuration. There is no Controller import
or implementation in Locale. Components use Application origin and their own owner.

### Complete explicit reconciliation

`Service.Sync` consumes a complete Metadata snapshot. It adds definitions, changes
source fingerprints, restores returning keys and marks absent keys obsolete.
It never deletes or transfers a translation. Missing means no current approved
translation for an enabled non-source language; draft/reviewed/stale content still
counts as missing publication. Reports sort additions, changes, obsolete/restored
keys and missing pairs. Unchanged synchronization does not advance catalog version.

Source changes retain working and published content but invalidate their source
revision. Public snapshots exclude stale translations and use configured fallback.
A translator must edit against the new source, then obtain review and publication
again. The synchronization transaction rolls back completely on conflicts or
missing source languages. Do not synchronize a partial package registry against
a database shared by a larger application: absent keys intentionally become obsolete.

## Translation administration

`locale.NewService(Options)` receives a trusted Store, `*rbac.Authorizer` and seven
distinct exact permission keys. It creates no grants and has no implicit admin
role. Applications assign these permissions through existing RBAC administration.

| Permission option | Operations |
| --- | --- |
| Read | Languages, List, draft/outdated inspection |
| Languages | Add/update/enable/disable languages and select default/fallback |
| Sync | Reconcile the complete registered metadata |
| Edit | Create/edit working translations as drafts |
| Review | Change a current draft to reviewed |
| Publish | Publish a current reviewed translation; load a committed PublicationSnapshot for explicit filesystem publishing |
| Machine | Explicit bounded automatic draft translation |

An editor does not automatically become a reviewer or publisher. Editing any
working content resets it to draft. Publication requires a prior review of that
same unchanged working content; stale catalog versions are rejected. A principal
may hold both grants only if the application explicitly assigns them. V1 does
not require different people for review and publication.

All service methods accepting actors require Auth-created private-field
`auth.Principal` values and use the injected RBAC authorizer. Raw IDs, provider
groups, locale selection and frontend visibility never establish authority.
RBAC's live store revalidates account/identity continuity. The Locale transaction
is a subsequent business transaction: an authorization already obtained can
complete while a concurrent revocation commits. Locale does not promise atomic
coupling with RBAC's separate graph/transaction. Machine operations recheck their
grant after provider I/O, immediately before attempting draft storage.

### Administrative read and write APIs

`Languages` lists all registered languages, including disabled ones. `SetLanguage`
canonicalizes tags, validates fallback chains and prevents disabling a default or
fallback needed by an enabled language. Selecting a new default atomically clears
the previous selection. At least one enabled default is required once languages
exist. There is no language deletion API.

`List(Filter)` returns detached entries containing message/source metadata,
optional working/approved translation, derived missing/outdated flags and the
catalog `Version`. Filter by `Origin: locale.Model` or `locale.Controller`, exact
`Owner`, language, status, missing publication, outdated working content or obsolete
keys. Set `Limit` explicitly to 1–1000 and optional `Offset`. Language is required
for translation-specific filters. These administrative DTOs MUST NOT be used as
public catalog responses.

`Edit(ctx, actor, version, key, language, sourceRevision, forms)` preserves
approved content, stores a draft and clears previous machine provenance.
`Transition(ctx, actor, version, key, language, locale.Reviewed)` requires a draft;
the corresponding Published transition requires reviewed content. Both recheck
the source revision. On `ErrStale`, reload `List` and reconsider the new source
or concurrent edits before submitting again. Catalog-wide optimistic versions
favor correctness over concurrent independent editing throughput in v1.

Every edit, machine result, review and publication appends a durable history row
inside the same transaction. Approved content remains separate from working
content; draft changes do not remove the last approved translation. Source changes
retain both versions and history while excluding obsolete/stale approvals from
new public snapshots. Native history queries are a trusted persistence capability;
a paginated service history browser is not supplied in this milestone.

### HTTP integration boundary

There are no automatic endpoints or Controllers. A future application handler
must obtain its trusted Principal from the existing Auth Router integration,
apply Secure routes, session no-store and CSRF/Origin protection as appropriate,
bound and strictly decode bodies, then call this service. Read access to drafts
is privileged too. Mutation/publication checks live on the server regardless of
buttons or language selection. Public retrieval uses Snapshot.Export alone.

## Automatic translation foundation

`Service.Machine` is an explicit administrative operation. It accepts an injected
`MachineProvider`, provenance name, canonical source/target languages and a budget.
It never translates on frontend language selection, a public request or import.
No real external adapter is enabled or included in v1.

`MachineProvider.Translate(ctx, Batch)` returns keyed forms, optionally alongside
an error for a partial batch. Each request item contains only an authorized source
definition, stable key and source revision. No record values, arbitrary interpolation
data, credentials, translator context, user identity or private ORM structure are
passed to the provider. Only descriptors explicitly marked `External` are eligible.
Public eligibility is separate: an administrator can explicitly authorize external
translation of a private definition, so source definitions must never contain secrets.

One administrative call makes at most ONE provider request with 1–50 messages and
at most 64 KiB of source/key/revision bytes, constrained by explicit `MaxMessages`
and `MaxBytes`. Response text/key bytes must fit the same budget and each message
must satisfy normal form limits. Unknown or duplicate result IDs fail the batch.
Placeholder names and plural variables must match the source's exact variable set;
unsafe actions and malformed output are never stored. Target plural categories may
differ from the source language. Supply every category needed by supported counts:
Gomnium returns a safe lookup error for an absent selected category, even if
go-i18n also computes best-effort Other text internally. The neutral client preserves
that existing fail-safe behavior instead of silently changing plural semantics.

The provider gets a maximum 30-second deadline and response-byte limit. Adapters
MUST enforce limits on the wire before allocation/decoding, honor cancellation,
and disable internal automatic retries. The workflow bounds accepted values;
an injected Go implementation is trusted code and cannot be forcibly isolated.
One Service allows one billed call at a time; separate Services/replicas require
provider-owned shared rate/currency limits. Message and byte limits bound per-call
work, not a universal monetary price across provider billing models. Enforce an
account-level budget in the provider before any network request.

Only entirely absent translations are selected. Existing drafts, stale translations
and published human content are never overwritten by this workflow. After provider
I/O the service rechecks RBAC, current source revision, External eligibility,
language enablement and absence of a competing human/machine write in one catalog
transaction. Raced entries are reported as skipped. A valid result becomes draft
with provider name and source fingerprint; publication needs normal review and
publish grants. Subsequent source changes invalidate it in the same way as human text.

Omitted/invalid message results are reported as failed; other valid partial results
can commit. A partial provider error returns a safe `ErrUnavailable` with the report
of stored drafts. Retrying selects only remaining absent entries, and database
uniqueness plus the transaction lock prevent duplicates across instances. Cancellation
before storage writes nothing new. Existing translations survive all failures.
Refreshing an outdated existing machine draft requires explicit human editing;
there is no automatic replacement or reset operation in v1.

### Provider packages

Direct injection is sufficient. For named selection use Locale's typed
`Register`/`MustRegister`, `Providers` and `NewProvider`, backed by Gomnium Registry.
Provider names are case-insensitive; message keys and language option values are
not normalized by Registry. Provider packages may register factories in `init`,
but must never connect, create runtime instances or start workers there.

A DeepL/Google/future AI adapter should define typed Options containing an
application-owned HTTP client, secret credential source, reviewed endpoint and
budget policy. Validate both typed construction and any optional Registry decoder.
Map explicit BCP 47 source/target tags to supported provider codes; reject unsupported
variants. Preserve `{{.Name}}` placeholders, translate all needed target plural forms,
and return only requested keys. Bound redirects, request encoding, response streaming,
latency and retries; sanitize errors and never log credentials or raw bodies.
Integration requires explicit application authorization and provider-specific
license/privacy/operational review. Fully tested injected fakes exercise v1 without
external calls, credentials or SDK dependencies.

## Frontend catalog contract

`Snapshot.Export(tag)` returns an owned `Catalog` with a catalog version, resolved
enabled language, available enabled languages, effective message forms and
`message_languages` identifying the language of each effective definition. Only
explicitly public, active source descriptors participate. Drafts, reviewed-but-unpublished
content, obsolete keys, stale approved translations, translator descriptions,
machine provenance, history, private model structure and administration DTOs are
excluded. Source defaults are deliberately publishable when their descriptor is
public; they do not require a fabricated source-language Translation row.

```json
{
  "format": "gomnium.locale.v1",
  "version": 12,
  "language": "de",
  "languages": [
    {"tag":"de","name":"Deutsch","enabled":true,"default":false,"fallback":"en"},
    {"tag":"en","name":"English","enabled":true,"default":true}
  ],
  "messages": {
    "models.employee.title": {"other":"Mitarbeitende"},
    "controllers.employees.subtitle": {"other":"Manage your team"},
    "validation.required": {"other":"{{.Field}} is required"}
  },
  "message_languages": {
    "models.employee.title":"de",
    "controllers.employees.subtitle":"en",
    "validation.required":"en"
  }
}
```

The catalog contract is `gomnium.locale.v1`, carried by `format`. `version` is
the committed uint64 publication revision, not the schema version. Flat message
identifiers are exact and case-sensitive; dots do not describe object traversal.
Language tags are canonical BCP 47, and the language list is sorted by tag. Go JSON
serialization sorts message/provenance map keys; the filesystem publisher appends
one newline and hashes these deterministic UTF-8 bytes. No timestamps or build
framework state are added.

Forms use the explicit CLDR cardinal categories `zero`, `one`, `two`, `few`, `many`
and `other`. `other` is required; empty optional forms are omitted. Without a
plural count, use `other`. With a count, select the category using the effective
`message_languages[key]`, then require that form. Missing selected forms are errors,
not implicit substitutions. For example, English fallback text in a German catalog
uses English rules, including visible fraction digits in decimal counts.

Interpolation replaces only `{{.Name}}` placeholders, with ASCII names starting
with a letter and up to 64 letters/digits/underscores. Names are case-sensitive.
Values are scalar text, booleans or numbers with a documented lossless representation.
Count selection and interpolation are separate: passing a plural count does not
supply a `Count` variable. Missing variables fail; substituted values are literal
and are not parsed again. Pipes, single braces, markup and linked-message-looking
text have no special meaning. Strings are never evaluated as code or HTML.
Clients must use text sinks such as `textContent` or contextual escaping.

The [neutral ECMAScript client](client/README.md) supplies a standalone formatter
and HTTP loader. It uses per-message `Intl.PluralRules`, has no UI/DOM dependency,
and documents browser numeric/CLDR limits. Other clients can implement this same
contract without importing Gomnium client code. Server fallback resolution is
already materialized per message: clients must not apply a different fallback
chain or select rules from the requested language.

The [filesystem publisher](filesystem/README.md) writes this exact native contract
for every enabled language, with immutable hash filenames and an atomic manifest.
The [publication workflow](#explicit-filesystem-publication) covers the RBAC-protected application API,
developer command and cache headers. The client's explicit loader verifies the
manifest/file relationship, size and hash before returning a complete result.
Application-controlled reload/install preserves the previous catalog on failure.
Do not send database record values to machine translation to obtain labels.

A future application-owned public catalog route can serialize this value and
use its version as a cache/ETag component together with the resolved language and
application identity. Refresh swaps whole immutable snapshots. Instances keep the
last valid snapshot on database failure, so applications must define a refresh
policy before promising language-disable/publication latency. No endpoint,
mandatory background subscriber or cross-process global translator is installed.

### Future generated views

Four concerns remain separate:

| Concern | Authority |
| --- | --- |
| Model structure/types/relations | Authoritative ORM declarations and generated artifacts |
| Labels and localized messages | Locale descriptors and published snapshots |
| Resource and field permissions | Explicit server-side RBAC grants and checks |
| Layout, widgets and visibility | Future application UI presentation descriptors |

Public labels are safe static definitions, not proof that a user may read salary
values or even select a field. Future Grid/detail/edit implementations must compose
resource AND field-operation grants, explicit publication eligibility and
application record/tenant policy before exposing schema or data. Changing UI
language never changes those decisions. Locale supplies no automatic field
authorization, schema endpoint, Controller, Grid, form generator or UI editor.

### Compatibility and migration

The format marker is additive to the previous native catalog. Existing Go and JSON
readers that ignore unknown fields retain the same messages, language provenance
and revision types. The neutral helper requires the marker and rejects unknown
formats. Breaking semantics require a new format ID; adding optional data must
preserve v1 interpretation. Grid has its separate string `version: "1"` and schema
hash; these are not Locale revisions.

Adding the marker changes content hashes. Existing immutable files stay untouched.
Before republishing an existing directory, advance the committed Locale revision
through the ordinary authorized workflow: equal revisions with different bytes
still fail with ErrConflict. Never edit manifests, remove locks or rewrite existing
hash files to bypass that check. Consumers migrate by fetching the new manifest
and installing a complete validated catalog. No ORM schema or Atlas history changes.

### LibreTranslate suggestions

Import `github.com/gomnium/gomnium/locale/libretranslate` to register the
`libretranslate` factory. Its options are the complete POST endpoint and
an optional server-side API key (`endpoint` and `api_key` for map options).
Inject the resulting MachineProvider into the administration translation editor.
A different provider can implement the same Translate method and register its own factory.

Editor.Suggest requests one public, externally translatable source message at the
editor's current version. The suggestion is editable. Saving uses the usual
version check and publication path. Language support depends on the configured
provider and its installed models.
