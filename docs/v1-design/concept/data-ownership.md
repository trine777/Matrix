# 数据归属

> 对齐 concept-model.md。技术栈无关：描述数据层次和归属规则。

---

## 五层数据模型

### Layer 0: Global — 全局资产注册表

| 实体 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| SkillSpec | 全局共享 | Admin / 编译器 | OrganNail 编译产物，版本化不可变 (skill_key + skill_spec_id) |
| CellSpec | 全局共享 | Admin / 显式定义 | 引用 SkillSpec 具体版本，版本化不可变 (cell_key + cell_spec_id) |
| NodeTemplate | 全局共享 | Admin | 引用 CellSpec 具体版本 (main_cell_id)，版本化不可变 |
| WorkflowTemplate | 全局共享 | Admin | 引用 NodeTemplate 具体版本，版本化不可变 |

**版本化规则**: 所有定义资产不可变。新版本 = 新记录 (新 ID)，supersedes_id 链接前代。status: candidate → stable → deprecated → archived。

### Layer 1: Room Definition — 任务世界容器

| 数据 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| room_id | Room | Admin (write-once) | 唯一标识 |
| accepted_task_types | Room | Admin | 意图匹配：接受哪些任务类型 |
| input_schema | Room | Admin | 输入结构定义 |
| workflow_paths | Room | Admin | 路径骨架（复数，支持多路径） |
| capability_bindings | Room | Admin | Cell 级能力绑定 |
| memory_slots | Room | Admin | 局部记忆槽定义 |
| quality_gates | Room | Admin | 质量门槛 |
| output_schema | Room | Admin | 输出结构定义 |
| seat_policy | Room | Admin | 座位策略: {max_seats, allow_takeover, ttl, grace_period} |
| instance_policy | Room | Admin | 实例化策略: {max_retries, max_revision_rounds, max_blocked_duration, human_review_required} |
| review_policy | Room | Admin (optional) | 审核策略: {allowed_reviewers} (仅控制"谁能审"；"是否审"由 instance_policy.human_review_required 决定) |
| dispatch_rules | Room | Admin | 任务类型 → 路径的匹配规则 |
| xingji_specs | Room | Admin | XingJi 声明式规则 |

**核心规则:**
- 只读优先：任何 Agent 读同一份 Room Definition
- RoomInstance 读 Room Definition 但不写 Room Definition
- 运行产物进 Room Definition 必须经过 Workshop 审核升级 (promote)
- Room Definition 演化需无 active RoomInstance

### Layer 2: RoomInstance — 运行容器

| 数据 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| instance_id | RoomInstance | Matrix (write-once) | 创建后不变 |
| room_definition_id | RoomInstance | Matrix (write-once) | 绑定的 Room Definition |
| task_id | RoomInstance | Matrix (write-once) | 关联的 Task |
| requester_id | RoomInstance | Matrix (write-once) | 谁发起/拥有这次任务 |
| seat_bindings | RoomInstance | Matrix | 执行绑定 (seat_id, agent_id, status) |
| path_resolution | RoomInstance | entry_xingji | 路径选择审计 (selected, candidates, trace, reason, override) |
| current_node | RoomInstance | Matrix (每次推进) | 当前执行节点 |
| completed_nodes | RoomInstance | Matrix | 已完成节点列表 |
| intermediate_artifacts | RoomInstance | Agent (执行中) | 过程产物，per node |
| assembled_context | RoomInstance | context_fetch_xingji | 装配的执行上下文 |
| local_memory | RoomInstance | Agent / Matrix | 任务局部记忆 |
| gate_status | RoomInstance | quality_control_xingji | 质量门控状态 |
| final_deliverables | RoomInstance | Matrix (确认时) | 最终输出 |
| revision | RoomInstance | Matrix (write-once) | 第几次实例化 (reject 后 revision++) |
| lifecycle_status | RoomInstance | Matrix | created/running/blocked/retrying/completed/failed/archived |
| resumable | RoomInstance | Matrix | blocked 时是否允许 resume (R18 设 true) |
| blocked_reason | RoomInstance | Matrix | blocked 原因 (agent_lost / context_unavailable) |
| blocked_at | RoomInstance | Matrix | 进入 blocked 的时间 |
| failure_reason | RoomInstance | Matrix | failed 原因 (blocked_timeout / resume_hard_failure / fail_exhausted) |

### Layer 3: Task — 业务治理

| 数据 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| TaskIdentity | Task | Matrix (write-once) | 创建后不变 |
| TaskLifecycle | Task | Matrix (每次转换) | 业务状态机实时更新 |
| input | Task | 调用方 (创建时) | 外部输入 (task_type, intent_hint 等) |
| instance_refs | Task | Matrix | 派生缓存 (真相源 = RoomInstance 表 where task_id) |
| current_review_ref | Task | Matrix | 指向最新 ReviewRecord.review_id |
| ReviewRecord | Task 关联 | Reviewer | append-only 审核记录 (review_id, round, decision, score, feedback) |
| output | Task | Matrix (确认时) | RoomInstance deliverables 的子集 |
| logs | Task | Agent + Matrix | 执行日志 |

