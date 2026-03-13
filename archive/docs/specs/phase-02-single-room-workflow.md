# Phase 2：单 Room、单 OpenClaw、多节点工作流

## 阶段目标

在 Phase 1 跑通后，验证 Matrix 能否在单个 Room 内承载一个最小工作流。

这一阶段新增的复杂度只有一个：

**一个 Task 不再只包含一个 Node，而是按 Workflow Definition 顺序执行多个 Node。**

统一约定保持不变：

- `Task` = 一个 Workflow Definition 的运行时实例
- `Node / Step` = Task 内部的一环
- `WorkflowStep.position / current_step_index` 表示当前执行位置

## 与 Phase 1 的变化

### Workflow Definition 激活

Phase 1 中 Workflow Definition 只包含一个 Node。Phase 2 中 Workflow Definition 包含多个 Node Template，定义执行顺序。

### Task 流转

Phase 2 的关键变化是：

- `rule_checking -> ready`：中间节点校验通过后切换到下一节点
- `current_step_index` 前进到下一个 Node / Step
- 上一节点的 Artifact 成为下一节点的输入引用

### Task 级别的流转逻辑

```
Task ready → 选择当前 Node → 下发给 OpenClaw
  → 获取当前节点约束
  → 执行当前 Node
  → 提交 Artifact / Logs / Status
  → 规则校验

当前 Node 完成?
  否 → running（重跑当前节点）/ blocked / failed
  是 → 还有下一个 Node?
    有 → 切换 current_step_index → 回到选择当前 Node
    无 → pending_review → success
```

### Artifact 交接

Artifact 不再只是最终结果，还要承担节点之间的交接作用：

- 节点间交接产物
- 最终 FinalArtifact

## 实体职责变化

### Matrix 层

Phase 2 中，Matrix 层新增：

- 管理单个 Task 内的 Node 顺序
- 在当前 Node 完成后切换 `current_step_index`
- 管理流程级状态

### Room

Room 的职责不变。Room 仍然只承载 Seat 和 Task，提供工作手册、上下文资源和脚本资源。

### Seat

Seat 的职责不变。Seat 仍然记录运行状态和执行生命周期。

### Task

Phase 2 中，Task 内部包含多个 Node 的执行记录。Task 新增：

- `current_step_index`：当前活跃节点位置
- 节点间 Artifact 交接记录
- 流程级状态（哪些 Node 完成，哪些 Node 待执行）

每个 Node 仍然独立约束：

- 输入 / 输出
- allowed scripts / context tools
- validation rules

### OpenClaw

Phase 2 中，OpenClaw 面对的是会变化的节点上下文。

OpenClaw 必须：

- 在 Node 切换后通过 Plugin 重新获取 Task Contract
- 随节点切换更新自己的执行上下文
- 在每个 Node 结束后提交该 Node 的 Artifact
- 不跳过 Node，不越过流程顺序

### Operator Plugin

Plugin 的职责不变。Plugin 仍然做校验、路由、记录、桥接。

Node 切换后，Plugin 返回给 OpenClaw 的 Task Contract 内容自动更新。

## 执行时序（多节点）

```
Matrix: 实例化 Task（Workflow 包含 Node A → Node B → Node C）
Matrix: 设置 current_step_index = 0

--- Node A ---
OpenClaw → Plugin: enter_room() / get_task_contract()
  → 返回 Node A 的约束
OpenClaw → Plugin: finish_node()
Matrix: Node A rule_checking → 通过
Matrix: current_step_index = 1

--- Node B ---
OpenClaw → Plugin: get_task_contract()
  → 返回 Node B 的约束（输入包含 Node A 的 Artifact）
OpenClaw → Plugin: finish_node()
Matrix: Node B rule_checking → 通过
Matrix: current_step_index = 2

--- Node C ---
OpenClaw → Plugin: get_task_contract()
  → 返回 Node C 的约束
OpenClaw → Plugin: finish_node()
Matrix: 最终节点通过 → pending_review
Reviewer: approve / reject / select existing version
```

## 本阶段不做什么

- 不做多 OpenClaw 分工
- 不做并行节点调度
- 不做跨房间协同
- 不做跨空间交换
- 不做复杂协作协议

## 验证标准

### 验证 1：流程可顺序跑通

一个包含 2 到 3 个 Node 的 Task Workflow 可以从开始走到结束。

### 验证 2：节点边界随切换而变化

当前 Node 变化后，Task Contract 返回的输入输出、allowed scripts、validation rules 同步切换。

### 验证 3：Artifact 可以稳定交接

上一个 Node 产出的 Artifact 可以稳定作为下一个 Node 的输入。

### 验证 4：失败停在正确位置

当某个 Node 失败时，系统停在该 Node，而不是把整个 Task 状态破坏掉。`current_step_index` 指向失败的 Node。

### 验证 5：流程状态可观测

系统可以明确回答：

- 当前在第几个 Node
- 哪些 Node 完成了
- 哪个 Node 失败了
- 是否可以继续或重试

## 通过标志

当 Phase 2 通过时，Matrix 至少已经证明：

**它可以在单个 Room 内按 Workflow Definition 顺序调度一个 Task 内的多个 Node，管理节点流转、Artifact 交接和最终人工验收。**

此后才适合进入多 OpenClaw 协同阶段。
