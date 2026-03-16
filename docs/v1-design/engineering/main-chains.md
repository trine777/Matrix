# 主链执行伪代码

> 三段核心链路。每步标注: 状态转换 (Txx/Rxx/Sxx)、XingJi 调用、副作用。
> 引用: state-machines.md 转换编号, plugin-api.md 端点名。

---

## Chain A: create-task

```
输入: room_id, task_type, requester_id, idempotency_key, input_payload, intent_hint?

step 1: 幂等检查
  guard:  idempotency_key 非空
  action: 查找已有 Task by idempotency_key
  hit:    返回已有 Task (不重复创建)
  miss:   继续

step 2: Room Matching
  guard:  room_id 存在且未 archived
  action: 检查 task_type ∈ Room.accepted_task_types
  pass:   继续
  fail:   → Task created → failed (T1 → T2), 返回 422

step 3: 创建 Task
  action: 生成 task_id
          写入 Task {
            task_id, room_definition_id, task_type,
            requester_id, idempotency_key,
            input_payload, intent_hint,
            status: created, current_revision: 0,
            instance_refs: [], created_at: now()
          }
  persist: Task (write-once identity 字段)

step 4: accept
  state:  Task created → accepted (T1)
  action: — (Room matching 已通过)

step 5: 响应
  return: { task_id, room_definition_id, status: accepted }
```

---

## Chain B: enter-room

```
输入: room_id, task_id, agent_id, intent_hint?, path_hint?, priority_hint?

step 1: 身份校验
  guard:  (agent_id, room_id) ∈ verified_agents
  fail:   403 (未认证)

step 2: Task 状态守卫
  guard:  Task.status ∈ {accepted, assigned}
  fail:   409 (状态不允许)

step 3: 幂等检查
  key:    hash(room_id + task_id + agent_id)
  hit:    返回已有 instance_id + contract
  miss:   继续

step 4: assign (如果还是 accepted)
  guard:  Task.status == accepted
  state:  Task accepted → assigned (T3)

step 5: Seat 分配
  action: 按 Room.seat_policy 创建 Seat
  state:  Seat idle → reserved (S1)
          Seat reserved → occupied (S2)
  persist: Seat { seat_id, instance_id, agent_id, status: occupied, last_heartbeat: now() }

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
  fail:   422 (无匹配路径), 回滚 Seat

step 7: 创建 RoomInstance
  action: 生成 instance_id
          写入 RoomInstance {
            instance_id, room_definition_id, task_id,
            requester_id, revision: Task.current_revision,
            workflow_path: selected_path,
            current_node: first_node,
            completed_nodes: [],
            pending_nodes: remaining_nodes,
            path_resolution: step6 产出,
            status: created, retry_count: 0
          }
  state:  Task assigned → in_progress (T4)
  persist: RoomInstance (write-once identity + path_resolution)
          Task.instance_refs.append(instance_id)

step 8: 装配首节点
  xingji: chain_assembly_xingji
  action: 读取 current_node → NodeTemplate → CellSpec
          实例化 SkillRuntimeUnit
          绑定输入输出接线
  state:  RoomInstance created → running (R1)
  event:  cell_chain_built

step 9: 获取上下文
  xingji: context_fetch_xingji
  action: 装配 task_input + upstream_artifacts (首节点通常为空) + assembled_context
  event:  context_ready

step 10: 生成 TaskContract
  action: 实时合并 CellSpec + NodeTemplate + RoomInstance 运行态
          → TaskContract (见 plugin-api.md §3)

step 11: 响应
  return: {
    instance_id, task_id, room_definition_id,
    workflow_path, seat_id,
    path_resolution, contract: TaskContract
  }
```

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
  key:    hash(instance_id + current_node_position)
  hit:    返回缓存的分支结果
  miss:   继续

step 3: 质量门控
  xingji: quality_control_xingji
  action:
    3a. 读取当前节点 CellSpec.quality_checks
    3b. 读取已提交 Artifact
    3c. 执行 field_check: content 包含 output_required_fields
    3d. 执行 schema_check: content 结构合规
    3e. 汇总 GateResult { passed: bool, reasons: [string] }
  event:  gate_passed 或 gate_failed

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
    return: { result: "next_node", next_contract: TaskContract }

  BRANCH 4b: gate_passed + is_final_node
    state:  RoomInstance running → completed (R3)
            Task in_progress → pending_review (T5)
            Seat occupied → released (S9)
    persist: RoomInstance (status: completed)
            Task (status: pending_review)
            Seat (status: released)
    return: { result: "pending_review" }

  BRANCH 4c: gate_failed + retry_count < max_retries
    state:  RoomInstance running → retrying (R4)
    action: retry_count++
    xingji: context_fetch_xingji (重新获取上下文)
    state:  RoomInstance retrying → running (R10)
    action: 重新生成 TaskContract (含 failure_reasons)
    persist: RoomInstance (retry_count, status: running)
    return: { result: "retry", retry_count, max_retries, failure_reasons }

  BRANCH 4d: gate_failed + retry_count ≥ max_retries
    state:  RoomInstance running → failed (R5)
            Task in_progress → failed (T6)
            Seat occupied → released (S9)
    persist: RoomInstance (status: failed)
            Task (status: failed)
            Seat (status: released)
    return: { result: "failed", failure_reasons }
```

---

## Chain D: review-reject → 新 RoomInstance

```
输入: task_id, decision: "rejected", feedback

前置: Task.status == pending_review

step 1: 版本检查
  guard:  Task.current_revision < max_revision_rounds
  fail:   必须 force_select (T9)

step 2: reject
  state:  Task pending_review → rejected (T10)

step 3: restart
  action: Task.current_revision++
  state:  Task rejected → in_progress (T12)

step 4: 创建新 RoomInstance
  action: 复用 Chain B step 6-10
          新 RoomInstance.revision = Task.current_revision
          rejection_feedback 写入 TaskContract.runtime
  persist: 新 RoomInstance
          Task.instance_refs.append(new_instance_id)

注意:
  - 新 RoomInstance 重新执行 path dispatch (可能选不同路径)
  - 旧 RoomInstance 保持 completed 状态不变
  - Agent 需要重新 enter-room 获取新 instance_id
```

---

## XingJi 调用点汇总

| XingJi | 调用位置 | 做什么 |
|--------|---------|--------|
| entry_xingji | Chain B step 6 | dispatch_rules → 候选集 → 评分 → 选路径 |
| chain_assembly_xingji | Chain B step 8, Chain C 4a | CellSpec → 运行时可执行链 |
| context_fetch_xingji | Chain B step 9, Chain C 4a/4c | 装配 task_input + upstream + context |
| quality_control_xingji | Chain C step 3 | Artifact × quality_checks → pass/fail |
