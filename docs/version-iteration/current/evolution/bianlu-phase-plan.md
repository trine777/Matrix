# 变律 · Phase 排布 + 依赖 + 验收（v0.3 自编译 + hibernation 版）

Version: `v0.3`
Date: `2026-04-20`
Status: `Reviewed — 自编译模型 + hibernation 锁定，与云码合并工作链`
Owner: `trine`
Layer: `agent-mesh / evolution / plan`
Related:
  - [bianlu-workflow-lifecycle.md v0.3](./bianlu-workflow-lifecycle.md)
  - [bianlu-composition-deployment.md v0.2](./bianlu-composition-deployment.md)（deferred）
  - [../code-forge/yunma-phase-plan.md v0.1](../code-forge/yunma-phase-plan.md)
  - `../../../memory/project_xingxie_worker.md`

---

## 1. Scope（v0.3 确定）

**入**（用户锁定）：
- A1 workflow_paths entry 内联 binding 字段
- A2 auto_metrics 采集管道 + failure_attribution 归因
- A3 feedback API（auth 对齐 D21）
- A4 binding 进化走自编译（manifest diff + PR + recompile）
- B1 pre-route hook 规则层
- B2 Meta-worker 合同 + 3 tier provider
- B3 route wiring / B4 request_evolution + Task 进 hibernated
- B5 chooser fallback
- C1 Task 状态机加 hibernated / woken / wake_count
- C2 room-version-upgraded event + scheduler 唤醒
- C3 room-evolution-v1 meta-room + 6 cells
- C4 Compile 为云码 PR 的 required status check
- C5 registrar.go metrics merge 逻辑

**不入**（v0.3 明确延后）：
- ❌ 新建 cell / skill / node_template / workflow_template（用户锁定）
- ❌ Composition / Ephemeral / Promotion（bianlu-composition-deployment.md）
- ❌ 跨 room 编排
- ❌ Task hibernation 的用户 UI / Web 观察面板

## 2. 前置依赖（v0.3 合并云码）

