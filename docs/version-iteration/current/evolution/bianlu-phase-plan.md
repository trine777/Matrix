# 变律 · Phase 排布 + 依赖 + 验收（v0.2 收窄版）

Version: `v0.2`
Date: `2026-04-20`
Status: `Reviewed-Partial — Codex delta 指出估算 8-11 天更现实；F1/F5 未锁`
Owner: `trine`
Layer: `agent-mesh / evolution / plan`
Related:
  - [bianlu-workflow-lifecycle.md v0.2](./bianlu-workflow-lifecycle.md)
  - [bianlu-composition-deployment.md v0.2](./bianlu-composition-deployment.md)（deferred）
  - [REVIEW-v0.1.md](./REVIEW-v0.1.md) / [REVIEW-v0.2-delta.md](./REVIEW-v0.2-delta.md)
  - `../../../memory/project_xingxie_worker.md`（行械 scope，v0.3 需 inline）

## 1. Scope 收窄（v0.1 → v0.2）

| 原项 | v0.2 状态 |
|---|---|
| A1 workflow schema 扩展 | **保留，改造成 binding** |
| A2 auto_metrics 采集管道 | 保留，加 design vs external 归因 |
| A3 feedback API | 保留，auth-source 对齐 D21 |
| A4 workflow lifecycle API | 保留，对齐既有 `room-evolve` 语义 |
| B1 cell-workflow-chooser 契约 | **改 pre-route hook 规则层** |
| B2 kernel first-node enforcement | **删除**，改 kernel pre-route hook wiring |
| B3 route-by-chosen | 改，kernel 内直接消费 hook 输出 |
| B4 composition + ephemeral | **deferred-to-v2-minor** |
| B5 request-evolution 出口 | 保留 stub（v0.3 改用 event/table，不用 artifact） |
| B6 chooser fallback | 保留 |
| C1-C4 Evolution Proposer/Approval/Apply/Promotion | **全 deferred** |

## 2. 前置依赖

| ID | 项 | 状态 | 阻塞关系 |
|---|---|---|---|
| #35 | Room asset 固化 repo + loader | pending | **硬阻塞 A1**（binding schema 走 asset） |
| #33 | 行械 v1 | pending | **软依赖 A2**（无行械也能用 task lifecycle events 初步） |
| Meta-worker 组件 | 未立项 | **硬阻塞 B1-fallback** | v0.2 新引入 |

## 3. Phase 拆解

### Phase A — Room 侧

**A1. workflow_bindings schema 扩展**
- v0.3 锁选项 A：每 `workflow_paths` entry 扩展内联字段（`path_id` 强制 mandatory）
- 字段：`priority, tags[], maturity, supersedes, superseded_by, added_at, auto_metrics, feedback_metrics`
- 必须走 #35 asset 固化
- **工作量：1-2 天（依赖 #35）**

**A2. auto_metrics 采集管道**
- Event subscriber 订阅 task_lifecycle + workflow_run_ended
- **v0.2 新增**：failure_attribution（design / external / unknown）
- bayesian_lcb、rolling 7/30day 每小时批量
- **工作量：2-3 天**

**A3. feedback API**
- `POST /api/workflow/{path_id}/feedback`
- Body: `{quality_score, usefulness_score, issue?, suggestion?}`
- **auth 对齐 D21**：caller 从 Authorization + X-Caller-ID + X-Agent-ID 取
- 同 caller 对同 path_id 只保留最新
- **工作量：0.5 天**

**A4. binding lifecycle API（对齐既有 `room-evolve`）**
- `POST /api/admin/room/{id}/binding/add`
- `POST /api/admin/room/{id}/binding/update`（改 priority/tags/maturity）
- `POST /api/admin/room/{id}/binding/deprecate`
- `POST /api/admin/room/{id}/binding/supersede`
- `GET /api/room/{id}/bindings`
- 统一走 #35 asset 固化，改动触发 asset PR
- **工作量：1-1.5 天**

