.PHONY: help build run fmt lint test test-integration

TEST_PG_NAME ?= planner-test-pg
TEST_PG_PORT ?= 55432

help: ## Показать список команд
	@grep -hE '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-18s %s\n", $$1, $$2}'

build: ## Собрать бинарник в bin/planner
	go build -o bin/planner ./cmd/planner

run: ## Запустить сервис с переменными из .env
	set -a; . ./.env; set +a; go run ./cmd/planner

fmt: ## Отформатировать код
	gofmt -w .

lint: ## Проверить форматирование, go vet и golangci-lint
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...
	golangci-lint run

test: ## Тесты; интеграционные пропускаются без TEST_DATABASE_URL
	go test ./...

test-integration: ## Все тесты на временном PostgreSQL в Docker
	@docker run -d --rm --name $(TEST_PG_NAME) -e POSTGRES_PASSWORD=test -p 127.0.0.1:$(TEST_PG_PORT):5432 postgres:17-alpine >/dev/null
	@trap 'docker stop $(TEST_PG_NAME) >/dev/null' EXIT; \
	for i in $$(seq 60); do docker exec $(TEST_PG_NAME) pg_isready -q -h 127.0.0.1 -U postgres && break; sleep 0.5; done; \
	TEST_DATABASE_URL='postgres://postgres:test@127.0.0.1:$(TEST_PG_PORT)/postgres?sslmode=disable' go test -count=1 ./...
