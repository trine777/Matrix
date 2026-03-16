# 持久化模型

> 每个实体、每个字段的分类: 持久化/派生/临时。
> 标注: 不可变 (W1=write-once)、幂等键参与 (IK)、外部 API 可见 (API)。

---

## 1. Room Definition

全部持久化，write-once (演化走 Workshop，生成新版本)。

| 字段 | 类型 | W1 | API | 说明 |
|------|------|-----|-----|------|
| room_id | string | W1 | API | 唯一标识 |
| accepted_task_types | [string] | W1 | API | 意图匹配 |
| input_schema | object | W1 | API | 输入结构 |
| workflow_paths | [object] | W1 | API | 路径骨架 (复数) |
| capability_bindings | [object] | W1 | — | Cell 级绑定 |
| memory_slots | [object] | W1 | — | 记忆槽定义 |
| quality_gates | [object] | W1 | — | 质量门槛 |
| output_schema | object | W1 | API | 输出结构 |
| seat_policy | object | W1 | — | 座位策略 |
| instance_policy | object | W1 | — | 实例化策略 |
| review_policy | object? | W1 | — | 审核策略 (optional) |
| dispatch_rules | [object] | W1 | — | 任务类型→路径规则 |
| xingji_specs | [object] | W1 | — | XingJi 声明式规则 |
| archived | boolean | — | API | 可变，归档标记 |

---

## 2. Task

identity 不可变，lifecycle 可变。

| 字段 | 类型 | 持久化 | W1 | IK | API | 说明 |
|------|------|--------|-----|-----|-----|------|
| task_id | string | 持久化 | W1 | — | API | 唯一标识 |
| room_definition_id | string | 持久化 | W1 | — | API | 创建时冻结 |
| task_type | string | 持久化 | W1 | IK | API | 创建时冻结 |
| requester_id | string | 持久化 | W1 | — | API | 谁发起 |
| idempotency_key | string | 持久化 | W1 | — | — | 调用方提供 |
| intent_hint | string? | 持久化 | W1 | — | — | 意图提示 |
| input_payload | object | 持久化 | W1 | — | API | 外部输入 |
| status | enum | 持久化 | — | — | API | 当前状态 (业务治理) |
| instance_refs | [string] | 持久化 | — | — | API | 关联的 RoomInstance ID 列表 |
| current_revision | integer | 持久化 | — | — | API | 当前版本号 |
| review | object? | 持久化 | — | — | API | 审核结果 |
| score | number? | 持久化 | — | — | API | 评分 |
| created_at | timestamp | 持久化 | W1 | — | API | 创建时间 |
| updated_at | timestamp | 持久化 | — | — | API | 最后更新 |

---

## 3. RoomInstance

identity 不可变，path/runtime/quality 可变。

| 字段 | 类型 | 持久化 | W1 | IK | API | 说明 |
|------|------|--------|-----|-----|-----|------|
| instance_id | string | 持久化 | W1 | IK | API | 唯一标识 |
| room_definition_id | string | 持久化 | W1 | — | API | 绑定的 Room Definition |
| task_id | string | 持久化 | W1 | — | API | 关联的 Task |
| requester_id | string | 持久化 | W1 | — | API | 谁发起 |
| revision | integer | 持久化 | W1 | — | API | 第几次实例化 |
| workflow_path | string | 持久化 | W1 | — | API | enter-room 时选定，冻结 |
| current_node | string | 持久化 | — | — | API | 当前执行节点 |
| completed_nodes | [string] | 持久化 | — | — | API | 已完成节点 |
| pending_nodes | [string] | 持久化 | — | — | — | 待执行节点 |
| retry_count | integer | 持久化 | — | — | API | 当前节点重试次数 |
| status | enum | 持久化 | — | — | API | 生命周期状态 |
| path_resolution | object | 持久化 | W1 | — | API | 路径选择审计 (完整) |
| local_memory | object | 持久化 | — | — | — | 任务局部记忆 |
| gate_status | object | 持久化 | — | — | — | 质量门控状态 |
| flags | [string] | 持久化 | — | — | — | 运行标记 |
| score | number? | 持久化 | — | — | — | 质量分 |
| created_at | timestamp | 持久化 | W1 | — | API | 创建时间 |
| updated_at | timestamp | 持久化 | — | — | API | 最后更新 |

---

## 4. Seat

附属于 RoomInstance。

