# 化律 · Phase 排布（F2）

Version: `v0.2`
Date: `2026-04-20`
Status: `Draft — 等 F1 ship + 观察期后启动，清除云码误依赖`
Owner: `trine`
Layer: `agent-mesh / evolution / automation / plan`
Related:
  - [huayu-evolution.md v0.1](./huayu-evolution.md)（主 ADR）
  - [bianlu-routing-phase-plan.md v0.3](./bianlu-routing-phase-plan.md)（F1，前置必要）
  - [../code-forge/yunma-phase-plan.md v0.1](../code-forge/yunma-phase-plan.md)

---

## 1. Scope（F2 v0.1 锁定）

**入**：
- C1 Task 状态机扩展（hibernated / woken / wake_count）
- C2 Scheduler 订阅 room_version_upgraded event + 唤醒
- C3 room-evolution-v1 预定义 meta-room（6 cells 预定义）
- C4 Compile as required status check（接 GitHub webhook；云码是可选替代）
- C5 F1 evolution_requests 表接 scheduler（从人工看板切换到自动化消费）

**不入**（延到 v0.2+）：
- ❌ 新建 cell / skill / node_template / workflow_template（用户锁定）
- ❌ Composition / Ephemeral / Promotion
- ❌ 跨 room 编排
- ❌ Task hibernation 可视化 UI

## 2. 前置依赖

| 项 | 状态 | 阻塞 |
|---|---|---|
| **变律 F1 ship** | 未 ship | **硬阻塞**：F2 消费 F1 的 chooser verdict + evolution_requests 表 |
| **F1 观察期** | 未开始 | 软依赖：观察数据反馈 F2 细节 |
| **编译触发机制** | 可用 | GitHub webhook 已够（matrix-os 已有 webhook 基础设施）|
| **PR create/merge API** | 可用 | GitHub API（或未来云码 API）|
| ~~云码 P0/P1/P2~~ | **不再硬依赖** | 用 GitHub webhook + API 即可；云码是未来"自主主权"选项，不阻塞 F2 |

**F2 用 GitHub 作 manifest 仓 + webhook 驱动 recompile 即可**。Gitea / 云码是可选的自持替代，不在 F2 关键路径上。

## 3. Phase 拆解（C1-C5）

### C1. Task 状态机扩展

```sql
ALTER TABLE tasks ADD COLUMN
  hibernated_reason text,
  hibernated_at timestamptz,
  blocked_by_room_id text,
  blocked_by_evolution_request_id text,
  hibernation_deadline timestamptz,
  wake_count int DEFAULT 0,
  woken_at timestamptz;
```
- 状态转移校验（running → hibernated → woken → running）
- DB migration + 既有 task 向后兼容
- 工作量：**1 天**

### C2. Scheduler 唤醒 + 超时

- 新订阅：`event room_version_upgraded`
- Query hibernated WHERE blocked_by_room_id = event.room_id
- wake_count 检查（>= 2 → fail）
- status hibernated → woken → 重新路由（进入 chooser）
- Reaper 扩展：扫 hibernation_deadline 到期 → fail(evolution_timeout)
- 工作量：**1.5 天**

### C3. room-evolution-v1 meta-room 预定义

- Matrix kernel startup 时内置注册（bypass compiler）
- 6 cells 预定义（cell prompts + **GitHub API** 对接占大头；未来如迁云码，改调用即可）:
  - cell-draft-manifest-diff（读 evolution_request.gap + closest_path，生成 diff）
  - cell-submit-pr（调 GitHub API `POST /repos/{owner}/{repo}/pulls`）
  - cell-trigger-discussion（开 Matrix discussion session）
  - cell-await-approval（轮询 discussion resolved，用现有 wait/heartbeat）
  - cell-merge-pr（调 GitHub API `PUT /repos/{owner}/{repo}/pulls/{n}/merge`）
  - cell-verify-compile（等 compile event + register 成功，emit room_version_upgraded）
- 硬编 `pre_route_enabled: false`（防递归）
- 工作量：**2-3 天**

### C4. Compile as required status check

- Matrix 暴露 `/api/code/compile-and-verify` webhook 供 PR status check 调用（GitHub checks API 兼容）
- GitHub webhook → Matrix 触发 compile-room → 成功 register-room → emit event `room_version_upgraded`
- 失败 → status check failed → PR 无法 merge
- 工作量：**1 天**

### C5. F1 → F2 切换：evolution_requests 接 scheduler

- F1 的人工看板保留
- 新增 room config `evolution.hibernate_on_request: true` → Scheduler 自动消费 open evolution_requests，创建 Task E + Task A hibernated
- 灰度：逐 room 开启，不强制
- 工作量：**0.5 天**

**F2 总：6-7 天**（F1+F2 总 16-18.5 天 + 2-3 天拆分冗余 = **18-21.5 天**）

## 4. 依赖图

