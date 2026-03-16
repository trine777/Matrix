# Review API 精确 Schema

> Reviewer 审核链路的 4 个端点。每个端点: 前置条件 → 请求 → 响应 → 错误 → 幂等 → 副作用。
> 对齐: state-machines.md (T8/T9/T10/T11/T12/T13), main-chains.md (Chain D), plugin-api.md (同精度)。

---

## 1. review-status — 查询待审核 Task

```yaml
method: GET
path: /api/review/status/{task_id}

preconditions:
  - Task 存在                                       # 否则 404
  - Task.status ∈ {pending_review, approved, closed, failed}  # 否则 409 (rejected 为内部瞬态，外部不可观测)

request:
  task_id: string    # path parameter

response_200:
  task_id: string
  status: string                  # 当前 Task 状态
  room_definition_id: string
  instance_id: string?            # 最新 completed RoomInstance (无则 null)
  revision: integer               # 当前轮次 (无 RoomInstance 则 0)
  max_revision_rounds: integer
  artifacts:                      # 本轮产出摘要 (无则空数组)
    - artifact_id: string
      node_id: string
      artifact_type: string
      artifact_revision: integer
      content_hash: string
  review_history:                 # 历史审核记录 (无则空数组)
    - review_id: string
      round: integer
      decision: string
      reviewer_id: string
      score: number?
      created_at: timestamp

errors:
  404: task_id 不存在
  409: Task 状态不允许查询 (created/accepted/assigned/in_progress 应通过其他接口查询)

idempotency: 无需 (GET 幂等)

side_effects: 无 (只读)
```

---

## 2. review-submit — 提交审核决策

```yaml
method: POST
path: /api/review/submit

preconditions:
  - Task.status == pending_review                    # 否则 409
  - reviewer_id 有审核权限                           # 否则 403

request:
  task_id: string               # required
  instance_id: string           # required — 必须是 Task 关联的最新 completed RoomInstance
  decision: enum                # required — approved / rejected / force_select
  reviewer_id: string           # required
  review_request_id: string     # required — 调用方幂等键
  feedback: string?             # optional — 审核意见 / 驳回理由
  score: number?                # optional — 评分 (approved/force_select 时可提供)
  selected_artifact_id: string? # required if decision == force_select

response_200:
  review_id: string
  task_id: string
  instance_id: string
  room_definition_id: string
  decision: string
  task_status: string           # 审核后的 Task 状态

errors:
  403: reviewer 无权限
  404: task_id 或 instance_id 不存在
  409: Task.status ≠ pending_review
  422: |
    - instance_id 不是最新 completed RoomInstance
    - decision == force_select 但 selected_artifact_id 为空
    - decision == force_select 但 revision < max_revision_rounds
    - review_request_id 已存在但 request body 不同

idempotency:
  key: review_request_id (调用方提供, required)
  repeat: 返回缓存的 review_id + task_status
  conflict: 同 review_request_id 不同 request body → 422

side_effects:
  通用:
  1. 创建 ReviewRecord (append-only, W1)
  2. Task.current_review_ref = review_id
  3. ExecutionEventLog: review_submitted

  分支穷举:

  BRANCH a: decision == "approved"
    state:  Task pending_review → approved (T8)
    action: 创建 ReviewRecord (decision=approved, score=request.score)
    event_log: { entity: task, transition: T8 }
    note:   后续 close 走 T13 或 close-task 端点

  BRANCH b: decision == "rejected" + revision < max_revision_rounds
    state:  Task pending_review → rejected (T10)
    action: 创建 ReviewRecord (decision=rejected, feedback=request.feedback)
    event_log: { entity: task, transition: T10 }

    瞬态转换:
      state:  Task rejected → accepted (T12)
      action: 记录 rejection_feedback
      event_log: { entity: task, transition: T12 }
      note:   Agent 需重新调用 enter-room 创建新 RoomInstance

  BRANCH c: decision == "force_select"
    guard:  revision ≥ max_revision_rounds
    guard:  selected_artifact_id 非空
    state:  Task pending_review → approved (T9)
    action: 创建 ReviewRecord (decision=force_select, score=request.score)
            select_artifact(selected_artifact_id)
    event_log: { entity: task, transition: T9 }
```

---

## 3. close-task — 关闭已通过的 Task

```yaml
method: POST
path: /api/review/close

preconditions:
  - Task.status == approved                          # 否则 409
  - ReviewRecord 存在 (T5b/T8/T9 均已创建)          # 否则 422

request:
  task_id: string              # required
  close_request_id: string     # required — 调用方幂等键

response_200:
  task_id: string
  instance_id: string
  room_definition_id: string
  status: "closed"
  final_artifact_id: string

errors:
  404: task_id 不存在
  409: Task.status ≠ approved
  422: ReviewRecord 不存在 (不应发生，approved 路径均创建)

idempotency:
  key: close_request_id (调用方提供, required)
  repeat: 返回缓存的 closed 状态
  conflict: 同 close_request_id 不同 request body → 422

side_effects:
  state:  Task approved → closed (T13)
  action: confirm_final_artifact
  event_log: { entity: task, transition: T13 }
  note:   score 是 ReviewRecord 可选字段，不是 close 门控
```

---

## 4. abandon-task — 放弃审核中的 Task

```yaml
method: POST
path: /api/review/abandon

preconditions:
  - Task.status == pending_review                    # 否则 409

request:
  task_id: string              # required
  reviewer_id: string          # required
  reason: string?              # optional

response_200:
  task_id: string
  instance_id: string
  room_definition_id: string
  status: "failed"

errors:
  403: reviewer 无权限
  404: task_id 不存在
  409: Task.status ≠ pending_review

idempotency:
  key: hash(task_id + "abandon")
  repeat: 返回缓存的 failed 状态

side_effects:
  state:  Task pending_review → failed (T11)
  event_log: { entity: task, transition: T11, payload: reason }
```

---

## 协议顺序约束

```
Task 到达 pending_review 后:
  reviewer: review-status → review-submit → (close-task)
                                          ↘ (abandon-task)

close-task 只在 approved 后可调用
abandon-task 只在 pending_review 时可调用
```

## 通用响应字段

所有写入端点的成功响应必须包含:
- `task_id`
- `instance_id` (abandon-task 使用最新 instance_id)
- `room_definition_id`
