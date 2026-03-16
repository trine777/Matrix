# 持久化模型

> 每个实体、每个字段的分类: 持久化/派生/临时。
> 标注: 不可变 (W1=write-once)、设一次 (SO=set-once)、幂等键参与 (IK)、外部 API 可见 (API)。
> 派生/缓存字段标注: (D)=derived, 权威真相源在别处。

---

## 0. 定义资产版本化规则

所有定义资产 (Room Definition, SkillSpec, CellSpec, NodeTemplate, WorkflowTemplate, Petal) 遵循统一版本化规则:

```
不可变版本记录:
  - 每个版本是独立记录，一旦写入不可修改
  - 不允许同 ID 覆盖
  - 演化通过 Workshop 产出新版本，supersedes_id 链接前代

命名拆分:
  - xxx_key:  稳定家族标识 (如 "translate-skill")
  - xxx_id:   某个具体版本的不可变 ID (如 "translate-skill-v3-a1b2c3")

统一版本字段:
  - version: integer         # 单调递增
  - status: enum             # candidate / stable / archived / deprecated
  - supersedes_id: string?   # 前代版本 ID (首版为 null)
  - registered_at: timestamp # 注册时间
  - archived_at: timestamp?  # 归档时间
```

**Workshop 生命周期**: candidate → (promote) → stable → (新版本 promote 后) → deprecated → archived

---

## 1. Room Definition

版本化不可变。演化走 Workshop，生成新版本。

| 字段 | 类型 | W1 | API | 说明 |
|------|------|-----|-----|------|
| room_definition_id | string | W1 | API | 该版本唯一 ID |
| room_key | string | W1 | API | 稳定家族标识 |
| version | integer | W1 | API | 版本号 (单调递增) |
| status | enum | — | API | candidate / stable / archived / deprecated |
| supersedes_id | string? | W1 | — | 前代 room_definition_id |
| accepted_task_types | [string] | W1 | API | 意图匹配 |
| input_schema | object | W1 | API | 输入结构 |
| workflow_paths | [object] | W1 | API | 路径骨架 (复数) |
| capability_bindings | [object] | W1 | — | Cell 级绑定 |
| memory_slots | [object] | W1 | — | 记忆槽定义 |
| quality_gates | [object] | W1 | — | 质量门槛 |
| output_schema | object | W1 | API | 输出结构 |
| seat_policy | object | W1 | — | 座位策略: {max_seats, allow_takeover, ttl, grace_period} |
| instance_policy | object | W1 | — | 实例化策略: {max_retries, max_revision_rounds, max_blocked_duration, human_review_required} |
| review_policy | object? | W1 | — | 审核策略: {allowed_reviewers} (仅控制"谁能审"；"是否审"由 instance_policy.human_review_required 决定) |
| dispatch_rules | [object] | W1 | — | 任务类型→路径规则 |
| xingji_specs | [object] | W1 | — | XingJi 声明式规则 |
| registered_at | timestamp | W1 | API | 注册时间 |
| archived_at | timestamp? | — | API | 归档时间 |

> status 是唯一可变字段 (candidate → stable → deprecated → archived)。其余全部 write-once。

---

## 2. Task

identity 不可变，lifecycle 可变。Room 匹配结果 set-once。

| 字段 | 类型 | 持久化 | W1/SO | IK | API | 说明 |
|------|------|--------|-------|-----|-----|------|
| task_id | string | 持久化 | W1 | — | API | 唯一标识 |
| task_type | string | 持久化 | W1 | IK | API | 创建时冻结 |
| requester_id | string | 持久化 | W1 | — | API | 谁发起 |
| idempotency_key | string | 持久化 | W1 | — | — | 调用方提供 |
| intent_hint | string? | 持久化 | W1 | — | — | 意图提示 |
| input_payload | object | 持久化 | W1 | — | API | 外部输入 |
| requested_room_key | string? | 持久化 | W1 | — | API | 调用方显式指定的 Room 家族 (optional) |
| matched_room_definition_id | string? | 持久化 | SO | — | API | room-match 时 set-once，冻结后不可变 |
| status | enum | 持久化 | — | — | API | 当前状态 (业务治理) |
| current_review_ref | string? | 持久化 | — | — | API | 指向最新 ReviewRecord.review_id |
| created_at | timestamp | 持久化 | W1 | — | API | 创建时间 |
| updated_at | timestamp | 持久化 | — | — | API | 最后更新 |
| instance_refs | [string] | 派生缓存(D) | — | — | API | = 查 RoomInstance where task_id |
| current_revision | integer | 派生缓存(D) | — | — | API | = max(RoomInstance.revision where task_id) |
| score | number? | 派生缓存(D) | — | — | API | = 最新 ReviewRecord.score |

