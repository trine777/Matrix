---
aliases: [D21, "D21 Plugin Protocol v2"]
tags: [design, status/reviewed, area/agent-mesh, type/spec]
date: 2026-04-09
status: Reviewed
next: "[[D33-plugin-claude-code-v1]]"
---

# D21: Plugin 通讯协议 v2 — 完备性设计

> 状态: Reviewed (Codex 2H+4MH, all addressed)
> 日期: 2026-04-09
> 来源: 实战暴露的核心缺陷 + plugin-matrix-flow 5 轮迭代分析 + Codex review
> 前置文档: docs/plugin-matrix-flow/01~05

## 0. 核心原则

> **Plugin 本地可以聪明，但最终状态定义必须以 Matrix 服务端为准。**
> — plugin-matrix-flow Iteration 5

- Matrix 负责 task/instance/seat 的真状态
- Plugin 负责 agent 调度和本地 session 管理
- 任何 pause/retry/blocked/resume 都必须先在 Matrix 有明确语义，plugin 跟随

## 1. 问题全景

### 1.1 协议缺口总览 (来源: plugin-matrix-flow 04-gap-analysis)

| ID | 问题 | 优先级 |
|----|------|--------|
| G1 | 任务发现未做服务端 scope 收口 — plugin 读 `/api/admin/tasks`，scope 只在本地过滤 | P1 |
| G2 | 写接口未走 AgentToken 认证 — submit/finish/heartbeat 不要求 token | **P0** |
| G3 | finish-node 不绑定 seat 所有权 — plugin 发 seat_id 但服务端不校验 | **P0** |
| G4 | needs_input 只有 plugin 本地 pause — 没有服务端 blocked 语义 | **P0** |
| G5 | blocked 分支没有 resume 闭环 — plugin 未实现 resume-instance | P1 |
| G6 | retry_blocked 与 seat 生命周期不一致 — instance blocked 但 seat 未 release | P1 |
| G7 | submit/finish 与 reaper 存在竞态 — 提交成功后 finish 可能 conflict | P1 |
| G8 | enter-room claim 不是严格原子 — 前置 task 检查在事务外 | **P0** |
| G9 | revision 上下文缺失 — 新 revision 看不到上轮 artifact/feedback | P2 |
| G10 | retry 不返回刷新后的 contract — plugin 只能自己拼 prompt | P2 |

### 1.2 实战暴露的 3 个触发器

| # | 缺陷 | 触发场景 | 后果 |
|---|------|----------|------|
| C-1 | Session 恢复缺失 | Gateway 重启 | TaskTracker 丢失 → 不知道哪些 task 已有 running instance |
| C-2 | Instance 防重缺失 | Gateway 重启后 re-poll | 同一 task 多 instance → 争抢 seat → 409 |
| C-3 | Lease 失效无主动通知 | Reaper 释放 seat | Plugin 继续 heartbeat → 409 循环 |

## 2. 设计目标

| 目标 | 指标 |
|------|------|
| **DG-1** Gateway 重启后 task 不丢失 | 重启后 30s 内恢复所有 running task |
| **DG-2** 同一 task 不产生多个 active instance | enterRoom 服务端原子拒绝 |
| **DG-3** Lease 失效快速感知 | heartbeat 409 后 5s 内释放 session |
| **DG-4** 多 node workflow 不被限流卡死 | 动态 dispatch limit = f(total_nodes) |
| **DG-5** 写接口有 seat 归属校验 | submit/finish/heartbeat 绑定 agent+seat+lease |
| **DG-6** needs_input 是服务端一等状态 | 进入 blocked + seat released + resume 闭环 |

## 3. 协议变更

### 3.1 服务端: enterRoom 原子防重 (解决 G8, C-2)

**现状**: enterRoom 前置 task status 检查在事务外，不检查是否已有 running instance。

**变更**:

1. 添加 unique partial index 保证数据库层面不可能出现两个 running instance:

```sql
-- Migration: 防止同一 task 有多个 running instance
CREATE UNIQUE INDEX idx_one_running_instance_per_task
  ON room_instances (task_id)
  WHERE status = 'running';
```

> **Codex H-1 修复**: 使用 DB unique constraint 而非应用层 check-then-act，消除 TOCTOU 竞态。即使多 Matrix 副本并发也安全。

2. enterRoom 逻辑: 先尝试创建，conflict 时走恢复路径:

