GO ?= go
GO_ENV := GOCACHE=$(CURDIR)/.cache/go-build
FIND_GO_FILES := find . \( -name .devenv -o -name .direnv -o -name .cache \) -prune -o -name '*.go' -print
DOCKER_COMPOSE ?= docker compose
INFRA_COMPOSE := deploy/docker-compose.infra.yml
COMPOSE_FILE := deploy/docker-compose.yml
COMPOSE_ENV_FILE := .env.compose.local
MIGRATE ?= migrate

-include .env.local
export

.PHONY: infra-up infra-down migrate-up migrate-down run-api run-rpc test test-integration test-e2e lint fmt install-hooks web-install web-dev web-build web-preview compose-build compose-up compose-down compose-logs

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

test:
	@if $(FIND_GO_FILES) | grep -q .; then \
		$(GO_ENV) $(GO) test ./...; \
	else \
		echo "No Go packages yet; skeleton foundation is ready."; \
	fi

# Leave room for cold builds, pulls and teardown. The runner bounds each phase separately.
# The store tests acquire five pairs in sequence. Each debug hold adds up to 5m.
INTEGRATION_TIMEOUT := 20m
ifneq ($(filter-out 0s 0,$(ZERO_LINK_TEST_DEBUG_HOLD)),)
ifeq ($(CI),)
INTEGRATION_TIMEOUT := 65m
endif
endif

test-integration:
	@if $(FIND_GO_FILES) | grep -q .; then \
		$(GO_ENV) $(GO) test -count=1 -timeout $(INTEGRATION_TIMEOUT) -tags=integration ./...; \
	else \
		echo "No Go integration packages yet; skeleton foundation is ready."; \
	fi

test-e2e:
	$(GO_ENV) $(GO) test -tags=integration -count=1 -v -timeout 20m ./tests/integration/...

lint:
	GOCACHE=$(CURDIR)/.cache/go-build GOLANGCI_LINT_CACHE=$(CURDIR)/.cache/golangci-lint golangci-lint run ./...

fmt:
	@if $(FIND_GO_FILES) | grep -q .; then \
		gofmt -w $$($(FIND_GO_FILES)); \
	else \
		echo "No Go files to format."; \
	fi

web-install:
	cd web/admin && pnpm install

web-dev:
	cd web/admin && pnpm dev

web-build:
	cd web/admin && pnpm build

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
