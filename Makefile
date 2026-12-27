SHELL        := /bin/bash
.SHELLFLAGS  := -ec

BINARY       := google-health-exporter
VERSION      ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DEV_IMAGE    ?= google-health-exporter:dev

# govulncheck release `make vuln` (and CI) runs. Pinned so a new release
# can't change CI on its own; bump it deliberately.
GOVULNCHECK_VERSION ?= v1.9.0

.DEFAULT_GOAL := build

.PHONY: help
help: ## Show this help (all available targets)
	@grep -hE '^[a-zA-Z0-9_.-]+:.*?## ' $(MAKEFILE_LIST) \
	  | sort \
	  | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'

.PHONY: build
build: ## Build the binary into bin/
	go build -trimpath -ldflags="-s -w -X main.version=$(VERSION)" -o bin/$(BINARY) ./cmd

.PHONY: run
run: ## Run the exporter locally (needs GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET and a token)
	go run ./cmd serve

.PHONY: login
login: ## One-time OAuth login; writes token.json (or GOOGLE_TOKEN_FILE)
	go run ./cmd login

.PHONY: test
test: ## Run unit tests with the race detector
	go test -race ./...

.PHONY: e2e
e2e: ## Build the binary and run it against a fake Google (login, refresh, metrics)
	go test -tags e2e -race -count=1 ./e2e/...

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: lint
lint: ## Run golangci-lint
	golangci-lint run --build-tags=e2e ./...

.PHONY: vuln
vuln: ## Report known vulnerabilities in reachable code (govulncheck)
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

.PHONY: image
image: ## Build the container image (DEV_IMAGE, default google-health-exporter:dev)
	docker build --build-arg VERSION=$(VERSION) -t $(DEV_IMAGE) .

.PHONY: clean
clean: ## Remove build output
	rm -rf bin
