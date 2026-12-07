# Docs Index · Matrix

Version: `v0.6`
Date: `2026-04-25`
Status: `Active Index — 5 层骨架结构（按 00-VISION 宪法组织）`
Owner: `trine`

---

## 入口三件套

| 文件 | 用途 |
|---|---|
| [`00-VISION.md`](./00-VISION.md) | 宪法：核心价值 · 三柱方向 · 5 层骨架 · 不变量 |
| [`USAGE-ARCHITECTURE.md`](./USAGE-ARCHITECTURE.md) | 使用方道路图：外部怎么开进来、里面怎么走、结果怎么拿 |
| [`DIAGRAMS.md`](./DIAGRAMS.md) | 架构图全集（mermaid 镜像视图） |

---

## 5 层骨架（详见 [`00-VISION.md`](./00-VISION.md)）

| 层 | 关注 | 当前文档 |
|---|---|---|
| [`10-identity/`](./10-identity/) | **身份**：三元组 / RBAC / 审计链 / ACL | placeholder（D27/D28/D30 待落地） |
| [`20-protocol/`](./20-protocol/) | **协议**：Room / Skill / Node / Flow / Box · manifest 描述语言 | concept-model · contracts · nail-protocol · system-engineering · api-rules · data-ownership · area · room-compiler |
| [`30-integration/`](./30-integration/) | **接入**：外部 agent / human 进 Matrix | D21 plugin protocol v2 · D22 elemental MCP · D33 claude-code plugin · cockpit |
| [`40-governance/`](./40-governance/) | **治理**：质量门 · attestation · routing | D19 intent flow steering · F1 变律 (bianlu-routing) · P1.2 外挂命令门 · P1.3 World Model 结构门 |
| [`50-evolution/`](./50-evolution/) | **演化**：自编译 · Hibernation · meta-room | F2 化律 (huayu) |

---

## 仓内沉降区（低优先级，Glob 默认可跳过）

| 目录 | 内容 |
|---|---|
| [`_frozen/v1-engineering/`](./_frozen/v1-engineering/) | v1 冻结实现细节：state-machines · persistence · plugin-api · review-api · main-chains |
| [`_iteration/`](./_iteration/) | 当前 sprint 工作区：discussion-room 3×3（runtime 列 active）+ feature-scaffold 模板 |
| [`_process/`](./_process/) | 流程资料：issues · retro · ops |

---

## 仓外归档

`~/_archive/Matrix-cleanup-2026-04-25/`

| 子目录 | 内容 |
|---|---|
| `demo-extract/` | 2026-03 早期 demo 提取（23 文件） |
| `iteration-archive/` | version-iteration v0.1-v0.9 历史 |
| `historical-2026-04-25/` | POST-V1 · area v1 3×3 sediment · F1 phase plan · evolution REVIEW v0.1/v0.2 · 各旧 README |
| `docs-pre-reorg/` | 本次重组前 docs/ 全量快照 |

---

## 不变量

1. 顶层目录与 5 层一一对应——不增、不并、不拆
2. 新决策按所属层归位（D-编号不再按时间堆）
3. 3×3 scaffold 是 sprint 工具不是架构——只在 `_iteration/` 出现
4. 完成 ≠ 归档——已实现的设计按所属层留在主结构里（它就是骨架）
5. `_` 前缀目录显式低优先级
