# Execution Contract Gap: 陌生 Agent 无法端到端执行任务

Version: `v0.4.3`
Date: `2026-03-17`
Status: `Open`
Owner: `Matrix post-v1`
Retro: `../../retro/001-incomplete-requirement-scoping.md`

---

## 0. 完整调用链走查

按 `retro/001` 要求，先列出端到端调用链，逐个标注状态：

| # | 步骤 | API | 状态 | 问题 |
|---|------|-----|------|------|
| 1 | 创建任务 | `POST /api/admin/create-task` | **缺失** | sqlc 有 CreateTask 查询，无 service 方法、无 HTTP 端点 |
| 2 | 接受任务 | `POST /api/admin/accept-task` | **缺失** | 状态机 T1 (`created→accepted`) 已定义，但无 service/HTTP 触发入口 |
| 3 | Agent 认证 | `POST /api/plugin/request-plugin` | 已有 | — |
| 4 | Agent 进房 | `POST /api/plugin/enter-room` | 已有 | enter-room 要求 task.status ∈ {accepted, assigned} |
| 5 | 获取合约 | `GET /api/plugin/get-contract` | **已修(PR#6)** | contract 已嵌入 skill 可执行定义 |
| 6 | 提交产出 | `POST /api/plugin/submit-artifact` | 已有 | — |
| 7 | 完成节点 | `POST /api/plugin/finish-node` | 已有 | — |

**缺失环节：步骤 1 + 步骤 2。** 没有它们，agent 拿不到合法的 task_id 去 enter-room。

### 任务状态机（已实现，缺触发入口）

```
created ──T1:accept_task──→ accepted ──T3:assign_agent──→ assigned ──T4:enter_room──→ in_progress
  │                                                          ↑
  T2:reject_task→failed                              (enter-room 内部触发 T3+T4)
```

- T1 guard: `task_type ∈ room.accepted_task_types`
- T3 guard: `agent_verified == true`
- T4 guard: `instance_created == true`

`enter-room` 内部已处理 T3→T4 转移。但 T1（`created→accepted`）需要在 enter-room 之前独立完成。

## 1. 问题定义

这是一个**系统设计缺陷**，包含两个层面：

### 1A. 任务创建与接受端点缺失（本次新增）

DB 层和状态机已就绪，但 service 层和 HTTP 层缺失：

| 已有 | 缺失 |
|------|------|
| `tasks` 表 + sqlc `CreateTask` 查询 | `PluginService.CreateTask()` 或 `AdminService.CreateTask()` |
| Task 状态机 T1-T13（`engine/task.go`） | `AcceptTask` service 方法 |
| `EnterRoom` 检查 `task.status == accepted` | `POST /api/admin/create-task` HTTP 端点 |
| smoke test 直接写 DB 绕过 | `POST /api/admin/accept-task` HTTP 端点 |

**相当于有了会议室和议程表，但没有开会的入口。**

### 1B. Contract 缺 skill 可执行定义（已修复 PR#6）

`TaskContractCell.SkillRefs` 只有 skill ID，不含 skeleton/expression/constraints。

**已修复**：`buildContract()` 现在嵌入完整 skill 定义，`TaskContractCell.Skills[]` 与 `SkillRefs` 顺序一致。

## 2. 影响范围

| 场景 | 是否受影响 | 原因 |
|------|-----------|------|
| 外部管理员创建任务 | **是 (1A)** | 无 create-task 端点 |
| 任何 agent 通过 enter-room 执行任务 | **是 (1A)** | 无法产生合法 task_id |
| smoke test 验证 release | 否 | `CreateSmokeTask` 直接写 DB 绕过 |
| contract 缺 skill 内容 | **否 (已修)** | PR#6 已修复 |

## 3. 修复方案

### 3.1 CreateTask service 方法

**归属**: `AdminService`（任务创建是管理侧操作，不是 agent 侧）

```go
type CreateTaskReq struct {
    TaskID           string          `json:"task_id"`
    TaskType         string          `json:"task_type"`
    RequesterID      string          `json:"requester_id"`
    IdempotencyKey   string          `json:"idempotency_key"`
    IntentHint       string          `json:"intent_hint,omitempty"`
    InputPayload     json.RawMessage `json:"input_payload"`
    RequestedRoomKey string          `json:"requested_room_key,omitempty"`
}

type CreateTaskResp struct {
    TaskID string `json:"task_id"`
    Status string `json:"status"` // "created"
}
```

逻辑：
1. 校验必填字段：`task_id`, `task_type`, `requester_id`, `idempotency_key`, `input_payload`
2. 幂等检查（`idempotency_key`）
3. 调 store.CreateTask，初始状态 `created`
4. 返回 task_id + status

### 3.2 AcceptTask service 方法

**归属**: `AdminService`（房间管理员接受任务，不是 agent 操作）

```go
type AcceptTaskReq struct {
    TaskID           string `json:"task_id"`
    RoomDefinitionID string `json:"room_definition_id"`
}

type AcceptTaskResp struct {
    TaskID string `json:"task_id"`
    Status string `json:"status"` // "accepted"
}
```

逻辑：
1. 加载 task，校验 `task.status == "created"`
2. 加载 room，校验 `task.task_type ∈ room.accepted_task_types`（T1 guard）
3. 执行状态机转移 T1：`created → accepted`
4. 设置 `task.matched_room_definition_id = req.RoomDefinitionID`
5. 返回 task_id + status

### 3.3 HTTP 端点

```
POST /api/admin/create-task    → AdminHandler.createTask
POST /api/admin/accept-task    → AdminHandler.acceptTask
```

### 3.4 Store 接口扩展

`AdminStore` 新增：

```go
CreateTask(ctx context.Context, req CreateTaskReq) error
AcceptTask(ctx context.Context, taskID, roomDefinitionID string) error
```

`AcceptTask` 实现需在一个事务中：
1. `UpdateTaskStatus(task_id, "accepted")`
2. 设置 `matched_room_definition_id`

### 3.5 Contract 嵌入 skill 定义（已完成 PR#6）

已实现，此处保留记录：

- `PluginStore` 新增 `GetSkillSpec`
- `TaskContractCell` 新增 `Skills []TaskContractSkill`
- `buildContract()` 加载 skill 后嵌入 contract
- closure validation 在 publish 和 evolve 两条路径统一校验 expression 可执行性

### 3.6 Agent 执行协议

Agent 收到 contract 后的执行协议：

```
1. 读 cell.skills[]，按数组顺序执行
2. 对每个 skill:
   a. 读 skill.expression.type → "llm_call" | "python_func"
   b. llm_call: 用 expression.prompt.system/user 模板 + input 数据渲染 prompt，
      按 expression.temperature / expression.max_tokens 调 LLM
   c. python_func: 执行 expression.module.function
   d. 产出匹配 skill.skeleton.output 的结果
3. 所有 skill 完成后，组装为 node artifact
4. 调 submit-artifact 提交
5. 调 finish-node → 系统返回下一个 node 的 contract 或完成信号
```

### 3.7 Release asset closure validation（已完成 PR#6）

已实现，此处保留记录：

- `isExecutableExpression()` 共享校验：expression 须为含 `type` 字段的 JSON object
- publish 路径：`StagedPublish()` 在 staged 前执行 `validateClosure()`
- evolve 路径：`activationCheck()` 使用 `GetSkillSpec` + `isExecutableExpression()`
- 两条路径统一语义：skill 不存在或 expression 不可执行 → release 标记 failed

## 4. 验收用例

### 用例 0: 端到端调用链（新增，对应 retro/001 检查项）

```
create-task → accept-task → request-plugin → enter-room → get-contract
→ submit-artifact → finish-node → (loop) → complete
```

Hard Checks:
- [ ] `POST /api/admin/create-task` 返回 201，task.status == "created"
- [ ] `POST /api/admin/accept-task` 返回 200，task.status == "accepted"
- [ ] `POST /api/plugin/request-plugin` 返回 200，verified == true
- [ ] `POST /api/plugin/enter-room` 返回 200，含 contract
- [ ] contract.cell.skills 非空，每个 skill 含 expression.type
- [ ] `POST /api/plugin/submit-artifact` 返回 200
- [ ] `POST /api/plugin/finish-node` 返回 next_node 或 approved/pending_review
- [ ] 全链路无需 agent 有任何先验知识（仅需 agent_id、credentials、task_id）

### 用例 1: CreateTask 校验

Hard Checks:
- [ ] 缺 task_type → 422
- [ ] 缺 input_payload → 422
- [ ] 重复 idempotency_key + 相同 body → 幂等返回原结果
- [ ] 重复 idempotency_key + 不同 body → 409

### 用例 2: AcceptTask 校验

Hard Checks:
- [ ] task.status != "created" → 409 conflict
- [ ] task_type 不在 room.accepted_task_types → 422
- [ ] 成功后 task.matched_room_definition_id == 请求中的 room_definition_id
- [ ] accept 后 enter-room 可正常执行

### 用例 3: Contract 含 skill 可执行定义（已通过 PR#6）

Hard Checks:
- [x] `contract.cell.skills` 数组非空，长度 == `len(contract.cell.skill_refs)`
- [x] 每个 skill 含 `skeleton`（input + output schema 非空）
- [x] 每个 skill 含 `expression`（type 字段存在）
- [x] 对 `expression.type == "llm_call"` 的 skill：prompt 非空

### 用例 4: Release asset closure validation（已通过 PR#6）

Hard Checks:
- [x] 完整闭包 → release 标记 staged
- [x] skill 缺失 → release 标记 failed + 缺失清单
- [x] expression 为 null → release 标记 failed
- [x] expression 为 {} (无 type) → release 标记 failed
- [x] evolve 路径同等校验

### 用例 5: Article Path v2 全链路

前提：v2 path 已通过 micro-release/evolve 生效。

```
create-task(topic, locale, path_hint="article_path_v2")
→ accept-task(task_id, room_definition_id)
→ enter-room → contract for node-keyword-research
→ agent executes → submit-artifact → finish-node
→ contract for node-data-evidence (含 upstream_artifacts)
→ ... → node-deliver → finish
```

Hard Checks:
- [ ] node-data-evidence artifact: `citation_map.sources[].url` 全部匹配 `^https://`
- [ ] node-article-write-v2 artifact: body 含 ≥5 处行内引用
- [ ] node-deliver artifact: `primary_output` 非空

## 5. 实现状态

| 交付件 | 状态 | PR |
|--------|------|----|
| A: Contract 嵌入 skill 定义 | **已完成** | #6 |
| B: Closure validation gate | **已完成** | #6 |
| C: Evolve 路径对齐 | **已完成** | #6 |
| D: CreateTask + AcceptTask 端点 | **待实现** | — |

## 6. 不在范围内

- Agent 动态注册与发现协议（v1 决策：caller specifies room）
- Skill 执行运行时的具体实现（agent 侧，不是 Matrix 侧）
- v2 workflow/room 资产的创建（属于 micro-release/evolve）
- Task 调度与推送通知（v1 为 pull 模型，agent 主动进房）

## 7. 引用

- `internal/service/plugin.go:595` — `EnterRoom()` 要求 task.status ∈ {accepted, assigned}
- `internal/engine/task.go:27` — T1: created → accepted (guard: task_type ∈ accepted_task_types)
- `internal/store/postgres/tasks.sql.go:15` — sqlc CreateTask 查询（已有）
- `internal/service/plugin.go:1418` — `buildContract()` skill 加载（PR#6 已修）
- `docs/retro/001-incomplete-requirement-scoping.md` — 本次返工原因
