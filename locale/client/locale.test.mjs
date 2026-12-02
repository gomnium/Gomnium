import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {LocaleError, createTranslator, loadPublication} from './locale.mjs';

const fixtureRoot = process.env.GOMNIUM_LOCALE_CLIENT_FIXTURE;
assert.ok(fixtureRoot, 'Run make locale-client-test to generate native Go publication fixtures');
const nativeManifest = JSON.parse(await readFile(`${fixtureRoot}/manifest.json`, 'utf8'));
const catalogs = {};
for (const [language, entry] of Object.entries(nativeManifest.catalogs)) {
  catalogs[language] = JSON.parse(await readFile(`${fixtureRoot}/${entry.file}`, 'utf8'));
}
const vectors = JSON.parse(await readFile(`${fixtureRoot}/vectors.json`, 'utf8'));
const copy = value => structuredClone(value);
const sample = () => copy(catalogs.en);
const exception = call => assert.throws(call, LocaleError);

test('standalone formatting agrees with native Go CLDR/interpolation/fallback vectors', () => {
  const translators = Object.fromEntries(Object.entries(catalogs).map(([language, catalog]) => [language, createTranslator(catalog)]));
  for (const vector of vectors) {
    const call = () => translators[vector.language](vector.key, vector.data, vector.count);
    if (vector.error) exception(call);
    else assert.equal(call(), vector.expected, JSON.stringify(vector));
  }
  assert.equal(translators.en('common.missing'), 'common.missing');

});

test('formatting is plain text, does not evaluate data and captures owned copies', () => {
  const catalog = sample();
  const t = createTranslator(catalog);
  catalog.messages['common.literal'].other = 'mutated';
  catalog.message_languages['common.literal'] = 'ar';
  const text = t('common.literal', {Name: '<script>&"\''});
  assert.ok(text.startsWith('A | B {literal} @:linked <b> 🐈'));
  assert.ok(text.endsWith('<script>&"\''));
});

test('flat dotted identifiers never become object prototype paths', () => {
  const catalog = sample();
  catalog.messages['constructor.prototype.polluted'] = {other: 'Safe static label'};
  catalog.message_languages['constructor.prototype.polluted'] = 'en';
  assert.equal(createTranslator(catalog)('constructor.prototype.polluted'), 'Safe static label');
  assert.equal({}.polluted, undefined);
});

test('strict native template and catalog validation', () => {
  for (const change of [
    c => {c.format = 'unknown';}, c => {delete c.format;}, c => {c.languages = [];}, c => {c.languages[0].fallback = c.languages[0].tag;}, c => {c.version = -1;}, c => {c.version = 2 ** 53;}, c => {c.language = '../outside';}, c => {c.language = 'zz-ZZ';}, c => {c.language = 'x-private';},
    c => {c.messages = [];}, c => {c.message_languages = null;}, c => {c.messages['bad key'] = {other: 'x'};},
    c => {c.messages['common.literal'] = null;}, c => {c.messages['common.literal'] = {other: ''};},
    c => {c.messages['common.literal'] = {other: 'x', private: 'x'};}, c => {c.messages['common.literal'] = {other: 'x', one: 3};},
    c => {c.messages['common.literal'].other = '{{call .Secret}}';}, c => {c.messages['common.literal'].other = '\0';},
    c => {c.messages['common.literal'].other = '\uD800';},
    c => {c.messages['common.literal'].other = 'x'.repeat(8193);}, c => {c.message_languages['common.literal'] = undefined;},
  ]) {const catalog = sample(); change(catalog); exception(() => createTranslator(catalog));}
  for (const value of [null, [], false]) exception(() => createTranslator(value));
});

