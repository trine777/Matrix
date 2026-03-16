# POST-V1: 从"能跑"到"能用、能配、能接 agent"

> v1 核心引擎闭环完成 (M0-M7)。下一阶段不再推 milestone，转为产品化。

---

## 一、v1 收口

### 已交付

| 层 | 交付件 | 状态 |
|----|--------|------|
| 骨架 | Go 服务、四层路由、CI、健康检查 | 已交付 |
| 数据 | Postgres schema、sqlc、迁移、domain types | 已交付 |
| 引擎 | 三套状态机转换表 (T1-T13, R1-R20, S1-S10)、gate evaluation、path dispatch | 已交付 |
| Admin | 5 个注册端点 (skill/cell/node/workflow/room) | 已交付 |
| Plugin | 8 个端点、TaskContract、幂等、auth closure、blocked/resume | 已交付 |
| Review | 4 个端点、ACL、T8/T9/T10→T12/T11/T13 | 已交付 |
| Reaper | S5→S7→R18 掉线链、R19→T6 超时链、grace period 恢复 | 已交付 |
| 测试 | service-level E2E (4 chains)、HTTP E2E (4 tests)、invariant (11)、idempotency (12) | 已交付 |
| SDK | Python agent client (httpx, 7 methods) | 已交付 |

### 已知简化 (v1 scope cut)

| 简化项 | 说明 | 影响范围 |
|--------|------|---------|
| 单 Seat | `max_seats=1`，无并行执行 | Seat 调度 |
| Caller 指定 Room | 无 global room matching，caller 必须提 `room_definition_id` | 路由层 |
| Path dispatch 简化 | v1 取第一个 workflow path，`dispatch_rules` 和 `entry_xingji` 评分未实现 | 路由层 |
| Tools/Scripts 直接调用 | Matrix 不代理工具调用，Agent 自行调用 allowlist 中的工具 | Agent 层 |
| Communication 端点 | 7 个通信端点未实现（spec 保留） | Agent 协作 |
| Memory 集成 | `on_task_closed()` 存在但未连接 MCP memory 服务 | 知识留存 |
| SDK 无独立测试 | Python SDK 交付代码但无自动化测试文件 | SDK 质量 |
| HTTP E2E 不含 Postgres | HTTP 测试用 mock store，未跑真实数据库 | 测试深度 |

### 进入 v1.1

| 项 | 优先级 | 依赖 |
|----|--------|------|
| dispatch_rules + entry_xingji | P1 | Room 产品化 |
| 真实 Postgres E2E | P1 | 部署说明 |
| SDK test suite | P1 | 无 |
| Room authoring experience | P1 | Admin API 扩展 |
| Agent runtime 第一个岗位 | P2 | Room 产品化 + Agent 层 |
| 优雅停机 + reaper 生命周期 | P2 | 运营级能力 |
| 结构化日志 / metrics | P2 | 运营级能力 |
| Memory MCP 集成 | P3 | Agent 层 |
| 多 Seat 并行 | P3 | Seat 调度重构 |
| Global Room Matching | P3 | 意图路由设计 |

---

## 二、运营级能力

v1 core 可运行但不可运维。以下能力不改核心逻辑，但生产必需。

### 2.1 配置管理

当前 main.go 硬编码 DSN 和端口。需要：

- 环境变量 / config file 读取 (`DATABASE_URL`, `PORT`, `LOG_LEVEL`)
- Reaper interval 可配
- Seat policy 默认值可覆盖

### 2.2 优雅停机

当前 reaper 用 `context.Background()` 启动，主进程无 shutdown 钩子。需要：

- `signal.NotifyContext` 捕获 SIGTERM
- HTTP server `Shutdown(ctx)` + reaper cancel
- 等待 in-flight 请求完成

### 2.3 结构化日志 / Metrics

当前用 `log/slog`。需要：

- JSON 格式输出（生产环境）
- 关键路径 metrics：enter-room latency, finish-node result distribution, reaper sweep counts
- 可选 Prometheus endpoint

### 2.4 Migration / Boot 文档

- `db/migrations/` 已有 schema，但无 migration 工具集成说明
- 需要：goose/migrate 集成、seed data 脚本、boot checklist

### 2.5 最小部署说明

- Docker Compose (Go API + PostgreSQL)
- 环境变量说明
- 健康检查配置
- `make build` → 单 binary

---

## 三、Room 产品化

