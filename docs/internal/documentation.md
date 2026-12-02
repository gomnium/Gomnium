# Writing framework documentation

The [public guides](../public/index.md) teach application developers how to get started and find module references. Each public module and independently configured provider keeps a canonical README beside its Go source. The root README introduces the project and links to the modules.

Keep architectural design records in `docs/internal/adr/`, dated verification and handoffs in `docs/internal/reviews/`, and maintainer procedures in this directory. The [engineering index](README.md) connects these records to their workflows. The shared [documentation repository](https://github.com/gomnium/docs) builds the public site from the public guides and package READMEs.

## Keep each README useful

Start with purpose and import path, then a runnable quick start. Cover the public
operations people actually use, relevant option types/defaults, validation and
error behavior, resource ownership, lifecycle/concurrency, and known limitations.
Keep provider details local to that provider. Use searchable headings and a
short reference index for longer modules. Explain implemented behavior only.

Use repository-relative Markdown links and ordinary heading anchors. When a
heading changes, update incoming links. Prefer one maintained example over
multiple copies that drift. Exercise or compile-check example code through the
module's existing Go tests where practical. Do not create a README generator,
new doc-server dependency or documentation deployment job for routine edits.

## Review

Check changed links and anchors in the GitHub Markdown preview. Run the existing Go tests when an example or public behavior changes. For changes that affect the published layout, use the [central build instructions](https://github.com/gomnium/docs#build-locally) with the local Framework checkout.

Historical reviews preserve their original commands and evidence. Use the [current validation guide](validation.md) for today's checks.
