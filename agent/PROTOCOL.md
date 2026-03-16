# Matrix Task Protocol

## 目标

把 agent 和 `Matrix` 的耦合面压缩到一组最小交互动作。

agent 不需要理解：

- `Store`
- `RoomSpec`
- `Bindings`
- `WorkflowDefinition`
- `Review` 内部逻辑
- 状态机实现细节

agent 只需要理解：

- 怎么进入一个可执行 task
- 怎么拿当前 step 的合同
- 怎么取输入
- 怎么交付产物
- 怎么结束当前 step
- 怎么维持 seat 存活

这就是 `Matrix Task Protocol`。

---

## 设计原则

### 1. 面向 Task，不面向系统全貌

agent 应只依赖当前 `task` 和当前 `step contract`，不依赖整个 Matrix 领域模型。

### 2. 合同驱动，不自由探索

agent 的执行依据是 `TaskContract`，不是自行遍历 Room、Workflow、Store。

### 3. 传输层可替换

HTTP 只是当前实现方式。真正稳定的是协议动作，不是 URL 细节。

### 4. 适配器吸收后端差异

后端字段名、兼容分支、历史遗留接口，应该由协议适配器吞掉，不应泄漏到 agent runtime。

---

## 最小协议动作

### 1. `start_task`

作用：

- 验证 agent 进入 Room 的权限
- 绑定 seat
- 拿到第一个可执行 `TaskContract`

输入：

```json
{
  "room_id": "room-xxx",
  "credentials": "secret",
  "agent_id": "agent-001",
  "task_id": "optional"
}
```

输出：

```json
{
  "room_id": "room-xxx",
  "seat_id": "seat-xxx",
  "task_id": "task-xxx",
  "task_contract": {},
  "node_list": []
}
```

HTTP 映射：

1. `POST /api/plugin/request-plugin`
2. `POST /api/plugin/enter-room`

说明：

这两个 HTTP 调用在 agent 侧应视为一个逻辑动作。

---

### 2. `get_task_contract`

作用：

- 在重试、恢复或重新拉取时获取当前 step 的标准合同

输入：

```json
{
  "task_id": "task-xxx"
}
```

输出：

```json
{
  "task_id": "task-xxx",
  "step_id": "step-xxx",
  "name": "Write DSL",
  "description": "formalize requirements",
  "input": {},
  "output": {},
  "skills": {},
  "runtime": {}
}
```

HTTP 映射：

- `GET /api/plugin/task-contract/{task_id}`

---

### 3. `get_input_ref`

作用：

- 读取合同中声明的某个输入引用

输入：

```json
{
  "task_id": "task-xxx",
  "ref_id": "artifact-xxx"
}
```

输出：

```json
{
  "ref_id": "artifact-xxx",
  "ref_type": "artifact",
  "content": {}
}
```

HTTP 映射：

- `POST /api/plugin/input-ref`

说明：

这是遗留接口，但在协议层仍然保留，因为它表达的是一个稳定动作：`按 ref 取输入`。

---

### 4. `get_upstream_artifacts`

作用：

- 获取当前节点所有可见的上游产物

输入：

```json
{
  "task_id": "task-xxx"
}
```

输出：

```json
{
  "artifacts": []
}
```

HTTP 映射：

- `GET /api/plugin/upstream-artifacts/{task_id}`

说明：

这是比 `input-ref` 更自然的批量读取方式。

---

### 5. `submit_artifact`

作用：

- 为当前 step 提交一次产出

输入：

```json
{
  "task_id": "task-xxx",
  "node_id": "step-xxx",
  "artifact_type": "source_code",
  "content": {},
  "metadata": {}
}
```

输出：

```json
{
  "artifact_id": "artifact-xxx",
  "version": 1
}
```

HTTP 映射：

- `POST /api/plugin/submit-artifact`

约束：

- `node_id` 必须等于当前 step
- `artifact_type` 必须匹配合同要求

---

### 6. `submit_logs`

作用：

- 上报执行日志

输入：

```json
{
  "node_id": "step-xxx",
  "entries": []
}
```

输出：

```json
{
  "ok": true
}
```

HTTP 映射：

