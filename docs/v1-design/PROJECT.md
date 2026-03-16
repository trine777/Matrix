# Matrix v1 开发项目管理单

> 规范来源: `concept/*.md` + `engineering/*.md` (11-round cross-doc alignment, 已冻结)
> 开发起点: 无遗留代码 (demo 已归档至 `demo` 分支)

---

## 架构概览

```
技术栈: Python 3.12+ / FastAPI / 文件系统持久化 (v1)
端口:   8000
部署:   单进程 (v1)

API 四层:
  Pixel  — 公开只读 (健康检查、agent-kit)
  Admin  — 定义资产注册 + Room 管理
  Plugin — Agent 执行链路 (7 端点 + 1 internal)
  Review — 人工审核 (4 端点)
```

---

## 里程碑与交付件

### M0: 项目骨架

**交付件:**
- [ ] 项目结构: `src/`, `tests/`, `pyproject.toml`, CI lint/test
- [ ] FastAPI app 骨架 (`src/app.py`), 健康检查端点
- [ ] 四层 API router 注册 (`src/api/{pixel,admin,plugin,review}.py`)
- [ ] 请求日志中间件

**验收标准:**
- `uvicorn src.app:app` 启动无报错
- `GET /health` 返回 200
- 四个 router 挂载, 空端点返回 501

---

### M1: 数据模型 + 持久化

**交付件:**
- [ ] Pydantic 模型 (`src/models.py`):
  - 定义资产: SkillSpec, CellSpec, NodeTemplate, WorkflowTemplate, RoomDefinition, Petal
  - 运行实体: Task, RoomInstance, Seat, Artifact, ReviewRecord, ExecutionEventLog
  - Auth: AgentCredential, ReviewACL
  - 运行时 (不持久化): TaskContract, PathCandidates, GateResult
- [ ] 持久化层 (`src/store.py`):
  - 四层目录结构: `data/{global,rooms,tasks,sessions}/`
  - 原子写入 (.tmp → .bak → os.replace)
  - `.bak` 回退, `heal()` 启动自检
- [ ] 策略对象子字段:
  - `seat_policy`: max_seats, allow_takeover, ttl, grace_period
  - `instance_policy`: max_retries, max_revision_rounds, max_blocked_duration, human_review_required
  - `review_policy`: allowed_reviewers

**验收标准:**
- 所有 persistence.md §0-§10 实体有对应 Pydantic model
- W1 (write-once) 字段有 immutability guard (赋值后拒绝修改)
- SO (set-once) 字段: null → value 允许, value → different_value 拒绝
- `store.save()` + kill -9 + `store.heal()` → 数据可恢复
- 策略对象子字段有默认值: max_seats=1, allow_takeover=true, ttl=300, grace_period=30, max_retries=3, max_revision_rounds=3, max_blocked_duration=3600, human_review_required=false

**规范对照:** persistence.md §0-§14

---

### M2: 状态机引擎

**交付件:**
- [ ] 三套状态机转换表 (`src/engine.py`):
  - Task: T1-T13 (13 transitions, 9 states)
  - RoomInstance: R1-R20 (20 transitions, 7 states)
  - Seat: S1-S10 (10 transitions, 6 states)
- [ ] 转换执行器:
  - `apply_transition(entity, transition_id)` → guard 校验 → side_effect 执行 → 新状态
  - guard 失败 → 拒绝转换 (不改状态)
  - 所有转换写入 ExecutionEventLog (append-only)
- [ ] 跨机协调 (`engine.py` 内):
  - Seat→RoomInstance: S7→R18 (running/retrying→blocked)
  - RoomInstance→Task: R3→T5a/T5b, R5/R19/R20→T6
  - RoomInstance→Seat: R3/R5→S9
  - Task→RoomInstance: T12→(Agent 重新 enter-room)

**验收标准:**
- 转换表是代码常量 (dict/frozen), 运行时不可修改
- 每条转换的 guard 条件可独立测试
- 非法转换 (未定义的 from→trigger) 抛异常, 不改状态
- 终态 (closed/failed) 无出边, 测试确认
- 跨机级联: S7 触发后 → R18 自动执行 → RoomInstance 变 blocked (集成测试)
- rejected 瞬态: T10 后立即 T12 → accepted (无悬空)

**规范对照:** state-machines.md 全文

---

### M3: Admin API — 定义资产注册

**交付件:**
- [ ] 注册端点 (`src/api/admin.py`):
  - `POST /api/admin/register-skill`
  - `POST /api/admin/register-cell`
  - `POST /api/admin/register-node-template`
  - `POST /api/admin/register-workflow`
  - `POST /api/admin/register-room`
