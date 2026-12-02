# slog Provider

`github.com/gomnium/gomnium/logger/slog` registers the `slog` Logger factory using
Go's `log/slog.JSONHandler` and `TextHandler`. It adds configuration and a native
attribute replacement policy; it does not implement serialization or a new engine.

## New and JSON quick start

```go
package main

import (
    "log/slog"
    "os"

    "github.com/gomnium/gomnium/logger"
    provider "github.com/gomnium/gomnium/logger/slog"
)

func main() {
    log, err := logger.New(provider.Name, provider.Options{
        Format: provider.JSON, Output: os.Stdout, Level: slog.LevelInfo,
    })
    if err != nil { panic(err) }
    log.Info("Application started", slog.String("component", "worker"))
}
```

Use `provider.New(options)` for direct construction, or `logger.New("slog", options)`
for registered construction. Both return `*slog.Logger` and validate identically.
Registration is case-insensitive; formats and attribute keys retain their values.
There is no map decoder: maps, untyped nil and other option types are rejected
by Registry. An application-owned writer and LevelVar benefit from typed options.

## Options

| Field | Type | Default | Meaning and validation |
| --- | --- | --- | --- |
| Format | Format | Text (`"text"`) | Empty selects Text; Text and JSON (`"json"`) only |
| Level | slog.Level | Info (0) | Fixed minimum; any native/custom numeric level accepted |
| LevelVar | *slog.LevelVar | nil | Optional application-owned atomic minimum; requires Level == 0 |
| Output | io.Writer | os.Stdout | Retained output; typed-nil values rejected |
| AddSource | bool | false | Native source output; JSON file/line/function, text file:line |
| RedactKeys | []string | nil selects defaults | Case-insensitive exact keys; non-nil empty disables key matching; empty entries invalid |
| DisableErrorRedaction | bool | false | Opt in to formatting error-valued attributes |

Defaults do not create output at import time. A zero LevelVar starts at Info;
initialize it with Set before construction for another starting level. Children
share their parent's level control. Distinct instances share controls only if
given the same pointer. No standard global logger is changed.

## Redaction

Default keys: password, token, authorization, secret, api_key, client_secret.
All matched values and error-valued attributes become `[REDACTED]`. Native
`ReplaceAttr` runs on resolved leaves, including preformatted With attributes.
Nested slog group structure is preserved; any sensitive group name redacts all
its leaves. Matching ignores key case, with no whitespace trimming or wildcards.
Options are snapshotted, so editing the input key slice after New has no effect.

Explicitly select extra or fewer keys using a non-nil `RedactKeys` slice; that
slice replaces the defaults rather than extending them. Keep default keys in
your slice if needed. `DisableErrorRedaction` independently permits error text.
Even a non-sensitive attribute named failure is redacted when its value is an
error. This avoids calling Error during native formatting. Error strings already
converted into ordinary string values require key matching or prior sanitization.

Values inside arbitrary maps/structs and custom JSON/String formatting are not
inspected. Messages and context values are not sanitized. LogValuer runs before
redaction and can execute application code or return nested groups; keys of those
groups/leaves participate in the policy. LogValuer errors/panics resolved by slog
remain subject to these same limitations. Redaction is not a secret-leak guarantee.

## Composition and shared policy

Combine independently constructed handlers with native slog.NewMultiHandler;
each keeps its own format/output/level. Construct each branch with the same
RedactKeys/DisableErrorRedaction policy. No policy is applied to sibling handlers
automatically; a raw third-party handler can receive unredacted records.
Derivation preserves each built-in branch's policy. See the complete
[pipeline factory](../README.md#multiple-destinations-and-per-destination-filtering).
The built-in provider remains a single-output factory; a custom registered
provider can compose several handlers without changing logger.New.

Prefer a safe error group such as code=upstream_unavailable and retryable=true
over disabling error redaction. Do not parse arbitrary error text into fields.
See [safe classification](../README.md#safe-error-classification).

## Native behavior and limits

Text and JSON use standard slog formatting, quoting, time/level/message fields,
group semantics and duplicate-key behavior. Only the exact LevelTrace value is
renamed TRACE for top-level level attributes typed as slog.Level; other custom
levels retain native names. Avoid user fields colliding with reserved top-level
keys such as level, time, msg and source. No wrapper captures callers. Native slog captures a PC even when
AddSource is false; source resolution/formatting is optional. Text naturally
omits the function name that JSON provides.

Context reaches native handlers without automatic field extraction. These
handlers ignore cancellation and arbitrary values. Use explicit attributes for
correlation. Any future provider can supply opt-in context enrichment itself.

One logger and its children share the native handler's write synchronization.
Applications must synchronize shared writers across independent handler families
and other writers. bytes.Buffer is suitable when read after all family writes
finish. Files, stdout, stderr and custom writers remain application-owned;
there is no Close, Flush, rotation, retention or file creation API. Do not close
outputs while logging continues. Log argument references remain caller-owned.

Native Logger methods discard writer errors. Handler.Handle returns them for
applications explicitly operating on records; no error callback or automatic
panic is added. Native MultiHandler collects returned errors and attempts the
remaining destinations, but slow handlers block and panics are not recovered.
Supplied writers stay application-owned even in a pipeline; children and
MultiHandler do not close them. Stop producers before explicit flushing/closing.
Managed destination Shutdown is a [future contract](../README.md#resource-ownership-and-graceful-shutdown),
not an implemented method. Invalid options wrap registry.ErrInvalidOptions with safe field
names. See [Logger error handling](../README.md#error-handling).

## Testing

Both formats and a composed pipeline run [loggertest](../README.md#testing), plus focused source, option,
resolution, writer failure/ownership and redaction tests. Native testing/slogtest
checks configured JSON and composed handlers; focused fan-out tests cover levels,
children, privacy, caller PCs, concurrency and joined errors. Run the shared module
gates and benchmarks documented in [Logger](../README.md#testing).
