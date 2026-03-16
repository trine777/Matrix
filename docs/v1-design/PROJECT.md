# Matrix v1 项目管理单

> 规范来源: `concept/{concept-model,contracts,api-rules,data-ownership}.md` + `engineering/*.md`
> 当前判断: v1 规范已基本冻结，可以进入开发。剩余工作以工程实现为主，不再继续做大规模设计重写。
> 开发起点: 当前仓库仅保留文档，无 v1 实现代码；demo 已归档至 `demo` 分支。

---

## 当前状态

| 项目项 | 状态 | 说明 |
|------|------|------|
| v1 规范冻结 | 已完成 | 主状态机、主链、持久化、Plugin API、Review API 已对齐 |
| 开发可启动性 | 已就绪 | 当前文档足以指导实现 |
| 代码实现 | 已完成 | M0-M7 已完成并通过验收，v1 核心闭环已落地 |
| 当前阶段 | 验收收口完成 | 进入后续优化与产品化阶段 |
| 核心技术栈 | 已确定 | Core=`Go + PostgreSQL`，Python 仅用于 agent/tooling |
| 当前风险 | 中 | HTTP 级链路覆盖仍可继续加深，Python SDK 仍缺独立自动化测试 |

## 项目经理结论

1. v1 已经过“继续讨论”阶段，进入“按规范实现”阶段。
2. 当前关键路径是 `M0 -> M1 -> M2 -> M3/M4 -> M5/M6 -> M7`。
3. 生产核心运行时采用 `Go + PostgreSQL`，不使用 Python + 文件系统作为 core 实现。
4. Python 保留在 `agent/`、SDK、测试工具和离线脚本侧，不进入治理核心。
5. `concept/system-engineering.md` 继续视为历史讨论稿，不作为实现依据。
6. 任何影响协议、状态机、持久化真相源的改动，必须先修改规范文档，再改代码。

## 开工门禁

- [x] 主状态机冻结
- [x] 主 API 协议冻结
- [x] 幂等规则统一为 caller-provided key
- [x] Agent 掉线恢复策略冻结
- [x] Auth Registry / Review ACL 真相源已定义
- [ ] 建立工程骨架
- [ ] 建立测试入口
- [ ] 建立数据模型和存储层

## 里程碑看板

| 里程碑 | 状态 | 说明 |
|------|------|------|
| P0 规范冻结 | 已完成 | 文档对齐完成，可进入开发 |
| M0 项目骨架 | 已完成 | 服务骨架、路由占位、CI、健康检查、基础测试已通过 |
| M1 数据模型 + 持久化 | 已完成 | 数据模型、迁移、sqlc、repository guard、事务测试已通过 |
| M2 状态机引擎 | 已完成 | 转换表、执行器、自动级联和引擎测试已通过 |
| M3 Admin API | 已完成 | handler / service / Postgres store / 主程序接线已完成 |
| M4 Plugin API | 已完成 | 8 个端点、TaskContract、幂等、blocked/resume/auth 闭环已通过验收 |
| M5 Review API | 已完成 | 4 个端点、Review ACL、幂等与状态迁移已通过验收 |
| M6 心跳 + 掉线恢复 | 已完成 | reaper、store、心跳恢复链与 blocked timeout 已通过验收 |
| M7 集成验证 + SDK | 已完成 | E2E、HTTP 集成、幂等测试、SDK 与不变量测试已通过验收 |

## 近期计划

### Sprint 1

- [ ] 建立 `go.mod`, `cmd/`, `internal/`, `tests/`
- [ ] 建立 HTTP 服务骨架、router、健康检查
- [ ] 落地数据库 schema、迁移和核心结构体
- [ ] 建立 repository 接口、事务边界和幂等存储

### Sprint 2

- [ ] 落地 Task / RoomInstance / Seat 转换表
- [ ] 落地 `apply_transition()` 和 ExecutionEventLog
- [ ] 完成 Admin 注册链路
- [ ] 完成 `request-plugin / enter-room / get-contract / submit-artifact / finish-node`

### Sprint 3