- [ ] 引用完整性校验:
  - Cell → 已注册 SkillSpec
  - NodeTemplate → 已注册 CellSpec (main_cell_id)
  - Workflow → 已注册 NodeTemplate
  - RoomDefinition → 已注册 Workflow
- [ ] Workflow 结构校验:
  - positions 连续
  - 恰好 1 个 is_final=true 且在末位
- [ ] Room 注册时:
  - 写入 Auth Registry (AgentCredential)
  - human_review_required=true 时必须提供 review_policy.allowed_reviewers → 写入 Review ACL
  - human_review_required=false 时 review_policy 可缺失
- [ ] 版本化不可变: xxx_key + xxx_id, version, status, supersedes_id

**验收标准:**
- 注册顺序: skill → cell → node_template → workflow → room (反序 → 422)
- 同 ID 重复注册 → 409
- Cell 引用不存在的 skill_spec_id → 404
- Workflow 有 0 个或 2 个 is_final → 422
- Room 注册后 Auth Registry 有对应记录
- human_review_required=true 但无 allowed_reviewers → 422

**规范对照:** api-rules.md §注册顺序, persistence.md §1/§8/§9/§10

---

### M4: Plugin API — Agent 执行链路

**交付件:**
- [ ] 8 个端点 (`src/api/plugin.py`):
  1. `POST /api/plugin/request-plugin` — Agent 身份认证
  2. `POST /api/plugin/enter-room` — 入房 + 路径选择 + 创建 RoomInstance
  3. `GET  /api/plugin/contract/{instance_id}` — 获取 TaskContract
  4. `POST /api/plugin/submit-artifact` — 提交节点产出
  5. `POST /api/plugin/finish-node` — 完成当前节点
  6. `POST /api/plugin/heartbeat` — Seat 心跳续约
  7. `POST /api/plugin/resume-instance` — 恢复 blocked 实例
  8. `POST /api/plugin/force-release-seat` — 强制释放座位 (internal/admin)
- [ ] 幂等性:
  - enter_room_request_id, submit_request_id, finish_request_id, resume_request_id (caller-provided, required)
  - repeat (same key + same body) = 返回缓存
  - conflict (same key + different body) = 422
  - 缓存过期: 24h
- [ ] TaskContract 生成 (`src/engine.py`):
  - 合并 CellSpec + NodeTemplate + RoomInstance 运行态
  - 包含: current_node, cell, input, constraints, runtime
- [ ] 协议顺序: request-plugin → enter-room → {contract → submit → finish}* → review

**验收标准:**
- 未 verified agent 调 enter-room → 403
- enter-room 正确创建 RoomInstance (status=created→running) + Seat (idle→reserved→occupied)
- submit-artifact 的 node_id ≠ current_node → 422
- finish-node 四分支穷举测试:
  - gate_passed + !is_final → next_node (R2)
  - gate_passed + is_final + human_review_required → pending_review (T5a)
  - gate_passed + is_final + !human_review_required → approved (T5b, auto ReviewRecord)
  - gate_failed + retry < max → retry (R4→R10)
  - gate_failed + retry ≥ max → failed (R5→T6)
- heartbeat lease_generation 不匹配 → 422
- resume-instance: blocked + resumable=true → 新 Seat + R8
- resume-instance soft failure → S8 释放新 Seat, 保持 blocked
- resume-instance hard failure → R20 + T6 + S9
- force-release-seat: instance running + no admin_override → 409

**规范对照:** plugin-api.md 全文, main-chains.md Chain A/B/C/E

---

### M5: Review API — 人工审核

**交付件:**
- [ ] 4 个端点 (`src/api/review.py`):
  1. `GET  /api/review/status/{task_id}` — 审核状态查询
  2. `POST /api/review/submit` — 提交审核决策
  3. `POST /api/review/close` — 关闭已通过任务
  4. `POST /api/review/abandon` — 废弃任务
- [ ] 权限校验:
  - reviewer_id 在 Review ACL 中有 active 记录 → 403 通过
- [ ] 幂等性:
  - review_request_id, close_request_id (caller-provided, required)
  - 通用冲突规则: same key + different body = 422

**验收标准:**
- review-status: Task 在 created/accepted/assigned/in_progress → 409
- review-status: rejected 不在可查询列表 (瞬态, 外部不可观测)
- review-submit approved → T8, 创建 ReviewRecord
- review-submit rejected + revision < max → T10→T12 (rejected→accepted)
- review-submit force_select + revision ≥ max → T9, select artifact
- close-task: approved + ReviewRecord 存在 → T13 (closed)
- close-task: ReviewRecord 不存在 → 422
- abandon-task: 正确级联释放 (T7→RoomInstance→Seat)
- reviewer_id 不在 Review ACL → 403

