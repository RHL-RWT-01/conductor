.PHONY: up down build test vet sandbox-images run-api run-worker run-local-worker up-controlplane dashboard-install run-dashboard build-dashboard

up:
	docker compose up -d

down:
	docker compose down

build:
	go build -o bin/factory ./cmd/factory
	go build -o bin/factory-api ./cmd/factory-api
	go build -o bin/factory-worker ./cmd/factory-worker

test:
	go test -race ./...

vet:
	go vet ./...

sandbox-images:
	docker build -t factory-sandbox-go:latest sandbox-images/go
	docker build -t factory-sandbox-node:latest sandbox-images/node
	docker build -t factory-sandbox-python:latest sandbox-images/python
	docker build -t factory-sandbox-agent:latest sandbox-images/agent

run-api:
	go run ./cmd/factory-api

run-worker:
	go run ./cmd/factory-worker

# Hybrid Option 1: run worker on your local machine using your local claude/codex/gemini/agy CLI,
# pointed at a cloud PostgreSQL instance over SSH/SSM/IAP/Tailscale tunnel:
#   DATABASE_URL="postgres://factory:<pass>@127.0.0.1:5433/factory?sslmode=disable" make run-local-worker
run-local-worker:
	@test -n "$$DATABASE_URL" || (echo "Set DATABASE_URL to your tunneled cloud PostgreSQL URL" && exit 1)
	FACTORY_PLANNER=$${FACTORY_PLANNER:-harness} FACTORY_REVIEWER=$${FACTORY_REVIEWER:-harness} go run ./cmd/factory-worker

# Start cloud control-plane only (Caddy + Postgres + API + Dashboard, no cloud worker)
up-controlplane:
	docker compose --env-file .env.prod -f docker-compose.controlplane.yml up -d --build

dashboard-install:
	cd apps/dashboard && npm install

run-dashboard:
	cd apps/dashboard && npm run dev

build-dashboard:
	cd apps/dashboard && npm run typecheck && npm run build
