# Provider development

Use the [Cache contract](../../../../cache/README.md#create-your-own-provider).
Provider packages register factories, never instances, during init. Typed options
and optional map decoding use Registry. Registration does not open connections
or start workers; constructors own partial cleanup and callers own Close.

Keep `cache/cachetest` externally importable. Run it against each implementation,
including real Valkey containers. The suite checks namespaces, case sensitivity,
TTL, snapshots, statistics, invalid input, defaults, concurrency and Close.

Retain the [Registry fixtures](../../../../registry/internal/testing/README.md)
and [Cache blank-import test](../../../../cache/internal/registration/registration_test.go).
These are private test infrastructure and are excluded from public documentation.
See [validation commands](validation.md).

Logger returns native `*slog.Logger` from typed factories and uses `slog.Handler`
as its provider capability. See [custom providers](../../../../logger/README.md#custom-logger-providers)
and run the public `logger/loggertest` suite for each supported output format.
Keep registration-only imports, explicit writer ownership and independent level
controls. Run scoped verification/coverage followed by full `make verify`;
loggertest and private testing fixtures are excluded from production coverage.

Logger v1.1 uses native slog.NewMultiHandler for destination pipelines. Apply
privacy policy to every branch; a console handler does not sanitize sibling
collectors. See [pipelines](../../../../logger/README.md#logger-pipelines-and-destinations) for per-destination
filtering, errors, shared resource ownership and the precise deferred Shutdown
contract. Use standard testing/slogtest alongside loggertest for custom handlers;
allow LogValuer resolution per branch and no global cross-destination order.
No managed transports or lifecycle/metrics API are implemented yet.
