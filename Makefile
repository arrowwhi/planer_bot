.PHONY: help build test lint image

IMAGE ?= planner

help: ## Показать список команд
	@grep -hE '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-12s %s\n", $$1, $$2}'

build: ## Собрать WebApp в web/dist и бинарник бэкенда
	cd web && npm ci && npm run build
	$(MAKE) -C backend build

test: ## Тесты бэкенда и WebApp
	$(MAKE) -C backend test
	cd web && npm test

lint: ## Линтеры бэкенда и WebApp
	$(MAKE) -C backend lint
	cd web && npm run lint && npm run typecheck

image: ## Собрать общий Docker-образ
	docker build -t $(IMAGE) .