> **派生字段说明**: instance_refs / current_revision / score 可为查询效率持久化，但权威真相源不在 Task 本身。instance_refs 真相源 = RoomInstance 表，current_revision 真相源 = RoomInstance.revision 最大值，score 真相源 = ReviewRecord。双写不一致时以真相源为准。

> **Room 匹配时机**: v1 Task 创建时必须指定 Room (requested_room_key 或 room_definition_id)。matched_room_definition_id 在 room-match 时 set-once。

---

## 3. RoomInstance

identity 不可变，path/runtime/quality 可变。

| 字段 | 类型 | 持久化 | W1/SO | IK | API | 说明 |
|------|------|--------|-------|-----|-----|------|
| instance_id | string | 持久化 | W1 | IK | API | 唯一标识 |
| room_definition_id | string | 持久化 | W1 | — | API | 绑定的 Room Definition (具体版本) |
| task_id | string | 持久化 | W1 | — | API | 关联的 Task |
| requester_id | string | 持久化 | W1 | — | API | 谁发起 |
| revision | integer | 持久化 | W1 | IK | API | 第几次实例化 |
| workflow_path | string | 持久化 | W1 | — | API | enter-room 时选定，冻结 |
| current_node | string | 持久化 | — | — | API | 当前执行节点 |
| completed_nodes | [string] | 持久化 | — | — | API | 已完成节点 |
| retry_count | integer | 持久化 | — | — | API | 当前节点重试次数 |
| status | enum | 持久化 | — | — | API | created/running/blocked/retrying/completed/failed/archived |
| resumable | boolean | 持久化 | — | — | API | blocked 时是否允许 resume (R18 设 true) |
| blocked_reason | string? | 持久化 | — | — | API | blocked 原因 (agent_lost / context_unavailable 等) |
| blocked_at | timestamp? | 持久化 | — | — | API | 进入 blocked 的时间 (用于 blocked_duration 计算) |
| failure_reason | string? | 持久化 | — | — | API | failed 原因 (blocked_timeout / resume_hard_failure / fail_exhausted 等) |
| path_resolution | object | 持久化 | W1 | — | API | 路径选择审计 (完整) |
| task_local_memory | object | 持久化 | — | — | — | 任务局部记忆 (跨节点累积) |
| room_local_cache | object | 持久化 | — | — | — | 房间局部缓存 (实例级临时数据) |
| gate_status | object | 持久化 | — | — | — | 质量门控状态 |
| flags | [string] | 持久化 | — | — | — | 运行标记 |
| created_at | timestamp | 持久化 | W1 | — | API | 创建时间 |
| updated_at | timestamp | 持久化 | — | — | API | 最后更新 |
| pending_nodes | [string] | 派生(D) | — | — | — | = workflow_path.steps - completed_nodes - current_node |

> **pending_nodes**: 可由 workflow_path 定义的步骤列表减去 completed_nodes 和 current_node 推导。如持久化仅作缓存，不作权威真相源。

---

## 4. Seat

附属于 RoomInstance。

| 字段 | 类型 | 持久化 | W1 | API | 说明 |
|------|------|--------|-----|-----|------|
| seat_id | string | 持久化 | W1 | API | 唯一标识 |
| instance_id | string | 持久化 | W1 | — | 所属 RoomInstance |
| agent_id | string? | 持久化 | — | API | 当前占据的 Agent |
| status | enum | 持久化 | — | API | idle/reserved/occupied/heartbeat_lost/released/recycled |
| lease_generation | integer | 持久化 | — | — | 每次 reserve/occupy 递增，heartbeat 必须匹配 |
| ttl | integer | 持久化 | — | — | 心跳超时 (秒) |
| grace_period | integer | 持久化 | — | — | heartbeat_lost 宽限期 (秒) |
| last_heartbeat | timestamp | 持久化 | — | — | 最后心跳时间 |
| created_at | timestamp | 持久化 | W1 | — | 创建时间 |

> **lease_generation**: 防止陈旧 heartbeat 污染状态。旧 agent 的迟到心跳若 generation 不匹配则拒绝。

---

## 5. Artifact

content 不可变。

