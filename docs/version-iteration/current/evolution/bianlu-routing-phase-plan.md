# 变律 · 律库 + 择律 · Phase 排布（F1）

Version: `v0.5`
Date: `2026-04-20`
Status: `Reviewed — 0 外部前置，立即可启`
Owner: `trine`
Layer: `agent-mesh / evolution / routing / plan`
Related:
  - [bianlu-routing.md v0.3](./bianlu-routing.md)（主 ADR）
  - [huayu-phase-plan.md v0.1](./huayu-phase-plan.md)（F2 计划，依赖本文档完成）
  - [../code-forge/yunma-phase-plan.md v0.1](../code-forge/yunma-phase-plan.md)（P0 是本文档前置）

---

## 1. Scope（F1 锁定）

**入**：
- A1 Compiler binding 扩展（ir.go / validator / emitter）
- A2 auto_metrics 采集管道 + failure_attribution 归因
- A3 Feedback API（auth 对齐 D21）
- A4 registrar metrics merge 逻辑
- B1 pre-route hook rule 层
- B2 Meta-worker 合同 + 4-tier provider
- B3 route wiring（route / marginal_route）
- B4 evolution_requests 表 + 人工看板端点
- B5 Chooser fallback + 错误兜底

**不入（延到 F2 化律）**：
- ❌ Task hibernated 状态机
- ❌ Scheduler 唤醒逻辑
- ❌ room-evolution-v1 meta-room
- ❌ 自编译闭环

## 2. 前置依赖

| 项 | 状态 | 阻塞 |
|---|---|---|
| Matrix compiler 管线 | 已就位 | — |
| `workflow_paths` JSONB 字段 | 已就位 | — |
| register-room API | 已就位 | — |
| Task lifecycle events | 已就位 | — |
| D27 三元组身份 | 已就位 | — |
| 行械 v1（task #33）| pending | 软依赖 A2（event source 更完整，v1 也能跑）|

**F1 零新基础设施依赖**：所有所需能力 Matrix repo 内已存在。manifest 继续住 Matrix repo（现 `docs/` 目录），修改走普通 git PR。

~~云码（#36/#37/#38）~~ — **不是** F1 前置。Manifest 用 GitHub 就够，云码是独立"自主主权"方向 feature，可任意后置。

## 3. Phase 拆解

### Phase A — Room 侧

**A1. Compiler binding 扩展**
- `internal/compiler/ir.go`：WorkflowDecl + RoomDecl 新增字段
- `internal/compiler/validator.go`：path_id 强制 mandatory；binding 字段类型校验
- `internal/compiler/emitter.go L253-L258`：wfPaths 构造多拼 binding 字段，填默认值
- 工作量：**1-1.5 天**

**A2. auto_metrics 采集管道**
- Event subscriber 订阅 task_lifecycle + workflow_run_ended
- failure_attribution：design / external / unknown
- bayesian_lcb + rolling 7/30day 每小时批量计算
- 写入 `workflow_paths[i].auto_metrics`（JSONB in-place update）
- 工作量：**2-3 天**

**A3. Feedback API**
- `POST /api/workflow/{room_id}/path/{path_id}/feedback`
- Body: `{quality_score, usefulness_score, issue?, suggestion?}`
- Auth 从 Authorization + X-Caller-ID + X-Agent-ID 头取
- 同 caller 对同 path_id 只保留最新
- 工作量：**0.5 天**

**A4. Registrar metrics merge**
- register-room 时，若 room_definition 已存在，保留现有 auto_metrics + feedback_metrics
- 新 path_id metrics 初始化为空
- 删除的 path_id 走 archive
- 工作量：**1 天**

**Phase A 总：4.5-6 天**

### Phase B — Kernel pre-route hook

**B1. Rule 层 scoring**
- 新模块 `internal/service/variance/chooser.go`
- 接入 kernel route engine（`plugin.go L1738-L1799` 的 EnterRoom 路径）
- Score formula: priority*0.2 + tag_overlap*0.3 + bayesian_lcb*0.3 + feedback_decayed*0.2 - maturity_penalty
- PathHint 优先 bypass
- 工作量：**1.5 天**

