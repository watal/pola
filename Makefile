# Pola PCE development tasks. `make help` lists the targets; `make ci` runs
# everything CI runs.

# Build
GO_CMDS := pola polad
IMAGE   ?= pola
TAG     ?= latest

# Tests
TEST_BIN_DIR := test/bin
PYTEST_ARGS  ?= -s

# Coverage
COVER_PKGS     := ./cmd/... ./internal/... ./pkg/...
COVER_PROFILE  := coverage.out
DIFF_BASE      ?= origin/develop
DIFF_COVER_MIN ?= 90

# Scenario test dependencies, at the version go.mod requires.
GOBGP_CMDS    := gobgp gobgpd
GOBGP_MODULE  := github.com/osrg/gobgp/v4
GOBGP_VERSION  = $(shell go list -m -f '{{.Version}}' $(GOBGP_MODULE))

# Third-party license reports
LICENSES_TEMPLATE        := licenses/report.md.tmpl
LICENSES_OUTPUT          := licenses/THIRD_PARTY_LICENSES.md
LICENSES_OUTPUT_DOCS     := licenses/THIRD_PARTY_LICENSES_DOCS.md
LICENSES_OUTPUT_EXAMPLES := licenses/THIRD_PARTY_LICENSES_EXAMPLES.md

# Development tools, all pinned in manifests Dependabot updates:
#   Go tools        tools/go.mod (tool directives), run from any module via $(call tool,NAME)
#   ruff            test/pyproject.toml + test/uv.lock (dev group)
#   markdownlint    tools/markdownlint/package.json + package-lock.json
#   gh-actions-lock the verify action's version comment in .github/workflows/ci.yml
tool                 = $(shell go -C tools tool -n $(1))
RUFF                 := uv run --project test --locked --only-group dev ruff
MARKDOWNLINT         := tools/markdownlint/node_modules/.bin/markdownlint
ACTIONS_LOCK_VERSION  = $(shell sed -n 's|.*github/gh-actions-lock@[^ ]* *\# *verify/\(v[0-9.]*\).*|\1|p' .github/workflows/ci.yml)

.DEFAULT_GOAL := build

##@ General

.PHONY: help
help: ## Show available targets
	@awk 'BEGIN {FS = ":.*## "} \
		/^##@/ {printf "\n\033[1m%s\033[0m\n", substr($$0, 5)} \
		/^[a-zA-Z0-9_-]+:.*## / {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# Print a variable, e.g. `make print-ACTIONS_LOCK_VERSION`.
print-%:
	@echo $($*)

##@ Setup

.PHONY: setup
setup: $(MARKDOWNLINT) ## Install the development tools that Go does not manage
	@command -v uv >/dev/null || (echo "uv is required: https://docs.astral.sh/uv/getting-started/installation/"; exit 1)
	@command -v gh >/dev/null || (echo "GitHub CLI is required: https://cli.github.com/"; exit 1)
	uv sync --project test --locked
	gh extension remove gh-actions-lock 2>/dev/null || true
	gh extension install github/gh-actions-lock --pin $(ACTIONS_LOCK_VERSION)
	@echo ""
	@echo "Also required but not installed by this target:"
	@echo "  - Docker (for 'image', 'image-debug', and 'test-scenario')"
	@echo "  - containerlab (https://containerlab.dev/install/, for 'test-scenario')"

$(MARKDOWNLINT): tools/markdownlint/package-lock.json
	@command -v npm >/dev/null || (echo "npm is required: https://nodejs.org/"; exit 1)
	npm ci --prefix tools/markdownlint --ignore-scripts --no-audit --no-fund
	@touch $@

##@ Format and fix

.PHONY: fmt fix
fmt: ## Format Go and Python code
	$(call tool,golangci-lint) fmt
	cd examples && $(call tool,golangci-lint) fmt --config=../.golangci.yml
	cd tools && $(call tool,golangci-lint) fmt --config=../.golangci.yml
	$(RUFF) format test

fix: fmt ## Apply automatic fixes, update actions and regenerate actions.lock
	go fix ./...
	cd examples && go fix ./...
	cd tools && go fix ./...
	$(call tool,golangci-lint) run --fix
	cd examples && $(call tool,golangci-lint) run --fix --config=../.golangci.yml
	cd tools && $(call tool,golangci-lint) run --fix --config=../.golangci.yml
	$(RUFF) check --fix test
	$(call tool,pinact) run -u
	$(MAKE) actions-lock

