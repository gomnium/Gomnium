#!/usr/bin/env bash
# Shared discovery for verification and licensing; source from an entry point.
# Bash 3 can otherwise return success from unsupported array operations.
if (( BASH_VERSINFO[0] < 4 || (BASH_VERSINFO[0] == 4 && BASH_VERSINFO[1] < 4) )); then
    printf '%s\n' 'Gomnium verification requires Bash 4.4 or later.' >&2
    exit 1
fi
set -Eeuo pipefail

PROJECT_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd -P)"
cd -- "$PROJECT_ROOT"
export GOWORK=off
# Verification needs declared dependencies, not automatic manifest edits or VCS
# stamps on test binaries (source exports and this VM may lack readable .git).
export GOFLAGS="${GOFLAGS:-} -mod=readonly -buildvcs=false"
export LC_ALL=C

VERIFY_TEMP="$(mktemp -d "${TMPDIR:-/tmp}/gomnium-check.XXXXXX")"
cleanup_paths=("$VERIFY_TEMP")
current_check=Setup
trap 'status=$?; printf "FAIL: %s (exit %s)\n" "$current_check" "$status" >&2; exit "$status"' ERR
trap 'rm -rf -- "${cleanup_paths[@]}"' EXIT

fail() { printf '%s\n' "$*" >&2; return 1; }

