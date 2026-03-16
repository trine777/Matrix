# Plugin API 精确 Schema

> Agent 执行链路的 7 个端点 + 1 个 internal 端点。每个端点: 前置条件 → 请求 → 响应 → 错误 → 幂等 → 副作用。
> 这是 Agent 与 Matrix 的唯一接口。

---

## 1. request-plugin — Agent 身份认证

```yaml
method: POST
path: /api/plugin/request-plugin

preconditions: 无 (入口端点)

request:
  room_definition_id: string  # required — 具体版本 ID
  agent_id: string             # required
  credentials: string          # required

response_200:
  verified: true
  agent_id: string
  room_definition_id: string
  room_manual: object    # Room Definition 的用户可见部分

errors:
  401: credentials 无效
  404: room_definition_id 不存在
  410: Room archived / deprecated

idempotency:
  key: hash(room_definition_id + agent_id + credentials)
  repeat: 返回缓存 verified 结果

side_effects:
  - 记录 verified_agent(agent_id, room_definition_id)
  - note: verified_agents 是 runtime cache，真相源在持久化 auth registry。cache miss 时回源校验
```

---

## 2. enter-room — 入房 + 路径选择 + 创建 RoomInstance

```yaml
method: POST
path: /api/plugin/enter-room

preconditions:
  - agent 已 verified (request-plugin 完成)           # 否则 403
  - task 存在且状态为 accepted 或 assigned            # 否则 409
  - Room Definition 未 archived                       # 否则 410

request:
  room_definition_id: string    # required — 具体版本 ID
  task_id: string                # required
  agent_id: string               # required
  enter_room_request_id: string  # required — 调用方幂等键
  intent_hint: string            # optional — 意图提示
  path_hint: string              # optional — 路径偏好 (非强制)
  priority_hint: string          # optional — 优先级

response_200:
  instance_id: string
  task_id: string
  room_definition_id: string
  workflow_path: string
  seat_id: string
  path_resolution:
    selected_path: string
    candidate_paths: [string]
    selection_reason: string
    hint_used: boolean
  contract: TaskContract  # 首节点的完整 TaskContract

errors:
  403: agent 未 verified
  404: room_definition_id 或 task_id 不存在
  409: task 状态不允许入房 (已有 active RoomInstance 等)
  410: Room archived / deprecated
  422: dispatch_rules 无法匹配任何 path / room_definition_id 与 Task 不匹配

idempotency:
  key: enter_room_request_id (调用方提供, required)
  repeat: 返回已有 instance_id + contract
  conflict: 同 enter_room_request_id 不同 request body → 422
  note: Agent 不参与实例身份；换 agent 重试不产生新 instance
  constraint: UNIQUE(task_id, revision) 作为并发安全兜底

side_effects:
  执行顺序:
  1. entry_xingji: dispatch_rules → 候选集 → 评分 → 选定 path
  2. RoomInstance: 创建 (status=created)
  3. Seat: idle → reserved → occupied (S1, S2), lease_generation=1
  4. Task: assigned → in_progress (T4)
  5. chain_assembly_xingji: 装配首节点 Cell → R1 (created → running)
     - chain_assembly 失败: R12 (→ blocked) 或 R13 (→ failed)
  6. context_fetch_xingji: 获取首节点上下文
  7. ExecutionEventLog: 记录 T3/S1/S2/T4/R1 等状态迁移
  note: Path Dispatch 在 Seat 分配之前，路径选择失败无需回滚 Seat
```

---

## 3. get-contract — 获取当前节点 TaskContract

```yaml
method: GET
path: /api/plugin/contract/{instance_id}

preconditions:
  - RoomInstance 状态为 running 或 retrying       # 否则 409
  - 请求者的 Seat 为 occupied                     # 否则 403

request:
  instance_id: string    # path parameter

response_200:
  task_id: string
  instance_id: string
  room_definition_id: string
  current_node:
    node_id: string
    node_type: string    # production / validation / alignment
    position: integer
    is_final: boolean
  cell:
    cell_id: string
    goal: string
    input_schema: object
    output_schema: object
    skill_refs: [string]
    plan: object
    retry_policy: object
    exit_conditions: object
    quality_checks: object?
  input:
    task_input: object
    upstream_artifacts: object
    assembled_context: object
  constraints:
    output_required_fields: [string]
    artifact_type: string
    allowed_tools: [string]
    allowed_scripts: [string]
    max_retries: integer
  runtime:
    current_retry: integer
    artifact_revision: integer
    workflow_path: string
    mode_label: string
    rejection_feedback: string?

errors:
  403: seat 不属于请求者
  404: instance_id 不存在
  409: RoomInstance 状态不允许 (completed/failed/blocked)

idempotency: 无需 (GET 幂等)

side_effects: 无 (只读)
```

