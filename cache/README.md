# Cache

Package `cache` provides provider-based caching, namespace views, default TTL
resolution, metadata and statistics. [Memory](memory/README.md) and
[Valkey](valkey/README.md) are included; third-party providers
use the same public contract and the approved Registry. Cache uses only the
standard library and Gomnium Registry.

## Usage

Import Cache and the provider you need. A normal provider import also runs its
`init()` registration and lets you use its typed options:

```go
import (
	"fmt"
	"time"

	"github.com/gomnium/gomnium/cache"
	"github.com/gomnium/gomnium/cache/memory"
)

func example() error {
	m, err := cache.New(memory.Name, memory.Options{})
	if err != nil {
		return err
	}
	defer m.Close() // The creating caller owns the instance.

	if err := m.Set("answer", 42, time.Minute); err != nil {
		return err
	}
	item, err := m.Get("answer")
	if err != nil {
		return err
	}
	fmt.Println(item.Value) // 42
	return nil
}
```

See the [runnable examples](example_test.go). Unless a whole function is shown,
usage snippets belong inside a function returning `error`.

### New

`New(name string, providerOptions any) (*Manager, error)` creates a new provider
client and its owning Manager. Every successful call creates a new instance.
Memory storage is independent. Valkey clients share data when they use the same
server, logical database and application key prefix; use different prefixes for
isolated stores. Later options are always honored.

Registration stores a factory; it creates no instances or workers. Unknown
providers, incorrect option types, decoder failures and constructor failures
return errors. Untyped `nil` is not a request for defaults: use `memory.Options{}`
or an empty dynamic map. Cache does not import its own provider packages.

For entirely typed construction, call a provider constructor and transfer its
lifecycle to `NewManager`:

```go
p, err := memory.New(memory.Options{GCInterval: -1})
if err != nil {
	return err
}
m, err := cache.NewManager(p)
if err != nil {
	_ = p.Close()
	return err
}
defer m.Close()
```

`NewManager` rejects nil and typed-nil providers. Do not wrap the same provider
in multiple owning Managers. A Manager's zero value is not usable, and Managers
must not be copied. Use their pointers and `Namespace` views.

### Namespace

`Namespace(name string) *Manager` creates a lightweight, borrowed view over the
same provider. It creates no storage, workers or independent lifecycle:

```go
sessions := m.Namespace("session")
responses := m.Namespace("http")
if err := sessions.Set("user:42", "authenticated", cache.NoExpiration); err != nil {
	return err
}
if err := responses.Set("user:42", "response body", time.Minute); err != nil {
	return err
}
```

Namespaces are exact, absolute strings. `m.Namespace("a").Namespace("b")` selects
`"b"`; it does not select a child of `"a"`. `Namespace("")` returns to the root
namespace. Namespaces and key names are separate fields, so `("a_b", "c")`,
`("a", "b_c")` and `("", "a_b_c")` cannot collide. There is no escaping,
normalization, separator convention or wildcard matching. Unicode, separators,
and NUL bytes are preserved. Only the empty key name is invalid.

Views share the default expiration, instance statistics and Close. The creator
owns cleanup; components receiving views borrow them and should not close them.
Namespaces organize data; they do not enforce access permissions.

### Namespaces

`Namespaces() ([]string, error)` returns distinct names with currently valid
items in this provider's storage scope. Names are sorted alphabetically, include
`""` when the root has live items, and exclude empty/deleted/expired namespaces.
An empty cache returns a non-nil empty slice. Calling through a namespace view
still enumerates the entire provider scope. Errors return a nil slice.

```go
namespaces, err := m.Namespaces()
if err != nil {
    return err
}
for _, ns := range namespaces {
    items, err := m.Namespace(ns).All()
    if err != nil {
        return err
    }
    // Process items in this exact namespace.
    _ = items
}
```