| 项 | 状态 | 阻塞 |
|---|---|---|
| 云码 P0 Gitea + Matrix Code API 骨架 | pending (task #36) | **硬阻塞**：manifest 存储 + PR flow + recompile hook |
| 云码 P1 workspace 协议 | pending (task #37) | 软依赖（Task E 写 manifest diff 时用）|
| 云码 P2 verify + review bridge | pending (task #38) | **硬阻塞**：required status check + discussion ↔ PR 桥 |
| Matrix compiler 管线 | 已就位 | — |
| D27 三元组身份 | 已就位 | — |
| 行械 v1 (#33) | pending | 软依赖（A2 event 源）|

**关键判断**：v0.3 **强绑云码 P0-P2**。云码不 ready 前，变律落不了自编译模型。

## 3. Phase 拆解

### Phase A — Room 侧（compiler + storage）

**A1. Compiler 扩展：Manifest → binding 内联**
- `internal/compiler/ir.go`：`WorkflowDecl` + `RoomDecl` 新增字段
  - WorkflowDecl: Priority, Tags, Maturity, IsDefault, Label, Supersedes
  - RoomDecl: Evolution *EvolutionDecl
- `internal/compiler/validator.go`：路径强制 path_id；binding 字段类型校验
- `internal/compiler/emitter.go L253-L258`：wfPaths 构造多拼 binding 字段，填默认值
- 工作量：**1-1.5 天**

**A2. auto_metrics 采集管道**
- Event subscriber 订阅 task_lifecycle + workflow_run_ended
- 失败归因：design_failure / external_failure / unknown（来自 artifact.failure_kind）
- bayesian_lcb + rolling 7/30day 每小时批量计算
- 写入 `workflow_paths[i].auto_metrics`（JSONB in place update）
- 工作量：**2-3 天**

**A3. feedback API**
- `POST /api/workflow/{room_id}/path/{path_id}/feedback`
- Body: `{quality_score, usefulness_score, issue?, suggestion?}`
- Auth：caller 从 `Authorization + X-Caller-ID + X-Agent-ID` 头取（D21/D27）
- 同 caller 对同 path_id 只保留最新
- 工作量：**0.5 天**

**A4. Registrar metrics merge**
- `internal/compiler/registrar.go`：register-room 时若 room_definition 已存在，**保留现有 workflow_paths[i].auto_metrics + feedback_metrics**
- 新 path_id 的 metrics 初始化为空
- 删除的 path_id 走 archive（不立刻删，保 audit）
- 工作量：**1 天**

**Phase A 总：4.5-6 天**

### Phase B — Kernel pre-route hook

**B1. Rule 层 scoring**
- 新模块 `internal/service/variance/chooser.go`
- 接入 kernel route engine（`internal/service/plugin.go L1738-L1799` 的 EnterRoom 路径）
- Score formula: priority*0.2 + tag_overlap*0.3 + bayesian_lcb*0.3 + feedback_decayed*0.2 - maturity_penalty
- PathHint 优先 bypass
- 工作量：**1.5 天**

**B2. Meta-worker 合同 + provider 切换**
- HTTP client 封装（`internal/service/variance/metaworker.go`）
- 4-tier provider: rule / gemma / claude / auto
- JWT 发 token + 3s timeout + error -> baseline fallback
- 工作量：**2 天**

**B3. Route wiring**
- Chooser verdict → kernel 创建 instance（route/marginal）或 emit evolution_request + Task 挂 hibernated（request_evolution）
- 工作量：**0.5 天**

**B4. evolution_requests 表 + emit 逻辑**
```sql
CREATE TABLE evolution_requests (
  request_id text PRIMARY KEY,
  room_id text,
  gap_hash text,
  gap_description text,
  closest_path_id text,
  recommended_kind text,  -- only binding-level in v0.3
  status text DEFAULT 'open',
  spawned_task_id text,  -- Task E
  source_task_ids text[],  -- Tasks A (聚合多个)
  created_at timestamptz
);
CREATE UNIQUE INDEX ON evolution_requests(room_id, gap_hash) WHERE status = 'open';
```
- 幂等：同 (room_id, gap_hash) 聚合
- 工作量：**0.5 天**

**B5. Chooser fallback + 错误兜底**
- Meta-worker 超时 / 5xx → top rule score as marginal_route
- baseline 也 fail → Fail(reason=...)
- 工作量：**0.5 天**

**Phase B 总：5 天**

### Phase C — Hibernation + 进化闭环

**C1. Task 状态机扩展**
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
- 状态转移校验
- 工作量：**1 天**

**C2. Scheduler 唤醒逻辑**
- 新订阅：`event room_version_upgraded`
- Query hibernated WHERE blocked_by_room_id = ev.room_id
- wake_count 检查（>= 2 → fail）
- status hibernated → woken → 重新路由
- Reaper 扩展：扫超时 hibernated → fail(evolution_timeout)
- 工作量：**1.5 天**

**C3. room-evolution-v1 meta-room 预定义**
- Matrix kernel startup 时内置注册（不走 compiler）
- 6 cells 预定义（cell-draft-manifest-diff / cell-submit-pr / cell-trigger-discussion / cell-await-approval / cell-merge-pr / cell-verify-compile）
- 硬编 `pre_route_enabled: false`
- 工作量：**2-3 天**（cell prompt + 云码 API 对接占大头）

**C4. Compile as required status check（接云码 P2）**
- Matrix 暴露 `/api/code/compile-and-verify` webhook
- Gitea PR required status check 指向此
- 云码 webhook 到 Matrix → 触发 compile-room → 成功 register-room → emit room_version_upgraded
- 工作量：**1 天**

**Phase C 总：5.5-6.5 天**

### v0.3 全量

| Phase | 工作量 | 依赖 |
|---|---|---|
| A | 4.5-6 天 | 云码 P0（task #36）|
| B | 5 天 | A1 |
| C | 5.5-6.5 天 | A + B + 云码 P2（task #38）|
| **总** | **15-17.5 天** | |

**对比 v0.2 估算的 7-10 天**：v0.3 因加 hibernation + 云码联动 + 自编译闭环，工作量**上升 60%**，但 scope 真闭环（不是纸面）。

## 4. 依赖图

```
云码 P0 (task #36) ──────────┐
(Gitea + Matrix Code API 骨架) │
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
                            ├── B4 evolution_requests 表
                            └── B5 fallback
                                    │
                                    ▼
            C1 Task hibernated 状态
                    │
                    ├── C2 Scheduler 唤醒
                    ├── C3 room-evolution-v1 meta-room
                    │       │
                    │       └── 云码 P1 workspace (task #37) for manifest edit
                    │
                    └── C4 Compile as status check
                            │
                            └── 云码 P2 verify + review bridge (task #38)
```

## 5. 投 matrix_iteration 的 task 拆分

| Task | 名字 | 产物 | 依赖 |
|---|---|---|---|
| T1 | 变律 v0.3 Review（Codex + 讨论）| review_report | — |
| T2 | A1 compiler binding 扩展 | ir.go + validator + emitter 改 + 单测 | T1 + #36 |
| T3 | A2 auto_metrics 管道 | event subscriber + 归因 + 聚合 | T2 |
| T4 | A3+A4 feedback API + registrar metrics merge | 端点 + merge 逻辑 | T2 |
| T5 | B1 pre-route hook rule layer | chooser.go + scoring + PathHint | T2 |
| T6 | B2 meta-worker 合同 + provider 切换 | metaworker.go + JWT | T5 |
| T7 | B3+B4+B5 wiring + evolution_requests + fallback | route + stub + 兜底 | T6 |
| T8 | C1 Task hibernated 状态机 | DB migration + state machine | T7 |
| T9 | C2 Scheduler 唤醒 | event subscriber + reaper | T8 |
| T10 | C3 room-evolution-v1 meta-room | 6 cells + 云码 API 对接 | T9 + #37 |
| T11 | C4 Compile as status check | webhook + status check 路径 | T10 + #38 |

## 6. 验收标准

### Phase A 验收
- 新 room（manifest 含 evolution 块）register 后，workflow_paths entry 正确含 priority/tags/maturity/空 metrics
- 现有 room（无 evolution 块）register 后，workflow_paths entry 有默认 binding（priority=10, maturity=stable, tags=[]）
- 投 task 到 room → auto_metrics.runs_total 正确 +1；failure_kind 正确归因
- `POST /workflow/{room}/path/{path}/feedback` 写入成功；caller 从 auth 头取；同 caller 重复保最新
- Room recompile（manifest 无 metrics 改动）→ DB 中 metrics 保留

### Phase B 验收
- `pre_route_enabled: true` room → 所有新 task 经 hook
- Top rule score ≥ 0.7 → 直接 ROUTE，不调 meta-worker
- Top rule score < 0.7 + chooser_agent_tier=auto → 调 meta-worker
- Meta-worker 超时 3s → baseline route top rule score as marginal
- PathHint 存在 → 绕 hook 直通
- Fitness 全低 → emit evolution_request + Task 进 hibernated
- 同 gap_hash 10 分钟内 2 task → 聚合到同一 evolution_request

### Phase C 验收
- Task hibernated deadline 2h；超时 → failed(evolution_timeout)
- room_version_upgraded event 发出 → 匹配的 hibernated tasks 唤醒
- Task 被唤醒后 wake_count +1；重走 pre-route；若仍不 fit → 再 hibernated（至 wake_count==2 fail）
- room-evolution-v1 Task E 完整走 6 cell：draft diff → PR → discussion → approval → merge → compile → emit event
- Manifest compile 失败 → PR required status check 失败 → 不能 merge
- `git revert` + 触发 recompile → room 回滚到前一 version

## 7. 风险 + 缓解

| # | 风险 | 概率 | 影响 | 缓解 |
|---|---|---|---|---|
| 1 | 云码 P2 未 ready 导致 C4 阻塞 | 中 | 高 | 云码 + 变律 合并 milestone，不独立并行 |
| 2 | Hibernation 超时 / 唤醒 bug 导致 task stuck | 中 | 高 | Reaper 定期扫 + metrics 面板（wake_count / hibernated 时长分布）|
| 3 | evolution_request 幂等失败 → 重复 PR | 中 | 中 | UNIQUE INDEX `(room_id, gap_hash) WHERE status=open`；PR create 前二次查 |
| 4 | Meta-worker 成本不可控（Claude API）| 中 | 中 | 默认 `rule` tier；Prometheus 统计 + budget 上限 |
| 5 | auto_metrics 归因错误 | 高 | 中 | 初期保守（unknown 默认不扣）；定期 human audit |
| 6 | Compiler 扩展影响既有 room register | 中 | 高 | 所有新字段 optional 带默认；既有 room 重跑 compile 不破坏 |
| 7 | room-evolution-v1 自己出 bug → 进化链断 | 低 | 高 | 硬拒递归；reaper 扫 stuck Task E；人工 override 机制 |

## 8. Open Questions 最终状态

所有 v0.2 open questions 在 v0.3 已锁，不再开放。详见 bianlu-workflow-lifecycle.md v0.3 §10。

## 9. 下一步

**必做前置**（与云码合并）：
1. **云码 P0 ship**（task #36）— Gitea + Matrix Code API 骨架 + trailer verify + webhook
2. **云码 P2 部分 ship**（task #38）— required status check + discussion ↔ PR 桥

**v0.3 启动**：
1. Codex delta review v0.3（验证 F1/F5/MEDIUM/LOW 是否真锁）
2. 讨论 room 对抗评审（重点：自编译 + hibernation 是否有隐藏死锁）
3. 若 review pass → 启动 T2（A1 compiler 扩展）

## Version History

### v0.3 (2026-04-20)
- Scope 收窄到 binding-level evolution（能力新增延后，用户锁定）
- Phase A/B/C 对齐自编译模型 + hibernation 模型
- 与云码合并 milestone（不再独立并行）
- 估算 14.5-17.5 天（含自编译闭环 + hibernation + meta-room）
- 11 个 task 投递清单（T1-T11）
- 所有 v0.2 open questions 锁定

### v0.2 (2026-04-20)
- Scope 收窄（A1 改 binding，B1 改 pre-route hook，B4/Phase C deferred）
- Meta-worker 概念引入

### v0.1 (2026-04-20)
- 初版 Phase 拆解，BLOCK verdict
