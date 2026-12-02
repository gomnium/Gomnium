# Valkey Cache

Package `github.com/gomnium/gomnium/cache/valkey` implements and automatically
registers the `"valkey"` Cache provider. It uses
[valkey-go v1.0.79](https://github.com/valkey-io/valkey-go/releases/tag/v1.0.79)
and the same [Cache Manager and Provider](../README.md) as Memory. It supports a
single standalone endpoint, not cluster/Sentinel discovery or sharded scans.

## Usage

### Typed construction

```go
import (
    "time"

    "github.com/gomnium/gomnium/cache"
    "github.com/gomnium/gomnium/cache/valkey"
)

func example() error {
    c, err := cache.New(valkey.Name, valkey.Options{
        Address: "127.0.0.1:6379",
        KeyPrefix: "myapp:development:cache",
        DialTimeout: time.Second,
        OperationTimeout: 3 * time.Second,
    })
    if err != nil { return err }
    defer c.Close() // Disconnects this client; does not erase remote data.

    sessions := c.Namespace("sessions")
    if err := sessions.Set("user:42", "authenticated", time.Minute); err != nil {
        return err
    }
    item, err := sessions.Get("user:42")
    if err != nil { return err }
    _ = item.Value.(string)
    return nil
}
```

`Name` is the registration name. `New(Options) (cache.Provider, error)` constructs
a fully typed provider, verifies connectivity with PING and returns errors on
failure. It releases partial resources on failure. Direct callers own Close or
transfer ownership once to `cache.NewManager(p)`. No connection pool is cached
by provider name; all successful calls allocate independent client resources.

### Blank imports and dynamic options

```go
import (
    "github.com/gomnium/gomnium/cache"
    _ "github.com/gomnium/gomnium/cache/valkey"
)

// Inside a function:
c, err := cache.New("valkey", map[string]any{
    "address": "127.0.0.1:6379",
    "key_prefix": "myapp:development:cache",
    "dial_timeout": "1s",
    "operation_timeout": "3s",
    "scan_count": 128,
})
```

Normal imports also run init. Maps accept exactly the documented dynamic keys;
unknown keys, wrong types and invalid values return errors without printing
option values. Registry decoder errors match `registry.ErrInvalidOptions` and
`valkey.ErrInvalidOptions`; typed constructor validation errors match the latter.
An empty map/Options is invalid because Address and KeyPrefix are required.
Untyped nil is rejected by Registry. The decoder does not load configuration
files, credentials or certificates.

## Options

| Typed field | Dynamic key/type | Default | Meaning |
| --- | --- | --- | --- |
| `Address string` | `address`, string | Required | Standalone `host:port`, IPv6 `[host]:port`; no URL or embedded credentials. |
| `Username string` | `username`, string | Default ACL user | ACL username when needed. |
| `Password string` | `password`, string | None | Password; never logged by this provider. |
| `TLSConfig *tls.Config` | `tls`, bool | nil / false | Typed TLS configuration is cloned. Dynamic true enables verified TLS using system CAs. |
| `DialTimeout time.Duration` | `dial_timeout`, duration/string | 5 seconds | Connection establishment timeout. |
| `OperationTimeout time.Duration` | `operation_timeout`, duration/string | 5 seconds | Network deadline for a whole operation, including an entire scan. |
| `KeyPrefix string` | `key_prefix`, string | Required | Exclusive application/deployment storage scope; exact arbitrary nonempty string. |
| `Database int` | `database`, int | 0 | Nonnegative logical database index. Server validates availability. |
| `ScanCount int64` | `scan_count`, int/int64 | 128 | Positive SCAN work hint, not a guaranteed page size. |
| `Codec Codec` | Typed only | `ScalarCodec{}` | Explicit value encoding/decoding. Typed nil is invalid. |

Zero timeouts/count select defaults; negative values are invalid. Duration maps
accept `time.Duration` or strings such as `"250ms"`, never unitless numbers.
Database and ScanCount do not coerce JSON float64 values; convert them explicitly
or use typed options. Use typed TLSConfig for private CAs, mTLS, ServerName or
other advanced settings. An unspecified TLS minimum becomes TLS 1.2. Callers
must treat shared options/certificate pools/codecs as immutable during creation.

```go
// Also import "crypto/tls". Load the password from your application's secret
// source, not from a checked-in literal or an error log.
options := valkey.Options{
    Address: "cache.example.org:6379",
    KeyPrefix: "myapp:production:cache",
    Username: "myapp",
    Password: password,
    TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
}
c, err := cache.New(valkey.Name, options)
```

Client-side caching and automatic read retries are disabled. Calls through one
provider are serialized with a mutex, including scanning and Close; network
operations are bounded by OperationTimeout once that mutex is acquired. Time
waiting for the mutex and time in an application Codec are not cancellable or
bounded by this option. Avoid long-running/reentrant codecs. There is no
per-call context API in Cache.

## Public operations

| Manager method | Valkey behavior |
| --- | --- |
| `Namespace(name)` | Borrowed absolute view; exact case-sensitive names, including `""`. |
| `Get(name)` | GET and decode one live Item. Absent/expired is ErrNotFound. |
| `Set(name, value, ttl)` | Encode, then one SET with native PXAT for finite TTLs. Overwrites reset metadata and TTL. |
| `SetDefaultExpiration(ttl)` | Manager resolves future default TTLs; initially one hour. |
| `All()` | List sorted live items only in this namespace. |
| `Namespaces()` | Scan the application's prefix and return sorted distinct live namespaces. |
| `Delete(name)` | Atomic GETDEL of one key; absent/expired is ErrNotFound. |
| `DeleteAll()` | Delete this exact namespace; return acknowledged live deletions and any error. |
| `Stats()` | Scan live Entries in this prefix; other counters are local to this client. |
| `Close()` | Close this client's connections and all its namespace views. Retain remote data. Idempotent. |

Direct providers use `Get/Set/Delete(cache.Key)`,
`Stats` and `Close`. The Manager adds no Valkey-specific Cache API. See
[Cache](../README.md) for all common signatures, registration, errors and default
TTL handling.

### Namespaces and the admin console

```go
namespaces, err := c.Namespaces()
if err != nil { return err }
for _, ns := range namespaces {
    items, err := c.Namespace(ns).All()
    if err != nil { return err }
    _ = items // Empty is normal if the namespace changed or expired meanwhile.
}
```

Namespaces includes `""` only when it has valid items and does not maintain a
stale auxiliary namespace index. Selected views enumerate the whole application
prefix. All remains namespace-local. Empty successful results
are non-nil empty slices. Listings/enumeration do not affect Hits/Misses.

## Values and serialization

Memory stores arbitrary Go values by reference. Valkey stores bytes and returns
decoded values. Code must choose compatible semantics; arbitrary Go objects,
identity, shared pointers and mutation cannot transparently survive a network
round trip. No codec changes Memory or the common `any` API.

### ScalarCodec

`ScalarCodec.Encode(any) ([]byte, error)` and
`ScalarCodec.Decode([]byte) (any, error)` provide the default tagged encoding:

| Supported value | Decoded type |
| --- | --- |
| nil | nil; a successful cached lookup, not a miss |
| string | string, including invalid UTF-8 and NUL bytes |
| []byte | []byte, preserving nil versus empty and copying data |
| bool | bool |
| int, int8, int16, int32, int64 | The exact corresponding signed integer type |
| uint, uint8, uint16, uint32, uint64, uintptr | The exact corresponding unsigned integer type |
| finite float32, float64 | The corresponding float type, including negative zero |

Byte/rune aliases behave as uint8/int32. Int/uint/uintptr require compatible word
sizes; a decoded out-of-range number returns an error. Integer precision is not
routed through float64. Named application types (including time.Duration),
structs, maps, arbitrary slices, pointers, complex numbers, functions, channels,
NaN and infinity are rejected with ErrCodec. Rejected writes leave prior values
unchanged. This intentional restriction avoids silent type coercion.

### JSONCodec[T]

Opt into one concrete application's JSON schema:

```go
type Session struct {
    UserID int64 `json:"user_id"`
    Role string `json:"role"`
}

c, err := cache.New(valkey.Name, valkey.Options{
    Address: "127.0.0.1:6379",
    KeyPrefix: "myapp:sessions:json-v1",
    Codec: valkey.JSONCodec[Session]{},
})
if err != nil { return err }
defer c.Close()
if err := c.Set("user:42", Session{UserID: 42, Role: "admin"}, time.Minute); err != nil {
    return err
}
item, err := c.Get("user:42")
if err != nil { return err }
session := item.Value.(Session) // Same concrete T, not map[string]any.
_ = session
```

`JSONCodec[T].Encode(any)` accepts exactly T; Decode returns T. Interface T
(including `any`) is rejected. Untyped nil is not T; choose a pointer T to encode
a typed nil pointer. The normal encoding/json rules apply: only exported fields,
JSON tags/omitempty, pointer identity loss, custom marshalers, ignored unknown
fields, null handling and schema compatibility. Interface fields inside T still
follow JSON's usual dynamic decoding behavior. This codec deliberately opts into
those semantics, not universal object fidelity. Choose concrete JSON-safe fields
and use a new prefix or migration when changing schemas. Unsupported fields,
cycles, malformed input and custom marshal errors return ErrCodec.

### Custom Codec

A small codec can implement just these methods:

```go
type Codec interface {
    Encode(any) ([]byte, error)
    Decode([]byte) (any, error)
}
```

For example, use a codec specific to a protobuf message or an existing binary
application format. Encode must reject unexpected types explicitly; Decode
must return the application's documented type. Configure it through typed
Options.Codec. All clients sharing a prefix must use a compatible codec/version;
there is no global type registry, reflection-based object graph restoration or
automatic codec negotiation. Codecs shared between providers must be concurrency
safe and must not reenter the provider. Wrapped codec errors preserve their
identity with errors.Is/As. Codec implementations control their own error text;
avoid including sensitive values.

## Isolation, TTL and storage representation

Keys use this private representation:

```text
gomnium:cache:v1:<base64url(application prefix)>:<base64url(namespace)>:<base64url(name)>
```

Encoding is canonical and unpadded. The colon is outside the encoding alphabet,
so separate application prefixes and `(namespace, name)` pairs cannot collide.
Even prefixes/names containing glob characters, delimiters, Unicode, NUL or
arbitrary bytes remain literal. Only the empty item name is invalid. The
application prefix is exclusive to this provider and schema; it is organizational
isolation, not a substitute for Valkey ACLs. Do not write unrelated keys in its
reserved wire format. Malformed key encodings are ignored during scans.

Values contain a versioned metadata envelope and codec bytes. CreatedAt,
ExpiresAt and the originally resolved TTL survive round trips; no clock or
namespace index is stored in the Manager. Finite expirations use native PXAT
rounded up to milliseconds. Metadata rejects items at their finer deadline on
every read/delete/enumeration. The server removes expired data without any Go
cleanup goroutine. Keep client/server clocks synchronized because deadlines are
absolute. Reads do not extend TTL. NoExpiration disables TTL; backend eviction,
restart/persistence policy or other clients can still remove the item.

## Scanning, statistics and consistency

All, Namespaces, Stats and DeleteAll use SCAN and per-key
GET/GETDEL; neither KEYS nor global flush commands are used. A full iteration
costs O(N) over the **logical database**, even with a restrictive MATCH pattern.
It also costs one network round trip per matching key and sorting for returned
items/names. Deduplication and materialized results need memory proportional to
the matched keys/results. ScanCount is only a hint. Large scans can hit the
whole-operation deadline, returning an error rather than partial read results.

[SCAN's guarantees](https://valkey.io/commands/scan/) are limited under concurrent
changes. These operations are not transactions or point-in-time snapshots.
Keys continuously present through an iteration are found; keys created/deleted
or expired during it may or may not appear. Results are deduplicated and checked
for live metadata when read, but items can expire/change immediately afterward.
A continuously growing keyspace can prevent prompt completion; the timeout
bounds network work. A local mutex does not stop native expiration or writers
using other clients.

Bulk deletion is also non-atomic. GETDEL protects each individual deletion from
a separate GET/DEL race; it deletes the current value of a scanned matching key.
Keys inserted concurrently can survive the scan. Failure can leave partial
changes; DeleteAll returns the acknowledged count with the error, and the
last command's outcome can remain unknown. A single SET is atomic at the server, but a lost response can
leave the caller unable to know whether it succeeded. Validation/encoding
failures send no write and preserve the previous value.

Stats.Entries covers the configured prefix and ignores expired items, observed
incrementally. Hits, Misses, Sets and Deletes count acknowledged operations
through this client only, including calls through its namespace views. Failed
Get due to a backend/codec error is not a miss. Counters survive deletion but
reset with a new client; Entries can already be nonzero after reconnecting.
Native expiration has no exact, reliable application-scoped counter here:
ExpirationsTracked is false and Expirations stays zero (unknown). The provider
never presents global INFO counters or lossy notifications as exact local data.

## Lifecycle and shared defaults

All methods are concurrency safe, including concurrent Close. The creator owns
Close; borrowed views share its lifetime. Close waits for the current bounded
operation, disconnects, and makes later storage/statistics calls return
ErrClosed before argument validation. It does not delete data. A new client with
the same address/database/prefix can read existing values; a different prefix
isolates data. Never close a client merely to clear a namespace; use DeleteAll.

```go
cache.SetDefault(c)
defer cache.SetDefault(nil)
shared, err := cache.Default()
if err != nil { return err }
// shared == c. Components borrow shared.Namespace("component").
```

Setting/replacing/clearing the default neither closes it nor transfers ownership.
Closing the published instance leaves a closed reference until the owner
explicitly clears or replaces it. Independent clients remain usable.

## Errors

| Error | Meaning |
| --- | --- |
| Cache sentinels | Shared invalid-key/TTL, not-found and closed behavior. |
| `ErrInvalidOptions` | Invalid typed settings or dynamic fields. |
| `ErrCodec` | Unsupported value, encode/decode failure, incompatible codec data. |
| `ErrCorrupt` | Invalid version or metadata envelope. |
| Backend error | Connection, authentication/ACL, command or timeout failure; never a cache miss. |

Errors support errors.Is/As. Backend error text names the operation but omits
raw server messages, which could echo credentials; the original cause remains
available through Unwrap/errors.As. No provider operation logs credentials or
option values. Get/All/Namespaces/Stats return zero/nil results on error.
Namespaces/Stats inspect metadata without decoding application values. Delete
also does not decode application values; GETDEL can remove malformed owned data
and then report ErrCorrupt, without counting it as a live successful deletion.

## Provider verification

The shared provider contract is exercised against real isolated Valkey containers.
Additional tests cover TLS/authentication, codecs, TTL, transport failures, key
isolation and cleanup after constructor failures. Tests fail when the container
runtime is unavailable. Developer commands and coverage instructions live outside
the public site in `internal/tooling/docs/developer/validation.md`.