No Manager namespace index is maintained. Providers examine live storage, so
expiration cannot leave stale namespace records. Memory takes one lock for its
snapshot. Valkey scans incrementally and verifies each item's metadata; the
result is not one atomic snapshot. Concurrent changes or expiration can change
results between Namespaces and All, even for Memory. Treat an empty All result
as normal. There is no duplicate cross-namespace item-listing method.

### SetDefaultExpiration and TTL

`SetDefaultExpiration(ttl time.Duration) error` changes the shared default used
by future `Set` calls. It is concurrency safe and does not change existing items.
The initial default is **one hour**, preserving the useful Gofer default.

```go
if err := m.SetDefaultExpiration(10 * time.Minute); err != nil {
	return err
}
```

| TTL supplied to Manager.Set | Behavior |
| --- | --- |
| `cache.DefaultExpiration` (`0`) | Resolve the instance's current default. |
| A positive `time.Duration` | Expire after that duration, measured from this write. |
| `cache.NoExpiration` (`-1`) | Disable TTL; lifetime and persistence depend on the backend. |
| Any other negative duration | Return `ErrInvalidExpiration`; preserve the previous value. |

`SetDefaultExpiration` accepts a positive duration or `NoExpiration`. Zero is
invalid for this setter; it would refer to itself. Views share changes to the
default. Updating the default concurrently with Set gives each write one complete
default value. Configuration setters do not access storage; changing the default
after Close does not reopen the instance.

The Manager resolves zero before calling the provider. A direct `Provider.Set`
accepts only positive TTLs or `NoExpiration`, so zero is invalid at that boundary.
Expiration is enforced during operations, regardless of the cleanup interval.
An item is expired when the operation's snapshot time is **at or after** ExpiresAt.
This is fixed expiration, not sliding expiration; reads never extend lifetime.

### Get and metadata

`Get(name string) (Item, error)` returns a live item in this namespace.
Absent and expired items return `ErrNotFound` and a zero `Item`. A cached nil
value is a successful lookup; check the error rather than the value for absence.

```go
item, err := sessions.Get("user:42")
if errors.Is(err, cache.ErrNotFound) { // Also import "errors".
	// Load the value from its authoritative source.
} else if err != nil {
	return err
} else {
	fmt.Println(item.Value)
}
```

`Item` is a concrete metadata snapshot, not another provider interface:

| Field | Type | Meaning |
| --- | --- | --- |
| `Key` | `cache.Key` | Exact `Namespace` and `Name` strings. |
| `Value` | `any` | Stored value, including nil. |
| `CreatedAt` | `time.Time` | Time of the most recent successful Set. |
| `ExpiresAt` | `time.Time` | Absolute deadline; zero for NoExpiration. |
| `TTL` | `time.Duration` | Resolved original lifetime, not time remaining. |

Every overwrite replaces both value and metadata and starts a new lifetime.
Changing the returned metadata does not mutate storage. Memory retains the value
by reference: maps, slices, pointers and other mutable values are not deep copied.
The caller must synchronize any mutations to those values, or treat them as
immutable. Cache concurrency safety covers its own storage and metadata.

For an existence check, use Get and handle `ErrNotFound`. A boolean-only helper
would hide backend failures. Get counts one hit or miss, including existence
checks performed this way.

### Set

`Set(name string, value any, ttl time.Duration) error` inserts or replaces an item
in this namespace. An invalid name, TTL or encoding failure leaves a previous item unchanged.
A Valkey transport failure can have an unknown outcome: the server may have
applied a write before its acknowledgment was lost. No rollback is promised.

```go
if err := m.Set("using-default", "value", cache.DefaultExpiration); err != nil {
	return err
}
if err := m.Set("temporary", "value", 5*time.Minute); err != nil {
	return err
}
if err := m.Set("persistent", nil, cache.NoExpiration); err != nil {
	return err
}
```

### All

`All() ([]Item, error)` returns live items in the selected namespace, sorted by
key name. Empty results are non-nil empty slices. Errors return nil. Listings
never include other namespaces and do not increment hit/miss counters.