test('unsupported counts and interpolation fail explicitly instead of changing semantics', () => {
  const c = createTranslator(sample());
  for (const count of [1.5, Infinity, 2 ** 53, {}, '1e3', '01', '+1', '1.0000000000000001', '9007199254740991.5', '-1e4']) {
    exception(() => c('common.items', {Name: 'Ada', Count: String(count)}, count));
  }
  assert.equal(c('common.items', {Name: 'Ada', Count: '-2'}, '-2'), '-2 items for Ada');
  assert.equal(c('common.items', {Name: 'Ada', Count: '0'}, '0'), '0 items for Ada');
  for (const name of ['count', 'n']) {
    const catalog = sample();catalog.messages['common.literal'].other = `{{.${name}}}`;
    const named = createTranslator(catalog);
    exception(() => named('common.literal', {}, 5));
    assert.equal(named('common.literal', {[name]: 7}, 5), '7');
  }
  exception(() => c('common.items', {Count: 2}, 2));
  exception(() => c('common.items', {Name: {}, Count: 2}, 2));
  exception(() => c('common.literal', {Name: '\uDC00'}));
  exception(() => c('common.items', {Name: 'x'.repeat(8193), Count: 2}, 2));
  exception(() => c('common.items', null, 2));
  exception(() => c('common.literal', {Name: 'x', Unused: {secret: true}}));
  exception(() => c('common.literal', {Name: 'x', ["a".repeat(65)]: 1}));
  exception(() => c('common.literal', Object.fromEntries(Array.from({length: 65}, (_, i) => [`value${i}`, 'x']))));
  // Interpolation replaces source placeholders once; inserted data is literal.
  assert.equal(c('common.literal', {Name: '{{.Secret}}'}).endsWith('{{.Secret}}'), true);
  assert.ok(c('common.literal', {Name: true}).endsWith('true'));
  const large = sample();large.messages['common.literal'].other = '{{.Name}}'.repeat(100);
  exception(() => createTranslator(large)('common.literal', {Name: 'x'.repeat(400)}));
});

async function publicationFetch(input, options) {
  const url = new URL(input);
  assert.equal(url.origin, 'https://example.test');
  assert.equal(options.credentials, 'same-origin');
  assert.equal(options.cache, url.pathname.endsWith('/manifest.json') ? 'no-cache' : 'force-cache');
  return new Response(await readFile(`${fixtureRoot}/${url.pathname.startsWith('/next/') ? 'next/' : ''}${url.pathname.split('/').at(-1)}`));
}
test('actual Go publication loads, verifies immutable hashes and can be reloaded', async () => {
  for (const language of Object.keys(catalogs)) {
    const loaded = await loadPublication('https://example.test/locales/', language, {fetch: publicationFetch, previousRevision: '6'});
    assert.equal(loaded.manifest.revision, '7');
    assert.deepEqual(loaded.catalog, catalogs[language]);
    assert.equal(typeof loaded.translate, 'function');
  }
  const loaded = await loadPublication('https://example.test/locales/', 'en', {fetch: publicationFetch});
  let c = loaded.translate;
  assert.equal(c('common.items', {Name: 'Reloaded', Count: 2}, 2), '2 items for Reloaded');
  const next = await loadPublication('https://example.test/next/', 'en', {fetch: publicationFetch, previousRevision: loaded.manifest.revision});
  assert.notEqual(next.manifest.catalogs.en.file, loaded.manifest.catalogs.en.file);
  c = next.translate;
  assert.equal(c('common.literal', {Name: 'Ada'}), 'Updated 🐈 Ada');
  await assert.rejects(loadPublication('https://example.test/locales/', 'en', {fetch: publicationFetch, previousRevision: next.manifest.revision}));
  assert.equal(c('common.literal', {Name: 'Ada'}), 'Updated 🐈 Ada');
});

test('language selector receives the published tags and default', async () => {
  const base = 'https://example.test/locales/';
  const result = await loadPublication(base, (tags, defaultTag) => {
    assert.deepEqual([...tags].sort(), Object.keys(catalogs).sort());
    assert.equal(defaultTag, nativeManifest.default_language);
    return 'de';
  }, {fetch: publicationFetch});
  assert.deepEqual(result.catalog, catalogs.de);
  await assert.rejects(loadPublication(base, () => 'unpublished', {fetch: publicationFetch}), LocaleError);
});

