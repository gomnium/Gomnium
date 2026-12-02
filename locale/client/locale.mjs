// Gomnium catalogs are plain data; templates are formatted without code evaluation.
const categories = new Set(['zero', 'one', 'two', 'few', 'many', 'other']);
const placeholder = /\{\{\.([A-Za-z][A-Za-z0-9_]{0,63})\}\}/g;
const keyPattern = /^[a-z][a-z0-9_-]*(\.[a-z][a-z0-9_-]*)*$/;
const tagPattern = /^[A-Za-z0-9]+(-[A-Za-z0-9]+)*$/;
const invalidUnicode = /[\uD800-\uDFFF]/u;
const own = (value, key) => Object.hasOwn(value, key);
const encoder = new TextEncoder();
const maxText = 8192;
const maxCatalog = 128 * 1024 * 1024;
const maxManifest = 64 * 1024;

export class LocaleError extends Error {}
function requireValue(condition, message) {
  if (!condition) throw new LocaleError(message);
}
function object(value) {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}
function tag(value) {
  requireValue(typeof value === 'string' && value.length <= 64 && tagPattern.test(value), 'Invalid language');
  // Browser CLDR support is explicit. Private-use/unsupported tags fail instead
  // of silently adopting a host default language's plural rules.
  let supported = false;
  try { supported = Intl.getCanonicalLocales(value)[0] === value && Intl.PluralRules.supportedLocalesOf([value]).length === 1; } catch { /* malformed/private-use Intl tag */ }
  requireValue(supported, 'Unsupported CLDR language');
}
function forms(value) {
  requireValue(object(value) && typeof value.other === 'string' && value.other.length > 0, 'Invalid forms');
  let bytes = 0;
  for (const [category, text] of Object.entries(value)) {
    requireValue(categories.has(category) && typeof text === 'string', 'Invalid plural form');
    const literal = text.replace(placeholder, '');
    requireValue(!literal.includes('{{') && !literal.includes('}}') && !text.includes('\0') && !invalidUnicode.test(text), 'Unsafe template');
    bytes += encoder.encode(text).length;
  }
  requireValue(bytes <= maxText, 'Message too large');
}
function countCategory(language, count) {
  if (count === undefined || count === null) return 'other';
  if (typeof count === 'number') {
    requireValue(Number.isSafeInteger(count), 'Use a decimal string or a safe integer count');
    return new Intl.PluralRules(language).select(count);
  }
  requireValue(typeof count === 'string' && count.length <= 64 && /^-?(0|[1-9][0-9]*)(\.[0-9]{1,15})?$/.test(count), 'Unsupported decimal count');
  const magnitude = count.replace(/^-/, '');
  const fraction = (magnitude.split('.')[1] ?? '').length;
  const number = Number(magnitude);
  requireValue(Number.isSafeInteger(Math.trunc(number)) && number.toFixed(fraction) === magnitude, 'Count loses precision');
  return new Intl.PluralRules(language, {minimumFractionDigits: fraction, maximumFractionDigits: fraction}).select(number);
}
function validateData(data) {
  requireValue(object(data) && Object.keys(data).length <= 64, 'Invalid interpolation data');
  let bytes = 0;
  for (const [name, value] of Object.entries(data)) {
    requireValue(name.length <= 64 && (typeof value === 'string' || typeof value === 'boolean' || typeof value === 'number' && Number.isSafeInteger(value)), 'Use scalar strings, booleans or safe integers');
    if (typeof value === 'string') {
      requireValue(!invalidUnicode.test(value), 'Invalid Unicode');
      bytes += encoder.encode(value).length;
    }
  }
  requireValue(bytes <= maxText, 'Interpolation data too large');
}
function render(key, entry, language, data, count) {
  validateData(data);
  const category = countCategory(language, count);
  // Gomnium's engine returns an error for an absent selected category, even when
  // go-i18n also returns best-effort Other text. Preserve that fail-safe contract.
  requireValue(typeof entry[category] === 'string' && entry[category].length > 0, `Missing ${category} form for ${key}`);
  const output = entry[category].replace(placeholder, (_, name) => {
    requireValue(own(data, name), `Missing placeholder ${name}`);
    return String(data[name]);
  });
  requireValue(encoder.encode(output).length <= maxText * 4, 'Rendered message too large');
  return output;
}

