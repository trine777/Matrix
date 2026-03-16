# Matrix Agent Runtime

## 结论

当前 `Matrix` 已经具备治理层与任务执行协议，但还缺少一个稳定的、可独立运行的 `task executor`。

仓库里已有两类雏形：

- `matrix_client.py`：远程执行 SDK
- `agent/kimi_agent.py`：具体模型驱动的执行原型

它们能跑通流程，但还不是 `Matrix` 体系里的完整独立 agent runtime。

如果要把 agent 从复杂系统里拧出来，第一步不是继续加业务逻辑，而是先固定协议层：

- [PROTOCOL.md](/Users/trine/windborneos/Matrix/agent/PROTOCOL.md)
- [protocol.py](/Users/trine/windborneos/Matrix/agent/protocol.py)

如果要继续从“通用执行器”走向“带岗位的独立智能体”，对应的概念边界见：

- [POSITIONED_AGENT.md](/Users/trine/windborneos/Matrix/agent/POSITIONED_AGENT.md)

---

## Matrix 对 Agent 的定位

`Matrix` 的设计中心不是 agent，而是：

- `Room`：约束边界
- `Workflow`：执行顺序
- `Task`：运行主对象
- `Seat`：执行占位
- `TaskContract`：每一步真正交给执行体的合同

也就是说，`Matrix` 的核心思想是：

`先定义治理空间，再让 agent 进入空间执行。`

agent 不应主导系统结构；agent 应服从 `Room/Task/Contract/StateMachine`。

---

## 当前缺口

现在系统里没有 `Agent` 一等实体。

当前只有：

- `Task.assigned_agent_id`
- `Seat.agent_id`

它们只是字符串引用，不是独立对象，因此系统还缺：

- agent 注册与身份声明
- capability / tool policy 声明
- task claim / seat 绑定策略
- heartbeat / lease / 崩溃恢复
- 节点内执行记忆
- 本地 checkpoint / retry 策略
- 多 agent 并发调度

所以当前缺的不是“模型调用能力”，而是：

`独立 agent runtime`

---

## 为什么暂时不要把 Agent 直接做成第六实体

按 `Matrix` 现有理念，先不建议马上把 `Agent` 塞进核心治理模型。

原因：

1. `Matrix` 的边界已经很清楚，治理对象是 `Task`，不是 agent 本身。
2. 执行体可以先作为 Room 外部进程，通过 Plugin API 接入。
3. 过早把 Agent 领域化，会把“执行实现”误提升成“治理核心”。
4. 现阶段最需要的是可运行、可恢复、可替换的执行器，而不是新的抽象层。

所以更稳的路线是：

`先实现外部 agent runtime，再决定是否把 Agent 升级成系统内实体。`

---

## 建议的 Agent Runtime 边界

### Matrix 负责

- Room / Workflow / Task / Seat 生命周期
- TaskContract 生成
- 结构校验与状态推进
- 人审与版本回退
- 任务级持久化

### Agent Runtime 负责

- 与 Matrix 握手并进入 Room
- 拉取当前 `TaskContract`
- 组织模型、工具、上下文与本地记忆
- 生成节点产物
- 节点内自检与轻量重试
- 提交 artifact / logs / finish-node
- 崩溃恢复与继续执行

一句话：

`Matrix 管治理，Agent Runtime 管执行。`

---

## 推荐的运行模型

### 1. 外部进程接入

独立 agent 作为外部进程运行，通过既有协议接入：

1. `request-plugin`
2. `enter-room`
3. `task-contract/{task_id}`
4. `submit-artifact`
5. `finish-node`

这与当前系统设计完全一致，不需要先改核心模型。

### 2. 单 Task 单 Seat 单执行循环

第一阶段保持简单：

- 一个 agent 进程一次只执行一个 task
- 一个 task 绑定一个 seat
- 一个 seat 在同一时刻只服务一个执行循环

这样最容易保证恢复、审计和状态一致性。

