# Matrix v1 概念模型

> 所有架构决策的正式定稿。技术栈无关。
> 前身: Demo (Python/FastAPI/文件系统)
> 本版本: v1 — 首个通用化生产版本，意图驱动

---

## 1. 系统身份

```
nature: execution_governance_runtime
identity: "Matrix 是房间的规则书，不是房间里干活的人"
is:  状态机 + 结构验证 + 流程控制 + 能力路由 + Room Instance 管理
not: 任务执行器 / 内容评判者 / Agent 运行时 / 数据管道
```

一句话: Matrix v1 是一个以 Room Definition 为静态容器、以 Room Instance 为运行实体、以 Workflow 为骨架、以 Node 为局部动作、以 XingJi 为能力路由、并将运行与演化严格分离的通用任务治理系统。

---

## 2. 设计原则

```yaml
principles:
  - room_is_definition                      # 房间是定义，不是实例
  - instance_is_runtime                     # 实例才是运行时
  - task_enters_room_but_does_not_generate  # Task 只触发绑定和执行
  - runtime_only_binds_and_executes         # 运行层不创建 workflow/node
  - runtime_and_evolution_separated         # 运行与演化严格分离
  - fixed_skeleton_variable_organs          # 固定骨架，可变器官
  - stable_definition_dynamic_instance      # 稳定定义，动态实例
  - simple_surface_complex_interior         # 外简内丰
  - path_first_feature_second              # 路径优先，功能其次
  - capability_hidden_contract_visible      # 能力隐藏，契约可见
  - quality_gate_required                   # 质量门控必须
  - local_memory_scoped                     # 记忆局部化
  - feedback_recycled_not_mixed             # 反馈回收不混入
```

---

## 3. 核心对象

### 3.1 运行时主链 (Runtime Dispatch Chain)

```
Workflow → Node → Cell → Skill
```

| 对象 | 本质 | 职责 | 调度 |
|------|------|------|------|
| Room (Definition) | task_world_container | 容纳能力簇、路径骨架、记忆槽、质量门槛、输出协议 | 持有 Workflow |
| Workflow | path_skeleton | 任务在房间中的阶段推进结构 | 调度 Node |
| Node | local_action_unit | 阶段级动作："这一步要完成什么" | 调度 Cell |
| Cell | minimal_runnable_block | 短程目标的最小运行块："这一步内部怎么跑" | 编排 Skill |
| Skill (SkillSpec) | executable_standard_unit | 原子执行单元："具体动作怎么标准化完成" | 原子执行 |

### 3.2 运行时伴随层 (Runtime Companion)

| 对象 | 本质 | 职责 |
|------|------|------|
| RoomInstance | runtime_container | 承载本次任务的状态、路径绑定、中间产物、记忆、输出 |
| Task | work_request | 业务工作请求，业务治理状态机的载体 |
| Seat | execution_slot | 执行插槽，承载 Agent 的占座/心跳/释放 |
| Agent | seat_occupant | 占据 Seat 的执行体 |
| XingJi | capability_routing_method | 能力路由与推进方法 |

### 3.3 定义 / 工坊层 (Definition / Workshop)

| 对象 | 本质 | 职责 |
|------|------|------|
| OrganNail | raw_capability_unit | 能力原材 / 标准件 |
| CellSpec | cell_definition | Cell 的显式定义 (goal + skill_plan + constraints) |
| Petal | cell_family_packaging_unit | 一簇相关 Cell 的组织与发布单元 (不进 runtime 主链) |
| NodeTemplate | node_definition | Node 的模板，绑定 main_cell_id |
| WorkflowTemplate | workflow_definition | Workflow 的模板 |
| Workshop | evolution_engine | 吸收反馈、演化能力、产出候选版本 |

---

## 4. Room 模型

### 4.1 固定槽位 (7 slots)

```yaml
room_slots:
  input_slot:      任务输入
  path_slot:       路径骨架 (workflow_paths)
  capability_slot: 能力绑定 (cells → skills)
  state_model_slot: 状态机与生命周期定义
  output_slot:     输出协议
  memory_slot:     局部记忆
  quality_slot:    质量门槛
```

房间不是功能集合，而是围绕任务态构造的标准运行容器。

### 4.2 三层表面

