# Module reference

Choose a module to open its maintained README in GitLab. Each guide covers the public Go API and the lifecycle of its providers.

| Module | Purpose |
| --- | --- |
| [Server](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/server/README.md) | Application configuration, infrastructure assembly, HTTP hosting and graceful shutdown. |
| [Registry](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/registry/README.md) | Named typed provider factories and optional dynamic option decoding. |
| [Config](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/config/README.md) | Configuration loading and validation, with a [Koanf provider](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/config/koanf/README.md). |
| [Cache](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/cache/README.md) | Namespaces, TTL, metadata and statistics; [Memory](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/cache/memory/README.md) and [Valkey](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/cache/valkey/README.md) providers. |
| [Scheduler](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/scheduler/README.md) | Typed schedules, cancellation and job observation; [gocron provider](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/scheduler/gocron/README.md). |
| [Logger](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/logger/README.md) | Native structured logging, explicit outputs and a [slog provider](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/logger/slog/README.md). |
| [Router](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/router/README.md) | Public/Secure routes, groups, middleware, files and SPA hosting; [stdlib provider](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/router/stdlib/README.md) and [CORS](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/router/middleware/cors/README.md). |
| [Controller](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/controller/README.md) | Typed HTTP actions, decoding, responses, renderers and route registration. |
| [Auth](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/auth/README.md) | Local, OIDC, GitHub and LDAP identity, explicit account linking and sessions. |
| [RBAC](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/auth/rbac/README.md) | Roles, permissions, inheritance and authorization; ownership/tenant checks remain application policy. |
| [Database](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/database/README.md) | SQL pools, explicit transactions and migrations, with a [PostgreSQL provider](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/database/postgres/README.md). |
| [ORM](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/orm/README.md) | Authoritative Go models, Ent generation, typed model operations and explicit Atlas migration ownership. |
| [Grid](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/grid/README.md) | Authorized table metadata, filtering, sorting, pagination and ORM-backed data sources. |
| [Locale](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/locale/README.md) | Localization catalogs and metadata; [filesystem publication](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/locale/filesystem/README.md) and a [dependency-free client](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/locale/client/README.md). |
| [Mailer](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/mailer/README.md) | SMTP, templates and attachments; an optional [durable queue](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/mailer/queue/README.md). |

Auth's relational identity implementation lives in
[auth/store/orm](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/auth/store/orm/README.md). Its
[SCS PostgreSQL session store](https://gitlab.infra.lab.willdoitlater.com/gomnium/gomnium/-/blob/main/auth/session/postgres/README.md) is a separate
responsibility. Providers and adapters document their own options and guarantees.
