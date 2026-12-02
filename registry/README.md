# Registry

`github.com/gomnium/gomnium/registry` stores named provider factories for one
module at a time. It uses only the standard library and supports independent
providers, typed constructor options, optional map decoding, and import-based
registration. It does not store running instances or resolve dependencies.

## Usage

Import Registry in the module that owns the provider interface:

```go
import "github.com/gomnium/gomnium/registry"
```

The snippets below use the `Greeter` interface, `GreetingOptions`, and
`newGreeting` constructor from the [runnable examples](example_test.go).
They stand in for a module interface and one provider's implementation. The
constructor accepts `GreetingOptions` and returns `(Greeter, error)`.

### New

`New[P]()` returns an empty, independent registry for provider type `P`:

```go
providers := registry.New[Greeter]()
```

The zero value is also ready to use: declare `var r registry.Registry[Greeter]`
and pass `&r` to registration functions. Registry pointers must be non-nil. Do not
copy a registry after first use.

### Register

Register a constructor by name. Registration stores the constructor without
invoking it. Pass `nil` as the last argument when no dynamic decoder is needed.

```go
err := registry.Register(providers, "greeting", newGreeting, nil)
if err != nil {
	panic(err)
}
```

Invalid names, nil factories, and duplicate registrations return errors. An
existing registration cannot be replaced or removed.

Provider registration and lookup names are case-insensitive ASCII identifiers matching
`[A-Za-z0-9][A-Za-z0-9._-]*`. Whitespace, slashes, colons, and Unicode are rejected;
names are never trimmed. Valid names are normalized to ASCII lowercase internally.
For example, registering `"Greeting"` makes `"greeting"`, `"GREETING"`, and
`"GrEeTiNg"` resolve to the same factory. Registering any of those names again
returns `ErrDuplicate` and preserves the original factory.

Normalization applies only to provider names. Cache keys and cache namespaces
remain case-sensitive. Provider-specific configuration keys and values are passed
unchanged to the constructor or decoder.

### MustRegister

`MustRegister` performs the same registration and panics on failure.
It is useful in a provider's `init()` when invalid registration should stop startup.
Use `Register` when the caller needs to handle an error.

```go
registry.MustRegister(providers, "greeting", newGreeting, nil)
```

### Create

Create a provider using its registered name (in any ASCII letter case) and
provider-specific options.

```go
p, err := providers.Create("greeting", GreetingOptions{Name: "Ada"})
if err != nil {
	panic(err)
}
fmt.Println(p.Greet())
```

Unknown names and incorrect options return errors. Every call
invokes the factory; Registry never caches instances, so different configurations
can produce independent providers.

### Has and Names

Check whether a provider is registered, or list the available provider names.

```go
fmt.Println(providers.Has("GrEeTiNg")) // true
fmt.Println(providers.Names())         // [greeting]
```

`Has(name string) bool` reports whether a name is registered, ignoring ASCII case
and returning false for invalid or unknown names. `Names() []string` returns a
sorted, independent snapshot of lowercase canonical provider names.
An empty registry returns an empty, non-nil slice. Changing the returned slice
does not change registrations.

## Options

### Typed options

Each provider declares its own option type. For the greeting example:

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `Name` | `string` | None | Required; must contain a non-whitespace character. |

Providers choose any option type, including structs, pointers, or interfaces.
Different factories in the same registry may use entirely different option types.
The constructor's result type must be exactly the registry's `P`; Go does not
convert `func(Options) (*ConcreteProvider, error)` to
`func(Options) (Provider, error)`. Return the interface or add a small typed closure.

Registration checks constructor signatures at compile time, and the constructor
always receives its declared option type. The string-selected `Create` accepts
`any`, so selection and option compatibility are checked at runtime. For entirely
compile-time-checked construction, call the provider constructor directly.

### Dynamic options

Add a decoder at registration to accept dynamic maps through the same factory:

```go
func decodeGreeting(data map[string]any) (GreetingOptions, error) {
	for key := range data {
		if key != "name" {
			return GreetingOptions{}, fmt.Errorf("unknown option %q", key)
		}
	}
	name, ok := data["name"].(string)
	if !ok {
		return GreetingOptions{}, fmt.Errorf("name must be a string")
	}
	return GreetingOptions{Name: name}, nil
}
```

Replace the example's registration with
`registry.Register(providers, "greeting", newGreeting, decodeGreeting)`. Both
of these calls then invoke `newGreeting` with `GreetingOptions`:

```go
typed, err := providers.Create("greeting", GreetingOptions{Name: "Ada"})
if err != nil {
	panic(err)
}
dynamic, err := providers.Create("greeting", map[string]any{"name": "Go"})
if err != nil {
	panic(err)
}
fmt.Println(typed.Greet(), dynamic.Greet())
```

Resolution follows a fixed order:

1. If options satisfy a Go type assertion to the registered option type `O`, pass
   them directly to the factory. No decoder runs, including when `O` itself is a
   map or an interface accepting maps.
2. Otherwise, if options are `map[string]any` and a decoder was registered, decode
   the map into `O`, then call the factory.
3. Otherwise return `ErrInvalidOptions` without calling the factory.

There are no implicit struct/pointer conversions, numeric conversions, or
defaults. Untyped `nil` is rejected. Use `Options{}` for provider-defined defaults,
or a typed nil when the constructor accepts it. A typed nil map reaches the decoder
when decoding is required. A separately defined map type needs explicit conversion
to `map[string]any`; a type alias works directly.