- [ ] 完成 Review API
- [ ] 完成 heartbeat / 掉线 / resume-instance 集成
- [ ] 跑通端到端链路和 Python agent SDK

---

## 架构概览

```text
Core:   Go 1.24+ / PostgreSQL 16+ / pgx + sqlc
Agent:  Python 3.12+ (agent runtime / SDK / tooling)
端口:   8000
部署:   单 Go 服务 + 单 PostgreSQL (v1)

API 四层:
  Pixel  — 公开只读 (健康检查、agent-kit)
  Admin  — 定义资产注册 + Room 管理
  Plugin — Agent 执行链路 (7 个公开端点 + 1 个 internal 端点)
  Review — 人工审核 (4 个端点)
```

---

## 里程碑与交付件

### M0: 项目骨架

**状态:** 已完成

**交付件:**
- [ ] 项目结构: `cmd/`, `internal/`, `pkg/`(可选), `tests/`, `go.mod`, CI lint/test
- [ ] HTTP 服务骨架 (`cmd/matrix-api/main.go`), 健康检查端点
- [ ] 四层 API router 注册 (`internal/api/http/{pixel,admin,plugin,review}.go`)
- [ ] 请求日志中间件

**验收标准:**
- `go run ./cmd/matrix-api` 启动无报错
- `GET /health` 返回 200
- 四个 router 挂载完成，未实现端点可返回 501

### M1: 数据模型 + 持久化

**状态:** 未开始

**交付件:**
- [ ] Go 结构体与 schema (`internal/domain/`, `internal/store/postgres/`)
  - 定义资产: `SkillSpec`, `CellSpec`, `NodeTemplate`, `WorkflowTemplate`, `RoomDefinition`, `Petal`
  - 运行实体: `Task`, `RoomInstance`, `Seat`, `Artifact`, `ReviewRecord`, `ExecutionEventLog`
  - 权限: `AuthRegistry`, `ReviewACL`
  - 运行时 DTO: `TaskContract`, `PathCandidates`, `GateResult`
- [ ] PostgreSQL 持久化层
  - 迁移目录: `db/migrations/`
  - 查询定义: `db/query/`
  - `sqlc` 生成访问层
  - 事务边界: Task / RoomInstance / Seat / Artifact / ReviewRecord / Idempotency
- [ ] 策略对象子字段
  - `seat_policy`: `max_seats`, `allow_takeover`, `ttl`, `grace_period`
  - `instance_policy`: `max_retries`, `max_revision_rounds`, `max_blocked_duration`, `human_review_required`
  - `review_policy`: `allowed_reviewers`

**验收标准:**
- persistence.md 中所有持久化实体有对应 Go struct / SQL schema
- W1 字段有 repository 层 immutability guard
- SO 字段仅允许 `null -> value`
- 所有状态迁移和幂等写入在事务内完成
- 策略默认值完整:
  - `max_seats=1`
  - `allow_takeover=true`
  - `ttl=300`
  - `grace_period=30`
  - `max_retries=3`
  - `max_revision_rounds=3`
  - `max_blocked_duration=3600`
  - `human_review_required=false`

**规范对照:** `engineering/persistence.md`

### M2: 状态机引擎

**状态:** 未开始

**交付件:**
- [ ] 三套状态机转换表 (`internal/engine/`)
  - Task: `T1-T13`
  - RoomInstance: `R1-R20`
  - Seat: `S1-S10`
- [ ] 转换执行器
  - `apply_transition(entity, transition_id)`
  - guard 校验失败时拒绝转换
  - 所有迁移写入 `ExecutionEventLog`
- [ ] 跨机协调
  - `S7 -> R18`
  - `R3 -> T5a/T5b`
  - `R5/R19/R20 -> T6`
  - `R3/R5/... -> S9`

**验收标准:**
- 转换表为代码常量
- 每条 guard 可独立测试
- 非法转换不改状态
- 终态无出边
- `T10 -> T12` rejected 瞬态无悬空
- `S7` 触发后自动完成 `R18`

**规范对照:** `engineering/state-machines.md`