**Phase A 总：5-7 天**

### Phase B — Task 侧（pre-route hook）

**B1. Pre-route hook Step 1+2：规则层**
- kernel route engine 加 hook step
- Step 1 拉 bindings；Step 2 deterministic scoring
- `PathHint 绕过 hook 直通路由`（v0.3 规则）
- 全硬编，不调 LLM
- **工作量：1-1.5 天**

**B3. Route wiring**
- Hook 输出 → kernel 构建 instance on 选定 `workflow_template_id`
- **工作量：0.5 天**

**B1-fallback. Pre-route hook Step 3：meta-worker 调用**
- 仅 Step 2 score < 0.7 时触发
- Meta-worker HTTP 端点（Claude/Gemma，room config 切换）
- 3 类 verdict
- **工作量：Codex 建议 3-4 天**（含 auth/provider/config/timeout/tests）

**B5. request_evolution stub**
- **v0.3 改用独立 event/table**（pre-route 在 instance 创建前，不能用 artifact）
- 仅落 metadata 供人后续处理，不触发 proposer
- **工作量：0.5 天**

**B6. Chooser fallback + 错误兜底**
- Meta-worker 超时 / 5xx / schema 违规 → 回退 baseline（top rule-score）
- Baseline 也 fail → Fail(reason=...)
- **工作量：0.5 天**

**Phase B 总：3-4 天（+Meta-worker 3-4 天 = 6-8 天）**

### Phase C — 整体 deferred

Phase C 进观察期后的 v2-minor 再定。观察期收集 evolution_request stub 的 event 作为实际需求证据。

### v0.2 全量

| Phase | 工作量 | 前置 |
|---|---|---|
| Meta-worker 组件 | 3-4 天 | 无 |
| A1 bindings schema | 1-2 天 | #35 |
| A2 auto_metrics | 2-3 天 | A1 + #33 软依赖 |
| A3 feedback API | 0.5 天 | A1 |
| A4 lifecycle API | 1-1.5 天 | A1 + #35 |
| B1 hook rule layer | 1-1.5 天 | A1 |
| B3 route wiring | 0.5 天 | B1 |
| B1-fallback meta call | (含 meta-worker 内) | Meta-worker + B1 |
| B5 request_evolution stub (event/table) | 0.5 天 | B1 |
| B6 fallback + errors | 0.5 天 | B1-fallback |
| **总（并行优化后）** | **8-11 天** | （Codex 建议估算） |

## 4. 依赖图

```
#35 (asset 固化) ──┬── A1 bindings ──┬── A2 auto_metrics
                   │                  │
                   │                  ├── A3 feedback
                   │                  ├── A4 lifecycle
                   │                  │
                   │                  └── B1 rule ──┬── B3 wiring
                   │                                ├── B5 stub
                   │                                ├── B6 fallback
                   │                                │
                   │                                └── B1-fallback meta
                   │                                       ▲
Meta-worker 组件 ─────────────────────────────────────────┘
(独立, 3-4 天)                        
                                                      ▼
                                                   所有就绪后 → v0.2 ship
                                                   → 观察期 → v2-minor Phase C
```

## 5. 投 matrix_iteration 的 task 拆分

| Task | 名字 | 产物 | 依赖 |
|---|---|---|---|
| T1 | 变律 v0.3 Review | 锁 F1 binding 持久化 + F5 inline refs | — |
| T2 | Meta-worker 组件 | HTTP 端点 + Claude/Gemma 后端 + 3-verdict schema | — |
| T3 | A1 bindings schema + migration | asset 固化下的 room 定义更新 | T1 pass + #35 |
| T4 | A2 auto_metrics pipeline | event subscriber + 归因 + 聚合 | T3 + #33 软依赖 |
| T5 | A3+A4 feedback + lifecycle API | 6 端点（1 feedback + 5 lifecycle） | T3 |
| T6 | B1 pre-route hook rule layer | kernel hook + scoring | T3 |
| T7 | B1-fallback meta + B3 wiring | B1 + T2 | T6 + T2 |
| T8 | B5 evolution_request stub (event) + B6 fallback | stub event + baseline | T7 |

