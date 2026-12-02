# Bold Gomnium banner — 2026-11-01

Implemented the focused visual/terminal-output update. Server lifecycle,
dependency construction, Router/Controller finalization, ownership, signals and
graceful shutdown behavior are unchanged. Stop for owner source review; Skeleton
Application work was not started.

## Files changed

- Runtime: `server/banner.go`, `server/config.go`,
  `server/terminal_unix.go`, `server/terminal_other.go`.
- Tests: new `server/banner_test.go`; existing banner assertions replaced in
  `server/public_banner_test.go`, preserving its public JSON/HTTP log tests.
- New golden fixtures: `server/testdata/banner/{large,compact,plain}.txt`.
- YAML examples: `server/testdata/config.yaml` and
  `server/testdata/minimal/config.yaml`.
- Public docs: `server/{README,api,configuration,operations}.md`; existing
  explicit Zensical pages resynchronized, without new pages/navigation entries.
- Agent/developer records: `AGENTS.md`, developer `status.md` and this handoff.

No Router, Auth, ORM, Grid, Mailer or other core runtime was edited. No new
dependency, dependency version, generated model, schema/migration or license
policy change was introduced. Git metadata is unavailable in this source export;
no Git mutation, publication or deployment was attempted.

## Approved logo and gradient

```text
 ██████╗  ██████╗ ███╗   ███╗███╗   ██╗██╗██╗   ██╗███╗   ███╗
██╔════╝ ██╔═══██╗████╗ ████║████╗  ██║██║██║   ██║████╗ ████║
██║  ███╗██║   ██║██╔████╔██║██╔██╗ ██║██║██║   ██║██╔████╔██║
██║   ██║██║   ██║██║╚██╔╝██║██║╚██╗██║██║██║   ██║██║╚██╔╝██║
╚██████╔╝╚██████╔╝██║ ╚═╝ ██║██║ ╚████║██║╚██████╔╝██║ ╚═╝ ██║
 ╚═════╝  ╚═════╝ ╚═╝     ╚═╝╚═╝  ╚═══╝╚═╝ ╚═════╝ ╚═╝     ╚═╝

GO APPLICATION FRAMEWORK
```

The immutable constant matches the approved artwork exactly. Six 62-cell rows
and the seven G/O/M/N/I/U/M glyph boundaries are tested independently, including
the narrow I and U. No tabs or alternative artwork were introduced.

Each visible logo column receives an interpolated color across two linear
segments: #67E8F9 -> #60A5FA -> #A78BFA. Positions use the approved single-cell
runes, never UTF-8 byte offsets. Spaces retain placement and each styled row
resets ANSI. COLORTERM=truecolor/24bit or TERM ending in -direct advertises
24-bit support; otherwise bright ANSI 96/94/95 is used. Status colors use
green/yellow/red; ordinary identity/address metadata remains unstyled. No styling
is added to structured application logs.

## Responsive behavior and options

```yaml
server:
  banner:
    enabled: true
    style: auto
    color: auto
    show_components: true
```

- Style: auto/large/compact/plain. Empty Style in existing typed configurations
  means auto. DefaultConfig and file Load show components by default; complete
  new BannerConfig literals choose their own ShowComponents value.
- Auto: real UTF-8 terminal + measured width >=62 selects large; narrower or
  unknown-width UTF-8 terminals select compact. Non-TTY/unknown encoding,
  TERM=dumb, ambiguous-width CJK locale hints and unsupported terminal platforms
  select plain. Width is read from the output descriptor's existing Unix ioctl;
  COLUMNS, Linux, CI and Docker never establish dimensions.
- Compact is at most 32 columns and can shrink to 28; smaller widths omit the
  box and split the uppercase subtitle between words. Plain uses the approved
  ASCII box/indicators. Metadata is retained and may wrap on tiny terminals.
- Color auto requires a recognized actual terminal. on explicitly forces color
  for custom/redirected writers; off always disables it. NO_COLOR (even empty)
  and TERM=dumb override on. Unknown color capabilities fall back to bright ANSI
  only when styling was otherwise enabled; ordinary redirected auto is plain.
- Explicit large/compact opts into Unicode. Plain changes presentation glyphs,
  not application identity text; it does not transliterate Unicode names.

