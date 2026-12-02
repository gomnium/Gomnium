# Logger

`github.com/gomnium/gomnium/logger` constructs independent structured loggers using
Gomnium Registry factories. Applications receive a native `*slog.Logger`; the
provider contract is the standard `slog.Handler`, with typed factory options.
There is no manager, default instance, implicit output, or application service locator.

## Quick start: New

```go
package main

import (
    "log/slog"

    "github.com/gomnium/gomnium/logger"
    provider "github.com/gomnium/gomnium/logger/slog"
)

func main() {
    log, err := logger.New("slog", provider.Options{})
    if err != nil { panic(err) }
    log.Info("Application started",
        slog.String("application", "gomnium"), slog.Int("port", 8080))
}
```

The built-in provider defaults to text, Info, stdout and source disabled, with
sensitive keys and error-valued attributes redacted. Import aliases distinguish
the provider from `log/slog`. See [Getting Started](#logger-getting-started) and the
[slog provider options](slog/README.md).

## Architecture and provider registration

| Term | Responsibility |
| --- | --- |
| Logger provider | Constructs a configured logger through Registry |
| slog.Handler | Filters and processes structured records |
| Destination / sink | Sends records to a writer or transport |
| Pipeline | Combines shared policies and one or more destination handlers |

A provider may construct several destinations. No destination registry or second
logging interface is needed. See [Pipelines and Destinations](#logger-pipelines-and-destinations) for
composition, failure handling, ownership and the future extension contracts.

`Register[O](name, factory, decode)` and `MustRegister[O](...)` delegate directly
to Registry. Factories have signature `func(O) (*slog.Logger, error)`; the optional
decoder converts `map[string]any` to O. Both paths must validate options in the
factory. Registration stores no logger instances and must start no workers or I/O.

`Providers()` returns sorted canonical ASCII lowercase names. Provider names are
case-insensitive; duplicate names, even with different casing, are rejected.
Names and errors follow [Registry](../registry/README.md). `MustRegister` panics
only on registration failure and is intended for provider `init()` functions.
Normal imports and blank imports activate factories; typed options usually make
a normal import convenient. The built-in provider accepts only its typed Options,
so its blank import is useful when another application package supplies options.

`New(name, options)` calls the factory every time. `appLog` and `auditLog` are
application variable names, not Registry entries for live instances. Construct
both using `New("slog", differentOptions)`. Attach `With("logger", "audit")`
when records should include a logger name. Distinct calls have independent fixed
configuration. Writers and dynamic level controls are shared only when explicitly
supplied by the application. Inject the resulting logger into other components.
Logger never calls `slog.SetDefault` or changes the standard library default.

## Basic logging and levels

Use `Debug`, `Info`, `Warn` and `Error`, with native structured attributes or
alternating key/value arguments. `Warn` replaces Gofer's `Warning`. There is no
panic/fatal logging API or automatic process termination.

`logger.LevelTrace` is `slog.Level(-8)`, below Debug (-4). Emit it with
`log.Log(ctx, logger.LevelTrace, "details", attrs...)` or `LogAttrs`; the built-in
provider emits `TRACE` in both formats. Info is 0, Warn 4 and Error 8. Other
custom numeric levels retain native slog labels. A record is enabled when its
severity meets or exceeds the configured minimum.

Use `Enabled` before computing expensive arguments. Ordinary Go arguments are
evaluated before a logging call, even when disabled. Native `slog.LogValuer`
resolution and handler serialization are avoided for disabled records.

## Structured attributes, child loggers and groups

```go
workerLog := log.With(
    slog.String("component", "scheduler"), slog.String("job", "cleanup"))
workerLog.WithGroup("result").Info("Job completed", slog.Int("count", 12))
log.Info("Parent has no worker fields")
```

`With` inherits and adds attributes without changing its parent; `WithGroup`
qualifies subsequent fields. Logger introduces no extra attributes or duplication.
Native slog preserves repeated user keys, so applications should choose distinct
keys or groups. No mutable field maps are maintained. Attribute values such as
maps, pointers and slices remain application-owned; synchronize mutations and use
immutable snapshots where necessary. Handlers may resolve `With` attributes once
at derivation rather than on every record.

## Context logging

Use `DebugContext`, `InfoContext`, `WarnContext`, `ErrorContext`, `Log` or `LogAttrs`
with the request/job context. The original context reaches the handler. The native
text/JSON handlers do not extract context values or stop writes on cancellation.
Attach request_id, trace_id, span_id, component or job_id explicitly with `With`
or per-call attributes. There is no automatic context serialization, HTTP or
OpenTelemetry dependency.

## Caller information

Enable provider `AddSource`. Returning native loggers keeps application caller
attribution correct for direct calls and derived loggers. JSON includes source
file, line and function; native text includes file:line. Application wrappers must
follow Go's slog wrapping guidance to supply the proper record PC. Logger performs
no additional runtime caller lookup. Native slog itself captures a PC even when
source output is disabled; disabling source avoids its source resolution/formatting,
not that native PC capture.

## Timers

`timer := logger.StartTimer()` starts an independent immutable monotonic timer.
`timer.Elapsed()` returns `time.Duration`; log it with
`slog.Duration("duration", timer.Elapsed())`. Calls always measure from the same
start and never reset or emit logs. Copies and concurrent reads are safe. A zero
`Timer` returns zero. There are no timer goroutines or mutable logger timer fields.

## Dynamic levels

```go
var level slog.LevelVar // Info
log, err := logger.New("slog", provider.Options{LevelVar: &level})
if err != nil { return err }
worker := log.With("component", "worker")
level.Set(slog.LevelDebug)
worker.Debug("Enabled immediately")
```

`LevelVar` is application-owned and concurrency safe. All children of that logger
inherit it. Separate `New` calls stay independent unless given the same pointer.
Use `Level` for a fixed minimum; a nonzero `Level` together with `LevelVar` is
rejected as ambiguous. `LevelVar`'s current value wins when `Level` is zero.

## Handler composition and multiple destinations

Use native `slog.NewMultiHandler` with each destination's handler:

```go
log := slog.New(slog.NewMultiHandler(console.Handler(), structured.Handler()))
worker := log.With("component", "worker").WithGroup("job")
worker.Error("Job failed", slog.String("error_code", "upstream_unavailable"))
```

Construct both loggers with the same explicit privacy policy and separate outputs;
choose each minimum using its own Level or LevelVar. Native fan-out preserves
fields, groups, contexts and application caller PCs. It clones each record,
attempts other destinations after a returned error and joins handler errors.
It is synchronous; blocking or panicking handlers require their own safeguards.
See the [complete registered pipeline example](#multiple-destinations-and-per-destination-filtering).
No Gomnium composition wrapper or new provider API is added.

## Redaction

The built-in provider uses native `ReplaceAttr`. By default it replaces values
under password, token, authorization, secret, api_key and client_secret keys,
case-insensitively, with `[REDACTED]`. Sensitive group names redact every leaf in
the group. Nested slog groups, `With` fields and `WithGroup` fields retain their
structure. Error-valued attributes under any key are also redacted by default,
without calling their Error method. Configure `RedactKeys` and
`DisableErrorRedaction` deliberately; see [provider details](slog/README.md#redaction).

Key-based redaction does not inspect arbitrary maps, structs, JSON marshalers,
message text or error strings deliberately converted to strings under other keys.
`LogValuer` resolves before replacement and may run application code. It may
produce a group whose leaves are redacted; evaluation itself is not prevented.
This policy reduces accidental disclosures and cannot guarantee secrets never leak.
Never dump requests, headers or complete configuration objects automatically.
Custom providers must document their redaction policy; it is not enforced by the
factory layer. Native MultiHandler does not sanitize records before fan-out:
apply the selected policy to every branch, including future collectors.

Keep error-value redaction enabled and emit controlled metadata such as
`slog.Group("error", slog.String("code", "deadline_exceeded"))`. Choose codes from
known classifications, not parsed error messages. This is tested across JSON/text
fan-out. See [redaction boundaries and safe errors](#shared-redaction-boundaries).

## Custom providers

Use an existing or custom `slog.Handler` and return `slog.New(handler)` from a typed
factory. There is no second logging interface to implement. See the complete
[Custom Providers guide](#custom-logger-providers) for construction and registration.
Handlers must obey native slog concurrency, group, record ownership and context
contracts. Provider initialization must register factories only. No Logrus, Zap
or Zerolog types enter the application API.

## Concurrency and ownership

Native text/JSON handlers serialize writes across one logger and its children.
An ordinary `bytes.Buffer` is therefore usable for that family if read only after
writes finish. Independent instances have independent locks: when sharing a
writer between families, or with non-logger writes, supply a concurrency-safe
writer. No global hot-path mutex is introduced. The application owns writer
closing, flushing and lifecycle; Logger has no Close or background workers.
Native multi-handler fan-out offers no global order or atomic multi-output write.
Stop producers before closing their outputs. The [optional future ownership
contract](#resource-ownership-and-graceful-shutdown) specifies one
explicit Shutdown owner per resource without adding a v1.1 lifecycle API.

## Error handling

`New` rejects nil loggers and loggers with a nil handler returned successfully
by a factory with `logger.ErrInvalidProvider`. Typed-nil handler values are also
rejected using constructor-time reflection. Factories remain responsible for
validating nested handler graphs; New does not introspect arbitrary wrappers.
Registry errors include `ErrInvalidName`, `ErrInvalidFactory`, `ErrDuplicate`,
`ErrNotFound` and `ErrInvalidOptions`; factory/decoder causes remain available
through `errors.Is`/`errors.As`. Built-in invalid format, conflicting level
configuration, empty redaction key and typed-nil writer errors wrap
`registry.ErrInvalidOptions` with value-free field diagnostics.

Standard slog logging methods return no error and discard handler/write errors.
Logger adds no automatic panic or fallback logging. Handler panics are not recovered. Applications requiring delivery
acknowledgments can call `log.Handler().Handle(ctx, record)` directly and inspect
its error; they then own Enabled checks and correct record time/PC. External
handlers can expose their own delivery/error reporting. Logger promises no durable
or remote delivery and implements no rotation, retention or log shipping.
Synchronous writer acceptance and asynchronous queue admission are different from
remote delivery. Future handlers need bounded retries/queues, explicit observation
and shutdown; never report failures recursively through the same pipeline. See
[delivery failures](#delivery-failures-and-observation) and the
[file/email/database/OpenTelemetry roadmap](#future-destinations-and-scope).

## Testing

`logger/loggertest.Run` is the public format-neutral provider contract suite.
A provider supplies a fresh logger configured with the given LevelVar/source
option and a decoder returning normalized `loggertest.Entry` snapshots. It checks
levels, filtering, fields/groups, children, contexts, independence, concurrency,
source, recommended redaction and timers. Built-in JSON, text and a native
multi-handler pipeline run it. LogValuer may resolve per destination; the suite
requires no resolution for disabled logs and resolution for enabled logs.
Standard testing/slogtest additionally checks configured JSON/composed handlers
and the test-only forwarding handler. Focused tests cover mixed levels, per-branch
redaction, record isolation and joined delivery errors.
Registration/blank imports, invalid options, error propagation, writer ownership,
resolution and JSON function attribution have additional focused tests. All
examples in these guides have compile-checked counterparts in example_test.go.

```sh
make verify MODULE=logger
make coverage MODULE=logger
make verify
```

Production coverage includes logger and logger/slog; loggertest and private test
fixtures are excluded from instrumentation while their tests still run. Each
production package must exceed 90% meaningful statement coverage. No Docker is
needed. Benchmarks cover disabled Debug, Info, structured attributes and children
in both formats: `go test ./logger/slog -run '^$' -bench . -benchmem`.

## Migration from Gofer

Original references: [Gofer source](https://github.com/patrickascher/gofer/tree/master/logger)
and [Gofer documentation](https://patrickascher.github.io/gofer/reference/go/logger/).
The local legacy source, tests, docs and consumers were reviewed read-only.

| Gofer feature | Gomnium | Decision and reason |
| --- | --- | --- |
| Register live Provider | Register typed factory via Registry | Replaced; registration starts no runtime instance |
| Get named shared Manager | New(provider, options) | Replaced; explicit independent construction and injection |
| Provider.Log(Entry), Manager | Native slog.Handler and *slog.Logger | Modernized; reusable Go ecosystem contract |
| Entry, Fields.Map | slog.Record, slog.Attr | Replaced; native typed structured values |
| TRACE | LevelTrace with Log/LogAttrs | Preserved as custom level, consistently rendered TRACE |
| DEBUG, INFO, ERROR | Debug, Info, Error | Preserved with native slog levels |
| WARNING | Warn | Modernized using the standard spelling |
| PANIC / Logrus panic side effect | Explicit application behavior | Removed; logging never crashes the application |
| WithFields | Logger.With and WithGroup | Modernized; fields inherit rather than replace previous fields |
| WithTimer | StartTimer, Elapsed and slog.Duration | Replaced; explicit repeatable measurements without logger mutation |
| SetCallerFields | Options.AddSource | Modernized; correct native attribution, fixed per instance |
| SetLogLevel | Level or application-owned LevelVar | Modernized; atomic dynamic control inherited by children |
| manager.New | Independent New or derived With | Replaced; choose separate configuration or inherited fields explicitly |
| Logrus provider / exposed Instance | Built-in slog provider | Replaced; standard library, no new dependency |
| Global registry prefix logger_ | Module-scoped Registry | Replaced; no application-wide service locator |

Gofer's documentation claims Debug as the default; its manager's zero numeric
level was also Debug. Gomnium intentionally defaults to Info. Legacy manager
setters were unsynchronized; New shallow-copied field references, WithFields
replaced earlier fields, and the timer's attempted reset occurred on a value
receiver. Gomnium uses immutable derivation, native synchronized controls and an
explicit non-resetting timer. Existing imports and numeric level values require
migration; source compatibility is not a goal. The existing indirect Logrus
dependency elsewhere in the repository is unrelated to this module.


## Detailed reference

- [Logger Getting Started](#logger-getting-started)
- [Custom Logger Providers](#custom-logger-providers)
- [Logger Pipelines and Destinations](#logger-pipelines-and-destinations)

## Logger Getting Started

Import `github.com/gomnium/gomnium/logger` and alias the provider package to avoid
confusion with standard `log/slog`. The normal provider import registers its
factory; there are no connections, workers or file opens during import.

```go
package main

import (
    "log/slog"
    "os"

    "github.com/gomnium/gomnium/logger"
    provider "github.com/gomnium/gomnium/logger/slog"
)

func main() {
    var level slog.LevelVar
    log, err := logger.New("slog", provider.Options{
        Format: provider.JSON, Output: os.Stdout, LevelVar: &level,
    })
    if err != nil { panic(err) }
    worker := log.With(slog.String("component", "scheduler"),
        slog.String("job", "cleanup"))
    worker.Info("Job started")
    timer := logger.StartTimer()
    // Execute the operation.
    level.Set(slog.LevelDebug)
    worker.Debug("Job completed", slog.Duration("duration", timer.Elapsed()))
}
```

Use Text or zero Format for local human-readable output. JSON emits one object
per record for container outputs. Defaults include key-based and error-value
redaction; inspect the [provider options](slog/README.md#options) before changing
them. No logger becomes the application's global default.

Create `appLog` and `auditLog` with separate New calls and options. Pass the chosen
instance to consumers; give both the same LevelVar only if you intend shared
runtime filtering. The application owns output synchronization, flushing and
closing. There is no mandatory singleton or framework lifecycle hook.

Runnable examples live in `logger/example_test.go`:

```sh
go test ./logger -run '^Example' -v
make verify MODULE=logger
make coverage MODULE=logger
make verify
```

Continue with [fields and groups](#structured-attributes-child-loggers-and-groups),
[contexts](#context-logging), [migration](#migration-from-gofer)
and [Custom Providers](#custom-logger-providers).


### Multiple destinations

Construct built-in console and JSON handlers using a shared privacy policy, give
each its own Level or LevelVar, then compose their Handler values with native
slog.NewMultiHandler. Child attributes/groups and application caller PCs survive
fan-out. The complete [registered pipeline example](#multiple-destinations-and-per-destination-filtering)
compiles and is exercised by ExampleNew_multiDestination. No new Gomnium
composition interface or mandatory global logger is needed.

### Safe error classification

Keep default error redaction. Select fixed classifications using known errors.Is
checks and log structured codes instead of raw error strings:

```go
code := "operation_failed"
if errors.Is(err, context.DeadlineExceeded) { code = "deadline_exceeded" }
log.Error("Operation failed", slog.Group("error", slog.String("code", code)))
```

This fragment uses standard context/errors/log/slog imports and is exercised by
ExampleNew_safeError. It does not parse or publish the original error message.
Use application-approved codes; messages and arbitrary object internals remain
outside key-based redaction. Apply the policy to every destination.

### Ownership and delivery

Stop producers and await logging calls before explicitly flushing/closing writers
you own. Native loggers, child loggers and MultiHandler do not close resources.
Native Logger methods discard handler errors; a failing returned error does not
stop other destinations, but slow handlers still block. There is no guaranteed
remote delivery or durable audit transaction. Review [pipeline failures,
shutdown and future destinations](#logger-pipelines-and-destinations) before integrating a transport.

## Custom Logger Providers

Use Go's `slog.Handler` as the common provider capability. A factory returns
`*slog.Logger`; application calls stay native regardless of the selected provider.
No additional Gomnium Manager or record-processing engine is required.

### Define options and a factory

This complete program defines, registers and uses a minimal custom provider:

```go
package main

import (
    "io"
    "log/slog"
    "os"

    "github.com/gomnium/gomnium/logger"
    "github.com/gomnium/gomnium/registry"
)

type Options struct { Output io.Writer }

func New(o Options) (*slog.Logger, error) {
    if o.Output == nil { return nil, registry.ErrInvalidOptions }
    return slog.New(slog.NewTextHandler(o.Output, nil)), nil
}

func main() {
    if err := logger.Register("custom", New, nil); err != nil { panic(err) }
    log, err := logger.New("custom", Options{Output: os.Stdout})
    if err != nil { panic(err) }
    log.Info("Custom provider ready")
}
```

This minimal example delegates the handler contract to Go and does not implement
the built-in provider's redaction. A production provider should validate typed-nil
writers, document its privacy policy and require usable dependencies. For a new
logging engine, implement Enabled, Handle, WithAttrs and WithGroup according to
[slog.Handler](https://pkg.go.dev/log/slog#Handler), then return `slog.New(handler)`.

### Registration and construction

In a separately importable provider package, place
`logger.MustRegister("custom", New, nil)` in `init()`. Applications can activate it
by normal or blank import. Imports must register only factories; construction
and resource acquisition happen in New, with partial cleanup on errors.
Factories and optional decoders must support concurrent calls. Validate decoded
and typed options in the factory. Reuse Registry's typed optional map decoder
argument rather than a second registry. Provider errors should support errors.Is.

Register stores a typed constructor, not a logger or mutable configuration.
Each New invocation must return an independent usable logger. A successful nil
logger or logger with a nil/typed-nil handler is rejected with logger.ErrInvalidProvider.
Factories must validate every nested branch before composing; New does not
recursively inspect wrappers or native MultiHandler children. Provider names are canonical,
case-insensitive Registry names; option values and fields are not normalized.

### Handler and ownership contract

A handler must be concurrency safe across Handle/Enabled and derived loggers,
preserve contexts and application caller PCs, and follow native record/attribute
ownership rules. Derivation cannot mutate parents. Disabled messages must avoid
resolution/serialization. Use native handlers whenever possible. If wrapping a
handler, wrap WithAttrs and WithGroup as well so policy persists for children.

Document formats, levels (including LevelTrace rendering), dynamic level lifetime,
source support, groups, redaction/evaluation, output errors and resource ownership.
Avoid copying LevelVar; retain a pointer when sharing is intended. Native Logger
methods discard Handle errors. Custom delivery observation must respect that
model and must not automatically panic or terminate. The simple factory layer
introduces no Close contract; lifecycle remains application/provider-specific.

### Pipelines, privacy and delivery

A provider constructs a logger; a destination sends records; a handler processes
them; a pipeline composes policies and handlers. Use native slog.NewMultiHandler
rather than another factory registry or logging interface. Its per-destination
Enabled checks allow different levels, and native children/groups preserve caller
PCs. Returned failures do not prevent later destinations; Handle joins errors
that standard Logger methods discard. Blocking handlers and panics are not isolated.

Every destination must enforce the intended privacy policy, including inherited
fields. Console ReplaceAttr does not sanitize sibling/remote handlers. Use the
[safe pipeline factory](#multiple-destinations-and-per-destination-filtering)
as the built-in example. Custom providers must document redaction before encoding,
queueing and error callbacks. Cloning a Record does not deep-copy object values;
handlers must not mutate borrowed slices or referenced application objects.
LogValuer can be evaluated independently by each destination.

Keep external resources application-owned or return an explicit owner from a
future provider-specific managed constructor. Logger.New continues returning only
*slog.Logger and never owns resource shutdown. The proposed optional
Shutdown(context.Context) error contract, failure observation, bounded queues and
[file/email/database/OpenTelemetry roadmap](#future-destinations-and-scope)
are described in [Pipelines and Destinations](#logger-pipelines-and-destinations). These future transports,
workers, lifecycle types and metrics are not implemented. Ordinary slog output is
operational logging, with no durable or transactional audit guarantee.

### Contract tests

Call `loggertest.Run(t, factory)` from the provider's tests. The factory receives
`*slog.LevelVar` and an AddSource flag; configure these plus the recommended
sensitive-key/error policy. Return a fresh logger and a snapshot function decoding
its output to `[]loggertest.Entry`. Groups use dotted keys, primitive values use
strings and source is file:line. Snapshots are read only after writes complete;
choose isolated buffers and report unexpected duplicate fields in your decoder.
Native duplicate user keys remain permitted; the suite emits distinct keys.

The suite is format-neutral and checks basic levels, filtering and inheritance,
fields/groups, context methods, independent configurations, source, recommended
redaction, concurrent writes/level changes and timers. Test exact context forwarding,
registration, invalid options, cleanup, writer errors and provider-specific
formatting separately. Custom slog.Handler implementations must also use the
standard `testing/slogtest.TestHandler` or `Run` checks with decoded nested groups;
do not copy that suite. Compose configured handlers and test per-branch levels,
redaction, sources, context propagation, record isolation and joined failures.
Concurrent destinations can emit different record orders. The public contract
allows per-destination LogValuer resolution while enforcing no disabled resolution.
Run real integration tests if a future provider requires
external resources; the built-in slog provider requires none.

See the executable custom-provider example in `logger/example_test.go`, the
built-in tests in `logger/slog/slog_test.go`, and
[Logger verification commands](#testing).

## Logger Pipelines and Destinations

Gomnium Logger v1.1 keeps the Registry factory and native `*slog.Logger` API.
Console and application-owned file writers work today. Email, database, managed
files and remote exporters are future integrations; no transport, queue, worker,
managed-resource type or delivery-metrics API is implemented by this module.

### Architecture and extension points

| Responsibility | Extension point | Ownership |
| --- | --- | --- |
| Logger provider | Typed factory registered with logger.Register/MustRegister | Constructs an independent logging configuration; imports register factories only |
| Logger construction | logger.New(name, options) | Returns a native *slog.Logger; stores no running instance |
| Application logging | Native slog methods, Attr, Record, With and WithGroup | Caller supplies context and immutable/synchronized values |
| Handler | slog.Handler | Filters/processes records; preserves context, caller PC and derivation policy |
| Destination / sink | A handler plus its output/transport, or a writer under a formatting handler | Application or an explicitly selected future resource owner |
| Pipeline | Native handler composition plus filtering/redaction policies | One constructed configuration, independent of other New calls |

An output is not automatically a Gomnium provider. A single provider can construct
a pipeline with several destinations. Use the existing Registry for that factory;
there is no destination registry, global pipeline or second logging interface.
A preconfigured third-party handler can also be used with `slog.New` directly.

### Multiple destinations and per-destination filtering

Use the native [slog.NewMultiHandler](https://pkg.go.dev/log/slog#NewMultiHandler)
available in Go 1.27 (also compatible with Gomnium's Go 1.26 minimum). No Gomnium
composition helper is necessary. This complete application registers a pipeline
factory, preserves secure defaults on both outputs and gives JSON its own level:

```go
package main

import (
    "io"
    "log/slog"
    "os"

    "github.com/gomnium/gomnium/logger"
    provider "github.com/gomnium/gomnium/logger/slog"
    "github.com/gomnium/gomnium/registry"
)

type PipelineOptions struct {
    Console, Structured io.Writer
    RedactKeys []string // nil: defaults; non-nil empty: explicitly disable keys
}

func NewPipeline(o PipelineOptions) (*slog.Logger, error) {
    if o.Console == nil || o.Structured == nil {
        return nil, registry.ErrInvalidOptions
    }
    common := provider.Options{RedactKeys: o.RedactKeys, AddSource: true}
    consoleOptions := common
    consoleOptions.Output = o.Console
    console, err := provider.New(consoleOptions)
    if err != nil { return nil, err }
    structuredOptions := common
    structuredOptions.Output = o.Structured
    structuredOptions.Format = provider.JSON
    structuredOptions.Level = slog.LevelError
    structured, err := provider.New(structuredOptions)
    if err != nil { return nil, err }
    return slog.New(slog.NewMultiHandler(console.Handler(), structured.Handler())), nil
}

func main() {
    if err := logger.Register("application", NewPipeline, nil); err != nil { panic(err) }
    log, err := logger.New("application", PipelineOptions{
        Console: os.Stdout, Structured: os.Stderr,
    })
    if err != nil { panic(err) }
    worker := log.With("component", "worker").WithGroup("job")
    worker.Info("Job started") // console only
    worker.Error("Job failed", slog.String("password", "private"),
        slog.Group("error", slog.String("code", "upstream_unavailable"),
            slog.Bool("retryable", true))) // both outputs, password redacted
}
```

Each built-in destination validates options, including typed-nil writers, and
snapshots the key policy. No resources are acquired here: the application supplied
the writers. A provider package normally uses MustRegister in init. Options,
factory and registration in this example are application definitions, not new
Gomnium APIs. The executable counterpart is ExampleNew_multiDestination.

MultiHandler is enabled if any child is enabled. It checks each destination's
minimum separately; give each a distinct `*slog.LevelVar` for independent runtime
filtering or deliberately share one. A change concurrent with a log call may be
observed at different points by different destinations; there is no atomic
cross-destination configuration snapshot. `With` and `WithGroup` reach all
branches, and the native application caller PC is preserved. Source output remains
a per-handler option; native text shows file:line, JSON adds function.

### Record isolation and concurrency

Native MultiHandler clones a record for each enabled destination. A custom handler
must clone a record before changing or retaining it, and must not mutate borrowed
attribute/group slices. Record cloning does not deep-copy arbitrary maps, slices,
pointers, or objects stored inside attribute values. Keep those values immutable
or synchronize their use; cloning is not isolation from a malicious handler.
Wrappers must preserve policy in Enabled, Handle, WithAttrs and WithGroup.

Each native formatting handler serializes its own writes. Distinct destinations
or logger families sharing a writer need application synchronization. Concurrent
calls can interleave differently across destinations: identical event sets do not
imply identical order. There is no global write lock, atomic multi-output write or
cross-destination transaction. LogValuer may run separately in each enabled
branch, sometimes at With time; implementations must be safe, repeatable and
free of externally visible side effects. Disabled records are not resolved.

### Shared redaction boundaries

Share one application privacy policy when constructing every branch, as above.
Nil RedactKeys uses password, token, authorization, secret, api_key and
client_secret; case-insensitive matching and error-value redaction stay enabled.
A non-nil empty slice deliberately disables key matching only. Error-value
redaction remains enabled unless separately disabled. Do not lose the nil/empty
distinction while copying configuration. Each built-in handler owns an immutable
snapshot, including policy on inherited fields and nested groups.

MultiHandler is a router, not a sanitizer. A redacted console branch does not
sanitize the original record seen by another branch. Appending a raw handler,
collector or error observer can disclose attributes even if the console is safe.
The documented pipeline therefore constructs **every** output with the same
policy. Future destination providers must enforce the selected policy before
serialization, queuing, export and diagnostic callbacks, including With fields.
A pipeline factory should reject branches unable to enforce it unless a reviewed
sanitizing handler covers that branch explicitly. Such a general sanitizing
wrapper is not implemented here; never silently substitute an unredacted output.
Third-party handlers do not inherit the built-in ReplaceAttr callback automatically.

Key redaction works on slog leaves and nested slog groups, including sensitive
group names. It does not inspect arbitrary maps/structs, marshaler output or
message strings. ReplaceAttr runs after LogValuer resolution; application code
can execute before redaction. Raw error objects are redacted by default, but
error text converted to a string under an unrelated key may leak. These limits
apply independently at every destination. See [provider redaction](slog/README.md#redaction).

#### Controlled error information

Keep default error-value redaction. Publish explicit safe codes/classifications
and booleans instead of arbitrary error strings. For example, a known timeout can
be logged as `slog.Group("error", slog.String("code", "deadline_exceeded"),
slog.Bool("retryable", true))`. The error group contains controlled fields, not
an error value, so useful metadata survives the default policy on every branch.
Use errors.Is against known sentinel errors when selecting a fixed code; do not
parse messages or copy arbitrary error text into the code. Application messages
must also be safe. See the tested ExampleNew_safeError and
[Getting Started](#safe-error-classification).

### Delivery failures and observation

The current built-in handlers deliver synchronously to their writers. Native
MultiHandler invokes enabled destinations sequentially; latency includes each
one. A returned error is collected and later destinations are still attempted.
Direct `Handler.Handle` returns joined errors supporting errors.Is. Native Logger
methods discard that return value. A successful write only means the writer
accepted bytes; it is not proof of durable storage or remote receipt.

When a destination is unavailable, the current pipeline attempts each enabled
writer once for that event. There are no implicit retries, queues or fallback
sends. A blocking handler delays subsequent handlers and the logging caller. A
handler panic is not recovered by MultiHandler and can prevent subsequent calls.
Future transports must bound blocking and contain their own expected failure
conditions. Handler errors and observer callbacks must never log recursively
through the same failing pipeline; use a separate bounded reporting channel or
application-owned metrics. Redact diagnostic payloads as carefully as log records.

Applications needing synchronous error observation can work at the handler level:
check Enabled, build a Record with the desired time/caller PC, then inspect Handle's
error. That error reports handler processing, not a delivery guarantee. Wrappers
can observe errors and maintain counters, but must forward Enabled, WithAttrs
and WithGroup correctly and preserve contexts. This module adds no observer API.

A future asynchronous handler must publish queue capacity, overflow/drop/block
policy, bounded retry count and backoff, transport timeouts, shutdown/drain budget,
failure reporting and delivery guarantees before implementation is accepted.
Queue admission is distinct from remote delivery. Retained records must be cloned
and referenced values encoded/snapshotted safely. Never add an unbounded queue or
retry forever. Appropriate future read-only metrics include accepted, attempted,
failed, dropped/rejected and queue depth/capacity, with bounded reason categories
and no raw payload, secret, high-cardinality key or error-message labels. None of
these metrics or asynchronous behaviors is implemented in Logger v1.1.

### Resource ownership and graceful shutdown

Current native console handlers, MultiHandler and *slog.Logger need no lifecycle
method. The application owns supplied writers and must flush/close them explicitly
once. A child logger borrows the same resources and never owns an independent
close. Stop producers and wait for their logging calls before closing a file or
buffer. MultiHandler does not discover, flush or close resources.

#### Future optional Shutdown contract (not implemented)

Managed destinations should expose an explicit owner separately from the logger.
The narrow proposed operation is `Shutdown(context.Context) error`; ordinary
handlers need not implement it. A managed constructor must return its ownership
handle, or receive an application-owned resource through options. A Registry
factory returning only *slog.Logger must not hide acquired workers/resources with
no shutdown handle. Keep logger.New unchanged; no generic owner interface/type,
managed constructor or Shutdown helper is exported by Logger v1.1.

Before adding a managed destination, apply these rules:

1. The constructing application owns one handle per resource, with deliberate
   ownership when several handlers share it. The pipeline does not infer ownership
   by reflection. Only that owner releases a resource, once; derived handlers borrow.
   Caller-owned writers/connections remain open unless ownership was explicitly
   transferred in the destination's own constructor contract.
2. Shutdown with an already-cancelled context leaves admission unchanged. Once
   started, it closes admission atomically and is idempotent with concurrent calls:
   they observe one transition and the same final cleanup error. A caller deadline
   bounds its wait, not duplicate cleanup. Later callers can wait for completion.
3. Accepted work drains within a configured finite budget, including bounded
   transport timeouts and retries. At budget exhaustion, account for unsent/dropped
   work and release owned resources safely. Cancellation must not cause double
   close; implementations must state any cleanup that cannot be interrupted.
4. Logging concurrent with shutdown must not use closed resources or panic.
   Rejected records return a documented closed-state handler error and increment
   a bounded rejection metric if available. Logger methods still discard errors;
   applications requiring observation must use the destination's explicit channel.
5. Final errors expose drain/flush/close failures without sensitive records.
   Stop application producers first, await them, then shut down each unique owner
   with a bounded context and handle errors. Never call synchronous Shutdown from
   a destination's own worker or failure callback.

Shutdown should include final flush/drain/close for owned resources. A separate
Flush operation is deferred until a real application needs flushing while keeping
a destination open; it would need explicit concurrency and acknowledgment
semantics. Wrapping an arbitrary io.Writer cannot enforce cancellation of a
blocking Write or Close. Do not promise deadlines that the underlying transport
cannot honor. No lifecycle goroutines are introduced by this design document.

### Future destinations and scope

#### File

Use an application-provided file writer today; the application chooses when to
open, flush, sync (if required) and close it. Buffer flush and successful Write do
not imply fsync/durability. A future separately imported managed file provider may
handle rotation and retention through an appropriate maintained library, with
explicit ownership and shutdown. No file management is implemented now.

#### Email and alerting

Email is primarily an alerting destination. A future handler must specify minimum
severity, rate limits, deduplication, batching/digests, transport timeouts, bounded
queues, overflow policy, retry/backoff limits and sensitive-data filtering. Sending
mail synchronously would block the logging call and must be explicitly documented;
prefer an explicitly managed bounded delivery mechanism when justified. No SMTP
implementation or mail dependency is present. Alert escalation and business policy
remain application responsibilities.

#### Database

Searchable operational logs can be useful, but a database destination needs
prepared statements, schema ownership, batching, connection ownership, backpressure,
finite retry semantics and shutdown flushing. Isolate failures without recursively
logging the destination's own SQL operations through itself. A dedicated provider
should accept an explicitly owned/injected client; Logger must not depend on
Gomnium's deferred Database module. No database driver or implementation is added.

#### OpenTelemetry and remote collectors

Use established slog bridges such as OpenTelemetry's
[otelslog handler](https://pkg.go.dev/go.opentelemetry.io/contrib/bridges/otelslog)
with native handler composition. Applications choosing one own its SDK/exporter
configuration and lifecycle. Review its privacy processing before adding it to a
pipeline; console ReplaceAttr does not sanitize the bridge's input. Gomnium adds
no SDK dependency, collector client or custom OTLP protocol implementation.

#### Operational logging, alerting and auditing

Operational logs help diagnose behavior and can be filtered, dropped or unavailable.
Alerting adds controlled delivery, rate policy and escalation. Compliance-critical
audit records require a separate reviewed durable/transactional persistence model,
retention and access policy. Naming a logger "audit" provides none of those
properties. Ordinary slog calls and multi-output fan-out offer no exactly-once,
durable or transactional guarantee.

### Verification

Both the public loggertest suite and standard testing/slogtest run against composed
built-in handlers. Focused tests exercise mixed levels, independent level changes,
source PCs, inherited/grouped fields, per-branch privacy, nil/empty policies,
concurrency, record isolation and joined destination failures. Custom handlers
should additionally run testing/slogtest rather than reimplement its checks.

```sh
make verify MODULE=logger
make coverage MODULE=logger
make verify
go test ./logger/slog -run '^$' -bench . -benchmem
```

Logger unit tests require no Docker. Production coverage excludes loggertest and
private fixtures but executes their selected tests. Managed email/database/file
integration tests belong to the future providers when separately authorized.