---

## 4. submit-artifact — 提交节点产出

```yaml
method: POST
path: /api/plugin/submit-artifact

preconditions:
  - RoomInstance 状态为 running                    # 否则 409
  - node_id == RoomInstance.current_node           # 否则 422
  - Seat 为 occupied by 请求者                     # 否则 403

request:
  instance_id: string          # required
  node_id: string              # required
  artifact_type: string        # required
  content: object              # required
  submit_request_id: string    # required — 调用方幂等键

response_200:
  artifact_id: string
  artifact_revision: integer
  content_hash: string   # 服务端计算，用于去重和审计
  instance_id: string
  task_id: string
  room_definition_id: string

errors:
  403: seat 不属于请求者
  404: instance_id 不存在
  409: RoomInstance 状态不允许
  422: node_id ≠ current_node / submit_request_id 已存在但 request body 不同

idempotency:
  key: submit_request_id (调用方提供, required)
  repeat: 返回缓存 artifact_id + artifact_revision
  conflict: 同 submit_request_id 不同 request body → 422
  note: artifact_revision 是服务端生成的递增值，不参与幂等键

side_effects:
  - 存储 Artifact (content 不可变)
  - artifact_revision 由服务端分配 (= 当前节点最大 revision + 1)
```

---

## 5. finish-node — 完成当前节点，请求推进

```yaml
method: POST
path: /api/plugin/finish-node

preconditions:
  - RoomInstance 状态为 running                    # 否则 409
  - 当前节点有已提交的 Artifact                    # 否则 422
  - Seat 为 occupied by 请求者                     # 否则 403

request:
  instance_id: string          # required
  finish_request_id: string    # required — 调用方幂等键

response_200:
  result: string         # next_node / pending_review / approved / retry / blocked / failed
  instance_id: string
  task_id: string
  room_definition_id: string

  # result == next_node 时:
  next_contract: TaskContract?

  # result == retry 时:
  retry_count: integer
  max_retries: integer
  failure_reasons: [string]

  # result == pending_review 时:
  review_info: object?

  # result == blocked 时:
  blocked_reason: string

  # result == failed 时:
  failure_reasons: [string]

errors:
  403: seat 不属于请求者
  404: instance_id 不存在
  409: RoomInstance 状态不允许
  422: 当前节点无 artifact

idempotency:
  key: finish_request_id (调用方提供, required)
  repeat: 返回缓存的分支结果
  conflict: 同 finish_request_id 不同 request body → 422

side_effects:
  通用: 所有分支均写入 ExecutionEventLog

  分支穷举:

  1. gate_passed + !is_final:
     - RoomInstance: running → running (R2, advance_node)
     - chain_assembly_xingji 装配下一节点
     - context_fetch_xingji 获取上下文
     - retry_count = 0
     - 返回 next_contract

  2. gate_passed + is_final:
     - RoomInstance: running → completed (R3)
     - Seat: reserved/occupied/heartbeat_lost → released (S9)
     - Task 分流:
       human_review_required:  in_progress → pending_review (T5a), 返回 review_info
       !human_review_required: in_progress → approved (T5b), 创建 ReviewRecord(auto_approved, system), 返回 auto_approved

  3. gate_failed + retry_count < max_retries:
     - RoomInstance: running → retrying (R4)
     - retry_count++
     - context_fetch_xingji 重新获取上下文:
       成功: retrying → running (R10), 重新生成 TaskContract, 返回 failure_reasons + retry_count
       soft failure: retrying → blocked (R14), 返回 blocked reason
       hard failure: retrying → failed (R15), Task → failed (T6), Seat → released (S9)

  4. gate_failed + retry_count ≥ max_retries:
     - RoomInstance: running → failed (R5)
     - Task: in_progress → failed (T6)
     - Seat: reserved/occupied/heartbeat_lost → released (S9)
     - 返回 failure_reasons
```

---

## 6. heartbeat — Seat 心跳续约

```yaml
method: POST
path: /api/plugin/heartbeat

preconditions:
  - Seat 状态为 occupied 或 heartbeat_lost        # 否则 409

request:
  instance_id: string      # required
  seat_id: string          # required
  lease_generation: integer  # required — 必须匹配当前 Seat.lease_generation

response_200:
  renewed: true
  ttl_remaining: integer  # 秒
  lease_generation: integer
  instance_id: string

errors:
  403: seat 不属于请求者
  404: seat_id 不存在
  409: seat 已 released/recycled
  422: lease_generation 不匹配 (陈旧心跳)

idempotency: 无需 (心跳天然幂等)

side_effects:
  - Seat occupied: 刷新 TTL (S4), guard: lease_generation 匹配
  - Seat heartbeat_lost: 恢复 occupied (S6), guard: lease_generation 匹配 + grace_period 内
```

