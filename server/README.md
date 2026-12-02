# Server

`github.com/gomnium/gomnium/server` assembles an instance-owned application from
the existing Config, Logger, Database, Cache, Router, Controller, Auth, Locale,
Mailer and Scheduler modules. It owns HTTP hosting and explicitly managed
resource lifetimes. Every module remains usable independently.

## Quick start

This complete `main.go` uses the API compile-checked in `example_test.go`.
The runnable fixture is `server/testdata/minimal/main.go`, with `config.yaml`
beside it (build from the repository root, run from that directory):

```go
package main

import (
    "context"
    "errors"
    "log"

    "github.com/gomnium/gomnium/controller"
    "github.com/gomnium/gomnium/server"
)

type GreetingController struct{}

func (*GreetingController) Hello(c *controller.Context) error {
    return c.JSON(200, map[string]string{"message": "Hello from Gomnium"})
}

func run(ctx context.Context) (result error) {
    app, err := server.NewFromFile("config.yaml")
    if err != nil { return err }
    defer func() {
        result = errors.Join(result, app.Shutdown(context.Background()))
    }()
    if err = app.Init(ctx); err != nil { return err }

    // Construct application services from app.Database/app.Cache here.
    ctrl := &GreetingController{}
    if err = app.Router().GET("/api/hello", controller.Action(ctrl.Hello)); err != nil {
        return err
    }
    if err = app.SetPublicConfig(map[string]any{
        "appName": "Example",
        "features": map[string]bool{"registration": false},
    }); err != nil { return err }
    return app.Run(ctx)
}

func main() {
    if err := run(context.Background()); err != nil { log.Fatal(err) }
}
```

Minimal `config.yaml` (an expanded, tested example is in `server/testdata/config.yaml`):

```yaml
app:
  name: Example
  environment: development
server:
  host: 127.0.0.1
  port: 8080
  shutdown_timeout: 20s
  banner:
    enabled: true
    style: auto
    color: auto
    show_components: true
http:
  public_config_path: /frontend.json
cache:
  default: main
  providers:
    main:
      provider: memory
      options:
        gc_interval: 5m
```

New validates without opening infrastructure. Init constructs dependencies once;
application code then registers routes and Scheduler jobs. Run finalizes routing,
starts managed services and handles SIGINT/SIGTERM or context cancellation. Always
arrange Shutdown for setup errors before Run. Instances cannot restart after stop
or failure; construct another instance.

## References