##@ Lint

.PHONY: lint lint-go lint-proto lint-python lint-markdown lint-editorconfig lint-workflows lint-actions-lock
lint: lint-go lint-proto lint-python lint-markdown lint-editorconfig lint-workflows ## Run every linter (CI adds lint-actions-lock)

lint-go: ## Lint the root, examples and tools Go modules
	$(call tool,golangci-lint) run
	cd examples && $(call tool,golangci-lint) run --config=../.golangci.yml
	cd tools && $(call tool,golangci-lint) run --config=../.golangci.yml

lint-proto: ## Lint protobuf definitions
	$(call tool,buf) lint

lint-python: ## Lint and format-check Python code
	$(RUFF) check test
	$(RUFF) format --check test

lint-markdown: $(MARKDOWNLINT) ## Lint Markdown
	$(MARKDOWNLINT) '**/*.md' --ignore '**/node_modules/**'

lint-editorconfig: ## Check files against .editorconfig
	$(call tool,editorconfig-checker)

# pinact only checks that every action is pinned to a SHA (offline);
# lint-actions-lock checks each SHA against the tag the lockfile records for it.
lint-workflows: ## Lint workflows and check that actions are pinned to commit SHAs
	$(call tool,actionlint)
	$(call tool,pinact) run --check

lint-actions-lock: ## Verify .github/workflows/actions.lock against the workflows and upstream
	gh actions-lock --verify

##@ Generated files

.PHONY: check check-proto check-tidy check-licenses proto licenses tidy sync-deps actions-lock
check: check-proto check-tidy check-licenses ## Verify that generated files are up to date

proto: ## Generate protobuf code
	$(call tool,buf) generate

check-proto: proto ## Verify generated protobuf code is up to date
	git diff --exit-code -- '*.pb.go'
	test -z "$$(git ls-files --others --exclude-standard -- '*.pb.go')"

tidy: ## Run go mod tidy in every Go module except docs (Hugo modules only)
	go mod tidy
	cd examples && go mod tidy
	cd tools && go mod tidy

check-tidy: ## Verify every go.mod is tidy
	go mod tidy -diff
	cd examples && go mod tidy -diff
	cd tools && go mod tidy -diff

licenses: ## Generate third-party license files for the root, docs, and examples modules
	$(call tool,go-licenses) report --include_tests --ignore $$(go list -m) \
		--template=$(LICENSES_TEMPLATE) ./... > $(LICENSES_OUTPUT)
	cd docs && $(call tool,go-licenses) report --include_tests --ignore $$(go list -m) \
		--template=../$(LICENSES_TEMPLATE) all > ../$(LICENSES_OUTPUT_DOCS)
	cd examples && $(call tool,go-licenses) report --include_tests --ignore $$(go list -m) \
		--ignore github.com/nttcom/pola --template=../$(LICENSES_TEMPLATE) ./... > ../$(LICENSES_OUTPUT_EXAMPLES)

check-licenses: licenses ## Verify third-party license files are up to date
	git diff --exit-code -- $(LICENSES_OUTPUT) $(LICENSES_OUTPUT_DOCS) $(LICENSES_OUTPUT_EXAMPLES)

# examples replaces github.com/nttcom/pola with ../, so a root dependency bump
# can require an examples/go.mod update. Dependabot Sync runs this on its PRs.
sync-deps: tidy licenses ## Bring go.mod files and license reports in line after a dependency update

# gh actions-lock rewrites SHA pins to tags and keys the lockfile by tag.
# actions-lock-sha pins the workflows back to the commits the lockfile just
# recorded and re-keys the lockfile by those commits, then the result is verified.
actions-lock: ## Regenerate .github/workflows/actions.lock after adding or changing a uses: entry
	gh actions-lock --no-interactive
	$(call tool,actions-lock-sha) .github/workflows/actions.lock
	gh actions-lock --verify

##@ Test

.PHONY: test test-coverage test-coverage-html test-coverage-diff vuln
test: ## Run unit tests with the race detector in every Go module
	go test -race ./...
	cd examples && go test -race ./...
	cd tools && go test -race ./...

test-coverage: ## Run unit tests and print a coverage summary
	go test $(COVER_PKGS) -coverprofile=$(COVER_PROFILE)
	go tool cover -func=$(COVER_PROFILE)

test-coverage-html: test-coverage ## Open the coverage report in a browser
	go tool cover -html=$(COVER_PROFILE)

