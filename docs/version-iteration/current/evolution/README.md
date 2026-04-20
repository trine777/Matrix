# Evolution 目录 · 变律 + 化律

Version: `v0.5`
Date: `2026-04-20`
Status: `Clean — 零云码依赖，F1 可立即启动`
Owner: `trine`
Layer: `agent-mesh / evolution`
Related:
  - `../_template/CONVENTIONS.md v0.1`
  - `../agent-mesh/D21-plugin-protocol-v2.md`
  - `../agent-mesh/D22-elemental-mcp.md`
  - `../code-forge/yunma-architecture.md v0.1`
  - `../../../memory/project_xingxie_worker.md`

---

## 拆分定位

原 v0.3 单一文档混了两个独立功能，经 5-seat discussion（res-34f193886b）**全票同意拆分**。现在两个独立 feature：

| Feature | 名 | Scope | 依赖 |
|---|---|---|---|
| **F1 · 变律 · 律库 + 择律** | 路由治理层 | binding 内联 / pre-route hook / 双源统计 / feedback / evolution_requests 表（人工消费）| 云码 P0 |
| **F2 · 化律** (huà lǜ) | 自编译进化层 | Hibernation 状态机 / Scheduler / room-evolution-v1 meta-room / 自编译闭环 | F1 ship + 云码 P0+P1+P2 |

**切点在 chooser `verdict`**：F1 输出 verdict，F2 消费 verdict。

## 目录

| 文件 | 内容 | Version |
|---|---|---|
| [bianlu-routing.md](./bianlu-routing.md) | F1 主 ADR（Codex PASS-WITH-MINOR 修订完成）| v0.4 |
| [bianlu-routing-phase-plan.md](./bianlu-routing-phase-plan.md) | F1 Phase A+B 排布（10-11.5d，**零外部前置**）| v0.5 |
| [huayu-evolution.md](./huayu-evolution.md) | F2 主 ADR | v0.1 |
| [huayu-phase-plan.md](./huayu-phase-plan.md) | F2 Phase C 排布（6-7d，GitHub webhook 即可）| v0.2 |
| [bianlu-composition-deployment.md](./bianlu-composition-deployment.md) | 延后到 v2-minor（composition / ephemeral / promotion）| v0.2 |
| REVIEW-v0.1.md / REVIEW-v0.1-gemma.md / REVIEW-v0.2-delta.md | 历次 review 记录 | — |

## Ship 顺序

```
(无外部前置) ─→ 变律 F1 (10-11.5d) ─→ [1-2 周观察期] ─→ 化律 F2 (6-7d)
                                          ↑                    ↑
                                   收集真实改动模式      GitHub webhook 已有
                                   反馈 F2 设计细节      零新基础设施
```

总时间：**18-21.5 天**（含拆分冗余 2-3 天）

**云码（Gitea 自持）是独立 P1-STRATEGIC feature**，不在本链。任何时候可单独启动。

## 核心术语

| 术语 | 定义 | 归属 |
|---|---|---|
| **变律** | 伞名：workflow 生命周期 + 进化 整体 | — |
| **律库**（Room 侧）| workflow_paths 内联 binding | F1 |
| **择律**（Task 侧）| kernel pre-route hook | F1 |
| **双源统计** | auto_metrics + feedback_metrics | F1 |
| **Chooser** | pre-route hook 内 3 verdict | F1 |
| **Meta-worker** | 外部 LLM 推理服务（非行械）| F1 |
| **evolution_requests** | 表存 chooser 的 request_evolution verdict | F1 |
| **化律** | 专名：自编译进化层 | F2 |
| **Hibernation** | Task 进挂起 + event 唤醒 | F2 |
| **room-evolution-v1** | Matrix kernel 自带的 meta-room | F2 |
| **自编译进化** | manifest diff → PR → recompile → re-register | F2 |

## 版本管理

每份文档独立 semver。F1 的 bianlu-routing 系列在 v0.3；F2 的 huayu 系列从 v0.1 起。

- Status 流：Draft → Reviewed → Stable → Deprecated
- Major bump：设计核心假设变化
- Minor bump：新增章节 / scope 调整 / safeguard 补充

## Version History

### v0.5 (2026-04-20) — 清除云码误依赖
- 发现云码 **不是**变律/化律前置；两者可用 Matrix 内部 + GitHub webhook 跑完
- F1 从 "需云码 P0" 改为 "零外部前置"，立即可启
- F2 从 "硬依赖云码 P0+P1+P2" 改为 "用 GitHub webhook + API"
- 云码降级独立 P1-STRATEGIC feature（自主主权方向）
- bianlu-routing-phase-plan → v0.5 / huayu-phase-plan → v0.2

### v0.4 (2026-04-20)
- 拆分执行：原 v0.3 单文档拆为 F1 变律路由 + F2 化律进化两套文档
- 5-seat discussion inst-9ea4d742d28087 共识
- 旧 bianlu-workflow-lifecycle.md v0.3 + bianlu-phase-plan.md v0.3 被 supersede（保留在 git history）

### v0.3 (2026-04-20)
- 单文档 v0.3（自编译 + Hibernation 混在一起）

### v0.2 (2026-04-20)
- F2/F3/F4/F6/F7 accept；composition deferred

### v0.1 (2026-04-20)
- 初版 Draft，BLOCK verdict
