# Matrix

**一个围绕 Room-Seat-OpenClaw 协作的节点执行治理层**

## 当前定位

Matrix 当前不以"完整空间系统"作为第一目标。

这个项目的第一目标很明确：

- 让一个 OpenClaw 进入一个 Room
- 通过 Operator Plugin 获取 Room Session
- 在 Seat 上完成一个被限定的 Task（一个 Workflow 的运行实例）
- 在 Task 内按节点顺序完成标准化生产
- 让系统稳定收回结果

只有这条最小路径跑通之后，才继续扩展到房间内多节点工作流，再扩展到多 Agent 协同。

## 三层结构

Matrix 遵循三层结构：

### 1. 管理员层（Admin）

管理员层负责定义系统资源：

- **Skill Registry**：技能注册表，所有可用 Skill 的集中管理
- **Node Template**：节点模板，定义标准化工作单元
- **Workflow Definition**：工作流定义，编排节点顺序

### 2. Matrix 层

Matrix 层负责运行时治理：

- 根据 Workflow Definition 实例化 **Task**
- 管理 **Room** 的创建和生命周期
- 管理 **Seat** 的分配和状态

### 3. 执行层

执行层由 OpenClaw 和 Plugin 构成：

- **OpenClaw**：执行主体，在本地运行 Skill
- **Operator Plugin**：唯一桥梁，不做推理，只做校验、路由、记录、桥接

## 核心实体

在当前阶段，Matrix 需要先稳定这些实体：

- **Room**：承载 Seat 和 Task 的宿主环境，提供上下文和脚本资源
- **Seat**：OpenClaw 在 Room 里的工位，记录运行状态与执行生命周期
- **Task**：一个 Workflow Definition 的运行时实例，持有当前节点位置、输入输出边界、allowed scripts、规则校验和最终验收状态
- **OpenClaw**：执行主体，在本地运行 Skill
- **Operator Plugin**：唯一桥梁，校验、路由、记录、桥接
- **Execution Skill**：完成业务节点，受 Task 当前节点约束，可调用 Room Scripts
- **Context Tools**：房间提供的上下文获取工具（RAG、索引读取、工位历史）
- **Room Scripts**：房间提供的可执行脚本，不属于 Skill，由 Plugin 调用
- **Artifact**：执行过程正式提交的产物
- **FinalArtifact**：Task 完成后确认沉淀的最终产物

`Space`、`Role`、`Exchange` 等概念属于后续阶段，不再作为当前文档主线。

## 为什么要分阶段

如果一开始同时推进下面这些内容，文档和实现都会失控：

- 房间模型
- Skill 限定
- 工作流编排
- 多 Agent 协作
- 跨空间交换
- 长期角色存储

所以 Matrix 采用分阶段推进原则：

1. 每个阶段只增加一个复杂度维度
2. 先验证闭环，再扩展能力
3. 先定义系统功能，再冻结实现接口

## 阶段划分

### Phase 1：单 Room、单 OpenClaw、单 Task

这是当前唯一的主目标。

**要解决的问题**

- Matrix 能不能把一个明确的 Task 交给一个 OpenClaw
- OpenClaw 能不能通过 Plugin 在 Seat 上完成执行
- 系统能不能稳定收回 Artifact、状态和日志

**本阶段包含**

- 一个 Room 只承载一个 Task（一个 workflow runtime）
- 一个 Seat 对应一个 OpenClaw
- OpenClaw 通过 Plugin 进入 Room，获取 Room Session
- OpenClaw 加载 Plugin 并阅读工作手册后直接进入执行
- Task 在本阶段只包含一个 Node / Step
- 执行时读取当前节点的 Task Contract，执行 Execution Skill，提交 Artifact / Logs
- Plugin 校验、路由、记录全过程
- Matrix 触发规则校验与最终人工验收，判定 success / failed / closed

**本阶段不包含**

- 多 Agent 协同
- 单 Task 内多节点工作流
- 跨房间协同
- Exchange
- 复杂提案审核流
- 完整的 space/role 治理

**验证标准**

- 同一 Task 可以重复执行并得到一致结构的输出
- OpenClaw 的行为被限制在 Task 定义的范围内
- 系统可以明确判断 created、ready、running、rule_checking、pending_review、failed、success、closed
- 失败时能定位是输入问题、执行问题还是结果问题

### Phase 2：单 Room、单 OpenClaw、多节点工作流

Phase 1 跑通后，才进入 Phase 2。

**要解决的问题**

- 一个 Task 内能不能顺序承载多个 Node / Step
- 前一 Node 的 Artifact 能不能稳定成为下一 Node 的输入
- 系统能不能知道当前执行到了哪一个 Node

**本阶段包含**