test-coverage-diff: test-coverage ## Check coverage of the lines this branch adds
	$(call tool,coverage-diff) -base=$(DIFF_BASE) -profile=$(COVER_PROFILE) -min=$(DIFF_COVER_MIN)

vuln: ## Report known vulnerabilities in the root and examples modules
	$(call tool,govulncheck) ./...
	cd examples && $(call tool,govulncheck) ./...

##@ Build

.PHONY: build install image image-debug
build: ## Build Go binaries into bin/
	go build -o bin/ $(addprefix ./cmd/,$(GO_CMDS))

install: ## Install Go binaries into GOPATH/bin
	go install $(addprefix ./cmd/,$(GO_CMDS))

image: ## Build the production Docker image
	docker buildx build -t $(IMAGE):$(TAG) -f build/package/Dockerfile --load .

image-debug: ## Build the debug Docker image (network tools, Vim, Bash completion)
	docker buildx build -t $(IMAGE):$(TAG)-debug -f build/package/Dockerfile.debug --load .

##@ Scenario tests

.PHONY: fetch-gobgp test-deps test-scenario test-scenario-parallel
fetch-gobgp: ## Fetch gobgp/gobgpd binaries into test/bin
	CGO_ENABLED=0 GOBIN=$(abspath $(TEST_BIN_DIR)) \
		go install $(foreach cmd,$(GOBGP_CMDS),$(GOBGP_MODULE)/cmd/$(cmd)@$(GOBGP_VERSION))

test-deps: build fetch-gobgp ## Stage all binaries required for scenario tests
	cp $(addprefix bin/,$(GO_CMDS)) $(TEST_BIN_DIR)/

test-scenario: test-deps ## Run containerlab scenario tests
	cd test && uv run pytest $(PYTEST_ARGS)

# Keep tests sharing a lab on the same worker.
test-scenario-parallel: PYTEST_ARGS = -s -n 4 --dist loadgroup
test-scenario-parallel: test-scenario ## Run containerlab scenario tests, one lab per worker

##@ Documentation

.PHONY: docs-setup docs-serve docs-build
docs-setup: ## Install documentation site dependencies (Hugo must be installed separately)
	@command -v hugo >/dev/null || (echo "Hugo (extended or withdeploy, >= 0.170.0) is required: https://gohugo.io/installation/ (macOS: brew install hugo)"; exit 1)
	@command -v npm >/dev/null || (echo "npm is required (Node.js 24): https://nodejs.org/"; exit 1)
	cd docs && npm ci

docs-serve: ## Serve the documentation site locally
	cd docs && npm run serve

docs-build: ## Build the documentation site with the /pola/ base path and check links
	cd docs && npm run build:production -- --panicOnWarning --baseURL /pola/ --destination public
	cd docs && npm run check:links

##@ Release

.PHONY: ci release clean
ci: lint lint-actions-lock check test test-coverage-diff vuln ## Run everything CI runs

release: ## Cut a release: make release VERSION=X.Y.Z
	@if [ -z "$(VERSION)" ]; then echo "Usage: make release VERSION=X.Y.Z"; exit 1; fi
	@if ! echo "$(VERSION)" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$$'; then echo "VERSION must be in X.Y.Z format: $(VERSION)"; exit 1; fi
	@if [ -n "$$(git status --porcelain)" ]; then echo "Working tree is not clean"; exit 1; fi
	@if [ "$$(git rev-parse --abbrev-ref HEAD)" != "main" ]; then echo "Must be on main branch"; exit 1; fi
	@git fetch origin main develop --tags
	@if git rev-parse -q --verify "refs/tags/v$(VERSION)" >/dev/null; then \
		echo "Tag v$(VERSION) already exists"; exit 1; \
	fi
	@if [ "$$(git rev-parse HEAD)" != "$$(git rev-parse origin/main)" ]; then echo "Local main is out of sync with origin/main"; exit 1; fi
	@if [ -n "$$(git log origin/main..origin/develop --oneline)" ]; then \
		echo "develop has commits not yet merged into main:"; \
		git log origin/main..origin/develop --oneline; \
		exit 1; \
	fi
	$(MAKE) ci
	git tag -a "v$(VERSION)" -m "Release v$(VERSION)"
	git push origin "v$(VERSION)"

clean: ## Remove generated files
	$(RM) -r bin tools/markdownlint/node_modules
	@find $(TEST_BIN_DIR) -type f ! -name .gitignore -delete 2>/dev/null || true
	$(RM) $(COVER_PROFILE)