这是 v1.1 最值钱的方向：把 RoomDefinition 从"注册一个 JSON blob"变成"可设计、可调试、可演进的产品"。

### 3.1 Room 设计体验

当前 Admin API 接受原始 JSON，无校验反馈、无预览、无模拟。需要：

- Room definition schema 校验（不只是注册成功/失败）
- Room 结构预览：节点图、技能绑定、路径可视化
- Room 模拟运行：dry-run 不写状态，验证路径可达性

### 3.2 行技 (XingJi) 管理

v1 行技只在 TaskContract 里列出 allowlist，不参与路由。v1.1 需要：

- `dispatch_rules` 实现：基于行技评分的路径选择
- `entry_xingji` 评分：Agent 能力与 Room 需求的匹配度
- 行技版本管理：Cell 升级时行技配置如何迁移

### 3.3 意图路由

v1 caller 必须指定 `room_definition_id`。v1.1 可以开始：

- `intent_hint` + `path_hint` 的实际路由逻辑
- 基于 task_type + dispatch_rules 的 Room 推荐（不自动选择）
- Room 能力矩阵：哪些 Room 能处理哪些 task type

### 3.4 Room 版本与演进

当前 Room 注册后不可变。需要考虑：

- Room 版本管理（新版本 vs 热更新）
- 正在执行的 instance 如何处理 Room 变更
- Room 归档/废弃流程

---

## 四、Agent 层启动

核心引擎已交付，可以开始接 agent。

### 4.1 SeatProfile

Agent 能力声明，作为 enter-room 时的匹配依据：

- 支持的行技列表
- 模型能力等级
- 可用工具列表

### 4.2 PersonaConfig

岗位配置，定义 Agent 在 Room 中的行为模式：

- 角色定义 (Writer / Researcher / Editor / Reviewer)
- 行为约束（输出格式、交互模式、质量标准）
- 知识范围（允许引用的 context sources）

### 4.3 第一个岗位 Agent

建议从最简单的开始：

1. **Writer Agent**: 接受 production node 任务，输出结构化内容
2. 验证链路：enter-room → get-contract → submit-artifact → finish-node
3. 使用 Python SDK + PersonaConfig

### 4.4 Memory 装配

- Agent 的短期记忆：TaskContract 中的 context
- Agent 的长期记忆：连接 MCP memory 服务
- Room 级知识：Room 注册时绑定的 context sources

---

## 五、v1.1 路线

### 目标

不推翻 core，在现有引擎上补齐"能用"的最后一环。

### 工作包

| 包 | 内容 | 交付标准 |
|----|------|---------|
| OPS-1 | 配置管理 + 优雅停机 + 部署说明 | Docker Compose 可启动完整系统 |
| OPS-2 | 结构化日志 + migration 文档 | `make migrate && make run` 可从零启动 |
| ROOM-1 | dispatch_rules + entry_xingji 路径选择 | 多 workflow path Room 可正确分派 |
| ROOM-2 | Room definition schema 校验 + 错误反馈 | Admin API 注册返回结构化校验结果 |
| TEST-1 | Python SDK test suite | `pytest sdk/python/` 全绿 |
| TEST-2 | 真实 Postgres E2E | `MATRIX_TEST_DSN=... go test ./tests/` 含 HTTP + PG |
| AGENT-1 | SeatProfile + PersonaConfig 数据模型 | 可注册、可绑定到 Room |
| AGENT-2 | Writer Agent MVP | 用 SDK 完成一次完整链路 |

### 优先级排序

```
OPS-1 ──► OPS-2
               └──► TEST-2
ROOM-1 ──► ROOM-2
               └──► AGENT-1 ──► AGENT-2
TEST-1 (independent)
```

### 不做 (v2+)

- Global Room Matching（需要完整意图路由设计）
- 多 Seat 并行（需要 Seat 调度重构）
- Communication 端点（需要 Agent 协作协议）
- Script/Context Tool 代理（Agent 直接调用已足够）
- Room 热更新（需要版本管理设计）

---

## 行动项

如果立即启动，建议这个顺序：

1. **OPS-1**: 配置 + 优雅停机（1-2 天，纯工程）
2. **TEST-1**: SDK tests（1 天，独立）
3. **ROOM-1**: dispatch_rules（核心产品价值，需设计讨论）
4. **AGENT-1 + AGENT-2**: 第一个岗位 Agent（验证整个系统的端到端可用性）

> 核心判断：引擎已经够了。下一步的价值在 Room 和 Agent，不在 Core。