test('browser loader rejects regressed, malformed, oversized or tampered publications', async () => {
  const rejects = async (fetch, options = {}, base = 'https://example.test/locales/', language = 'en') => {
    await assert.rejects(loadPublication(base, language, {fetch, ...options}));
  };
  for (const base of ['file:///tmp/', 'https://example.test/locales', 'https://example.test/locales/?x=1', 'https://example.test/locales/#x']) {
    await rejects(publicationFetch, {}, base);
  }
  await rejects(publicationFetch, {previousRevision: '8'});
  await rejects(publicationFetch, {}, undefined, 'unknown');
  for (const change of [
    m => {m.format = 'unknown';}, m => {m.revision = '01';}, m => {m.revision = '18446744073709551616';},
    m => {m.catalogs = [];}, m => {m.default_language = 'missing';}, m => {m.catalogs.en.file = '../escape.json';},
    m => {m.catalogs.en.sha256 = 'invalid';}, m => {m.catalogs.en.bytes = 0;}, m => {m.catalogs.en.bytes += 1;},
  ]) {
    const manifest = copy(nativeManifest);change(manifest);
    await rejects(async (url, options) => new URL(url).pathname.endsWith('manifest.json') ? Response.json(manifest) : publicationFetch(url, options));
  }
  await rejects(async () => new Response('failed', {status: 500}));
  await rejects(async () => new Response(null));
  await rejects(async () => new Response('x'.repeat(65537)));
  await rejects(async () => new Response(new Uint8Array([255])));
  await rejects(async (url, options) => new URL(url).pathname.endsWith('manifest.json') ? publicationFetch(url, options) : new Response('tampered'));
  const controller = new AbortController();controller.abort();
  await rejects(async (_, {signal}) => {signal.throwIfAborted();}, {signal: controller.signal});
  // Verify hashes BEFORE parsing; matching wrong revisions/languages still fail.
  for (const change of [c => {c.version = 6;}, c => {c.language = 'de';}, c => {c.version = 2 ** 53;}]) {
    const catalog = sample();change(catalog);const data = new TextEncoder().encode(JSON.stringify(catalog));
    const hash = [...new Uint8Array(await crypto.subtle.digest('SHA-256', data))].map(x => x.toString(16).padStart(2, '0')).join('');
    const manifest = copy(nativeManifest);manifest.catalogs.en = {file: `en.${hash}.json`, sha256: hash, bytes: data.length};
    await rejects(async url => new URL(url).pathname.endsWith('manifest.json') ? Response.json(manifest) : new Response(data));
  }
});

test('fallback provenance, enabled languages and malformed language lists reject safely', () => {
  for (const change of [
    c => {c.languages = null;}, c => {c.languages[0] = null;},
    c => {c.languages.push(copy(c.languages[0]));},
    c => {c.languages[0].enabled = false;},
    c => {c.languages[0].name = '';}, c => {c.languages[0].name = 'x'.repeat(257);},
    c => {c.languages[0].name = '\0';}, c => {c.languages[0].name = '\uD800';},
    c => {c.languages.forEach(l => {l.default = false;});},
    c => {c.languages[0].fallback = 'unavailable';},
    c => {c.languages[0].tag = 'EN';},
    c => {c.message_languages.extra = 'en';},
    c => {c.message_languages['common.literal'] = 'fr';},
    c => {c.languages[0].fallback = c.languages[1].tag; c.languages[1].fallback = c.languages[0].tag;},
  ]) {
    const catalog = sample(); change(catalog);
    exception(() => createTranslator(catalog));
  }
  // English fallback in Russian must select English 'one', not Russian 'many'.
  const catalog = copy(catalogs.ru);
  catalog.messages['common.incomplete'] = {one: 'one', other: 'other'};
  catalog.message_languages['common.incomplete'] = 'en';
  assert.equal(createTranslator(catalog)('common.incomplete', {}, 21), 'other');
  exception(() => createTranslator(sample())(null));
});

test('loader rejects mismatched language inventories and redirected HTTP responses', async () => {
  const request = async (url, options) => {
    assert.equal(options.redirect, 'error');
    return publicationFetch(url, options);
  };
  await loadPublication('https://example.test/locales/', 'en', {fetch: request});
  await assert.rejects(loadPublication('https://user:pass@example.test/locales/', 'en', {fetch: request}));
  for (const change of [
    m => {m.default_language = 'de';},
    m => {delete m.catalogs.ru;},
    m => {m.catalogs.de.file = '../escape';},
  ]) {
    const manifest = copy(nativeManifest); change(manifest);
    await assert.rejects(loadPublication('https://example.test/locales/', 'en', {
      fetch: async (url, options) => new URL(url).pathname.endsWith('manifest.json') ? Response.json(manifest) : request(url, options),
    }));
  }
});

test('browser-compatible module loads with no Node imports, UI runtime or DOM', async () => {
  const {SourceTextModule, createContext} = await import('node:vm');
  const source = await readFile(new URL('./locale.mjs', import.meta.url), 'utf8');
  const context = createContext({TextEncoder, TextDecoder, URL});
  const module = new SourceTextModule(source, {context});
  await module.link(() => {throw new Error('Core formatting must not import dependencies');});
  await module.evaluate();
  const t = module.namespace.createTranslator(sample());
  assert.equal(t('common.items', {Name: 'Browser', Count: 2}, 2), '2 items for Browser');
  assert.equal(context.document, undefined);
  assert.equal(context.process, undefined);
  assert.equal(module.dependencySpecifiers.length, 0);
});