| 字段 | 类型 | 持久化 | W1 | IK | API | 说明 |
|------|------|--------|-----|-----|-----|------|
| artifact_id | string | 持久化 | W1 | — | API | 唯一标识 |
| instance_id | string | 持久化 | W1 | IK | API | 所属 RoomInstance |
| node_id | string | 持久化 | W1 | IK | API | 所属节点 |
| artifact_type | string | 持久化 | W1 | — | API | 类型 |
| artifact_revision | integer | 持久化 | W1 | IK | API | 版本号 (单调递增) |
| content | object | 持久化 | W1 | — | API | 内容 (不可变) |
| content_hash | string | 持久化 | W1 | — | — | content 的 hash，用于去重和审计 |
| created_by_agent_id | string? | 持久化 | W1 | — | API | 提交者 |
| created_at | timestamp | 持久化 | W1 | — | API | 创建时间 |

> **唯一约束**: (instance_id, node_id, artifact_revision) 唯一。新版本 = 新记录，不覆盖旧版本。

---

## 6. ReviewRecord (append-only)

审核历史不可变记录。

| 字段 | 类型 | 持久化 | W1 | API | 说明 |
|------|------|--------|-----|-----|------|
| review_id | string | 持久化 | W1 | API | 唯一标识 |
| task_id | string | 持久化 | W1 | — | API | 关联 Task |
| instance_id | string? | 持久化 | W1 | — | API | 关联 RoomInstance (本轮审核对象) |
| round | integer | 持久化 | W1 | IK | API | 审核轮次 (= Task.current_revision) |
| decision | enum | 持久化 | W1 | IK | API | approved / rejected / force_select |
| reviewer_id | string | 持久化 | W1 | — | API | 审核者 |
| score | number? | 持久化 | W1 | — | API | 评分 (approved 时) |
| feedback | string? | 持久化 | W1 | — | API | 审核意见 / 驳回理由 |
| selected_artifact_id | string? | 持久化 | W1 | — | API | force_select 时选定的 artifact |
| created_at | timestamp | 持久化 | W1 | — | API | 审核时间 |

> **append-only**: 每次审核创建新记录，不修改旧记录。Task.current_review_ref 指向最新 review_id。完整审核链通过 task_id + round 查询。

---

## 7. ExecutionEventLog (append-only)

执行事件与状态迁移审计记录。

| 字段 | 类型 | 持久化 | W1 | 说明 |
|------|------|--------|-----|------|
| event_id | string | 持久化 | W1 | 唯一标识 |
| instance_id | string | 持久化 | W1 | 关联 RoomInstance |
| task_id | string | 持久化 | W1 | 关联 Task |
| node_id | string? | 持久化 | W1 | 关联节点 (如适用) |
| event_type | string | 持久化 | W1 | 事件类型 (cell_chain_built / gate_passed / gate_failed / context_ready 等) |
| entity | enum | 持久化 | W1 | task / room_instance / seat |
| from_state | string? | 持久化 | W1 | 迁移前状态 (状态迁移事件时) |
| to_state | string? | 持久化 | W1 | 迁移后状态 (状态迁移事件时) |
| transition_id | string? | 持久化 | W1 | 对应的转换编号 (T1-T13 / R1-R20 / S1-S10) |
| emitted_by | enum | 持久化 | W1 | xingji / state_machine / reviewer / system |
| payload | object? | 持久化 | W1 | 事件附加数据 (failure_reasons, gate_result 等) |
| created_at | timestamp | 持久化 | W1 | 事件时间 |

> **用途**: 治理系统可解释性。回答"为什么这个实例从 running 变成 retrying"。不是调试日志，是治理审计记录。

---

## 8. 全局注册资产

### SkillSpec

版本化不可变。

| 字段 | 类型 | W1 | 说明 |
|------|------|-----|------|
| skill_spec_id | string | W1 | 该版本唯一 ID |
| skill_key | string | W1 | 稳定家族标识 |
| version | integer | W1 | 版本号 (单调递增) |
| status | enum | — | candidate / stable / archived / deprecated |
| supersedes_id | string? | W1 | 前代 skill_spec_id |
| name | string | W1 | 名称 |
| skeleton | object | W1 | formula, state_chain, topology, atoms |
| expression | object | W1 | templates, style |
| constraints | object | W1 | input, output, completion |
| registered_at | timestamp | W1 | 注册时间 |
| archived_at | timestamp? | — | 归档时间 |

### CellSpec

版本化不可变。

