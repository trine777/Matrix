# ISSUE-006: failed/in_progress 任务无管理恢复路径

Created: 2026-03-21T20:00+08:00
Status: resolved (2026-03-24, PR #16 — POST /api/admin/reset-task)
Severity: High
Component: admin API, reaper, task lifecycle

---

## 现象

客户通过 landing 提交订单，创建任务 `task-landing-order-mmzwk188-x5v9`。Agent 进入房间后被中断（用户手动中断），不再发送 heartbeat。Reaper 按设计清理：

```
seat occupied → (TTL 300s 过期) → S5 heartbeat_lost
→ (+30s grace) → S7 released + R18 instance blocked
→ (+30min max_blocked) → R19 instance failed + T6 task failed
```

任务进入 `failed` 终态后，无法通过任何现有 API 恢复。只能创建全新任务重新执行。

## 影响

- **运维无法回收卡住的任务**：`in_progress` 和 `failed` 状态下没有管理端点可以重置任务
- **客户订单需要手动创建新任务**：原 order_id 与 task_id 的关联断裂，landing 层记录的 task_id 失效
- **浪费资源**：已完成的节点工作（如 keyword-research）无法复用，需要全部重新执行

## 根因

Task 状态机设计了完整的正向流程（created → accepted → in_progress → pending_review → approved/failed），但缺少**管理员回退路径**：

| 恢复手段 | 要求状态 | 能否恢复 failed/in_progress |
|---------|---------|---------------------------|
| `enter-room` | accepted/assigned | 不能 |
| `resume-instance` | instance blocked + resumable | 不能（instance 已 failed） |
| `abandon` | pending_review | 不能 |
| `admin/reset-task` | — | **端点不存在** |

Reaper 三阶段清理正常工作，但清理完成后任务进入不可逆终态。

### 附带问题

- Seat TTL 默认 300s，对 SEO 长链路生产偏紧（4 节点 × 多 skill，单次执行可能超过 5 分钟）
- `abandon` 只支持 `pending_review`，不支持 `in_progress`（运维无法主动回收卡住但尚未被 reaper 清理的任务）

## 修复方向

1. **新增 `POST /api/admin/reset-task`**（优先级高）
   - 输入：`task_id`, `operator_id`, `reason`
   - 行为：将 `failed` 或 `in_progress` 的任务重置为 `accepted`，清理关联的 instance 和 seat
   - 状态转换：T_RESET: `failed`/`in_progress` → `accepted`
   - 约束：只允许 admin 调用，需记录审计日志

2. **扩展 `abandon` 支持 `in_progress` 状态**（优先级中）
   - 允许运维在 reaper 清理前主动回收卡住的任务
   - `in_progress` → abandon → `failed`（与 reaper 终态一致，但更快）

3. **SEO Room seat_policy TTL 调大**（优先级低）
   - 在 `room-seo-engine-v1.yaml` 的 `seat_policy` 中设置 `ttl: 600`（10分钟）
   - 减少 agent 长时间执行时 seat 意外过期的概率
