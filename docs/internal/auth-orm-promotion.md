# Auth ORM promotion: trusted PostgreSQL verification

The trusted dev Auth security/concurrency suite passed before retirement. The
old PostgreSQL UserStore and duplicate native graph are now removed; Auth ORM is
the single relational implementation. The final fixture and coverage-tooling
layout must be rerun in trusted dev/CI. The restricted agent ran local checks and
compiled tagged tests; it did not execute Docker-backed tests.

Atlas migration bytes, versions, checksums and revision names remain unchanged
under `auth/store/orm/migrate`. SCS remains separate. The coverage gate now applies
to handwritten files identified individually; raw profiles retain generated code.
Do not run this block as agent or change Docker permissions.

## Exact commands and log location

The following runs all integration tests with race detection and verbose output,
then the combined coverage gates. It continues collecting coverage results after
a failed test/gate, records every exit status, and returns failure if any command
or source-consistency check fails. Only a completely successful run writes
`SUCCESS`. Each invocation has a new log directory.

Run from a stable checkout; do not edit or regenerate source during the run:

```bash
(
    set -euo pipefail
    cd /srv/gomnium
    if [[ "$(id -un)" == agent ]]; then
        echo 'Run this verification as trusted dev or CI, never agent.' >&2
        exit 1
    fi

    auth_orm_evidence=internal/reports/auth-orm-final-2026-10-29
    auth_orm_logs="$auth_orm_evidence/trusted-postgres/$(date -u +%Y%m%dT%H%M%SZ)-$$"
    mkdir -p "$auth_orm_logs"
    printf 'Logs: %s/%s\n' "$PWD" "$auth_orm_logs"
    {
        date -u +%Y-%m-%dT%H:%M:%SZ
        id
        go version
        git rev-parse HEAD 2>/dev/null || true
        git status --short 2>/dev/null || true
    } > "$auth_orm_logs/environment.log"

    sha256sum --check "$auth_orm_evidence/source-manifest.sha256" \
        > "$auth_orm_logs/source-check.before.log" 2>&1

    auth_orm_failed=0
    auth_orm_check() {
        local name="$1"
        shift
        local command_status=0
        "$@" > "$auth_orm_logs/$name.log" 2>&1 || command_status=$?
        printf '%s\t%s\n' "$name" "$command_status" >> "$auth_orm_logs/exit-status.tsv"
        cat "$auth_orm_logs/$name.log"
        if [[ "$command_status" != 0 ]]; then
            auth_orm_failed=1
        fi
    }

    auth_orm_check integration \
        go test -race -tags=integration ./auth/... ./database/... ./orm/... \
        -count=1 -timeout=15m -v
    auth_orm_check coverage-auth make coverage MODULE=auth INTEGRATION=1
    auth_orm_check coverage-database make coverage MODULE=database INTEGRATION=1
    auth_orm_check coverage-orm make coverage MODULE=orm INTEGRATION=1

    # Preserve reports from this run before a later run can overwrite them.
    cp -R internal/reports/coverage/modules "$auth_orm_logs/coverage-modules"
    sha256sum --check "$auth_orm_evidence/source-manifest.sha256" \
        > "$auth_orm_logs/source-check.after.log" 2>&1 || auth_orm_failed=1
    if [[ "$auth_orm_failed" != 0 ]]; then
        echo "Verification failed; inspect the preserved evidence. Logs: $auth_orm_logs" >&2
        exit 1
    fi
    printf 'All trusted checks passed for the recorded source manifest.\n' \
        > "$auth_orm_logs/SUCCESS"
)
```

If the initial source check fails, stop and reconcile the checkout with the
prepared source before testing. Do not silently replace the manifest to claim
the prepared code was tested. If Git metadata is unavailable, the source manifest
still records the actual prepared Go, SQL, dependency and tooling inputs.

Share the full `trusted-postgres/<timestamp>-<pid>/` directory, including logs,
`exit-status.tsv`, source checks, environment and saved coverage reports. Keep
failure output; do not present a successful compilation or skipped test as a
successful PostgreSQL run. Test coverage gates are expected to expose remaining
per-package deficits; generated production code remains included.

## Required execution evidence

`integration.log` must show actual passing execution (not `[no tests to run]`) of
`TestORMUserStorePostgres`, `TestORMPostgresCompatibility`,
`TestORMExistingAccountsAndReceiptContinuity`, `TestEntAndAtlasIntegration`,
`TestPersistentSessionIntegration`, and Database/general ORM integration tests.
The shared security suite uses independent pools and preserves stale-actor, ABA,
last-method, disabled-account, credential-revision and revocation checks. The
preexisting-data fixture seeds deployed row layouts, revisions, hashes, tombstones
and receipts directly, without another production UserStore.

Local unit success and generated-code checks do not substitute for this rerun.
No old-store code or migration job should be restored to satisfy a failing test;
resolve the failure without weakening constraints, ownership or security policy.
No RBAC implementation is included.
