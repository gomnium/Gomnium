# Memory Cache

Package `github.com/gomnium/gomnium/cache/memory` implements and registers the
`"memory"` provider. It uses only Go's standard library and the common
[Cache provider contract](../README.md). Each New owns an independent map.

## Usage

```go
import (
    "time"

    "github.com/gomnium/gomnium/cache"
    "github.com/gomnium/gomnium/cache/memory"
)

func example() error {
    c, err := cache.New(memory.Name, memory.Options{GCInterval: time.Minute})
    if err != nil { return err }
    defer c.Close()

    if err := c.Namespace("sessions").Set("user:42", "ready", time.Hour); err != nil {
        return err
    }
    namespaces, err := c.Namespaces() // ["sessions"]
    if err != nil { return err }
    for _, ns := range namespaces {
        items, err := c.Namespace(ns).All()
        if err != nil { return err }
        _ = items
    }
    return nil
}
```

`Name` is the registration name. `New(Options) (cache.Provider, error)` is the
fully typed constructor; direct callers own Close or transfer ownership once to
`cache.NewManager`. Importing the package automatically registers it through
`init()`. With a blank import, dynamic construction is also available:

```go
import _ "github.com/gomnium/gomnium/cache/memory"

// Inside a function:
c, err := cache.New("memory", map[string]any{"gc_interval": "1m"})
```

## Options

| Typed option | Dynamic key | Default | Meaning |
| --- | --- | --- | --- |
| `GCInterval time.Duration` | `gc_interval` | Five minutes for zero | Positive enables periodic cleanup; negative disables the worker. |

Dynamic values must be `time.Duration` or a duration string such as `"1m"` or
`"-1ns"`. Unknown keys, nil field values and unitless numbers return errors.
Use `Options{}` or an empty map for defaults; untyped nil is rejected by Registry.
Expiration is always enforced lazily, regardless of the worker setting.

## Public operations

The returned provider supports all methods; the Manager supplies namespace views
and default TTL resolution. See [Cache methods](../README.md#usage) for signatures,
examples, metadata and error handling.

| Manager method | Memory behavior |
| --- | --- |
| `Namespace(name)` | Borrowed absolute view; arbitrary case-sensitive namespace, including `""`. |
| `Get(name)` | Return a live Item; absent/expired returns ErrNotFound. |
| `Set(name, value, ttl)` | Store arbitrary `any` without serialization; overwrite resets metadata/TTL. |
| `SetDefaultExpiration(ttl)` | Change the shared default for future writes; initially one hour. |
| `All()` | Sorted live items only in this namespace. |
| `Namespaces()` | Sorted distinct live namespaces across this instance, including `""` when populated. |
| `Delete(name)` | Remove one live item; absent/expired returns ErrNotFound. |
| `DeleteAll()` | Clear only this namespace; return the live deletion count and any error. |
| `Stats()` | Instance-wide live count and exact operation/expiration counters; ExpirationsTracked is true. |
| `Close()` | Close every namespace view, stop/join cleanup worker, release all values. Idempotent. |

Direct Provider methods take `cache.Key` or an explicit namespace:
`All(namespace)` and `DeleteAll(namespace)` select one exact namespace.
Providers receive only positive TTLs or NoExpiration; the Manager resolves
DefaultExpiration (`0`).

## Values, concurrency and cost

Memory retains pointers, maps, slices, functions, channels, structs and nil
values exactly as supplied. Item metadata is copied; referenced values are not.
Callers must synchronize mutations to referenced values. The default Valkey
codec supports a smaller, documented set of values; switching providers can
require choosing an explicit codec and revisiting shared mutable-value behavior.

All provider methods are concurrency safe, including concurrent Close. A mutex
covers storage, expiration and counters. Namespaces sweeps expired items and
collects distinct namespaces under the same lock, so there is no stale namespace
index. All, DeleteAll, Namespaces, Stats and cleanup scan the map in O(N);
listing additionally sorts results. These operations block other local calls
while holding the lock. Get/Set/Delete are O(1) on average.

There is no capacity limit, persistence, eviction policy or distributed sharing.
NoExpiration values survive until deletion or Close. Store bounded data with
appropriate TTLs. Constructors start their own worker; the creator owns cleanup.
Views and shared defaults borrow that ownership:

```go
cache.SetDefault(c)
defer cache.SetDefault(nil)
shared, err := cache.Default() // Exact same Manager; never constructs storage.
```

Replacing/clearing a default never closes it. Different New calls always have
independent Memory storage and counters.

## Testing

```sh
go test ./cache/memory
go test -race ./cache/memory
go vet ./cache/memory
```

Tests run the common provider contract with cleanup disabled, the default
interval and a short enabled interval. They also verify arbitrary value
identity, expiration boundaries, worker reclamation and shutdown.
