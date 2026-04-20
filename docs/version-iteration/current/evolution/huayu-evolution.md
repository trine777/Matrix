# 化律（huà lǜ）· 自编译进化 + Hibernation（F2 主 ADR）

Version: `v0.1`
Date: `2026-04-20`
Status: `Draft — 从变律 v0.3 F2 部分独立，等 F1 ship 后启动`
Owner: `trine`
Layer: `agent-mesh / evolution / automation`
Related:
  - [README.md v0.3](./README.md)
  - [bianlu-routing.md v0.3](./bianlu-routing.md)（F1，本文档前置）
  - [huayu-phase-plan.md v0.1](./huayu-phase-plan.md)
  - [../code-forge/yunma-architecture.md v0.1](../code-forge/yunma-architecture.md)（自编译底座依赖云码）

---

## 0. 本文档 scope（F2）

**入**：
- Task 状态机扩展（hibernated / woken / wake_count）
- Scheduler 订阅 room_version_upgraded event + 唤醒逻辑
- room-evolution-v1 预定义 meta-room（6 cells）
- 自编译工作链（manifest diff → PR → compile → register）
- 复用云码 P0-P2 infrastructure

**前置**：
- F1（bianlu-routing.md v0.3）必须已 ship：pre-route hook / evolution_requests 表 / meta-worker 已存在
- 云码 P0 ship：Gitea + Matrix Code API 骨架 + trailer verify + webhook
- 云码 P2 ship（部分）：required status check + discussion ↔ PR 桥

**不入**（延到 v0.2 或 v2-minor）：
- ❌ 新建 cell / skill / node_template / workflow_template（需人工 review，**用户 v0.3 明确锁定**）
- ❌ Composition（agent 组合现有 cells 成新 workflow）
- ❌ 跨 room 编排
- ❌ Task hibernation 的可视化 UI

## 1. 问题陈述

F1 ship 后：
- chooser 发 request_evolution 但**无自动消费者**
- evolution_requests 表堆积 → 运维人工改 manifest → 手动 recompile
- Task 遇 request_evolution 要么 fail 要么 marginal，体验不佳

化律解决：**把人工消费路径自动化**。
- Scheduler 自动读 evolution_requests → 启动 Task E（evolution 任务）
- Task E 走 room-evolution-v1 的 workflow：draft diff → PR → discussion → merge → recompile → emit event
- 原 Task A 进 hibernated 状态等待 → 被 room_version_upgraded event 唤醒 → 重路由

## 2. 核心机制：自编译进化

**进化 = manifest diff + PR + recompile + re-register**，**不是** Matrix kernel 的运行时 mutation。

```
chooser verdict: request_evolution
    ↓
evolution_requests 表 insert（F1 已有）
    ↓ Scheduler 读取（F2 新增）
    ↓
Task E 创建 (task_type=evolve_room, room=room-evolution-v1)
    ↓
Task E 跑 6-cell workflow:
    node 1: cell-draft-manifest-diff     → 生成 diff
    node 2: cell-submit-pr                → 云码 API create PR
    node 3: cell-trigger-discussion       → 开 discussion session
    node 4: cell-await-approval           → 轮询 discussion resolved
    node 5: cell-merge-pr                 → 云码 API merge
    node 6: cell-verify-compile           → 等 compile + register
    finish-node: emit event room_version_upgraded
                 metadata: { room_id, old_version, new_version }

Scheduler 监听 event:
    Query hibernated WHERE blocked_by_room_id = event.room_id
    唤醒 → 重路由
```

**核心性质**：
- Manifest 是唯一真相，DB 是物化视图
- 回滚 = `git revert` + recompile（零新代码）
- 审计链 = Git commit + Matrix task/discussion（复用）
- 没有 Matrix kernel 侧的运行时 mutation 路径

## 3. Hibernation 模型

### 3.1 Task 状态机扩展

```
  accepted ─→ running ─→ completed
                 │
                 ├─→ failed
                 │
                 └─→ hibernated ─(event 唤醒)─→ woken ─→ running
                       │
                       └─(超时 or 取消)─→ failed(reason=evolution_timeout)
```

### 3.2 新字段

```sql
ALTER TABLE tasks ADD COLUMN
  hibernated_reason        text,
  hibernated_at            timestamptz,
  blocked_by_room_id       text,
  blocked_by_evolution_request_id text,
  hibernation_deadline     timestamptz,       -- 默认 2h
  wake_count               int DEFAULT 0,     -- 上限 2
  woken_at                 timestamptz;
```

### 3.3 F1→F2 切换

F1 模式下 chooser request_evolution 走 `on_request_fallback: marginal` 或 `fail`。F2 ship 后：

- 变律 room config 新增 `evolution.hibernate_on_request: true`（默认 true after F2）
- true → Task 进 hibernated；room-evolution-v1 启动 Task E
- false → F1 行为（fail / marginal）

这样 F2 roll out 时可以**按 room 灰度**开启，不强制所有 room 同时改行为。

## 4. room-evolution-v1 预定义 meta-room

Matrix kernel 自带的 meta-room（启动时内置注册，不走 manifest 编译）：

```yaml
room_definition_id: room-evolution-v1
room_key: room-evolution
accepted_task_types: [evolve_room]
workflow_paths:
  - path_id: binding_only_evolution
    workflow_template_id: wf-binding-evolution-v1
    is_default: true
evolution:
  pre_route_enabled: false          # 硬禁，防递归
seat_policy:
  authorized: matrix_system_agent, trine (human override)
```

