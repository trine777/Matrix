# Matrix 功能模型

> 本文档以 Notion「任务执行链-执行&治理」为基准，描述 Matrix 的实体关系、状态流转和执行时序。
>
> 状态：当前有效讨论稿。

## 1. 文档立场

`FUNCTIONAL_MODEL` 不再尝试一次性定义完整 Matrix。

它的目标是回答：

- 三层结构各自负责什么
- 核心实体之间的关系是什么
- OpenClaw 进入 Room 后的完整执行时序是什么
- 当前阶段最小要跑通什么

## 2. 三层结构

### 2.1 管理员层（Admin）

管理员定义系统基础资源，不参与运行时执行：

- **Skill Registry**：技能注册表
- **Node Template**：节点模板（输入、输出、allowed scripts、validation rule）
- **Workflow Definition**：工作流定义（编排 Node Template 的执行顺序）

### 2.2 Matrix 层

Matrix 根据管理员定义管理运行时实体：

- 根据 Workflow Definition 实例化 **Task**
- 创建和管理 **Room**
- 分配和管理 **Seat**
- 触发 **completion evaluation**

### 2.3 执行层

执行层由 OpenClaw 和 Operator Plugin 构成：

- **OpenClaw**：执行主体，在本地运行 Skill
- **Operator Plugin**：唯一桥梁，校验、路由、记录、桥接

## 3. 实体关系

### 3.1 总体关系图

```mermaid
flowchart TD
    Admin[管理员]
    NodeTemplate[Node Template]
    SkillRegistry[Skill Registry]
    WorkflowDef[Workflow Definition]

    Task[Task]
    Room[Room]
    Seat[Seat]
    Plugin[Operator Plugin]
    OpenClaw[OpenClaw Agent]
    Artifact[Artifact]
    Logs[Logs / Status]
    FinalArtifact[FinalArtifact]
    Skill[Skill]
    Tool[Tool]

    Admin --> NodeTemplate
    Admin --> SkillRegistry
    Admin --> WorkflowDef

    NodeTemplate --> WorkflowDef
    SkillRegistry --> NodeTemplate
    WorkflowDef --> Task

    Seat -. executes .-> Task
    Room --> Seat

    OpenClaw -. submit .-> Plugin
    Plugin <--> Room
    Plugin <--> Seat

    Plugin -. record .-> Artifact --> Task
    Plugin -. record .-> Logs --> Task

    Plugin --> Task

    Task --> Skill
    OpenClaw -. uses .-> Skill

    Task --> Tool
    Plugin --> Tool
    OpenClaw --> Plugin

    Task --> FinalArtifact
```

### 3.2 概念描述图

```mermaid
flowchart TD
    Admin[管理员]
    SkillRegistry[Skill Registry]
    NodeTemplate[Node Template]
    WorkflowDef[Workflow Definition]

    Matrix[Matrix]
    Room[Room]
    Seat[Seat]
    Task[Task]

    OpenClaw[OpenClaw Agent]
    ExecutionSkill[Execution Skill]

    ContextTools[Context Tools\nRAG / Context Index / History Reader]
    RoomScripts[Room Scripts\nPython Scripts / Validators / Executors]

    Plugin[Operator Plugin]

    Artifact[Artifact]
    Logs[Logs / Status]
    FinalArtifact[Final Artifact]
    Admin --> SkillRegistry
    Admin --> NodeTemplate
    Admin --> WorkflowDef

    SkillRegistry --> NodeTemplate
    NodeTemplate --> WorkflowDef
    WorkflowDef --> Matrix
    Matrix --> Task

    Matrix --> Room
    Matrix --> Seat
    Room --> Seat
    Room --> Task

    OpenClaw --> ExecutionSkill
    OpenClaw <--> Plugin

    Plugin <--> Room
    Plugin <--> Seat
    Plugin <--> Task
    Plugin --> ContextTools
    Plugin --> RoomScripts

    Task --> ExecutionSkill
    Task --> RoomScripts
    Task --> Artifact
    Task --> Logs

    OpenClaw --> Artifact
    OpenClaw --> Logs

    Artifact --> Task
    Logs --> Task
    Task --> FinalArtifact
```

