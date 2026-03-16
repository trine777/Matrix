# 主链执行伪代码

> 四段核心链路。每步标注: 状态转换 (Txx/Rxx/Sxx)、XingJi 调用、副作用。
> 引用: state-machines.md 转换编号, plugin-api.md 端点名, persistence.md 字段定义。
> 所有状态迁移和 XingJi 事件写入 ExecutionEventLog (append-only, 含 transition_id)。

---

## Chain A: create-task

```
输入: task_type, requester_id, idempotency_key, input_payload,
      requested_room_key?, room_definition_id?, intent_hint?

step 1: 幂等检查
  guard:  idempotency_key 非空
  action: 查找已有 Task by idempotency_key
  hit:    返回已有 Task (不重复创建)
  miss:   继续

step 2: Room 解析
  action: 确定 resolved_room_definition_id:
    2a. 如果调用方直接传 room_definition_id → 使用该版本
    2b. 如果调用方传 requested_room_key → 查找该 key 下 status=stable 的最新版本
    2c. 两者都未传 → 422 (必须指定 Room)
  guard:  resolved room_definition 存在且 status ∈ {stable}
  fail:   404 / 410

step 3: 创建 Task
  action: 生成 task_id
          写入 Task {
            task_id, task_type,
            requester_id, idempotency_key,
            input_payload, intent_hint,
            requested_room_key: (调用方传入或 null),
            matched_room_definition_id: null,
            status: created, created_at: now()
          }
  persist: Task (W1 identity 字段)
  event_log: { entity: task, event_type: task_created, to_state: created }

step 4: Room Matching
  guard:  task_type ∈ Room.accepted_task_types

  pass → step 5: accept
    action: matched_room_definition_id = resolved_room_definition_id (set-once)
    state:  Task created → accepted (T1)
    persist: Task (matched_room_definition_id, status: accepted)
    event_log: { entity: task, transition: T1, to_state: accepted }

  fail → step 5: reject
    state:  Task created → failed (T2)
    persist: Task (status: failed)
    event_log: { entity: task, transition: T2, to_state: failed, payload: rejection_reason }
    return: 422 { task_id, status: failed, reason: "task_type not accepted" }

step 6: 响应
  return: { task_id, matched_room_definition_id, status: accepted }
```

> **时序说明**: Task 在 Room Matching 之前创建 (step 3)，确保失败 Task 也有审计记录。
> matched_room_definition_id 在 accept (T1) 时 set-once，reject (T2) 时保持 null。

---

## Chain B: enter-room

