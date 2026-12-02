#!/usr/bin/env bash
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/common.sh"

SCANNER_MODULE=github.com/google/go-licenses/v2
SCANNER_VERSION=v2.0.1
SCANNER="$PROJECT_ROOT/internal/tools/bin/go-licenses"
ALLOWED_LICENSES=MIT,Apache-2.0,BSD-2-Clause,BSD-3-Clause,ISC

scanner_matches() {
    local metadata key module version rest candidate="${1:-$SCANNER}"
    [[ -f "$candidate" && -x "$candidate" && ! -L "$candidate" ]] || return 1
    if metadata="$(go version -m "$candidate")"; then
        while read -r key module version rest; do
            if [[ "$key" == mod && "$module" == "$SCANNER_MODULE" && "$version" == "$SCANNER_VERSION" ]]; then return 0; fi
        done <<< "$metadata"
    fi
    return 1
}

ensure_scanner() {
    local install_dir directory
    for directory in internal internal/tools internal/tools/bin; do
        [[ ! -L "$PROJECT_ROOT/$directory" ]] || fail "Refusing symlinked tool directory: $directory"
    done
    [[ ! -L "$SCANNER" ]] || fail 'Refusing a symlinked scanner binary.'
    if [[ -e "$SCANNER" && ! -f "$SCANNER" ]]; then fail 'Scanner path is not a regular file.'; fi
    if scanner_matches; then
        printf 'Using %s@%s\n' "$SCANNER_MODULE" "$SCANNER_VERSION" >&2
        return
    fi
    printf 'Installing %s@%s locally\n' "$SCANNER_MODULE" "$SCANNER_VERSION" >&2
    mkdir -p -- "$PROJECT_ROOT/internal/tools/bin"
    install_dir="$(mktemp -d "$PROJECT_ROOT/internal/tools/.install.XXXXXX")"
    cleanup_paths+=("$install_dir")
    GOBIN="$install_dir" GOOS="$(go env GOHOSTOS)" GOARCH="$(go env GOHOSTARCH)" go install "$SCANNER_MODULE@$SCANNER_VERSION"
    scanner_matches "$install_dir/go-licenses" || fail 'Installed scanner does not match the required module/version; old binary preserved.'
    mv -- "$install_dir/go-licenses" "$SCANNER"
}

# Both graphs matter: integration-tagged tests introduce Testcontainers/Moby.
# Dependencies are traversed without any --ignore prefix, including first-party MIT.
scan() {
    local operation="$1" module index tags flags
    local -a args
    args=(report --include_tests)
    for index in "${!MODULES[@]}"; do
        module="${MODULES[index]}"
        for tags in default integration; do
            printf 'License %s: module %s, packages %s, tags %s\n' "$operation" "$module" "${PACKAGE_PATTERNS[index]}" "$tags" >&2
            flags="$GOFLAGS"
            if [[ "$tags" != default ]]; then flags+=" -tags=$tags"; fi
            # The pinned scanner identifies stdlib files using its startup
            # GOROOT. Align it with the selected Go command, even when the cached
            # scanner was compiled by a different supported Go toolchain.
            (cd -- "$PROJECT_ROOT/$module"; GOROOT="$(go env GOROOT)" GOFLAGS="$flags" "$SCANNER" "${args[@]}" "${PACKAGE_PATTERNS[index]}") > "$VERIFY_TEMP/graph.csv"
            if [[ "$operation" == check ]]; then
                (cd -- "$PROJECT_ROOT/$module"; go list -m -json all) > "$VERIFY_TEMP/modules.json"
                go run "$PROJECT_ROOT/internal/tooling/verify/report.go" --check --modules "$VERIFY_TEMP/modules.json" --allowed "$ALLOWED_LICENSES" < "$VERIFY_TEMP/graph.csv"
            else
                cat "$VERIFY_TEMP/graph.csv"
            fi
        done
    done
}

mode="${1:-check}"
[[ $# -le 1 ]] || fail 'Usage: license-check.sh {check|report}'
case "$mode" in check|report) ;; *) fail "Unknown licensing mode: $mode" ;; esac
[[ "$mode" != report || -z "${MODULE:-}" ]] || fail 'The license report is project-wide; omit MODULE.'
current_check="Dependency license $mode"
discover
ensure_scanner
if [[ "$mode" == check ]]; then
    scan check
    printf 'Dependency license policy passed.\n'
else
    [[ ! -L "$PROJECT_ROOT/internal/reports" ]] || fail 'Refusing symlinked report directory.'
    mkdir -p -- "$PROJECT_ROOT/internal/reports"
    pending="$(mktemp "$PROJECT_ROOT/internal/reports/.licenses.XXXXXX")"
    cleanup_paths+=("$pending")
    scan report > "$VERIFY_TEMP/raw.csv"
    # Native CSV parsing preserves quoted fields and deduplicates/sorts rows.
    # Unknown license identification fails; best-effort missing URLs are allowed.
    go run "$PROJECT_ROOT/internal/tooling/verify/report.go" < "$VERIFY_TEMP/raw.csv" > "$pending"
    mv -f -- "$pending" "$PROJECT_ROOT/internal/reports/licenses.csv"
    printf 'Report: %s\n' "$PROJECT_ROOT/internal/reports/licenses.csv"
fi
