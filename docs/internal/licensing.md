# Dependency licenses and distribution

Gomnium's original code remains MIT under the unchanged root LICENSE, Copyright
(c) 2026 Patrick Ascher. Third-party source keeps its own licenses and notices. Unchanged notices for the
two exceptions are retained under [internal/tooling/licenses](../../internal/tooling/licenses/README.md).
Nothing here applies Gomnium's copyright or MIT license to upstream source.

## Default policy and approved exceptions

The standard allowlist remains MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause and ISC.
The owner explicitly approved these two scoped exceptions for Ent/Atlas:

| Module | Resolved/reviewed version | License |
| --- | --- | --- |
| github.com/hashicorp/hcl/v2 | v2.18.1 | MPL-2.0 |
| github.com/apparentlymart/go-textseg/v15 | v15.0.0 | Unicode-DFS-2016 for Unicode tables; other module portions retain MIT/Apache notices |

`internal/scripts/license-check.sh` uses the existing pinned go-licenses v2.0.1
scanner in report mode without ignoring any library. The existing Go report helper
checks every CSV license against the default allowlist or the exact exception's
resolved module/version, using `go list -m -json all`. Prefix lookalikes, a different
nested module, replacement sources, unreviewed versions and other MPL/Unicode
libraries are rejected. Unknown/incomplete/scanner-failure results fail closed.
The same rules apply to ordinary and integration-tagged test graphs, including
development tooling. `make license-report` preserves the complete CSV evidence;
`make license-check` enforces policy. Recheck upgrades and keep the version record
and notices synchronized; ask separately for any new license exception.

Ent v0.14.6 and the open-source Atlas Go module v1.3.0 are Apache-2.0. The project
uses source-built Go tooling; approval of these libraries does not approve a
commercial Atlas CLI distribution or its separate terms. Database and its
PostgreSQL connectivity package do not import Ent or Atlas. The optional Auth Ent
graph includes Ent's standard generated schema tooling, so its binary graph can
include Atlas/HCL even when production performs no migrations. Do not claim these
libraries are exclusively development dependencies. No MySQL/SQLite provider is
introduced by the ORM dialect libraries.

## Distributing binaries containing covered code

For externally distributed executables containing HCL, retain the covered source's
license/copyright notices, make the applicable MPL-covered source available and
inform recipients how to obtain it. Include covered modifications if any; this
project does not modify HCL. Provide an accurate source-access notice for the exact
module version and any replacement/patch used, with MPL terms. Keep access available
by reasonable, timely means; bundling a source archive is an option. A dependency
CSV alone is not a source-access notice. Separate original Gomnium files remain
MIT. See [MPL §§3.1–3.4](https://www.mozilla.org/en-US/MPL/2.0/) and
[Mozilla's distribution FAQ](https://www.mozilla.org/en-US/MPL/2.0/FAQ/).

For the Unicode data in go-textseg, preserve the full copyright and permission
notice with copies or associated distribution documentation, including the
upstream Unicode disclaimer and name-use restrictions. Preserve the MIT and
Apache notices for its other portions too. The exact combined upstream notice is
[go-textseg v15.0.0 LICENSE](https://github.com/apparentlymart/go-textseg/blob/v15.0.0/LICENSE).
Do not relabel it as solely MIT because one portion uses MIT.

Before a release, generate the complete license report, retain all relevant
third-party license/notice texts and obtain the exact source artifacts from the
verified module cache or upstream source for the recorded versions. Supply source
access instructions with the distributed executable. The HCL source and license
are [v2.18.1](https://github.com/hashicorp/hcl/tree/v2.18.1) and
[its LICENSE](https://github.com/hashicorp/hcl/blob/v2.18.1/LICENSE). Archive required
sources/notices with release evidence rather than relying only on a mutable URL.
No release or binary distribution is performed by routine verification.

The scanner cannot certify all assembly/C dependencies, platforms/build tags or
documentation ecosystems. Those existing limits are not exceptions to the policy.
