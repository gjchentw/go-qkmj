SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

GO ?= go
GOLANGCI_LINT ?= $(shell command -v golangci-lint 2>/dev/null || echo "$$($(GO) env GOPATH)/bin/golangci-lint")

COVERAGE_DIR := .coverage
COVERAGE_FILE := $(COVERAGE_DIR)/coverage.out
COVERAGE_HTML := $(COVERAGE_DIR)/coverage.html
COVERAGE_MIN ?= 90.0

.PHONY: help fmt fmt-check vet lint lint-fix test test-race test-coverage coverage-html coverage-check check clean web-ensure web-build

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*##"; printf "Usage: make <target>\n\nTargets:\n"} /^[a-zA-Z0-9_-]+:.*?##/ {printf "  %-16s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

fmt: ## Format Go files via golangci-lint formatters (or gofmt fallback)
	@if [ -x "$(GOLANGCI_LINT)" ]; then \
		"$(GOLANGCI_LINT)" fmt ./...; \
	else \
		gofmt -s -w .; \
	fi

fmt-check: ## Verify Go files are properly formatted
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

vet: web-ensure ## Run go vet across all packages
	@$(GO) vet ./...

lint: web-ensure ## Run golangci-lint using .golangci.yml
	@if [ ! -x "$(GOLANGCI_LINT)" ]; then \
		echo "golangci-lint not found. Install v2 with:"; \
		echo "  go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest"; \
		exit 1; \
	fi
	@"$(GOLANGCI_LINT)" config verify
	@"$(GOLANGCI_LINT)" run ./...

lint-fix: ## Run golangci-lint with auto-fix enabled
	@"$(GOLANGCI_LINT)" run --fix ./...

test: web-ensure ## Run unit tests (fast feedback during TDD)
	@$(GO) test -count=1 ./...

test-race: web-ensure ## Run full test suite with race detector (mandatory TDD GREEN gate)
	@$(GO) test -race -count=1 -v ./...

test-coverage: web-ensure ## Run tests with race detector and generate coverage report
	@mkdir -p $(COVERAGE_DIR)
	@$(GO) test -race -count=1 -covermode=atomic -coverprofile=$(COVERAGE_FILE) ./... && \
		$(GO) tool cover -func=$(COVERAGE_FILE)

coverage-html: test-coverage ## Generate HTML coverage report in .coverage/coverage.html
	@if [ -f "$(COVERAGE_FILE)" ]; then \
		$(GO) tool cover -html=$(COVERAGE_FILE) -o $(COVERAGE_HTML) && \
		echo "HTML coverage report written to $(COVERAGE_HTML)"; \
	fi

coverage-check: test-coverage ## Enforce minimum total coverage (default 90.0%, override via COVERAGE_MIN)
	@if [ ! -f "$(COVERAGE_FILE)" ]; then \
		echo "No coverage file generated; skipping threshold check."; \
	else \
		total=$$($(GO) tool cover -func=$(COVERAGE_FILE) | awk '/^total:/ {gsub(/%/, "", $$3); print $$3}'); \
		echo "Total coverage: $${total}% (minimum: $(COVERAGE_MIN)%)"; \
		awk -v total="$$total" -v min="$(COVERAGE_MIN)" 'BEGIN { exit (total + 0 < min + 0) ? 1 : 0 }'; \
	fi

check: fmt-check vet lint test-coverage ## Full pre-archive / pre-PR verification gate
	@echo "All verification checks passed."

web-ensure: ## Build web frontend only if web/frontend/dist/index.html is missing
	@if [ ! -f web/frontend/dist/index.html ]; then \
		if [ ! -d web/frontend/node_modules ]; then \
			npm --prefix web/frontend ci; \
		fi; \
		npm --prefix web/frontend run build; \
	fi

web-build: ## Build customized xterm.js web frontend into web/frontend/dist/
	@npm --prefix web/frontend run build

clean: ## Remove generated coverage and build artifacts
	@rm -rf $(COVERAGE_DIR) bin