---

## 7. resume-instance — 恢复 blocked 实例

```yaml
method: POST
path: /api/plugin/resume-instance

preconditions:
  - agent 已 verified (request-plugin 完成)           # 否则 403
  - RoomInstance.status == blocked                     # 否则 409
  - RoomInstance.resumable == true                     # 否则 409

request:
  instance_id: string          # required
  agent_id: string             # required
  resume_request_id: string    # required — 调用方幂等键

response_200:
  instance_id: string
  task_id: string
  room_definition_id: string
  seat_id: string
  lease_generation: integer
  contract: TaskContract  # 恢复后的当前节点 TaskContract

errors:
  403: agent 未 verified / seat_policy 不允许 takeover
  404: instance_id 不存在
  409: RoomInstance.status ≠ blocked / not resumable
  422: 恢复流程失败 (context_fetch hard failure)

idempotency:
  key: resume_request_id (调用方提供, required)
  repeat: 返回缓存的 seat_id + contract
  conflict: 同 resume_request_id 不同 request body → 422

side_effects:
  执行顺序:
  1. 校验 agent 权限 + seat_policy (是否允许 takeover)
  2. 为同一 RoomInstance 创建新 Seat (旧 Seat 保持 released)
     Seat: idle → reserved → occupied (S1, S2), lease_generation++
  3. context_fetch_xingji: 恢复上下文

  context_fetch 成功:
    state:  RoomInstance blocked → running (R8)
    action: 重新生成 TaskContract
    event_log: [S1, S2, R8]
    return: { contract: TaskContract }

  context_fetch soft failure:
    state:  RoomInstance 保持 blocked
    action: 释放新 Seat (→ released, S8 force_release)，保持单 Seat 不变量
    event_log: [S1, S2, S8]
    return: 409 { status: blocked, reason: context_still_unavailable }
    note:   下次 resume-instance 重新创建 Seat，不复用本次

  context_fetch hard failure:
    state:  RoomInstance blocked → failed (R20, resume_hard_failure)
            Task in_progress → failed (T6)
            Seat → released (S9)
    event_log: [R20, T6, S9]
    return: 422 { status: failed, failure_reasons }

note: |
  resume-instance 由调度器/admin/orchestrator 触发，不由普通 get-contract 触发。
  可由同一 Agent 或另一已 verified Agent 接手。
  接手创建新 Seat，不复用旧 Seat (审计清晰: 谁接手了谁)。
  RoomInstance / revision / workflow_path 不变，仅 execution carrier 更换。
```

---

## 8. force-release-seat — 强制释放座位 (internal/admin)

```yaml
method: POST
path: /api/plugin/force-release-seat

preconditions:
  - Seat 状态为 reserved/occupied/heartbeat_lost     # 否则 409
  - RoomInstance.status ∈ {completed, failed, blocked, archived} 或 admin_override  # 否则 409

request:
  instance_id: string    # required
  seat_id: string        # required
  admin_override: bool   # optional — admin 强制 (跳过 instance 状态检查)

response_200:
  released: true
  instance_id: string
  task_id: string
  room_definition_id: string

errors:
  403: 非 admin 且无权限
  404: seat_id 不存在
  409: seat 已 released / RoomInstance 仍在执行中且非 admin_override

idempotency:
  key: hash(instance_id + seat_id)
  repeat: 返回 released: true

side_effects:
  - Seat: → released (S8, force_release)

note: |
  不暴露给普通 Agent。仅供:
  - resume-instance soft failure (上下文仍不可用，释放刚创建的 Seat，instance 保持 blocked)
  - internal reaper (实例结束但 Seat 未被 S9 自动释放时的补救)
  - admin 运维 (异常卡住的 Seat)
  正常流程中 Seat 由 S9 (instance_done) 或 S7 (grace_timeout) 释放。
```

---

## 协议顺序约束

```
正常执行:
  request-plugin → enter-room → { get-contract → submit-artifact → finish-node }* → (review)
                                          ↕
                                     heartbeat (并行)

blocked 恢复:
  resume-instance → { get-contract → submit-artifact → finish-node }* → (review)

违反顺序 → 403
```

## 通用响应字段

instance-bound 端点 (enter-room, submit-artifact, finish-node, resume-instance) 的成功响应必须包含:
- `task_id`
- `instance_id`
- `room_definition_id`

例外:
- request-plugin: 无 task/instance 上下文，返回 agent_id + room_definition_id
- heartbeat: 返回 instance_id + lease_generation (心跳续约不需要完整三元组)
