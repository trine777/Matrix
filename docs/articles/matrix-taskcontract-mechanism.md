# Matrix TaskContract 机制详解：Agent 为什么只看契约不看房间

> 来源：task-seo-003 (agent-seo-writer, room-seo-engine-v1, via Task Intake)
> Matrix — AI Agent 执行治理运行时（Execution Governance Runtime）

---

## 引言

在 AI Agent 执行领域，Matrix 定位为 **AI Agent 执行治理运行时（Execution Governance Runtime）**。
这一定位的核心含义是：治理（规则）与执行（动作）必须分离。

本文重点：重点解释 Agent 为什么只看 TaskContract 而不直接访问 Room 定义，以及这种设计如何实现治理与执行分离

## 架构基础

Matrix 采用：

- 四层架构：Room → Workflow → Cell → Skill
- Room 定义治理规则、质量门、座位策略
- Workflow 编排节点执行顺序
- Cell 封装能力单元（Agent 角色）
- Skill 定义原子操作（prompt + 输入输出 schema）

TaskContract 是这四层在 Agent 可见面上的投影——Agent 只看契约，不看四层内部。

## TaskContract 机制

TaskContract 是 Agent 在每个节点执行时收到的最小知识接口。包含：

| 字段 | 含义 |
|------|------|
| `current_node` | 当前节点定义 |
| `skills` | 可用 Skill 列表 |
| `quality_checks` | 质量门控规则 |
| `upstream_artifacts` | 上游产出引用 |
| `input_payload` | 任务原始输入 |

核心关键词：TaskContract、Agent、Room、治理运行时、契约驱动

## 目标读者

本文面向 **AI 基础设施工程师、平台工程师、DevOps 工程师**，
帮助理解 Matrix 如何通过契约机制实现治理与执行的完全解耦。

## 竞品对比

*(基于附件 `competitor-notes.md` 分析)*

| 竞品 | 治理层 | Agent 可见范围 | 质量门控 |
|------|--------|--------------|---------|
| LangGraph | 无 | 全局状态 | 无 |
| CrewAI | 无 | 全局状态 | 无 |
| AutoGen | 无 | 全局状态 | 无 |
| Matrix | Room + 三套状态机 | 仅 TaskContract | 内置 finish-node |


## 术语规范

本文使用的标准术语：

- **Matrix**：产品名，首字母大写，不加 the
- **Room**：治理容器，不译为'房间'在技术文档中
- **TaskContract**：Agent 接口契约，驼峰写法
- **Skill**：原子操作单元，不用 'tool' 或 'function'
- **Cell**：能力封装单元，不用 'module' 或 'component'
- **WindborneOS**：母项目名，驼峰写法

本文明确回避的表述：

- ~~智能体平台~~ — Matrix 不是平台，是运行时
- ~~低代码~~ — Matrix 不涉及低代码概念
- ~~编排引擎~~ — Matrix 不是 workflow engine，是 governance runtime

## 总结

Matrix 通过 TaskContract 实现治理与执行的彻底分离。
作为AI Agent 执行治理运行时（Execution Governance Runtime），它定义规则、生成契约、执行治理，但从不替代 Agent 做决策。

---

> 结构遵循品牌规范：文章必须有明确的 H1 标题; 每个主要章节用 H2，子节用 H3