**B2. Meta-worker 合同 + provider 切换**
- HTTP client 封装（`internal/service/variance/metaworker.go`）
- 4-tier provider: rule / gemma / claude / auto
- JWT token + 3s timeout + error → baseline fallback
- 工作量：**2 天**

**B3. Route wiring**
- Chooser verdict → kernel 决策（route/marginal → 正常 instance；request_evolution → emit evolution_request event + 走 on_request_fallback）
- **F1 模式**：Task **不 hibernate**，走 fail 或 marginal（room config 控制）
- 工作量：**0.5 天**

**B4. evolution_requests 表 + 看板端点**
```sql
CREATE TABLE evolution_requests (...);
CREATE UNIQUE INDEX ON evolution_requests(room_definition_id, gap_hash) WHERE status='open';
```
- 幂等 key `(room_id, gap_hash)` 聚合
- `GET /api/admin/evolution-requests` 看板列表
- `POST /api/admin/evolution-requests/{id}/resolve | /reject`
- 工作量：**1 天**

**B5. Chooser fallback + 错误兜底**
- Meta-worker 超时 / 5xx / schema 违规 → baseline marginal_route
- Baseline 也 fail → Fail(reason=...)
- 工作量：**0.5 天**

**Phase B 总：5.5 天**

### F1 全量

| Phase | 工作量 | 依赖 |
|---|---|---|
| A | 4.5-6 天 | 云码 P0 |
| B | 5.5 天 | A1 |
| **F1 总** | **10-11.5 天** | |

**对比 v0.2 估算 7-10 天**：因拆分冗余 + Meta-worker 契约完整实现，略升。

## 4. 依赖图

```
(无外部前置阻塞)
    │
    ▼
A1 compiler binding 扩展
    │
    ├── A2 auto_metrics 管道
    ├── A3 feedback API
    └── A4 registrar metrics merge
          │
          ▼
      B1 pre-route hook rule
          │
          ├── B2 meta-worker 合同
          ├── B3 route wiring
          ├── B4 evolution_requests 表 + 看板
          └── B5 fallback
                │
                ▼
           F1 ship 完成
           观察期 1-2 周
                │
                ▼
           启动 F2 化律
```

**F1 是 Matrix 内部自闭环 feature**，不等任何新基础设施。

## 5. 投 matrix_iteration 的 task 拆分

| Task | 名字 | 产物 | 依赖 |
|---|---|---|---|
| T1 | 变律 F1 v0.4 Review 已完成 | Codex PASS-WITH-MINOR 修订 commit a6345ea | — |
| T2 | A1 compiler binding 扩展 | ir.go + validator + emitter + 单测 | T1（无外部前置）|
| T3 | A2 auto_metrics pipeline | event subscriber + 归因 + 聚合 | T2 |
| T4 | A3+A4 feedback API + registrar merge | 端点 + merge 逻辑 | T2 |
| T5 | B1 pre-route hook rule | chooser.go + scoring + PathHint | T2 |
| T6 | B2 meta-worker + provider | metaworker.go + JWT | T5 |
| T7 | B3+B4+B5 wiring + evolution_requests 看板 + fallback | route + 表 + 看板端点 + 兜底 | T6 |

F1 共 7 个 task（T1-T7）。

## 6. 验收标准

### Phase A 验收
- 新 room（manifest 含 evolution 块）register 后，workflow_paths entry 正确含 priority/tags/maturity/空 metrics
- 现有 room（无 evolution 块）register 后，entry 有默认 binding（priority=10, maturity=stable, tags=[]）
- 投 task 到 room → auto_metrics.runs_total 正确 +1；failure_kind 正确归因
- feedback 端点写入成功；caller 从 auth 头取；同 caller 重复保留最新
- Recompile → DB 现有 metrics 被保留

