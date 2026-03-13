# Phase 1：单 Room、单 OpenClaw、单 Task

## 阶段目标

验证 Matrix 能否稳定跑通一条最小闭环：

- 一个 Room
- 一个 Seat
- 一个 OpenClaw
- 一个 Task
- 通过 Operator Plugin 桥接
- 一个单节点 workflow
- 一份标准化 Artifact

这一阶段不是为了实现完整 Matrix，而是为了证明最小执行治理模型成立。

这里的统一约定是：

- `Task` = 一个 Workflow Definition 的运行时实例
- `Node / Step` = Task 内部的一环
- Phase 1 中，Task 只包含一个 Node / Step

## 实体职责

### Matrix 层

在 Phase 1，Matrix 层负责：

- 根据 Workflow Definition 实例化一个 Task
- 创建 Room 并挂载 Task
- 分配 Seat
- 触发规则校验与最终人工验收
- 判定 Task 状态并完成收口

### Room

在 Phase 1，Room 是这条最小闭环的承载环境。

Room 必须负责：

- 承载一个 Seat
- 承载一个 Task
- 提供工作手册
- 提供 Room Scripts（可执行脚本资源）
- 负责准入校验与密码验证

### Seat

在 Phase 1，Seat 是 OpenClaw 在 Room 里的工位。

Seat 必须负责：

- 记录运行状态
- 记录当前绑定的执行主体
- 承载执行生命周期

### Task

在 Phase 1，Task 是单节点 workflow 的运行实例。

Task 必须明确：

- 当前活跃节点
- 当前节点输入 / 输出
- allowed scripts / context tools
- 规则校验要求
- 最终验收与关闭条件

### OpenClaw

在 Phase 1，OpenClaw 是唯一的执行主体。

OpenClaw 必须负责：

- 通过 Room 请求 Plugin
- 加载 Plugin 并阅读工作手册
- 通过 Plugin 进入 Room
- 读取当前节点的 Task Contract
- 在本地执行当前节点挂载的 Execution Skill
- 提交 Artifact / Logs
- 所有操作通过 Plugin 中转

### Operator Plugin

在 Phase 1，Plugin 是唯一桥梁。

Plugin 必须负责：

- 接收 OpenClaw 的所有请求
- 校验请求合法性
- 路由到 Room / Seat / Task
- 记录 Artifact / Logs / Status
- 不做主体推理，不做业务决策

## 执行时序

### 1. 钥匙阶段

```
OpenClaw → Room: request_plugin(credentials)
Room → OpenClaw: 返回 Plugin + work_manual
```

Seat 状态：

`unregistered → requesting → verified → plugin_loaded`

### 2. 进入房间

```
OpenClaw → Plugin: enter_room()
Plugin → Room: 获取房间信息
Plugin → Seat: 注册工位
Plugin → Task: 获取当前节点的 Task Contract
Plugin → OpenClaw: 返回 Room Session + Task Contract
```

### 3. 节点执行

```
OpenClaw → Plugin: get_task_contract()
  → 返回当前节点输入 / 输出 / allowed scripts / validation rules

[循环]
  OpenClaw 本地运行当前节点的 Execution Skill

  [如需 Room Script]
    OpenClaw → Plugin: request_script_run(script_id, params)
      → Task 校验 → 允许: 返回 script result / 拒绝: script denied

OpenClaw → Plugin: submit_artifact(...)
OpenClaw → Plugin: submit_logs(...)
OpenClaw → Plugin: finish_node()
  → Matrix: rule checking
```

### 4. 完成判定

```
当前节点校验通过
  → 因为 Phase 1 只有一个节点
  → Task 进入 pending_review

验收人：
  approve  → Task success
  reject   → Task running（带反馈重跑，最多 3 版）
  abandon  → Task failed

success → close_task() → Task closed
```

## 状态机

### Task 状态机

```
created → ready → running → rule_checking → pending_review → success → closed
                          → running（校验失败重跑）
                          → failed → closed
            blocked → ready
```

### Seat 状态机

```
unregistered → requesting → verified → plugin_loaded → running → finished → released → unregistered
                          ↘ rejected
running → blocked → running
```

## 本阶段不做什么

- 不做单 Task 内多节点工作流
- 不做多 OpenClaw 协同
- 不做跨房间协同
- 不做 Exchange
- 不做复杂提案与审核网络
- 不冻结完整通用 API

## 验证标准

### 验证 1：可重复执行

同一个单节点 Task 可以重复执行，并持续输出同结构 Artifact。

### 验证 2：边界有效

OpenClaw 的行为被限制在当前节点定义的范围内。Plugin 校验生效，不允许的 Script 被拒绝。

### 验证 3：结果可回收

系统可以稳定拿到 Artifact、Logs、Status，而不是只拿到零散工作痕迹。

### 验证 4：状态可判断

系统能区分 Task 状态（created / ready / running / rule_checking / pending_review / failed / success / closed）和 Seat 状态（unregistered / requesting / verified / plugin_loaded / running / blocked / finished / released）。

### 验证 5：失败可定位

Task 失败时，系统至少能判断失败主要来自：

- 输入不满足
- OpenClaw 执行未完成
- Artifact 不符合规则校验
- 人工验收放弃

## 通过标志

当 Phase 1 通过时，Matrix 至少已经证明：

**OpenClaw 可以通过 Plugin 进入 Room，在 Seat 上按单节点 Task 约束完成标准化执行，并把结果推进到规则校验和最终人工验收。**

只有在这个前提成立后，才进入 Phase 2。