| 字段 | 类型 | W1 | 说明 |
|------|------|-----|------|
| cell_spec_id | string | W1 | 该版本唯一 ID |
| cell_key | string | W1 | 稳定家族标识 |
| version | integer | W1 | 版本号 (单调递增) |
| status | enum | — | candidate / stable / archived / deprecated |
| supersedes_id | string? | W1 | 前代 cell_spec_id |
| goal | string | W1 | 短程目标 |
| input_schema | object | W1 | 输入结构 |
| output_schema | object | W1 | 输出结构 |
| skill_refs | [string] | W1 | 引用的 SkillSpec (具体版本 ID) |
| plan | object | W1 | CellPlan 编排 |
| retry_policy | object | W1 | 重试策略 |
| exit_conditions | object | W1 | 退出条件 |
| quality_checks | object? | W1 | 质量检查 |
| fallback_policy | object? | W1 | 回退策略 |
| registered_at | timestamp | W1 | 注册时间 |
| archived_at | timestamp? | — | 归档时间 |

### NodeTemplate

版本化不可变。

| 字段 | 类型 | W1 | 说明 |
|------|------|-----|------|
| node_template_id | string | W1 | 该版本唯一 ID |
| node_key | string | W1 | 稳定家族标识 |
| version | integer | W1 | 版本号 (单调递增) |
| status | enum | — | candidate / stable / archived / deprecated |
| supersedes_id | string? | W1 | 前代 node_template_id |
| name | string | W1 | 名称 |
| node_type | enum | W1 | production / validation / alignment |
| main_cell_id | string | W1 | 绑定的 CellSpec (具体版本 ID) |
| fallback_cell_id | string? | W1 | 备用 CellSpec |
| output_required_fields | [string] | W1 | 输出必须字段 |
| registered_at | timestamp | W1 | 注册时间 |
| archived_at | timestamp? | — | 归档时间 |

### WorkflowTemplate

版本化不可变。

| 字段 | 类型 | W1 | 说明 |
|------|------|-----|------|
| workflow_template_id | string | W1 | 该版本唯一 ID |
| workflow_key | string | W1 | 稳定家族标识 |
| version | integer | W1 | 版本号 (单调递增) |
| status | enum | — | candidate / stable / archived / deprecated |
| supersedes_id | string? | W1 | 前代 workflow_template_id |
| name | string | W1 | 名称 |
| steps | [object] | W1 | 有序节点列表 (position, node_template_id, is_final) |
| registered_at | timestamp | W1 | 注册时间 |
| archived_at | timestamp? | — | 归档时间 |

### Petal

版本化不可变。Workshop 管理单元，不进 runtime 主链。

| 字段 | 类型 | W1 | 说明 |
|------|------|-----|------|
| petal_id | string | W1 | 该版本唯一 ID |
| petal_key | string | W1 | 稳定家族标识 |
| version | integer | W1 | 版本号 (单调递增) |
| status | enum | — | candidate / stable / archived / deprecated |
| supersedes_id | string? | W1 | 前代 petal_id |
| name | string | W1 | 名称 |
| cell_refs | [string] | W1 | 包含的 CellSpec 版本 ID 列表 |
| registered_at | timestamp | W1 | 注册时间 |
| archived_at | timestamp? | — | 归档时间 |

---

## 9. Auth Registry (Agent 认证真相源)

request-plugin 的持久化真相源。verified_agents 内存缓存从此处回源。

| 字段 | 类型 | W1 | API | 说明 |
|------|------|-----|-----|------|
| agent_id | string | W1 | — | Agent 唯一标识 |
| room_definition_id | string | W1 | — | 被授权访问的 Room Definition (具体版本) |
| credential_hash | string | W1 | — | credentials 的单向哈希 (不存明文) |
| status | enum | — | — | active / revoked |
| granted_at | timestamp | W1 | — | 授权时间 |
| revoked_at | timestamp? | — | — | 吊销时间 |

> **粒度**: 每条记录 = 一个 Agent 对一个 Room Definition 版本的授权。Admin 通过 Admin API 管理。
> **校验流程**: request-plugin 先查 verified_agents 内存缓存；cache miss 时回源 Auth Registry 校验 credentials，校验通过写入缓存。

---

## 10. Review ACL (Reviewer 权限真相源)

review-submit / abandon-task 的 403 判定依据。

| 字段 | 类型 | W1 | API | 说明 |
|------|------|-----|-----|------|
| reviewer_id | string | W1 | — | Reviewer 唯一标识 |
| room_definition_id | string | W1 | — | 被授权审核的 Room Definition |
| status | enum | — | — | active / revoked |
| granted_at | timestamp | W1 | — | 授权时间 |