**规范对照:** review-api.md 全文, main-chains.md Chain D

---

### M6: Seat 心跳 + Agent 掉线恢复

**交付件:**
- [ ] 心跳管理器 (`src/heartbeat.py`):
  - TTL 计时 (默认 300s)
  - heartbeat_lost 宽限期 (默认 30s)
  - 后台检查: 超时 → S5, 宽限期过期 → S7
- [ ] Agent 掉线链:
  - S5 (occupied→heartbeat_lost) → S7 (heartbeat_lost→released) → R18 (running/retrying→blocked)
  - blocked_reason=agent_lost, resumable=true
- [ ] blocked 超时:
  - 后台检查: blocked_duration ≥ max_blocked_duration → R19→T6
- [ ] 恢复 (resume-instance 已在 M4 实现, 此处为集成):
  - S6: grace_period 内 heartbeat 到达 → 恢复 occupied
  - resume-instance: 新 Seat + context_fetch → R8 (blocked→running)

**验收标准:**
- Agent 停止心跳 → TTL 后 Seat 变 heartbeat_lost → grace_period 后 released
- Seat released 后 RoomInstance 自动变 blocked (R18)
- Task 保持 in_progress (不直接 fail)
- grace_period 内恢复心跳 → Seat 恢复 occupied, 继续执行
- blocked 超过 max_blocked_duration → RoomInstance failed + Task failed
- 全链路时序测试: 正常执行 → 断连 → 恢复 → 继续完成

**规范对照:** state-machines.md §3 + §Agent掉线恢复策略

---

### M7: 集成验证 + SDK

**交付件:**
- [ ] 端到端测试 (`tests/test_e2e.py`):
  - 正常链路: register → create-task → enter-room → submit → finish → review → close
  - 重试链路: finish-node gate_failed → retry → 最终通过
  - 审核驳回: reject → re-enter-room (revision++) → 再次完成 → approve → close
  - Agent 掉线: 执行中断 → blocked → resume-instance → 继续完成
  - 幂等重放: 同 key 同 body → 缓存结果; 同 key 不同 body → 422
  - 终态不可逆: closed/failed task 无法再转换
- [ ] 客户端 SDK (`matrix_client.py`):
  - AdminClient: 注册全链路
  - AgentClient: request-plugin → enter-room → {contract → submit → finish}* 循环
  - ReviewClient: status → submit → close
  - 内置幂等键生成 (UUID)
- [ ] 不变量验证脚本 (`tests/test_invariants.py`):
  - 转换表冻结 (代码常量, 不可修改)
  - 终态无出边
  - 单 final per workflow
  - retry/revision 有界
  - 座位排他 (一个 Seat 同时至多一个 Agent)
  - 制品单调 (artifact_revision 只增不减)

**验收标准:**
- 端到端测试全部通过 (4 条正常链路 + 2 条异常链路)
- SDK 可独立使用 (无需手动构造 HTTP 请求)
- 不变量测试覆盖 persistence.md §13 所有条目
- `make test` 一条命令跑完所有测试

**规范对照:** contracts.md §不变量, api-rules.md §幂等性规则

---

## 里程碑依赖关系

```
M0 (骨架)
 └─► M1 (数据模型)
      └─► M2 (状态机)
           ├─► M3 (Admin API)
           │    └─► M4 (Plugin API) ──► M6 (心跳/掉线)
           │         └─► M5 (Review API)
           └────────────────────────────────────► M7 (集成)
```

---

## 交付清单 (Checklist)

### 源码文件

| 文件 | 里程碑 | 职责 |
|------|--------|------|
| `src/app.py` | M0 | FastAPI 入口, 中间件, router 挂载 |
| `src/models.py` | M1 | 全部 Pydantic 模型 |
| `src/store.py` | M1 | 四层目录持久化, 原子写入 |
| `src/engine.py` | M2 | 转换表, apply_transition, TaskContract 生成 |
| `src/api/pixel.py` | M0 | 健康检查, agent-kit |
| `src/api/admin.py` | M3 | 定义资产注册, 引用完整性 |
| `src/api/plugin.py` | M4 | 8 个 Agent 执行端点 |
| `src/api/review.py` | M5 | 4 个审核端点 |
| `src/heartbeat.py` | M6 | TTL 管理, 掉线检测, blocked 超时 |
| `matrix_client.py` | M7 | 客户端 SDK (Admin + Agent + Reviewer) |