```
输入: room_definition_id, task_id, agent_id,
      intent_hint?, path_hint?, priority_hint?,
      enter_room_request_id

step 1: 身份校验
  guard:  (agent_id, room_definition_id) ∈ verified_agents
  fail:   403 (未认证)
  note:   verified_agents 是 runtime cache，真相源在持久化 auth registry。
          cache miss 时回源校验，不直接拒绝。

step 2: Task 状态守卫
  guard:  Task.status ∈ {accepted, assigned}
  guard:  Task.matched_room_definition_id == room_definition_id
  fail:   409 (状态不允许) / 422 (Room 不匹配)

step 3: 确定 revision
  action: revision = max(existing RoomInstance.revision where task_id) + 1
          首次入房时 revision = 1
  note:   UNIQUE(task_id, revision) 约束防并发竞态

step 4: 幂等检查
  key:    enter_room_request_id (调用方提供, required)
  hit:    返回已有 instance_id + contract
  miss:   继续

step 5: assign (如果还是 accepted)
  guard:  Task.status == accepted
  state:  Task accepted → assigned (T3)
  event_log: { entity: task, transition: T3 }

step 6: Path Dispatch
  xingji: entry_xingji
  action:
    6a. 从 Room.dispatch_rules 生成候选 paths (按 task_type 过滤)
    6b. 如果 path_hint 存在，标记偏好
    6c. entry_xingji 在候选集内评分选择
    6d. 记录 path_resolution {
          selected_path, candidate_paths,
          dispatch_trace, hint_used,
          entry_xingji_trace, override_used,
          selection_reason
        }
  guard:  候选集非空
  fail:   422 (无匹配路径) — 无需回滚 Seat (Seat 尚未分配)
  event_log: { event_type: path_dispatched, emitted_by: xingji }

step 7: 创建 RoomInstance
  action: 生成 instance_id
          写入 RoomInstance {
            instance_id, room_definition_id, task_id,
            requester_id, revision,
            workflow_path: selected_path,
            current_node: first_node,
            completed_nodes: [],
            path_resolution: step6 产出,
            task_local_memory: {},
            room_local_cache: {},
            status: created, retry_count: 0
          }
  persist: RoomInstance (W1 identity + path_resolution)
  note:   Task.instance_refs 为派生缓存 (真相源 = RoomInstance 表)

step 8: Seat 分配
  action: 按 Room.seat_policy 创建 Seat
  state:  Seat idle → reserved (S1, lease_generation++)
          Seat reserved → occupied (S2, 继承 lease_generation)
  persist: Seat {
            seat_id, instance_id, agent_id,
            status: occupied, lease_generation: 1,
            last_heartbeat: now()
          }
  event_log: { entity: seat, transitions: [S1, S2] }

step 9: Task 状态推进
  state:  Task assigned → in_progress (T4)
  event_log: { entity: task, transition: T4 }

step 10: 装配首节点
  xingji: chain_assembly_xingji
  action: 读取 current_node → NodeTemplate → CellSpec (均使用具体版本 ID)
          实例化 SkillRuntimeUnit
          绑定输入输出接线

  success:
    state:  RoomInstance created → running (R1)
    event_log: { entity: room_instance, transition: R1, event_type: cell_chain_built, emitted_by: xingji }

  soft_failure (resource/context unavailable):
    state:  RoomInstance created → blocked (R12)
    event_log: { entity: room_instance, transition: R12 }
    return: { instance_id, status: blocked, reason: ... }

  hard_failure (chain_assembly 不可恢复):
    state:  RoomInstance created → failed (R13)
            Task in_progress → failed (T6)
            Seat → released (S9)
    event_log: [R13, T6, S9]
    return: error

step 11: 获取上下文
  xingji: context_fetch_xingji
  action: 装配 task_input + upstream_artifacts (首节点通常为空) + assembled_context
  event_log: { event_type: context_ready, emitted_by: xingji }

step 12: 生成 TaskContract
  action: 实时合并 CellSpec + NodeTemplate + RoomInstance 运行态
          → TaskContract (见 plugin-api.md §3)

step 13: 响应
  return: {
    instance_id, task_id, room_definition_id,
    workflow_path, seat_id, lease_generation,
    path_resolution, contract: TaskContract
  }
```

> **顺序说明**: Path Dispatch (step 6) 在 Seat 分配 (step 8) 之前。
> 路径选择不需要占座，失败时无需回滚 Seat。
> RoomInstance (step 7) 在 Seat 之前创建，确保 Seat.instance_id 引用有效。

---

## Chain C: finish-node