```yaml
surfaces:
  user_surface:     # 用户看到的
    - task_entry
    - minimal_inputs
    - visible_outputs
    - next_action
  runtime_surface:  # 运行时
    - path_binding
    - state_transition
    - intermediate_context
    - retry_and_rollback
  workshop_surface: # 演化层
    - capability_upgrade
    - path_refactor
    - quality_rule_evolution
    - candidate_to_stable_promotion

principle: external_simple_internal_layered
```

### 4.3 最小通用房间协议

```yaml
required_fields:          # 满足即可进入 Matrix v1 治理体系
  - room_id               # 唯一标识
  - accepted_task_types   # 意图匹配 — 接受哪些任务类型
  - input_schema          # 输入结构
  - workflow_paths        # 路径骨架 (复数 — 支持多路径)
  - capability_bindings   # 能力绑定 (cell 级)
  - memory_slots          # 记忆槽定义
  - quality_gates         # 质量门槛
  - output_schema         # 输出结构
  - seat_policy           # 座位策略 (详见下方 v1 字段定义)
  - instance_policy       # 实例化策略 (详见下方 v1 字段定义)

optional_fields:
  - review_policy         # 审核策略 (是否需要, 角色, 条件)
```

#### seat_policy v1 字段

```yaml
seat_policy:
  max_seats: integer          # v1 固定 1 (单 Seat per RoomInstance)
  allow_takeover: boolean     # 是否允许另一 Agent 通过 resume-instance 接手 blocked 实例
  ttl: integer                # Seat heartbeat TTL (秒, 默认 300)
  grace_period: integer       # heartbeat_lost 宽限期 (秒, 默认 30)
```

#### instance_policy v1 字段

```yaml
instance_policy:
  max_retries: integer              # 单节点最大重试次数 (默认 3)
  max_revision_rounds: integer      # Task 最大 revision 轮次 (默认 3)
  max_blocked_duration: integer     # blocked 最大持续时间 (秒, 超时触发 R19, 默认 3600)
  human_review_required: boolean    # is_final 完成后是否需要人工审核 (true → T5a, false → T5b)
```

#### review_policy v1 字段

```yaml
review_policy:                        # optional — 仅控制"谁能审"，不控制"是否审"
  allowed_reviewers: [string]         # 有权审核该 Room 下 Task 的 reviewer_id 列表
```

> **职责分离**: `instance_policy.human_review_required` 决定是否进入人工审核 (T5a/T5b 分流的唯一依据)。`review_policy` 仅决定谁有权执行审核。两者正交：human_review_required=true 但 review_policy 缺失 → 系统报错 (注册时校验)。human_review_required=false → review_policy 不生效。
> **v1 简化**: reviewer 权限由 review_policy.allowed_reviewers 声明。Admin 注册 Room 时自动写入 Review ACL (persistence §10)。review-submit 的 403 判定 = reviewer_id 在 Review ACL 中有 active 记录。

### 4.4 Room 定义层 vs 运行层

```yaml
definition_layer:
  creates:
    - workflow_templates
    - node_templates
    - capability_bindings
    - memory_schema
    - quality_gates

runtime_layer:
  creates:
    - room_instance
  binds:
    - task
    - chosen_path
    - input_payload
    - local_context
  forbidden:
    - create_new_workflow
    - create_new_node
    - mutate_room_definition_directly
```

---

## 5. Node → Cell → Skill 绑定

### 5.1 NodeTemplate 字段

```yaml
NodeTemplate:
  node_id: string
  main_cell_id: string         # required — 绑定 Cell，不绑定 Skill
  fallback_cell_id: string     # optional
  cell_entry_policy: object    # optional
  # main_skill_id: REMOVED     # v1 不再直接绑定 Skill
```

规则:
- 即使只需一个 Skill，也包装成单 Skill Cell
- 结构统一，不搞双轨制

### 5.2 CellSpec 字段

```yaml
CellSpec:
  cell_id: string
  goal: string                  # 短程目标描述
  input_schema: object
  output_schema: object
  skill_refs: [skill_id]        # 引用的 SkillSpec 列表
  plan: CellPlan                # 内部编排
  retry_policy: object
  exit_conditions: object
  quality_checks: object        # optional
  fallback_policy: object       # optional
  merge_policy: object          # optional — 用于并行汇聚
```