Providers own decoding policy, unknown-field handling, conversions such as
duration strings, and default values. Validation required for **both** typed and
dynamic calls belongs in the constructor, because typed options skip decoding.
Registry knows nothing about configuration files, parsers, or particular providers.

## Create your own provider

Cache uses a private `registry.Registry[cache.Provider]` and exposes typed generic
Register and MustRegister functions. Providers register factories in their own
packages. See the [Cache provider contract](../cache/README.md#create-your-own-provider)
for a working implementation and compile-checked examples.

An independently maintained provider imports `cache` and implements its public
interface. It declares its own `Options`, typed `New`, and optional map decoder:

```go
// In package memory, importing cache:
func init() {
	cache.MustRegister("memory", New, decodeOptions)
}

// New has signature func(Options) (cache.Provider, error).
// decodeOptions has signature func(map[string]any) (Options, error).
// Pass nil instead of decodeOptions when only typed options are supported.
```

Applications can then enable automatic registration using a blank import:

```go
import (
	"github.com/gomnium/gomnium/cache"
	_ "github.com/gomnium/gomnium/cache/memory"
)

// cache.New("memory", map[string]any{"gc_interval": "5m"})
```

Use a normal provider import when referring to `memory.Options`. Normal imports
also run `init()`, so no second registration is needed. The dependency direction
is application → provider → module → registry; the module does not import its
providers. This avoids import cycles.

Third-party developers follow exactly the same steps: implement the module's
interface, provide a typed factory and optional decoder, call the module's
`Register` or `MustRegister`, and have applications import their package. Its
repository location is irrelevant. No framework source changes or access to the
module's private registry are needed. Use unique provider names to avoid collisions.

## Errors

Use `errors.Is` for Registry's sentinel errors:

| Sentinel | Meaning |
| --- | --- |
| `ErrInvalidName` | Invalid name supplied to `Register` or `Create` |
| `ErrInvalidFactory` | Nil constructor supplied to `Register` |
| `ErrDuplicate` | Name already exists, ignoring ASCII case; original factory remains registered |
| `ErrNotFound` | Valid but unregistered name supplied to `Create` |
| `ErrInvalidOptions` | Wrong option type, no decoder, or decoder failure |

Name validation precedes normalization, factory validation and duplicate checking.
`Create` checks the name and registration before examining options. Decoder failures match
both `ErrInvalidOptions` and the original error through `errors.Is`; constructor
errors preserve their original identity without being reclassified. Both preserve
`errors.As` and include the provider name as supplied by the caller. Registry's
type-mismatch errors include the received type without printing option values;
provider errors should also avoid exposing credentials.

Every failing `Create` returns the zero value of `P`, even if the constructor
returned a partial result with an error. Ordinary registration and creation errors
do not panic. `MustRegister` deliberately panics with the registration error for
initialization failures. Provider panics propagate; Registry does not recover them.

## Thread safety and lifecycle

Registration, `Has`, `Names`, and factory lookup use a per-registry `sync.RWMutex`.
Concurrent duplicate registration has exactly one winner, including registrations
whose names differ only in case. Published factory entries never change.
Decoders and constructors run after the lock is released,
so slow constructors do not block registration and callbacks can use the registry.

Providers must make their constructor and decoder safe for concurrent calls,
including any captured state. Options and maps are passed without deep copying;
callers must not mutate shared options during creation. Returned provider instances
have whatever concurrency guarantees their own contracts define.

Factories are responsible for allocating independent instances and returning a
usable provider on success. Callers own provider cleanup; constructors must clean
up any resources allocated before returning an error.

## Design notes

A module owns its public provider interface and a `Registry[Provider]`. A provider
implements that interface. Its factory constructs a provider using its own
options type. Registry registers the factory by name and invokes it on demand.
A manager belongs in a future module only if delegation adds useful behavior;
Registry needs no manager or additional interface.

Each registry has its own names and factories, even when two registries use the
same provider interface. There is no package-wide default registry or namespace
prefix convention. A module may keep a private registry of factories for `init()`
registration without keeping any global running instances.

- Gofer's useful interface-based providers, lazy construction, duplicate rejection,
  and import-based registration remain supported.
- Scoped factory registries replace Gofer's unsynchronized global value map and
  prefix validators. There is no shared namespace, registration-order-dependent
  prefix validation, or mixing of running instances with factories.
- Constructor signatures are checked at compile time; nil factories and wrong
  option types produce errors. Gofer accepted typed nil factories and its memory
  constructor used unchecked option assertions that could panic.
- Each `Create` invokes the factory. Gofer Cache reused a global manager by name,
  ignoring later options and preventing independent instances of the same provider.
- Registration is a package-level generic function because Go methods cannot add
  their own option type parameter. The optional decoder uses an explicit `nil`
  when unused. Named construction necessarily checks option compatibility at runtime.
- Registry uses no reflection or external dependencies. General-purpose value
  storage, dependency resolution, and provider lifecycle management are separate
  concerns. `Create` centralizes factory lookup and option handling; no additional
  erased-factory lookup API is exposed.

## Examples

The runnable examples in `example_test.go` are checked by `go test ./registry`.
They cover typed options, dynamic decoding and independent registries.
