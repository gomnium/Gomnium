#!/usr/bin/env bash
set -Eeuo pipefail
# Applications may select their own reviewed in-process registration command.
# Otherwise the built-in developer command consumes an explicit complete manifest
# and resumes an existing trusted Auth operator session; it never bootstraps roles.
if [[ "${LOCALE_ACTION:-sync}" == publish ]]; then
    exec go run "${LOCALE_PUBLISH_PACKAGE:-./internal/tooling/localesync}"
fi
exec go run "${LOCALE_SYNC_PACKAGE:-./internal/tooling/localesync}"
