type Data = Record<string, number | string | boolean>
type Translate = (key: string, data?: Data, count?: number | string) => string
interface Language { tag: string; name: string; enabled: boolean; default: boolean; fallback?: string }
interface Catalog {
  format: string
  version: number
  language: string
  languages: Language[]
  messages: Record<string, Record<string, string>>
  message_languages: Record<string, string>
}
export class LocaleError extends Error {}
export function createTranslator(catalog: Catalog): Translate
export function loadPublication(base: URL | string, language: string | ((tags: string[], fallback: string) => string),
  options?: { fetch?: typeof fetch; signal?: AbortSignal; previousRevision?: string; crypto?: Crypto }
): Promise<{ catalog: Catalog; translate: Translate; manifest: { format: string; revision: string; default_language: string;
  catalogs: Record<string, { file: string; sha256: string; bytes: number }> } }>