owned_path() {
    case "/$1/" in
        */legacy/*|*/vendor/*|*/node_modules/*|*/testdata/*|*/docs/*|*/internal/tools/*|*/internal/reports/*|*/.git/*|*/.cache/*|*/.venv*/*|*/__pycache__/*)
            return 1 ;;
    esac
}

# MODULE selects a repository package tree, not an import path or a Go pattern.
# Validate before invoking Go or following any directory supplied by the caller.
validate_scope() {
    local component path="" scope="${MODULE:-}"
    local -a components
    MODULE_SCOPE=""
    [[ -n "$scope" ]] || return 0
    scope="${scope#./}"; scope="${scope%/}"
    [[ "$scope" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)*$ && "$scope" != *...* ]] || fail 'MODULE must be a repository-relative package directory without traversal or patterns.'
    owned_path "$scope" || fail "MODULE is not project-owned source: $scope"
    IFS=/ read -r -a components <<< "$scope"
    for component in "${components[@]}"; do
        path+="/$component"
        [[ ! -L "$PROJECT_ROOT$path" ]] || fail "MODULE must not traverse symlinks: $scope"
    done
    [[ -d "$PROJECT_ROOT/$scope" ]] || fail "MODULE directory does not exist: $scope"
    MODULE_SCOPE="$scope"
}

# Git performs full ignore evaluation in a normal checkout. For source exports
# without accessible metadata, support the simple root rules this repo uses.
# Fail closed for advanced/nested rules rather than implement Git's wildmatch.
export_ignored() {
    local path="$1" pattern anchored directory component
    local -a parts
    IFS=/ read -r -a parts <<< "$path"
    while IFS= read -r pattern || [[ -n "$pattern" ]]; do
        [[ -z "$pattern" || "$pattern" == \#* ]] && continue
        if [[ "$pattern" == \!* || "$pattern" == *\\* || "$pattern" == *'**'* || "$pattern" =~ [[:space:]]$ ]]; then
            fail 'Advanced .gitignore rules require readable Git metadata.'
            return 2
        fi
        anchored=false; directory=false
        [[ "$pattern" != /* ]] || anchored=true
        [[ "$pattern" != */ ]] || directory=true
        pattern="${pattern#/}"; pattern="${pattern%/}"
        # These output trees are excluded by ownership before ignore matching.
        case "$pattern" in internal/tools/*|internal/reports/*) continue ;; esac
        if [[ "$pattern" == */* && ( "$pattern" == *'*'* || "$pattern" == *'?'* || "$pattern" == *'['* ) ]]; then
            fail 'Multi-component wildcard ignore rules require readable Git metadata.'
            return 2
        fi
        if $anchored || [[ "$pattern" == */* ]]; then
            if [[ "$path" == $pattern/* ]] || { ! $directory && [[ "$path" == $pattern ]]; }; then
                return 0
            fi
        else
            for component in "${parts[@]:0:${#parts[@]}-1}"; do
                [[ "$component" != $pattern ]] || return 0
            done
            if ! $directory && [[ "${parts[-1]}" == $pattern ]]; then return 0; fi
        fi
    done < "$PROJECT_ROOT/.gitignore"
    return 1
}

discover() {
    local file relative status git_root
    validate_scope
    if command -v git >/dev/null && git_root="$(git -C "$PROJECT_ROOT" rev-parse --show-toplevel 2>"$VERIFY_TEMP/git-error")" && [[ "$git_root" == "$PROJECT_ROOT" ]]; then
        git -C "$PROJECT_ROOT" ls-files --cached --others --exclude-standard -z > "$VERIFY_TEMP/files"
    else
        printf '%s\n' 'Git metadata unavailable; using source-export discovery and simple root ignore rules.' >&2
        find . -type d \( -path './.*' -o -name vendor -o -name legacy -o -name node_modules -o -name testdata -o -path './docs' -o -path './internal/tools' -o -path './internal/reports' \) -prune -o -type f -print0 > "$VERIFY_TEMP/found"
        : > "$VERIFY_TEMP/files"
        while IFS= read -r -d '' file; do
            relative="${file#./}"
            if ! owned_path "$relative"; then continue; fi
            if [[ "$relative" == */.gitignore ]]; then
                fail 'Nested .gitignore rules require readable Git metadata.'
            fi
            if export_ignored "$relative"; then
                continue
            else
                status=$?
                [[ "$status" == 1 ]] || return "$status"
            fi
            printf '%s\0' "$relative" >> "$VERIFY_TEMP/files"
        done < "$VERIFY_TEMP/found"
    fi
    : > "$VERIFY_TEMP/modules"
    : > "$VERIFY_TEMP/go-files"
    while IFS= read -r -d '' file; do
        # The index can still list files deliberately deleted in this worktree.
        [[ -e "$file" || -L "$file" ]] || continue
        if ! owned_path "$file"; then continue; fi
        case "$file" in
            go.mod|*/go.mod)
                [[ ! -L "$file" ]] || fail "Symlinked module manifest: $file"
                printf '%s\0' "$(dirname -- "$file")" >> "$VERIFY_TEMP/modules" ;;
            *.go)
                if [[ -n "$MODULE_SCOPE" && "$file" != "$MODULE_SCOPE/"* ]]; then continue; fi
                [[ ! -L "$file" ]] || fail "Symlinked Go source: $file"
                printf '%s\0' "$file" >> "$VERIFY_TEMP/go-files" ;;
        esac
    done < "$VERIFY_TEMP/files"
    sort -zu "$VERIFY_TEMP/modules" > "$VERIFY_TEMP/sorted-modules"
    mapfile -d '' -t MODULES < "$VERIFY_TEMP/sorted-modules"
    mapfile -d '' -t GO_FILES < "$VERIFY_TEMP/go-files"
    (( ${#MODULES[@]} > 0 )) || fail 'No project-owned Go modules found.'
    select_packages
}

# A subtree belongs to its nearest ancestor go.mod. Go's ./... does not cross
# module boundaries, so include independent modules nested beneath the selector.
select_packages() {
    local module owner="" relative pattern packages
    local -a selected=()
    PACKAGE_PATTERNS=()
    if [[ -z "$MODULE_SCOPE" ]]; then
        for module in "${MODULES[@]}"; do PACKAGE_PATTERNS+=(./...); done
        return
    fi
    (( ${#GO_FILES[@]} > 0 )) || fail "MODULE has no project-owned Go source: $MODULE_SCOPE"
    for module in "${MODULES[@]}"; do
        if [[ "$module" == . || "$MODULE_SCOPE" == "$module" || "$MODULE_SCOPE" == "$module/"* ]]; then
            if [[ -z "$owner" || "$owner" == . || "$module" == "$owner/"* ]]; then owner="$module"; fi
        fi
    done
    for module in "${MODULES[@]}"; do
        if [[ "$module" == "$owner" ]]; then
            relative="$MODULE_SCOPE"
            if [[ "$module" != . ]]; then relative="${MODULE_SCOPE#"$module"}"; relative="${relative#/}"; fi
            pattern=./...
            [[ -z "$relative" ]] || pattern="./$relative/..."
        elif [[ "$module" == "$MODULE_SCOPE/"* ]]; then
            pattern=./...
        else
            continue
        fi
        # A directory alone is insufficient. Reject package-loading errors;
        # an empty parent may still contain independently selected Go modules.
        packages="$(cd -- "$PROJECT_ROOT/$module"; go list -f '{{.Dir}}' "$pattern")"
        [[ -n "$packages" ]] || continue
        selected+=("$module")
        PACKAGE_PATTERNS+=("$pattern")
    done
    (( ${#selected[@]} > 0 )) || fail "MODULE contains no buildable Go packages: $MODULE_SCOPE"
    MODULES=("${selected[@]}")
    printf 'Package scope: %s\n' "$MODULE_SCOPE" >&2
}

for_module() {
    local index argument
    local -a command
    for index in "${!MODULES[@]}"; do
        command=()
        for argument in "$@"; do
            if [[ "$argument" == ./... ]]; then argument="${PACKAGE_PATTERNS[index]}"; fi
            command+=("$argument")
        done
        printf '\nModule: %s\n' "${MODULES[index]}"
        (cd -- "$PROJECT_ROOT/${MODULES[index]}"; "${command[@]}")
    done
}

tidy_check() {
    local index
    for index in "${!MODULES[@]}"; do
        if [[ "${PACKAGE_PATTERNS[index]}" == ./... ]]; then
            (cd -- "$PROJECT_ROOT/${MODULES[index]}"; go mod tidy -diff)
        else
            printf 'Shared manifest tidy validation requires full-project verification (module %s).\n' "${MODULES[index]}"
        fi
    done
}