## Presentation API and startup integration

`RenderBanner(io.Writer, BannerInfo, BannerConfig) error` is independent of Server
startup. It reads terminal/environment hints, validates safe identity/address/
state and observed component data, builds output locally and writes once. It
does no service initialization, connectivity checks, listener creation, logging,
application mutation or background work. Disabled output is a no-op. Separate
writers can render concurrently; callers synchronize shared writers.

`BannerInfo` includes Application, Version, Environment, Address, State and
Components. Each BannerComponent has an ASCII Name and a whitelisted observed
Status, never arbitrary provider diagnostics. Invalid/control-bearing values and
credential-bearing origin URLs reject before output. Supplied public values still
require caller classification; Server never passes its private Config.

`app.WriteBanner` creates a detached safe snapshot and preserves explicit manual
rendering even when automatic output is disabled. Built-in HTTP prints its actual
http:// bound address, including an allocated port when configured with 0.
Injected listeners show the actual socket without guessing TLS scheme. Version
uses configured application build metadata or Go runtime build information.

Database/Cache are Initialized after successful Init, Router is Ready only while
Running, Auth/Locale/Mailer are Configured and Scheduler uses its native observed
status. Disabled optional modules are omitted. Explicit Disabled statuses are
supported by the standalone renderer. A failed component suppresses the ready
footer even when show_components=false. Created/Starting/Failed or unbound
snapshots cannot claim application readiness. Partial initialization snapshots
remain conservative rather than reporting initialized dependencies early.

The existing automatic startup call is unchanged: output occurs only after
initialization/checks/finalization and actual listener binding. A failing
component follows existing error handling and produces no success banner. No
import/New/Init output, automatic route enumeration or secret dump exists.

## Verification actually executed

Environment: Go 1.27.3 linux/arm64, existing writable `.cache/gomod` and
`.cache/go-build`, disk-backed `internal/reports/server-tmp`. No Docker, sudo or
shared cache/system changes were used. Logs are ignored under
`internal/reports/server-bold/`.

Passed:

```sh
go test ./server -count=1 -coverprofile=internal/reports/server-bold/unit.out
make verify MODULE=server
make coverage MODULE=server
go test -race ./server/... -count=1
make verify
python3 internal/tooling/docs/docs.py sync
python3 internal/tooling/docs/docs.py check
python3 internal/tooling/docs/docs.py test
python3 internal/tooling/docs/docs.py build
python3 internal/tooling/docs/docs.py check-site
```

The full verify gate includes read-only formatting/tidy, vet/static checks,
unit/race tests, dependency license compliance and build. Documentation passed
35 regressions, strict build and validation of all 146 pages/links/anchors/assets/
search entries. Publication remains the existing README plus ten Server guides.

| Affected handwritten production package | Covered / statements | Coverage |
| --- | ---: | ---: |
| server | 947 / 988 | 95.85% |

Tests include exact artwork/glyph widths, representative golden outputs, every
style, measured/unknown widths, truecolor anchors/standard ANSI/monochrome,
ANSI-stripped alignment, NO_COLOR/dumb/redirected/unknown/CJK capability policy,
disabled output, identity/version, actual ephemeral HTTP port, real observed
optional services, startup failure, hidden failed component rows, no secret
export, partial initialization and concurrent rendering without Server mutation.

## Remaining limitations

Environment encoding/color hints cannot prove physical glyph/font or truecolor
support. Auto is deliberately conservative; force a style only when appropriate,
or use plain/off. Existing terminal width probing covers supported Unix targets;
other platforms use safe unknown capabilities. Tests inject terminal capabilities
for deterministic width branches; actual interactive terminal appearance and
cross-platform console rendering were not observed. Monospaced approved blocks
are treated as single cells, with ambiguous CJK locales declined in auto.

Very narrow terminals can wrap full metadata. Long-lived availability may change
after any presentation snapshot; Configured/Initialized do not assert live remote
connectivity. No new service probes or lifecycle policy were added to rendering.
External SMTP delivery and trusted PostgreSQL integration gates remain unrelated,
unchanged and unexecuted for this visual-only task.

Ready for owner source review. The Skeleton Application remains deferred.