```
F1 ship 完成 ────────────────┐
                             │
F1 观察期 1-2 周 ────────────┤
                             │
GitHub webhook 就绪 ─────────┤   ← matrix-os 已有，无需新建
                             │
                             ▼
                    C1 Task 状态机扩展
                             │
                             ├── C2 Scheduler 唤醒 + 超时
                             ├── C3 room-evolution-v1 meta-room
                             └── C4 Compile as status check
                                         │
                                         ▼
                                    C5 F1→F2 切换
                                         │
                                         ▼
                                    F2 ship 完成
                                    进化全自动化闭环
```

## 5. 投 matrix_iteration 的 task 拆分

| Task | 名字 | 产物 | 依赖 |
|---|---|---|---|
| T1 | 化律 v0.1 Review | Codex + 讨论 | F1 ship + 观察期完成 |
| T2 | C1 Task 状态机扩展 | DB migration + 状态机 | T1 |
| T3 | C2 Scheduler 唤醒 + 超时 reaper | event subscriber + reaper 扩展 | T2 |
| T4 | C3 room-evolution-v1 meta-room | 6 cells + GitHub API 对接 | T3 |
| T5 | C4 Compile as status check | GitHub webhook + checks API | T4 |
| T6 | C5 F1→F2 切换 | 灰度配置 + scheduler 消费 open requests | T5 |

F2 共 6 个 task（T1-T6）。

## 6. 验收标准

### C1 验收
- DB migration 跑通；既有 task 查询不破坏
- 状态转移校验：不能 running → woken 直接跳（必须经 hibernated）
- hibernation_deadline 字段可写入

### C2 验收
- 手工 emit room_version_upgraded event → 匹配 hibernated task 状态 hibernated → woken → running
- wake_count 从 0 → 1；第二次唤醒 → 1 → 2；第三次唤醒 → fail(evolution_did_not_resolve_fit)
- hibernation_deadline 2h 到期 → reaper fail(evolution_timeout)

### C3 验收
- Matrix startup 自动注册 room-evolution-v1（idempotent）
- 尝试 register room-evolution-v1 with pre_route_enabled=true → 被硬拒（error）
- Task E 跑完 6 节点流程：手动喂一个 evolution_request → 生成 diff → PR → discussion → approval → merge → compile → event emit
- 整链耗时 < 5 分钟（discussion 人工 approve 时间不计）

### C4 验收
- GitHub PR 页面显示 `matrix-compile-and-verify` 作为 required check
- Manifest 语法错 → check 失败 → merge 被阻
- Manifest OK → check 成功 → merge 允许 → Matrix 自动 register-room → emit event

### C5 验收
- Room 配置 `hibernate_on_request: true` → chooser request_evolution 时 Task A 进 hibernated + Task E 自动创建
- Room 配置 `hibernate_on_request: false`（默认 F1 模式）→ 仍走 on_request_fallback（fail / marginal）
- Scheduler 每分钟扫 open evolution_requests，未绑 spawned_task_id 的自动创建 Task E

## 7. 风险 + 缓解

| # | 风险 | 概率 | 影响 | 缓解 |
|---|---|---|---|---|
| 1 | ~~云码 P2 未 ready~~ 已去除 | — | — | F2 用 GitHub webhook + checks API 即可，云码是可选自持替代 |
| 2 | Hibernation 超时/唤醒 bug → task stuck | 中 | 高 | Reaper 定期扫 + metrics 面板（wake_count / hibernated 时长分布）|
| 3 | evolution_request 重复 PR | 中 | 中 | 幂等 key `(room_id, gap_hash) WHERE open` + PR create 前二次查 |
| 4 | room-evolution-v1 自己出 bug → 进化链断 | 低 | 高 | 硬拒递归 + reaper 扫 stuck Task E + 人工 override 机制 |
| 5 | 灰度切换混乱 | 中 | 中 | 按 room 灰度；追加 metrics：per-room hibernate_on_request on/off 比例 |

## 8. Ship 后观察

F2 ship 后监控：
- Task hibernated 平均时长（应 < 30min 健康，> 2h 频繁代表 discussion 审批慢）
- wake_count 分布（多数应 0 或 1；大量 2 → evolution 质量不佳）
- evolution_request 从 created 到 resolved 的 p50/p95 延迟
- Task E 失败率（>20% → room-evolution-v1 的某个 cell 需要修）

观察 1 个月后决定是否推进 v0.2（新建 cell 能力 / composition / 跨 room 等）。

## Version History

### v0.2 (2026-04-20) — 清除云码硬依赖
- 云码 P0+P1+P2 从硬依赖改为可选（GitHub webhook + API 足矣）
- cell-submit-pr / cell-merge-pr 接 GitHub API，未来可切云码
- §4 依赖图换成 "GitHub webhook 就绪" 行（已有）
- §5 T4/T5 去掉云码依赖；§7 风险 1 退役
- 云码降级独立 P1-STRATEGIC feature

### v0.1 (2026-04-20)
- 从变律 v0.3 Phase C 抽出独立
- 5-seat discussion consensus 拆分为独立 feature
- 硬依赖 F1 ship + 观察期 + ~~云码 P0+P1+P2~~
- 估 6-7 天（仅 F2 自身，不含前置）
- 6 个 task 投递清单
- 用户锁定：能力新增延后 v0.2+