- `POST /api/plugin/submit-logs`

---

### 7. `finish_node`

作用：

- 请求 Matrix 对当前节点做结构检查与状态推进

输入：

```json
{
  "task_id": "task-xxx"
}
```

输出分三类：

#### a. 通过并进入下一步

```json
{
  "rule_check_passed": true,
  "retry_count": 0,
  "max_retries": 3,
  "next_task_contract": {}
}
```

#### b. 不通过，需要重试

```json
{
  "rule_check_passed": false,
  "retry_count": 1,
  "max_retries": 3,
  "failure_reason": "Missing required field: title"
}
```

#### c. 最终通过，进入人审

```json
{
  "rule_check_passed": true,
  "retry_count": 0,
  "max_retries": 3,
  "pending_human_review": true
}
```

HTTP 映射：

- `POST /api/plugin/finish-node`

说明：

agent 只需要消费这三个分支，不需要理解内部状态机转换表。

---

### 8. `heartbeat`

作用：

- 维持 seat lease

输入：

```json
{
  "seat_id": "seat-xxx"
}
```

输出：

```json
{
  "seat_id": "seat-xxx",
  "state": "running",
  "renewed": true
}
```

HTTP 映射：

- `POST /api/plugin/heartbeat-seat`

---

### 9. `release`

作用：

- agent 主动退出，释放 seat

输入：

```json
{
  "seat_id": "seat-xxx",
  "reason": "shutdown"
}
```

输出：

```json
{
  "seat_id": "seat-xxx",
  "state": "released"
}
```

HTTP 映射：

- `POST /api/plugin/release-seat`

---

## Agent 侧的最小状态机

agent runtime 不需要镜像 Matrix 的完整状态机，只需要一个极小状态机：

```text
idle
  -> starting
  -> running_step
  -> retrying_step
  -> waiting_review
  -> failed
  -> released
```

### 迁移规则

1. `start_task` 成功：`idle -> running_step`
2. `finish_node` 返回 `next_task_contract`：继续 `running_step`
3. `finish_node` 返回 `rule_check_passed=false`：进入 `retrying_step`
4. `finish_node` 返回 `pending_human_review=true`：进入 `waiting_review`
5. 协议错误或不可恢复错误：进入 `failed`
6. 主动退出：进入 `released`

这保证 agent 自己的复杂度不跟 Matrix 状态机等价增长。

---

## 规范化数据边界

agent runtime 应只消费这些稳定字段：

### `TaskContract`

- `task_id`
- `step_id`
- `name`
- `description`
- `input.source`
- `input.refs`
- `input.upstream_artifact_id`
- `output.artifact_type`
- `output.required_fields`
- `skills.main`
- `skills.attached`
- `allowed_scripts`
- `allowed_context_tools`
- `structural_validation_rules`
- `runtime.retry_count`
- `runtime.max_retries`
- `runtime.artifact_revision`

### `FinishNodeResult`

- `rule_check_passed`
- `retry_count`
- `max_retries`
- `failure_reason`
- `next_task_contract`
- `pending_human_review`

其余字段应被视为实现细节。

---

## Agent 不应知道的东西

协议层应该故意把这些内容隔离掉：

- Room 的 bindings 文件结构
- Store 的目录布局
- 工作流创建逻辑
- review score / close policy 细节
- admin API 的建模细节
- 内部持久化格式

否则 runtime 会逐步变成“后端半个副本”。

---

## 当前实现中的现实映射

当前仓库里已经有几层东西：

- `matrix_client.py`：偏高层的“一把梭”客户端
- `src/sdk.py`：直接对接 HTTP API
- `agent/kimi_agent.py`：具体执行器

但它们还没有明确的“协议层”。

因此建议后续结构是：

```text
agent/
  PROTOCOL.md
  protocol.py
  runtime.py
  providers/
```

其中：

- `protocol.py` 负责把 HTTP 细节规整成稳定动作
- `runtime.py` 只依赖 `protocol.py`
- `providers/` 只依赖 `TaskContract`

---

## 一句话原则

`Agent 只和 Task Protocol 交互，不和 Matrix 全系统耦合。`
