---
aliases: [INDEX, MOC, vault-index]
tags: [moc, index]
---

# Matrix Vault — Map of Content

> Obsidian 图视图入口。所有跨树引用从这里能跳到。打开 graph view（`Ctrl/Cmd+G`）看连通拓扑。

## 🧠 Designs（活的设计文档）

按 [docs/00-VISION.md](docs/00-VISION.md) 5 层骨架组织：

- L3 接入 — `docs/30-integration/`
  - [[D21-plugin-protocol-v2|D21 — Plugin Protocol v2]]
  - [[D22-elemental-mcp|D22 — Elemental MCP]]
  - [[D33-plugin-claude-code-v1|D33 — Claude Code Plugin (v1.1)]] ⭐ 当前在做
  - [[D33-discussion-queue|D33 讨论队列]] — 3 条待 room 评审决议
- L4 治理 — `docs/40-governance/`
  - [[D19-intent-flow-steering|D19 — Intent Flow Steering]]
  - [[bianlu-routing|F1 变律 routing]]
- L5 演化 — `docs/50-evolution/`
  - [[huayu-evolution|F2 化律]]
- [[sdk/js/README|@matrix/plugin-sdk]] — Phase 1 skeleton（已起步）

## 🧪 Runs（organ_nail 测试产出）

`tests/organ_nail/harness_engineering/`

- [[tests/organ_nail/harness_engineering/README|Run 目录约定]]
- [[tests/organ_nail/harness_engineering/CHANGELOG|Run 时间线]]

### Accepted run（当前参考版）

`tests/organ_nail/harness_engineering/_accepted.txt` → `2026-04-25-S0.1-kimi-k2.5`

- [[2026-04-25-S0.1-kimi-k2.5/outputs/AGENTS|S0.1 AGENTS]]
- [[2026-04-25-S0.1-kimi-k2.5/outputs/ARCHITECTURE|S0.1 ARCHITECTURE]]
- [[2026-04-25-S0.1-kimi-k2.5/outputs/PLANS|S0.1 PLANS]]
- [[2026-04-25-S0.1-kimi-k2.5/outputs/docs/OBSERVABILITY|S0.1 OBSERVABILITY]]
- [[2026-04-25-S0.1-kimi-k2.5/outputs/docs/golden-principles|S0.1 Golden Principles]]
- [[2026-04-25-S0.1-kimi-k2.5/outputs/docs/quality-score|S0.1 Quality Score]]
- [[2026-04-25-S0.1-kimi-k2.5/outputs/docs/tech-debt-tracker|S0.1 Tech Debt]]

### Candidate run（待审）

- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/AGENTS|S0.3 AGENTS]]
- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/ARCHITECTURE|S0.3 ARCHITECTURE]] ⭐ 3 张 mermaid
- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/PLANS|S0.3 PLANS]]
- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/ADMISSION|S0.3 ADMISSION]] ⭐ 含 4 步序列图
- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/docs/OBSERVABILITY|S0.3 OBSERVABILITY]]
- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/docs/golden-principles|S0.3 Golden Principles]]
- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/docs/quality-score|S0.3 Quality Score]]
- [[2026-04-25-S0.3-E0-A0-L1-claude-opus-4.7/outputs/docs/tech-debt-tracker|S0.3 Tech Debt]]

#### S0.3 hooks（agent 治理新增，5 张流图）

- [[admission_check|hook · admission_check]]
- [[pre_action|hook · pre_action]]
- [[pre_commit|hook · pre_commit]]
- [[pre_release|hook · pre_release]]
- [[on_violation|hook · on_violation]]

## 🖼️ 图全集（一处看尽）

- [[docs/DIAGRAMS|DIAGRAMS — 22 张架构图汇总]] ⭐ 找图先来这里

## 📋 Process

- [[00-VISION]] — 宪法（价值 + 三柱 + 5 层骨架）
- [[USAGE-ARCHITECTURE]] — 使用方道路图
- [[docs/README|docs 总索引]]

## 📐 v1 Spec

L2 协议层（`docs/20-protocol/`）：
- [[concept-model|概念模型]] · [[contracts|契约]] · [[nail-protocol|钉协议]] · [[system-engineering|系统工程]] · [[api-rules|API 规则]] · [[data-ownership|数据归属]] · [[area|Area]] · [[room-compiler|Room Compiler]]

冻结实现细节：`docs/_frozen/v1-engineering/`

## 🐛 Process（Issues / Retros / Ops）

`docs/_process/`：issues · retro · ops

## 🌐 上游

- NailForge 仓库：`/Users/trine/windborneos/NailForge/`
- 当前器官钉：`harness_engineering S0.3-E0-A0-L1`
  - `family_map.yaml` · `architecture.md`（296 行 + 7 张 mermaid）
  - 9 action_nails + 1 organ_nail

## 标签约定

- `#design` — 设计文档（D 系列）
- `#run/S0.1` `#run/S0.3` — organ_nail 跑次
- `#type/output` — run 的产出文件
- `#type/spec` — 协议/规范
- `#status/v1` `#status/draft` `#status/accepted` `#status/candidate` `#status/superseded` — 文档生命周期
- `#area/agent-mesh` `#area/area` `#area/cockpit` `#area/discussion` `#area/evolution` — 特性轴
- `#organ-nail/harness_engineering` — 器官钉来源

## 用法提示

1. 打开 Obsidian → 选 `/Users/trine/windborneos/Matrix` 作为 vault
2. `Ctrl/Cmd+G` 打开 graph view，看 D33 ↔ S0.1 run ↔ S0.3 run 的连通图
3. 点击任何 wikilink 跳转
4. 用 `tag:#design` `tag:#run/S0.3` 在 search 里筛
5. D33 v1 内的 116 处 `[[baseline:X]]` 解析到 `_accepted.txt` 当前指向的 run（即 S0.1）
