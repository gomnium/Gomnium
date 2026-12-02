#!/usr/bin/env bash
# Unit coverage by default; explicit integration coverage uses the same scope.
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/common.sh"
current_check=Coverage
case "${INTEGRATION:-0}" in 0|1) ;; *) fail 'INTEGRATION must be 0 or 1.' ;; esac
discover
printf 'Gomnium Coverage\nGo: %s\n' "$(go version)"
directory="$PROJECT_ROOT/internal/reports/coverage"
if [[ -n "$MODULE_SCOPE" ]]; then directory+="/modules/$MODULE_SCOPE"; fi
# Check every output component, including stable IDE profile paths.
check_output_path() {
    local path="$PROJECT_ROOT" component
    local -a components
    IFS=/ read -r -a components <<< "${1#"$PROJECT_ROOT/"}"
    for component in "${components[@]}"; do
        path+="/$component"
        [[ ! -L "$path" ]] || fail 'Refusing symlinked coverage output.'
    done
}
check_output_path "$directory"
mkdir -p -- "$directory"
[[ -z "$(find "$directory" -type l -print -quit)" ]] || fail 'Refusing symlinked coverage output.'
mkdir -p -- "$directory/raw"
# Compile once per invocation; no Python or installed helper binary is needed.
policy="$VERIFY_TEMP/coverage-policy"
go build -o "$policy" "$PROJECT_ROOT/internal/tooling/coverage/main.go"
unit_base="$PROJECT_ROOT/internal/reports/coverage-unit"
integration_base="$PROJECT_ROOT/internal/reports/coverage-integration"
if [[ -n "$MODULE_SCOPE" ]]; then
    unit_base="$PROJECT_ROOT/internal/reports/coverage-$MODULE_SCOPE"
    integration_base="$directory/combined"
    # Future modules with these names must not overwrite full-project profiles.
    case "$MODULE_SCOPE" in unit|integration) unit_base="$directory/unit" ;; esac
fi
for output_base in "$unit_base" "$integration_base"; do
    check_output_path "$output_base.out"
    check_output_path "$output_base.html"
done

coverage_run() {
    local kind="$1" index module pattern packages profile
    local -a tags=() test_flags=() profiles=() sources=()
    if [[ "$kind" == integration ]]; then
        tags=(-tags=integration)
        test_flags=(-race -timeout=15m)
    else
        test_flags=(-timeout=10m)
    fi
    : > "$directory/$kind-packages.txt"
    for index in "${!MODULES[@]}"; do
        module="${MODULES[index]}"
        pattern="${PACKAGE_PATTERNS[index]}"
        profile="$directory/raw/$kind-$index.cover"
        rm -f -- "$directory/$kind-$index.html"
        (cd -- "$PROJECT_ROOT/$module"; go list -json "${tags[@]}" "$pattern") > "$VERIFY_TEMP/packages.json"
        "$policy" packages "$VERIFY_TEMP/packages.json" --root "$PROJECT_ROOT" \
            --sources-output "$directory/raw/$kind-$index.sources.json" > "$VERIFY_TEMP/packages.txt"
        sources+=(--sources-file "$directory/raw/$kind-$index.sources.json")
        cat "$VERIFY_TEMP/packages.txt" >> "$directory/$kind-packages.txt"
        packages="$(paste -sd, "$VERIFY_TEMP/packages.txt")"
        printf '\nCoverage: %s, module %s, packages %s\n' "$kind" "$module" "$pattern"
        if [[ -n "$packages" ]]; then
            (cd -- "$PROJECT_ROOT/$module"; go test "${tags[@]}" "$pattern" -count=1 "${test_flags[@]}" \
                -covermode=atomic -coverpkg="$packages" -coverprofile="$profile")
        else
            printf 'No production packages to instrument; selected tests still execute.\n'
            (cd -- "$PROJECT_ROOT/$module"; go test "${tags[@]}" "$pattern" -count=1 "${test_flags[@]}")
            printf 'mode: atomic\n' > "$profile"
        fi
        profiles+=("$profile")
    done
    "$policy" "${profiles[@]}" "${sources[@]}" --packages-file "$directory/$kind-packages.txt" \
        --output "$directory/$kind.cover" > "$directory/$kind-summary.md"
    cat "$directory/$kind-summary.md"
    if [[ -s "$directory/$kind-packages.txt" ]]; then
        # Render each owning module's profile there, resolving nested-module files.
        for index in "${!MODULES[@]}"; do
            "$policy" "$directory/raw/$kind-$index.cover" \
                --sources-file "$directory/raw/$kind-$index.sources.json" \
                --packages-file "$directory/$kind-packages.txt" \
                --output "$directory/raw/$kind-$index.handwritten.cover" > /dev/null
            [[ "$(wc -l < "$directory/raw/$kind-$index.handwritten.cover")" -gt 1 ]] || continue
            (cd -- "$PROJECT_ROOT/${MODULES[index]}"; go tool cover -func="$directory/raw/$kind-$index.handwritten.cover")
        done > "$directory/$kind-functions.txt"
        # Go's HTML tool can only resolve sources from one module at a time.
        for index in "${!MODULES[@]}"; do
            [[ "$(wc -l < "$directory/raw/$kind-$index.handwritten.cover")" -gt 1 ]] || continue
            (cd -- "$PROJECT_ROOT/${MODULES[index]}"; go tool cover -html="$directory/raw/$kind-$index.handwritten.cover" -o "$directory/$kind-$index.html")
        done
    fi
}

