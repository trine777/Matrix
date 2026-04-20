# 变律 (biànlǜ) · Workflow 生命周期与进化

Version: `v0.3`
Date: `2026-04-20`
Status: `Reviewed — 自编译 + hibernation 模型锁定，能力新增延后`
Owner: `trine`
Layer: `agent-mesh / evolution`
Related:
  - `../_template/CONVENTIONS.md v0.1`
  - `../agent-mesh/D21-plugin-protocol-v2.md`
  - `../agent-mesh/D22-elemental-mcp.md`
  - `../code-forge/yunma-architecture.md v0.1`（自编译底座依赖云码）
  - `../../../memory/project_xingxie_worker.md`

---

## 定位

**Matrix = Flow City 2.0 实现层**。变律通过 Matrix compiler 管线把 Flow City manifest 的 binding + evolution 声明落到 DB。

**进化 = manifest 自编译**。不是 Matrix kernel 的运行时 mutation，是 manifest 的 PR → recompile → re-register 循环（复用云码基础设施）。

**Task 挂起 = Hibernation 模型**。Task A 遇 evolution 请求 → 挂起 → Task E 跑进化 → room version 升级 event → Task A 唤醒重路由。

---

## 目录

| 文件 | 内容 | Version |
|---|---|---|
| [bianlu-workflow-lifecycle.md](./bianlu-workflow-lifecycle.md) | 主 ADR | v0.3 |
| [bianlu-composition-deployment.md](./bianlu-composition-deployment.md) | 延后到 v2-minor | v0.2 |
| [bianlu-phase-plan.md](./bianlu-phase-plan.md) | Phase 排布（合并云码工作链）| v0.3 |
| REVIEW-v0.1.md / REVIEW-v0.1-gemma.md / REVIEW-v0.2-delta.md | 历次 review 记录 | — |

---

## v0.3 核心变化

| 改动 | v0.2 | v0.3 |
|---|---|---|
| Binding 存储 | "新表 or JSON 扩展 未锁" | **内联 workflow_paths entry**（选项 A LOCK） |
| 进化机制 | Matrix kernel 内部 mutation（隐含） | **自编译**（manifest PR + recompile） |
| Task 被阻塞时 | 直接 fail | **hibernated** + 事件唤醒（类进程切换） |
| 能力新增（新 cell/skill） | 模糊 | **不入 v0.3，延后** |
| 与云码关系 | 两个独立 feature | **合并为同一工作链**（变律依赖云码底座） |
| 缺失 ADR 引用 | 指向不存在文件 | **inline 假设** |

---

## v0.3 scope

**入**：
- workflow_paths entry 内联 binding 字段（priority/tags/maturity/metrics）
- Flow City Manifest `evolution` 块（opt-in pre_route_enabled）
- Matrix compiler 扩展（ir.go / emitter.go / registrar.go）
- Task hibernated 状态机 + scheduler 唤醒
- room-evolution-v1 预定义 meta-room（6 cells，硬禁 pre_route_enabled）
- pre-route hook rule 层 + meta-worker fallback
- evolution_requests 独立表
- 自编译链路：manifest PR → 云码 merge → Matrix auto recompile-register
- Metrics 保留：registrar merge 现有 metrics

**不入**（延后到 v2-minor 或后续）：
- 新建 cell / skill / node_template / workflow_template（需人工 review）
- Composition（agent 组合现有 cells 成新 workflow）
- Ephemeral workflow / Promotion 机制
- 跨 room 编排
- 非结构化 task 语义匹配

---

## 术语速查

| 术语 | 定义 |
|---|---|
| **变律** | Workflow 生命周期 + 进化整体 |
| **律库** | Room 的 workflow_paths（含 binding）集合 |
| **择律** | kernel pre-route hook 的决策过程 |
| **双源统计** | auto_metrics（客观）+ feedback_metrics（主观）|
| **Chooser** | pre-route hook 内的选择组件，输出 3 verdict |
| **Meta-worker** | 服务 pre-route fallback 的外部推理 HTTP 服务（非行械）|
| **PathHint** | task.input 字段，强制指定路径，绕过 hook |
| **自编译进化** | manifest diff → PR → recompile → re-register 循环 |
| **Hibernation** | Task 遇进化请求挂起，事件驱动唤醒 |
| **room-evolution-v1** | Matrix kernel 自带的 meta-room，执行进化任务链 |
| **evolution_request** | evolution_requests 表里的一条记录（gap + 提案）|

---

## 版本管理

- v{major}.{minor}，每次修改 bump minor
- 状态：Draft → Reviewed → Stable → Deprecated
- 文档 semver ≠ 运行时资产版本

---

## Version History

### v0.3 (2026-04-20)
- 框架重定位：Matrix = Flow City 2.0 实现层
- 自编译进化机制（manifest diff + recompile）
- Hibernation 模型（hibernated → woken → running）
- room-evolution-v1 预定义 meta-room
- 用户锁定：能力新增不入 v0.3
- F1 锁选项 A / F5 inline / MEDIUM/LOW 全 LOCK
- 与云码合并工作链

### v0.2 (2026-04-20)
- F2/F3/F4/F6/F7 accept；composition deferred；Meta-worker 概念引入

### v0.1 (2026-04-20)
- 初版 draft，BLOCK verdict
