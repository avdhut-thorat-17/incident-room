SHELL := /bin/sh

COMPOSE_FILE := deploy/docker-compose.yml
ENV_FILE := .env
COMPOSE := docker compose -f $(COMPOSE_FILE) --env-file $(ENV_FILE)

GOOSE_VERSION := v3.30.2
SQLC_VERSION := v1.31.1

.PHONY: up down dev test lint e2e check seed demo migrate migrate-down sqlc build

up:
	@test -f $(ENV_FILE) || (echo "Missing .env — copy .env.example to .env first" && exit 1)
	$(COMPOSE) up -d --wait

down:
	$(COMPOSE) down

dev:
	@echo "Starting server and web dev servers (Ctrl-C to stop)..."
	@sh -c 'trap "kill 0" INT TERM; if [ -f ./$(ENV_FILE) ]; then set -a && . ./$(ENV_FILE) && set +a; fi; (cd server && go run ./cmd/api) & (cd web && npm run dev) & wait'

lint:
	cd server && go vet ./...
	cd sim && go vet ./...
	cd web && npm run lint

test:
	cd server && go test ./...
	cd sim && go test ./...
	cd web && npm test

build:
	cd server && go build -o ../bin/api ./cmd/api
	cd sim && go build -o ../bin/sim ./cmd/sim
	cd sim && go build -o ../bin/bots ./cmd/bots
	cd web && npm run build

check: lint test build

migrate:
	@test -f $(ENV_FILE) || (echo "Missing .env — copy .env.example to .env first" && exit 1)
	@sh -c 'set -a && . ./$(ENV_FILE) && set +a && cd server && go run github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION) -dir migrations postgres "$$MIGRATE_DATABASE_URL" up'

migrate-down:
	@test -f $(ENV_FILE) || (echo "Missing .env — copy .env.example to .env first" && exit 1)
	@sh -c 'set -a && . ./$(ENV_FILE) && set +a && cd server && go run github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION) -dir migrations postgres "$$MIGRATE_DATABASE_URL" down'

sqlc:
	cd server && go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION) generate

e2e:
	@echo "E2E tests not yet implemented (Phase 8+)"

seed:
	./scripts/seed.sh

demo:
	./scripts/demo.sh