## 6. 验收标准

### Meta-worker
- `/meta-worker/decide` 接收 `{task, scored_bindings}`，返回 3 verdict
- LLM backend 可配（room config）
- 超时 ≤ 3s；超时/5xx 返回错误 verdict，kernel 走 baseline

### Phase A
- `GET /api/room/{id}/bindings` 返回完整结构
- 投 task → auto_metrics 正确 +1；失败归因正确填写
- `POST /workflow/{path_id}/feedback` caller 从 auth 取；同 caller 重复保最新
- `deprecate` → 从 chooser 候选剔除
- 所有变更触发 asset PR（#35 集成）

### Phase B
- 任一 room 配 `pre_route_enabled: true` → 新 task 必经 hook
- rule 层高 score 直通
- meta-worker fallback 正确路由
- meta-worker 超时 → baseline，不阻塞
- 所有 fitness < 0.4 → emit evolution_request event（不触发 proposer）
- PathHint 直通（绕 hook 验证）

## 7. 风险 + 缓解

| 风险 | 概率 | 影响 | 缓解 |
|---|---|---|---|
| Pre-route hook 延迟 | 中 | 中 | rule ≤ 5ms；meta-worker 超时 3s + baseline；`pre_route_enabled` per-room 开关 |
| Meta-worker 成本 | 中 | 中 | 默认 `rule`；用量统计 + budget 上限 |
| auto_metrics 归因错误 | 高 | 中 | 初期保守（unknown 默认不扣 workflow 分）|
| #35 未完成阻塞 A | 高 | 高 | 项目层 P0 |
| Meta-worker schema 不向后兼容 | 低 | 中 | schema semver，每次 bump 带 migration |
| pre_route_enabled 默认 false 导致没人用 | 中 | 中 | smart-data area 默认开 |

## 8. Open Question 最终状态

| 问题 | v0.2 决策 |
|---|---|
| Q1 composition 入 v0.1？ | 不入，整体 deferred |
| Q2 ephemeral 注册 kernel 还是 room？ | 整体 deferred；推荐 kernel 专用 service |
| Q3 chooser LLM 默认？ | 默认 rule，LLM 仅 fallback |
| Q4 Promotion 阈值？ | 整体 deferred；澄清为 proposal trigger + diversity |
| Q5 Cross-room 进化？ | v0.2 不支持，chooser 仅输出 decompose stub（event）|

## 9. 下一步

**必做前置**（v0.3 Review 阶段）：
1. 锁 F1 binding 持久化（选项 A：扩展 workflow_paths entry）
2. F5：inline D15/D27/D32 假设，不再引用缺失 ADR
3. F5：inline `project_xingxie_worker.md` 行械 scope 到 ADR 文本
4. 改 B5 `request_evolution` 从 artifact 改为独立 event/table
5. 定 PathHint 绕 hook 规则
6. 定 Meta-worker auth / provider / room-config 存储

**v0.3 通过后**：
- T2 Meta-worker（无前置）
- T3 A1 bindings（依赖 #35）

## Version History

### v0.2 (2026-04-20)
- Scope 收窄（A1 改 binding，B1 改 pre-route hook，B4/Phase C deferred）
- 引入 Meta-worker 2 天（Codex 重估 3-4 天）
- 工作量 14.5-19 天 → 8-11 天
- Codex delta：F1 PARTIAL，F5 NOT_ADDRESSED，2 MEDIUM + 2 LOW 待 v0.3

### v0.1 (2026-04-20)
- 初版 Phase 拆解（14.5-19 天）
- BLOCK verdict
