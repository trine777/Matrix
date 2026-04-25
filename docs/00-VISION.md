# Matrix 宪法 · 价值 · 方向 · 骨架

Version: `v0.1 Draft`
Date: `2026-04-25`
Status: `Constitution — 描述不变量；版本只在骨架某层进化`
Owner: `trine`

---

## 0. 一句话价值

**Matrix 是 agent 的工作底座 / 房间的规则书。**

让任何 agent 框架以 plugin 形式接入；以三元组身份（caller × framework × model）+ attestation + 审计，形成**可审计、可治理、可进化**的 AI 协作。

> 房间是能力域（交付目标），agent 是手（按 contract 执行，无状态）。
> Matrix 不写代码、不下结论——只下发任务、监测过程、回收产物。

---

## 1. 长期方向（三柱，不变）

| # | 柱 | 一句话 |
|---|---|---|
| 1 | **虚拟后悔药** | 任意时点回看决策与执行链路，可回滚、可重放 |
| 2 | **个人 = 全栈团队** | 单人调度多 agent 形成完整交付能力 |
| 3 | **数据主权 L2-L3.5** | 关键资产链上锚定，治理可证 |

任何新功能都必须能映射到三柱之一，否则不收。

---

## 2. 骨架（5 层，不变；迭代只是某层进化）

| 层 | 关注 | 主决策 / 文档 |
|---|---|---|
| **L1 身份** | caller × framework × model · RBAC · 审计链 | D27 三元组 / D28 审计 / D30 业务文档 ACL |
| **L2 协议** | Room / Skill / Node / Flow / Box · manifest 描述语言 | v1-design/concept · ROOM-COMPILER · AREA · nail-protocol |
| **L3 接入** | 外部 agent 进 Matrix 的方式 | D21 Plugin Protocol v2 · D22 Elemental MCP · D31 AI-native · D33 Claude Code Plugin |
| **L4 治理** | 质量门 · attestation · routing | F1 变律 · quality_gates · artifact attestation gate |
| **L5 演化** | 自编译 · Hibernation · meta-room | F2 化律 (huayu) |

**不变性测试**：任何新 D-决策都必须能精确归到 L1-L5 之一。如果归不到，要么是分错层，要么是骨架有缺——后者需先讨论是否真的要加层。

---

## 3. 文档结构（映射骨架）

```
docs/
├── README.md                ← 入口索引
├── 00-VISION.md             ← 本文（宪法）
├── USAGE-ARCHITECTURE.md    ← 使用方道路图
├── 10-identity/             ← L1
├── 20-protocol/             ← L2
├── 30-integration/          ← L3
├── 40-governance/           ← L4
├── 50-evolution/            ← L5
├── _frozen/v1-engineering/  ← v1 冻结实现细节（state-machines / persistence / ...）
├── _iteration/              ← 当前 sprint 工作区（discussion-room 3×3 等）
└── _process/                ← issues / retro / ops
```

**已完成的设计按所属层永久落位**，不再"归档"——它就是骨架的一部分。
3×3 scaffold 是 sprint 工具不是架构，仅在 `_iteration/` 出现。
过程性资料（bug 追踪、复盘、SOP）进 `_process/`。

---

## 4. 三柱 ↔ 5 层 映射

| 柱 | 主要落在 |
|---|---|
| 虚拟后悔药 | L1 审计 + L4 attestation + L5 回放 |
| 个人 = 全栈团队 | L2 Room 编排 + L3 多 plugin 接入 |
| 数据主权 | L1 ACL + L4 治理 + （未来）链上锚定 |

---

## 5. 不变量（结构稳定性规则）

1. **顶层目录与 5 层一一对应** — 不增、不并、不拆。
2. **新决策先归层** — D-编号按所属层归位，不再按时间堆。
3. **3×3 scaffold 是工具不是架构** — 只在 `_iteration/` 内出现。
4. **完成 ≠ 归档** — 已实现的设计按所属层留在主结构里（它就是骨架）。
5. **临时性资料 `_` 前缀** — `_frozen` / `_iteration` / `_process` 显式低优先级，Glob 默认可跳过。

---

## 6. 当前已落的 D-决策映射检查

| D | 标题 | 归层 |
|---|---|---|
| D21 | Plugin Protocol v2 | L3 |
| D22 | Elemental MCP | L3 |
| D27 | Matrix as MCP Server (三元组身份) | L1 |
| D28 | 代码变更审计治理 | L1 |
| D29 | 多源数据语义一致性 | L4 |
| D30 | 业务文档管理 + 信息泄露防护 | L1 |
| D31 | AI-Native Agent Protocol | L3 |
| D33 | Claude Code Plugin | L3 |
| F1  | 变律 routing governance | L4 |
| F2  | 化律 self-evolution | L5 |

5 层全有归属，无空层、无歧义——骨架成立。

---

## 7. Version

- v0.1 (2026-04-25) — 初版草稿：一句话价值 + 三柱 + 5 层骨架 + docs 重组方案
