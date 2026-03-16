# 01 设计哲学

## 三公理（Meta Axioms）

| 公理 | 规则 | 含义 |
|------|------|------|
| **spiral** | absorb → reduce → generate | output_entropy < input_entropy |
| **bootstrap** | system = instance, product = tool | Room 0 生产 Room 定义，自身也是 Room |
| **roles** | agent = all_roles within constraint_boundary | 约束边界赋予结构，而非角色限制 |

## 系统定位

```
Matrix = 有限状态机引擎 + 结构化制品管道 + 合约生成器

✅ 做: 状态转换、TaskContract 生成、结构验证、审核流程、Workflow 版本管理
❌ 不做: 调用 LLM、定义内容质量、存储大文件、调度 Agent 进程
```

一句话：**Matrix 是房间的规则书，不是房间里干活的人。**

## 四层边界

```
┌───────────────────────────────────────────────────────────┐
│ Matrix 层：状态机 + 结构验证 + 流程控制 + TaskContract     │
│            + 制品存储。不含领域知识。                       │
├───────────────────────────────────────────────────────────┤
│ Skill 层：领域知识 + 内容约束（字数/结构/风格）             │
│            约束写在 Skill prompt 中，不在 Agent 中。        │
├───────────────────────────────────────────────────────────┤
│ Agent 层：透明管道（prompt 构建 + LLM 调用 + 输出解析）     │
│            永远不添加内容约束。                             │
├───────────────────────────────────────────────────────────┤
│ External 层：人工审核 + Memory + Context Tools              │
│              (RAG/搜索/历史)                               │
└───────────────────────────────────────────────────────────┘

质量公式：质量 = 模型能力 × Skill 约束 × 协议层质量
```

## 八大不变量

| # | 不变量 | 规则 |
|---|--------|------|
| 1 | 版本冻结 | Task 创建时绑定 workflow_id，终身不变 |
| 2 | 座位排他 | 一个 Task 同时至多一个 active Seat |
| 3 | 制品单调 | artifact_revision 只增不减 |
| 4 | 归档终止 | archived 房间不可创建新任务 |
| 5 | 终态不可逆 | closed / failed 不可转换为其他状态 |
| 6 | 演化隔离 | room-evolve 不影响已有任务 |
| 7 | 握手前置 | enter-room 必须在 request-plugin 之后 |
| 8 | 内容分层 | 列表返回摘要，全文走 artifact/{id} |

## 两层迭代模式

```
Agent 内部循环: main skill (produce) + attached skill (validate) → pass/fail → retry
Matrix 节点重试: finish-node → structural validation → pass/retry(count<max)/fail

Agent 先内部验证，通过后才调 finish-node。
Matrix 做结构验证（field_check 等）。
两层叠加 = agent 质量环 + matrix 结构门。
```

## Room 递归

```
Room 0 (Matrix 项目本身)
  ├── 生产 → Room 定义（代码）
  │          ├── Room A (实例)
  │          │     ├── Agent 执行
  │          │     └── 产出 Product A
  │          └── Room N...
  └── Room 0 遵循它自己定义的规则
      （自指闭包）
```