### 5.3 Cell 内部编排 (CellPlan)

```yaml
allowed_primitives:
  - sequential_steps:        A → B → C
  - bounded_parallel_merge:  "[A || B] → merge → C"  # 单层并行 + 汇聚
  - conditional_exit:        "if pass → continue | if fail → fallback | if no_signal → exit"
  - bounded_internal_retry:  "retry N times | retry with revised input"

forbidden:
  - arbitrary_dag            # 不允许自由图
  - nested_workflow          # Cell 内不能再挂 Workflow
  - unbounded_loop           # 不允许无界循环

boundary_rule: >
  如果一个 Cell 需要多分叉长期回流、多阶段复杂重组，
  应拆成多个 Cell，由 Workflow/Node 层编排。
```

---

## 6. 状态机

### 6.1 Task 状态机 (业务治理层)

```
created → accepted → assigned → in_progress → pending_review → approved → closed
                                     ↓                            ↓
                                   failed                      rejected → (restart)
```

- Task 是业务工作请求的状态载体
- Task 创建时冻结 task_type (W1)。Room 通过 requested_room_key 或 room_definition_id 指定，matched_room_definition_id 在 room-match 时 set-once
- workflow_path 冻结在 RoomInstance（enter-room 时选定）
- Review 挂在 Task 上 (通过 ReviewRecord append-only 记录，Task 持有 current_review_ref)
- rejected 瞬态回到 accepted，Agent 重新 enter-room 创建新 RoomInstance (revision++, 重新 path dispatch)。enter-room 是创建 RoomInstance 的唯一入口
- 终态: closed (唯一正常终态) 和 failed (唯一失败终态)。failed 不再转 closed
- T5 分流: human_review_required → pending_review (T5a), !human_review_required → 直接 approved (T5b, 创建 auto ReviewRecord)
- Task abandon 不直接操作 Seat，通过 RoomInstance 级联释放

### 6.2 RoomInstance 生命周期 (运行层)

```
created → running → completed → archived
  ↓  ↓       ↓  ↑
  ↓  blocked ←  ↓
  ↓    ↓  ↑     ↓
  ↓  retrying   ↓
  ↓    ↓        ↓
  → failed → archived
```

- created/retrying 均有失败出口 (chain_assembly/context_fetch 失败)，不存在卡死状态
- completed/failed 为准终态，仅可归档 → archived (真正终态)
- RoomInstance 管"这次房内执行跑到哪了"
- 一个 Task 可以生成一个或多个 RoomInstance
- RoomInstance 完成后，Task 进入 pending_review / approved / rejected / failed

### 6.3 Seat 状态机 (执行承载层)

```
idle → reserved → occupied → released → recycled
                     ↓
               heartbeat_lost → released
```

- Runtime 内部状态机，不在业务层暴露
- 一个 RoomInstance 可有 1..n 个 Seat
- 一个 Seat 同一时刻占据 0..1 个 Agent
- heartbeat_lost 是瞬态状态（不是事件），有可配置宽限期，超时自动转 released

### 6.4 三机关系

```yaml
relations:
  - Task (1) → creates → RoomInstance (1..n)
  - RoomInstance (1) → holds → Seat (1..n)
  - Seat (1) → occupied_by → Agent (0..1)
  - Task.state = business_governance
  - RoomInstance.lifecycle = runtime_execution
  - Seat.state = execution_carrier
```

---

## 7. XingJi (行技)

### 7.1 定义

```
XingJi = 驱动 Cell / Skill 在 Room / Workflow / 多房间 handoff 中
         调用、串联、切换、衔接、回退、回流的行动技法与路由法则。
注: Petal 在 v1 中属于 Workshop 组织层，不属于 runtime 调度对象。
```

### 7.2 与状态机的关系: 正交

```yaml
orthogonal_partnership:
  state_machine: WHEN — 什么时候可以做什么，允许什么转换
  xingji:        HOW  — 被允许做时，能力怎么路由和执行

rules:
  - xingji_must_not_mutate_state_directly
  - xingji_emits_execution_events
  - state_machine_consumes_events_and_decides_transitions

analogy: 状态机是法，XingJi 是行。法决定边界，行决定推进。
```

