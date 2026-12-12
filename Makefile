.PHONY: up down build test vet sandbox-images run-api run-worker dashboard-install run-dashboard build-dashboard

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

dashboard-install:
	cd apps/dashboard && npm install

run-dashboard:
	cd apps/dashboard && npm run dev

build-dashboard:
	cd apps/dashboard && npm run typecheck && npm run build
