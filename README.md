# Matrix v1

Execution governance runtime. Task enters Room, selects path, binds capabilities, executes.

> Matrix 是房间的规则书，不是房间里干活的人。

## Quick Start

```bash
# Docker Compose (API + PostgreSQL, schema auto-applied)
make docker-up

# Verify
curl http://localhost:8000/health
# {"status":"ok"}

# Tear down
make docker-down
```

## Local Development

```bash
# Prerequisites: Go 1.24+, PostgreSQL 16+

# Build
make build          # → bin/matrix-api

# Run without database (API returns 501 for admin/plugin/review)
make run

# Run with database
export DATABASE_URL="postgres://user:pass@localhost:5432/matrix?sslmode=disable"
make migrate        # apply schema
make run

# Test
make test           # go test ./...
make lint           # go vet ./...
```

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8000` | HTTP listen port |
| `DATABASE_URL` | _(empty)_ | PostgreSQL connection string. When unset, admin/plugin/review API returns 501 |
| `LOG_LEVEL` | `info` | Log level: `debug`, `info`, `warn`, `error` |
| `LOG_FORMAT` | `text` | Log format: `text` (dev) or `json` (production) |
| `REAPER_INTERVAL` | `10` | Seat reaper sweep interval. Accepts seconds (`10`) or duration (`10s`, `1m`) |
| `SHUTDOWN_TIMEOUT` | `15` | Graceful shutdown timeout in seconds |
| `SEAT_DEFAULT_TTL` | `300` | Fallback seat TTL (seconds) when room's `seat_policy` omits `ttl` |
| `SEAT_DEFAULT_GRACE` | `30` | Fallback seat grace period (seconds) when room's `seat_policy` omits `grace_period` |

## Health Check

```
GET /health → {"status":"ok"}
```

For Docker / load balancer health checks, use `GET /health` on the configured port. Returns `200` when the HTTP server is accepting connections. Database availability is **not** checked — if `DATABASE_URL` is unset, `/health` still returns `200` but API endpoints return `501`.

## Graceful Shutdown

On `SIGINT` or `SIGTERM`:

1. Stop accepting new connections
2. Drain in-flight requests (up to `SHUTDOWN_TIMEOUT`)
3. Cancel background reaper
4. Close database pool
5. Exit

## API Layers

| Layer | Base Path | Auth | Description |
|-------|-----------|------|-------------|
| Pixel | `/api/pixel/` | None | Public read-only (health, agent-kit) |
| Admin | `/api/admin/` | Internal | Definition asset registration (skill, cell, node, workflow, room) |
| Plugin | `/api/plugin/` | Agent credentials | Agent execution chain (8 endpoints) |
| Review | `/api/review/` | Reviewer ACL | Human review (4 endpoints) |

## Project Structure

```
cmd/matrix-api/       Entry point
internal/
  api/http/           HTTP handlers (pixel, admin, plugin, review)
  service/            Business logic (PluginService, ReviewService, AdminService)
  store/postgres/     PostgreSQL adapters (pgx + sqlc)
  domain/             Core types
  engine/             State machine transitions, gate evaluation
  worker/             Background reaper
db/
  migrations/         SQL schema
  query/              sqlc query definitions
sdk/python/           Python agent SDK
tests/                Integration + invariant tests
docs/v1-design/       Frozen v1 specs
docs/version-iteration/  Post-v1 system iteration docs
```

## Design Docs

- [`docs/v1-design/`](docs/v1-design/) — v1 frozen specs
- [`docs/v1-design/PROJECT.md`](docs/v1-design/PROJECT.md) — project plan & milestones
- [`docs/README.md`](docs/README.md) — docs index
- [`docs/POST-V1.md`](docs/POST-V1.md) — post-v1 roadmap
- [`docs/version-iteration/`](docs/version-iteration/) — post-v1 version iteration index
- [`docs/demo-extract/`](docs/demo-extract/) — archived demo prototype