> **判定规则**: reviewer_id 在目标 Task 关联的 room_definition_id 上有 active 记录 → 403 通过。
> **v1 简化**: review_policy.allowed_reviewers 声明授权列表，Admin API 注册 Room 时自动写入 Review ACL。

---

## 11. 不持久化 (实时生成)

| 数据 | 生成方式 | 来源 |
|------|---------|------|
| TaskContract | get-contract 时实时合并 | CellSpec + NodeTemplate + RoomInstance 运行态 |
| ExecutionChain | chain_assembly_xingji 装配 | CellSpec.plan → 运行时可执行链 |
| PathCandidates | entry_xingji 计算 | dispatch_rules + task_type |
| GateResult | quality_control_xingji 检查 | Artifact + CellSpec.quality_checks |
| verified_agents | 内存 cache | request-plugin 缓存，真相源 = Auth Registry (§9)。cache miss 回源校验 |

---

## 12. 幂等键汇总

| 端点 | 幂等键 | 参与字段 | 说明 |
|------|--------|---------|------|
| create-task | 调用方提供 idempotency_key | Task.idempotency_key | — |
| enter-room | enter_room_request_id (调用方提供, required) | RoomInstance 版本维度 | UNIQUE(task_id, revision) 作为并发兜底；Agent 不参与实例身份 |
| submit-artifact | submit_request_id (调用方提供, required) | Artifact 提交维度 | — |
| finish-node | finish_request_id (调用方提供, required) | 节点完成维度 | — |
| resume-instance | resume_request_id (调用方提供, required) | 恢复维度 | — |
| review/submit | review_request_id (调用方提供, required) | ReviewRecord 维度 | — |
| close-task | close_request_id (调用方提供, required) | Task 关闭维度 | — |

> **幂等键统一模式**: 所有写入端点使用调用方提供的幂等键 (required)。服务端不自行计算幂等键。
> **通用冲突规则**: repeat (same key + same body) = 返回缓存结果; conflict (same key + different body) = 422。
> idempotency_key / enter_room_request_id / submit_request_id / finish_request_id / resume_request_id / review_request_id / close_request_id 均为调用方提供。
> UNIQUE(task_id, revision) 作为 enter-room 的并发安全兜底，不参与幂等判定。

---

## 13. Write-Once / Set-Once 不变量验证

以下字段一旦写入不可修改。任何试图修改的操作必须拒绝:

```
Task:
  W1: task_id, task_type, requester_id, idempotency_key, input_payload,
      requested_room_key, created_at
  SO: matched_room_definition_id (null → set → 不可再改)

RoomInstance:
  W1: instance_id, room_definition_id, task_id, requester_id, revision,
      workflow_path, path_resolution, created_at

Seat:
  W1: seat_id, instance_id, created_at

Artifact:
  W1: 全部字段 (新版本 = 新记录)

ReviewRecord:
  W1: 全部字段 (append-only, 新审核 = 新记录)

ExecutionEventLog:
  W1: 全部字段 (append-only)

定义资产 (Room Definition / SkillSpec / CellSpec / NodeTemplate / WorkflowTemplate / Petal):
  W1: 全部字段 (演化 = Workshop 生成新版本记录)
  例外: status 可变 (candidate → stable → deprecated → archived)
```

---

## 14. 真相源边界

明确哪些数据的权威来源在哪里，防止双写不一致:

| 数据 | 权威真相源 | 缓存位置 | 不一致时 |
|------|-----------|---------|---------|
| Task 关联的 instances | RoomInstance 表 (where task_id) | Task.instance_refs | 以 RoomInstance 表为准 |
| Task 当前版本号 | max(RoomInstance.revision where task_id) | Task.current_revision | 以 RoomInstance 为准 |
| Task 评分 | ReviewRecord (最新 round) | Task.score | 以 ReviewRecord 为准 |
| RoomInstance 待执行节点 | workflow_path.steps - completed - current | RoomInstance.pending_nodes | 以推导结果为准 |
| 审核历史 | ReviewRecord (append-only) | Task.current_review_ref (仅最新) | 以 ReviewRecord 为准 |
| 状态迁移历史 | ExecutionEventLog (append-only) | 无 | ExecutionEventLog 是唯一来源 |
| 定义资产版本链 | supersedes_id 链 | 无 | 以 supersedes_id 链为准 |
| Agent 认证状态 | Auth Registry (§9) | verified_agents 内存 cache | cache miss 回源 Auth Registry |
| Reviewer 权限 | Review ACL (§10) | 无 | 以 Review ACL 为准 |
