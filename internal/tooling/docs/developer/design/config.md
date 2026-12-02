# Config provider architecture

This decision supersedes the rejected direct-Koanf Config implementation. The
user explicitly requires the same provider extension pattern as Cache. Earlier
source and decision text were preserved outside the checkout before refactoring.

## Evidence and authority

- AGENTS.md §3 requires a public provider contract, typed factories, optional map
  decoders, module-scoped Registry and init/blank-import activation. §8 selects
  Koanf v2 with JSON/TOML; it does not make Koanf the Config contract itself.
- `cache/cache.go` supplies Provider/Register/MustRegister/Providers/New using the
  approved `registry.Registry[Provider]`. Registry stores factories, never live
  runtime instances. No Registry implementation change is needed.
- `legacy/gofer/config/config.go`, its tests, `config/viper/viper.go` and tests,
  and `legacy/gofer/docs/reference/go/config.md` explicitly demonstrate independent
  configuration implementations registered and activated by importing their package.
  This is the existing local documentation path for the requested legacy reference.
- Legacy HEAD/ref metadata identifies `99ed68644d97742315ca57194d5c90971df9c6ed`;
  working files were read. Git ownership checks prevent a revision-content diff,
  and checkout .git permissions prevent branch/status inspection. No Git settings
  or permissions are changed. Legacy sources remain read-only.

## Contract and implementation

| Decision | Evidence | Implementation / verification |
| --- | --- | --- |
| Public module contract | AGENTS §3; Cache.Provider; Gofer config.Interface | `config.Provider { Load(any) error }`; destinations are non-nil struct pointers; fresh candidates and failure atomicity |
| Factory registry | Approved Registry and Cache wrappers | `config.Register`, `MustRegister`, `Providers`, `New`; typed options and optional decoders; case-insensitive provider names |
| Built-in provider placement | Public providers must be importable | `config/koanf`: Name, Options, File, New and init MustRegister; private Koanf state and provider-owned tags/conversions |
| Common application policy | Separate provider options from policy | Optional `config.Load[T](Provider, func(T)error)` returns a fresh validated T. Invalid uses exported Go field paths, independent of tags |
| Extensibility | Framework's defining provider principle | Independent standard-JSON provider fixture, real cross-package blank imports, no implicit built-in import, explicit Registry instances, custom-provider example |
| Quality | AGENTS §§9–11 | Shared externally importable `config/configtest`, provider source/ownership tests, race/fuzz/coverage and generated docs/CI including each production package |

Config's production dependency direction is Config → Registry/standard library.
Koanf imports Config and its own pinned implementation libraries. Applications
import Config and whichever provider they choose; Config never imports Koanf.

Provider.Load validates destination shape before I/O and assigns only after a
successful fresh decode. Concurrent calls use distinct destinations and independent
mutable results. Providers define their own source options, supported types,
formats, tags, strictness and resource lifetimes. Third-party implementations are
not constrained by Koanf's schema. There is no universal manager or global Config
value. Typed Load isolates partial writes from faulty providers and optionally
runs application validation before returning; application code owns publication.

## Koanf implementation

New validates/snapshots options without reading sources. Typed and dynamic options
use the same constructor. Its registered decoder accepts defaults/files/env/env_prefix/
overrides, uses strict mapstructure decoding, and excludes function callbacks.
LookupEnv is a typed-options-only callback. Each Load creates fresh Koanf merge/
decode state and rereads the selected sources.

Precedence remains defaults < files in supplied order < environment <
explicit overrides. Maps merge recursively; lists replace, including empty lists;
scalar/map conflicts replace, followed by final schema decoding. False/zero/empty
values survive. JSON uses UseNumber; TOML uses the official parser; YAML uses a
single-document streaming decoder from the maintained library. Exact source
keys, supported schema/type checks, no weak conversions, overflow/secret safety,
explicit optional-file policy and callback-free import are retained in Koanf.
Null/nil values, unsupported objects and reserved key characters remain explicit
provider limitations. Its public README is the canonical full source contract.

## Intentional differences from Gofer

The framework's provider extensibility is retained. Factories replace live global
adapter registration; options belong to each implementation and instances are not
cached by provider name or filename. New/Load are distinct phases. Invalid pointer
shapes fail predictably, source reads/decodes are failure-atomic, and errors do not
expose raw secrets. Koanf replaces the old Viper implementation, with explicit
JSON/TOML/YAML and startup-only semantics. No unrelated service module is added.

