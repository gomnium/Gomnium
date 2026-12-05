# Framework-independent Locale client

`locale/client/locale.mjs` is an optional dependency-free ECMAScript formatter and
HTTP loader for [catalog v1](../README.md#frontend-catalog-contract). Import or serve this file directly;
no npm package, publishing pipeline, DOM or UI framework is required. Core Go
publication and its tests use only the Go toolchain.

Bundler-based applications can install this directory as a local npm
dependency and use the same module and TypeScript declarations.

```ts
import { createTranslator, loadPublication } from '@gomnium/locale-client'
```

```html
<p id="greeting"></p>
<script type="module">
import {loadPublication} from '/client/locale.mjs'

let current
async function refresh(language) {
  // Serialize refreshes in application code; await each call before the next.
  const next = await loadPublication(new URL('/locales/', location.href), language, {
    previousRevision: current?.manifest.revision,
  })
  current = next // install only after validation; failure preserves current
}
await refresh('en')
document.querySelector('#greeting').textContent =
  current.translate('common.items', {Name: 'Ada', Count: 5}, 5)
</script>
```

Serve the module with a JavaScript MIME type and catalogs using ordinary static
HTTP hosting. Supply the base URL explicitly as an absolute HTTP(S) directory URL
ending in `/`. The manifest is fetched with `cache: 'no-cache'`; immutable catalogs
use `force-cache`. No fetch, polling, initialization or publication runs on import.
Cross-origin hosting needs application-owned CORS policy.

## createTranslator(catalog)

```js
import {createTranslator} from './locale.mjs'
const t = createTranslator(catalog)
t('common.save')
t('employees.count', {Count: '1.0'}, '1.0')
```

Construction validates and copies the catalog. Later mutations cannot change the
returned function. `t(key, data = {}, count = undefined)` uses exact flat IDs and
returns the ID for an unknown message. Invalid data, malformed templates,
unsupported formats/languages/counts, absent selected forms or missing placeholders
throw `LocaleError`; no partial string is returned. Other loader failures (network,
abort, URL or crypto failures) retain their native errors. Catch errors at the
application boundary.

Only `{{.Name}}` placeholders are substituted once. Interpolation accepts strings,
booleans and safe integer numbers; names are case-sensitive. Count is a separate
argument and never implicitly supplies a placeholder. Output is plain text, not
HTML; use `textContent` or contextual escaping. Inserted placeholders and markup
remain literal. There is no evaluation, message compilation or dynamic code.

Plural selection uses `Intl.PluralRules` for `message_languages[key]`, preserving
the language of source/fallback definitions. The backend has already resolved the
fallback chain. Clients must not reinterpret flat IDs, merge catalogs, silently
change language or substitute `other` for an absent selected category. Without a
count, `other` is selected. Canonical enabled language tags, one default and valid
acyclic fallback references are required.

Limits match native catalogs where practical: 10,000 messages, 64 languages, 240
character IDs, 8 KiB total UTF-8 form text per message, 64 interpolation entries,
8 KiB string data and 32 KiB rendered text. Count accepts safe integer numbers or
canonical signed decimal strings (up to 64 characters, at most 15 fractional
digits) only if lossless in the runtime. Decimal strings retain visible fraction
digits for CLDR. Unsupported precision, private-use/unsupported Intl languages and
numeric revisions above `Number.MAX_SAFE_INTEGER` reject explicitly. The Go engine
supports a wider numeric/language range; clients needing it must implement the
contract with suitable arithmetic/CLDR support. Runtime ICU/CLDR versions can differ.

## loadPublication(base, language, options)

Returns `{manifest, catalog, translate}` only after validating manifest format,
revision, confined immutable filename, response byte bound, SHA-256, language,
catalog revision and complete catalog semantics. Redirects are rejected. Only
HTTP(S) is accepted; HTTPS is needed for Web Crypto outside trusted local contexts.
Hash checking detects publication inconsistency; trusted hosting supplies authenticity.

`language` accepts an exact enabled tag or a synchronous `(availableTags, defaultTag) => tag` callback. The callback receives the validated manifest languages and must return one of them. Language
negotiation belongs to the application; per-message fallback belongs to the
published data. Options are `fetch`, `signal`, `previousRevision` (decimal string)
and `crypto`, defaulting to the runtime's standard APIs. Manifest revisions are
decimal uint64 strings; catalog `version` remains its existing numeric wire field.
Manifest responses are bounded to 64 KiB, catalogs to 128 MiB and the declared size.
Size and digest are checked before JSON parsing. Never install partial results.

Refresh is explicit. Serialize reloads or use an application generation token so
an older in-flight response cannot replace a newer installation. Use an
AbortController when cancelling. Neither construction nor loading mutates an
installed translator or owns application state. A failed refresh leaves the
previous translator usable. See [publication/migration](../README.md#compatibility-and-migration)
for the additive format marker and advancing existing publication revisions.

## Verification

```sh
make locale-client-test # Node.js >=24 on PATH, no npm install
```

The isolated target generates real Go filesystem publications and CLDR result
vectors, then uses Node's standard test runner. Tests cover English/German
fallback, Russian/Arabic plurals, visible decimal digits, literal markup,
malformed catalogs, precision errors, hash/size checks, cancellation and explicit
refresh. A module-isolation test provides browser APIs without DOM or Node imports.
This is runtime contract verification, not a claim of testing every browser/ICU.