### M3: Admin API — 定义资产注册

**状态:** 未开始

**交付件:**
- [ ] 注册端点 (`internal/api/http/admin.go`)
  - `POST /api/admin/register-skill`
  - `POST /api/admin/register-cell`
  - `POST /api/admin/register-node-template`
  - `POST /api/admin/register-workflow`
  - `POST /api/admin/register-room`
- [ ] 引用完整性校验
- [ ] Workflow 结构校验
- [ ] 注册 Room 时自动写入 Auth Registry / Review ACL

**验收标准:**
- 注册顺序错误返回 `422`
- 同 ID 重复注册返回 `409`
- Workflow `is_final` 非唯一或不在末位返回 `422`
- `human_review_required=true` 且无 `allowed_reviewers` 返回 `422`

**规范对照:** `concept/api-rules.md`, `engineering/persistence.md`

### M4: Plugin API — Agent 执行链路

**状态:** 未开始

**交付件:**
- [ ] 8 个端点 (`internal/api/http/plugin.go`)
  1. `POST /api/plugin/request-plugin`
  2. `POST /api/plugin/enter-room`
  3. `GET  /api/plugin/contract/{instance_id}`
  4. `POST /api/plugin/submit-artifact`
  5. `POST /api/plugin/finish-node`
  6. `POST /api/plugin/heartbeat`
  7. `POST /api/plugin/resume-instance`
  8. `POST /api/plugin/force-release-seat` (internal/admin)
- [ ] `TaskContract` 生成
- [ ] 幂等缓存与冲突判定

**验收标准:**
- 未认证 agent 调 `enter-room` 返回 `403`
- `enter-room` 正确创建 `RoomInstance` 和 `Seat`
- `submit-artifact` 节点不匹配返回 `422`
- `finish-node` 覆盖全部分支:
  - `next_node`
  - `pending_review`
  - `approved`
  - `retry`
  - `blocked`
  - `failed`
- `resume-instance`:
  - blocked + resumable=true -> 新 Seat + `R8`
  - soft failure -> `S8` 释放刚创建的 Seat，实例保持 blocked
  - hard failure -> `R20 + T6 + S9`
- `force-release-seat` 在运行中且无 `admin_override` 返回 `409`

**规范对照:** `engineering/plugin-api.md`, `engineering/main-chains.md`

### M5: Review API — 人工审核

**状态:** 未开始

**交付件:**
- [ ] 4 个端点 (`internal/api/http/review.go`)
  1. `GET  /api/review/status/{task_id}`
  2. `POST /api/review/submit`
  3. `POST /api/review/close`
  4. `POST /api/review/abandon`
- [ ] Review ACL 权限校验
- [ ] 审核幂等与冲突判定

**验收标准:**
- `review-status`: `created/accepted/assigned/in_progress` 返回 `409`
- `review-status`: `rejected` 不外显
- `review-submit approved` -> `T8`
- `review-submit rejected` -> `T10 -> T12`
- `review-submit force_select` -> `T9`
- `close-task` -> `T13`
- `abandon-task` -> `T11`，不回写已 completed 的 `RoomInstance`
- reviewer 不在 Review ACL 中返回 `403`

**规范对照:** `engineering/review-api.md`

### M6: Seat 心跳 + Agent 掉线恢复

**状态:** 未开始

**交付件:**
- [ ] 心跳与 reaper (`internal/worker/heartbeat.go`, `internal/worker/reaper.go`)
- [ ] `S5 -> S7 -> R18` 掉线链
- [ ] `R19` blocked 超时
- [ ] `S6` grace period 恢复

**验收标准:**
- 停止心跳后 Seat 进入 `heartbeat_lost`
- 宽限期过后 Seat `released`，RoomInstance `blocked`
- Task 保持 `in_progress`
- grace period 内心跳恢复后继续执行
- blocked 超时后 `R19 -> T6`

**规范对照:** `engineering/state-machines.md`

### M7: 集成验证 + SDK

**状态:** 未开始