The earlier no-provider design was an architectural error, not an accepted
framework direction. Future module work must preserve user-extensible provider
contracts where required by the approved design.

## Finalization decisions (2026-10-27)

The explicit Config finalization request authorizes these focused additions;
AGENTS' older baseline authorization and publication list describe the earlier
cleanup. Its provider, dependency, security and review rules still apply. YAML
is justified by this request and legacy compatibility, as required by §8.

| Requirement | Repository evidence | Implementation and verification |
| --- | --- | --- |
| Preserve providers | AGENTS §3; `cache/cache.go`, `registry/registry.go`, `config/config.go` | Keep Provider/Register/MustRegister/New/Load and existing blank-import/contract tests unchanged in shape; no Registry or Cache changes |
| YAML | AGENTS §8; `config/koanf/data.go` parser boundary | Maintained `go.yaml.in/yaml/v3` already pinned transitively. Koanf's official YAML adapter v1.1.1 uses this library but Unmarshal ignores trailing documents; use Decoder directly for one mapping document and no silently ignored content. Strict normalization, redacted errors; mixed-format precedence and malformed/type tests |
| Types | Existing `schema`, `strictHook`, strict Mapstructure decoder | Preserve primitives/durations; add text decoding into fresh values and RFC3339 time.Time, including pointers and collections; no weak file conversions or arbitrary UnmarshalMapstructure |
| Validation | `config.Load` sanitizes validator diagnostics; `config.Invalid` | Add optional whitelisted reason code; retain only known exported Go field paths, no dynamic map keys or validator causes |
| Environment | Existing exact `Env` bindings and `LookupEnv` | Optional `EnvPrefix`, derived only from known struct paths. Uppercase segments, `__` nesting, single underscores retained. Whole maps/slices use JSON; no discovery of dynamic keys. Reject normalized collisions before I/O. Explicit mappings suppress overlapping automatic bindings, including when absent |
| Null | Koanf maps v0.1.2 `Merge` replaces maps/scalars with nil; Mapstructure v2.5.0 `decode` zeroes any nil target before hooks | Retain null/nil rejection in every source/container. DecodeNil synthesizes scalar zero inputs, losing null identity; nullable support needs a separate presence-aware boundary, beyond this focused change. Missing pointers stay nil; defaults are not cleared by null |
| Documentation/quality | AGENTS §§9–11; existing allowlisted Config pages and CI | Canonical module/provider READMEs and compile-checked examples; synchronize existing URLs; tests, race, vet, fuzz, separate production-package coverage above 90%, strict build/site/preview |

No startup consumer exists or is introduced. Each load still snapshots source
values into a fresh candidate; validation and publication remain application-owned.
No caching, watcher, global configuration or additional source layering engine is
needed. Legacy source/reference paths and inspected revision remain those above.

## Review corrections (2026-10-28)

JSON now rejects duplicate decoded object keys at every depth, matching the
existing YAML/TOML file policy. The standard JSON token stream checks uniqueness
before ordinary decoding discards definitions; UseNumber, case-sensitive keys,
scope-local keys and later-file precedence remain intact. JSON environment
objects follow the same rule. Errors remain redacted and loads transactional.
This deliberately replaces JSON's earlier last-value behavior within one object.

Permission integration tests probe the restricted file with os.ReadFile before
asserting fs.ErrPermission. Only a named permission subtest skips when denial
cannot be reproduced (including privileged readers); missing-file, directory,
normal-file and other read tests still run. No production reader hook is added.

## Explicit self-validation (2026-10-28)

The optional `config.Validator { Validate() error }` capability belongs to
application configuration types. `config.Validate(Validator) error` validates an
existing struct or non-nil struct pointer, redacting diagnostics through the same
helper as typed Load. Invalid roots return ErrInvalidType before method calls.
No provider dependency, configuration singleton or validation framework is added.

Load's callback contract remains unchanged: nil omits validation even for a
self-validating type. Pass `AppConfig.Validate` explicitly for a value receiver,
or a callback addressing its candidate for a pointer receiver. Typed Load still
returns zero T on failure. Standalone validation does not copy/restore values;
methods must avoid mutations/publication and callers own synchronization.
Both paths handle typed-nil *config.Error validator returns without panicking,
discard arbitrary messages/causes, and retain only safe Go field paths/reasons.