```go
items, err := sessions.All()
if err != nil { return err }
_ = items
```

Each item is checked for expiration when read. Returned values can expire or
change immediately afterward. Memory takes one lock for the snapshot; Valkey
scans incrementally without a transaction.

### Delete and DeleteAll

`Delete(name string) error` removes one live item; absent or expired items return
`ErrNotFound`. `DeleteAll() (int, error)` removes live items **only in the selected
namespace** and returns their count. No matches returns `(0, nil)`. The empty
namespace is an ordinary namespace, never a wildcard. Similar names such as
`"session"` and `"session:admin"` are isolated.

```go
if err := sessions.Delete("user:42"); err != nil { return err }
removed, err := sessions.DeleteAll()
if err != nil {
    // removed still reports acknowledged live deletions before the failure.
    return err
}
_ = removed
```

Memory deletion is atomic relative to local operations. Valkey scans and deletes
incrementally: concurrent inserts can survive; failures can leave partial changes.
The count includes acknowledged live deletions, even with an error. A lost
response can leave the last command's outcome unknown. Expired items do not
count as live deletions. To clear several namespaces, call DeleteAll on each view.
Close releases resources; remote data can persist after Close.

### Stats

`Stats() (Statistics, error)` reports **instance-wide** statistics, even when
called through a namespace view. Memory reclaims expired entries before counting
live entries; Valkey counts live items using a non-atomic scan of its key prefix.
Counters accumulate for the lifetime of the instance; deleting
data does not reset them.

| Field | Meaning |
| --- | --- |
| `Entries` | Live items across the storage scope; a snapshot in Memory and an incremental observation in Valkey. |
| `Hits` | Successful Get calls. |
| `Misses` | Get calls for absent or expired items. |
| `Sets` | Successful writes, including overwrites. |
| `Deletes` | Live items explicitly removed by any deletion method. |
| `Expirations` | Exact reclaimed count when `ExpirationsTracked` is true; otherwise zero means unknown. |
| `ExpirationsTracked` | True for Memory; false for Valkey, whose native expiration cannot provide a reliable application-scoped total. |

Counters are `uint64`; `ExpirationsTracked` is `bool`. Errors do not count as misses, except `ErrNotFound`
from Get. Listing and Stats calls are neither hits nor misses. Overwriting a
live item only counts a Set; overwriting an expired item also counts its
expiration when tracked. Memory cleanup can discover expiration later than
the deadline; its Stats reconciles it before returning. Valkey counters are
process-local acknowledged operations, not cluster-wide statistics. Different
clients using the same prefix see the same Entries but have separate counters. A hit ratio can be computed as
`float64(Hits) / float64(Hits+Misses)` when the denominator is nonzero.

There is no unbounded per-missing-key statistics map. Memory uses one fixed
statistics struct per instance, avoiding growth from arbitrary lookup traffic.

### SetDefault and Default

Optional application-wide sharing is explicit:

```go
cache.SetDefault(m)
defer cache.SetDefault(nil)

shared, err := cache.Default()
if err != nil {
	return err
}
// shared == m; HTTP, Scheduler or other consumers can borrow namespace views.
```

`SetDefault(instance *Manager)` publishes an existing pointer. Nil clears it.
`Default() (*Manager, error)` returns that exact pointer or `ErrNoDefault`.
Default never constructs a provider, starts a worker, or silently substitutes a
fresh cache. SetDefault and Default are concurrency safe.

Setting, replacing or clearing the default neither closes any instance nor
transfers ownership. A reader can retain an old pointer after replacement; the
application owner must coordinate shutdown with its consumers. Closing the
published instance leaves a closed reference until explicitly cleared/replaced;
Default still returns that reference and storage operations return `ErrClosed`.
Independent instances remain available through ordinary New calls. Direct
dependency injection is also supported; the global default is optional.