```go
// EnterRoom — 在创建 instance 的事务中:
result, err := s.store.EnterRoom(ctx, params)
if isUniqueViolation(err) && isRunningInstanceConflict(err) {
    // 已有 running instance → 尝试幂等恢复
    return s.recoverExistingInstance(ctx, req)
}
```

3. 幂等恢复: 同一 agent 返回已有 contract，**并续约 seat**:

```go
func (s *PluginService) recoverExistingInstance(ctx, req) (*EnterRoomResp, error) {
    inst, err := s.store.GetRunningInstanceByTask(ctx, req.TaskID)
    // agent_id 从 token 派生，不从 request body 取 (Codex MH-3)
    tokenAgentID := s.resolveAgentFromToken(ctx, req)
    if inst.AgentID != tokenAgentID {
        return nil, ErrConflict // 不同 agent，拒绝
    }
    // 续约 seat (Codex MH-2: 防止恢复后 heartbeat 立即 409)
    s.store.RenewSeatOnRecovery(ctx, inst.SeatID, inst.LeaseGeneration)
    contract, _ := s.buildContractFromInstance(ctx, inst)
    return &EnterRoomResp{
        ..., Recovered: true,
        LeaseGeneration: inst.LeaseGeneration, // 续约后的值
    }, nil
}
```

4. enterRoom status gate 扩展 (Codex MH-4):

```go
// 现状: task.Status != "accepted" && task.Status != "assigned" → reject
// 变更: 允许 in_progress，但仅当 recovery 路径触发时
if task.Status == "in_progress" {
    // 只有 unique constraint conflict 后的 recovery 路径能到这里
    // 新 instance 创建会被 unique index 阻止
}
```

### 3.2 服务端: 写接口绑定 seat 归属 (解决 G2, G3)

**原则: 所有 plugin 写接口都要校验 token → agent → seat → instance 链路。**

```go
// 通用 seat 校验函数:
func (s *PluginService) verifySeatOwnership(ctx, instanceID, seatID string, leaseGen int) error {
    tokenAgentID := agentIDFromContext(ctx) // 从 AgentToken 中间件提取
    seat, _ := s.store.GetSeat(ctx, seatID)
    if seat.AgentID != tokenAgentID { return ErrForbidden }
    if seat.InstanceID != instanceID { return ErrConflict }
    if seat.LeaseGeneration != leaseGen { return ErrConflict }
    return nil
}
```

适用于:
- `POST /plugin/submit-artifact` — 加 `seat_id` + `lease_generation` 参数
- `POST /plugin/finish-node` — 加 seat 校验（当前 plugin 已发 seat_id 但服务端忽略）
- `POST /plugin/heartbeat` — 已有 lease 校验，加 token 校验
- `POST /plugin/resume-instance` — 加 token 校验

### 3.3 服务端: needs_input 一等状态 (解决 G4)

**现状**: needs_input 只是 artifact content 里的约定字段，Matrix 不感知。

**变更**: 新增 `POST /api/plugin/block-instance`

```go
type BlockInstanceReq struct {
    InstanceID   string `json:"instance_id"`
    SeatID       string `json:"seat_id"`
    LeaseGen     int    `json:"lease_generation"`
    BlockReason  string `json:"block_reason"` // needs_input | context_unavailable | agent_error
}
// 效果: instance → blocked/resumable, seat → released, task stays in_progress
```

Plugin 收到 `needs_input` 后:
1. `submit-artifact` (记录当前状态)
2. `block-instance` (服务端 blocked + seat released)
3. 停止 heartbeat
4. 等待外部输入后 `resume-instance`

### 3.4 服务端: 业务写操作自动刷新 heartbeat (解决 G7)

```go
// submit-artifact / finish-node 成功时自动 touch last_heartbeat:
func (s *PluginStore) PersistArtifact(ctx, ...) {
    // ... existing logic ...
    s.pool.Exec(ctx, `UPDATE seats SET last_heartbeat = now() WHERE seat_id = $1`, seatID)
}
```

减少 submit → finish 之间被 reaper 抢先的竞态窗口。

### 3.5 服务端: retry 返回 refreshed contract (解决 G10)

```go
// finish-node result=retry 时，除了返回 failure_reasons，也返回刷新后的 contract:
if !gatePassed && inst.RetryCount < maxRetries {
    refreshedContract, _ := s.buildContract(ctx, ...) // 重新构建，注入 gate feedback
    resp.RefreshedContract = refreshedContract
}
```

