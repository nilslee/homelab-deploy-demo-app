# Developer shortcuts. CI calls the same go commands directly.
.DEFAULT_GOAL := help

APP      := demo-app
VERSION  ?= dev
COMMIT   ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
LDFLAGS  := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)

# Local Postgres from compose.yaml.
DEV_DATABASE_URL  ?= postgresql://app:app@localhost:5432/app?sslmode=disable
TEST_DATABASE_URL ?= $(DEV_DATABASE_URL)

.PHONY: help
help: ## Show this help
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

.PHONY: generate
generate: ## Generate the Go code of the templ views
	go tool templ generate

.PHONY: fmt
fmt: ## Format Go and templ files
	go tool templ fmt internal/web/views
	gofmt -w cmd internal

.PHONY: build
build: generate ## Build bin/demo-app
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(APP) ./cmd/server

.PHONY: test
test: ## Run the unit tests (no database)
	go test -race ./...

.PHONY: test-db
test-db: ## Run all tests, with the integration tests on the compose Postgres
	docker compose up -d --wait db
	TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -race -count=1 ./...

.PHONY: lint
lint: ## Run golangci-lint
	golangci-lint run

.PHONY: check-generated
check-generated: generate ## Fail if the generated templ code is not committed
	git diff --exit-code -- '*_templ.go'

.PHONY: run
run: generate ## Run the server on the compose Postgres
	docker compose up -d --wait db
	DATABASE_URL='$(DEV_DATABASE_URL)' API_TOKEN=dev-token LOG_LEVEL=debug go run ./cmd/server

.PHONY: watch
watch: ## Live reload of the templ views and the server
	docker compose up -d --wait db
	DATABASE_URL='$(DEV_DATABASE_URL)' API_TOKEN=dev-token LOG_LEVEL=debug \
	  go tool templ generate --watch --proxy=http://localhost:8080 --cmd="go run ./cmd/server"

.PHONY: up
up: ## Build the image and run the app and Postgres with docker compose
	docker compose up --build -d --wait

.PHONY: down
down: ## Stop docker compose (keeps the database volume)
	docker compose down

.PHONY: docker
docker: ## Build the container image
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) -t $(APP):$(VERSION) .

.PHONY: clean
clean: ## Remove build output
	rm -rf bin .score-k8s artifact manifests.yaml