**核心规则:**
- Task 是业务治理状态机的载体
- Review 挂在 Task 上
- 一个 Task 可生成一个或多个 RoomInstance
- Task 结束即归档

### Layer 4: Session — 共享上下文（可选）

| 数据 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| session_identity | Session | Matrix | 身份 + scope + task_refs |
| shared_memory | Session | Agent / Pipeline | 跨 Task 共享 |
| context | Session | 调用方 | 项目级上下文 |
| cache | Session | Agent | 临时缓存 |
| retrospective | Session | Agent/Reviewer 产生, Matrix 挂载 | 累积回顾 |

**核心规则:**
- 不是默认创建
- 单 Task 单 Room 不需要 Session
- Room Definition 不知道 Session 的存在

---

## Seat 数据 (运行承载层，附属于 RoomInstance)

| 数据 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| seat_id | Seat | Matrix | RoomInstance 内的执行插槽 |
| agent_id | Seat | Matrix | 当前占据的 Agent |
| status | Seat | Matrix | idle/reserved/occupied/heartbeat_lost(瞬态)/released/recycled |
| lease_generation | Seat | Matrix | 每次 reserve/occupy 递增，heartbeat 必须匹配，防陈旧心跳 |
| lease_ttl | Seat | Matrix | 心跳超时 |
| grace_period | Seat | Matrix | heartbeat_lost 宽限期，超时自动转 released |

---

## Workshop 数据 (演化层)

| 数据 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| feedback_records | Workshop | 运行时记录 | failure_flags, retry_counts, quality_scores |
| candidate_versions | Workshop | Workshop engine | 演化候选 (Cell/Skill/Workflow) |
| promotion_log | Workshop | Admin (审批) | 升级审计记录 |
| petal_registry | Workshop | Admin | Cell 家族分组与版本化 |

---

## Auth & ACL (认证与权限)

| 数据 | 归属 | 写入者 | 规则 |
|------|------|--------|------|
| Auth Registry | 全局 | Admin | Agent 认证真相源: agent_id + room_definition_id + credential_hash + status (active/revoked) |
| Review ACL | 全局 | Admin (注册 Room 时自动写入) | Reviewer 权限真相源: reviewer_id + room_definition_id + status (active/revoked) |
| verified_agents | 内存 cache | Matrix (request-plugin) | Auth Registry 的运行时缓存，cache miss 回源校验 |

---

## 临时数据（不持久化）

| 数据 | 生成方式 | 说明 |
|------|---------|------|
| TaskContract | Agent 请求 contract 时实时合并 | CellSpec + NodeTemplate + RoomInstance 运行态 → Agent 唯一接口 |
| ExecutionChain | chain_assembly_xingji 实时装配 | CellSpec → 本次运行的可执行链 |
| PathCandidates | entry_xingji 实时计算 | dispatch_rules → 候选路径集 |
| GateResult | quality_control_xingji 实时检查 | 质量门控结果 |

### 持久化审计记录 (append-only)

| 数据 | 写入者 | 说明 |
|------|--------|------|
| ExecutionEventLog | Matrix (状态机/XingJi) | 所有状态迁移和执行事件，治理可解释性 |
| ReviewRecord | Reviewer | 审核历史，每轮审核一条记录 |

---

## 不可变性

| 对象 | 规则 |
|------|------|
| Artifact.content | 一旦 submit 不可修改（新版本 = 新 artifact）|
| 转换表 | 代码级冻结，运行时不可修改 |
| closed Task | 不可回退到任何前序状态 |
| completed RoomInstance | 不可回退到 running |
| TaskIdentity | 创建后不变 |
| RoomInstance.room_definition_id | 创建后不变 |

---

## 三刀判定测试

| 问题 | 是 | 否 |
|------|------|------|
| 换一个 Task 进同一个 Room，它还一样吗？ | → Room Definition 层 | → RoomInstance 或 Task |
| 关掉这个 Task，它还值得保留吗？ | → Session 或 Room Definition | → Task 或 RoomInstance |
| 它需要 Workshop 审核才能成为房间默认知识吗？ | → 先留 RoomInstance/Task | → 可直接属于 Room Definition |

---

## 守卫者（校验机制）

| 守卫者 | 检查内容 |
|--------|---------|
| **context_ownership_linter** | 字段放错层、运行态污染 Room Definition、共享态误放 RoomInstance |
| **binding_resolver** | Cell/Skill 引用完整性、依赖图无环 |
| **promote_to_room** | Workshop 产物升级到 Room Definition 的安全性、不跳过审核 |
| **conveyor_contract_checker** | Cell 间、Node 间 schema 兼容性 |
| **path_resolution_auditor** | 路径选择审计完整性、entry_xingji 未发明路径 |