### 3.6 Plugin: Session 恢复 (解决 C-1)

**Poll in_progress + enterRoom 幂等恢复:**

```javascript
const tasks = await client.pollTasks("accepted,in_progress");

for (const task of tasks) {
    if (!tracker.isProcessable(task.task_id)) continue;
    const hasActiveSession = [...sessions.values()].some(
        s => s.taskId === task.task_id && s.state === "running");
    if (hasActiveSession) continue;

    // Recovery with retry budget (Codex H-6: 防止活锁)
    if (task.status === "in_progress") {
        const recoveryKey = `recovery:${task.task_id}`;
        const attempts = recoveryAttempts.get(recoveryKey) || 0;
        if (attempts >= 3) {
            log?.warn?.(`[matrix-mesh] Recovery exhausted for ${task.task_id}, skipping`);
            continue;
        }
        try {
            const room = await client.enterRoom(task.task_id, ...);
            recoveryAttempts.delete(recoveryKey); // success, clear counter
            if (room.recovered) { /* rebuild session */ }
        } catch (err) {
            recoveryAttempts.set(recoveryKey, attempts + 1);
            continue;
        }
    }
}
```

> **Codex H-6 修复**: recovery 有 3 次重试预算，超出后停止。同时服务端需要 reaper 规则: in_progress task + 无 running instance + 无 occupied seat → 超过 grace period 后 reset 为 accepted。

### 3.7 Plugin: Heartbeat 409 快速失败 (解决 C-3) ✅ 已实现

### 3.8 Plugin: 动态 Dispatch Limit (解决 DG-4) ✅ 已实现

**Codex MH-5 澄清**: "dispatch" 计数的是 **agent LLM 调用次数**（dispatchTaskToAgent 调用），不是 Matrix API 调用次数。每个 node 消耗 1 次 dispatch，retry 额外消耗 1 次。公式: `limit = max(5, ceil(total_nodes × 2.5))`，其中 2.5 = 1(正常) + 1(retry 余量) + 0.5(quality gate 余量)。

### 3.9 Plugin: 实现 resume-instance (解决 G5)

```javascript
// 当外部输入到达时（目前通过下次 poll 发现 task 状态变化）:
if (task.status === "blocked" && task.has_pending_input) {
    const result = await client.resumeInstance(task.instance_id);
    // result 返回新 seat + 新 contract → 重建 session
}
```

### 3.10 服务端: path_resolution 返回 total_nodes ✅ 已实现

## 4. 状态机

### 4.1 Plugin 本地状态 vs Matrix 服务端状态对齐

```
Plugin Local          Matrix Instance      Matrix Seat         对齐检查
─────────────         ──────────────       ───────────         ────────
discovering           (not created)        (not created)       ✓
entered → running     running              occupied            ✓
paused(needs_input)   blocked/resumable    released            ✓ (v2 fix: G4)
paused(blocked)       blocked/resumable    released            ✓ (v2 fix: G5)
completed             completed            released            ✓
failed                failed               released            ✓
(session lost)        running              heartbeat_lost      ✗→ reaper 兜底
(session lost)        running              released            ✗→ reaper + recovery
```

### 4.2 Seat 状态

```
occupied ──(TTL expire)──> heartbeat_lost ──(grace expire)──> released
    ↑                          │
    └──(heartbeat renew)───────┘

occupied ──(long-running 10min)──> released (direct)
occupied ──(block-instance)──> released (explicit)
occupied ──(submit/finish)──> occupied (auto touch heartbeat, v2 G7 fix)
```

## 5. 边界条件矩阵

### 5.1 Gateway 重启

| 条件 | v2 行为 |
|------|---------|
| task accepted, 新 task | enterRoom 正常创建 |
| task accepted, reaper 已 reset | enterRoom 正常创建（无旧 instance） |
| task in_progress, seat occupied | poll → enterRoom → unique conflict → **幂等恢复 + 续约 seat** |
| task in_progress, seat heartbeat_lost | poll → enterRoom → 恢复 → **seat renew to occupied** |
| task in_progress, seat released, instance running | poll → enterRoom → 恢复（DB 不一致，需清理） |
| task in_progress, no running instance | poll → enterRoom → **创建新 instance**（status gate 允许） |
| recovery 连续失败 3 次 | **停止重试，等 reaper 清理** (Codex H-6 fix) |

### 5.2 Heartbeat 异常

