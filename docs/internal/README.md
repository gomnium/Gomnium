# Framework engineering notes

Use the [public guides](../public/index.md) and [package references](../../README.md#modules) for supported APIs and examples. Maintainers use this directory to track the design, verification and operation of the framework.

## Architecture and review

- [Configuration providers](adr/config.md) records the registry and Koanf design.
- [Database, Ent and Atlas](adr/database-ent-atlas.md) records the architecture inspection and refactor requirements.
- [ORM model and Ent facade](adr/orm-ent-model-facade.md) describes the model and generation boundary.
- [RBAC](adr/rbac.md) records the authorization design.
- [Routes, roles and navigation](routes-roles-and-navigation.md) describes the current route catalog, role grants, drawer composition and the pending navigation redesign.
- [Status and deferred work](status.md) links milestones to the [dated reviews](reviews/). Each review reports checks and paths as they existed at that revision.

## Contributor workflows

| Task | Guide |
| --- | --- |
| Prepare a change or update documentation | [Contributing](contributing.md) · [Writing documentation](documentation.md) |
| Implement a provider or change persistence | [Provider development](provider-development.md) · [Ent and Atlas workflow](persistence.md) |
| Run verification or inspect coverage | [Validation](validation.md) · [GoLand coverage](goland.md) |
| Verify the Auth ORM migration | [PostgreSQL promotion checks](auth-orm-promotion.md) |
| Review dependencies or use the development VM | [Licensing](licensing.md) · [VM operations](vm-workflow.md) |