```
输入: instance_id

step 1: 状态守卫
  guard:  RoomInstance.status == running
  guard:  Seat.status == occupied && Seat.agent_id == caller
  guard:  当前节点有已提交 Artifact
  fail:   409/403/422

step 2: 幂等检查
  key:    finish_request_id (调用方提供, required)
  hit:    返回缓存的分支结果
  miss:   继续

step 3: 质量门控
  xingji: quality_control_xingji
  action:
    3a. 读取当前节点 CellSpec.quality_checks
    3b. 读取已提交 Artifact (latest revision)
    3c. 执行 field_check: content 包含 output_required_fields
    3d. 执行 schema_check: content 结构合规
    3e. 汇总 GateResult { passed: bool, reasons: [string] }
  event_log: { event_type: gate_passed 或 gate_failed, emitted_by: xingji,
               transition: R2/R3/R4/R5, payload: GateResult }

step 4: 分支判定 (穷举)

  BRANCH 4a: gate_passed + !is_final_node
    state:  RoomInstance running → running (R2, advance_node)
    action: current_node = next_node
            completed_nodes.append(old_node)
            retry_count = 0
    xingji: chain_assembly_xingji (装配下一节点)
            context_fetch_xingji (获取上下文, 含 upstream_artifacts)
    action: 生成新 TaskContract
    persist: RoomInstance (current_node, completed_nodes, retry_count)
    event_log: { entity: room_instance, transition: R2, node: next_node }
    return: { result: "next_node", next_contract: TaskContract }

  BRANCH 4b: gate_passed + is_final_node
    state:  RoomInstance running → completed (R3)
            Seat: S9 (reserved/occupied/heartbeat_lost → released)
    persist: RoomInstance (status: completed)
            Seat (status: released)
    分流:
      human_review_required:  Task → pending_review (T5a)
      !human_review_required: Task → approved (T5b)
        + 创建 ReviewRecord (decision=auto_approved, reviewer_id=system)
    persist: Task (status: pending_review 或 approved)
    event_log: [R3, T5a 或 T5b, S9]
    return: { result: "pending_review" 或 "approved" }

  BRANCH 4c: gate_failed + retry_count < max_retries
    state:  RoomInstance running → retrying (R4)
    action: retry_count++
    event_log: { entity: room_instance, transition: R4, payload: failure_reasons }

    xingji: context_fetch_xingji (重新获取上下文)

    context_fetch 成功:
      state:  RoomInstance retrying → running (R10)
      action: 重新生成 TaskContract (含 failure_reasons)
      persist: RoomInstance (retry_count, status: running)
      event_log: { entity: room_instance, transition: R10 }
      return: { result: "retry", retry_count, max_retries, failure_reasons }

    context_fetch soft failure:
      state:  RoomInstance retrying → blocked (R14)
      event_log: { entity: room_instance, transition: R14 }
      return: { result: "blocked", reason: context_unavailable }

    context_fetch hard failure:
      state:  RoomInstance retrying → failed (R15)
              Task in_progress → failed (T6)
              Seat: S9 (→ released)
      event_log: [R15, T6, S9]
      return: { result: "failed", failure_reasons }

  BRANCH 4d: gate_failed + retry_count ≥ max_retries
    state:  RoomInstance running → failed (R5)
            Task in_progress → failed (T6)
            Seat: S9 (reserved/occupied/heartbeat_lost → released)
    persist: RoomInstance (status: failed)
            Task (status: failed)
            Seat (status: released)
    event_log: [R5 (payload: failure_reasons), T6, S9]
    return: { result: "failed", failure_reasons }
```

---

## Chain D: review-submit

```
输入: task_id, instance_id, decision, reviewer_id,
      feedback?, score?, selected_artifact_id?

前置: Task.status == pending_review

step 1: 输入校验
  guard:  instance_id 是 Task 关联的最新 completed RoomInstance
  guard:  decision ∈ {approved, rejected, force_select}
  guard:  decision == force_select → selected_artifact_id 非 null
  guard:  decision == force_select → revision_count ≥ max_revision_rounds
  fail:   422

step 2: 创建 ReviewRecord (append-only)
  action: 生成 review_id
          写入 ReviewRecord {
            review_id, task_id,
            instance_id,
            round: revision_count,
            decision, reviewer_id,
            score, feedback, selected_artifact_id,
            created_at: now()
          }
  persist: ReviewRecord (W1, append-only)
          Task.current_review_ref = review_id
  event_log: { event_type: review_submitted, emitted_by: reviewer, transition: T8/T9/T10 }

step 3: 分支 (按 decision)

  BRANCH 3a: decision == "approved"
    state:  Task pending_review → approved (T8)
    event_log: { entity: task, transition: T8 }
    note:   后续 close 走 T13

  BRANCH 3b: decision == "rejected" + revision_count < max_revision_rounds
    state:  Task pending_review → rejected (T10)
    event_log: { entity: task, transition: T10 }

    step 3b.1: restart (瞬态转换，纯状态变更)
      state:  Task rejected → accepted (T12)
      action: 记录 rejection_feedback (供下次 RoomInstance 使用)
      persist: Task (status: accepted)
      event_log: { entity: task, transition: T12 }
      note:
        - enter-room 是创建 RoomInstance 的唯一入口
        - Agent 需要重新调用 enter-room 创建新 RoomInstance (revision++)
        - 新 RoomInstance 重新执行 path dispatch (可能选不同路径)
        - 旧 RoomInstance 保持 completed 状态不变

  BRANCH 3c: decision == "force_select"
    guard:  revision_count ≥ max_revision_rounds
    guard:  selected_artifact_id 非 null
    state:  Task pending_review → approved (T9)
    action: select_artifact(selected_artifact_id)
    event_log: { entity: task, transition: T9 }
```

---

## Chain E: resume-instance

