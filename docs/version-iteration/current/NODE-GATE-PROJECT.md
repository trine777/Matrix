# Node Gate：节点放行三门 — 项目管理

Version: `v0.1`
Date: `2026-03-19`
Status: `Active — Phase 1a accepted`
Owner: `Matrix post-v1`

---

## 1. 项目概述

为 `finish-node` 增加过程门和质量门，从"只验结构"升级为"结构+过程+质量"三层放行机制。

- 需求文档：`NODE-QUALITY-GATE.md` v0.7（Accepted — Phase 1a implemented）
- 需求分析：`NODE-QUALITY-GATE-ANALYSIS.md` v0.2
- 技术方案：`NODE-QUALITY-GATE-TECH.md` v0.2（Phase 1a implemented, Phase 1b completed）

## 2. 阶段划分

```
Phase 1a ──► Phase 1b ──► Phase 1c
  硬规则        评定轨        观测→切换
  enforced     shadow       运营决策
  无外部依赖    依赖评定服务      依赖数据
```

### Phase 1a：结构门 + 过程门 + 规则轨

| 项 | 内容 |
|----|------|
| 目标 | 硬规则拦截明显不合格产物 + 过程门产出风险信号 |
| 改动 | plugin.go：改名 + 新增类型/策略/函数 + FinishNode 串联 |
| 新增代码 | ~250 行 |
| 测试 | ~200 行（8 个测试用例） |
| 外部依赖 | 无 |
| 风险 | 低 |
| 交付标准 | 字数不足/空洞内容被拦截进 retry；过程门输出 risk_level；FinishNodeResp 含 process_gate + quality_gate |

#### 任务拆分

| # | 任务 | 估算 | 依赖 |
|---|------|------|------|
| 1 | `runQualityGate` → `runStructureGate` 改名 | 5 min | 无 |
| 2 | 新增类型：`ProcessGateResult`、`QualityGateResult`、`QualityPolicy`、`HardRule` | 15 min | 无 |
| 3 | 新增 `nodeGatePolicies` map（node-article-write 硬编码） | 10 min | #2 |
| 4 | 实现 `runProcessGate`（skill coverage → risk_level） | 30 min | #2 |
| 5 | 实现 `runHardRules` + `extractTextFromContent` + `isEmptyContent` | 30 min | #2 |
| 6 | `FinishNode` 串联三门（结构 → 过程 → 规则轨） | 30 min | #1 #4 #5 |
| 7 | `FinishNodeResp` 增加 `ProcessGate` + `QualityGate` 字段 | 10 min | #2 #6 |
| 8 | 补测试（8 用例） | 45 min | #4 #5 #6 |
| 9 | mock store 适配（如需） | 15 min | #7 |
| 10 | build + vet + 全量测试 | 10 min | #8 #9 |

**Phase 1a 总估算：~3.5 小时**

---

### Phase 1b：评定轨 shadow

| 项 | 内容 |
|----|------|
| 目标 | LLM 评定上线，shadow 模式记录 would_block/would_pass |
| 改动 | plugin.go 加 `runAssessmentTrack` + 新建 HTTP 质量评定服务 |
| 新增代码 | ~150 行 Go + ~200 行 JS |
| 测试 | ~100 行 |
| 外部依赖 | quality-gate HTTP 评定服务 |
| 风险 | 中（LLM prompt/rubric 调试） |
| 交付标准 | FinishNodeResp.QualityGate 含 score/dimensions/feedback；shadow 模式不影响 result |

#### 任务拆分

| # | 任务 | 估算 | 依赖 |
|---|------|------|------|
| 11 | 搭 `tools/mcp/quality-gate/` HTTP 评定服务 | 30 min | 无 |
| 12 | 实现 `evaluate_quality` 工具（LLM prompt + rubric） | 60 min | #11 |
| 13 | rubric 版本化配置 | 15 min | #12 |
| 14 | 实现 `runAssessmentTrack` + `callQualityGateService` | 30 min | #12 |
| 15 | `FinishNode` 串联评定轨（在规则轨通过后） | 15 min | #6 #14 |
| 16 | 降级逻辑（评定服务不可用 → skip_reason） | 15 min | #14 |
| 17 | 补测试（HTTP mock + 阈值浮动 + 降级） | 30 min | #14 #15 #16 |
| 18 | 本地端到端验证（跑一个 task，看 quality_gate 输出） | 30 min | #15 |

**Phase 1b 总估算：~3.5 小时**

---

### Phase 1c：观测 → 切换

| 项 | 内容 |
|----|------|
| 目标 | 根据观测数据决定评定轨是否从 shadow 切 enforced |
| 改动 | 改 1 个常量（shadow → enforced） |
| 前提 | 2 周影子模式数据 |
| 交付标准 | quality_score 与 reviewer reject 有显著相关性 |

#### 任务拆分

| # | 任务 | 依赖 |
|---|------|------|
| 19 | 部署 Phase 1b，开始收集数据 | #18 |
| 20 | 2 周后导出对照数据（quality_score vs reviewer_decision） | #19 |
| 21 | 分析相关性，确定阈值 | #20 |
| 22 | 如果相关性成立，AssessmentMode shadow → enforced | #21 |

**Phase 1c 总估算：代码 5 min，运营决策 2 周**

---

## 3. 里程碑

| 里程碑 | 交付物 | 状态 |
|--------|--------|------|
| M1: Phase 1a 实现 + 本地验收 | 硬规则 enforced + 过程门 risk_level | 已完成 |
| M2: Phase 1a 部署 | 线上 finish-node 开始拦截空洞产物 | 待开始 |
| M3: Phase 1b PR | 评定轨 shadow + HTTP 评定服务 | — |
| M4: Phase 1b 部署 | 线上开始记录 quality_score | — |
| M5: Phase 1c 决策 | 评定轨 shadow → enforced（或调整阈值继续观测） | — |

## 4. 风险登记

| 风险 | 概率 | 影响 | 缓解 |
|------|------|------|------|
| 硬规则误判（如 500 字阈值过高） | 中 | 合理短产出被拦 | 阈值可在 policy 中调整 |
| LLM 评定分数不稳定 | 高 | 影子模式数据波动大 | 硬规则兜底 + 多次评定取中位数（Phase 2） |
| 评定服务不可用 | 低 | 评定轨 skip | 降级标记 service_unavailable |
| finish-node 延迟增加 | 低 | Agent 体验 | 规则轨 < 1ms，评定轨 < 15s，幂等兜底 |
| 过程门 risk_level 与质量无相关性 | 中 | Phase 1 主假设不成立 | 影子模式验证后再决定是否保留过程门联动 |

## 5. 依赖

| Phase | 外部依赖 | 内部依赖 |
|-------|---------|---------|
| 1a | 无 | 无 |
| 1b | LLM API（评定用） | Phase 1a 已验收 |
| 1c | 2 周观测数据 | Phase 1b 已部署 |

## 6. 当前状态

- [x] 需求文档 v0.7 通过
- [x] 需求分析 v0.2 通过
- [x] 技术方案 v0.2 通过
- [x] **Phase 1a 开发** — `4747a96`
- [x] **Phase 1a 验收（本地）**
- [x] **Phase 1a+ 评定轨内建预览** — `403906e`
- [x] **Phase 1b 开发** — HTTP 质量评定服务 + LLM (Kimi/Claude) + service_unavailable 降级 — `9987588`
- [ ] **Phase 1b 补齐**：评定反馈注入 retry contract（`previous_quality_gate`）
- [ ] Phase 1 PR + 部署
- [ ] Phase 1c 观测 + 决策
