# 变律 v0.1 Codex Review

Reviewer: codex-rescue
Date: 2026-04-20
Verdict: **BLOCK**
Status: Superseded by v0.2 (see REVIEW-v0.2-delta.md for resolution matrix)

## 7 HIGH Findings

| # | Title | Summary |
|---|---|---|
| F1 | Schema conflict | v0.1 内联 `room.workflows`，与现有 `workflow_paths` ref 模型（`internal/service/admin.go L160-L172`, `compiler/emitter.go L251-L258`, `plugin.go L1738-L1784`）直接冲突。建议：workflow_template 保留 canonical + room-scoped binding 层。|
| F2 | Chooser 职责膨胀 | v0.1 让 chooser 同时做路由、composition、evolution。建议：收窄到 `route / marginal_route / request_evolution` 3 verdict，proposer 单独组件。|
| F3 | 首 node cell 违反路由时序 | v0.1 把 chooser 做成 workflow first-node，但 Matrix 路由先选 `workflow_template_id` 再载入 node（`plugin.go L1738-L1780`），加上行械 execution-only scope，放在行械执行链里违反 scope。建议：改 kernel pre-route hook。|
| F4 | Ephemeral safeguards 不足 | v0.1 的 `ttl+max_runs+composition_hash` 不够。建议：composition_hash 含 room+cell 版本；禁 ephemeral-on-ephemeral；过期 two-phase（non-routable → gc_pending → GC）。|
| F5 | Missing references | ADR 引用 D15/D27/D32 但这些文件在当前 repo 快照不存在。违反 CONVENTIONS.md 规定。建议：补 ADR 或 inline 假设。|
| F6 | Composition 入 v0.1 过早 | 行械非推理型 + Gemma 能力有限 + Fire 未建，composition 是 v0.1 最大风险。建议：剥离到 v2-minor。|
| F7 | Approval tier 内部不一致 | 一处说 need_new_cell 必须人批，另一处说可 cell-level self-approve via Fire。建议：v0.1 明确 new cell/new template/authz 变更必须人批。|

## 5 Open Questions (Q1-Q5)

- Q1 composition in v1？→ 不要 ship
- Q2 ephemeral 注册 kernel vs room？→ kernel 专用 service
- Q3 chooser LLM 默认？→ auto（rule 优先，LLM 仅 fallback）
- Q4 Promotion 阈值？→ 仅作 proposal trigger，不自动 promote
- Q5 Cross-room 进化？→ v0.1 不支持，仅 emit decompose stub

## Verdict: BLOCK

Direction is promising, but schema / control-plane / authz 冲突未解决前不该启动实施。

## 已在 v0.2 处理的要点（完整矩阵见 REVIEW-v0.2-delta.md）

- F2/F3/F4/F6/F7 全部 RESOLVED
- F1 PARTIAL（binding 模型方向对，持久化形态待 v0.3）
- F5 NOT_ADDRESSED（v0.3 需 inline 假设）
- 5 open questions 全部有决策