// Validate and copy once. The returned function captures an immutable catalog.
// Count is separate from interpolation: t(key, data, count).
export function createTranslator(catalog) {
  requireValue(object(catalog) && catalog.format === 'gomnium.locale.v1', 'Unsupported catalog format');
  requireValue(Number.isSafeInteger(catalog.version) && catalog.version >= 0, 'Unsupported catalog revision');
  tag(catalog.language);
  requireValue(Array.isArray(catalog.languages) && catalog.languages.length > 0 && catalog.languages.length <= 64, 'Invalid languages');
  const languages = new Map();
  let defaults = 0;
  for (const language of catalog.languages) {
    requireValue(object(language), 'Invalid language definition');
    tag(language.tag);
    requireValue(!languages.has(language.tag) && language.enabled === true && typeof language.default === 'boolean' && typeof language.name === 'string' && language.name.length > 0 && encoder.encode(language.name).length <= 256 && !language.name.includes('\0') && !invalidUnicode.test(language.name), 'Invalid language definition');
    defaults += Number(language.default);
    languages.set(language.tag, language);
  }
  requireValue(defaults === 1 && languages.has(catalog.language), 'Invalid default or selected language');
  for (const language of languages.values()) {
    const seen = new Set([language.tag]);
    let fallback = language.fallback;
    while (fallback !== undefined && fallback !== '') {
      requireValue(languages.has(fallback) && !seen.has(fallback), 'Invalid fallback chain');
      seen.add(fallback);
      fallback = languages.get(fallback).fallback;
    }
  }
  requireValue(object(catalog.messages) && object(catalog.message_languages) && Object.keys(catalog.messages).length <= 10000, 'Invalid catalog');
  requireValue(Object.keys(catalog.messages).length === Object.keys(catalog.message_languages).length, 'Invalid message provenance');
  const messages = Object.create(null);
  for (const [key, value] of Object.entries(catalog.messages)) {
    requireValue(key.length <= 240 && keyPattern.test(key), 'Invalid message key');
    forms(value);
    requireValue(own(catalog.message_languages, key) && languages.has(catalog.message_languages[key]), 'Invalid message language');
    messages[key] = {forms: {...value}, language: catalog.message_languages[key]};
  }
  return function translate(key, data = {}, count = undefined) {
    requireValue(typeof key === 'string' && key.length <= 240 && keyPattern.test(key), 'Invalid message key');
    validateData(data);
    if (!own(messages, key)) return key;
    const entry = messages[key];
    return render(key, entry.forms, entry.language, data, count);
  };
}

async function bounded(response, limit) {
  requireValue(response.ok && response.body, 'Catalog request failed');
  const reader = response.body.getReader();
  const chunks = [];
  let size = 0;
  try {
    for (;;) {
      const {done, value} = await reader.read();
      if (done) break;
      size += value.byteLength;
      requireValue(size <= limit, 'Catalog response too large');
      chunks.push(value);
    }
  } finally { await reader.cancel(); }
  const bytes = new Uint8Array(size);
  let offset = 0;
  for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
  return bytes;
}
function parse(bytes) {
  try { return JSON.parse(new TextDecoder('utf-8', {fatal: true}).decode(bytes)); }
  catch { throw new LocaleError('Invalid catalog JSON or UTF-8'); }
}

// Revalidate the manifest on each explicit reload, then fetch an immutable hash
// file from the SAME configured base URL and verify its bytes before installation.
// No installed translator is changed here: applications swap only a complete result.
export async function loadPublication(base, language, {fetch: request = globalThis.fetch, signal, previousRevision, crypto = globalThis.crypto} = {}) {
  const url = new URL(base);
  requireValue(['https:', 'http:'].includes(url.protocol) && !url.username && !url.password && !url.search && !url.hash && url.pathname.endsWith('/'), 'Use a directory HTTP(S) URL');
  const manifest = parse(await bounded(await request(new URL('manifest.json', url), {cache: 'no-cache', credentials: 'same-origin', redirect: 'error', signal}), maxManifest));
  requireValue(object(manifest) && manifest.format === 'gomnium.locale.v1' && typeof manifest.revision === 'string' && /^(0|[1-9][0-9]{0,19})$/.test(manifest.revision) && BigInt(manifest.revision) <= 18446744073709551615n, 'Invalid manifest');
  requireValue(previousRevision === undefined || BigInt(manifest.revision) >= BigInt(previousRevision), 'Publication revision regressed');
  requireValue(object(manifest.catalogs) && Object.keys(manifest.catalogs).length > 0 && Object.keys(manifest.catalogs).length <= 64 && own(manifest.catalogs, manifest.default_language), 'Invalid manifest languages');
  for (const [language, entry] of Object.entries(manifest.catalogs)) {
    tag(language);
    requireValue(object(entry) && /^[a-f0-9]{64}$/.test(entry.sha256) && entry.file === `${language}.${entry.sha256}.json` && Number.isInteger(entry.bytes) && entry.bytes > 0 && entry.bytes <= maxCatalog, 'Invalid catalog filename');
  }
  if (typeof language === 'function') language = language(Object.keys(manifest.catalogs), manifest.default_language);
  requireValue(typeof language === 'string' && own(manifest.catalogs, language), 'Language unavailable');
  const entry = manifest.catalogs[language];
  const bytes = await bounded(await request(new URL(entry.file, url), {cache: 'force-cache', credentials: 'same-origin', redirect: 'error', signal}), entry.bytes);
  requireValue(bytes.length === entry.bytes, 'Catalog size mismatch');
  const hash = [...new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))].map(x => x.toString(16).padStart(2, '0')).join('');
  requireValue(hash === entry.sha256, 'Catalog hash mismatch');
  const catalog = parse(bytes);
  requireValue(object(catalog) && catalog.language === language && Number.isSafeInteger(catalog.version) && BigInt(catalog.version) === BigInt(manifest.revision), 'Catalog revision mismatch');
  const translate = createTranslator(catalog);
  requireValue(catalog.languages.length === Object.keys(manifest.catalogs).length && catalog.languages.every(l => own(manifest.catalogs, l.tag) && (!l.default || l.tag === manifest.default_language)), 'Catalog language list mismatch');
  return {manifest, catalog, translate};
}
