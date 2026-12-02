# README-based documentation

The current owner decision is to keep documentation in the repository, without
a documentation server or static-site build.

## Structure

- Root `README.md`: project purpose, module index, a small working example and
  development commands.
- Each public module: one useful `README.md` beside its source. Independently
  configured providers/adapters keep their own README.
- Developer operations and historical evidence: existing internal contributor
  notes, not public module references and not a separately published website.

The former 103 public guide files have been consolidated into their owning
module READMEs. Those READMEs are ordinary hand-maintained source, not generated
files. Existing examples and API/security/lifecycle details were retained;
relative links and heading anchors were adjusted for the combined documents.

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

Read the changed Markdown and verify links to files and sections. Review the
rendered README in GitLab during normal code review. Run the project's existing
code tests when examples, public behavior or executable tooling change. There is
no `docs.py`, sync, strict-site build, preview tunnel or Pages validation step.
Verification and coverage tooling use Go; no Python prerequisite remains.

Historical reports may mention old Zensical builds and former guide filenames.
Those are historical evidence, not active commands or current documentation
requirements. Old ignored documentation virtual environments/caches need not be
deleted for this source cleanup; do not remove unrelated working caches.
