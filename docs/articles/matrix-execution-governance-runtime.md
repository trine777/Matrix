# Matrix执行治理运行时：基于Room/Workflow/Cell/Skill四层架构的AI Agent任务管理

> 来源：task-seo-002 (agent-seo-writer, room-seo-engine-v1, 2026-03-17)
> 状态：pending_review, 评分 40/45 (89%)

---

## 引言：为什么AI Agent需要执行治理？

当前AI Agent编排领域面临一个核心矛盾：Agent能力日益强大，但**执行治理**机制严重滞后。

当企业部署数十甚至上百个AI Agent协同工作时，很快会遭遇以下痛点：

- **状态管理混乱**：Agent执行到哪一步？失败如何恢复？中间产物如何追溯？
- **边界责任不清**：编排器该不该管内容质量？Agent该不该知道全局流程？
- **扩展成本高昂**：每新增一个Agent类型，都需要重写集成逻辑

Matrix执行治理运行时的设计初衷，正是为了解决这些问题。

## Matrix的核心身份：规则书而非执行者

**Matrix是什么？**

Matrix是**执行治理运行时**（execution governance runtime）。用一句话概括：Matrix是**状态机 + 结构验证 + 流程控制 + 能力路由 + Room Instance管理**。

Matrix的定位非常明确：**它是房间的规则书，不是房间里干活的人**。这意味着：

- Matrix不执行Agent任务
- Matrix不评判内容质量
- Matrix不是Agent运行时
- Matrix不是数据管道

Matrix只负责确保"规则被遵守"，具体"活怎么干"由Agent和Skill决定。这种边界划分是整个架构设计的基础。

## 四层调度链：Workflow → Node → Cell → Skill

Matrix的核心架构是**四层调度链**，每一层有明确的职责边界：

### 第一层：Workflow（路径骨架）

Workflow定义任务在Room中的阶段推进结构。它回答的问题是："完成这个任务需要经过哪些阶段？"

一个SEO文章生成Workflow示例：
```
keyword-research → article-write → content-optimize → deliver
```

Workflow只定义"有哪些阶段"和"阶段间的流转条件"，不关心每个阶段"怎么干"。

### 第二层：Node（阶段单元）

Node是阶段级动作单元，定义"这一步要完成什么"。每个Node包含：

| 属性 | 说明 |
|------|------|
| cell_goal | 目标类型（trunk_organ/extension/delivery）|
| input/output schema | 数据契约 |
| skill_refs | 可使用的技能列表 |
| quality_checks | 质量门控规则 |

### 第三层：Cell（能力编组）

Cell是最小可运行编组，短程目标的运行块。设计理念是**"固定骨架，可变器官"**：

- **Skeleton（骨架）**：固定的输入输出schema和执行流程
- **Organs（器官）**：具体的Skill实现可以替换和演化

### 第四层：Skill（原子执行）

Skill是原子执行单元，定义"具体动作怎么标准化完成"。包含Atom签名、输入输出Schema、执行逻辑（Expression）、约束条件。

## Room模型：七槽位容器

Room是Matrix架构中的核心概念：**任务世界容器**。

### Room vs RoomInstance

设计原则：**"房间是定义，不是实例"**（room_is_definition）。

- **Room**：任务的定义模板，包含7个固定槽位、Workflow路径、Cell编组规则
- **RoomInstance**：任务的具体运行实体，承载本次执行的状态、路径绑定、中间产物

### 七槽位设计

| 槽位 | 作用 | 示例 |
|------|------|------|
| input | 任务输入 | 写作主题、关键词 |
| path | 路径绑定 | Workflow + 条件分支 |
| capability | 能力注册 | Cell和Skill清单 |
| state_model | 状态模型 | 三套状态机定义 |
| output | 任务输出 | 最终交付物 |
| memory | 记忆存储 | 中间产物、历史记录 |
| quality | 质量门控 | 检查点、审核规则 |

## 三套状态机：分层治理

Matrix使用三套独立的状态机：

### Task状态机（业务治理层）
```
created → accepted → assigned → in_progress → pending_review → approved → closed
```
关注业务层面的治理：任务是否被接受？分配给哪个Agent？是否需要审核？

### RoomInstance状态机（运行层）
```
created → running → blocked/retrying → completed/failed → archived
```
关注运行层面的管理：实例是否启动？当前执行到哪个Node？是否被阻塞？

### Seat状态机（执行承载层）
```
idle → reserved → occupied → heartbeat_lost → released → recycled
```
关注执行层面的承载：Seat是否空闲？哪个Agent占用？心跳是否正常？

## TaskContract：Agent的最小知识契约

Matrix的关键创新：**TaskContract机制**。

TaskContract是Agent在每个节点执行时收到的唯一契约，由Matrix实时生成。包含：

- 当前Node的定义（cell_goal、input/output schema）
- 可用的Skill列表及定义
- 质量检查规则
- 上下文信息（上游产出、全局状态）

设计原则：**"能力隐藏，契约可见"**（capability_hidden_contract_visible）。

Agent只需要知道：
- 当前要做什么（TaskContract定义）
- 用什么格式提交产出（output schema）

Agent不需要知道：
- Room的完整定义
- RoomInstance的全局状态
- Seat的分配情况
- 其他Agent的执行细节

## 工程实现：Go + PostgreSQL

Matrix技术栈：

- **Go 1.24+**：运行时核心，利用Go的并发模型处理多RoomInstance
- **PostgreSQL 16+**：持久化存储，使用pgx驱动和sqlc生成类型安全代码
- **Agent侧**：Python 3.12+，与AI生态无缝集成

### 四层API

| API层 | 用途 | 关键端点 |
|-------|------|---------|
| Admin | 定义资产注册 | register-skill/cell/workflow/room |
| Pixel | 公开只读 | 健康检查、agent-kit下载 |
| Plugin | Agent执行链路 | request-plugin → enter-room → get-contract → submit-artifact → finish-node |
| Review | 人工审核 | status/submit/close/abandon |

## 质量公式与演化路径

Matrix质量公式：

```
质量 = 模型能力 × Skill约束 × 协议层质量
```

Matrix负责确保"协议层质量"，让模型和Skill发挥最大价值。

### v1范围

- 单Seat per RoomInstance
- 调用方指定Room（无全局匹配）
- 4/7种XingJi（行技）类型
- Workshop演化需人工审批

### 演化原则

**"运行与演化严格分离"**（runtime_and_evolution_separated）：
- Runtime层：稳定运行，不随意变更
- Workshop层：实验新Cell、新Skill，验证后晋升到Runtime

## 总结

Matrix执行治理运行时的核心价值：

1. **Matrix是规则书，不是执行者**——边界清晰
2. **四层调度链**——Workflow → Node → Cell → Skill
3. **Room是定义，不是实例**——定义与运行分离
4. **三套状态机**——业务/运行/执行分层治理
5. **TaskContract机制**——最小知识原则
6. **固定骨架，可变器官**——结构稳定，内容可演进
