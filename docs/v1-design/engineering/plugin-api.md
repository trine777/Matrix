# Plugin API 精确 Schema

> Agent 执行链路的 7 个端点。每个端点: 前置条件 → 请求 → 响应 → 错误 → 幂等 → 副作用。
> 这是 Agent 与 Matrix 的唯一接口。

---

## 1. request-plugin — Agent 身份认证

```yaml
method: POST
path: /api/plugin/request-plugin

preconditions: 无 (入口端点)

request:
  room_id: string        # required
  agent_id: string       # required
  credentials: string    # required

response_200:
  verified: true
  agent_id: string
  room_id: string
  room_manual: object    # Room Definition 的用户可见部分

errors:
  401: credentials 无效
  404: room_id 不存在
  410: Room archived

idempotency:
  key: hash(room_id + agent_id + credentials)
  repeat: 返回缓存 verified 结果

side_effects:
  - 记录 verified_agent(agent_id, room_id)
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
  room_id: string        # required
  task_id: string        # required
  agent_id: string       # required
  intent_hint: string    # optional — 意图提示
  path_hint: string      # optional — 路径偏好 (非强制)
  priority_hint: string  # optional — 优先级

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
  404: room_id 或 task_id 不存在
  409: task 状态不允许入房 (已有 active RoomInstance 等)
  410: Room archived
  422: dispatch_rules 无法匹配任何 path

idempotency:
  key: hash(room_id + task_id + agent_id)
  repeat: 返回已有 instance_id + contract

side_effects:
  - Seat: idle → reserved → occupied (S1, S2)
  - RoomInstance: 创建 (created → running, R1)
  - Task: assigned → in_progress (T4)
  - path_resolution 写入 RoomInstance
  - entry_xingji: dispatch_rules → 候选集 → 评分 → 选定
  - chain_assembly_xingji: 装配首节点 Cell
  - context_fetch_xingji: 获取首节点上下文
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
  instance_id: string    # required
  node_id: string        # required
  artifact_type: string  # required
  content: object        # required

response_200:
  artifact_id: string
  artifact_revision: integer
  instance_id: string
  task_id: string
  room_definition_id: string

errors:
  403: seat 不属于请求者
  404: instance_id 不存在
  409: RoomInstance 状态不允许
  422: node_id ≠ current_node

idempotency:
  key: hash(instance_id + node_id + artifact_revision)
  repeat: 返回缓存 artifact_id
  conflict: 同 key 不同 content → 422

side_effects:
  - 存储 Artifact (content 不可变)
  - artifact_revision 递增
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
  instance_id: string    # required

response_200:
  result: string         # next_node / pending_review / retry / failed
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

  # result == failed 时:
  failure_reasons: [string]

errors:
  403: seat 不属于请求者
  404: instance_id 不存在
  409: RoomInstance 状态不允许
  422: 当前节点无 artifact

idempotency:
  key: hash(instance_id + current_step_index)
  repeat: 返回缓存的分支结果

side_effects:
  分支穷举:

  1. gate_passed + !is_final:
     - RoomInstance: running → running (R2, advance_node)
     - chain_assembly_xingji 装配下一节点
     - context_fetch_xingji 获取上下文
     - retry_count = 0
     - 返回 next_contract

  2. gate_passed + is_final:
     - RoomInstance: running → completed (R3)
     - Task: in_progress → pending_review (T5)
     - Seat: occupied → released (S9)
     - 返回 review_info

  3. gate_failed + retry_count < max_retries:
     - RoomInstance: running → retrying → running (R4, R10)
     - retry_count++
     - 重新生成 TaskContract
     - 返回 failure_reasons + retry_count

  4. gate_failed + retry_count ≥ max_retries:
     - RoomInstance: running → failed (R5)
     - Task: in_progress → failed (T6)
     - Seat: occupied → released (S9)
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
  instance_id: string    # required
  seat_id: string        # required

response_200:
  renewed: true
  ttl_remaining: integer  # 秒
  instance_id: string

errors:
  403: seat 不属于请求者
  404: seat_id 不存在
  409: seat 已 released/recycled

idempotency: 无需 (心跳天然幂等)

side_effects:
  - Seat occupied: 刷新 TTL (S4)
  - Seat heartbeat_lost: 恢复 occupied (S6)
```

---

## 7. release-seat — 主动释放座位

```yaml
method: POST
path: /api/plugin/release-seat

preconditions:
  - Seat 状态为 occupied                          # 否则 409

request:
  instance_id: string    # required
  seat_id: string        # required

response_200:
  released: true
  instance_id: string
  task_id: string

errors:
  403: seat 不属于请求者
  404: seat_id 不存在
  409: seat 已 released

idempotency:
  key: hash(instance_id + seat_id)
  repeat: 返回 released: true

side_effects:
  - Seat: occupied → released (S8)
```

---

## 协议顺序约束

```
request-plugin → enter-room → { get-contract → submit-artifact → finish-node }* → (review)
                                          ↕
                                     heartbeat (并行)

违反顺序 → 403
```

## 通用响应字段

所有端点 (GET 除外) 的成功响应必须包含:
- `task_id`
- `instance_id`
- `room_definition_id`
