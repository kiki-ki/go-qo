.DEFAULT_GOAL := help

BINARY_NAME := bin/qo
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS := -ldflags "-X github.com/kiki-ki/go-qo/cmd.version=$(VERSION)"
TOOLS_MODFILE := -modfile=tools/go.mod

.PHONY: build
build: ## build the binary
	go build $(LDFLAGS) -o $(BINARY_NAME) ./cmd/qo

.PHONY: test
test: ## run all tests
	go test ./... -v

.PHONY: test-coverage
test-coverage: ## run tests with coverage
	go test ./... -coverpkg=./... -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html

.PHONY: fmt
fmt: ## format code
	go fmt ./...

.PHONY: lint
lint: ## run linter (go vet & golangci-lint)
	go vet ./...
	go tool $(TOOLS_MODFILE) golangci-lint run

.PHONY: vuln
vuln: ## run vulnerability check
	go tool $(TOOLS_MODFILE) govulncheck ./...

.PHONY: tidy
tidy: ## run go mod tidy
	go mod tidy
	cd tools && go mod tidy

.PHONY: check
check: tidy fmt lint vuln ## tidy, format, lint and security check

.PHONY: clean
clean: ## remove build artifacts
	rm -f $(BINARY_NAME) coverage.out coverage.html

.PHONY: install-tool
install-tool: ## install development tools
	go install $(TOOLS_MODFILE) tool

.PHONY: releaser-check
releaser-check: ## run goreleaser check
	go tool $(TOOLS_MODFILE) goreleaser check

.PHONY: releaser-dryrun
releaser-dryrun: ## run goreleaser dry-run
	go tool $(TOOLS_MODFILE) goreleaser release --snapshot --clean

.PHONY: goreleaser-version
goreleaser-version: ## print the goreleaser version pinned in tools/go.mod
	@go mod edit -json tools/go.mod | jq -er '.Require[] | select(.Path == "github.com/goreleaser/goreleaser/v2") | .Version'

.PHONY: demo
demo: build ## generate demo GIF
	cd doc/demo && PATH="$(CURDIR)/bin:$$PATH" vhs demo.tape

.PHONY: help
help: ## list up commands
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'