关键规则：

- OpenClaw 不直接访问 Room / Seat / Task，一切通过 Plugin 桥接
- Plugin 不做主体推理，只做校验、路由、记录、桥接
- Execution Skill 受 Task 约束，可以调用 Room Scripts

## 4. 核心实体定义

### 4.1 Room

Room 是承载 Seat 和 Task 的宿主环境。

Room 负责：

- 承载 Seat
- 承载当前 Task
- 提供 Context Tools（RAG、索引读取、工位历史）
- 提供 Room Scripts（可执行脚本资源）
- 持有生命周期和承载关系

### 4.2 Seat

Seat 是 OpenClaw 在 Room 里的工位。

Seat 负责：

- 记录当前运行状态
- 记录当前绑定的执行主体
- 承载执行生命周期

### 4.3 Task

Task 是一个 Workflow Definition 的运行时实例。

Task 约束：

- 当前活跃节点
- 当前节点输入 / 输出
- allowed scripts / context tools
- 规则校验与最终验收
- 流程级状态

### 4.4 Node / WorkflowStep

Node 是 Task 内部的一环。

当前统一约定：

- `NodeTemplate` 定义节点本体能力
- `WorkflowStep` 定义节点在 workflow 中的位置
- `Task` 负责持有当前执行到哪一个节点
- `current_step_index` 是当前活跃位置

### 4.5 OpenClaw

OpenClaw 是执行主体。

OpenClaw 负责：

- 加载 Plugin 并阅读工作手册
- 在本地运行当前节点挂载的 Execution Skill
- 所有操作通过 Plugin 中转

### 4.6 Operator Plugin

Plugin 是唯一桥梁。

Plugin 负责：

- 校验 OpenClaw 请求合法性
- 路由请求到 Room / Seat / Task
- 记录 Artifact / Logs / Status
- 桥接 OpenClaw 与系统实体

### 4.7 Skill 分类

- **Execution Skill**：完成业务节点。受 Task 当前节点约束，可调用 Room Scripts。
- **Exploration Skill**：保留为后续扩展能力，不属于当前 v1 主路径。

### 4.8 Context Tools 与 Room Scripts

- **Context Tools**：房间提供的上下文获取工具（RAG、索引读取、工位历史读取）
- **Room Scripts**：房间提供的可执行脚本资源。不属于 Skill，由 Plugin 调用。OpenClaw 本地验证结果后再决定是否提交成品。

### 4.9 Artifact 与 FinalArtifact

- **Artifact**：执行过程正式提交的产物
- **FinalArtifact**：Task 完成后确认沉淀的最终产物

## 5. 状态机

### 5.1 Task 状态机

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
    success --> closed: 结果确认与评分结束

    closed --> [*]
```

### 5.2 Task 流转图

```mermaid
flowchart TD
    A[Task ready] --> B[选择当前 Node]
    B --> C[下发给 OpenClaw]
    C --> D[获取当前节点约束]
    D --> E[执行当前 Node]
    E --> F[提交 Artifact / Logs / Status]

    F --> G[规则校验]
    G --> H{通过?}
    H -->|否| I{已达重试上限?}
    I -->|否| E
    I -->|是| J[Task failed]
    H -->|是| K{是最终节点?}
    K -->|否| L[切换 current_step_index]
    L --> B
    K -->|是| M[pending_review]
    M --> N{验收结果}
    N -->|通过| O[Task success]
    N -->|驳回| E
```

### 5.3 Seat 状态机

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
```

## 6. 执行时序

### 6.1 完整执行时序图

