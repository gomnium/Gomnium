# Config

`github.com/gomnium/gomnium/config` defines a configuration **Provider** contract
and registers typed provider factories through [Registry](../registry/README.md).
[Koanf](koanf/README.md) is the built-in provider. Applications and third-party
packages can add other implementations without changing Config.

## Quick start

```go
package main

import (
    "fmt"
    "time"

    "github.com/gomnium/gomnium/config"
    "github.com/gomnium/gomnium/config/koanf"
)

type App struct {
    Name string `koanf:"name"`
    Service struct {
        Port int `koanf:"port"`
        Timeout time.Duration `koanf:"timeout"`
    } `koanf:"service"`
}

func main() {
    provider, err := config.New(koanf.Name, koanf.Options{
        Defaults: map[string]any{
            "name": "demo",
            "service": map[string]any{"port": 8080, "timeout": time.Second},
        },
    })
    if err != nil { fmt.Println(err); return }

    var cfg App
    if err := provider.Load(&cfg); err != nil { fmt.Println(err); return }
    fmt.Println(cfg.Name, cfg.Service.Port, cfg.Service.Timeout)
}
```

This prints `demo 8080 1s`. A normal Koanf import registers its factory through
`init()` and exposes its typed Options. Config itself imports no implementation.
See the [compile-checked examples](example_test.go) and provider's own reference
for source precedence, formats, tags and conversions.

## Provider

```go
type Provider interface {
    Load(destination any) error
}
```

Load takes a non-nil pointer to a struct. Nil interfaces, typed-nil pointers,
non-pointers and pointers to other kinds return `ErrInvalidType` before source
I/O. Providers decode into a fresh temporary value and assign only on success.
Failure leaves the destination unchanged; success clears stale fields absent
from the new configuration. Separate calls return independent maps/slices.

Load must support concurrent use with **distinct destinations**. Applications
synchronize access to a shared destination and publication to readers. Providers
own their configuration formats, tags, types, source policy and cleanup contract.
Config does not impose Koanf's schema or dependencies on another implementation.
Diagnostics must omit secrets and support `errors.Is`.

## New

`New(name string, providerOptions any) (Provider, error)` resolves a factory and
constructs an independent provider each time. The factory receives its own typed
Options or the result of its registered map decoder. Untyped nil is rejected;
use the provider's zero Options or its documented dynamic map form.

Names follow Registry's case-insensitive ASCII convention. No live instances or
configuration values are cached. Factory registration does not read files,
inspect environment variables, start workers or open connections.

Koanf validates/snapshots options in New and reads selected sources in Load.
Other providers document their own construction/resource behavior. There is no
mandatory Close method: Koanf retains no open handles; a provider with resources
must document their ownership and expose an appropriate cleanup capability.

For direct typed construction, bypass name lookup:

```go
provider, err := koanf.New(koanf.Options{})
if err != nil { return err }
var cfg App
if err := provider.Load(&cfg); err != nil { return err }
```

## Load

`Load[T](provider Provider, validate func(T) error) (T, error)` is an optional typed
convenience. It works with any registered or directly constructed Provider. T must
be a struct. It loads a fresh T and optionally validates it before returning.
Failure returns zero T, including when a faulty provider partially mutates its
temporary destination. Provider errors retain their identity unchanged.

```go
cfg, err := config.Load[App](provider, func(v App) error {
    if v.Service.Port < 1 || v.Service.Port > 65535 {
        return config.InvalidCode("Service.Port", "out_of_range")
    }
    return nil
})
if err != nil { return err }
// Publish cfg only after success; the application owns synchronization.
```

Pass nil to omit application validation, even when T has a Validate method.
`Invalid(field string)` accepts an
exported **Go field path**, independent of provider tags: `Service.Port`, even
when Koanf's source key is `service.port`. Load retains a known Go field/parent
and discards arbitrary validator messages/causes to protect secrets. Required
fields and domain rules belong to the application. Validator side effects cannot
be rolled back; validators must not publish the candidate themselves.

`InvalidCode(field, code string)` optionally supplies a machine-readable reason:
`required`, `invalid_format`, `out_of_range` or `invalid_value`. Unknown codes are
omitted. Use `errors.As` to read `*config.Error.Field` and `.Code`; the error still
matches `ErrValidation`. Load sanitizes both fields even for manually constructed
or wrapped errors. `Invalid` retains its existing behavior with an empty Code.
Dynamic map keys and list indexes are never reported; only their known parent is
retained. Never pass values as field paths or reason codes.

There is no automatic reload, global configuration or SetDefault/Default API.
Provider discovery and application configuration values have separate lifetimes.

## Validate

`Validate(value Validator) error` explicitly validates an existing configuration.
Applications can make their configuration type reusable across modules by
implementing the optional capability:

```go
type Validator interface {
    Validate() error
}

// App is the application-owned struct from the quick start.
func (c App) Validate() error {
    if c.Service.Port <= 0 || c.Service.Port > 65535 {
        return config.InvalidCode("Service.Port", "out_of_range")
    }
    return nil
}
```

Call it explicitly for an existing value:

```go
if err := config.Validate(cfg); err != nil { return err }
```

