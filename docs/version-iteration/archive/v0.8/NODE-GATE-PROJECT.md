# Node Gate：节点放行三门 — 项目管理

Version: `v0.2`
Date: `2026-03-20`
Status: `Active — execution_summary 补齐中`
Owner: `Matrix post-v1`

---

## 1. 项目概述

为 `finish-node` 增加过程门和质量门，从"只验结构"升级为"结构+过程+质量"三层放行机制。

- 需求文档：`NODE-QUALITY-GATE.md` v0.8
- 需求分析：`NODE-QUALITY-GATE-ANALYSIS.md` v0.3
- 技术方案：`NODE-QUALITY-GATE-TECH.md` v0.3

## 2. 交付模块

```
Module A ──► Module B ──► Module C ──► Module D
  三门骨架      评定轨        执行摘要      观测→切换
  已完成       已完成        待实现        待数据
```

---

### Module A：三门骨架（已完成）

结构门 + 过程门 + 规则轨。

| 交付物 | commit | 状态 |
|--------|--------|------|
| `runStructureGate`（改名） | `4747a96` | 已完成 |
| `runProcessGate`（从 `_process` 读 skill coverage） | `4747a96` | 已完成 |
| `runHardRules`（min_word_count + empty_content + section_missing） | `f7de2cf` | 已完成 |
| `FinishNodeResp` 增加 `ProcessGate` + `QualityGate` | `4747a96` | 已完成 |
| `nodeGatePolicies` map（node-article-write） | `4747a96` | 已完成 |
| 17 个测试（结构 4 + 过程 5 + 硬规则 5 + 集成 3） | `f7de2cf` | 已完成 |

---

### Module B：评定轨 shadow（已完成）

内建规则评分器 + 外部 HTTP LLM 评定服务。

| 交付物 | commit | 状态 |
|--------|--------|------|
| `runAssessmentTrack`（内建 5 维度评分） | `403906e` | 已完成 |
| `callQualityGateService`（HTTP 调外部评定） | `bf773f9` | 已完成 |
| `quality-gate/http-server.js`（Kimi/Claude LLM + 规则兜底） | `702e8f6` | 已完成 |
| service_unavailable = skipped, score=0, 不回退 | `2db410c` | 已完成 |
| `previous_quality_gate` 注入 retry contract | `2db410c` | 已完成 |
| 评定轨测试（shadow + skip + service_unavailable + 集成） | `403906e` | 已完成 |

---

### Module C：执行证据摘要（待实现）

把过程门证据源从 `artifact._process` 切换到 `finish-node.execution_summary`。

| # | 任务 | 估算 | 状态 |
|---|------|------|------|
| C1 | `ExecutionSummary` 类型定义 | 5 min | 待实现 |
| C2 | `FinishNodeReq` 增加 `ExecutionSummary` 字段 | 5 min | 待实现 |
| C3 | `runProcessGate` 改为从 `ExecutionSummary` 读取（替代 `_process`） | 20 min | 待实现 |
| C4 | `FinishNode` 持久化 `execution_summary` 到 `gate_result` JSONB | 15 min | 待实现 |
| C5 | `ReviewStatusResp` 增加 `execution_summary` 返回 | 15 min | 待实现 |
| C6 | `DeliverableResp` 增加 `execution_summary` 返回 | 10 min | 待实现 |
| C7 | 过程门测试改为传 `ExecutionSummary`（替代 `_process`） | 20 min | 待实现 |
| C8 | FinishNode 集成测试：含 execution_summary 的完整三门 | 20 min | 待实现 |
| C9 | review/deliverable 测试：验证 execution_summary 返回 | 15 min | 待实现 |

**Module C 总估算：~2 小时**

接口变更：
- `FinishNodeReq` 增加可选 `ExecutionSummary` 字段
- `ReviewStatusResp` 增加 `execution_summary`
- `DeliverableResp` 增加 `execution_summary`
- 不改 DB schema（存入已有 `gate_status` JSONB）

---

### Module D：观测 → 切换（待数据）

| # | 任务 | 依赖 |
|---|------|------|
| D1 | 部署 Module A + B + C，开始收集数据 | Module C 完成 |
| D2 | 2 周后导出对照数据（quality_score vs reviewer_decision） | D1 |
| D3 | 分析相关性，确定阈值 | D2 |
| D4 | 评定轨 shadow → enforced（如相关性成立） | D3 |

**Module D 总估算：代码 5 min，运营决策 2 周**

---

## 3. 里程碑

| 里程碑 | 交付物 | 状态 |
|--------|--------|------|
| M1: Module A 完成 | 三门骨架 + 17 测试 | ✅ 已完成 |
| M2: Module B 完成 | 评定轨 shadow + LLM + 反馈注入 | ✅ 已完成 |
| M3: Module C 完成 | execution_summary 全链路 | ✅ 已完成 |
| M4: PR + 部署 | 线上三门 + 执行摘要 | ⬜ 待提交 |
| M5: Module D 决策 | shadow → enforced | ⬜ 待数据 |

## 4. 风险登记

| 风险 | 概率 | 影响 | 缓解 |
|------|------|------|------|
| 硬规则误判（如 500 字阈值过高） | 中 | 合理短产出被拦 | 阈值可在 policy 中调整 |
| LLM 评定分数不稳定 | 高 | 影子模式数据波动大 | 硬规则兜底 + service_unavailable skip |
| 评定服务不可用 | 低 | 评定轨 skip | skip_reason: service_unavailable，不伪造 |
| finish-node 延迟增加 | 低 | Agent 体验 | 规则轨 < 1ms，评定轨 < 15s，幂等兜底 |
| execution_summary 可被伪造 | 中 | 过程门被绕过 | 质量门评的是产物不是摘要；影子模式对照验证 |
| 过程门 risk_level 与质量无相关性 | 中 | 假设不成立 | 影子模式验证后再决定 |

## 5. 当前状态

- [x] 需求文档 v0.8 通过
- [x] 需求分析 v0.3 通过
- [x] 技术方案 v0.3 通过
- [x] **Module A** — 三门骨架
- [x] **Module B** — 评定轨 shadow + LLM + 反馈注入
- [x] **Module C** — execution_summary 全链路 — `a3a6d5a`
- [x] PR #13 merged + 部署（2026-03-20）
- [ ] **Module D** — 观测 + 决策 ← **当前（观测期开始）**
