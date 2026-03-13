# Matrix Specifications

本目录不再按"完整系统一次写完"组织，而是按阶段推进。

## 当前激活的规范

### 1. [Phase 1：单 Room、单 OpenClaw、单 Task](./phase-01-single-room-single-agent.md)

这是当前项目的主规范。

它定义：

- 当前阶段要跑通什么最小闭环
- Room、Seat、Task、OpenClaw、Plugin 的职责
- OpenClaw 进入 Room 后的最小执行路径
- 当前阶段不做什么
- 当前阶段如何验证

### 2. [Phase 2：单 Room、单 OpenClaw、多节点工作流](./phase-02-single-room-workflow.md)

这是下一阶段规范。

它定义：

- Workflow Definition 驱动的多节点流转
- Node 切换、Task 状态流转、Artifact 交接
- 第二阶段的验证标准

### 3. [流程图.md](../流程图.md)

这是当前收敛文档时的主要参照图。

它提供：

- 当前采用的 `Task` / `Node` 关系
- `TaskState` / `SeatState` 的闭环状态机
- 钥匙阶段、节点执行、规则校验、人工验收的完整时序

### 4. [Protocol & Data Structure Design](./03-protocol-design.md)

这是当前实现最贴近的协议与数据结构参照。

它提供：

- 当前实现已采用的 `TaskState` / `SeatState`
- `TaskContract`、`HumanReview`、`FinishNodeResult` 等结构
- Plugin API 的最小协议设计

## 当前仓库实现说明

为避免阅读代码时产生误解，需要明确区分“规范主线”与“代码原型”：

- `Phase 1` 仍是当前应被优先收敛和冻结的功能边界
- 仓库中的 FastAPI demo 已经实现了一个 3 节点顺序 workflow，用于提前验证部分 `Phase 2` 机制
- 当前统一模型是：`Task = workflow runtime`，`Node / Step = Task 内部顺序环节`

当前代码中已经可以看到的 `Phase 2` 原型能力包括：

- `WorkflowDefinition -> steps -> current_step_index` 的顺序推进
- 上游 Artifact 作为下游输入引用
- 最终节点进入 human review
- review reject 后回到 workflow 起点重新执行

因此，阅读方式建议如下：

- 想理解“当前正式目标”，优先读 `Phase 1`
- 想理解“当前对象关系和状态机”，先看 `流程图.md`
- 想理解“当前实现采用的数据结构和 API”，看 `03-protocol-design.md`
- 想理解“当前代码为什么已经出现多节点流转”，再读 `Phase 2`

## 后续阶段方向

以下内容属于后续阶段方向，不是当前项目入口：

- 多 OpenClaw 协同
- 跨 Room 协同
- Exchange
- 提案与审核
- 完整的 space/role 治理

## 保留中的实现草案

下面两个文档保留为后续实现草案，但不代表当前阶段已经要实现它们：

### 5. [Task Contract Draft](./01-task-contract.md)

- 当前状态：后置草案
- 重新激活条件：Phase 1 和 Phase 2 功能边界稳定后

### 6. [Operator API Draft](./02-operator-api.md)

- 当前状态：后置草案
- 重新激活条件：Phase 1 和 Phase 2 功能边界稳定后

## 阅读顺序

1. 先读 [README.md](../README.md)
2. 再读 [流程图.md](../流程图.md)
3. 再读 [ARCHITECTURE.md](../ARCHITECTURE.md)
4. 再读 [FUNCTIONAL_MODEL.md](../FUNCTIONAL_MODEL.md)
5. 然后读 [phase-01-single-room-single-agent.md](./phase-01-single-room-single-agent.md)
6. 最后再看 [phase-02-single-room-workflow.md](./phase-02-single-room-workflow.md)

如果不是在进入实现冻结阶段，不建议先读 `Task Contract` 和 `Operator API` 草案。
