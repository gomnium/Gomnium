# Koanf Config Provider

`github.com/gomnium/gomnium/config/koanf` implements the public
[Config Provider](../README.md#provider) using Koanf v2. Importing it calls
`config.MustRegister(Name, New, decodeOptions)`; registration reads no sources.
The registration name is `koanf.Name` (`"koanf"`).

## Quick start

```go
import (
    "github.com/gomnium/gomnium/config"
    "github.com/gomnium/gomnium/config/koanf"
)

// In a function, with an application-owned struct App:
provider, err := config.New(koanf.Name, koanf.Options{
    Files: []koanf.File{{Path: "app.toml"}},
    Env: map[string]string{"GOMNIUM_SERVICE__PORT": "service.port"},
})
if err != nil { return err }
var cfg App
if err := provider.Load(&cfg); err != nil { return err }
```

The [complete Config quick start](../README.md#quick-start) supplies App and a
runnable main. [Provider examples](example_test.go) load the matching
[JSON](examples/app.json), [TOML](examples/app.toml) and [YAML](examples/app.yaml) samples.

## New

`New(Options) (config.Provider, error)` constructs an independent provider directly.
`config.New(Name, options)` resolves the same factory from Config's Registry.
New validates source options and snapshots Defaults, Overrides, Files and Env;
subsequent caller changes do not reconfigure the instance. It reads no files or
environment values and owns no open handles/workers. No Close is required.
LookupEnv is retained as an application callback and must be concurrency safe.

## Load

`provider.Load(destination any) error` accepts a non-nil pointer to a supported
struct. It starts fresh on every call, reads the selected files and environment,
merges sources, strictly decodes into a temporary candidate and assigns only on
success. Failed loads leave even existing maps/pointers unchanged. Successful
loads clear stale destination fields. Independent results do not share mutable
data. Concurrent calls with distinct destinations are supported.

For typed results and application validation, use
`config.Load[App](provider, validate)` instead. Validation uses Go field names such as `Service.Port`,
independent of the Koanf source tag `service.port`.

## Options

| Field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| `Defaults` | `map[string]any` | Empty | Application defaults as nested data; never zero-value inference. |
| `Files` | `[]koanf.File` | None | Exact files in precedence order; each must use JSON, TOML or YAML. |
| `Env` | `map[string]string` | None | Exact environment variable name → dotted configuration path. Duplicate or overlapping targets, invalid names/paths and unknown closed-schema targets fail before environment reads. Source shape and binding syntax/collisions are validated by New; schema targets are validated by Load. |
| `EnvPrefix` | `string` | Empty (disabled) | Opt-in schema-derived variables, e.g. `"GOMNIUM"`. A trailing underscore is added if missing. Uppercase segments with `__` nesting; explicit Env mappings suppress overlapping automatic paths. Normalization collisions fail before source I/O. NUL and `=` are invalid. |
| `LookupEnv` | `func(string) (string, bool)` | `os.LookupEnv` | Optional explicit environment view. Return false only for absence; no process environment mutation. |
| `Overrides` | `map[string]any` | Empty | Explicit highest-priority values as nested data. No flag parsing is implied. |

Zero Options constructs a provider with no sources. Load decodes a fresh struct.
Required values, ranges and cross-field constraints belong in the application
validator passed to config.Load, after provider decoding. Defaults have
the same data shape as files. There are no `default` struct tags or automatic
application defaults.

## Sources and precedence

```text
defaults < files in supplied order < environment < overrides
```

Later values win. Nested maps merge recursively. Lists replace earlier lists,
including explicit empty lists. Scalars and maps replace conflicting earlier
values; the final merged result must satisfy the schema. Empty maps merge without
clearing earlier members. `false`, `0`, `""` and `[]` are explicit values; defaults
are not reapplied afterward.

Files must parse even if later overridden. Every source must contain supported
key/value shapes. Only the final merged values undergo full schema decoding, so
an overwritten lower-priority value need not have the final field's type.
Mapped environment values are converted before merging; JSON objects participate
in recursive merging. Invalid environment conversions fail even when Overrides
would later replace them.

Defaults/Overrides use nested maps, such as:

```go
Overrides: map[string]any{
    "service": map[string]any{"port": 9000},
}
```

Configuration keys and tags are case-sensitive. Delimiter is fixed at `.`;
empty keys and literal `.`, `[`, `]`, `,` in keys are unsupported and not escaped.
Use nested maps instead of dotted keys in Defaults/Overrides. Environment target
paths use dots between those same segments; array-index paths are not supported.
Input nesting is bounded at 64 levels, also rejecting cyclic source maps/slices.

JSON/YAML null and nil values inside source containers are rejected, including
null elements in open maps and lists. Null cannot clear a default or nested
pointer; it fails even if a later layer would override it. Omit optional
values or use their explicit zero/empty representation. An omitted pointer field
can remain nil. A nil top-level Defaults/Overrides means no source; it is not an
explicit null value. Nil slices/maps supplied as values are rejected; use
non-nil empty slices/maps when intended.

## File

| Field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| `Path` | `string` | Required | Exact path, absolute or relative to the caller's working directory. No scanning, globbing, home expansion or automatic .env loading. |
| `Format` | `string` | Filename extension | `json`, `toml`, `yaml` or `yml`, case-insensitive. `yml` normalizes to `yaml`. An explicit format supports extensionless or differently named files. |
| `Optional` | `bool` | `false` | Ignore only `fs.ErrNotExist`. Malformed, permission-denied and other I/O failures remain errors. |
| `MaxBytes` | `int64` | `0` (unlimited) | Maximum file size in bytes. Negative limits are invalid. Oversized files return `config.ErrRead` before parsing. |

```go
Files: []koanf.File{
    {Path: "app.toml"},
    {Path: "app.yaml"},
    {Path: "app.local.json", Optional: true},
}
```

See the matching [JSON](examples/app.json), [TOML](examples/app.toml) and
[YAML](examples/app.yaml) samples. Mixed formats can be layered in any order.
JSON must contain one object with no trailing document. Numbers use
encoding/json's exact `json.Number` representation until typed conversion;
large integers are not routed through float64. Duplicate keys in a JSON object
are rejected at every depth, including objects in arrays and open maps. Escaped
spellings of the same decoded key are duplicates; key comparison is case-sensitive.
This deliberately replaces the previous last-value behavior. Remove duplicates
within each file; putting a key in a later file still overrides the earlier file
through the documented source precedence. TOML parsing uses Koanf's official
`parsers/toml/v2` package; TOML duplicate definitions are errors. YAML uses the
maintained Go YAML v3 decoder and requires exactly one non-null mapping document.
Duplicate YAML keys, extra documents and non-string map keys are rejected. YAML
parser scalar rules apply (`yes`/`no` remain strings); quote text that resembles a
number, boolean or timestamp when a string field is intended. Malformed files
never return their raw contents or parser diagnostics.

Native YAML timestamps (including unquoted date-only scalars at midnight UTC)
and TOML offset datetimes decode as `time.Time`. Quoted timestamps remain strings
and must use RFC3339 for a time.Time field; quoted date-only strings fail.

Supported data comprises booleans, strings, finite numbers, durations supplied
through Go defaults, native `time.Time` timestamps, string-keyed maps and slices.
Arbitrary Go objects, functions, channels, arrays and pointers supplied as source
values are not accepted. TOML local date/time objects without a timezone are
unsupported; use an RFC3339 string or an offset datetime for `time.Time`.
No INI or Viper configuration loader is added.

## Environment

Environment loading is opt-in; explicit mappings remain the default. The documented
application convention is `GOMNIUM_` with `__` for nesting; single underscores
remain part of a field name:

```go
Env: map[string]string{
    "GOMNIUM_SERVICE__PORT": "service.port",
    "GOMNIUM_DATABASE__MAX_OPEN_CONNS": "database.max_open_conns",
}
```

These are examples of application-owned field paths; no Database service is
provided. Use only mappings present in your own schema. The reusable loader
accepts other prefixes through the explicit variable names. Explicit mappings do
not normalize names. Unmapped variables, including unknown GOMNIUM_ variables,
are ignored. Two explicit variables cannot target
the same path or ancestor/descendant paths, even if neither is currently set.
Lookup order is sorted by exact variable name.

An existing empty value is preserved for strings and rejected for numeric,
boolean, duration and composite fields. It never means unset. All environment
values begin as strings and convert against their target schema:

| Field type | Environment representation |
| --- | --- |
| String | Exact text, including empty text; no trimming. |
| Bool | Exactly `true` or `false`. |
| Signed/unsigned integer | Base-10 integer within the destination type's bounds. No decimal fractions, exponents or unit guessing. |
| Float32/64 | Finite, range-checked number; normal floating-point rounding applies. |
| `time.Duration` | `time.ParseDuration` syntax, such as `500ms` or `2m`. |
| `time.Time` | RFC3339 text, including optional fractional seconds and a required timezone. |
| `encoding.TextUnmarshaler` | Exact text passed to a fresh value's UnmarshalText; hook errors are redacted. |
| Slice/map/struct | Explicit JSON array/object, such as `["one","two"]`; never comma/space splitting. Normal typed decode and unknown-field checks still apply. |
| Entry in `map[string]any` | Exact string when mapped individually; use a JSON object mapping for structured open data. |

JSON objects supplied through environment mappings also reject duplicate keys,
including nested ones, with `ErrDecode`; file duplicates return `ErrParse`.
Both errors omit raw keys/values and leave the destination unchanged.

Pointers use their underlying field type. Lists are set as a whole; individual
array/slice-index mappings are not supported. An environment mapping to a typed
map entry can select its nested struct fields. Application callbacks must not
assume all process variables were read atomically. To load an already captured
environment view, supply a read-only LookupEnv closure.

### EnvPrefix

```go
EnvPrefix: "GOMNIUM",
// GOMNIUM_SERVER__PORT -> server.port
// GOMNIUM_DATABASE__MAX_OPEN_CONNS -> database.max_open_conns
```

This optional mode derives names from exported destination fields and their
`koanf` tags; it never enumerates the process environment. Single underscores
remain part of a segment. `GOMNIUM_SERVER_PORT` addresses a flat `server_port`
field, not nested `server.port`. Unknown prefixed variables are ignored and never
looked up. Keys/tags retain their case; only automatic variable names uppercase
their segments. Untagged Go names follow the same rule.

Automatic segments must contain only ASCII letters, digits and single underscores;
embedded `__` is rejected. Case-normalized or concatenated-name collisions return
`ErrInvalidOptions` before file or environment reads. Use explicit mappings without
EnvPrefix for schemas outside these rules.

Ordinary structs expand to their known leaves. Map entries already declared in
defaults or files also get automatic leaf bindings. For example, an existing
`database.connections.people.options.url` accepts
`GOMNIUM_DATABASE__CONNECTIONS__PEOPLE__OPTIONS__URL`. Untyped leaf overrides are
strings, like explicit bindings to `map[string]any`. A supplied whole-map JSON
override takes precedence over its automatic leaf bindings. Slices and arrays
still take whole JSON values. Unknown aliases and list indices are not inferred.
Time/text-unmarshaled fields bind as scalar text. Recursive branches stop at the
first repeated type and require explicit mappings for deeper fields.

An explicit Env path suppresses overlapping automatic paths, including ancestor
and descendant paths, even if its variable is absent. Thus an explicit mapping
of `server` disables automatic `server.port`/`server.host`; an explicit map-entry
binding disables the automatic whole-map binding. Conflicting variable names for
different remaining paths are errors. Lookup order is sorted. Explicit Overrides
still have the highest priority.

## Tags and strict decoding

Use `koanf:"field_name"`. An untagged field uses its exact exported Go name;
`koanf:"-"` ignores it. Unexported fields are not loaded. Duplicate resolved names
fail. Tag options such as squash/remain and automatic UnmarshalMapstructure methods
are deliberately unsupported. These are Koanf provider rules; another Config
provider can choose different types, tags and decoding semantics.

Supported schema fields are strings, bools, signed/unsigned integers (excluding
uintptr), finite floats, time.Duration, time.Time, nested structs, pointers, slices and
string-keyed maps of supported types. Recursive structs are supported for finite
input. Pointer-only cycles, arrays, funcs, channels, complex numbers and bare
interface fields are unsupported. `map[string]any` is an explicit open extension
point; typed struct values inside other maps remain closed schemas.

Named primitives preserve their type with the same range and conversion rules.
Fields whose value type's pointer implements `encoding.TextUnmarshaler` accept
strings; opaque structs may use private internal state. This also supports
`time.Time` through its RFC3339 text contract. New values are created for decoding,
including pointers and collection elements. Application UnmarshalText methods
must be deterministic, safe for concurrent independent receivers and avoid
publishing mutable shared state. Mapped text is validated before merge and may
be decoded again after merge; no invocation-count guarantee is made. Arbitrary
Mapstructure unmarshaler methods remain disabled. Unsupported underlying kinds
(arrays/functions/channels/complex numbers) do not become supported by adding a
text method. Supply custom types as strings in Defaults/Overrides, not arbitrary
Go object instances; native time.Time values are the immutable exception.

Unknown keys fail at every closed struct level, including structs in lists/maps.
Errors identify a safe schema field or parent where available; dynamic map keys
and raw parser/decoder diagnostics are not exposed. An unknown root key may have
no field path. Whole merged-source errors do not retain per-key source provenance.

Strings in files/defaults/overrides do not become numbers or booleans. Integer
conversions check bounds and reject floating input rather than truncating it.
Numeric input does not become text. Duration strings and text-unmarshaling fields
are explicitly supported; other weak string conversions are disabled.
Go `time.Duration` defaults are accepted, while plain integer nanosecond counts
are not inferred. Missing values stay zero/nil until application validation.

Open map values retain source numeric types: JSON uses json.Number, TOML/YAML use
their parser's types, and Go maps retain supported native scalar types. They are
not promised to be interchangeable without an application-owned conversion.


## Recovery with a subset of fields

To load only `state_dir` during recovery, construct a dedicated provider with
`AllowUnknownFields: true` and decode into a struct containing just that field.
Set `MaxBytes: 1 << 20` on the file to enforce a 1 MiB limit. The full document
must parse. Unselected top-level file fields are skipped before their values
are validated. Selected fields still undergo the usual validation and decoding.
Normal startup can use the same file limit with `AllowUnknownFields` left at its
default of `false` and decode into the full settings struct.

## Dynamic options and blank imports

The registry's optional decoder accepts exactly these snake_case keys:
`defaults`, `files`, `env`, `env_prefix`, `overrides`, `allow_unknown_fields`.
Defaults/Overrides are nested data maps. Files is a list of objects containing
`path` and optionally `format`, `optional` and `max_bytes`. Env maps exact
variable names to target paths. No weak type coercion
is applied to options. Unknown fields, wrong types and malformed nested file
objects fail. Typed options go through the same New validation.

```go
import _ "github.com/gomnium/gomnium/config/koanf"

// In a function also importing config:
provider, err := config.New("koanf", map[string]any{
    "defaults": map[string]any{"name": "demo"},
    "files": []any{map[string]any{"path": "app.toml", "optional": true}},
})
if err != nil { return err }
```

Empty or typed-nil maps use zero Options. Untyped nil is rejected by Registry.
LookupEnv callbacks are available through typed Options only. Dynamic options
cannot supply arbitrary functions. This decoder is registered with Registry;
Config contains no Koanf-specific option assertions.

## Errors and limits

Use `errors.Is` with Config's sentinels and Registry's selection/decoding errors.
`*config.Error` reports the source stage, file index and safe schema field/parent
where available. New reports source-option failures; Load reports destination,
I/O, parsing and schema failures. Missing/permission-denied reads also match
`fs.ErrNotExist`/`fs.ErrPermission` without retaining file paths. Parser/decoder
errors and source values are not exposed. Koanf errors use provider key paths;
application validation in config.Load uses exported Go field paths.

Koanf owns no shared configuration value, raw mutable public Koanf handle,
watcher, remote store or global default. Each Load rereads sources, but it does
not coordinate concurrent external changes into a cross-source atomic snapshot.
Publish only a successful result and coordinate active application readers yourself.

## Provider registration and extension

```go
func init() {
    config.MustRegister(Name, New, decodeOptions)
}
```

Applications can wrap this provider through composition or implement Config.Provider
independently in another public package. They register their own typed factory
and optional decoder through the same Config registration API. The
[provider contract and custom-provider instructions](../README.md#register-and-mustregister)
explain the common boundary; source formats, tags and schema rules belong here.

## Migration from Gofer's Viper provider

The local Gofer source and original config reference were inspected. Useful
file/env loading and typed destination behavior remain, with typed factory options,
explicit precedence, strict conversions and independent per-load candidates.
JSON/TOML/YAML replace the adapter's larger format set; explicit mappings and
opt-in schema-derived names replace weak automatic environment guessing. New snapshots options rather than caching a live
Viper adapter by filename. Load is startup-only; automatic watcher mutation is
not implemented. Failures return secret-safe errors without partial publication.

## Dependency choices

Koanf core v2.4.1, confmap v1.0.1, toml/v2 v2.2.2 and mapstructure/v2 v2.5.0 are
pinned independently. Go YAML v3.0.5 (`go.yaml.in/yaml/v3`) was already in the
dependency graph and is now a direct dependency. Its Decoder enforces the
single-document rule; Koanf's YAML adapter v1.1.1 uses the same library but its
Unmarshal entry point would ignore subsequent documents. JSON uses encoding/json with UseNumber because the optional
Koanf JSON parser would route integers through float64. Mapstructure is an
independent decoder; the Viper configuration library is not used. Core Config
itself depends only on the standard library and Gomnium Registry.