### 7.3 Execution Events (XingJi → 状态机)

```yaml
events:
  - context_ready
  - cell_chain_built
  - gate_passed
  - gate_failed
  - retry_requested
  - blocked_reason_detected
  - output_emitted

consumption_examples:
  - "running + gate_failed → retrying"
  - "running + blocked_reason_detected → blocked"
  - "retrying + gate_passed → running"
  - "running + output_emitted → completed"
```

### 7.4 双层结构

```yaml
layers:
  XingJiSpec:      # 声明式，定义在 Room Definition
    - 什么时候取上下文
    - 什么时候切模式
    - 什么时候回退
    - 哪些 quality gate 阻断输出

  XingJiOperator:  # 可执行，Matrix runtime 实现
    - assemble_chain
    - fetch_context
    - enforce_gate
    - do_rollback
    - trigger_feedback_return

  AgentAdaptation: # Agent SDK 层
    - 当前执行上下文
    - 当前约束
    - 当前模式标签
    - 允许动作范围
```

### 7.5 七种类型 & v1 范围

| 类型 | 职责 | v1 |
|------|------|----|
| entry_xingji | 入房路由，多路径选择 | **必须实现** |
| context_fetch_xingji | 节点执行前上下文获取 | **必须实现** |
| chain_assembly_xingji | CellSpec → runtime execution chain | **必须实现** |
| quality_control_xingji | 质量门控 | **必须实现** |
| mode_switch_xingji | 模式切换 | 留接口，简实现 |
| feedback_return_xingji | 反馈回流 | 留接口，简记录 |
| batch_execution_xingji | 批量执行 | 延后 |

chain_assembly_xingji 与 CellSpec 的分工:
- CellSpec 定义"静态 plan" (哪些 Skill、顺序、重试、退出)
- chain_assembly_xingji 把 plan 装配成本次运行的可执行链 (实例化、接线、fallback)

---

## 8. 多路径选择 (意图驱动核心)

### 8.1 两层路由

**A. Room 指定 (调用方负责)**

```
v1: 调用方通过 requested_room_key 或 room_definition_id 显式指定 Room
    系统验证 task_type ∈ Room.accepted_task_types，不做自动匹配
    两者都未指定 → 422
```

accepted_task_types 用于验证调用方选择的 Room 是否接受该 task_type，不用于系统自动选房。

> **v2 展望**: 未来可能支持 Global Room Matching (系统根据 task_type / intent_hint 自动选候选 Room)。v1 先收敛为调用方指定。

**B. In-Room Path Dispatch (系统负责)**

```
Step 1: Room 的 dispatch_rules 生成候选 paths
Step 2: 调用方 path_hint 作为偏好 (非强制)
Step 3: entry_xingji 在候选集内评分选择
Step 4: 结果写入 RoomInstance.path_resolution
```

### 8.2 调用方输入

```yaml
allowed:
  - task_type         # 任务类型
  - intent_hint       # 意图提示 (optional)
  - path_hint         # 路径偏好 (optional)
  - priority_hint     # 优先级 (optional)

forbidden:
  - workflow_path_id  # 调用方不应直接指定内部路径 ID (除非特权调试)
```

### 8.3 审计记录

```yaml
RoomInstance.path_resolution:
  selected_path: string
  candidate_paths: [string]
  dispatch_trace: object
  hint_used: boolean
  entry_xingji_trace: object
  override_used: boolean
  selection_reason: string
```

路径选择权属于 Room Definition；entry_xingji 只负责在被允许的空间内解析，不负责发明路径。

---

## 9. 编译管线

```yaml
pipeline:
  stage_1_atomic:
    input: OrganNail YAML
    output: SkillSpec
    method: compile (可自动)

  stage_2_composition:
    input: 显式 CellSpec 定义 (引用 SkillSpec)
    output: CellSpec (validated + materialized)
    method: 显式定义为主，编译器辅助校验
    rule: 编译器可建议分组，但不是 Cell 边界的权威来源

  stage_3_binding:
    input: CellSpec + NodeTemplate + WorkflowTemplate
    output: Room Definition
    flow:
      - NodeTemplate 绑定 main_cell_id
      - Workflow 组装 NodeTemplate
      - Room 绑定 Workflow
```