```
输入: instance_id, agent_id, resume_request_id

step 1: 幂等检查
  key:    resume_request_id (调用方提供, required)
  hit:    返回缓存的 seat_id + contract
  miss:   继续

step 2: 状态守卫
  guard:  RoomInstance.status == blocked
  guard:  RoomInstance.resumable == true
  guard:  agent 已 verified (request-plugin 完成)
  fail:   409 / 403

step 3: 权限校验
  guard:  seat_policy 允许 takeover (同 agent 恢复 或 其他 agent 接手)
  fail:   403

step 4: 创建新 Seat
  action: 为同一 RoomInstance 创建新 Seat (旧 Seat 保持 released)
  state:  Seat idle → reserved (S1, lease_generation++)
          Seat reserved → occupied (S2)
  persist: Seat {
            seat_id, instance_id, agent_id,
            status: occupied, lease_generation: 1,
            last_heartbeat: now()
          }
  event_log: [S1, S2]

step 5: 恢复上下文
  xingji: context_fetch_xingji
  action: 重新装配 task_input + upstream_artifacts + assembled_context

  success:
    state:  RoomInstance blocked → running (R8)
    action: 重新生成 TaskContract
    event_log: { entity: room_instance, transition: R8, event_type: context_ready }
    return: { instance_id, seat_id, lease_generation, contract: TaskContract }

  soft_failure (context still unavailable):
    state:  RoomInstance 保持 blocked
    action: 释放新 Seat (→ released, S8 force_release)，保持单 Seat 不变量
    event_log: [S1, S2, S8]
    return: 409 { status: blocked, reason: context_still_unavailable }
    note:   下次 resume-instance 重新创建 Seat，不复用本次

  hard_failure:
    state:  RoomInstance blocked → failed (R20, resume_hard_failure)
            Task in_progress → failed (T6)
            Seat → released (S9)
    event_log: [R20, T6, S9]
    return: 422 { status: failed, failure_reasons }
```

> **恢复原则**: 掉线不是失败，掉线恢复失败才是失败。
> RoomInstance / revision / workflow_path 不变，仅 execution carrier (Seat + Agent) 更换。
> 旧 Seat 保持 released，审计可追溯: 谁接手了谁。

---

## ExecutionEventLog 写入规则

所有状态迁移和 XingJi 事件必须写入 ExecutionEventLog (append-only)。

| 写入时机 | event_type | emitted_by | transition_id |
|---------|-----------|-----------|---------------|
| 每次状态迁移 (T/R/S) | state_transition | state_machine | T1-T13 / R1-R20 / S1-S10 |
| chain_assembly 完成 | cell_chain_built | xingji | R1 |
| context_fetch 完成 | context_ready | xingji | R8 / R10 |
| 质量门控结果 | gate_passed / gate_failed | xingji | R2-R5 |
| 路径选择完成 | path_dispatched | xingji | — |
| 审核提交 | review_submitted | reviewer | T8 / T9 / T10 |
| Seat 掉线 | seat_lost | system | R18 |
| blocked 超时 | blocked_timeout | system | R19 |
| 恢复硬失败 | resume_hard_failure | system | R20 |

> 每条 event 包含: event_id, instance_id, task_id, node_id?, **transition_id**, emitted_by, payload, created_at。
> transition_id 直接关联状态机转换表规则编号，查问题时可精确定位哪条规则被消费。

---

## XingJi 调用点汇总

| XingJi | 调用位置 | 做什么 |
|--------|---------|--------|
| entry_xingji | Chain B step 6 | dispatch_rules → 候选集 → 评分 → 选路径 |
| chain_assembly_xingji | Chain B step 10, Chain C 4a | CellSpec → 运行时可执行链 |
| context_fetch_xingji | Chain B step 11, Chain C 4a/4c, Chain E step 5 | 装配 task_input + upstream + context |
| quality_control_xingji | Chain C step 3 | Artifact × quality_checks → pass/fail |

---

## 并发与幂等约束汇总

> **通用冲突规则**: 所有 caller-provided 幂等键的写端点: repeat (same key + same body) = 返回缓存结果; conflict (same key + different body) = 422。

| 端点 | 幂等键 | 额外安全措施 |
|------|--------|------------|
| create-task | idempotency_key (调用方提供) | — |
| enter-room | enter_room_request_id (调用方提供, required) | UNIQUE(task_id, revision) 作为并发兜底 |
| submit-artifact | submit_request_id (调用方提供, required) | — |
| finish-node | finish_request_id (调用方提供, required) | — |
| resume-instance | resume_request_id (调用方提供, required) | — |
| review-submit | review_request_id (调用方提供, required) | — |
| close-task | close_request_id (调用方提供, required) | — |
