# Matrix 架构说明

## 架构立场

Matrix 的架构不再按"一次性定义完整系统"展开，而是按阶段逐步增加复杂度。

当前架构讨论只遵循一个原则：

**每一个阶段只验证一个新的系统能力。**

这意味着：

- Phase 1 先证明单 Task 执行闭环能跑通
- Phase 2 再证明房间内工作流能跑通
- Phase 3 再证明多 OpenClaw 协同能跑通
- Phase 4 才讨论更完整的空间治理

## 三层架构

### 管理员层（Admin）

管理员定义系统运行的基础资源：

- **Skill Registry**：技能注册表，集中管理所有可用 Skill
- **Node Template**：节点模板，定义标准化工作单元的输入、输出、allowed scripts、validation rule
- **Workflow Definition**：工作流定义，编排 Node Template 的执行顺序

管理员层不参与运行时执行，只提供定义。

### Matrix 层

Matrix 根据管理员定义的资源，管理运行时实体：

- 根据 Workflow Definition 实例化 **Task**（一个 workflow 的运行时实例）
- 创建和管理 **Room**（承载 Seat 和 Task 的宿主环境）
- 分配和管理 **Seat**（OpenClaw 在 Room 里的工位）
- 触发 **completion evaluation**（判定 Task 结果）

### 执行层

执行层由 OpenClaw 和 Operator Plugin 构成：

- **OpenClaw**：执行主体，在本地运行 Skill
- **Operator Plugin**：唯一桥梁，不做主体推理，只做校验、路由、记录、桥接

OpenClaw 的所有操作（进入房间、获取上下文、提交产物）都通过 Plugin 中转。Plugin 与 Room、Seat、Task 交互，OpenClaw 不直接访问这些实体。

## 当前架构主线

当前主线是：

```
Admin → NodeTemplate / SkillRegistry / WorkflowDef
  ↓
Matrix → Task / Room / Seat
  ↓
OpenClaw ↔ Plugin ↔ Room / Seat / Task
  ↓
Artifact / Logs → Task → FinalArtifact
```

## 核心实体

### Room

Room 是承载 Seat 和 Task 的宿主环境。

Room 的职责：

- 承载 Seat
- 承载当前 Task
- 提供 Context Tools（RAG、索引读取、工位历史读取）
- 提供 Room Scripts（可执行脚本资源）
- 持有生命周期和承载关系

Room 不直接与 OpenClaw 交互，一切通过 Plugin 桥接。

### Seat

Seat 是 OpenClaw 在 Room 里的工位。

Seat 的职责：

- 记录当前运行状态
- 记录当前绑定的执行主体
- 作为 Room 内执行生命周期的承载位置

Seat 状态机（v1 简化）：

```mermaid
stateDiagram-v2
    [*] --> unregistered

    unregistered --> requesting: OpenClaw 请求钥匙
    requesting --> rejected: 验证失败
    requesting --> verified: Room 验证通过

    verified --> plugin_loaded: 加载 Plugin，阅读工作手册

    plugin_loaded --> running: enter_room，开始执行
    running --> blocked: 规则校验不通过 / 执行卡住
    blocked --> running: 重跑当前节点

    running --> finished: 所有节点完成，验收通过
    finished --> released: 释放工位
    released --> unregistered

    rejected --> [*]
```

### Task

Task 是一个 Workflow Definition 的运行时实例。

Task 的约束：

- 当前活跃节点
- 当前节点输入 / 输出
- allowed scripts / context tools
- 规则校验与最终验收
- 流程级状态（当前到哪一环、是否待验收、是否结束）

Task 状态机：

```mermaid
stateDiagram-v2
    [*] --> created

    created --> ready: 任务已实例化并完成输入装载
    ready --> running: 开始执行当前节点

    running --> rule_checking: 节点执行完成，提交规则校验
    rule_checking --> ready: 中间节点校验通过，切换到下一节点
    rule_checking --> running: 校验不通过，重跑当前节点
    rule_checking --> pending_review: 最终节点校验通过，进入人工验收
    rule_checking --> failed: 校验不通过且已达上限

    running --> blocked: 执行被中断/依赖缺失
    blocked --> ready: 条件恢复

    pending_review --> success: 验收通过或多版本选定
    pending_review --> running: 验收驳回，带反馈重跑
    failed --> closed: 失败收口
    success --> closed: 确认 FinalArtifact 与评分评价

    closed --> [*]
```

### OpenClaw

OpenClaw 是执行主体。

OpenClaw 的职责：

- 加载 Plugin 并阅读工作手册
- 在本地运行当前节点挂载的 Execution Skill
- 所有操作通过 Plugin 中转

OpenClaw 不直接访问 Room、Seat、Task，而是通过 Plugin 桥接。

### Operator Plugin

Plugin 是唯一桥梁。

