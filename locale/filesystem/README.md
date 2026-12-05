# Filesystem catalog publisher

`github.com/gomnium/gomnium/locale/filesystem` explicitly publishes every enabled
language from one Locale snapshot. It keeps the native `locale.Catalog` JSON
contract. The application chooses the output directory and owns its `os.Root`:

```go
root, err := os.OpenRoot(outputDirectory) // existing application-owned directory
if err != nil { return err }
defer root.Close() // drain concurrent publications first
publisher, err := filesystem.New(root)
if err != nil { return err }
snapshot, err := service.PublicationSnapshot(ctx, actor) // explicit Publish grant
if err != nil { return err }
manifest, err := publisher.Publish(ctx, snapshot)
```

`New` performs no filesystem I/O. `Publish` is the explicit writing operation;
imports, translation lookup and Snapshot.Export never publish files. Applications
can also supply a previously loaded committed snapshot directly, accepting its
point-in-time version. No database query is made by the publisher.

## Editable catalogs

A host with a trusted source loader and an editable store can use
`filesystem.Catalog` directly. Pass the public descriptors from installed
modules to `Initialize`. The catalog imports initial values and preserves
saved edits and intentional clears on subsequent synchronization.

```go
catalog := filesystem.Catalog{
    Editor:    locale.Editor{Store: store},
    Directory: liveDirectory,
    Source:    source,
}
if err := catalog.Initialize(ctx, descriptors); err != nil {
    return err
}
```

After authorized edits, call `catalog.Publish(ctx)` to publish the current
committed state. If the filesystem write fails, retry publication. The edit
may already have committed. Live revisions start at `LiveRevisionBase` so
clients can distinguish live data from an older bundled publication.

For static assets, `PublishDirectory(ctx, directory, state)` publishes a
snapshot at the supplied revision. Both helpers accept a trusted path and
create the directory when needed. `Languages(directory)` reads the validated
manifest and returns sorted tags. A missing manifest matches `os.ErrNotExist`.

## Files and manifest

The directory contains `manifest.json` and files such as
`en.9f…64-hex-digits….json`, `de.<sha256>.json`, `fr.<sha256>.json`. Each full SHA-256
hash covers the exact UTF-8 JSON bytes, including the final newline. Compact Go
JSON serialization sorts map keys deterministically; no timestamp or directory
path participates in content or naming. The catalogs themselves remain native:

```json
{"version":12,"language":"en","languages":[{"tag":"en","name":"English","enabled":true,"default":true}],"messages":{"common.save":{"other":"Save {{.Name}}"}},"message_languages":{"common.save":"en"}}
```

The manifest has this structure (the abbreviated digest below is illustrative;
actual digests are exactly 64 lowercase hexadecimal characters):

```json
{
  "format": "gomnium.locale.v1",
  "revision": "12",
  "default_language": "en",
  "catalogs": {
    "en": {"file":"en.<sha256>.json","sha256":"<sha256>","bytes":257},
    "de": {"file":"de.<sha256>.json","sha256":"<sha256>","bytes":391}
  }
}
```

`bytes` is the actual file length, not the illustrative number above. Manifest
revision is a decimal string to retain uint64 precision in JavaScript. Native
catalog `version` remains unchanged. Export follows exactly Snapshot.Export:
public active source defaults plus current approved translations/fallbacks;
no drafts, obsolete/stale content, private descriptors, translator context or
machine/history fields are written. Every enabled language gets a file, including
languages that currently obtain every message through fallback.

## Atomicity, locking and failures

Publishers use the same persistent `.gomnium-locale.lock` advisory file lock,
including across processes and separate Publisher instances. Waiting observes
context cancellation. The lock is released by descriptor close or process exit;
never unlink it while publishers can run. Linux, macOS, DragonFly/FreeBSD/NetBSD/
OpenBSD are supported. Other platforms return `ErrUnsupported`, with no unsafe
lock-free fallback. Use a local filesystem supporting coherent advisory locks,
hard links, atomic same-directory rename and directory fsync; network filesystems
and other platforms are unverified.

Each new catalog is written to an exclusively created random staging file,
synced/closed, then installed by hard link without replacing an existing name.
Existing hash files must have identical bytes. Referenced files and directory
entries are synced before the complete staged manifest replaces `manifest.json`
atomically, last. Readers see either a complete old or complete new publication.
Context cancellation is checked before commit; blocked OS writes cannot be
forcibly interrupted. Source snapshots are immutable during this process.

Older revisions return `locale.ErrStale` under the same lock, before installing
catalog files. Equal revisions must have identical canonical manifest/content;
otherwise they return `locale.ErrConflict`. Repetition is idempotent. An unrecognized
or malformed existing manifest is never overwritten. Non-conflicting prior hash
files and unrelated content remain untouched on every path. Interrupted work can
leave unreferenced hash/staging files; retries are safe and no automatic garbage
collector or directory-wide cleanup is supplied.

An error before manifest rename leaves the previous manifest unchanged. If the
rename succeeds but final directory fsync fails, `ErrUncertain` returns alongside
the new Manifest: it may already be visible, but power-loss durability is unknown.
Reload/reconcile explicitly; never roll back over a visible newer revision.
Prior hashed catalogs remain present. Successful fsync/rename cannot guarantee
against faulty storage or unauthorized filesystem modification.

All generated names are single basenames; files open with no-follow flags and
regular-file checks through the borrowed Root. Symlinks at manifest/lock/catalog
names are rejected. Root confines operations even if a parent directory moves.
The application must open its trusted configured output boundary and prevent
untrusted writers, mount changes and lock-file replacement; an os.Root is not
protection against privileged actors or arbitrary hard links/mounts. The reserved
manifest, lock and content-addressed names belong exclusively to this publisher.
No other files are scanned or deleted. Catalog reads are bounded to 128 MiB and
manifest reads to 64 KiB.

See the [administrative publication guide](../README.md#explicit-filesystem-publication) and
[neutral client](../client/README.md) for command and browser integration.