### 4.1 6 个 Cell

| cell_key | 职责 |
|---|---|
| cell-draft-manifest-diff | 从 evolution_request 构造 manifest diff（只改 binding 字段；不造新 cell/workflow_template） |
| cell-submit-pr | 调云码 API create PR |
| cell-trigger-discussion | 开 Matrix discussion session，target room owner + variance 领域 expert |
| cell-await-approval | 轮询 discussion 状态（heartbeat / wait 机制）|
| cell-merge-pr | discussion resolved → 调云码 API merge |
| cell-verify-compile | 等云码 webhook → Matrix recompile-register → 确认新 version 生效 |

### 4.2 防递归

room-evolution-v1 自己**硬禁** `pre_route_enabled=true`。kernel 级 hardcode 校验：

```go
if room.ID == "room-evolution-v1" && room.Evolution.PreRouteEnabled {
    return fmt.Errorf("room-evolution-v1 cannot have pre_route_enabled=true (prevent recursion)")
}
```

## 5. Scheduler 唤醒逻辑

### 5.1 订阅 event

```go
// internal/service/variance/scheduler.go
func (s *Scheduler) OnRoomVersionUpgraded(event RoomVersionUpgradedEvent) {
    tasks := s.store.ListHibernatedTasks(event.RoomID)
    for _, task := range tasks {
        if task.WakeCount >= 2 {
            s.failTask(task, "evolution_did_not_resolve_fit")
            continue
        }
        s.wakeTask(task)   // status: hibernated → woken → running
                           // 重走 pre-route hook
    }
}
```

### 5.2 超时 reaper

```go
// 扩展现有 reaper
every 5min:
    for task in tasks WHERE status='hibernated' AND hibernation_deadline < now:
        task.status = 'failed'
        task.failure_reason = 'evolution_timeout'
```

## 6. 边界保护（4 项硬编）

| 边界 | 风险 | 防御 |
|---|---|---|
| **递归进化** | evolution room 自己触发 evolution → 死锁 | room-evolution-v1 硬禁 pre_route_enabled（§4.2） |
| **饥饿** | PR 永不批 → Task A 永久 hibernated | hibernation_deadline 默认 2h；超时 → failed |
| **并发重复提案** | N 个 task 同 gap → N 个 PR | evolution_requests 幂等 key `(room_id, gap_hash)` + 同 gap 聚合 |
| **回归不收敛** | Task A 唤醒后仍不 fit | wake_count 上限 2 次，超过 fail |

**用户锁定参数**：
- `hibernation_deadline` 默认 **2h**
- `wake_count` 上限 **2 次**

## 7. 与云码 P0-P2 联动

化律 F2 依赖云码：

| 云码 Phase | 提供给化律的能力 |
|---|---|
| 云码 P0（task #36）| Gitea + Matrix Code API：cell-submit-pr / cell-merge-pr 底层调用 |
| 云码 P1（task #37）| Workspace 协议：cell-draft-manifest-diff 写文件的环境 |
| 云码 P2（task #38）| Required status check + discussion ↔ PR 桥：cell-trigger-discussion + cell-await-approval 的审批通道 |

**变律 F2 不能独立 ship**，必须等云码 P0+P2 就位。

Recompile 触发路径（云码 P2 → Matrix）：
- Gitea webhook on merge → Matrix `/api/code/compile-and-verify`
- Matrix 执行 compile-room + register-room
- 成功 → emit event `room_version_upgraded`
- 该 event 是 F2 Scheduler 的唤醒信号源

## 8. Metrics 保留

Recompile 时新 workflow_paths 带空 metrics。registrar.go（F1 已实现的 merge 逻辑）会保留 existing metrics。F2 不需要额外处理。

## 9. v0.3 scope 外（用户锁定延后）

化律 v0.1 **不支持**：
- 新建 cell / skill / node_template / workflow_template
- Composition（cell 重排成新 workflow）
- Ephemeral workflow / Promotion
- 跨 room 编排

这些需人工 review（prompt 设计、测试、授权），自动化不可靠。

v0.1 能自动处理的 evolution 仅限 **binding 级**：
- 改 priority / tags / maturity
- 给 room 加/删 path（该 path 的 workflow_template 已存在，不新建）
- supersede / deprecate path

## 10. 关键设计判断（F2 LOCK 表）

| 判断 | 决策 |
|---|---|
| 进化机制 | **manifest 自编译**（PR → recompile），非 kernel mutation |
| Task 挂起方式 | **hibernated 状态机 + event 唤醒**（类 OS 进程切换） |
| hibernation_deadline | 默认 2h |
| wake_count 上限 | 2 次 |
| room-evolution-v1 | kernel 自带 meta-room，硬禁 pre_route_enabled |
| F1→F2 切换 | `evolution.hibernate_on_request` per-room 灰度 |
| 能力新增 | 不入 v0.1，延到 v0.2+ |
| 与云码关系 | 硬依赖 P0+P2 |
| 回滚 | `git revert` + recompile |

## Version History

### v0.1 (2026-04-20)
- 从变律 v0.3 F2 部分独立出来作为化律新 feature
- 5-seat discussion consensus（res-34f193886b）: 拆分合理
- Scope 固定：hibernation + scheduler + room-evolution-v1 + 自编译闭环
- 用户锁定：能力新增延后
- 云码 P0+P2 硬依赖说明