- [Public API](#server-api)
- [Configuration and typed construction](#application-configuration)
- [Initialization, rollback and ownership](#initialization-and-resource-ownership)
- [Provider configuration, Database and Cache](#database-cache-and-provider-configuration)
- [Router, Controller, Grid and Auth/RBAC](#router-controller-grid-and-authrbac)
- [Static, SPA, embed.FS and Locale hosting](#static-files-spa-and-embedded-hosting)
- [Optional services, Mailer queues and Scheduler](#optional-application-services)
- [Public frontend configuration](#public-frontend-configuration)
- [HTTP operations, health, shutdown and banner](#http-health-shutdown-and-startup-output)
- [Migration from Gofer Server](#migration-from-gofer-server)

There is no Server singleton, service locator, reflective Controller construction,
automatic migration, catalog publication, implicit application endpoint or frontend
runtime. Configuration contains private credentials; never marshal or log it.
Original framework code follows the root MIT license.

## Bold startup banner

The approved six-row GOMNIUM block logo uses a horizontal cyan → blue → purple
truecolor gradient when advertised by the terminal, with bright ANSI and
monochrome fallbacks. `server.banner.style` selects auto/large/compact/plain;
`color` selects auto/on/off; `show_components` controls observed component rows.
Auto uses measured terminal width and UTF-8 hints, and emits compact plain ASCII
for redirected output. NO_COLOR disables styling. No service initialization,
probes, route listing or private configuration is part of rendering.

See [the complete logo and terminal examples](#startup-banner).
`RenderBanner(writer, BannerInfo, BannerConfig)` is the standalone presentation
API; `app.WriteBanner(writer)` supplies a safe snapshot and remains the explicit
manual rendering operation. Automatic output still occurs only after successful
startup and actual listener binding.

## Application logos

Keep the default Bold Gomnium logo, or select exactly one custom source:

```yaml
server:
  banner:
    enabled: true
    style: auto
    color: auto
    logo:
      file: assets/logo.txt
      color: gradient
    subtitle: Management Platform
    show_components: true
```

For Go artwork, set `cfg.Server.Banner.Logo = server.CustomLogo{Text: artwork}`
before New. For embedded assets, set Logo.File to a resource name and pass
`Options.BannerFS: assets` with your embed.FS or trusted os.Root.FS. Init snapshots
that one bounded UTF-8 file before initializing infrastructure; the renderer never
reads it. No custom source retains the built-in artwork.

A custom banner always ends with **Built with Gomnium · gomnium.dev** (a hyphen
replaces the middle dot in plain ASCII). The credit remains in monochrome and is
muted with a small cyan framework-name accent when colors are enabled. Custom
artwork that does not fit falls back to an application-name banner; no logo line
is truncated. See [custom branding, validation and fallbacks](#custom-application-branding).

## Startup confirmation and package registration

Start waits for the HTTP accept handshake before publishing Running or printing a
ready banner. Native deadline-capable TCP/Unix listeners validate acceptance with
an expired-deadline probe and need no initial request. Opaque listeners must accept
one real connection, bounded by InitTimeout/the caller context; see
[lifecycle semantics and TLS deadline forwarding](#http-accept-handshake).
A terminated serving loop immediately removes readiness and triggers owned-resource
cleanup even when using Start directly. Future network health is never guaranteed.

For Controllers split across application packages, collect all package descriptors
in one NewBindings call, then pass that same native collection to each package's
Register function. No additional Server registration API is needed. The executed
pattern and security/finalization rules are documented in
[multi-package Controller registration](#controllers-from-multiple-packages).

Banner metadata now wraps by display cells without splitting ANSI/grapheme tokens.
At measured widths below 12 columns the output uses a minimal name/subtitle/address
and state summary; fitting custom artwork remains intact and the Gomnium credit
is retained. See [narrow-terminal behavior](#very-narrow-terminals).


## Detailed reference

- [Server API](#server-api)
- [Application configuration](#application-configuration)
- [Initialization and resource ownership](#initialization-and-resource-ownership)
- [Database, Cache and provider configuration](#database-cache-and-provider-configuration)
- [Router, Controller, Grid and Auth/RBAC](#router-controller-grid-and-authrbac)
- [Static files, SPA and embedded hosting](#static-files-spa-and-embedded-hosting)
- [Optional application services](#optional-application-services)
- [Public frontend configuration](#public-frontend-configuration)
- [HTTP, health, shutdown and startup output](#http-health-shutdown-and-startup-output)
- [Migration from Gofer Server](#migration-from-gofer-server)

## Server API

Import `github.com/gomnium/gomnium/server`. Server is constructed, never copied;
its zero value is unusable. Public Go declarations and GoDoc live beside this
reference. Types below name the actual exported API, not an alternative DSL.

### Construction

| Operation | Result |
| --- | --- |
| `DefaultConfig() Config` | Fresh typed defaults; no infrastructure |
| `Load(koanf.Options) (Config, error)` | Existing Config/Koanf load plus validation |
| `Config.Validate() error` | Structural configuration validation |
| `New(Options) (*Server, error)` | Snapshot/validate options; construct configurable Router |
| `NewFromFile(path string) (*Server, error)` | Load one file, `GOMNIUM_` environment overrides, then New |

Options has Config, Router, Logger, named Databases/Caches, Scheduler,
OwnScheduler, Mailer, Auth, Locale, Listener, Middleware, Components, Checks,
Output, LogOutput, SPAFS and BannerFS. Use constructed dependencies, never zero-value module
objects. Built-in registrations perform no I/O at import.

### Lifecycle

`Init(context.Context) error` prepares dependencies; `Start(context.Context) error`
waits for the accept handshake, then returns without waiting for shutdown; `Run(context.Context) error` initializes if Created,
starts and waits for signals/cancellation/failure; `Shutdown(context.Context) error`
drains HTTP and cleans up, preserving a recorded serving error. A serving-loop
failure also initiates cleanup for Start-only applications. Run must start the instance itself; call Shutdown on
instances started with Start. All contexts must be nonnil.

`State() State` returns Created, Initialized, Starting, Running, Stopping, Stopped
or Failed. `Address() string` returns the actual bound listener address (empty
before binding). It is an address, not a guessed external/proxy URL.

### Dependency access and registration

| Operation | Meaning |
| --- | --- |
| `Router() *router.Router` | Native Router registration API |
| `NewBindings(...*controller.Descriptor) (*controller.Bindings, error)` | One native Controller collection on this Router, after Init |
| `Logger() *slog.Logger` | Initialized logger; nil before Init |
| `Database(name string) (*sql.DB, error)` | Named native SQL pool; empty name selects configured default |
| `Cache(name string) (*cache.Manager, error)` | Named cache; empty selects instance-local default |
| `Scheduler() (scheduler.Provider, error)` | Register native jobs before Start |
| `Mailer() (*mailer.Mailer, error)` | Configured/injected Mailer |
| `Locale() (*locale.Translator, error)` | Injected Translator |

Missing dependencies return ErrDependency. Database/Cache maps are cleared during
cleanup. Retained references stay subject to their original owner/lifetime.
No accessor creates infrastructure or sets a process-global module default.

`Component` contains Name, Init, Start and Stop function fields. `Check` is
`func(context.Context) error`. See [lifecycle](#initialization-and-resource-ownership) for callback contracts.

### Public output

`SetPublicConfig(map[string]any) error` publishes an explicit bounded value tree.
`Ready(context.Context) bool` runs bounded readiness checks only when Running.
`WriteBanner(io.Writer) error` renders a safe snapshot explicitly, independent of
automatic banner enablement. `RenderBanner(io.Writer, BannerInfo, BannerConfig)
error` renders supplied public identity/address/state and observed BannerComponent
values without service work or application mutation. It honors Enabled.
BannerComponent statuses are validated; names use bounded ASCII column labels.
RenderBanner rejects control-bearing identity fields, credential-bearing address
URLs, invalid states and arbitrary component diagnostics before writing output.
Callers classify supplied values and serialize writers shared by concurrent calls.

### Errors and concurrency

ErrConfiguration, ErrState and ErrDependency identify Server contract failures.
Operational `*server.Error` prints only a fixed Stage, and Unwrap retains the
private cause for errors.Is/As. Joined cleanup errors retain original identities.
Never log unwrapped private provider errors or private Config values.

Lifecycle calls serialize; overlapping Init/Start return ErrState. Concurrent
Shutdown callers wait for the same cleanup result with their own wait contexts.
An initialized Init call is idempotent before startup; stopped/failed instances
are terminal. Register routes, descriptors, hooks and jobs serially before Start;
handlers, readiness checks and shared dependencies must support concurrency.

CustomLogo is the typed BannerConfig.Logo value: Text or File (one source), plus
Color (empty/auto, gradient, plain). BannerConfig.Subtitle overrides the normal
subtitle. BannerFS is the optional application-owned fs.FS used only by Init for
Logo.File. File handles/default confined roots are closed after snapshotting; the
application retains its injected FS/root lifetime.

RenderBanner accepts Logo.Text and applies the same validation without source I/O.
It returns an actionable ErrConfiguration if an enabled file source is still
unresolved. Server.WriteBanner substitutes the immutable Init snapshot before
calling it. With automatic banners disabled, files are deliberately not loaded;
manual WriteBanner then requires an enabled Init or direct Logo.Text. No new
branding registry or template interface exists.

Start success means route/service checks and the accept handshake completed, with
the serving loop observed alive at publication. Deadline-capable listeners have
an expired accept-deadline probe cleared before readiness. Other net.Listener
implementations require a first real accepted connection; they may therefore need
Run/Start in a goroutine with external connection activity. InitTimeout and context
bound this wait. This confirms an explicit checkpoint, not future listener health,
external reachability, TLS negotiation or a successful HTTP application request.
See the precise protocol and listener lifetime in the lifecycle guide. There is
no new public Stop alias; Shutdown remains the stopping operation.

## Application configuration

### Load and precedence

Server uses [Config/Koanf](../config/koanf/README.md) with its exact strict `koanf`
tags, source parsing and validation. Files may be YAML (`.yaml`/`.yml`), JSON or
TOML. Unknown keys, malformed durations, unknown enabled providers and invalid
references fail before requests are served. There is no live reload.

Precedence, lowest to highest:

1. Server defaults.
2. Caller `koanf.Options.Defaults` (nested maps).
3. `Files`, in order.
4. Present environment bindings.
5. Explicit `Overrides` (nested maps).

`NewFromFile` loads one required file with `EnvPrefix: "GOMNIUM"`. For example,
`GOMNIUM_SERVER__PORT=8081` and `GOMNIUM_HTTP__SPA__ENABLED=true`. Environment
containers use the Config module's JSON syntax. For a database connection
already declared as `people`, set
`GOMNIUM_DATABASE__CONNECTIONS__PEOPLE__OPTIONS__URL` to override its URL.
Explicit bindings can still use shorter names. No `${DATABASE_URL}` expansion occurs.

```go
cfg, err := server.Load(koanf.Options{
    Files: []koanf.File{{Path: "config.yaml"}},
    EnvPrefix: "GOMNIUM",
    Env: map[string]string{
        "DATABASE_URL": "database.connections.main.options.url",
        "SMTP_PASSWORD": "mailer.smtp.password",
    },
    Overrides: map[string]any{
        "server": map[string]any{"port": 8081},
    },
})
if err != nil { return err }
app, err := server.New(server.Options{Config: cfg})
```

Imports include `server` and `config/koanf` at the official module path. Do not
print cfg, provider option maps or unwrapped errors. Configuration paths and
configured static sources resolve against the process working directory; there
is no implicit executable-directory search or change of working directory.

### Typed Go configuration

```go
cfg := server.DefaultConfig()
cfg.App.Name = "Example"
cfg.App.Version = version // supplied by your build
cfg.App.Environment = "production"
cfg.Server.Host = "127.0.0.1"
cfg.Server.Port = 8080
cfg.Server.Banner.Color = "off"
cfg.HTTP.PublicConfigPath = "/frontend.json"
app, err := server.New(server.Options{Config: cfg, Logger: applicationLogger})
```

New requires validated complete typed configuration. A zero `Config{}` is
rejected; it does not silently replace explicit zero values with defaults.
Typed Go configuration is already final and does not consult environment variables.
New detaches mutable configuration maps/slices. Provider option maps contain
primitive trees supported by Config; inject constructed resources for custom Go
objects such as TLS configuration, callbacks or codecs.

### Reference

| Key | Default | Validation / behavior |
| --- | --- | --- |
| `app.name` | Gomnium | Nonempty, at most 128 bytes, no controls |
| `app.environment` | development | Same bounds; application-selected name |
| `app.version` | build metadata | At most 128 bytes; no controls |
| `server.host` | 127.0.0.1 | IP or ASCII DNS hostname; empty explicitly binds all interfaces |
| `server.port` | 8080 | 0–65535; 0 explicitly asks the OS for an ephemeral port |
| `server.init_timeout` | 30s | Positive; bounds Init and Start separately |
| `server.shutdown_timeout` | 20s | Positive; shared HTTP/cleanup budget |
| `server.banner.enabled` | true | Prints only after successful startup |
| `server.banner.style` | auto | auto/large/compact/plain; empty typed style also means auto |
| `server.banner.color` | auto | auto/on/off, NO_COLOR overrides all |
| `server.banner.show_components` | true | Display only meaningful observed component rows |
| `server.banner.logo.text` | empty | Inline UTF-8 artwork; exclusive with file |
| `server.banner.logo.file` | empty | Confined relative resource name, snapshotted at Init |
| `server.banner.logo.color` | auto | auto/gradient/plain; global color policy remains authoritative |
| `server.banner.subtitle` | framework/application name | Optional single-line subtitle, at most 256 UTF-8 bytes |
| `http.read_header_timeout` | 5s | Positive |
| `http.read_timeout` | 30s | Nonnegative; 0 disables native deadline |
| `http.write_timeout` | 30s | Nonnegative; includes native TLS/write behavior |
| `http.idle_timeout` | 60s | Nonnegative |
| `http.max_header_bytes` | 0 | Nonnegative; 0 uses net/http default |
| `http.cors` | disabled | [Existing Router CORS policy](../router/middleware/cors/README.md) |
| `http.static` | none | Path plus exactly one file/directory; optional cache_control |
| `http.spa` | disabled | Trusted directory or injected SPAFS; fixed index/prefix/exclusions |
| `http.health.enabled` | true | Public liveness/readiness endpoints |
| `http.health.live_path` | /health/live | Literal absolute path |
| `http.health.ready_path` | /health/ready | Distinct literal absolute path |
| `http.health.timeout` | 2s | Positive readiness budget, even if endpoints disabled |
| `http.public_config_path` | empty | Empty disables; otherwise a literal JSON endpoint |
| `database.default` | empty | Exact enabled/injected connection name |
| `database.connections` | none | Named provider/options/disabled entries |
| `cache.default` | empty | Exact enabled/injected cache name |
| `cache.providers` | none | Named provider/options/disabled entries |
| `scheduler.enabled` | false | Starts only constructed or explicitly owned Scheduler |
| `scheduler.provider` | gocron | Registered factory name |
| `scheduler.options` | empty | Existing provider decoder |
| `mailer.enabled` | false | SMTP construction unless Mailer injected |
| `mailer.from` | empty | Optional default sender; actual sends require a sender |
| `mailer.message_id_domain` | gomnium.local | Existing Mailer ASCII DNS validation |
| `mailer.timeout` | 30s | Existing Mailer validation |
| `mailer.smtp` | none | [SMTP settings](#optional-application-services) |
| `locale.public_directory` | empty | Hosts existing files; never publishes |
| `locale.path` | /locales | Public URL mount |
| `logging.level` | info | Native slog level syntax |
| `logging.format` | text | text/json |

CORS subkeys are enabled, origins, methods, headers, exposed_headers,
credentials and max_age. SPA subkeys are enabled, directory, index (index.html),
prefix (/), and exclude_prefixes. Unknown/invalid sources, duplicate mount paths,
Router conflicts and required enabled dependencies prevent initialization/startup.
Disabled provider entries need no valid factory and are excluded from defaults.
Supplying both configuration construction and an injected resource under the same
name is rejected. Provider names are case-insensitive; instance names and options
remain exact.

Configuration covers infrastructure. ORM models, business services, Controllers,
Grids, policies, jobs, templates and custom rendering remain Go code. Server v1
has no auth/roles/business YAML language.

Banner configuration uses the same Config/Koanf sources and environment rules.
For example `GOMNIUM_SERVER__BANNER__STYLE=compact` and
`GOMNIUM_SERVER__BANNER__SHOW_COMPONENTS=false`. Existing YAML that specifies only
enabled/color continues to load with auto style and component rows. Typed
configuration based on DefaultConfig gets the same defaults; a complete new
BannerConfig literal must set ShowComponents explicitly when desired.

Logo.file is relative to the process working directory unless Options.BannerFS
supplies an explicit application-owned resource root; it is not relative to the
configuration file. Absolute paths, parent traversal, backslashes, colon schemes,
symlinks and nonregular sources are rejected. A leading ./ is allowed. For an
external directory, inject a trusted os.Root.FS with a relative file name rather
than escaping the default root. Do not source branding from HTTP input.

Logo.Text and Logo.File are mutually exclusive. UTF-8 artwork is bounded to
16 KiB before newline normalization, 32 lines and 256 display cells per line.
ANSI/control-bearing text is rejected, never interpreted. Source shape/color/
inline-text errors fail New/Load validation; missing/invalid file contents fail
Init before infrastructure starts or readiness. Disabled automatic banners do not
read configured logo files. Pure validation still rejects malformed configuration.

## Initialization and resource ownership

### Deterministic stages

1. Load/validate complete configuration; New snapshots it and constructs Router.
2. Init first snapshots a configured enabled logo file, then constructs an
   independent Gomnium slog logger or borrows the injected one. Invalid artwork
   aborts before infrastructure initialization; no automatic logo files are read
   when the banner is disabled.
3. Adopt injected Database/Cache references; construct configured SQL pools in
   sorted name order and Ping all pools under the initialization deadline.
4. Construct configured caches in sorted name order.
5. Install configured CORS, static files, SPA snapshot, health/public endpoints
   and injected Auth guard/middleware through the existing Router.
6. Construct optional Mailer and Scheduler, without sending mail or running jobs.
7. Run Components.Init in declaration order. All configured dependencies are now
   available to application setup through typed accessors.
8. Return Initialized. Application code constructs services, Controllers and Grids,
   registers bound/direct actions, middleware and Scheduler jobs.
9. Start finalizes the optional Controller collection through Bindings.Finalize,
   then the Server Router. Any failure prevents serving.
10. Bind the HTTP listener, start the managed Scheduler, then Components.Start in
    declaration order. Run startup checks, launch the HTTP serving loop and
    complete its accept handshake. Publish Running, release the first accepted
    connection (if any), then print the optional banner. Binding first detects address conflicts before starting jobs;
    Server does not accept HTTP requests until startup checks succeed.

An injected Router must be fresh/configurable. Do not finalize or serve it
independently before Server setup. Configuring Router is not reversible: after a
failed Init/Start, rebuild the Server and routing objects.

### States

```mermaid
stateDiagram-v2
    [*] --> Created
    Created --> Initialized: Init succeeds
    Created --> Failed: Init fails and rolls back
    Initialized --> Starting: Start / Run
    Starting --> Running: checks and accept handshake succeed
    Starting --> Failed: startup rolls back
    Running --> Failed: Serve fails
    Created --> Stopping: Shutdown
    Initialized --> Stopping: Shutdown
    Running --> Stopping: Shutdown
    Failed --> Stopping: Shutdown
    Stopping --> Stopped: cleanup attempted
```

Init may be repeated after success until startup begins. Start/Run may start only
once; stopped/failed instances cannot be restarted. Concurrent Init/Start returns
ErrState. Shutdown removes readiness immediately and cancels in-progress setup;
its wait is context-bounded. Successful cleanup is executed once. Repeated
Shutdown returns its retained result. A deadline-expired waiting caller can call
Shutdown again to wait for the ongoing operation.

### Ownership

New validation failure transfers nothing. On successful New, an injected
Listener and resources explicitly marked Owned transfer to Server, including if
Shutdown occurs before Init. Ordinary injected resources remain borrowed.

| Resource | Constructed by Server | Injected default |
| --- | --- | --- |
| SQL pool | Closed after HTTP/background drain | Borrowed; `DatabaseResource.Owned` opts in |
| Cache | Closed after dependent services | Borrowed; `CacheResource.Owned` opts in |
| Scheduler | Started and permanently Shutdown | Borrowed; `OwnScheduler` explicitly opts in |
| Static os.Root | Closed after HTTP drain | Native Router roots remain application-owned |
| Listener | Closed by HTTP shutdown/rollback | Ownership explicitly transfers through Options |
| Logger/writer | Independent logger, writer never closed | Borrowed |
| Mailer/Auth/Locale/ORM client | No automatic extra ownership | Borrowed |

Do not supply the same owned resource under several aliases or transfer it to
several Server instances. Borrow a shared SQL pool; use `orm/ent.Borrow` for an
application ORM facade. Ent graphs, SCS pools and transactions remain independent.
Server never sets Database/Cache defaults or closes an arbitrary Mailer transport.

### Components and rollback

`Component{Name, Init, Start, Stop}` is a declaration-order list of explicit
callbacks, without service lookup, dependency inference or reflection. Nil
callbacks skip that phase. Stop is registered before Init is called, so it must
tolerate partial initialization. Stop-only components are allowed. Closures retain
application services explicitly; no untyped application dependency map exists.

Failure runs attempted component Stops in reverse order, then owned Scheduler
shutdown, then resource closers in reverse construction order. The original
failure and cleanup failures are joined, with safe error formatting. Components
whose Init was never attempted are not stopped. A failed Start also stops already
initialized components whose Start was never reached. No listener remains serving.
Imports never start work. Callbacks must honor contexts, be bounded and not call
their own Server's lifecycle methods; synchronous reentrant shutdown can deadlock.

Normal Shutdown first drains HTTP; then it applies the same reverse cleanup order.
Owned Scheduler shutdown is always initiated independently of an already expired
HTTP/cleanup budget; only the caller's wait is bounded. Its drain can continue after
the deadline, so a timeout reports incomplete cleanup rather than successful drain.
Native Close methods without context cannot be forcibly interrupted. Deadline
expiry cannot stop arbitrary Go callbacks or hijacked connections; applications
must design cooperative tasks and long-lived connection cleanup. Server attempts
all resource cleanup even after a callback/deadline error and returns those errors.

### HTTP accept handshake

The serving goroutine enters a private listener gate before Server can publish
Running. Merely launching Serve or entering an opaque Accept is insufficient:
a goroutine about to fail is indistinguishable from one that will block.
No sleeps, scheduling yields, polling loops, internal HTTP route or self-dial
connection are used as a startup proof.

For a listener implementing `SetDeadline(time.Time) error`, the gate sets an
already expired accept deadline, calls Accept and clears the deadline. A timeout
from that deliberate probe is a successful capability check; an accepted queued
connection also confirms acceptance. Fatal accept/reset errors propagate with
original error identity. Native TCP/Unix listeners need no external request.
The probe clears any pre-existing accept deadline; applications should give the
Server exclusive listener ownership rather than sharing an Accept loop or
relying on an externally configured persistent accept deadline.

For an opaque listener without that capability, the gate waits for one successful
real Accept. Run/Start can be called in a goroutine while a client connects to the
already bound listener. An opaque listener that returns an immediate fatal error
or was already closed fails startup deterministically. The caller context and
server.init_timeout bound the wait. Close must unblock Accept, as required by
net.Listener. Any first accepted connection is held until startup commits, and
is closed if startup aborts; application HTTP handling never precedes commitment.
Native net/http temporary-accept-error retry behavior is retained.

Start succeeds only after this handshake and an alive-loop/shutdown check under
the lifecycle lock. Running/readiness is published before the gate releases its
first connection. If Serve has already terminated, Start returns its safe wrapped
error, preserving errors.Is/As identity, and rolls back initialized owned services
and resources. A recorded failure cannot produce a ready snapshot. If a later
failure occurs, readiness is withdrawn immediately and cleanup is initiated even
for Start-only applications. Run waits/reports it; repeated Shutdown returns the
retained serving/cleanup result without repeating component cleanup.

A successful checkpoint cannot promise the next Accept or any future request
will succeed. An error immediately after confirmation may be a runtime failure,
including while a caller is receiving startup output. Banners describe a snapshot,
not a health guarantee. No arbitrary grace-period sleep can remove this limitation.
The native serving error remains available through Run/Shutdown; create a new
Server after terminal failure instead of restarting the failed instance.

#### TLS and opaque wrapper listeners

A bare tls.NewListener does not forward the underlying listener's SetDeadline
method. Without forwarding, startup waits for the first connection. To retain
request-independent startup with an application-created TCP/TLS listener, forward
that capability explicitly in application code:

```go
type deadlineListener struct {
    net.Listener
    setDeadline func(time.Time) error
}

func (l deadlineListener) SetDeadline(t time.Time) error {
    return l.setDeadline(t)
}

// tcp is an application-created *net.TCPListener; tlsConfig remains application policy.
secure := tls.NewListener(tcp, tlsConfig)
listener := deadlineListener{Listener: secure, setDeadline: tcp.SetDeadline}
app, err := server.New(server.Options{Config: cfg, Listener: listener})
```

Use standard crypto/tls, net and time imports. Forward the method faithfully;
no TLS handshake, certificate or external reachability assertion is inferred from
an accept-deadline probe. The normal explicit Options.Listener ownership transfer
still applies: it is closed on failed initialization/startup, runtime failure or
Shutdown. Borrowed SQL/cache/other resources remain application-owned unless their
existing Owned/OwnScheduler or component cleanup declaration transfers ownership.

## Database, Cache and provider configuration

Server uses existing module factories and registries. It never registers live
instances, caches factory results or adds another provider registry.

### Built-ins and third parties

Server imports stdlib Router, slog Logger, postgres Database, memory Cache and
gocron Scheduler factory packages. Imports only register factories. Optional
providers such as Valkey require the application's normal/blank import:

```go
import _ "github.com/gomnium/gomnium/cache/valkey"
```

Third-party providers use their existing module's Register API with its typed
factory and optional map decoder. File-driven providers require that decoder.
For a typed-only custom provider, construct it in application code and inject it.
Provider names are case-insensitive; named resources/default references are not.

### PostgreSQL

```yaml
database:
  default: main
  connections:
    main:
      provider: postgres
      options:
        url: postgres://localhost/app?sslmode=verify-full
        max_open_conns: 10
        max_idle_conns: 2
        conn_max_lifetime: 30m
        conn_max_idle_time: 5m
        connect_timeout: 5s
        statement_timeout: 30s
        application_name: example
```

Use an explicit environment binding for the private URL; see
[configuration](#application-configuration). Do not store production credentials in example
files. The postgres provider deliberately accepts typed Options only. Server
performs a local conversion of the listed snake_case keys and delegates
validation/construction to it. Dynamic TLS objects are rejected; construct and
inject a pool for customized TLS. Unknown fields fail without exposing values.
Provider defaults and SQL error policy remain [Database's](../database/README.md).

Init opens pools lazily through Database.New, then PingContext establishes
readiness before setup. Startup checks again; readiness HTTP requests use a
shared configured timeout. No SQL schema, Auth store, ORM client, migration or
Atlas baseline is inferred or applied. A deployment or explicit Init hook may
run reviewed migration operations under application policy before normal use.

```go
db, err := app.Database("") // configured default, same pool every call
if err != nil { return err }
// Construct the application-generated facade with orm/ent.Borrow(db, "postgres").
```

### Cache

```yaml
cache:
  default: main
  providers:
    main:
      provider: memory
      options:
        gc_interval: 5m
    retired:
      disabled: true
```

Cache.New and its provider decoder own option validation and lifetime. Distinct
named entries create distinct caches, even with the same provider name. Negative
Memory gc_interval disables its cleanup worker while preserving lazy expiration.
Namespaces, TTLs, codecs and Valkey key isolation remain Cache policy. Server
does not probe cache contents or call Stats during readiness; add an explicit
bounded Check for a required remote dependency if its API can support that probe.

### Inject existing infrastructure

```go
cfg := server.DefaultConfig()
cfg.Database.Default = "main"
cfg.Cache.Default = "main"
app, err := server.New(server.Options{
    Config: cfg,
    Databases: map[string]server.DatabaseResource{"main": {DB: sharedDB}},
    Caches: map[string]server.CacheResource{"main": {Cache: sharedCache}},
})
```

The corresponding configuration connection/provider entry must be absent;
construction plus injection under the same name is an error. These resources
stay application-owned unless Owned is explicitly true. Named dependencies are
available during Components.Init and after successful Init. Server defaults are
instance-local references and never call module SetDefault functions.

Provider option maps retain Config's source numeric types (JSON json.Number,
TOML int64, YAML native integers). Each existing Registry decoder decides accepted
types; Server does not silently normalize arbitrary provider values. In particular,
gocron max_concurrent and Valkey database require int: use YAML or typed Go options
for these settings; omit them for defaults with other formats. PostgreSQL's local
typed conversion supports exact numeric inputs. String credentials/durations and
boolean provider options retain their existing contracts in every supported format.

## Router, Controller, Grid and Auth/RBAC

### Native Router registration

After `app.Init(ctx)` use `app.Router()` directly. Router owns all matching,
groups, names, metadata, inherited middleware, guards, static handlers, CORS,
wildcards, HEAD, redirects and 405/Allow semantics. Server introduces no route
table or dispatch layer.

```go
r := app.Router()
if err := r.GET("/api/ping", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
    _, _ = w.Write([]byte("pong"))
})); err != nil { return err }
```

Application handlers may be native http.Handler values or Controller actions.
Configuration registrations happen in Init; application registrations follow it.
Every registration error must abort setup. Server cannot detect errors callers
discard from Router's explicit error-returning API.

### Direct and bound Controllers

Controllers are application-constructed Go objects using initialized borrowed
dependencies. Register direct typed handlers with `r.GET(path,
controller.Action(ctrl.List))`, or construct checked handlers with
`controller.Handler` and handle the error.

For executable descriptors use one collection created on the Server:

```go
d, err := controller.NewDescriptor(controller.Metadata{
    ID: "employees", Title: "Employees", SourceLanguage: "en",
    Actions: []controller.ActionMetadata{{
        ID: "list", Label: "List", RouteNames: []string{"employees.list"},
    }},
})
if err != nil { return err }
bindings, err := app.NewBindings(d)
if err != nil { return err }
list, err := bindings.Bind("employees", "list", ctrl.List)
if err != nil { return err }
if err = list.Handle(nil, "GET", "/api/employees", router.RouteOptions{
    Name: "employees.list",
}); err != nil { return err }
```

NewBindings ensures the native collection belongs to this Server's Router; a
second collection is rejected. Bind accepts existing Controller action options,
including renderer/metadata policy. Start calls this collection's Finalize,
validating that every declared route was installed by its own bound action,
before serving the Router. Missing routes, binding mismatches, missing guards and
native compile failures prevent startup and trigger cleanup. Successful routing
is immutable; do not register anything after Start.

### Auth and RBAC

Server never creates a user store, identity provider, account, role, grant or
authentication endpoint. Applications construct [Auth](../auth/README.md) with
their stores and policy. An injected `Options.Auth` is an initialized
`*authentication.Adapter`; Init installs it as guard and trusted Router middleware.
Use `Options.Middleware` for outer SCS session loading, first entry outermost:

```go
app, err := server.New(server.Options{
    Config: cfg,
    Auth: authenticationAdapter,
    Middleware: []router.Middleware{sessions.Middleware},
})
```

When Auth needs a Server-created database, initialize Server first, construct
stores/services/sessions in application code, then install their actual APIs:

```go
if err := app.Router().SetGuard(authenticationAdapter); err != nil { return err }
if err := app.Router().Use(sessions.Middleware, authenticationAdapter.Middleware); err != nil {
    return err
}
```

Global Router middleware also wraps fallbacks and unmatched requests, so session
loading encloses authentication. A Secure route without a guard fails
finalization. Missing/invalid sessions fail closed. Register login/callback/logout
explicitly with the existing Auth/session/browser security policies. Server never
removes Secure or turns authorization errors into frontend HTML.

RBAC is composed after the guard through the existing adapter:

```go
err = app.Router().AddSecureRoute("GET", "/api/employees",
    controller.Action(ctrl.List), router.RouteOptions{
        Middleware: []router.Middleware{rbacMiddleware.Require("employees:read")},
    })
```

Keep trusted principals, credential revisions, revocation checks, business/tenant
policy and application-owned pools under the existing Auth/RBAC contracts.

### Grid

Create Grids explicitly from generated ORM facades/custom Sources and application
policies. Register Controller actions that call native Grid Schema/Fetch APIs.
Server neither constructs Grids nor adds a Grid registry, routes or CRUD
controllers. Bound descriptors can be finalized inside an explicit Component.Start
setup step after Server's own binding finalization when an application needs
finalized binding inspection to construct a Grid; closures must be initialized
before HTTP serving. UI descriptors never authorize their execution endpoints.

### Controllers from multiple packages

The existing native binding collection already supports explicit contributions
from several application packages. Each package exports its descriptor and a
registration function accepting the shared collection (and application-selected
Router group/dependencies). The composition root gathers the entire descriptor
manifest before creating one collection:

```go
peopleDescriptor, err := people.Descriptor()
if err != nil { return err }
reportsDescriptor, err := reports.Descriptor()
if err != nil { return err }
bindings, err := app.NewBindings(peopleDescriptor, reportsDescriptor)
if err != nil { return err }
api, err := app.Router().SecureGroup("/api")
if err != nil { return err }
if err = people.Register(bindings, api); err != nil { return err }
if err = reports.Register(bindings, api); err != nil { return err }
return app.Run(ctx)
```

Set the actual Auth guard/trusted middleware through the existing APIs before
Run; Secure remains fail-closed. Each application package uses the native binding
API, for example:

```go
func Register(bindings *controller.Bindings, group *router.Group) error {
    list, err := bindings.Bind("people", "list", peopleController.List)
    if err != nil { return err }
    return list.Handle(group, "GET", "/people", router.RouteOptions{
        Name: "people.list",
    })
}
```

The package descriptor must declare the stable controller/action IDs and resolved
route name people.list. Applications construct peopleController and its services
explicitly (or pass them to Register); there is no reflective discovery or DI
container. Optional packages add their descriptors to the composition root's
manifest before NewBindings, not by creating another collection. Any group name
prefix must be accounted for in the descriptor's resolved route names.

Server tests execute independent people/reports packages with this pattern. They
prove that duplicate Controller IDs/actions reject, packages retain Secure guards,
named unrelated handlers cannot satisfy binding declarations, and registrations
after Start/Finalize reject. No framework registration helper/API change, second
binding registry or Auth/RBAC exception was necessary.

## Static files, SPA and embedded hosting

### Dedicated public roots

```yaml
http:
  static:
    - path: /assets/
      directory: ./public/assets
      cache_control: public, max-age=31536000, immutable
    - path: /favicon.ico
      file: ./public/favicon.ico
  spa:
    enabled: true
    directory: ./public
    index: index.html
    prefix: /
    exclude_prefixes:
      - /rpc
      - /downloads
locale:
  path: /locales
  public_directory: ./public/locales
```

Server opens os.Root handles and delegates directory/file routes to Router's
existing AddPublicDir/AddPublicFile. Files use exact public URL paths; favicon is
an ordinary file route. Static roots remain open until HTTP requests drain.
Router supplies MIME types, conditional/range serving, nosniff, safe 404s, no
directory listings and no implicit directory indexes. Explicit index.html is
servable. Static cache policy defaults to no-cache; only versioned/hash assets
should opt into long immutable caching. Missing assets remain 404.

Paths must be literal absolute URL mounts, not wildcards or traversal paths.
Server rejects duplicate exact mounts, the working directory/filesystem root,
and roots containing common private files (go.mod, .git, .env, config.yaml/
config.toml/config.json and standard SSH private-key names). This is a mistake
guard, not exhaustive credential detection. Every file in a mounted directory
must be intentionally public. No implicit application root is served. Use a
dedicated asset tree kept under trusted deployment control.

Router rejects hidden path segments and observed symlinks, and os.Root confines
opens. Inspection does not freeze files; an adversarially writable asset tree can
replace in-root contents/aliases. Never expose such a tree, credentials, private
source or database files. Server does not scan arbitrary extensions for secrets.

### SPA history

Server delegates to Router.SetSPAFallback. Init snapshots only the configured
nonhidden regular index (1 byte–1 MiB); request URLs never select filesystem
resources. Serving `/employees/42` returns that snapshot without a redirect.
HTML uses no-cache. No frontend build, framework, DOM library or browser state
assumption belongs to Server.

Fallback applies only to unmatched GET/HEAD navigation explicitly preferring
text/html. Native registered-route responses, Secure guards, authorization
failures, static 404s, 405/Allow and redirects survive. Dotted, encoded-ambiguous,
fetch/subresource and unsupported-method requests decline. `/api` and `/assets`
are reserved at root and below the frontend prefix. Server additionally excludes
its configured static/Locale/health/public-config mounts. Add segment-aware
exclude_prefixes for every additional backend namespace; Router cannot infer
unknown application endpoints. `/api/unknown` and `/assets/missing.js` stay 404.

For browser history under `/app`, set `prefix: /app`, mount compiled assets at
`/app/assets`, and build the frontend with its own matching base URL. The prefix
does not move application API routes. The public HTML shell provides no backend
authentication or authorization. Do not serve private data in the shell.

### embed.FS and trusted FS

```go
//go:embed public/*
var frontend embed.FS

// Keep directory empty when providing SPAFS.
cfg.HTTP.SPA.Enabled = true
cfg.HTTP.SPA.Index = "public/index.html"
app, err := server.New(server.Options{Config: cfg, SPAFS: frontend})
if err != nil { return err }
if err = app.Init(ctx); err != nil { return err }
if err = app.Router().AddPublicFS("/assets", frontend, "public/assets"); err != nil {
    return err
}
```

Use the standard `embed` import; this example is exercised with a real embed.FS
in Server HTTP tests. Native Router.AddPublicFS accepts embed.FS specifically.
For individual embedded files, use an explicit application handler or Router's
embedded directory facility; Server does not duplicate file-serving internals.
Options.SPAFS accepts a trusted fs.FS (for example fs.Sub/embed or os.Root.FS).
It is read only while snapshotting; arbitrary os.DirFS is not a confinement
boundary. Application-supplied FS/root ownership remains with the application.

### Locale assets

`locale.public_directory` hosts an already published catalog directory at
`locale.path`, with no-cache for manifest refresh. Locale controls its canonical
catalog and manifest formats and atomic publisher. Server does not write,
synchronize, translate, mutate a database or overwrite catalogs on restart.
Explicit hash-file cache policy can instead be supplied through an ordinary
http.static mount. Clients consume the framework-independent Locale contract.

### Exact-root homepage

A static entry `{"path":"/","file":"public/index.html"}` delegates to
`Router.AddPublicFile("/", root, "index.html")`. GET/HEAD `/` serve the file without
redirecting or capturing API/health routes. Other trailing-slash file mounts
remain invalid. Root directory mounts remain forbidden. When combined with SPA
hosting, the exact-root file does not exclude other browser history paths; a
missing matched file remains a 404 and never becomes a SPA response.

## Optional application services

Disabled modules are not constructed. Configuration controls infrastructure;
application stores, domain services, policies and job logic stay in Go.

### Scheduler

```yaml
scheduler:
  enabled: true
  provider: gocron
  options:
    location: UTC
    max_concurrent: 4
```

Init creates an idle Scheduler through its existing Registry. After Init,
register jobs with its native Add API; Start begins execution only after routing
is finalized. Server-created instances receive permanent Shutdown during reverse
cleanup. Injected instances stay borrowed unless OwnScheduler explicitly transfers
lifecycle; Server never starts/stops a borrowed Scheduler.

```go
p, err := app.Scheduler()
if err != nil { return err }
_, err = p.Add(scheduler.JobSpec{
    Name: "reconcile", Singleton: true,
    Schedule: scheduler.IntervalSchedule{Every: time.Hour},
}, service.Reconcile)
```

Callbacks must honor their task context. Use native Scheduler status/failure
inspection. Its existing task error observer policy remains authoritative.
No framework job starts just because Scheduler is imported.

### SMTP and Mailer

```yaml
mailer:
  enabled: true
  from: Example <app@example.test>
  message_id_domain: mail.example.test
  timeout: 30s
  smtp:
    host: smtp.example.test
    port: 587
    tls_mode: starttls
    auth_mechanism: PLAIN
    connect_timeout: 10s
    send_timeout: 30s
```

SMTP subkeys additionally include username and password; bind them from private
environment sources. The existing SMTP module validates required STARTTLS,
implicit verified TLS (`implicit`) or explicitly unauthenticated `plaintext`.
Credentials with plaintext are rejected. AUTH PLAIN is the default; LOGIN is
explicit. TLS policy never follows a guessed port or insecure downgrade.

Init validates SMTP and Mailer without connecting or sending messages. Each Send
owns its SMTP socket, so this transport has no Shutdown/Close resource. Sending
requires a valid default/explicit sender. Native timeouts, size bounds, Message-ID
domain, MIME and SMTP error classifications remain Mailer policy. Inject a
constructed Mailer for custom transport/TLS/templates. Server does not take
ownership of its external transport.

### Queue workers

The existing queue.Worker exposes ProcessOnce, not a mandatory background loop.
Applications supply the queue Store, composer and transport and register work
explicitly. For example, after Init:

```go
// worker is constructed with queue.NewWorker using an application-owned store.
p, err := app.Scheduler()
if err != nil { return err }
_, err = p.Add(scheduler.JobSpec{
    Name: "outgoing-mail", Singleton: true,
    Schedule: scheduler.IntervalSchedule{Every: time.Second},
}, func(ctx context.Context) error {
    _, err := worker.ProcessOnce(ctx)
    return err
})
```

This runs only with explicit Scheduler enablement/job registration. Alternatively
use Component.Start/Stop for an application worker loop whose cancellation and
drain are cooperative. Worker construction/storage/lease configuration stays in
Mailer/queue, including at-least-once/uncertain-delivery behavior and ORM pool
borrowing. Server provides no new queue implementation, polling DSL or automatic
SMTP sends. Queue submission/persistence failures remain visible through the
existing job observer or application hook errors.

### Locale, Auth and RBAC

Inject `Options.Locale` with an initialized locale.Translator for use by
Controllers; `app.Locale()` returns the same translator. Service/store creation,
initial Refresh and deployment-controlled publication are explicit application
operations. A Component.Init callback may use already configured Database/Cache
to construct services. Catalog hosting needs no Locale database or translator.

Auth's UserStore, sessions and RBAC policies require application decisions; see
[routing integration](#router-controller-grid-and-authrbac). Server creates no accounts, credentials,
endpoints or permissions and never disables missing Secure guards. Registry and
ORM ownership/security contracts are unchanged.

## Public frontend configuration

Server exposes only explicitly supplied public values. It never marshals the
Server Config, arbitrary application objects, environment or provider options.
Enable an exact endpoint with `http.public_config_path: /frontend.json` and call:

```go
err := app.SetPublicConfig(map[string]any{
    "appName": "Example",
    "defaultLanguage": "en",
    "features": map[string]bool{"registration": false},
})
```

Responses are deterministic JSON with a versioned format marker:

```json
{"format":"gomnium.public.v1","values":{"appName":"Example","defaultLanguage":"en","features":{"registration":false}}}
```

Keys sort lexically. GET/HEAD use application/json, nosniff and no-store. No
database is needed. The initial values object is empty. A successful replacement
publishes one complete detached snapshot; concurrent requests see complete old or
new bytes. Failed updates retain the prior snapshot. Input containers remain
caller-owned during SetPublicConfig and must not be mutated concurrently with it.

Allowed values are nil, strings, bools, native signed/unsigned integers, finite
float32/float64, map[string]any, map[string]bool, []any and []string. Arbitrary
structs, pointers, defined custom types, custom marshalers, functions and
channels are rejected without executing their code. The tree is bounded to depth
16, 2048 nodes and 64 KiB encoded JSON; cycles fail at the depth bound. Large Go
integers keep exact JSON spelling, so clients may need lossless numeric parsing.

Keys must be bounded, nonempty and whitespace/control-free. Known credential key
fragments (password, secret, token, privatekey, apikey, dsn, databaseurl and
authorization after punctuation normalization) reject defensively. This cannot
identify credentials placed under an innocent key. Developers must explicitly
classify every value as public: never include passwords, SMTP credentials, DSNs,
session keys, API tokens, internal private endpoints, private keys or arbitrary
environment data. Feature flags are presentation hints, never authorization.

Server v1 implements the endpoint option only. There is no public JSON file
export, filesystem publication path or automatic startup write to secure. For
deployment artifacts applications may separately write reviewed public data under
their own explicit publication policy; this is not a Server API.

## HTTP, health, shutdown and startup output

### HTTP hosting

Server owns native net/http.Server with configured timeouts and maximum header
size. Listen uses context-aware TCP binding; Server.Address reports the actual
bound address. Port 0 supports isolated tests. Options.Listener transfers an
already constructed listener on successful New, including tls.Listener for
application-configured certificates/TLS policy. Server v1 does not load private
certificates, run ACME or claim TLS from the listener's concrete type.

Deploy behind nginx, Traefik or another trusted proxy normally. Server does not
rewrite client identity, trust Forwarded/X-Forwarded-For, guess HTTPS or derive
public origins from incoming headers. Configure Auth origins and trusted proxy
handling explicitly in application middleware. Native HTTP diagnostics emit a
fixed safe slog event, avoiding request/certificate detail disclosure.

Configure CORS through existing Router middleware. An empty enabled origins list
denies all cross-origin access. Wildcard credentials, origin substrings and invalid
preflight policy reject setup. Router preflight routing, policy intersections,
Secure guards and 404/405/Allow remain unchanged. CORS is neither Auth nor CSRF.

### Health and readiness

Defaults expose public GET/HEAD `/health/live` and `/health/ready`, disableable
through `http.health.enabled: false`; paths and readiness timeout are configurable.
Responses have application/json, nosniff and no-store and contain only a safe
status. No secrets, stack traces, provider errors, network addresses or dependency
names are returned.

Liveness does no I/O: normal operation returns `{"status":"alive"}`; Stopped or
Failed gives 503 `{"status":"unavailable"}`. Readiness requires Running, an alive HTTP serving loop and all
checks succeeding and returns `{"status":"ready"}`; otherwise 503
`{"status":"not_ready"}`. It rechecks lifecycle and serving-loop state after probes to prevent a
shutdown racing with a successful probe from granting readiness.

Every configured/injected SQL pool contributes PingContext. Add Options.Checks
for other required dependencies. Each request shares one timeout across serial
checks. Checks must be concurrent-safe, bounded, honor context and avoid exposing
private errors themselves. Server abandons no check goroutines. These endpoints
become reachable only after successful startup; there is no separate startup
listener. `Ready(ctx)` also supports in-process probes before/during/after startup.

### Graceful shutdown

Start/Run first completes the [HTTP accept handshake](#http-accept-handshake).
Closed/immediately fatal listeners cannot satisfy it, so no detected failed startup
prints a ready banner. Running is an accept checkpoint, not a promise of future
network health. A later Serve failure removes readiness and initiates graceful
owned-resource cleanup even without Run; its error is retained by Shutdown.

Run uses signal.NotifyContext for SIGINT/SIGTERM and observes its caller's context
or Serve failure. Cancellation after successful startup is ordinary success;
serving/cleanup errors remain joined. Startup cancellation is returned as an
initialization/startup error. Run requires a Created or Initialized instance; it
does not attach to an already started Server.

Shutdown immediately removes readiness and cancels setup. It uses http.Shutdown
to stop admission and drain active requests, then stops managed components and
closes owned resources. The shorter caller/configuration deadline bounds the
shared operation. On drain failure it force-closes remaining HTTP connections
before cleanup; Close is not the normal shutdown path. Hijacked/WebSocket
connections are not tracked by http.Shutdown and require explicit application
cleanup. Long streams and application tasks must respond to cancellation.

Cleanup callbacks receive the remaining deadline. Native non-context Close calls
and uncooperative callbacks cannot be forcibly stopped safely. Owned Scheduler shutdown is initiated even if HTTP draining consumed the shared
budget; the caller stops waiting at its deadline. Native shutdown
may continue draining after that deadline; tasks
must tolerate cancellation and avoid using dependencies after release. All cleanup
errors are returned, and repeated Shutdown does not repeat resource closes.

### Startup banner

```yaml
server:
  banner:
    enabled: true
    style: auto
    color: auto
    show_components: true
```

DefaultConfig and file loading enable the banner, choose auto style/color, and
show meaningful initialized/configured component rows. Empty Style in existing
typed configuration means auto. A complete BannerConfig literal selects its own
ShowComponents value. `enabled: false` suppresses automatic startup output.

#### Large — approved Bold Gomnium

The exact approved artwork spells G/O/M/N/I/U/M. All six rows use 62 single-cell
block/box glyphs, with spaces instead of tabs. Example monochrome large output:

```text
 ██████╗  ██████╗ ███╗   ███╗███╗   ██╗██╗██╗   ██╗███╗   ███╗
██╔════╝ ██╔═══██╗████╗ ████║████╗  ██║██║██║   ██║████╗ ████║
██║  ███╗██║   ██║██╔████╔██║██╔██╗ ██║██║██║   ██║██╔████╔██║
██║   ██║██║   ██║██║╚██╔╝██║██║╚██╗██║██║██║   ██║██║╚██╔╝██║
╚██████╔╝╚██████╔╝██║ ╚═╝ ██║██║ ╚████║██║╚██████╔╝██║ ╚═╝ ██║
 ╚═════╝  ╚═════╝ ╚═╝     ╚═╝╚═╝  ╚═══╝╚═╝ ╚═════╝ ╚═╝     ╚═╝

GO APPLICATION FRAMEWORK
──────────────────────────────────────────────────────────────
Application    Gomnium Demo
Version        v1.2.3
Environment    development
HTTP           http://127.0.0.1:43210

Database       ✓ Initialized
Cache          ✓ Initialized
Router         ✓ Ready
Auth           - Configured
Locale         - Configured
Mailer         - Configured
Scheduler      ✓ Running
──────────────────────────────────────────────────────────────
✓ Application ready
```

Identity/version values above are illustrative, supplied explicitly in tests.
Actual Server output uses configured identity, application-injected version or Go
build metadata, and the allocated listener port (including when port 0 was
configured). The built-in TCP listener includes http://. Injected listeners print
the actual socket address without guessing their HTTP/TLS scheme.

#### Compact

```text
╭──────────────────────────────╮
│  GOMNIUM                     │
│  Go Application Framework    │
╰──────────────────────────────╯

GO APPLICATION FRAMEWORK
```

The ordinary metadata/status rows follow, wrapped by display cells when needed. The box uses at most 32 columns,
shrinks to measured widths down to 28 columns, and is omitted on smaller
terminals. Tiny widths split the uppercase subtitle between words. Metadata is wrapped explicitly at grapheme boundaries without cutting ANSI tokens.

#### Plain ASCII

```text
+-----------------------------+
| GOMNIUM                     |
| Go Application Framework    |
+-----------------------------+

GO APPLICATION FRAMEWORK
-------------------------------
Application    Gomnium Demo
Version        v1.2.3
Environment    development
HTTP           http://127.0.0.1:43210
Router         + Ready
-------------------------------
+ Application ready
```

Plain uses ASCII borders, separators and status indicators. Application metadata
is preserved as supplied, including Unicode names; plain does not transliterate
identity values. Color off produces completely uncolored output in every style.

#### Terminal and gradient selection

| Style | Behavior |
| --- | --- |
| auto | Large only on a measured UTF-8 terminal at least 62 columns wide; compact on narrower/unknown-width UTF-8 terminals; plain otherwise |
| large | Use the exact approved logo when width permits; measured widths below 62 select compact |
| compact | Force the Unicode compact presentation |
| plain | Force ASCII presentation |

Unix width comes from the output file descriptor's terminal window-size ioctl.
Linux alone, COLUMNS, CI flags or Docker presence never establish width. Pipes,
files, custom writers and unsupported platforms have unknown width/capabilities,
so auto remains plain. UTF-8 is inferred conservatively from LC_ALL, LC_CTYPE,
then LANG; TERM=dumb stays plain in auto. Because box/block glyphs have ambiguous
East Asian widths, CJK locale hints also choose plain in auto. Explicit large or
compact opts into Unicode when an application knows its terminal/font behavior.
No renderer can prove glyph support from environment hints; select plain when
Unicode is unreliable.

| Color | Behavior |
| --- | --- |
| auto | ANSI only for an attached terminal with a known non-dumb TERM |
| on | Explicitly force styling, including custom/redirected writers |
| off | No ANSI escapes |

Any presence of NO_COLOR, including an empty value, and TERM=dumb overrides on.
Ordinary redirected output with auto never contains ANSI sequences. For an
explicit colored large example in a known capable terminal:

```sh
COLORTERM=truecolor GOMNIUM_SERVER__BANNER__STYLE=large \
  GOMNIUM_SERVER__BANNER__COLOR=on ./application
```

With NO_COLOR unset, this interpolates each visible logo column horizontally from
cyan #67E8F9 through blue #60A5FA to purple #A78BFA. COLORTERM=truecolor/24bit or a
TERM ending in -direct advertises 24-bit color. Otherwise styling uses bright
standard ANSI cyan (96), blue (94) and magenta (95). Monochrome remains readable.
For example, truecolor glyph sequences start with `\x1b[38;2;103;232;249m`, pass
through blue and end at `\x1b[38;2;167;139;250m`; each row resets styling. These
are literal diagnostic spellings, not required application configuration.

Gradient position counts display cells/grapheme clusters, never UTF-8 bytes.
Component labels are bounded ASCII columns; ANSI sequences wrap status text after
padding, and metadata stays in the terminal's default color. Golden tests and
ANSI-stripped comparisons protect visible spacing. There is no styling dependency or terminal UI framework. The existing x/sys probe
is reused; pinned MIT uniseg supplies Unicode grapheme segmentation/display width
for custom artwork, including combining marks, wide characters and emoji.

#### Presentation API and lifecycle

`RenderBanner(writer, info, options)` takes BannerInfo (Application, Version,
Environment, Address, State, Components) and BannerConfig. It builds output
locally and performs one writer operation. Enabled=false is a no-op. It does not
initialize services, check connectivity, open listeners, mutate Server state,
start workers or add styling to structured application logs. Concurrent calls
with distinct writers are safe; synchronize any shared writer.

`app.WriteBanner(writer)` collects a detached safe snapshot and explicitly renders
it, preserving its pre-existing manual behavior even if automatic output is
disabled. Output defaults to the application-owned Options.Output (stdout) only
for automatic startup. New and Init never print. Startup still prints only after
successful initialization/checks, Router finalization and actual binding. An
initialization/component failure follows existing error handling and prints no
success banner. Writer failure logs the existing safe uncolored warning.

Only meaningful components are listed. Database/Cache say Initialized after
successful Init, Router says Ready only when Running, Auth/Locale/Mailer say
Configured without asserting remote connectivity, and Scheduler reports its
native observed lifecycle status. Completely disabled optional subsystems are
omitted. The standalone renderer can also represent an explicitly supplied
Disabled/Failed status; any Failed component suppresses the ready footer even
when component rows are hidden. Created/Starting/Failed or unbound snapshots
never claim application readiness. Snapshots contain no credentials, provider
options, routes, arbitrary diagnostics or private Config. Caller-supplied
BannerInfo values must themselves be classified as public.

#### Custom application branding

Select an application-owned file through the existing configuration system:

```yaml
app:
  name: ACME Management
  version: 1.0.0
  environment: production
server:
  banner:
    enabled: true
    style: auto
    color: auto
    logo:
      file: assets/logo.txt
      color: gradient
    subtitle: Management Platform
    show_components: true
```

Relative file paths resolve beneath the current working directory, or beneath the
explicit Options.BannerFS resource filesystem. New does no source I/O. Init reads
and validates one regular file, closes it, then retains an immutable text snapshot
before logging/infrastructure initialization. Later file changes do not alter the
banner. Missing, inaccessible, oversize or invalid artwork aborts initialization;
it is never silently replaced with the framework logo or a ready message.

Programmatic branding needs no source file:

```go
cfg := server.DefaultConfig()
cfg.App.Name = "ACME Management"
cfg.App.Version = "1.0.0"
cfg.Server.Banner.Logo = server.CustomLogo{
    Text: "  /ACME/\n /____/",
    Color: "gradient",
}
cfg.Server.Banner.Subtitle = "Management Platform"
app, err := server.New(server.Options{Config: cfg})
```

For an embedded or confined source, keep Logo.Text empty:

```go
//go:embed assets/logo.txt
var branding embed.FS

cfg.Server.Banner.Logo = server.CustomLogo{File: "assets/logo.txt", Color: "auto"}
app, err := server.New(server.Options{Config: cfg, BannerFS: branding})
```

The same field can borrow an application-owned os.Root.FS. The root/FS remains
application-owned; only the selected file is opened and closed during Init. No
folder scans, route installation, network fetch, image decoder, template engine
or frontend dependency is involved. For the standalone presentation API, supply
Logo.Text to RenderBanner; it never resolves Logo.File itself. The compile-checked
ExampleRenderBanner_customLogo demonstrates this without an HTTP listener.

Custom layout keeps logo, subtitle, separator, application information, component
states and readiness in the existing order, then emits one framework credit:

```text
  /ACME/
 /____/

Management Platform
-------------------------------
Application    ACME Management
Version        1.0.0
Environment    production
HTTP           http://127.0.0.1:43210
Router         + Ready
-------------------------------
+ Application ready

Built with Gomnium - gomnium.dev
```

The ordinary state above is illustrative: only observed initialized/configured
states are emitted by the actual Server. Without a custom subtitle, custom
branding uses the application name; without any custom logo the approved built-in
Gomnium artwork/subtitle stay the default. A subtitle alone can override the
framework subtitle without adding a duplicate framework credit.

Unicode presentation uses `Built with Gomnium · gomnium.dev`. Plain uses an ASCII
hyphen, retaining identical words. The footer is always present once in the
standard custom presentation, including compact fallbacks and monochrome. With
color enabled, the words are muted ANSI gray and only Gomnium gets a restrained
cyan accent. Credit wraps between words at measured narrow widths (unknown width
uses a conservative 31-column budget); the domain stays intact where it fits; extremely narrow output wraps it by grapheme.
Do not include a second credit in the artwork itself. This is a branding element,
not license enforcement or runtime security, and it does not contact gomnium.dev
or require hyperlinks.

| Logo color | Behavior |
| --- | --- |
| empty/auto | Normal banner gradient policy |
| gradient | Explicit cyan → blue → purple, respecting global color policy |
| plain | Default foreground for logo/fallback; status/credit still follow global color |

Global color off, NO_COLOR and TERM=dumb override custom gradient requests.
Truecolor and ANSI fallbacks are unchanged. Raw ANSI sequences in an art file
are rejected; the renderer supplies all styling itself. No user-defined escape
codes or arbitrary color strings are accepted.

#### Custom logo fit and validation

Artwork is never stretched or cut. Auto displays it when a reliable measured
width can hold it and its encoding is supported; narrow terminals can show a
small custom logo without needing the built-in logo's 62 columns. Otherwise it
uses a compact application-name banner. Explicit compact always selects that
name banner. Explicit large or plain uses a conservative 31-cell budget when
width is unknown; oversized artwork still falls back. Plain displays ASCII art
when it fits, and replaces Unicode art with an ASCII application-name banner.
Non-ASCII names use APPLICATION in this fallback header while their actual
identity remains intact in metadata. Long names wrap by grapheme boundaries in
the compact box. No second logo size is required.

Validation bounds raw input to 16 KiB, 32 lines and 256 display cells per line.
UTF-8 must be valid, artwork nonblank and sources exclusive. CRLF is normalized
to LF, and one final newline is treated as a file terminator; all interior lines,
indentation and trailing spaces remain intact. Tabs, lone carriage returns,
C0/C1 controls including ESC/CSI/OSC/BEL, Unicode line separators, bidi/hidden
formatting controls and isolated zero-width graphemes are rejected. ZWJ/ZWNJ
inside visible graphemes and ordinary combining marks/emoji remain supported;
ANSI codes never split a cluster. Subtitle is a bounded single line.

File names must be confined relative resource names (a leading ./ is allowed),
with no parent traversal, absolute path, drive/scheme, backslash or controls.
Default disk reads use os.Root confinement; observed symlinks are rejected. FS
metadata and bounded reads both enforce regular-file/size requirements. Supplied
filesystems and resource trees must be trusted and return promptly; stat/open
inspection does not freeze a hostile tree against concurrent replacement. Never
use untrusted request paths or select configuration/secrets as artwork: text
validation cannot classify the meaning of arbitrary application-owned file data.

The [MIT-licensed uniseg v0.4.7](https://github.com/rivo/uniseg/blob/v0.4.7/LICENSE.txt)
width primitive handles Unicode 15 graphemes without reimplementing segmentation;
it has no runtime module dependencies or styling engine. Gomnium does not mutate
its ambiguous-width setting. As with all terminals, fonts/ambiguous-width policy
and newer Unicode glyphs can differ from width estimates; auto remains conservative
for CJK locale hints and plain/off remain available. Logo and credit rendering
remain stateless, bounded and concurrent with independently owned writers.

Disabled automatic banners load no logo and print no logo or credit. Source
syntax/inline data still undergo ordinary configuration validation. Explicit
WriteBanner retains its existing manual semantics; a file source deliberately
skipped by disabled Init produces a clear not-initialized error for manual output,
rather than doing hidden I/O. Use Logo.Text for standalone/manual rendering.

#### Very narrow terminals

At measured widths 4, 8, 20 and 40, generated metadata/fallback names/long subtitles
and addresses wrap by Unicode display cells. Combining sequences and emoji remain
whole, and complete renderer-generated SGR tokens are copied without splitting.
At widths below 12, a minimal summary shows application name, explicit subtitle,
address and short state (+ OK/✓ OK, WAIT, STOP or FAIL), omitting version,
environment and optional component rows. Hidden failed components still prevent
success. This is a presentation choice only; lifecycle/state checks are unchanged.

The exact large GOMNIUM art is never cropped or reflowed; a measured terminal
narrower than 62 selects a fallback even if large was requested. A fitting custom
logo remains byte-for-byte intact apart from supplied styling. Overly wide custom
art is replaced as a whole by the existing name fallback. Only generated fallback
text/body/credit is wrapped, never the original artwork lines.

The custom-branding credit remains present, including at four columns. Extremely
narrow output can wrap the domain between grapheme clusters, preserving all its
characters; the credit prefers word boundaries before this final wrapping. Colored and monochrome
output have identical visible content. Unknown dimensions use a conservative
body budget based on the selected fallback (explicit unknown-width large retains
its 62-cell presentation); no OS/CI flag establishes a guessed terminal width.

An indivisible grapheme itself wider than the available cells cannot fit without
breaking Unicode. It remains whole in unboxed text rather than panicking on box
padding or cutting bytes. Fonts/ambiguous-cell conventions can also differ from
Unicode estimates. These physical constraints remain limitations; plain/off and
wider terminals are available. The tests cover common CJK, combining and emoji
text plus a deliberately oversized single grapheme.

## Migration from Gofer Server

The original investigation used a read-only local Gofer checkout: the `server/`
files config.go, server.go, hooks.go, routes.go, orm.go, translation.go and
frontend.go, their application call sites, and `docs/reference/go/server.md`.
That historical checkout is no longer bundled with Gomnium. Consult the reviewed
[upstream source](https://github.com/patrickascher/gofer/tree/99ed68644d97742315ca57194d5c90971df9c6ed/server)
and [Markdown reference](https://github.com/patrickascher/gofer/tree/99ed68644d97742315ca57194d5c90971df9c6ed/docs/reference/go/server.md)
when revisiting the comparison. The historical
[documentation URL](https://patrickascher.github.io/gofer/reference/go/server/)
was unavailable through the research tool; its complete local Markdown was read.
No legacy files were changed. Server has no separate legacy test suite; behavior
was also traced through its Router/ORM/translation use.

Gofer applications embedded server.Configuration into a custom config or passed
it directly to package-level New. New reflected over the struct, installed a
global webserver, initialized Router/Database/Cache hooks, optionally generated a
frontend JSON file, parsed a process-global build flag and could exit. Start ran
translation initialization, printed routes and the logo, optionally synchronized
route database rows and called ListenAndServe. Package getters exposed shared
Router, databases, caches, translation and JWT objects; Stop called Close.

| Gofer | Gomnium Server v1 |
| --- | --- |
| One embedded central configuration | Typed Config + Config/Koanf YAML/TOML/JSON and explicit overrides |
| Package New/Start/Stop, one global instance | New/Init/Run/Shutdown on independent application-owned instances |
| Implicit global database/cache access | Named borrowed accessors; instance-local default references |
| Integer RunHook stages | Small explicit declaration-order Component callbacks |
| Router provider, directories/files/favicon | Existing Gomnium Router, confined os.Root files and code-driven embedded assets |
| Frontend custom 404 | Existing bounded public SPA snapshot with API/asset/method/Accept exclusions |
| Reflection frontend tags, whole tagged subtrees | Explicit bounded primitive value tree, versioned JSON endpoint |
| Frontend startup file writes and build flag exit | No global flag parsing, process exit or implicit filesystem publication |
| JWT object/global claims | Existing Auth/session private principals and explicit RBAC/application policy |
| Auth configuration marked frontend-visible | Private credentials stay outside public data selection |
| Translation database work/JSON generation on Start | Explicit Locale initialization and deployment-controlled publishing; static hosting only |
| Route database synchronization | No route persistence, migration or business schema side effects |
| Hardcoded credentialed localhost CORS | Existing validated configurable fail-closed CORS |
| Abrupt Close/deferred panic | Graceful native Shutdown, rollback and joined cleanup errors |
| Unconditional console logo/route dump | TTY-aware configurable colored Gomnium banner after successful startup |

Useful ergonomics remain: one infrastructure file, initialized dependencies before
Controller construction, short main, configured static/frontend hosting and a
clear startup message. Logging, ownership, validation and error handling now
follow each actual Gomnium module's public contract. Provider architecture is
reused rather than ported from unfinished Gofer assumptions. No Gofer libraries,
vulnerabilities, automatic translation writes, singleton model defaults or
frontend-framework requirements were copied. The Skeleton Application is deferred.


## Operational dashboard

The [Operations plugin](https://gitlab.infra.lab.willdoitlater.com/gomnium/plugins/operations) provides the dashboard, scheduler details, and permission-guarded HTTP routes using the server’s database, cache and scheduler providers.

The memory cache can measure string and byte-slice payloads. Unsupported values
or providers return a null size. Payload size excludes keys and allocator
overhead. Set `scheduler.database_check_interval` to a positive duration with
the scheduler enabled to register periodic pool checks. Zero disables the checks.

Applications can pass `cfg.Grid.PageSize` from the `grid.page_size` setting to
their grid constructors. A grid with no explicit page size uses its existing default.
