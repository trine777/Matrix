# Matrix

AI Agent 执行治理运行时（Execution Governance Runtime）

> Matrix 是房间的规则书，不是房间里干活的人。

## What it does

Matrix 治理 AI Agent 的任务执行。Area 是工厂车间，Room 是机器，Flow 是传送带，Box 是仓库，MCP 是共享工具层。

```
                        Area (工厂车间)
    ┌───────────────────────────────────────────────┐
    │  🔌 MCPs: evm_rpc · subgraph · price_feed    │
    │           ↓ 注入 task contract                │
    │                                               │
    │  Room A ──flow──→ Room B ──flow──→ Room C     │
    │    ↓                ↓                ↓        │
    │    └───── flow ─────┴──── flow ──→ 📦 Box     │
    └───────────────────────────────────────────────┘

Room 内部:
    Task → Workflow → Node → Cell → Skill
                              ↓
                        TaskContract → Agent 执行
                              ↓
                    submit-artifact → finish-node
                              ↓ (auto)
                    Area Flow 自动触发 → 下一个 Room 或 Box
```

## 使用方视角

外部接入方 / admin / 集成开发先看：[`docs/USAGE-ARCHITECTURE.md`](./docs/USAGE-ARCHITECTURE.md) — 入口 · 身份 · 干活路 · 议事路 · 布局 · 能力 · 存储 · 观察 · 治理 全链路道路图。

## Quick Start

```bash
# Build
go build -o matrix-api ./cmd/matrix-api/
go build -o compile-room ./cmd/compile-room/

# Run
export DATABASE_URL="postgres://user:pass@localhost:5432/matrix?sslmode=disable"
./matrix-api

# Compile + register a room from NailForge families
./compile-room -manifest manifests/defi-engine/defi-trading.yaml -register http://localhost:8000

# Register full area (rooms + area + box + flows + MCPs)
bash scripts/register_defi_engine.sh http://localhost:8000 owner-id
```

## Production

本地运行：`docker compose -f docker-compose.local.yml up -d --build` → `http://127.0.0.1:8090`

## API

| Layer | Base Path | Endpoints |
|-------|-----------|-----------|
| Admin | `/api/admin/` | register-skill/cell/node/workflow/room, create-task, accept-task, create-area, create-box, set-room-inbound |
| Area | `/api/area/` | `GET /{area_id}` overview, register-room, define-flow, trigger-flow, mount-mcp, unmount-mcp |
| Box | `/api/box/` | `POST /{box_id}/store`, `GET /{box_id}/items`, `GET /{box_id}/items/{item_id}` |
| Plugin | `/api/plugin/` | enter-room, contract, submit-artifact, finish-node, heartbeat, resume-instance |
| Review | `/api/review/` | status, deliverable, submit, close, abandon |
| Deploy | `/api/deploy/` | room (validate → publish → smoke → promote) |
| Evolve | `/api/admin/` | room-add-node, room-remove-node, room-evolve |

## Room Compiler

从 NailForge 家族 YAML 编译出 Matrix room 定义：

```bash
# 验证
./compile-room -manifest manifests/defi-engine/defi-trading.yaml -validate-only

# 编译 + 注册
./compile-room -manifest manifests/defi-engine/defi-trading.yaml \
  -out build/defi_engine/defi-trading \
  -register http://localhost:8000
```

Manifest → Parse → Validate (20 rules) → Resolve (families → skills) → Emit (YAML assets) → Register (HTTP)

支持：
- `quality_profiles` — 从 `_quality_profiles/` 加载 3 层质量门 (hard_rules → soft_rules → llm_review)
- `owner_id` — room 所有权，用于 Area inbound 权限
- 多 workflow path — 一个 room 多条执行路径

## Area Model (Satisfactory Pattern)

```
Area = Room[] + Flow[] + Box + MCP[]

Room  = 机器（接收 task，按 workflow 执行，产出 artifact）
Flow  = 传送带（artifact 产出后自动触发：room→room 或 room→box）
Box   = 仓库（存储交付物，支持多下游消费者）
MCP   = 共享工具层（挂载到 area，注入 task contract，agent 可调用）
```

自动触发：`finish-node` 完成 → `OnArtifactProduced` → 匹配 enabled flows → 创建 task 或存入 box。Fire-and-forget，30s timeout。

## Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `8000` | HTTP listen port |
| `DATABASE_URL` | _(empty)_ | PostgreSQL connection string |
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `LOG_FORMAT` | `text` | `text` (dev) or `json` (production) |
| `REAPER_INTERVAL` | `10s` | Seat reaper sweep interval |
| `MATRIX_DEPLOY_TOKEN` | _(empty)_ | Deploy endpoint auth |

## Project Structure

```
cmd/
  matrix-api/               Entry point, service wiring
  compile-room/             Room compiler CLI
internal/
  api/http/                 HTTP handlers (admin, area, box, plugin, review, deploy, evolve)
  service/                  Business logic (area, box, admin, plugin, review, deploy, evolve)
  compiler/                 Room compiler (parse → validate → resolve → emit → register)
  store/postgres/           PostgreSQL adapters (pgx + sqlc)
  domain/                   Core types, policies, enums
  engine/                   State machine transitions, gate evaluation
  worker/                   Background reaper
db/
  migrations/               SQL schema (7 migrations)
  query/                    sqlc query definitions
manifests/
  defi-engine/              4 room manifests (defi-trading, defi-analytics, contract-forge, wallet-fleet)
scripts/
  register_defi_engine.sh   One-click area registration
tests/                      Integration + invariant + idempotency tests
docs/                       Design docs, iteration archives
```

## Migrations

| # | Name | Tables |
|---|------|--------|
| 001 | Initial schema | room_definitions, tasks, room_instances, seats, artifacts, ... |
| 002 | Release ledger | release_ledger, smoke_test_runs, promotion_records |
| 003 | Discussion room | discussion_*, seat_version columns |
| 004 | Area | areas, area_rooms, area_flows, area_flow_events + output_type + owner_id |
| 005 | Box | boxes, box_items, box_consumers |
| 006 | Flow box target | area_flows: target_type + target_box_id |
| 007 | Area MCPs | area_mcps |

## Design Docs

- [`docs/00-VISION.md`](docs/00-VISION.md) — 宪法：核心价值 · 三柱方向 · 5 层骨架
- [`docs/README.md`](docs/README.md) — 5 层骨架索引（10/20/30/40/50 + `_frozen` / `_iteration` / `_process`）
- [`docs/USAGE-ARCHITECTURE.md`](docs/USAGE-ARCHITECTURE.md) — 使用方道路图
- [`docs/DIAGRAMS.md`](docs/DIAGRAMS.md) — 架构图全集
