.PHONY: build run test lint clean migrate docker-up docker-down compile-seo-engine register-seo-engine

build:
	go build -o bin/matrix-api ./cmd/matrix-api

run:
	go run ./cmd/matrix-api

test:
	go test ./...

lint:
	go vet ./...

clean:
	rm -rf bin/

# Apply migrations to a running Postgres. Requires DATABASE_URL.
migrate:
	@if [ -z "$$DATABASE_URL" ]; then echo "DATABASE_URL not set"; exit 1; fi
	psql "$$DATABASE_URL" -f db/migrations/001_initial_schema.up.sql

# Docker Compose
docker-up:
	docker compose up --build -d

docker-down:
	docker compose down

compile-seo-engine:
	python3 scripts/compile_seo_engine.py

register-seo-engine:
	python3 scripts/register_seo_engine_bundle.py --base-url "$${MATRIX_BASE_URL:-http://127.0.0.1:8000}"