| 字段 | 类型 | 持久化 | W1 | API | 说明 |
|------|------|--------|-----|-----|------|
| seat_id | string | 持久化 | W1 | API | 唯一标识 |
| instance_id | string | 持久化 | W1 | — | 所属 RoomInstance |
| agent_id | string? | 持久化 | — | API | 当前占据的 Agent |
| status | enum | 持久化 | — | API | idle/reserved/occupied/heartbeat_lost/released/recycled |
| ttl | integer | 持久化 | — | — | 心跳超时 (秒) |
| grace_period | integer | 持久化 | — | — | heartbeat_lost 宽限期 (秒) |
| last_heartbeat | timestamp | 持久化 | — | — | 最后心跳时间 |
| created_at | timestamp | 持久化 | W1 | — | 创建时间 |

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
| created_at | timestamp | 持久化 | W1 | — | API | 创建时间 |

---

## 6. 全局注册资产

### SkillSpec

| 字段 | 类型 | 持久化 | W1 | 说明 |
|------|------|--------|-----|------|
| skill_id | string | 持久化 | — | 唯一标识 (同 ID 幂等覆盖) |
| name | string | 持久化 | — | 名称 |
| skeleton | object | 持久化 | — | formula, state_chain, topology, atoms |
| expression | object | 持久化 | — | templates, style |
| constraints | object | 持久化 | — | input, output, completion |
| registered_at | timestamp | 持久化 | — | 注册时间 |

### CellSpec

| 字段 | 类型 | 持久化 | W1 | 说明 |
|------|------|--------|-----|------|
| cell_id | string | 持久化 | — | 唯一标识 (同 ID 幂等覆盖) |
| goal | string | 持久化 | — | 短程目标 |
| input_schema | object | 持久化 | — | 输入结构 |
| output_schema | object | 持久化 | — | 输出结构 |
| skill_refs | [string] | 持久化 | — | 引用的 SkillSpec |
| plan | object | 持久化 | — | CellPlan 编排 |
| retry_policy | object | 持久化 | — | 重试策略 |
| exit_conditions | object | 持久化 | — | 退出条件 |
| quality_checks | object? | 持久化 | — | 质量检查 |
| fallback_policy | object? | 持久化 | — | 回退策略 |
| registered_at | timestamp | 持久化 | — | 注册时间 |

### NodeTemplate

| 字段 | 类型 | 持久化 | W1 | 说明 |
|------|------|--------|-----|------|
| node_id | string | 持久化 | — | 唯一标识 |
| name | string | 持久化 | — | 名称 |
| node_type | enum | 持久化 | — | production/validation/alignment |
| main_cell_id | string | 持久化 | — | 绑定的 Cell |
| fallback_cell_id | string? | 持久化 | — | 备用 Cell |
| output_required_fields | [string] | 持久化 | — | 输出必须字段 |
| registered_at | timestamp | 持久化 | — | 注册时间 |

### WorkflowTemplate

| 字段 | 类型 | 持久化 | W1 | 说明 |
|------|------|--------|-----|------|
| workflow_id | string | 持久化 | — | 唯一标识 |
| name | string | 持久化 | — | 名称 |
| steps | [object] | 持久化 | — | 有序节点列表 (position, node_id, is_final) |
| registered_at | timestamp | 持久化 | — | 注册时间 |

---

## 7. 不持久化 (实时生成)

| 数据 | 生成方式 | 来源 |
|------|---------|------|
| TaskContract | get-contract 时实时合并 | CellSpec + NodeTemplate + RoomInstance 运行态 |
| ExecutionChain | chain_assembly_xingji 装配 | CellSpec.plan → 运行时可执行链 |
| PathCandidates | entry_xingji 计算 | dispatch_rules + task_type |
| GateResult | quality_control_xingji 检查 | Artifact + CellSpec.quality_checks |
| verified_agents | 内存 set | request-plugin 记录，进程重启丢失 |

---

## 8. 幂等键汇总

| 端点 | 幂等键 | 参与字段 |
|------|--------|---------|
| create-task | 调用方提供 idempotency_key | Task.idempotency_key |
| enter-room | hash(room_id + task_id + agent_id) | RoomInstance.room_definition_id + task_id, Seat.agent_id |
| submit-artifact | hash(instance_id + node_id + revision) | Artifact.instance_id + node_id + artifact_revision |
| finish-node | hash(instance_id + step_index) | RoomInstance.instance_id + current_node position |
| review/submit | hash(task_id + decision + round) | Task.task_id + review decision + revision |

---

## 9. Write-Once 不变量验证

以下字段一旦写入不可修改。任何试图修改的操作必须拒绝:

```
Task: task_id, room_definition_id, task_type, requester_id, idempotency_key, input_payload, created_at
RoomInstance: instance_id, room_definition_id, task_id, requester_id, revision, workflow_path, path_resolution, created_at
Seat: seat_id, instance_id, created_at
Artifact: 全部字段 (新版本 = 新记录)
Room Definition: 全部字段 (演化 = Workshop 生成新版本)
```
