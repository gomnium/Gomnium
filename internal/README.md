# Private tooling

`internal/tooling/docs/` contains [developer guides](tooling/docs/developer/README.md)
and historical source-review notes. It contains no documentation server or site
build. `internal/tooling/` also holds active Go generators, verification helpers,
coverage policy and regression tests; these are not public API.

`internal/scripts/` owns the shared verification, licensing and coverage entry
points. Local tools are installed under `internal/tools/bin/`; generated license
and validation reports go under `internal/reports/`. Both outputs are ignored.
Use `make verify` from the root; see the [verification guide](tooling/docs/developer/validation.md).

Database and ORM are implemented under `database/` and `orm/`. Auth, RBAC,
Locale and Mailer use the current persistence and generation tooling. See the
[development guide](tooling/docs/developer/persistence.md) for the active workflow.
