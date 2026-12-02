# Server custom application branding — 2026-11-01

Implemented the focused custom logo extension. Default Bold Gomnium, startup
ordering beyond the new required artwork snapshot, Router finalization, component
policy, ownership and graceful shutdown are preserved. Stop for owner review;
no Skeleton Application, commit or deployment work was started.

## API and configuration

```yaml
app:
  name: ACME Management
  version: 1.0.0
  environment: production
server:
  banner:
    enabled: true
    style: auto
    color: auto
    logo:
      file: assets/logo.txt
      color: gradient
    subtitle: Management Platform
    show_components: true
```

The existing `BannerConfig` adds `Logo CustomLogo` and `Subtitle string`.
CustomLogo has Text, File and Color. Select Text or File, never both. The same
shape loads through the existing Config/Koanf sources and environment conventions.
No source retains the exact approved built-in logo. No branding registry or second
configuration mechanism was created.

Programmatic example:

```go
cfg := server.DefaultConfig()
cfg.App.Name = "ACME Management"
cfg.Server.Banner.Logo = server.CustomLogo{
    Text: "  /ACME/\n /____/",
    Color: "gradient",
}
cfg.Server.Banner.Subtitle = "Management Platform"
app, err := server.New(server.Options{Config: cfg})
```

Optional `Options.BannerFS fs.FS` supplies an application-owned resource root for
File, including embed.FS and os.Root.FS. Without it, explicit relative names resolve
under the process working directory using os.Root confinement. New validates
configuration and inline data without source I/O. Enabled Init reads/validates one
regular file before logger/infrastructure initialization, closes it and retains an
immutable text snapshot. File contents are never reloaded by rendering. Root/FS
ownership remains with the application; the default temporary root is closed.

The standalone `RenderBanner(io.Writer, BannerInfo, BannerConfig)` accepts Text,
not an unresolved File source. File source misuse returns a safe actionable error
without I/O. Existing `WriteBanner` uses the successful Init snapshot. Disabled
automatic banners read no logo file and print no logo/credit. Their deliberately
unloaded file source cannot be manually rendered later without enabled Init or
direct Text. Configuration syntax/inline text still receives pure validation.

## Layout, color and framework credit

Custom layout is artwork (or application-name fallback), application subtitle,
separator, actual application metadata, observed component statuses, existing
readiness indicator, then one framework credit:

```text
Built with Gomnium · gomnium.dev
```

Plain ASCII uses `Built with Gomnium - gomnium.dev`, preserving wording with safe
punctuation. The standard custom presentation appends this once. It remains in
monochrome and wraps between words at narrow widths, keeping the domain intact.
Colored credit uses muted gray (90) with a restrained cyan (36) Gomnium accent;
it never receives the artwork's bright gradient. Default Gomnium presentation
does not gain a redundant custom-branding footer. Application artwork should not
include its own second credit. This is branding, not licensing enforcement or a
security check; no domain lookup, hyperlink or network access is involved.

Logo.Color empty/auto follows normal banner gradient policy, gradient explicitly
selects the cyan/blue/purple gradient, and plain uses the terminal foreground for
the logo/fallback. Global off, NO_COLOR and TERM=dumb still win. Status/credit
styling remains governed by global color even when the artwork itself is plain.
No arbitrary ANSI strings or optional single-color DSL were introduced.

Unchanged Server facts supply identity/build metadata, actual allocated listener
address and observed states. Invalid required art aborts initialization with
rollback and no readiness. Rendering does not create services, mutate State,
perform connectivity probes or alter the existing ready/failure policy.

## Responsive Unicode handling

Full artwork is preserved exactly when it fits. Auto requires a reliable measured
width and compatible encoding; a small custom logo can fit a terminal narrower
than the built-in logo's 62 cells. Unknown auto width, overly wide artwork or
unsupported Unicode selects an application-name banner. Explicit compact always
chooses the name fallback. Explicit large/plain uses 31 cells as the conservative
unknown-width budget; oversized content still falls back. Plain can show fitting
ASCII art and replaces Unicode art with ASCII name text. Non-ASCII names use
APPLICATION in this fallback header, retaining actual identity in metadata.

Names wrap along grapheme boundaries in the compact box. Artwork lines are never
individually truncated, stretched or wrapped. Subtitles/credit can wrap between
words. No second logo variant is required. All existing default goldens remain
unchanged.

