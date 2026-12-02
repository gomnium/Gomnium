# Gomnium

[![Go coverage](https://raw.githubusercontent.com/gomnium/Gomnium/coverage-badge/go-coverage.svg)](https://github.com/gomnium/Gomnium/actions/workflows/ci.yml)

Composable Go backend modules with explicit provider contracts, typed options
and application-owned lifecycles. Gomnium is in active development. Modules can
be used independently; Server assembles them when an application needs a shared
bootstrap and HTTP lifecycle.

The backend is frontend-framework independent. Clients consume ordinary HTTP/JSON
contracts and choose their own rendering, routing and state management.

## Modules

Each module and independently documented provider keeps one `README.md` beside
its source. Open the relevant README directly in the repository; no documentation
server, static-site generator or deployment is required.

| Module | Purpose |
| --- | --- |
| [Server](server/README.md) | Application configuration, infrastructure assembly, HTTP hosting and graceful shutdown. |
| [Registry](registry/README.md) | Named typed provider factories and optional dynamic option decoding. |
| [Config](config/README.md) | Configuration loading and validation, with a [Koanf provider](config/koanf/README.md). |
| [Cache](cache/README.md) | Namespaces, TTL, metadata and statistics; [Memory](cache/memory/README.md) and [Valkey](cache/valkey/README.md) providers. |
| [Scheduler](scheduler/README.md) | Typed schedules, cancellation and job observation; [gocron provider](scheduler/gocron/README.md). |
| [Logger](logger/README.md) | Native structured logging, explicit outputs and a [slog provider](logger/slog/README.md). |
| [Router](router/README.md) | Public/Secure routes, groups, middleware, files and SPA hosting; [stdlib provider](router/stdlib/README.md) and [CORS](router/middleware/cors/README.md). |
| [Controller](controller/README.md) | Typed HTTP actions, decoding, responses, renderers and route registration. |
| [Auth](auth/README.md) | Local, OIDC, GitHub and LDAP identity, explicit account linking and sessions. |
| [RBAC](auth/rbac/README.md) | Roles, permissions, inheritance and authorization; ownership/tenant checks remain application policy. |
| [Database](database/README.md) | SQL pools, explicit transactions and migrations, with a [PostgreSQL provider](database/postgres/README.md). |
| [ORM](orm/README.md) | Authoritative Go models, Ent generation, typed model operations and explicit Atlas migration ownership. |
| [Grid](grid/README.md) | Authorized table metadata, filtering, sorting, pagination and ORM-backed data sources. |
| [Locale](locale/README.md) | Localization catalogs and metadata; [filesystem publication](locale/filesystem/README.md) and a [dependency-free client](locale/client/README.md). |
| [Mailer](mailer/README.md) | SMTP, templates and attachments; an optional [durable queue](mailer/queue/README.md). |

Auth's relational identity implementation lives in
[auth/store/orm](auth/store/orm/README.md). Its
[SCS PostgreSQL session store](auth/session/postgres/README.md) is a separate
responsibility. Providers and adapters document their own options and guarantees.

## Quick start

Use Go 1.27.0 or later, as declared by `go.mod`. The module identity remains
`github.com/gomnium/gomnium`; hosting this checkout on GitLab does not rename its
imports or create a public GitHub mirror. Work from the checked-out source until
the release/distribution arrangement is established.

Run the existing examples:

```sh
go test ./cache -run '^ExampleNew$' -v
go test ./registry -run '^ExampleRegister$' -v
```

A Memory cache needs no external service:

```go
package main

import (
    "fmt"
    "time"

    "github.com/gomnium/gomnium/cache"
    "github.com/gomnium/gomnium/cache/memory"
)

func main() {
    m, err := cache.New(memory.Name, memory.Options{})
    if err != nil {
        panic(err)
    }
    defer m.Close()

    if err := m.Set("answer", 42, time.Minute); err != nil {
        panic(err)
    }
    item, err := m.Get("answer")
    if err != nil {
        panic(err)
    }
    fmt.Println(item.Value) // 42
}
```

The provider import registers its factory. Each successful construction creates
an independent instance; the creator owns cleanup. Namespace views borrow their
manager's lifecycle. Memory retains values by reference, so synchronize shared
mutations yourself. Valkey uses remote storage and an explicit codec; providers
are not interchangeable without considering those guarantees.

For a complete application, start with [Server's quick start](server/README.md#quick-start).

## Documentation

The module README is the documentation: purpose and import path, a working
example, options/defaults, important operations, errors, ownership and lifecycle,
and known constraints. Provider-specific guidance belongs in the provider's
README. Longer modules have a detailed-reference section in the same file.
Use normal relative links and heading anchors; edit the Markdown directly.

The [framework documentation](https://gitlabpages.infra.lab.willdoitlater.com/gomnium/gomnium/)
includes a getting-started guide and module directory. To preview changes locally,
install `requirements-docs.txt` into a Python virtual environment and run
`zensical serve` from the repository root. Edit the hero, artwork paths, and palette
in `zensical.toml`.

## Development and verification

Run the existing checks from the repository root:

```sh
make ent-check orm-check atlas-check
make verify
make test-tools
```

Real PostgreSQL/Valkey integration and combined coverage remain a trusted gate;
unit tests do not establish SQL correctness. An authorized developer or CI with
the existing container setup also runs:

```sh
make coverage INTEGRATION=1
make locale-client-test
```

The Locale client checks require the existing Node >=24 prerequisite. Go owns
coverage analysis and verification regression tests; Python is not required. See the
[tooling overview](internal/tooling/README.md),
[verification guide](internal/tooling/docs/developer/validation.md) and [AGENTS.md](AGENTS.md).
Agents do not commit, push, deploy or change runtime permissions.

## Historical reference and license

Historical Gofer source is maintained in its separate
[upstream repository](https://github.com/patrickascher/gofer), not a local
`legacy/` checkout. SQL compatibility fixtures with `legacy` in their path are
active tests and must remain.

Gomnium's original code is licensed under the [MIT License](LICENSE),
Copyright (c) 2026 Patrick Ascher. Dependencies retain their own licenses and
applicable notice/redistribution requirements.

GitHub Actions runs framework verification, unit coverage and license checks. The [shared documentation repository](https://github.com/gomnium/Docs) builds and publishes the guides from this repository and the module READMEs beside the Go source.
