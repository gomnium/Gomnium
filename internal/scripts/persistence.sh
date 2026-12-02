#!/usr/bin/env bash
set -Eeuo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/common.sh"
current_check='Persistence tooling'
[[ "$(go list -m -f '{{.Version}}' entgo.io/ent)" == v0.14.6 ]] || fail 'Ent generator version changed; review/update its pin.'
[[ "$(go list -m -f '{{.Version}}' ariga.io/atlas)" == v1.3.0 ]] || fail 'Atlas version changed; review/update its pin.'
case "${1:-}" in
 ent-generate) (cd mailer/queue/orm && go run ../../../internal/tooling/mailerorm)
    (cd auth/store/orm && go run ../../../internal/tooling/authorm)
    (cd auth/rbac/store/orm && go run ../../../../internal/tooling/rbacorm)
    (cd locale/store/orm && go run ../../../internal/tooling/localeorm) ;;
 ent-check) (cd mailer/queue/orm && go run ../../../internal/tooling/mailerorm -check)
    (cd auth/store/orm && go run ../../../internal/tooling/authorm -check)
    (cd auth/rbac/store/orm && go run ../../../../internal/tooling/rbacorm -check)
    (cd locale/store/orm && go run ../../../internal/tooling/localeorm -check) ;;
 atlas-generate) go run ./internal/tooling/atlas ;;
 atlas-check) go run ./internal/tooling/atlas --check ;;
 atlas-diff)
    [[ "$(id -un)" != agent ]] || fail 'Migration diff against PostgreSQL requires trusted dev or CI and an empty disposable database.'
    [[ -n "${NAME:-}" ]] || fail 'Set NAME to the reviewed migration description.'
    go run ./internal/tooling/atlas --diff "$NAME" --owner "${OWNER:-auth}"
    ;;
 *) fail 'Usage: persistence.sh {ent-generate|ent-check|atlas-generate|atlas-check|atlas-diff}' ;;
esac