Cell 边界是语义边界，需显式定义。编译器负责校验、补全、生成运行材料。

---

## 10. Room Instance Schema

```yaml
RoomInstance:
  identity:
    instance_id: string
    room_definition_id: string
    task_id: string
    requester_id: string         # 谁发起/拥有这次任务
    revision: integer            # 第几次实例化 (reject 后 revision++)

  seat_bindings:                 # 执行绑定 (与 identity 分离)
    - seat_id: string
      agent_id: string
      status: string              # idle/reserved/occupied/heartbeat_lost/released/recycled

  input:
    input_payload: object

  path:
    workflow_path: string
    current_node: string
    completed_nodes: [string]
    pending_nodes: [string]      # 派生: workflow_path.steps - completed - current
    path_resolution:             # 选择审计 (完整字段)
      selected_path: string
      candidate_paths: [string]
      dispatch_trace: object
      hint_used: boolean
      entry_xingji_trace: object
      override_used: boolean
      selection_reason: string

  runtime_context:
    intermediate_artifacts: object
    assembled_context: object
    retry_count: integer         # 当前节点重试次数

  local_memory:
    task_local_memory: object
    room_local_cache: object

  quality:
    gate_status: object
    flags: [string]

  output:
    final_deliverables: object

  lifecycle:
    status: enum [created, running, blocked, retrying, completed, failed, archived]
    resumable: boolean           # blocked 时是否允许 resume (R18 设 true)
    blocked_reason: string?      # blocked 原因 (agent_lost / context_unavailable)
    blocked_at: timestamp?       # 进入 blocked 的时间 (用于 blocked_duration 计算)
    failure_reason: string?      # failed 原因 (blocked_timeout / resume_hard_failure / fail_exhausted)
```

---

## 11. TaskContract (Agent 唯一接口)

TaskContract 是 Agent 在每个节点执行时收到的唯一契约。由 Matrix 实时生成，不持久化。

```yaml
TaskContract:
  # 身份
  task_id: string
  instance_id: string
  room_definition_id: string

  # 当前节点
  current_node:
    node_id: string
    node_type: enum [production, validation, alignment]
    position: integer               # 在 workflow 中的位置
    is_final: boolean

  # Cell 执行契约 (核心)
  cell:
    cell_id: string
    goal: string                    # 短程目标描述
    input_schema: object
    output_schema: object
    skill_refs: [skill_id]
    plan: CellPlan                  # 编排结构 (顺序/并行/条件/重试)
    retry_policy: object
    exit_conditions: object
    quality_checks: object          # optional

  # 输入
  input:
    task_input: object              # Task 创建时的外部输入
    upstream_artifacts: object      # 上游节点产出 (context_fetch_xingji 装配)
    assembled_context: object       # 额外上下文 (RAG/search 等)

  # 约束
  constraints:
    output_required_fields: [string]
    artifact_type: string
    allowed_tools: [string]         # v1: Agent 直接调用，Matrix 不代理
    allowed_scripts: [string]       # v1: Agent 直接调用，Matrix 不代理
    max_retries: integer

  # 运行时 (只读)
  runtime:
    current_retry: integer
    artifact_revision: integer
    workflow_path: string
    mode_label: string              # mode_switch_xingji 提供
```

生成规则:
- 每次 Agent 请求 contract 时实时合并: CellSpec + NodeTemplate + RoomInstance 运行态
- Agent 只看 TaskContract，不直接访问 Room/RoomInstance/Seat
- TaskContract 是 Plugin API 的核心响应结构

---

## 12. 运行规则

### 12.1 不变量

```yaml
invariants:
  structural:
    - definition_static_runtime_dynamic
    - node_must_bind_cell_not_skill_directly
    - cell_must_not_contain_nested_workflow
    - petal_must_not_appear_in_runtime_dispatch_chain
    - every_executable_node_must_bind_a_cell
    - single_skill_nodes_use_single_skill_cells

  runtime:
    - task_specific_data_stays_in_instance
    - quality_gate_controls_progression
    - rollback_happens_within_instance
    - feedback_can_flow_out_but_not_pollute_definition

  state_xingji:
    - xingji_must_not_mutate_state_directly
    - xingji_emits_events_state_machine_consumes

  path:
    - entry_xingji_cannot_invent_undefined_paths
    - caller_should_not_depend_on_internal_path_id
```

