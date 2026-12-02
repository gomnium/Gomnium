# Scoped dependency notices

These are unchanged upstream license/copyright notices for the explicitly approved
exceptions and selected direct dependencies. Gomnium's original source remains MIT under the root LICENSE.

- HCL github.com/hashicorp/hcl/v2 v2.18.1: MPL-2.0; exact source is
  https://github.com/hashicorp/hcl/tree/v2.18.1 (Go module release v2.18.1).
- go-textseg github.com/apparentlymart/go-textseg/v15 v15.0.0: the retained combined
  notice includes MIT, Apache-2.0 and Unicode-DFS-2016 text; exact source is
  https://github.com/apparentlymart/go-textseg/tree/v15.0.0.

No upstream source was modified. Include applicable notices in distributed
artifacts. For executables containing MPL code, inform recipients how to obtain
the exact covered source under MPL terms, including any covered modifications.
Release maintainers should archive/provide that source with release evidence and
keep source access available by reasonable timely means. These source URLs and
license files support that process; they do not replace a release-specific source
access notice or the complete notices for other included dependencies.

See [the licensing guide](../../../docs/internal/licensing.md) for policy, scanner evidence and release duties.

- go-mail github.com/wneessen/go-mail v0.8.1: MIT; retained unchanged notice
  in go-mail-v0.8.1/LICENSE. The SMTP subpackage retains upstream BSD source
  notices; dependency scanning checks both packages. No upstream code was copied
  into Gomnium production source or modified.
