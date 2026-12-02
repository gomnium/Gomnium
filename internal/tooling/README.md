# Development tooling

These helpers maintain and validate the Go source. They are not application
runtime dependencies. Python is not required.

| Tool | Why it remains |
| --- | --- |
| `coverage/` | Reads native atomic Go coverage profiles, unions unit/tagged results, discovers production packages, checks generated-file headers, enforces the combined per-package threshold, and exports standard profiles/HTML links. |
| `verify/` | Enforces dependency-license policy and tests the real verification scripts using isolated local fixtures. |
| `orm/`, `authorm/`, `rbacorm/`, `localeorm/`, `mailerorm/`, `gridorm/` | Generate and check the ORM/Ent code used by source and tests. |
| `atlas/` | Generates and checks migration checksums and explicit migration ownership. |
| `localesync/` | Implements the supported locale synchronization/publication commands. |
| `localeclient/` | Generates contract fixtures for the separate Locale JavaScript client tests. |
| `licenses/` | Retains upstream notices and distribution guidance. |
| `docs/developer/` | Contributor guidance, architecture decisions and historical source-review evidence. No site generator or documentation server. |

Use the root Makefile: `make verify`, `make test-tools`,
`make ent-check orm-check atlas-check`, and `make coverage`.
All tooling regression tests use Go's `testing` package. Tests of shell orchestration
substitute local scanner/Docker fixtures; they do not prove live database behavior.
Real service integration remains `make coverage INTEGRATION=1` on an authorized
machine/CI with Docker. Coverage policy compiles to a temporary binary for each
invocation; installed binaries and reports remain ignored.

See [validation](docs/developer/validation.md) for prerequisites and exact policy.
