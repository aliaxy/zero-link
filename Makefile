GO ?= go
GO_ENV := GOCACHE=$(CURDIR)/.cache/go-build
FIND_GO_FILES := find . \( -name .devenv -o -name .direnv -o -name .cache \) -prune -o -name '*.go' -print
DOCKER_COMPOSE ?= docker compose
INFRA_COMPOSE := deploy/docker-compose.infra.yml
COMPOSE_FILE := deploy/docker-compose.yml
COMPOSE_ENV_FILE := .env.compose.local
MIGRATE ?= migrate

ifeq ($(CI),)
-include .env.local
endif
export

# Record tool failures in CI while preserving direct local commands.
ci_phase = $(if $(ZERO_LINK_TEST_RESULTS),bash tests/ci/phase.sh $(1))

.PHONY: vulncheck build-services compose-check web-install-frozen web-test-session
.PHONY: check test-race infra-up infra-down migrate-up migrate-down run-api run-rpc test test-integration test-e2e lint fmt install-hooks web-install web-dev web-build web-preview compose-build compose-up compose-down compose-logs

infra-up:
	$(DOCKER_COMPOSE) -f $(INFRA_COMPOSE) up -d

infra-down:
	$(DOCKER_COMPOSE) -f $(INFRA_COMPOSE) down

compose-build:
	$(DOCKER_COMPOSE) -f $(COMPOSE_FILE) --env-file $(COMPOSE_ENV_FILE) build

compose-up:
	$(DOCKER_COMPOSE) -f $(COMPOSE_FILE) --env-file $(COMPOSE_ENV_FILE) up -d

compose-down:
	$(DOCKER_COMPOSE) -f $(COMPOSE_FILE) --env-file $(COMPOSE_ENV_FILE) down

compose-logs:
	$(DOCKER_COMPOSE) -f $(COMPOSE_FILE) logs -f

migrate-up:
	@if [ -z "$$ZERO_LINK_MIGRATE_DSN" ]; then \
		echo "ZERO_LINK_MIGRATE_DSN is not set. Create or update .env.local from .env.example."; \
		exit 1; \
	fi
	$(MIGRATE) -path migrations -database "$$ZERO_LINK_MIGRATE_DSN" up

migrate-down:
	@if [ -z "$$ZERO_LINK_MIGRATE_DSN" ]; then \
		echo "ZERO_LINK_MIGRATE_DSN is not set. Create or update .env.local from .env.example."; \
		exit 1; \
	fi
	$(MIGRATE) -path migrations -database "$$ZERO_LINK_MIGRATE_DSN" down 1

run-api:
	$(GO_ENV) $(GO) run ./services/link-api -f etc/link-api.local.yaml

run-rpc:
	$(GO_ENV) $(GO) run ./services/link-rpc -f etc/link-rpc.local.yaml

check: lint
	$(call ci_phase,buf-lint) buf lint
	$(call ci_phase,actionlint) actionlint .github/workflows/ci.yml
	$(call ci_phase,shellcheck) shellcheck -x tests/ci/*.sh tests/verify.sh
	$(call ci_phase,runner-tests) bash tests/ci/run_test.sh
	$(MAKE) test
	$(MAKE) vulncheck

vulncheck:
	$(GO_ENV) GOFLAGS=-tags= $(call ci_phase,govulncheck) govulncheck -test -tags=integration,bench ./...

test:
	@$(GO_ENV) sh tests/verify.sh unit ./...

test-race:
	@$(GO_ENV) sh tests/verify.sh race -race ./...

.PHONY: vulncheck vulncheck-probe vulncheck-images compose-check
# The tool is outside ./... even though its version is locked in go.mod.
vulncheck: vulncheck-probe

vulncheck-probe:
	$(GO_ENV) GOFLAGS=-tags= GOOS=linux CGO_ENABLED=0 $(call ci_phase,govulncheck) govulncheck github.com/grpc-ecosystem/grpc-health-probe

# Keep the Quality job Docker-free. The Compose job checks the actual runtime files.
compose-check: vulncheck-images

vulncheck-images:
	$(call ci_phase,shellcheck) shellcheck tests/scan-images.sh tests/scan-images_test.sh
	$(call ci_phase,runner-tests) sh tests/scan-images_test.sh
	sh tests/scan-images.sh

# Leave room for cold builds, pulls and teardown. The runner bounds each phase separately.
# Store, startup, migration and session HTTP tests acquire eight pairs in sequence. Each debug hold adds up to 5m.
INTEGRATION_TIMEOUT := 20m
ifneq ($(filter-out 0s 0,$(ZERO_LINK_TEST_DEBUG_HOLD)),)
ifeq ($(CI),)
INTEGRATION_TIMEOUT := 75m
endif
endif

test-integration: test
	@$(GO_ENV) TEST_TIMEOUT=$(INTEGRATION_TIMEOUT) sh tests/verify.sh integration \
		-tags=integration ./tests/internal/testenv/... ./tests/integration/... \
		./services/link-rpc/internal/server/adminservice

test-e2e:
	@$(GO_ENV) sh tests/verify.sh e2e -tags=integration ./tests/integration/...

lint: override export GOFLAGS := -tags=
lint:
	$(GO_ENV) GOLANGCI_LINT_CACHE=$(CURDIR)/.cache/golangci-lint $(call ci_phase,go-lint) golangci-lint run ./...
	$(GO_ENV) GOLANGCI_LINT_CACHE=$(CURDIR)/.cache/golangci-lint $(call ci_phase,go-lint-tagged) golangci-lint run --build-tags=integration,bench ./...

fmt:
	@if $(FIND_GO_FILES) | grep -q .; then \
		gofmt -w $$($(FIND_GO_FILES)); \
	else \
		echo "No Go files to format."; \
	fi

build-services:
	$(GO_ENV) $(call ci_phase,build-services) $(GO) build ./services/link-api ./services/link-rpc

compose-check:
	$(call ci_phase,infra-config) $(DOCKER_COMPOSE) -f $(INFRA_COMPOSE) config --quiet
	$(call ci_phase,compose-config) $(DOCKER_COMPOSE) --env-file .env.compose.example -f $(COMPOSE_FILE) config --quiet

web-install-frozen:
	$(call ci_phase,web-install-frozen) pnpm --dir web/admin install --frozen-lockfile

web-install:
	cd web/admin && pnpm install

web-dev:
	cd web/admin && pnpm dev

web-test-session:
	$(call ci_phase,web-test-session) pnpm --dir web/admin run test:session $(if $(ZERO_LINK_TEST_RESULTS),--reporter=json --outputFile="$(ZERO_LINK_TEST_RESULTS)/session.json")

web-build:
	$(call ci_phase,web-build) pnpm --dir web/admin build

web-preview:
	cd web/admin && pnpm preview

install-hooks:
	chmod +x .githooks/commit-msg
	@if git config core.hooksPath .githooks; then \
		echo "Git hooks installed from .githooks/"; \
	else \
		echo "Could not update Git config. Run manually: git config core.hooksPath .githooks"; \
		exit 1; \
	fi

.PHONY: bench bench-quota
bench:
	@command -v k6 >/dev/null || { echo 'Enter devenv --profile bench shell first.' >&2; exit 1; }
	$(GO_ENV) GOFLAGS=-tags= ZERO_LINK_TEST_DEBUG_HOLD=0 $(GO) run -tags=bench ./tests/benchmark/cmd

bench-quota:
	@$(GO_ENV) ZERO_LINK_TEST_DEBUG_HOLD=0 sh tests/verify.sh bench-quota -tags=integration,bench ./tests/benchmark
