# 变律 (biànlǜ) · Workflow 生命周期与进化

Version: `v0.2`
Date: `2026-04-20`
Status: `Reviewed-Partial — see REVIEW-v0.2-delta.md; v0.3 needed to close F1/F5 + 2 MEDIUM`
Owner: `trine`
Layer: `agent-mesh / evolution`
Related:
  - `../_template/CONVENTIONS.md v0.1`
  - `../agent-mesh/D21-plugin-protocol-v2.md`
  - `../agent-mesh/D22-elemental-mcp.md`
  - `../../../memory/project_xingxie_worker.md`（inline 假设见 v0.3）
  - `REVIEW-v0.1.md` / `REVIEW-v0.1-gemma.md` / `REVIEW-v0.2-delta.md`

## 目录

| 文件 | 内容 | Version |
|---|---|---|
| [bianlu-workflow-lifecycle.md](./bianlu-workflow-lifecycle.md) | 主 ADR：binding + 双源统计 + kernel pre-route hook | v0.2 |
| [bianlu-composition-deployment.md](./bianlu-composition-deployment.md) | 延后到 v2-minor（composition + ephemeral + promotion）| v0.2 |
| [bianlu-phase-plan.md](./bianlu-phase-plan.md) | Phase 排布（收窄到 binding + feedback + chooser + fallback） | v0.2 |
| REVIEW-v0.1.md | Codex v0.1 深度 review（BLOCK） | — |
| REVIEW-v0.1-gemma.md | Gemma 可读性 review | — |
| REVIEW-v0.2-delta.md | Codex 对 v0.2 的 delta review（PARTIAL） | — |

## 核心概念速查

| 术语 | 定义 |
|---|---|
| **变律** | Workflow 生命周期+进化整体 |
| **律库**（Room 侧） | workflow_bindings，挂 priority/tags/maturity/双源统计 |
| **择律**（Task 侧） | kernel pre-route hook（v0.2 不是 first-node cell） |
| **双源统计** | auto_metrics（客观） + feedback_metrics（主观） |
| **Chooser** | 输出 route / marginal_route / request_evolution 3 verdict |
| **Evolution Proposer** | 独立组件（v0.2 仅 stub） |
| **Meta-worker** | 轻量推理 worker，服务 pre-route fallback（非行械） |

## 版本管理

- v{major}.{minor}，每次修改 bump minor
- 状态：Draft → Reviewed → Stable → Deprecated
- 文档 semver ≠ 运行时资产版本（后者 `key-vN`）
- 跨文件引用带版本号

## Version History

### v0.2 (2026-04-20)
- 基于 5-seat discussion (inst-d4cd1671ed...) + Codex REVIEW-v0.1，解决 F2/F3/F4/F6/F7
- F1 PARTIAL（binding 持久化合同未锁），F5 NOT_ADDRESSED（D15/D27/D32 仍缺）
- composition + ephemeral + promotion deferred 到 v2-minor
- 工作量 14.5-19 天 → 7-10 天（Codex 建议 8-11 天）

### v0.1 (2026-04-20)
- 初版 draft，BLOCK verdict