docker_check() {
    if [[ "$(id -un)" == agent ]]; then
        fail 'Docker integration coverage requires dev or CI. The restricted agent user must not run Docker integration tests; no integration tests were executed and Docker access was not changed.'
    fi
    command -v docker >/dev/null || fail 'Docker CLI is unavailable; INTEGRATION=1 requires access to an existing Docker daemon. No integration tests were run.'
    if ! docker info > "$VERIFY_TEMP/docker-info.log" 2>&1; then
        cat "$VERIFY_TEMP/docker-info.log" >&2
        fail 'Docker is unavailable or access denied. Integration coverage requires authorized Docker access; no integration tests were run. Docker permissions and group membership are never modified.'
    fi
}

publish_profile() {
    local kind="$1" base="$2" index staging
    # Build combined per-module HTML with Go's renderer, retaining source lookup
    # in each owning module. The importable aggregate keeps normal Go paths.
    if [[ "$kind" == combined ]]; then
        for index in "${!MODULES[@]}"; do
            rm -f -- "$directory/combined-$index.html"
            "$policy" "$directory/raw/unit-$index.cover" "$directory/raw/integration-$index.cover" \
                --sources-file "$directory/raw/unit-$index.sources.json" --sources-file "$directory/raw/integration-$index.sources.json" \
                --packages-file "$directory/combined-packages.txt" --output "$directory/raw/combined-$index.cover" > /dev/null
            [[ "$(wc -l < "$directory/raw/combined-$index.cover")" -gt 1 ]] || continue
            (cd -- "$PROJECT_ROOT/${MODULES[index]}"; go tool cover -html="$directory/raw/combined-$index.cover" -o "$directory/combined-$index.html")
        done
    fi
    staging="$(mktemp -d "$directory/.publish.XXXXXX")"
    cleanup_paths+=("$staging")
    cp -- "$directory/$kind.cover" "$staging/profile.out"
    if [[ "${#MODULES[@]}" == 1 && -f "$directory/$kind-0.html" ]]; then
        cp -- "$directory/$kind-0.html" "$staging/profile.html"
    else
        # Multiple independent modules need an index of standard Go HTML reports.
        "$policy" html-index "$staging/profile.html" "$base.html" "$directory" "$kind" "${MODULES[@]}"
    fi
    mkdir -p -- "$(dirname -- "$base")"
    # Complete profiles replace prior reports atomically; failed runs do not
    # publish a partial IDE suite or turn unit coverage into integration coverage.
    "$policy" publish-file "$staging/profile.out" "$base.out"
    "$policy" publish-file "$staging/profile.html" "$base.html"
    printf 'Coverage profile: %s.out\nCoverage HTML: %s.html\n' "$base" "$base"
}

coverage_run unit 2>&1 | tee "$directory/unit.log"
publish_profile unit "$unit_base"
if [[ "${INTEGRATION:-0}" == 1 ]]; then
    docker_check
    for_module go vet -tags=integration ./...
    coverage_run integration 2>&1 | tee "$directory/integration.log"
    cat "$directory/unit-packages.txt" "$directory/integration-packages.txt" | sort -u > "$directory/combined-packages.txt"
    combined_sources=()
    for index in "${!MODULES[@]}"; do
        combined_sources+=(--sources-file "$directory/raw/unit-$index.sources.json" --sources-file "$directory/raw/integration-$index.sources.json")
    done
    "$policy" "$directory/unit.cover" "$directory/integration.cover" \
        "${combined_sources[@]}" \
        --packages-file "$directory/combined-packages.txt" --output "$directory/combined.cover" --minimum 80 \
        | tee "$directory/combined-summary.md"
    publish_profile combined "$integration_base"
else
    printf 'Unit coverage only; integration tests were not executed (use INTEGRATION=1 to opt in).\n'
fi
printf 'Coverage evidence: %s\n' "$directory"