**交付件:**
- [ ] 端到端测试
- [ ] Python agent SDK (`sdk/python/` 或 `matrix_client.py`)
- [ ] 不变量测试

**验收标准:**
- 正常链、重试链、驳回链、掉线恢复链全部跑通
- 所有 caller-provided 幂等键满足:
  - repeat (`same key + same body`) = 返回缓存
  - conflict (`same key + different body`) = `422`
- `make test` 可一键跑完

**规范对照:** `concept/contracts.md`, `concept/api-rules.md`

---

## 里程碑依赖关系

```text
M0
 └─► M1
      └─► M2
           ├─► M3
           │    └─► M4 ──► M6
           │         └─► M5
           └────────────────► M7
```

## 交付清单

### 源码文件

| 文件 | 里程碑 | 职责 |
|------|--------|------|
| `cmd/matrix-api/main.go` | M0 | 服务入口 |
| `internal/api/http/pixel.go` | M0 | 健康检查、只读入口 |
| `internal/api/http/admin.go` | M3 | 定义资产注册 |
| `internal/api/http/plugin.go` | M4 | Agent 执行协议 |
| `internal/api/http/review.go` | M5 | 审核协议 |
| `internal/domain/` | M1 | 核心实体与 DTO |
| `internal/store/postgres/` | M1 | PostgreSQL repository |
| `internal/engine/` | M2 | 转换表、引擎、TaskContract |
| `internal/worker/heartbeat.go` | M6 | TTL、宽限期、掉线恢复 |
| `db/migrations/` | M1 | 数据库迁移 |
| `db/query/` | M1 | `sqlc` 查询定义 |
| `sdk/python/` 或 `matrix_client.py` | M7 | Python agent SDK |

### 测试文件

| 文件 | 覆盖范围 |
|------|---------|
| `tests/test_models.py` | W1/SO、策略默认值 |
| `tests/test_store.py` | 原子写入、恢复、自检 |
| `tests/test_engine.py` | 43 条转换、guard、级联 |
| `tests/test_admin.py` | 注册链路、引用完整性 |
| `tests/test_plugin.py` | Plugin 8 端点、幂等、恢复 |
| `tests/test_review.py` | Review 4 端点、ACL、分流 |
| `tests/test_heartbeat.py` | TTL、宽限期、掉线恢复 |
| `tests/test_e2e.py` | 全链路 |
| `tests/test_invariants.py` | 不变量 |

### 规范文件

| 文件 | 实现对照 |
|------|---------|
| `engineering/state-machines.md` | M2 |
| `engineering/persistence.md` | M1 |
| `engineering/plugin-api.md` | M4 |
| `engineering/review-api.md` | M5 |
| `engineering/main-chains.md` | M4/M5/M6 |
| `concept/contracts.md` | 不变量 |
| `concept/api-rules.md` | 并发 / 幂等 / 权限 |

---

## 范围控制

- v1 不做 `Global Room Matching`
- v1 不做多 Seat 并行执行，`max_seats` 默认并要求为 `1`
- v1 不引入新的主状态或主协议
- `concept/system-engineering.md` 仅保留为历史讨论记录

## 风险与跟踪

| 风险 | 等级 | 当前处理 |
|------|------|---------|
| 还没有工程骨架，计划暂未落地 | 高 | 先执行 M0 |
| M1 偏离 `persistence.md` 会导致后续 API 全部返工 | 高 | M1 完成前不进入 M3/M4 |
| 状态机若不常量化，调试成本会失控 | 中 | M2 先写转换表测试 |
| 若继续按 Python core 思维实现，会与生产目标冲突 | 中 | 项目统一按 Go core / Python agent 执行 |
| 低优先级术语漂移导致 SDK 命名不一致 | 低 | 实现时统一按 engineering 文档命名 |

## 进度更新规则

- 每完成一个里程碑，必须回写本文件中的“状态”与完成日期
- 每出现阻塞项，必须记录到“风险与跟踪”
- 不允许跳过 M1/M2 直接写接口业务逻辑
- 如需改变协议、状态机、真相源，必须先改规范文档再开发
