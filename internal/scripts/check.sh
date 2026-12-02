#!/usr/bin/env bash
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/common.sh"

fmt_check() {
    local output
    (( ${#GO_FILES[@]} > 0 )) || fail 'No project-owned Go source files found.'
    output="$(gofmt -l "${GO_FILES[@]}")"
    if [[ -n "$output" ]]; then
        printf 'Run gofmt on these files:\n%s\n' "$output" >&2
        return 1
    fi
}

vet_check() {
    tidy_check
    for_module go vet ./...
}

run_check() {
    local number="$1" label="$2"; shift 2
    current_check="$label"
    printf '\n[%s] %s\n' "$number" "$label"
    "$@"
    printf 'PASS: %s\n' "$label"
}

mode="${1:-all}"
[[ $# -le 1 ]] || fail 'Usage: check.sh {fmt|vet|test|race|build|all|integration|coverage}'
case "$mode" in fmt|vet|test|race|build|all|integration|coverage) ;; *) fail "Unknown verification mode: $mode" ;; esac
if [[ "$mode" == coverage ]]; then
    current_check=Coverage
    "$PROJECT_ROOT/internal/scripts/coverage.sh"
    exit 0
fi
discover
printf 'Gomnium Verification\nGo: %s\n' "$(go version)"
case "$mode" in
    fmt) run_check 1 Formatting fmt_check ;;
    vet) run_check 1 'Go vet' vet_check ;;
    test) run_check 1 'Unit tests' for_module go test ./... -count=1 ;;
    race) run_check 1 'Race detector' for_module go test -race ./... -count=1 ;;
    build) run_check 1 Build for_module go build ./... ;;
    all)
        run_check 1/6 Formatting fmt_check
        run_check 2/6 'Go vet' vet_check
        run_check 3/6 'Unit tests' for_module go test ./... -count=1
        run_check 4/6 'Race detector' for_module go test -race ./... -count=1
        run_check 5/6 'Dependency licenses' "$PROJECT_ROOT/internal/scripts/license-check.sh" check
        run_check 6/6 Build for_module go build ./...
        printf '\nAll checks passed.\n' ;;
    integration)
        [[ "$(id -un)" != agent ]] || fail 'Docker integration requires dev or CI; no integration tests were executed.'
        run_check 1 'Tagged Go vet' for_module go vet -tags=integration ./...
        run_check 2 'Container integration with race detection' for_module go test -race -tags=integration ./... -count=1 -timeout=15m ;;
esac
