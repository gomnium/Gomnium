# Private tooling

The [engineering notes](../docs/internal/README.md) cover contributor workflows, architecture and historical reviews. `internal/tooling/` holds Go generators, verification helpers, coverage policy and regression tests.

`internal/scripts/` owns the shared verification, licensing and coverage entry
points. Local tools are installed under `internal/tools/bin/`; generated license
and validation reports go under `internal/reports/`. Both outputs are ignored.
Use `make verify` from the root; see the [verification guide](../docs/internal/validation.md).

Database and ORM are implemented under `database/` and `orm/`. Auth, RBAC,
Locale and Mailer use the current persistence and generation tooling. See the
[development guide](../docs/internal/persistence.md) for the active workflow.
