#!/usr/bin/env bash
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/common.sh"
current_check='Locale client contracts'
command -v node >/dev/null || { echo 'Node.js >=24 is required for the separate Locale client checks.' >&2; exit 1; }
fixture_dir="$VERIFY_TEMP/locale-client"
mkdir -- "$fixture_dir"
go run ./internal/tooling/localeclient -output "$fixture_dir"
export GOMNIUM_LOCALE_CLIENT_FIXTURE="$fixture_dir"
node --experimental-vm-modules --test --experimental-test-coverage --test-coverage-include=locale/client/locale.mjs --test-coverage-lines=91 --test-coverage-functions=91 --test-coverage-branches=91 locale/client/locale.test.mjs