### 12.2 控制逻辑

```yaml
control_sequence:
  - bind_before_run
  - route_before_execute
  - check_before_output
  - archive_after_completion
```

---

## 13. Workshop (演化层)

```yaml
workshop:
  timing: async_offline_primary
  runtime_feedback: online_record_only
  promotion: human_or_semiauto_in_v1

  runtime_records:
    - failure_flags
    - repeated_retries
    - low_quality_score
    - agent_override_events

  workshop_flow:
    - absorb_feedback
    - cluster_failures
    - produce_candidate
    - evaluate_candidate
    - promote_to_stable   # v1: 需要人工审批

  management_unit: Petal  # Cell 家族的组织与版本化
```

Workshop 负责慢生长，不负责运行时变形。

---

## 14. 四层边界

| 层 | 拥有 | 委托 | 禁止 |
|----|------|------|------|
| **Matrix** | 状态机、结构验证、流程控制、XingJi 执行、RoomInstance 管理 | 内容→Agent+Skill, 质量→Reviewer | 修改 Artifact 内容、绕过状态机、无契约跨 Room 直接共享运行态数据 (允许通过 Output Contract / Task Handoff 受控传递) |
| **Skill/Cell** | 领域知识、内容约束、认知骨架、执行模板、完成标准 | 执行→Agent, 验证→Matrix | 引用运行时状态、指定 Agent 实现 |
| **Agent** | Prompt 构建、LLM 调用、输出解析、格式合规 | 约束→Skill, 流程→Matrix, 存储→Matrix | 添加内容约束、直接访问 Room/Seat、自行判断通过/失败 |
| **External (Blocking)** | Human Reviewer: 审核决策 | — | 影响 Task 状态 (pending_review → approved/rejected)，不是 fire-and-forget |
| **External (Non-blocking)** | 记忆系统、上下文工具、旁路通知 | — | 失败不影响任务状态 (fire-and-forget) |

质量公式: `质量 = 模型能力 × Skill约束 × 协议层质量`

---

## 15. 对象层级总览

```yaml
hierarchy:
  formula:
    - OrganNail:     回答"能做什么" (what_can_be_done)
    - Skill:         回答"怎么标准执行一个动作" (how_one_action_runs)
    - Cell:          回答"怎么完成一个短程目标" (how_one_short_step_runs)
    - Petal:         回答"一段能力带怎么组织" (how_one_capability_band_organizes) [workshop only]
    - Node:          回答"这一步做什么" (what_this_step_does)
    - Workflow:      回答"阶段怎么推进" (how_stages_advance)
    - XingJi:        回答"能力怎么流动和衔接" (how_capabilities_move_and_connect)
    - Room:          回答"一个任务世界怎么承载" (how_one_task_world_is_carried)
    - RoomInstance:  回答"这一次运行怎么存在" (how_this_single_run_exists)
```

---

## 16. 从 Demo 到 v1 的关键变化

| 维度 | Demo | v1 |
|------|------|-----|
| 驱动模式 | 流程驱动 | 意图驱动 |
| Room | RoomSpec + RoomRun (派生) | Room Definition (7 slots) + Room Instance (运行实体) |
| 执行粒度 | Node → Skill | Node → Cell → Skill (三层调度) |
| 路径 | 单 Workflow | 多 Workflow + dispatch_rules + intent routing |
| 能力路由 | 状态机转换表 + finish-node 逻辑 | XingJi (7 types, v1 实现 4 个) |
| 能力层级 | OrganNail → Skill | OrganNail → Skill → Cell → (Petal) |
| 编译管线 | OrganNail → Skill → Node → Workflow | OrganNail → Skill → CellSpec → Node → Workflow |
| 演化 | room-evolve API | Workshop 层 (async, human-approved) |
| 座位 | 顶层概念 (9 states) | Runtime carrier (精简状态) |
| 状态机 | Task (9) + Seat (9) | Task (业务) + RoomInstance (运行) + Seat (承载) |
| Room 表面 | 无分层 | 三层表面 (user / runtime / workshop) |