### Close

`Close() error` closes the entire provider instance across all namespace views.
The Manager calls Provider.Close exactly once and returns its result on every
subsequent call, including any original cleanup error. Memory's Close releases
stored values, stops its ticker and waits for its cleanup goroutine to exit.
Valkey Close disconnects the client and retains remote data, including
non-expiring items. Close is resource cleanup, not a remote deletion operation.
All storage/statistics operations after closure return `ErrClosed`, taking
precedence over invalid arguments.

The creating caller should defer Close and lend views to consumers. Constructors
start their own resources and clean up any partial initialization on failure.
No framework component starts an unowned GC goroutine. Do not independently
close a provider after successfully transferring it to a Manager.

## Providers

### Memory

Registration name: `memory.Name` (`"memory"`). Import path:
`github.com/gomnium/gomnium/cache/memory`.

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `GCInterval` | `time.Duration` | Five minutes when zero | Positive values enable periodic cleanup; negative values disable the worker. Lazy expiration always remains active. |

```go
m, err := cache.New(memory.Name, memory.Options{GCInterval: time.Minute})
```

The zero options value is usable. Direct typed construction is
`memory.New(memory.Options) (cache.Provider, error)`; direct callers own Close.
Memory uses a map keyed by `cache.Key` and a mutex. Get, Set and Delete are
constant time on average. Listing, namespace deletion, Stats and cleanup scan the
map under the lock; listings additionally sort their results. It has no size
limit, eviction policy, persistence or distributed coordination. Use finite
TTLs/deletion and appropriate workload limits, or select a provider designed
for those needs. This module adds no external cache dependency.

### Valkey

Registration name: `valkey.Name` (`"valkey"`). Import
`github.com/gomnium/gomnium/cache/valkey` for typed options:

```go
m, err := cache.New(valkey.Name, valkey.Options{
    Address: "127.0.0.1:6379",
    KeyPrefix: "myapp:development:cache",
    DialTimeout: time.Second,
    OperationTimeout: 3 * time.Second,
})
if err != nil {
    return err
}
defer m.Close()
```

The normal `cache.Manager` API applies unchanged. The default codec preserves
supported scalar types and rejects structs/other arbitrary Go values. Choose
`valkey.JSONCodec[YourStruct]{}` explicitly for a known JSON schema or supply a
small `valkey.Codec`. Memory continues to store arbitrary values by reference.
See the [Valkey reference](valkey/README.md) for all options, authentication/TLS,
serialization, native TTLs, cost, consistency and lifecycle limitations.

### Dynamic options and blank imports

For configuration-driven selection, blank-import the provider and supply a map:

```go
import (
	"github.com/gomnium/gomnium/cache"
	_ "github.com/gomnium/gomnium/cache/memory"
)

m, err := cache.New("memory", map[string]any{"gc_interval": "1m"})
```

Memory's decoder accepts exactly `gc_interval`, as a duration string accepted
by `time.ParseDuration` or an actual `time.Duration`. An empty or typed-nil
`map[string]any` uses defaults. Unknown keys, malformed durations, nil field
values and plain numeric values are rejected. For example, JSON number `1000`
has no implied unit. Use `"1s"`. Neither maps nor option values are modified.

Typed options go directly to the constructor; maps are decoded only when they
are not assignable to the registered option type. Registry adds
`registry.ErrInvalidOptions` to decoder failures. Pointer options are not
implicitly converted to struct options. Applications must not mutate shared
options/maps during construction. Parsing configuration files belongs to their
consumer; Cache has no configuration-file dependency.

`Providers() []string` returns a sorted, independent snapshot of registered
names. Provider names and registration errors follow
[Registry](../registry/README.md). No provider is automatically registered by
importing Cache alone.

## Create your own provider

Implement the public storage contract:

```go
type Provider interface {
	Get(cache.Key) (cache.Item, error)
	Set(cache.Key, any, time.Duration) error
	Delete(cache.Key) error
	All(namespace string) ([]cache.Item, error)
	DeleteAll(namespace string) (int, error)
	Namespaces() ([]string, error)
	Stats() (cache.Statistics, error)
	Close() error
}
```

`All(namespace)` and `DeleteAll(namespace)` directly select one exact namespace.
Manager.DeleteAll preserves the provider’s deletion count and error. Manager owns default TTL
resolution and namespace selection. Providers own storage, enumeration,
expiration, metadata, statistics and cleanup. All providers implement Namespaces;
there is no optional capability interface for the two supported implementations.
Remote providers must choose a key representation that preserves the exact `(namespace, name)` pair, including
empty namespaces and arbitrary bytes. They must distinguish a miss from a
backend failure and return the Cache sentinel errors through `errors.Is`.

Providers must satisfy the comments on [Provider](cache.go) and
[Statistics](cache.go), including live-only results at an operation's snapshot,
non-nil empty listings, sorted results, unchanged data on validation/encoding failures,
concurrency safety, exact namespace isolation, zero results on failed reads,
and idempotent Close that waits for workers. Use provider-specific construction
options for connection timeouts or other remote concerns. Cache adds no context
parameter to operations. Document backend consistency, partial bulk failures,
remote write ambiguity and
Close persistence. Process-local statistics must not be presented as server-wide
statistics. Set ExpirationsTracked only if an exact expiration count is available.
No universal serialization or cross-backend atomicity is implied.

For a complete external provider, see the [Valkey implementation](valkey/valkey.go)
and its [options/decoder](valkey/options.go). The [runnable Register example](example_test.go)
also demonstrates a custom factory adapting an existing backend. An application
provider can reuse another provider through composition without reimplementing
storage methods:

```go
// In your provider package, also importing cache, cache/memory and time:
type Options struct { CleanupEvery time.Duration }

func New(o Options) (cache.Provider, error) {
    return memory.New(memory.Options{GCInterval: o.CleanupEvery})
}

func init() {
    cache.MustRegister("acme-local", New, nil) // Typed-only options.
}

// In the importing application:
// c, err := cache.New("acme-local", yourprovider.Options{CleanupEvery: time.Minute})
```

A new storage engine implements Provider itself instead of delegating to Memory.
Register in the provider's own package. For example, a third-party package
`example.org/fastcache` with its own `Options`, implementation and optional
decoder would include:

```go
func init() {
	cache.MustRegister("acme-fast", New, decodeOptions)
}

// These signatures belong to the third-party package:
// func New(Options) (cache.Provider, error)
// func decodeOptions(map[string]any) (Options, error)
```

Use `cache.Register("acme-fast", New, nil)` instead for typed-only options and
normal error handling. `MustRegister` panics on invalid registration and is
intended for init. Constructors must return exactly `(cache.Provider, error)`;
Go does not convert a factory returning `(*Concrete, error)` to that function
type. A small typed closure can adapt an existing concrete constructor.

Put validation common to typed and dynamic calls in the constructor. Return a
usable, independent provider on success and release partial resources on error.
Do not return a live partial provider with an error; Registry discards it.
Factories and decoders can run concurrently and must support that use.

The application activates the package with a normal import for typed options,
or a blank import for dynamic selection:

```go
import (
	"github.com/gomnium/gomnium/cache"
	_ "example.org/fastcache"
)

m, err := cache.New("acme-fast", map[string]any{/* provider-specific options */})
```

The direction is application → provider → Cache → Registry. No framework
source modification, shared global registry, reflection-based constructor
signature validation, or provider import from Cache is needed. Names are
module-scoped; duplicate registration is rejected rather than replacing the
earlier factory. The Registry implementation remains unchanged.

### Reusable provider contract tests

Call [cachetest.Run](cachetest/contract.go) from your provider's tests with a
factory that returns a fresh empty instance each time:

