MODULES    := core broadcaster-http broadcaster-kafka broadcaster-rabbitmq persistence-gorm interactor-helius-sdk cache-go-cache server
BUILD_TAGS := test

GORM_DIR      := persistence-gorm
GORM_ATLAS    := $(GORM_DIR)/resources/atlas
NAME          ?= migration

.PHONY: all fmt fmt-check lint build test schema-diff-gorm schema-validate-gorm hooks-install \
	compose-up compose-down compose-logs compose-restart \
	$(addprefix fmt-,$(MODULES)) \
	$(addprefix lint-,$(MODULES)) \
	$(addprefix build-,$(MODULES)) \
	$(addprefix test-,$(MODULES))

all: fmt lint build test

# ------------------------------------------------------------------
# Git hooks (see .githooks/)
# ------------------------------------------------------------------
hooks-install:
	git config core.hooksPath .githooks
	chmod +x .githooks/pre-commit .githooks/commit-msg .githooks/pre-push
	@echo "Git hooks installed (core.hooksPath -> .githooks)."

# ------------------------------------------------------------------
# Format
# ------------------------------------------------------------------

fmt:
	gofmt -w .

fmt-check:
	@files="$$(gofmt -l .)"; \
	if [ -n "$$files" ]; then \
		echo "The following files are not gofmt-formatted:"; \
		echo "$$files"; \
		echo "Run 'make fmt' to fix them."; \
		exit 1; \
	fi

$(addprefix fmt-,$(MODULES)): fmt-%:
	gofmt -w ./$*

# ------------------------------------------------------------------
# Lint
# ------------------------------------------------------------------

lint:
	golangci-lint run --build-tags $(BUILD_TAGS) $(foreach m,$(MODULES),./$(m)/...)

$(addprefix lint-,$(MODULES)): lint-%:
	golangci-lint run --build-tags $(BUILD_TAGS) ./$*/...

# ------------------------------------------------------------------
# Build
# ------------------------------------------------------------------

build:
	go build $(foreach m,$(MODULES),./$(m)/...)

$(addprefix build-,$(MODULES)): build-%:
	go build ./$*/...

# ------------------------------------------------------------------
# Test
# ------------------------------------------------------------------

test: $(addprefix test-,$(MODULES))

$(addprefix test-,$(MODULES)): test-%:
	go test -tags $(BUILD_TAGS) -count=1 ./$*/...

# ------------------------------------------------------------------
# Docker Compose (naryo-server + postgres + surfpool local Solana RPC + Yellowstone gRPC)
# ------------------------------------------------------------------
compose-up:
	docker compose up -d --build

compose-down:
	docker compose --profile '*' down -v

compose-logs:
	docker compose logs -f

compose-restart: compose-down compose-up

# Brings up the full stack against the quickstart example config (a GRPC node streaming from
# surfpool's Yellowstone gRPC endpoint), including its dockerized receiver (quickstart-receiver,
# gated behind the "quickstart" profile so a plain compose-up/compose-restart never starts it) on
# a separate Postgres port so it doesn't collide with a plain `make compose-up`.
example-quickstart:
	CONFIG_PATH=examples/quickstart/application.yaml \
	POSTGRES_PORT=5433 \
	BROADCASTER_URL=http://quickstart-receiver:8081 \
	COMPOSE_PROFILES=quickstart \
	docker compose up -d --build

# ------------------------------------------------------------------
# Migrations (Atlas + GORM provider)
# ------------------------------------------------------------------
schema-diff-gorm:
	@command -v atlas >/dev/null 2>&1 || { echo "atlas CLI not found: https://atlasgo.io/getting-started"; exit 1; }
	@cd $(GORM_ATLAS) && atlas migrate diff $(NAME) --env gorm

schema-validate-gorm:
	@command -v atlas >/dev/null 2>&1 || { echo "atlas CLI not found: https://atlasgo.io/getting-started"; exit 1; }
	@cd $(GORM_ATLAS) && atlas migrate validate --env gorm