### Phase B 验收
- `pre_route_enabled: true` room → 新 task 经 hook
- Top rule score ≥ 0.7 → ROUTE，不调 meta-worker
- Top rule score < 0.7 + tier=auto → 调 meta-worker
- Meta-worker 超时 3s → baseline route top rule score as marginal_route
- PathHint 存在 → 绕 hook 直通
- fitness 全低 → emit evolution_request + Task 走 on_request_fallback（默认 `marginal`）
- 同 gap_hash **open 状态**多 task → 聚合同一 request（append source_task_ids + seen_count++ + last_seen_at 更新，不建新行）
- 看板 `GET /api/admin/evolution-requests` 列出 open 请求；运维可 resolve / reject

### Phase B 额外验收（v0.4 L2 补齐 resolve/reject 状态流）
- `POST /api/admin/evolution-requests/{id}/resolve` body=`{resolution_note}` → status=resolved + resolved_by(从 auth 取) + resolved_at + resolution_note 持久化
- `POST /api/admin/evolution-requests/{id}/reject` body=`{rejection_reason}` → status=rejected + rejection_reason 持久化
- resolve/reject 后相同 gap_hash 再出现 request_evolution → 新建 open 行（不复用已 resolved/rejected 的行）
- Task instance 的 pre_route_verdict_snapshot 字段正确持久化：route/marginal/request_evolution 三种 verdict 的全部字段都可查回
- F1 模式 + verdict=request_evolution + fallback=marginal → snapshot.fallback_applied=marginal + snapshot.evolution_request_id 填写
- Room config `on_request_fallback: fail` → Task 标 failed，失败原因 `request_evolution_pending`，snapshot.fallback_applied=fail

## 7. 风险 + 缓解

| # | 风险 | 概率 | 影响 | 缓解 |
|---|---|---|---|---|
| 1 | ~~云码未 ready~~ 已除依赖 | — | — | F1 零外部前置，立即可启 |
| 2 | auto_metrics 归因错误（external 误算 design）| 高 | 中 | 初期保守（unknown 默认不扣）+ 定期 human audit |
| 3 | Meta-worker 成本不可控 | 中 | 中 | 默认 `rule` tier；用量统计 + budget 上限 |
| 4 | Compiler 扩展破坏既有 room register | 中 | 高 | 所有新字段 optional 带默认；既有 room 重跑 compile 不破坏 |
| 5 | evolution_requests 表膨胀（人工看板跟不上）| 中 | 中 | 到 F2 自动化处理；F1 期可加 owner 通知告警 |

## 8. F1 ship 后的观察期（5-seat 共识）

F1 ship 后**插 1-2 周观察期**，期间收集：
- 哪些 room 的 pre_route_enabled 真开启
- chooser 的 verdict 分布（route vs marginal vs request_evolution 比例）
- evolution_requests 真实积累模式（哪些 gap 最频繁，是 binding 微调还是需要新 workflow）
- meta-worker 调用成本 + 延迟

**反馈用于 F2 化律 v0.1 设计细化**。观察期结束前不启 F2。

## Version History

### v0.5 (2026-04-20) — 清除云码误依赖
- 发现云码 (#36/#37/#38) **不是 F1 前置**
- F1 的 A1 compiler 扩展纯 Go 代码改动，manifest 继续住 Matrix repo，走 GitHub 普通 PR
- §2 依赖表重写（零外部前置）
- §4 依赖图重画（F1 自闭环）
- §5 task T1 标记已完成（Codex review）、T2 依赖 T1 不依赖 #36
- §7 风险表第 1 条退役
- 云码降级为独立 P1-STRATEGIC feature（自主主权方向，可任意后置）

### v0.4 (2026-04-20) — Codex F1 delta MINOR fix
- §6 Phase B 验收更新：dedupe 语义改为 unique-while-open（去"10 分钟"）；默认 fallback 锁 marginal
- §6 新增 "Phase B 额外验收"：resolve/reject 状态流 + resolution_note/rejection_reason 持久化 + pre_route_verdict_snapshot 全面覆盖
- 与 bianlu-routing.md v0.4 同步

### v0.3 (2026-04-20) — F1 切块
- 从原 bianlu-phase-plan.md v0.3 拆出 F1 部分
- 移除 Phase C（Hibernation + scheduler + meta-room 已迁到 huayu-phase-plan v0.1）
- 加 §8 观察期 + 反馈入 F2
- 估 10-11.5 天