### 3. TaskContract 驱动，而不是自由代理

agent 不应“自己决定系统目标”，而应根据合同执行：

- 读输入来源
- 读 required fields
- 读 skill expression / constraints
- 读 validation rules
- 读 retry budget

这保证 agent 是可替换的执行器，而不是不可控的自治体。

---

## 建议的 Agent Runtime 内部结构

### Core

- `runtime.py`
  负责主循环、状态恢复、任务推进

### Transport

- `client.py`
  对接 Matrix Plugin API

### Execution

- `executor.py`
  执行单节点合同

- `providers/`
  不同模型供应商适配层，如 Kimi / OpenAI / Claude

### Memory

- `memory.py`
  管 agent 本地执行记忆

- `checkpoints.py`
  持久化当前 task 的执行现场

### Validation

- `validator.py`
  节点内本地校验，避免明显不合格产物直接提交

### Logging

- `logger.py`
  本地日志与远端 `submit-logs` 对齐

---

## Agent 侧记忆应该怎么设计

这里的 memory 不是 `Matrix` 的治理存储，而是 agent 的执行辅助记忆。

建议拆成四类：

### 1. Working Memory

当前节点临时上下文：

- 当前 `TaskContract`
- 上游 artifact
- 前序节点摘要
- 本轮推理中间结果

生命周期：只在当前节点内有效。

### 2. Episodic Memory

当前 task 的执行经历：

- 失败原因
- 重试记录
- reviewer feedback
- 本地修正历史

生命周期：跨节点、跨重试保留，task 结束后归档。

### 3. Semantic Memory

可复用知识：

- 房间说明
- 领域规则
- 文档索引
- 技能说明

生命周期：比 task 长，可跨 task 复用。

### 4. Procedural Memory

执行协议和动作模式：

- 如何解析 `TaskContract`
- 如何从 skill expression 构造 prompt
- 如何执行本地验证
- 如何在失败后修正输出

生命周期：属于 agent runtime 本身。

---

## 建议的本地目录

如果后续把 agent 做成真正的独立运行时，建议采用类似结构：

```text
agent/
  README.md
  kimi_agent.py              # 当前原型
  runtime.py                 # 主循环
  client.py                  # Matrix API 适配
  executor.py                # 单节点执行
  validator.py               # 本地校验
  memory.py                  # working/episodic/semantic/procedural memory
  checkpoints.py             # 崩溃恢复
  providers/
    kimi.py
    openai.py
  state/
    checkpoints/
    logs/
    cache/
```

---

## 分阶段演进建议

### Phase 1: Runtime 化

目标：把现在的 `kimi_agent.py` 从脚本提升为可复用 runtime。

需要补齐：

- 主循环抽象
- provider 抽象
- checkpoint
- 本地 validator
- 日志与错误分类

### Phase 2: Worker 标准化

目标：不同模型接同一执行接口。

结果：

- Kimi / OpenAI / Claude 可替换
- 同一 `TaskContract` 可由不同 provider 执行

### Phase 3: Agent Registry

目标：当系统需要调度多个执行体时，再考虑 `Agent` 变成系统内对象。

这时才值得增加：

- agent profile
- capability declaration
- lease / heartbeat
- scheduler / dispatcher

---

## 一个重要判断

目前最合理的实现方向不是：

`先在 Matrix 里设计 Agent 实体`

而是：

`先在 agent/ 目录下做出稳定的独立执行 runtime`

等它真的承担了：

- 身份
- 状态
- 恢复
- 调度
- 多 provider 适配

再决定是否把它上升为系统治理对象。

---

## 对当前仓库的直接解释

可以把当前状态理解成：

- `src/`：治理系统已经成型
- `matrix_client.py`：远程接线层已有
- `agent/kimi_agent.py`：执行体原型已有
- `agent runtime`：还未正式成型

因此，`agent/` 目录接下来应该承载的不是“随便放一个脚本”，而是：

`Matrix 的独立执行层`
