.DEFAULT_GOAL := verify
export MODULE
export INTEGRATION

.PHONY: fmt-check vet test test-race license-check license-report check verify build test-tools integration coverage

fmt-check:
	@internal/scripts/check.sh fmt
vet:
	@internal/scripts/check.sh vet
test:
	@internal/scripts/check.sh test
test-race:
	@internal/scripts/check.sh race
license-check:
	@internal/scripts/license-check.sh check
license-report:
	@internal/scripts/license-check.sh report
check:
	@internal/scripts/check.sh all
verify: check
build: verify
test-tools:
	@go test ./internal/tooling/verify ./internal/tooling/coverage -count=1

integration:
	@internal/scripts/check.sh integration
coverage:
	@internal/scripts/check.sh coverage

.PHONY: ent-generate ent-check atlas-generate atlas-check atlas-diff verify-database verify-auth
ent-generate ent-check atlas-generate atlas-check atlas-diff:
	@bash internal/scripts/persistence.sh $@
verify-database:
	@$(MAKE) verify MODULE=database
verify-auth:
	@$(MAKE) verify MODULE=auth

.PHONY: orm-generate orm-check
orm-generate:
	@cd mailer/queue/orm && go run ../../../internal/tooling/mailerorm
	@cd grid/internal/testing/models && go run ../../../../internal/tooling/gridorm
	@go generate ./orm/internal/testing/models
	@cd auth/store/orm && go run ../../../internal/tooling/authorm
	@cd auth/rbac/store/orm && go run ../../../../internal/tooling/rbacorm
	@cd locale/store/orm && go run ../../../internal/tooling/localeorm
orm-check:
	@cd mailer/queue/orm && go run ../../../internal/tooling/mailerorm -check
	@cd grid/internal/testing/models && go run ../../../../internal/tooling/gridorm -check
	@cd orm && go run ../internal/tooling/orm -source internal/testing/models -schema internal/testing/models/schema -ent internal/testing/models/ent -output internal/testing/models/orm_gen.go -check
	@cd auth/store/orm && go run ../../../internal/tooling/authorm -check
	@cd auth/rbac/store/orm && go run ../../../../internal/tooling/rbacorm -check
	@cd locale/store/orm && go run ../../../internal/tooling/localeorm -check

.PHONY: locale-sync
locale-sync:
	@bash internal/scripts/locale-sync.sh

.PHONY: locale-publish locale-client-test
locale-publish:
	@LOCALE_ACTION=publish bash internal/scripts/locale-sync.sh
locale-client-test:
	@bash internal/scripts/locale-client-test.sh