The helper accepts a struct or a non-nil pointer to a struct implementing
Validator. For a pointer-receiver method, pass `&cfg`. Nil, typed-nil and
non-struct roots return `ErrInvalidType` before invoking the method. Successful
validation returns nil; failures match `ErrValidation` and retain only known
exported Go field paths and whitelisted InvalidCode reasons. Arbitrary messages,
causes and dynamic map keys are redacted exactly as in Load.

Neither typed Load nor the built-in provider calls Validate methods automatically.
Opt in during loading by passing a method expression as the existing callback:

```go
cfg, err := config.Load[App](provider, App.Validate)
if err != nil { return err }
```

A pointer-only method can use `func(v App) error { return (&v).Validate() }` as the
callback. Existing function callbacks remain supported. See the
[compile-checked Validate and Validator examples](example_test.go).

Standalone Validate reads no sources, copies no configuration and publishes no
value. Methods should inspect without mutating or publishing the configuration;
side effects cannot be rolled back. The application owns synchronization when
validation runs alongside configuration changes.

## Providers and blank imports

`Providers() []string` returns a sorted independent snapshot of canonical names.
A provider can be activated without referencing its Go types:

```go
import (
    "github.com/gomnium/gomnium/config"
    _ "github.com/gomnium/gomnium/config/koanf"
)

// In a function:
provider, err := config.New("koanf", map[string]any{
    "files": []any{map[string]any{"path": "app.toml"}},
})
if err != nil { return err }
```

The blank import registers a factory, not an instance. Importing Config alone
registers no providers. Koanf's [Options table](koanf/README.md#options) documents
its dynamic keys and validation. Normal imports work too, as with Cache.

## Register and MustRegister

Implement Provider in a public package, define your own Options and typed New,
then register the factory:

```go
// In package yourprovider, importing config:
func init() {
    config.MustRegister("acme-config", New, decodeOptions)
}

// func New(Options) (config.Provider, error)
// func decodeOptions(map[string]any) (Options, error)
```

`Register[O](name, factory, decode) error` uses the approved Registry. Pass nil for
`decode` for typed-only options. `MustRegister` panics on invalid initialization
registration. Duplicate names are rejected, including names differing only by
case. Neither registration function invokes the constructor.

Put validation required by both typed and dynamic options in New. Snapshot mutable
options, clean up partial construction, and return a usable non-nil Provider.
Factories/decoders must support concurrent use. Registered factories return
exactly `(config.Provider, error)`; use a typed closure to adapt a constructor
returning a concrete pointer. Never return an instance alongside
an error; Registry discards it. The direction is application → provider → Config
→ Registry. Config never imports third-party providers or their options.

The [Register example](example_test.go) includes an independent implementation
using the standard JSON decoder. Provider authors may also use an explicit
`registry.New[config.Provider]()` and pass its constructed providers to
`config.Load`; no additional global registry API is required.

## Reusable provider tests

`github.com/gomnium/gomnium/config/configtest` is publicly importable test support:

```go
func TestContract(t *testing.T) {
    configtest.Run(t, func(t *testing.T) config.Provider {
        p, err := New(Options{Defaults: configtest.Data()})
        if err != nil { t.Fatal(err) }
        return p
    })
}
```

Adapt the factory to configure its source with the returned data's Go field names.
The suite checks destination validation, fresh results, failure atomicity,
reference ownership and concurrent loading. Factories arrange resource cleanup
with `t.Cleanup`. Add provider-specific tests for source behavior and errors.
The suite runs against Koanf and an independent JSON fixture in separate packages;
real blank-import consumers test registration, and a separate consumer verifies
Config alone has no implicit built-in registration.

## Errors

| Error | Meaning |
| --- | --- |
| `ErrInvalidProvider` | Constructor returned nil/typed nil, or typed Load received one. |
| `ErrInvalidType` | Invalid root/destination shape or a provider's unsupported schema. |
| `ErrInvalidOptions` | Provider option validation failed. |
| `ErrRead`, `ErrParse`, `ErrDecode` | Common source/decode classifications used by providers. |
| `ErrValidation` | Typed Load's application validator rejected a candidate. |
| Registry sentinels | Invalid/unknown name, duplicate registration, nil factory or incompatible/dynamically decoded options. |

Use `errors.Is`. Third-party providers can wrap these sentinels or return their
own documented errors. `*config.Error` supplies Kind, Source, Field and optional
validation Code without
raw values; providers may use it for consistent diagnostics. New preserves
Registry/constructor errors; typed Load preserves provider errors. Arbitrary
application validator errors are intentionally redacted by both Load and Validate.
Koanf's error details
and source-key paths are documented in its own reference.

## Migration from Gofer

Gofer's useful public provider interface, provider-owned options and import-based
registration remain. Gomnium registers **typed factories**, not live adapters;
New constructs independent providers rather than a global cached instance.
Provider.Load accepts a validated destination and owns atomic decode. Optional
typed Load adds application validation before returning a value. There is no
universal file format or tag convention imposed on third-party providers.

Koanf replaces the historical Viper implementation. See its reference for the
intentional JSON/TOML/YAML, environment, strictness and startup-only behavior changes.