```mermaid
sequenceDiagram
    participant Admin as 管理员
    participant Matrix as Matrix
    participant Room as Room
    participant Seat as Seat
    participant Task as Task
    participant Plugin as Operator Plugin
    participant OC as OpenClaw
    participant Script as Room Scripts
    participant Reviewer as 验收人

    Admin->>Matrix: 定义 Node Template / Skill Registry / Workflow
    Matrix->>Task: 实例化 Task
    Matrix->>Room: 挂载 Task
    Matrix->>Seat: 分配 Seat

    OC->>Room: request_plugin(credentials)
    Room-->>OC: 返回 Plugin + 工作手册

    OC->>Plugin: enter_room()
    Plugin->>Room: 获取房间信息
    Plugin->>Seat: 注册工位，seat_state = running
    Plugin->>Task: 获取当前节点 Task Contract
    Plugin-->>OC: 返回 Room Session + Task Contract

    loop 节点循环
        Note over OC: 本地运行当前节点的 Execution Skill

        alt 需要调用 Room Script
            OC->>Plugin: request_script_run(script_id, params)
            Plugin->>Task: 校验当前 Task 是否允许该 Script
            Task-->>Plugin: allow / deny

            alt script allowed
                Plugin->>Script: 执行脚本(params)
                Script-->>Plugin: script result
                Plugin-->>OC: 返回 script result
            else script denied
                Plugin-->>OC: script denied
            end
        else 不需要调用脚本
            Note over OC: 继续本地 Skill 推理
        end

        OC->>Plugin: submit_artifact(...)
        Plugin->>Task: 记录 Artifact

        OC->>Plugin: submit_logs(...)
        Plugin->>Task: 记录 Logs / Status

        OC->>Plugin: finish_node()
        Plugin->>Task: 触发规则校验

        alt 中间节点校验通过
            Task->>Task: current_step_index 前进
            Plugin-->>OC: 返回下一个节点的 Task Contract
        else 最终节点校验通过
            Plugin-->>OC: 节点完成，等待人工验收
        else 校验不通过
            Plugin-->>OC: 返回失败原因，重跑当前节点或失败收口
        end
    end

    Plugin->>Reviewer: 展示最终 Artifact
    Reviewer->>Plugin: approve / reject / select_existing_version
    Plugin->>Task: 更新 pending_review / success / closed
```

### 6.2 当前 v1 主路径说明

当前 v1 主路径不以 `exploration` 为入口，而是采用：

- `request_plugin`
- `enter_room`
- `get_task_contract`
- `submit_artifact / submit_logs / finish_node`
- `rule_checking`
- `pending_review`
- `success / closed`

`exploration` 保留为后续扩展能力，不作为当前主链路。

## 7. 阶段映射

| 阶段 | Room | Seat | OpenClaw | Task |
|------|------|------|----------|------|
| Phase 1 | 单 Room 承载单 Task | 单 Seat | 单 OpenClaw | 单节点 Task |
| Phase 2 | 单 Room 承载单 Task | 单 Seat | 单 OpenClaw | 多节点 Task 顺序流转 |
| Phase 3 | Room 面对多 OpenClaw | 多 Seat | 多 OpenClaw 协作 | Task 分工 |
| Phase 4 | 跨 Room 协同 | — | 完整协作网络 | 完整治理 |

## 8. 当前不主化的概念

下面这些概念可能有价值，但当前不应作为主线：

- Area / Space
- Key / SDK
- Workstation
- Memory / RAG（作为 Context Tools 的实现细节存在，不作为独立主线概念）
- 任务交接（Phase 3）
- 分布式访问

## 9. 当前结论

目前 `FUNCTIONAL_MODEL` 服务于一个简单结论：

**Matrix 先证明“OpenClaw 可以通过 Plugin 进入 Room，在 Seat 上按 Task 当前节点约束完成标准化执行，并把结果推进到规则校验和最终验收”。**

在这个前提成立前，不提前冻结完整空间模型，也不提前冻结完整 Agent 访问模型。