- Room 内单个 Task 的节点顺序（由 Workflow Definition 定义）
- Node 切换与 Task 状态流转
- 每个 Node 独立的输入输出边界
- 每个 Node 独立的 skill / script / validation 限定
- 工作流级别的暂停、失败、重试

**本阶段不包含**

- 多 Agent 并行
- 节点间抢占
- 跨房间协同
- 跨空间交换

**验证标准**

- 一个 2 到 3 节点流程可以完整跑通
- 节点切换后，输入输出和 skill 限定同步切换
- 某个节点失败时，流程可以停在正确位置
- 系统能定位流程卡住的节点

### Phase 3：多 OpenClaw 协同

前两个阶段稳定后，才讨论多 Agent。

**目标方向**

- 多个 OpenClaw 在同一工作流中的分工
- 多个 OpenClaw 对不同节点或房间的协同
- 结果交接、冲突控制、状态同步

### Phase 4：跨房间与更完整的空间治理

这一阶段才考虑更完整的长期结构：

- 跨房间协同
- Exchange
- 提案/审核
- 公共空间、角色空间、任务空间的长期治理

## 当前描述方式

从现在开始，文档默认按以下实体关系理解：

```
Admin → NodeTemplate / SkillRegistry / WorkflowDef
  ↓
Matrix → Task / Room / Seat
  ↓
OpenClaw ↔ Plugin ↔ Room / Seat / Task
  ↓
Artifact / Logs → Task → FinalArtifact
```

阶段划分在这些实体之间逐步增加复杂度：

- Phase 1：一个 Room，一个 Seat，一个 OpenClaw，一个单节点 Task
- Phase 2：一个 Room，一个 Seat，一个 OpenClaw，一个多节点 Task（Workflow Runtime）
- Phase 3：Room 开始面对多个 OpenClaw 的协作问题

## 文档阅读顺序

1. [ARCHITECTURE.md](./ARCHITECTURE.md) — 系统架构与分层
2. [FUNCTIONAL_MODEL.md](./FUNCTIONAL_MODEL.md) — 功能模型与实体关系
3. [流程图.md](./流程图.md) — 当前推荐参照的状态机与执行流
4. [specs/README.md](./specs/README.md) — 当前激活的阶段性规范
5. [specs/phase-01-single-room-single-agent.md](./specs/phase-01-single-room-single-agent.md) — Phase 1 功能定义与验证标准
6. [specs/phase-02-single-room-workflow.md](./specs/phase-02-single-room-workflow.md) — Phase 2 功能定义与验证标准

## 当前实现快照

当前仓库的代码状态，已经不是“纯 Phase 1 空壳”，而是一个 **Phase 1 主目标 + Phase 2 顺序流转原型**：

- 已有 Admin / Plugin / Review 三组 API
- 已有 Room / Seat / Task / Artifact / Human Review 的内存模型
- 已支持按 `WorkflowDefinition` 顺序推进多个节点
- 已支持把上游 Artifact 作为下游节点输入
- 已支持最终节点进入人工审核、驳回重跑、选择最终 Artifact

这意味着：

- **规范主线** 仍然以 Phase 1 为冻结目标
- **代码原型** 已经提前覆盖了部分 Phase 2 能力，用于验证节点流转与评审闭环

当前统一约定：

- `Task` = 一个 workflow 的运行实例
- `Node / Step` = Task 内的一环
- `WorkflowDefinition` = Node / Step 的静态编排定义

如果你在阅读代码时发现 demo 是 3 节点工作流，不要把它理解成“3 个 Task”，而应理解成“1 个 Task 内的 3 个顺序 Node”。

## 快速运行

### 1. 安装依赖

```bash
uv sync
```

### 2. 启动服务

```bash
uv run uvicorn src.app:app --reload --port 8000
```

### 3. 创建 demo workflow

可选方式：

- 打开 `http://localhost:8000`，在管理页面创建 demo
- 或直接运行：

```bash
uv run python run_demo.py --auto
```

`--auto` 会自动：

- 调用 `/api/admin/setup-demo`
- 创建一个 `Requirement -> Design -> Code` 的 3 节点工作流
- 模拟 OpenClaw 进入 Room、提交 Artifact、推进到人工审核

## 当前状态

项目当前的**规范冻结目标**仍聚焦于 **Phase 1：单 Room、单 OpenClaw、单 Task**。

但当前仓库中的可运行 demo，已经包含 **Phase 2 的顺序多节点 workflow 原型**，用于验证：

- Node 切换
- 上下游 Artifact 传递
- 最终节点人工审核
- 驳回后的 revision round

现有的 `Task Contract` 和 `Operator API` 文档保留为后续实现草案，但不再作为当前阶段的主目标。