```go
func TestProvider(t *testing.T) {
	cachetest.Run(t, func(t *testing.T) cache.Provider {
		p, err := New(Options{})
		if err != nil {
			t.Fatal(err)
		}
		return p
	})
}
```

Import `testing`, Cache and `github.com/gomnium/gomnium/cache/cachetest` in the
provider test. The suite owns Close and accepts additional `t.Cleanup` callbacks.
Run it with the race detector. It checks CRUD, nil values, metadata, overwrites,
TTL enforcement through every storage path, isolation, case-sensitive keys and literal namespace handling,
snapshots, statistics, invalid arguments, independent instances, concurrent use
and shutdown. Add backend-specific tests for worker cleanup, resource failures
and any serialization policy. The suite uses real short TTLs; it does not
require a clock dependency or provider-specific testing interface.

## Errors

Use `errors.Is`; do not compare error text:

| Sentinel | Meaning |
| --- | --- |
| `cache.ErrNotFound` | Get/Delete on an absent or expired item. |
| `cache.ErrClosed` | A storage/statistics operation on a closed instance. |
| `cache.ErrInvalidKey` | Empty key name. |
| `cache.ErrInvalidExpiration` | Invalid explicit or default TTL. |
| `cache.ErrInvalidProvider` | A constructor returned nil, or NewManager received nil/typed nil. |
| `cache.ErrNoDefault` | Default called before a reference was published, or after clearing it. |
| `registry.ErrInvalidName` | Malformed provider registration/construction name. |
| `registry.ErrInvalidFactory` | Nil registered factory. |
| `registry.ErrDuplicate` | Provider name already registered. |
| `registry.ErrNotFound` | Provider not imported/registered. Distinct from a missing item. |
| `registry.ErrInvalidOptions` | Wrong option type, missing decoder or failed decoding. |

Registry wraps decoder and constructor errors with the provider name, preserving
their identity. Manager passes storage and cleanup errors through unchanged,
including third-party backend errors and `errors.As` information. It never
converts a backend outage into a cache miss. Ordinary errors do not panic;
MustRegister intentionally panics, and provider panics are not recovered.

## Design notes and migration from Gofer

Useful provider registration, default TTL, non-expiring values, item metadata
and grouped operations remain. The API changes deliberately:

| Gofer | Gomnium |
| --- | --- |
| Global cached Manager by provider name | New independent instance on every New; optional explicit SetDefault. |
| `Interface`, `Item` interfaces and `GC()` | Public `Provider`, concrete Item snapshot and owned Close. |
| `Get(prefix, name)` / `Set(prefix, name, ...)` | `m.Namespace(prefix).Get(name)` / `.Set(name, ...)`. |
| Mutable default prefix | Explicit immutable namespace views. |
| Prefix concatenation with `_` | Separate namespace/name Key fields. |
| Provider-wide DeleteAll | Namespace-local DeleteAll, including at the root. |
| Boolean Exist hiding backend errors | Get plus errors.Is(ErrNotFound). |
| Per-key HitCount/MissCount maps | Bounded instance-wide Stats with defined semantics. |
| `MEMORY`, untyped nil options | `memory.Name`, `memory.Options{}` or a dynamic map. |

Expiration is checked on reads rather than only during GC. Replacement checks
and expiration removal share one lock, preventing the old scan/delete race.
There are no duplicate key slices or stale prefix indexes, and no statistics map
that grows on every new missing key. Cleanup has a ticker that is stopped and a
goroutine that is joined. Default stores an existing pointer; registration and
instance creation are separate operations. Cache adds no dependency on HTTP,
Scheduler or Config and does not initialize those modules.

## Examples and provider tests

Runnable examples in `example_test.go` are compile-checked by `go test ./cache`.
Third-party provider authors can import `github.com/gomnium/gomnium/cache/cachetest`
and call Run with a factory returning fresh empty instances. Use a real isolated
backend for network providers and run the suite with the race detector.
