# Matrix

AI Agent 执行治理运行时（Execution Governance Runtime）

> Matrix 是房间的规则书，不是房间里干活的人。

## What it does

Matrix 治理 AI Agent 的任务执行：Task 进入 Room，选择 Workflow 路径，绑定 Cell 能力，逐节点执行，提交 Artifact，经过 Review 后交付成品。

```
Task → Room → Workflow → Node → Cell → Skill
                                  ↓
                            TaskContract → Agent 执行 → submit-artifact → finish-node
                                                                              ↓
                                                              pending_review → approved → closed
                                                                                            ↓
                                                                        GET /deliverable → download
```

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

## Production

Live on Fly.io: `matrix-os.fly.dev`

```bash
# Health check
curl https://matrix-os.fly.dev/health

# Get deliverable for a completed task
curl https://matrix-os.fly.dev/api/review/deliverable/{task_id}

# Download article as markdown
curl https://matrix-os.fly.dev/api/review/deliverable/{task_id}/download
```

## Local Development

```bash
# Prerequisites: Go 1.25+, PostgreSQL 16+

# Build
make build          # → bin/matrix-api

# Run with database
export DATABASE_URL="postgres://user:pass@localhost:5432/matrix?sslmode=disable"
make migrate        # apply schema
make run

# Test
make test           # go test ./...
make lint           # go vet ./...

# Deploy SEO Room bundle
curl -X POST http://localhost:8000/api/deploy/room \
  -H "Authorization: Bearer $MATRIX_DEPLOY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bundle_dir":"build/seo_engine","target_env":"dev","release_id":"deploy-001"}'
```

## API (28 endpoints)

| Layer | Base Path | Auth | Endpoints |
|-------|-----------|------|-----------|
| Pixel | `/api/pixel/` | None | health |
| Admin | `/api/admin/` | Internal | register-skill/cell/node/workflow/room, create-task, accept-task |
| Plugin | `/api/plugin/` | Agent credentials | request-plugin, enter-room, contract, submit-artifact, finish-node, heartbeat, resume-instance, force-release-seat |
| Review (read) | `/api/review/` | None | status, **deliverable**, **download** |
| Review (write) | `/api/review/` | Reviewer ACL | submit, close, abandon |
| Deploy | `/api/deploy/` | Deploy token | room (validate → publish → smoke → promote) |
| Evolve | `/api/admin/` | Internal | room-add-node, room-remove-node, room-evolve |

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8000` | HTTP listen port |
| `DATABASE_URL` | _(empty)_ | PostgreSQL connection string |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `LOG_FORMAT` | `text` | `text` (dev) or `json` (production) |
| `REAPER_INTERVAL` | `10` | Seat reaper sweep interval (seconds) |
| `SHUTDOWN_TIMEOUT` | `15` | Graceful shutdown timeout (seconds) |
| `MATRIX_DEPLOY_TOKEN` | _(empty)_ | Shared secret for deploy endpoint auth |
| `MATRIX_W1_SCRIPT` | _(empty)_ | Path to bundle validation script |

## Project Structure

```
cmd/matrix-api/           Entry point, service wiring
internal/
  api/http/               HTTP handlers (pixel, admin, plugin, review, deploy, evolve)
  service/                Business logic (admin, plugin, review, publish, smoke, promote, deploy, evolve)
  store/postgres/         PostgreSQL adapters (pgx + sqlc)
  domain/                 Core types, policies, enums
  engine/                 State machine transitions (T1-T13, R1-R20, S1-S10), gate evaluation
  worker/                 Background reaper (heartbeat timeout → seat release)
db/
  migrations/             SQL schema (2 migrations)
  query/                  sqlc query definitions
build/
  seo_engine/             SEO Room bundle (58 assets: 36 skills, 9 cells, 9 nodes, 3 workflows, 1 room)
scripts/                  Bundle validation, compilation
tools/mcp/                MCP servers (slide-toolkit)
tests/                    Integration + invariant + idempotency tests
output/                   Generated articles (SEO task outputs)
docs/                     Design docs, iteration archives, retros, issues
```

## Current Capabilities

- **SEO Article Production**: 4-node workflow (keyword-research → article-write → content-optimize → deliver)
- **Room Evolution**: add/remove nodes, evolve workflow paths without downtime
- **Task Deliverable Access**: dual artifact response (deliverable content + delivery metadata) with download
- **Deployable Policy**: room+path level deliverable policy (Phase 1: SEO article_path)
- **Review Pipeline**: approve/reject/force_select with revision rounds
- **Agent Resilience**: heartbeat + grace period + lease_generation + resume-instance

## Design Docs

- [`docs/v1-design/`](docs/v1-design/) — v1 frozen specs
- [`docs/POST-V1.md`](docs/POST-V1.md) — post-v1 roadmap & 7 completed iterations
- [`docs/version-iteration/`](docs/version-iteration/) — iteration archives (v0.1-v0.7)
- [`docs/issues/`](docs/issues/) — known issues (2 open, 1 partial, 1 closed)
- [`docs/retro/`](docs/retro/) — process retrospectives