Pinned `github.com/rivo/uniseg v0.4.7` supplies Unicode 15 grapheme segmentation
and terminal cell estimates, including combining marks, wide CJK characters and
emoji/ZWJ clusters. Gradient coloring advances display columns, placing ANSI
only before complete clusters. This avoids reinventing mature Unicode rules.
The [version's MIT license](https://github.com/rivo/uniseg/blob/v0.4.7/LICENSE.txt)
and [dependency-free go.mod](https://github.com/rivo/uniseg/blob/v0.4.7/go.mod)
were reviewed; the repository dependency license gate passes. It is a width
primitive, not a terminal styling/UI framework. Gomnium does not mutate its global
ambiguous-width setting. No license policy exception or scanner exclusion changed.

## Validation and source confinement

- Raw artwork: maximum 16 KiB, 32 lines and 256 display cells per line.
- Valid nonblank UTF-8; CRLF normalizes to LF and one final newline is treated as
  a file terminator. Interior blank lines/indentation/trailing spaces survive.
- Tabs, lone CR, C0/C1 controls including ESC/CSI/OSC/BEL, Unicode line separators,
  bidi/hidden format controls and isolated zero-width clusters reject. Ordinary
  visible combining/ZWJ emoji sequences remain supported.
- Subtitle: single-line safe UTF-8, maximum 256 bytes.
- File names: confined relative logical resources, maximum 1024 bytes, with a
  leading ./ allowed. Absolute names, parent traversal, backslashes, drive/scheme
  colons and controls reject. Observed symlinks and nonregular files reject.
- Both metadata checks and a max+1 bounded read enforce file size, including an
  FS that understates length. Errors name the safe logo stage/constraint without
  printing content, credentials or a private filesystem diagnostic.

Application-controlled sources must remain trusted and return promptly. Stat/open
inspection does not freeze an adversarially writable resource tree. No HTTP request
path or automatic directory scan selects artwork. Text validation cannot determine
whether deliberately selected application data contains secrets; choose public
branding assets only. No template engine or executable callbacks enter logo data.

## Files

- New `server/logo.go`: bounded pure validation, confined file snapshot loading,
  Unicode cluster-aware rendering, application fallback and framework credit.
- Updated `server/config.go`, `server/server.go`, `server/infrastructure.go`,
  `server/banner.go`: typed branding fields, borrowed BannerFS, private immutable
  text snapshot, early initialization stage and presentation integration.
- New `server/logo_test.go`, `server/testdata/banner/acme.txt`; updated
  `server/example_test.go` with a public compile/execution-checked renderer example.
- `go.mod`, `go.sum`: one pinned direct MIT width library, no runtime transitive
  module requirements or unrelated version changes.
- Canonical docs: Server README, API, configuration, lifecycle and operations
  references. Existing explicit Zensical pages resynchronized; no new navigation
  entry/allowlist expansion was needed.
- `AGENTS.md`, developer status and this private handoff.

No Router, Auth, ORM, Grid, Mailer, Cache or Scheduler production source, schema
or migration was edited. Git metadata is unavailable in this source export; no
Git mutation, publication or deployment was attempted.

## Verification actually executed

Passed after final fixes:

```sh
go test -race ./server/... -count=1
make verify MODULE=server
make coverage MODULE=server
make verify
python3 internal/tooling/docs/docs.py sync
python3 internal/tooling/docs/docs.py check
python3 internal/tooling/docs/docs.py test
python3 internal/tooling/docs/docs.py build
python3 internal/tooling/docs/docs.py check-site
```

The full gate includes formatting, read-only tidy/static/vet, unit/race tests,
license compliance and build. Logs are ignored under internal/reports/server-custom.
Documentation passes 35 regressions, strict build and validation of 146 pages,
links/anchors/assets/search. The existing default large/compact/plain goldens pass.

| Affected handwritten production package | Covered / statements | Unit coverage |
| --- | ---: | ---: |
| server | 1160 / 1201 | 96.59% |

Tests cover file/string/embedded-FS sources, custom subtitle/credit ordering and
deduplication, monochrome/muted accent/gradient/ANSI fallbacks, unsupported sources,
UTF-8/control/escape/bidi/size/line/cell bounds, accurate combining/CJK/emoji
positions without splitting clusters, regular-file/error/symlink/traversal handling,
lying size metadata, default/custom responsive modes, unknown/tiny/plain output,
disabled/no-I/O rendering, immutable post-Init snapshots, concurrency, unchanged
actual state/readiness and public examples. An initial doctest assertion assumed
the credit never wrapped; it was corrected to compare the preserved words rather
than dropping responsive behavior. All final checks above pass.

Verification used existing disk-backed TMPDIR/GOMODCACHE/GOCACHE and an ignored
writable GOPATH for checksum database updates. An initial dependency download
could not write the read-only home sumdb; writable cache selection resolved this
without disabling checksum verification, changing permissions or touching shared
home caches. No Docker, sudo, integration container, external SMTP or domain fetch
was used. Existing trusted PostgreSQL gates are unchanged and were not executed
for this branding-only task.

## Remaining limitations

Font/emoji/ambiguous-width conventions can differ from Unicode 15 cell estimates;
auto retains conservative CJK/unknown/redirected behavior and plain/off remain
available. No interactive terminal appearance or cross-platform console UI was
observed. Extremely narrow terminals may wrap metadata and intact long credit
words/domain. Explicit large/plain with unknown width uses a safe budget rather
than assuming wide output. File loading is synchronous over trusted regular
sources; arbitrary supplied FS implementations cannot be forcibly interrupted.
No reload, compact-logo DSL, arbitrary ANSI color strings or network branding
service is implemented.

Ready for owner source review. Skeleton Application remains deferred.
