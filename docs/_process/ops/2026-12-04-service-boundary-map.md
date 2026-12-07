# 服务层边界地图（瘦身第 1 步）

> 日期：2026-12-04 · 目的：为 `internal/service` 的分层瘦身定边界
> 方法：按文件统计 export 符号 + 跨文件引用，再人工核验高计数项（自动统计会把方法名/字段名/注释误算成依赖）

## 1. 现状

```
internal/service   50 个文件 / 28,829 行（非测试 15,009 行）
```

按职责聚成 5 簇：

| 簇 | 文件 | 非测试行数 |
|---|---|---|
| **core**（内核） | plugin.go · quality_gate_checks.go · quality_gate_command.go · attestation.go · audit.go · variance_integration.go · session.go | 4,879 |
| **identity**（身份） | auth.go · auth_google.go · google_validator.go · token.go · service_tokens.go · me_agents.go · agent_registry.go · admin.go | 2,386 |
| **platform**（平台） | area.go · review.go · deploy.go · publish.go · promote.go · evolve.go · smoke.go · cockpit.go · cockpit_diagnosis.go · webhook.go | 4,949 |
| **discussion**（议事厅） | discussion.go · discussion_service.go · discussion_attachment.go | 2,285 |
| **box**（重复实现） | box.go | 510 |

## 2. 期望的依赖方向

```
apps/*  →  platform  →  core
                 ↘   identity  ↗
integrations/*  →  （只通过 HTTP/MCP，不 import 内部）
```

- `core` **不得** import `platform` / `apps` / `discussion`
- `platform` 可以 import `core`、`identity`
- `identity` 可以 import `core`（取类型），`core` 只能通过接口反向调用 identity

## 3. 实际发现的越界（已人工核验）

| # | 越界 | 证据 | 判断 |
|---|---|---|---|
| 1 | **core → platform 类型泄漏** | `plugin.go:709` `TaskContract.MCPs []MCPBrief`；`plugin.go:777` 端口方法返回 `[]MCPBrief`；`MCPBrief` 定义在 `area.go:213` | 真问题。端口（`AreaFlowTrigger`/`AreaMCPProvider`）定义在内核，但签名引用了平台类型 |
| 2 | **session 归错簇** | `session.go` 消费 `GetSession` 接口，语义属于身份 | 应移到 identity |
| 3 | **core → platform 调用** | `plugin.go:2544` 调 `areaFlowTrigger.OnArtifactProduced` | 可接受（依赖倒置：端口在内核，实现由平台注入） |
| 4 | **box 重复实现** | `area.go` 有 5 处引用 `box.go` 的类型；`attestation.go` 也引用 | 应删除 `box.go`，改用 box-model 或内核定义接口 |

自动统计里还有一批高计数是**误报**，已排除：

- `plugin.go` 的 `Resolve` —— 注释里的动词
- `session.go` 的 `GetSession` —— 接口方法名
- `attestation.go` 的 `Summary` —— 结构体字段名
- `variance_integration.go` 的 `Rollback` —— 注释

结论：**边界比行数看起来健康**，真正的类型越界只有 `MCPBrief` 一处。

## 4. 目标结构

```
internal/
├─ core/                    ~5k 行
│  ├─ plugin.go             契约 / finish-node / 状态流转
│  ├─ gates/                结构门 + 命令门
│  ├─ contract.go           MCPBrief 等契约类型（从 area 迁入）
│  ├─ attestation.go
│  ├─ audit.go
│  └─ ports.go              AreaFlowTrigger / AreaMCPProvider
├─ identity/                ~2.6k 行（含 session）
├─ platform/                ~5.2k 行
│  ├─ area/ review/ deploy/ publish/ promote/ evolve/ smoke/ cockpit/
│  └─ variance/
├─ discussion/              ~2.3k 行（独立包）
└─ legacy/box/              删除；用 box-model 的 HTTP/MCP 接口替代
```

## 5. 迁移顺序（每步独立可回滚）

| 步 | 动作 | 风险 | 估时 |
|---|---|---|---|
| 1 | `session.go` → `internal/identity` | 低（纯移动 + import） | 0.5 天 |
| 2 | `MCPBrief` → `internal/core/contract.go`；`area.go` 改为引用 | 低 | 0.5 天 |
| 3 | `discussion*.go` → `internal/discussion` | 中（导出/未导出符号边界） | 1 天 |
| 4 | platform 文件 → `internal/platform/*` | 中（测试文件同步移动） | 1–2 天 |
| 5 | 删除 `box.go`，`area.go` 改用 box-model 客户端 | 中（要定接口） | 1 天 |

每步验收：`go build ./...` + `go test ./...`（CI 带 Postgres）。

## 6. 不做的事

- **不拆仓库**：目前只满足“独立部署”苗头，不满足“独立演进 / 独立团队”
- **不改行为**：这一轮只移动包、修类型归属，不动逻辑
- **不动 docs 结构**：5 层骨架已经稳定

## 7. 判断线

> 拆仓库需要同时满足：独立部署 + 独立演进 + 独立团队。
> 现在做的是“分目录”，不是“拆项目”。

做完 1–4 之后，`internal/service` 会从 28.8k 行降到约 12k 行（非测试），且依赖方向单向。
