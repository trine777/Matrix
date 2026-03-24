# RESET-TASK：任务恢复端点

Version: `v0.1`
Date: `2026-03-24`
Status: `Draft`
Owner: `Matrix post-v1`
Related: `docs/issues/006-failed-task-no-recovery-path.md`

---

## 1. 背景

### 问题发现

在 SEO 文章服务的生产运行中（2026-03-21 至 2026-03-24），累计执行约 40 个 Matrix task。其中多次出现以下场景：

1. **Agent 执行中断**（用户中断、网络断开、进程崩溃）→ seat heartbeat 超时 → reaper 清理 → task 进入 `failed` 终态
2. **批量并发执行时**，部分 task 的 agent 因 LLM API 超时或 rate limit 崩溃 → 同上
3. **手动调试时**，enter-room 后未完成全部节点就退出 → task 卡在 `in_progress`

这些 task 进入 `failed` 或卡在 `in_progress` 后，**没有任何 API 能恢复它们**。唯一的解法是创建一个全新 task（新 task_id），丢弃原有的 order 关联和已完成的节点数据。

### 影响

- **客户订单断裂**：landing 页面记录的 `task_id` 失效，需要手动创建新 task 并重新关联
- **资源浪费**：已完成的节点工作（如 keyword-research）无法复用，全部重新执行
- **运维负担**：每次失败都需要手动建新 task、改订单状态，无法自动化恢复
- **批量生产受阻**：5 篇文章批量跑时，2-3 篇因 agent 崩溃卡住，无法重试只能新建

### 数据

| 指标 | 数值 |
|------|------|
| 总 task 执行次数 | ~40 |
| 因 agent 崩溃卡住的 task | ~12 |
| 需要手动新建 task 的次数 | 8 |
| 平均恢复耗时（手动） | 3-5 分钟/次 |
| Reaper 清理周期 | TTL(5min) + grace(30s) + blocked(30min) = **35.5 分钟** |

### 根因分析

Task 状态机设计了完整的正向流程，但缺少**管理员回退路径**：

```
created → accepted → in_progress → pending_review → approved
                         ↓                              ↓
                       (卡死)                         failed
                         ↓                              ↓
                    没有恢复路径 ←────────────── 没有恢复路径
```

现有 API 的状态要求：

| API | 要求 task 状态 | 能否恢复 stuck task |
|-----|--------------|-------------------|
| `enter-room` | `accepted` / `assigned` | ❌ |
| `resume-instance` | instance `blocked` + `resumable` | ❌（instance 已 `failed`） |
| `abandon` | `pending_review` | ❌ |
| `reset-task` | — | **不存在** |

---

## 2. 需求

### 新增端点

```
POST /api/admin/reset-task
```

### 功能

将 `failed` 或 `in_progress` 状态的 task 重置为 `accepted`，清理关联的 instance 和 seat，使 task 可以被重新 enter-room 执行。

### 输入

```json
{
  "task_id": "task-xxx",
  "operator_id": "operator-trine",
  "reason": "agent crashed, need retry"
}
```

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `task_id` | string | 是 | 要重置的 task ID |
| `operator_id` | string | 是 | 操作者标识（审计用） |
| `reason` | string | 否 | 重置原因（审计用） |

### 输出

```json
{
  "task_id": "task-xxx",
  "previous_status": "failed",
  "new_status": "accepted",
  "instances_cleaned": 1,
  "seats_released": 2
}
```

### 状态转换

```
T_RESET: failed → accepted
T_RESET: in_progress → accepted
```

只允许从 `failed` 和 `in_progress` 重置。其他状态返回 `409 Conflict`。

### 清理动作

重置时需要原子性完成：

1. **Task 状态** → `accepted`
2. **关联 instance** → 全部标记为 `failed`（如果还有 `running`/`blocked` 的）
3. **关联 seat** → 全部标记为 `released`（如果还有 `occupied`/`heartbeat_lost` 的）
4. **记录审计日志** → `event_type: "admin_reset"`, 含 operator_id 和 reason

### 不做的事

- **不恢复已完成的节点数据**：reset 后 task 回到 `accepted`，重新 enter-room 会创建新 instance，从头执行。已有的 artifact 保留在 DB 但不复用。
- **不自动重新执行**：reset 只是恢复状态，agent worker 需要自己检测到 task 回到 `accepted` 并重新执行。
- **不暴露给外部用户**：这是 admin 端点，不在 plugin 或 review 层。

---

## 3. 接口规范

### 请求

```
POST /api/admin/reset-task
Content-Type: application/json

{
  "task_id": "task-landing-order-mmzwk188-x5v9",
  "operator_id": "operator-trine",
  "reason": "agent timeout during batch execution"
}
```

### 成功响应

```
200 OK
{
  "task_id": "task-landing-order-mmzwk188-x5v9",
  "previous_status": "failed",
  "new_status": "accepted",
  "instances_cleaned": 1,
  "seats_released": 2
}
```

### 错误响应

| 状态码 | 条件 | body |
|--------|------|------|
| 400 | task_id 或 operator_id 缺失 | `{"detail": "task_id: required"}` |
| 404 | task 不存在 | `{"detail": "not found"}` |
| 409 | task 状态不是 `failed` 或 `in_progress` | `{"detail": "state conflict: task is <status>, only failed/in_progress can be reset"}` |

---

## 4. 实现要点

### 事务

reset 操作必须在单个 DB 事务中完成（task 状态 + instance 清理 + seat 清理 + 审计日志），失败则全部回滚。

### 与 reaper 的关系

reset-task 和 reaper 可能并发操作同一个 task：
- Reaper 试图把 `in_progress` → `failed`（通过 blocked → failed 链路）
- Admin 试图把 `in_progress` → `accepted`

用 `SELECT ... FOR UPDATE` 锁 task 行，先到先得。如果 reaper 先把 task 推到 `failed`，admin 仍然可以从 `failed` reset 回 `accepted`。

### 幂等性

同一个 task 多次 reset 是安全的（只要它还在 `failed`/`in_progress`）。每次 reset 都记录独立的审计日志。

---

## 5. 测试用例

| # | 场景 | 输入 | 期望 |
|---|------|------|------|
| 1 | reset failed task | task status=failed | 200, status→accepted, instances cleaned |
| 2 | reset in_progress task | task status=in_progress | 200, status→accepted |
| 3 | reset accepted task | task status=accepted | 409 conflict |
| 4 | reset pending_review task | task status=pending_review | 409 conflict |
| 5 | reset 不存在的 task | task_id=nonexistent | 404 |
| 6 | 缺少 task_id | body 无 task_id | 400 |
| 7 | 缺少 operator_id | body 无 operator_id | 400 |
| 8 | 并发 reset + reaper | reaper 同时操作 | 先到先得，后者 409 或 200 |
| 9 | reset 后重新 enter-room | reset → enter-room | 200, 新 instance 创建 |
| 10 | reset 后审计日志 | 查 event_log | 有 admin_reset 记录含 operator_id |