release:
	@set -e; \
	VERSION_CUR=$$(sed -n 's/^const Version = "\([^"]*\)"/\1/p' version.go 2>/dev/null || echo "v0.0.0"); \
	echo "Release starting for version: $$VERSION_CUR"; \
	\
	if ! git diff --quiet || ! git diff --cached --quiet; then \
		echo "❌ Working directory not clean. Commit or stash changes first."; \
		exit 1; \
	fi; \
	\
	git fetch --prune origin "+refs/tags/*:refs/tags/*" || true; \
	CURRENT_TAG=$$(git describe --tags --match 'v[0-9]*' --abbrev=0 2>/dev/null || echo "v0.0.0"); \
	\
	RELEASE_TYPE=$$(npx -y \
		-p conventional-recommended-bump@latest \
		-p conventional-changelog-conventionalcommits@9.3.1 \
		conventional-recommended-bump -p conventionalcommits -r 0 | tr -d '\n'); \
	[ -z "$$RELEASE_TYPE" ] && RELEASE_TYPE=patch; \
	\
	BASE_VER=$$(printf '%s' "$$CURRENT_TAG" | sed 's/^v//'); \
	NEXT_VER=$$(npx -y -p semver@7 semver "$$BASE_VER" -i "$$RELEASE_TYPE" | tr -d '\n'); \
	NEXT_TAG="v$$NEXT_VER"; \
	\
	NEXT_MAJOR=$$(echo "$$NEXT_VER" | cut -d. -f1); \
	CUR_MAJOR=$$(echo "$$BASE_VER" | cut -d. -f1); \
	UPDATED_IMPORTS=0; \
	\
	echo "Current tag: $$CURRENT_TAG | Recommended: $$RELEASE_TYPE | Next tag: $$NEXT_TAG"; \
	\
	if [ -f version.go ]; then \
		case "$$(uname -s)" in \
			Darwin*) sed -i '' 's|const Version = "[^"]*"|const Version = "'$$NEXT_TAG'"|' version.go ;; \
			*) sed -i 's|const Version = "[^"]*"|const Version = "'$$NEXT_TAG'"|' version.go ;; \
		esac; \
	fi; \
	\
	if [ -f package.json ]; then \
		case "$$(uname -s)" in \
			Darwin*) sed -i '' 's|"version": "[^"]*"|"version": "'$$NEXT_VER'"|' package.json ;; \
			*) sed -i 's|"version": "[^"]*"|"version": "'$$NEXT_VER'"|' package.json ;; \
		esac; \
	fi; \
	\
	if [ -f go.mod ]; then \
		MODULE_LINE=$$(awk '/^module / {print $$2}' go.mod); \
		BASE_MODULE=$$(echo "$$MODULE_LINE" | sed -E 's|/v[0-9]+$$||'); \
		NEW_MODULE="$$BASE_MODULE"; \
		if [ "$$NEXT_MAJOR" -gt 1 ]; then NEW_MODULE="$$BASE_MODULE/v$$NEXT_MAJOR"; fi; \
		\
		if [ "$$NEW_MODULE" != "$$MODULE_LINE" ]; then \
			echo "Updating go.mod and internal imports from $$MODULE_LINE to $$NEW_MODULE..."; \
			case "$$(uname -s)" in \
				Darwin*) \
					sed -i '' 's|^module .*|module '"$$NEW_MODULE"'|' go.mod; \
					find . -name "*.go" -type f -not -path '*/.*' | xargs sed -i '' "s|$$MODULE_LINE|$$NEW_MODULE|g"; \
					;; \
				*) \
					sed -i 's|^module .*|module '"$$NEW_MODULE"'|' go.mod; \
					find . -name "*.go" -type f -not -path '*/.*' | xargs sed -i "s|$$MODULE_LINE|$$NEW_MODULE|g"; \
					;; \
			esac; \
			UPDATED_IMPORTS=1; \
		fi; \
	fi; \
	\
	RANGE=$$( [ "$$CURRENT_TAG" = "v0.0.0" ] && echo 0 || echo 1 ); \
	npx -y -p conventional-changelog-cli@5.0.0 -p conventional-changelog-conventionalcommits@9.3.1 \
		conventional-changelog -p conventionalcommits -r $$RANGE -i CHANGELOG.md -s; \
	\
	echo "\n================================================================"; \
	echo "✅ RELEASE PROCESS COMPLETED (Local)"; \
	echo "================================================================"; \
	echo "  - version.go:  $$NEXT_TAG"; \
	echo "  - CHANGELOG.md: Updated"; \
	\
	if [ "$$UPDATED_IMPORTS" -eq 1 ]; then \
		echo "\n🚨 IMPORTANT: MAJOR VERSION JUMP DETECTED ($$CUR_MAJOR -> $$NEXT_MAJOR)"; \
		echo "Internal imports have been automatically updated to:"; \
		echo "  $$NEW_MODULE"; \
		echo "\n👉 ACTION REQUIRED:"; \
		echo "   Please review all .go files changes with 'git diff'."; \
		echo "   Then, manually add them to your commit."; \
	else \
		echo "\nNo Major version change detected."; \
	fi; \
	echo "When ready, you can commit (no push done):"; \
		echo "  git add CHANGELOG.md version.go package.json go.mod"; \
		echo "  git commit -m \"chore(release): $$NEXT_TAG\""; \
		echo "Then push manually:"; \
		echo "  git push"; \
		echo "================================================================\n"