| 条件 | v2 行为 |
|------|---------|
| heartbeat 正常 | 续约 |
| heartbeat 409 (lease stale / seat released) | **terminate session** |
| heartbeat 网络超时 / 500 | log，下次重试（reaper 兜底） |

### 5.3 多 Instance / 并发

| 条件 | v2 行为 |
|------|---------|
| 同一 agent 重复 enterRoom | **unique index conflict → 幂等返回已有 instance** |
| 不同 agent 对 in_progress task | **409 Conflict** |
| 两个 poll 并发 enterRoom 同一 accepted task | **unique index 保证只有一个成功** |

### 5.4 写操作 seat 校验

| 条件 | v2 行为 |
|------|---------|
| submit-artifact token 不匹配 seat agent | **403 Forbidden** |
| finish-node lease_generation stale | **409 Conflict** |
| finish-node instance_id 不匹配 seat | **409 Conflict** |
| resume-instance token 不匹配原 agent | **403 Forbidden** |

## 6. 最小落地清单 (来源: plugin-matrix-flow 05 Section 5.6 + Codex review)

| # | 改动 | 解决 | 优先级 |
|---|------|------|--------|
| 1 | enterRoom: unique partial index + 幂等恢复 + seat 续约 | G8, C-2, Codex H-1/MH-2 | **P0** |
| 2 | agent_id 从 token 派生，不从 request body | Codex MH-3 | **P0** |
| 3 | 写接口统一加 AgentToken + seat 校验 | G2, G3 | **P0** |
| 4 | `POST /plugin/block-instance` — needs_input 服务端语义 | G4 | **P0** |
| 5 | submit/finish 自动 touch heartbeat | G7 | P1 |
| 6 | retry_blocked 时 release seat | G6 | P1 |
| 7 | Plugin 实现 resume-instance | G5 | P1 |
| 8 | Plugin recovery retry budget (3 次) | Codex H-6 | **P0** |
| 9 | Reaper: in_progress + no instance + no seat → reset accepted | Codex H-6 | P1 |
| 10 | retry 返回 refreshed contract | G10 | P2 |
| 11 | task discovery 服务端 scope 收口 | G1 | P2 |

## 7. 实施路径

```
Phase 1 ✅ (已完成): Plugin 侧应急 patch
    - heartbeat 409 → terminate
    - 动态 dispatch limit
    - active session dedup (内存级)

Phase 2 (本轮): 服务端协议加固
    - unique partial index migration
    - enterRoom 幂等恢复 + seat 续约
    - agent_id token 派生
    - 写接口 seat 校验
    - block-instance API
    - submit/finish auto touch heartbeat

Phase 3 (本轮): Plugin 协议对齐
    - pollTasks 支持 in_progress
    - recovery retry budget
    - enterRoom recovered 路径
    - block-instance 替代本地 pause
    - resume-instance 实现

Phase 4 (下轮): 增强
    - retry refreshed contract
    - task discovery scope 收口
    - revision context 注入
    - Reaper orphan task 清理规则
```

## 8. 不做的事

| 排除项 | 原因 |
|--------|------|
| Server Push (WebSocket) | HTTP poll 5s 间隔已满足，WebSocket 增加复杂度 |
| Plugin 磁盘持久化 | enterRoom 幂等恢复更简单，无一致性问题 |
| 多 Gateway 协调 | 单 gateway 场景，多 gateway 需分布式锁 |
| Seat 抢占 | allow_takeover=false，不做 |

## 附录: Codex Review Findings (2H + 4MH)

| # | 级别 | 问题 | 处置 |
|---|------|------|------|
| 1 | **H** | GetRunningInstanceByTask TOCTOU 竞态 | → unique partial index (Section 3.1) |
| 2 | MH | heartbeat_lost 恢复时没续约 lease → 409 死循环 | → recoverExistingInstance 续约 seat (Section 3.1) |
| 3 | MH | agent_id 信任边界未定义 | → 从 token 派生 (Section 3.1, 3.2) |
| 4 | MH | enterRoom status gate 拒绝 in_progress | → 扩展 gate + unique index 保护 (Section 3.1) |
| 5 | MH | dispatch limit 公式单位不清 | → 澄清为 LLM 调用次数 (Section 3.8) |
| 6 | **H** | poll in_progress + recovery 失败 = 活锁 | → 3 次 retry budget + reaper 兜底 (Section 3.6) |