### 测试文件

| 文件 | 覆盖范围 |
|------|---------|
| `tests/test_models.py` | W1/SO 不可变性, 策略默认值 |
| `tests/test_engine.py` | 43 条转换 (T13 + R20 + S10), guard/side_effect |
| `tests/test_store.py` | 原子写入, crash recovery, heal() |
| `tests/test_admin.py` | 注册链路, 引用完整性, 版本化 |
| `tests/test_plugin.py` | 8 端点, 幂等性, 协议顺序 |
| `tests/test_review.py` | 4 端点, ACL, 审核分流 |
| `tests/test_heartbeat.py` | TTL, 宽限期, 掉线→恢复 |
| `tests/test_e2e.py` | 6 条端到端链路 |
| `tests/test_invariants.py` | 全部结构不变量 |

### 规范文件 (已冻结, 实现期间只读)

| 文件 | 实现对照 |
|------|---------|
| `engineering/state-machines.md` | M2 转换表 |
| `engineering/plugin-api.md` | M4 端点 schema |
| `engineering/review-api.md` | M5 端点 schema |
| `engineering/main-chains.md` | M4/M5 伪代码 |
| `engineering/persistence.md` | M1 数据模型 |
| `concept/contracts.md` | M7 不变量 |
| `concept/api-rules.md` | M4/M5 幂等/并发 |

---

## 验收标准汇总

### 功能验收

| 编号 | 验收项 | 规范来源 | 里程碑 |
|------|--------|---------|--------|
| A1 | 定义资产注册链路: skill → cell → node_template → workflow → room | api-rules.md §注册顺序 | M3 |
| A2 | Agent 完整执行链路: request-plugin → enter-room → {contract → submit → finish}* | plugin-api.md §协议顺序 | M4 |
| A3 | 审核完整链路: status → submit → close | review-api.md | M5 |
| A4 | 审核驳回→重试: reject → accepted → re-enter-room (revision++) → 再次完成 | state-machines.md T10→T12 | M5+M7 |
| A5 | Agent 掉线→恢复: disconnect → blocked → resume-instance → 继续 | state-machines.md §掉线恢复 | M6 |
| A6 | 自动通过: human_review_required=false → T5b → approved (auto ReviewRecord) | state-machines.md T5b | M4 |

### 状态机验收

| 编号 | 验收项 | 数量 |
|------|--------|------|
| S1 | Task 转换全覆盖 | 13 (T1-T13) |
| S2 | RoomInstance 转换全覆盖 | 20 (R1-R20) |
| S3 | Seat 转换全覆盖 | 10 (S1-S10) |
| S4 | 跨机级联正确 (S→R, R→T, R→S) | 8 条级联规则 |
| S5 | 终态无出边 | closed, failed (Task); archived (RoomInstance); recycled (Seat) |
| S6 | 每个非终态有出边 | 全部检查 |

### 幂等验收

| 编号 | 端点 | 幂等键 | 测试 |
|------|------|--------|------|
| I1 | create-task | idempotency_key | repeat=缓存, conflict=422 |
| I2 | enter-room | enter_room_request_id | repeat=缓存, conflict=422 |
| I3 | submit-artifact | submit_request_id | repeat=缓存, conflict=422 |
| I4 | finish-node | finish_request_id | repeat=缓存, conflict=422 |
| I5 | resume-instance | resume_request_id | repeat=缓存, conflict=422 |
| I6 | review-submit | review_request_id | repeat=缓存, conflict=422 |
| I7 | close-task | close_request_id | repeat=缓存, conflict=422 |

### 不变量验收

| 编号 | 不变量 | 规范来源 |
|------|--------|---------|
| V1 | 转换表是代码常量, 运行时不可修改 | contracts.md §结构不变量 |
| V2 | W1 字段创建后不可变 | persistence.md §13 |
| V3 | SO 字段 set-once | persistence.md §13 |
| V4 | retry_count ≤ max_retries | contracts.md §终止不变量 |
| V5 | revision ≤ max_revision_rounds | contracts.md §终止不变量 |
| V6 | artifact_revision 只增不减 | contracts.md §访问不变量 |
| V7 | 座位排他 (一个 Seat 至多一个 Agent) | contracts.md §访问不变量 |
| V8 | Auth Registry 是 Agent 认证真相源 | persistence.md §9/§14 |
| V9 | Review ACL 是 Reviewer 权限真相源 | persistence.md §10/§14 |
| V10 | human_review_required 是 T5a/T5b 唯一分流依据 | concept-model.md §4.3 |