Plugin 的职责：

- 校验：验证 OpenClaw 的请求是否合法（Context Tool 是否被允许、Script 是否被允许）
- 路由：将请求分发给正确的 Room / Seat / Task
- 记录：记录 Artifact、Logs、Status 到 Task
- 桥接：OpenClaw ↔ Room / Seat / Task 之间的唯一通道

Plugin 不做主体推理，不做业务决策。

### Skill 分类

- **Execution Skill**：用于标准化地完成业务节点。受 Task 当前节点约束，可以调用 Room Scripts。
- **Exploration Skill**：保留为后续扩展能力，不属于当前 v1 主路径。

### Context Tools 与 Room Scripts

- **Context Tools**：房间提供的上下文获取工具（RAG、索引读取、工位历史读取）。当前版本不把它作为主执行路径。
- **Room Scripts**：房间提供的可执行脚本资源。不属于 Skill，由 Plugin 调用。OpenClaw 本地验证结果后再决定是否提交成品。

### Artifact 与 FinalArtifact

- **Artifact**：执行过程正式提交的产物
- **FinalArtifact**：Task 完成后确认沉淀的最终产物

## Phase 1 架构

### 目标

验证 Matrix 能否成为一个“单节点 Task 执行治理层”。

### 架构问题

Phase 1 只回答下面 5 个问题：

1. Matrix 如何实例化一个 Task 并创建 Room / Seat
2. OpenClaw 如何通过 Plugin 进入 Room 并获取 Room Session
3. OpenClaw 如何在读取手册后完成当前节点执行
4. Matrix 如何完成规则校验与人工验收闭环
5. Matrix 如何收回结果并判定 Task 状态

### 执行时序

```
Admin 定义 NodeTemplate / SkillRegistry / WorkflowDef
  ↓
Matrix 实例化 Task，创建 Room，分配 Seat
  ↓
OpenClaw → Room: request_plugin()
Room → OpenClaw: 返回 Plugin + 工作手册
  ↓
OpenClaw → Plugin: enter_room()
Plugin → Room / Seat / Task: 获取信息
Plugin → OpenClaw: 返回 Room Session + 当前节点 Task Contract
  ↓
OpenClaw 本地执行当前节点的 Execution Skill
  ↓
[如需 Room Script]
  OpenClaw → Plugin: request_script_run()
  Plugin → Task: 校验是否允许
  Plugin → OpenClaw: 返回 script result / denied
  ↓
OpenClaw → Plugin: submit_artifact()
OpenClaw → Plugin: submit_logs()
OpenClaw → Plugin: finish_node()
  ↓
Matrix: 规则校验
  → 中间节点通过：切换到下一节点
  → 最终节点通过：进入 pending_review
  → 失败超限：failed / closed
```

### Phase 1 不承担的职责

- 不负责单 Task 内多节点编排
- 不负责多 Agent 分工
- 不负责跨房间协同
- 不负责完整的空间治理网络

## Phase 2 架构

### 目标

验证 Matrix 能否成为一个"房间内工作流调度层"。

### 新增复杂度

Phase 2 只比 Phase 1 多一个维度：

**一个 Task 中存在多个顺序 Node。**

### Task 流转

```
Task ready → 选择当前 Node → 下发给 OpenClaw → 获取当前节点约束 → 执行当前 Node → 提交 Artifact / Logs / Status
  ↓
当前 Node 完成?
  否 → blocked / failed / 重跑当前节点
  是 → 还有下一个 Node?
    有 → 切换 current_step_index → 回到选择当前 Node
    无 → pending_review → success
```

### Phase 2 不承担的职责

- 不负责多个 OpenClaw 并行执行
- 不负责复杂的协同协议
- 不负责跨房间交换

## Phase 3 架构

### 目标

验证 Matrix 能否成为一个"多 OpenClaw 协作治理层"。

### 新增复杂度

- 多个 OpenClaw 的任务分工
- 同步与冲突控制
- 交接与协调

## Phase 4 架构

### 目标

在多 OpenClaw 协同稳定后，才扩展到更完整的治理系统。

### 可能引入的能力

- 多房间协同
- 跨房间结果投递
- Exchange
- 提案与审核
- 长期角色存储
- 公共空间与角色空间治理

## 架构约束

无论进入哪个阶段，都应保持下面这些约束：

1. 当前阶段的主目标必须唯一
2. 当前阶段的文档必须服务于验证，而不是提前冻结所有实现
3. 未进入当前阶段的能力，只保留为后续方向，不进入当前主设计
4. 实现接口晚于功能边界冻结

## 与旧文档关系

此前文档中的 `Space Registry`、`Exchange Manager` 等内容，不再作为当前阶段的架构主线。

它们可以保留为后续实现草案，但只有在对应阶段开始时才重新进入主文档。
