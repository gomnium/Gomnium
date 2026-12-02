# Module reference

Choose a module to read its maintained reference. Each guide covers the public Go API and the lifecycle of its providers.

| Module | Purpose |
| --- | --- |
| [Server](https://github.com/gomnium/Gomnium/blob/main/server/README.md) | Application configuration, infrastructure assembly, HTTP hosting and graceful shutdown. |
| [Registry](https://github.com/gomnium/Gomnium/blob/main/registry/README.md) | Named typed provider factories and optional dynamic option decoding. |
| [Config](https://github.com/gomnium/Gomnium/blob/main/config/README.md) | Configuration loading and validation, with a [Koanf provider](https://github.com/gomnium/Gomnium/blob/main/config/koanf/README.md). |
| [Cache](https://github.com/gomnium/Gomnium/blob/main/cache/README.md) | Namespaces, TTL, metadata and statistics; [Memory](https://github.com/gomnium/Gomnium/blob/main/cache/memory/README.md) and [Valkey](https://github.com/gomnium/Gomnium/blob/main/cache/valkey/README.md) providers. |
| [Scheduler](https://github.com/gomnium/Gomnium/blob/main/scheduler/README.md) | Typed schedules, cancellation and job observation; [gocron provider](https://github.com/gomnium/Gomnium/blob/main/scheduler/gocron/README.md). |
| [Logger](https://github.com/gomnium/Gomnium/blob/main/logger/README.md) | Native structured logging, explicit outputs and a [slog provider](https://github.com/gomnium/Gomnium/blob/main/logger/slog/README.md). |
| [Router](https://github.com/gomnium/Gomnium/blob/main/router/README.md) | Public/Secure routes, groups, middleware, files and SPA hosting; [stdlib provider](https://github.com/gomnium/Gomnium/blob/main/router/stdlib/README.md) and [CORS](https://github.com/gomnium/Gomnium/blob/main/router/middleware/cors/README.md). |
| [Controller](https://github.com/gomnium/Gomnium/blob/main/controller/README.md) | Typed HTTP actions, decoding, responses, renderers and route registration. |
| [Auth](https://github.com/gomnium/Gomnium/blob/main/auth/README.md) | Local, OIDC, GitHub and LDAP identity, explicit account linking and sessions. |
| [RBAC](https://github.com/gomnium/Gomnium/blob/main/auth/rbac/README.md) | Roles, permissions, inheritance and authorization; ownership/tenant checks remain application policy. |
| [Database](https://github.com/gomnium/Gomnium/blob/main/database/README.md) | SQL pools, explicit transactions and migrations, with a [PostgreSQL provider](https://github.com/gomnium/Gomnium/blob/main/database/postgres/README.md). |
| [ORM](https://github.com/gomnium/Gomnium/blob/main/orm/README.md) | Authoritative Go models, Ent generation, typed model operations and explicit Atlas migration ownership. |
| [Grid](https://github.com/gomnium/Gomnium/blob/main/grid/README.md) | Authorized table metadata, filtering, sorting, pagination and ORM-backed data sources. |
| [Locale](https://github.com/gomnium/Gomnium/blob/main/locale/README.md) | Localization catalogs and metadata; [filesystem publication](https://github.com/gomnium/Gomnium/blob/main/locale/filesystem/README.md) and a [dependency-free client](https://github.com/gomnium/Gomnium/blob/main/locale/client/README.md). |
| [Mailer](https://github.com/gomnium/Gomnium/blob/main/mailer/README.md) | SMTP, templates and attachments; an optional [durable queue](https://github.com/gomnium/Gomnium/blob/main/mailer/queue/README.md). |

Auth's relational identity implementation lives in
[auth/store/orm](https://github.com/gomnium/Gomnium/blob/main/auth/store/orm/README.md). Its
[SCS PostgreSQL session store](https://github.com/gomnium/Gomnium/blob/main/auth/session/postgres/README.md) is a separate
responsibility. Providers and adapters document their own options and guarantees.
