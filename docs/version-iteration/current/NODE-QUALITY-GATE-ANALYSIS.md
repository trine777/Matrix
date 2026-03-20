# Node Gate：节点放行三门 — 需求分析

Version: `v0.3`
Date: `2026-03-20`
Status: `Active`
Owner: `Matrix post-v1`
Depends: `NODE-QUALITY-GATE.md v0.8`

---

## 1. API 调用链走查

以 SEO article_path 为例，走完一次完整的任务执行链路，在每个触点标注当前状态和本次改动。

### 1.1 create-task → accept-task

```
POST /api/admin/create-task    → task created
POST /api/admin/accept-task    → task accepted, matched_room_definition_id set
```

| 检查项 | 当前状态 | 本次改动 |
|--------|---------|---------|
| input_payload 校验 | 有（required fields） | 不改 |
| task_type 匹配 room | 有（accepted_task_types） | 不改 |

**无改动。**

### 1.2 request-plugin → enter-room

```
POST /api/plugin/request-plugin    → agent verified
POST /api/plugin/enter-room        → RoomInstance created, Seat allocated, first Contract
```

| 检查项 | 当前状态 | 本次改动 |
|--------|---------|---------|
| Agent credentials | 有（auth_registry） | 不改 |
| Room status | 有（non-archived） | 不改 |
| Seat allocation | 有（S1+S2） | 不改 |
| Path dispatch | 有（path_hint + first match） | 不改 |
| TaskContract 生成 | 有（含 skill 定义） | 不改 |

**无改动。**

### 1.3 get-contract

```
GET /api/plugin/contract/{instance_id}    → TaskContract (cell, skills, upstream_artifacts)
```

| 检查项 | 当前状态 | 本次改动 |
|--------|---------|---------|
| 下发 cell.skill_refs | 有 | 不改 |
| 下发完整 skill 定义 | 有（嵌入 expression/skeleton） | 不改 |
| 下发 upstream_artifacts | 有 | 不改 |
| 下发 execution_policy | **无** | **Phase 1 预留空槽位，不启用** |
| 下发上次质量门反馈 | **无** | **新增** `previous_quality_gate`（retry 时注入） |

改动：
- `execution_policy.mode = assisted` 预留，Phase 1 不影响行为
- retry 时 `buildContract` 注入 `previous_quality_gate`（上次评定分数 + 反馈），Agent 可据此改进

### 1.4 submit-artifact

```
POST /api/plugin/submit-artifact    → artifact stored, revision assigned
```

| 检查项 | 当前状态 | 本次改动 |
|--------|---------|---------|
| instance.status == running | 有 | 不改 |
| node_id == current_node | 有 | 不改 |
| artifact_type 校验 | 无（自由文本） | 不改 |
| content 校验 | 无（任意 JSON） | 不改 |
| 幂等性 | 有（submit_request_id） | 不改 |

**无改动。** 执行证据摘要从 `finish-node` 提交（不再嵌在 artifact content 的 `_process` 里）。

### 1.5 finish-node ← **主改动点**

```
POST /api/plugin/finish-node    → gate check → advance / retry / fail / pending_review
```

当前逻辑（`plugin.go:882-1060`）：

```
1. 幂等性检查
2. 前置条件：instance.status == running, hasArtifact
3. 读 task, room, node, cell
4. runQualityGate(artifact, node.OutputRequiredFields)  ← 只做结构校验
5. 读 workflow steps, 定位 currentStep / nextStep
6. 分支：
   - gate passed + !is_final → advance (BRANCH 4a)
   - gate passed + is_final  → complete/pending_review (BRANCH 4b)
   - gate failed + retry < max → retry (BRANCH 4c)
   - gate failed + retry >= max → fail (BRANCH 4d)
```

**本次改动：在步骤 4 和步骤 6 之间插入两层新门。**

```
1. 幂等性检查                                     ← 不改
2. 前置条件                                        ← 不改
3. 读 task, room, node, cell                       ← 不改
4. 结构门: runStructureGate(artifact, requiredFields)  ← 改名，逻辑不变
5. 过程门: runProcessGate(artifact, contract)          ← 新增
   → 输出 ProcessGateResult {violation[], deviation[], risk_level}
   → violation 非空 → 直接 fail (BRANCH 4d)
6. 质量门（双轨）:
   6a. 规则轨: runHardRules(artifact, policy.hard_rules)            ← 新增，Phase 1 enforced
       → 命中硬规则 → 直接 fail (进 retry / BRANCH 4c)
   6b. 评定轨: runAssessmentTrack(artifact, policy, riskLevel)    ← 新增，Phase 1 shadow
       → 影子模式：只记录 QualityGateResult，不影响 result
       → enforced 模式（Phase 2）：score < threshold → retry
7. 分支逻辑                                        ← 不改分支结构，增加 quality_gate 输出
```

**详细标注：**

| 步骤 | 当前函数 | 本次改动 |
|------|---------|---------|
| 结构门 | `runQualityGate()` | **改名**为 `runStructureGate()`，逻辑不变 |
| 过程门 | 无 | **新增** `runProcessGate(artifact, contract) → ProcessGateResult` |
| 质量门-规则轨 | 无 | **新增** `runHardRules(artifact, hardRules) → []string`，Phase 1 enforced |
| 质量门-评定轨 | 无 | **新增** `runAssessmentTrack(artifact, policy, riskLevel) → QualityGateResult`，Phase 1 shadow |
| 分支 4a (advance) | 有 | 在 resp 中附加 `quality_gate` 对象 |
| 分支 4b (complete) | 有 | 在 resp 中附加 `quality_gate` 对象 |
| 分支 4c (retry) | 有 | 在 resp 中附加 `quality_gate` 对象 + 维度反馈 |
| 分支 4d (fail) | 有 | 增加 violation fail 入口 |

### 1.6 heartbeat / resume-instance

```
POST /api/plugin/heartbeat         → refresh TTL
POST /api/plugin/resume-instance   → new Seat, resume from current node
```

| 检查项 | 当前状态 | 本次改动 |
|--------|---------|---------|
| 心跳刷新 | 有 | 不改 |
| 恢复后 contract | 有 | 不改 |

**无改动。** finish-node 延迟增加不影响心跳机制（Agent 在等 HTTP 响应期间不需要发心跳）。

### 1.7 review → close

```
GET  /api/review/status/{task_id}      → artifacts, reviews
POST /api/review/submit                → approve / reject / force_select
POST /api/review/close                 → task closed
GET  /api/review/deliverable/{task_id} → final artifact
```

| 检查项 | 当前状态 | 本次改动 |
|--------|---------|---------|
| review-status | 有 | **增加** execution_summary + quality_gate 在响应中返回 |
| review-submit | 有 | 不改 |
| deliverable | 有 | **增加** execution_summary 在响应中返回 |

Phase 1 在 review-status 和 deliverable 响应中返回 execution_summary 和 quality_gate，供 reviewer 和 Agent 消费。数据来源：finish-node 写入的 gate_result + execution_summary。

---

## 2. 改动影响矩阵

| 层 | 文件 | 改动类型 | 说明 |
|----|------|---------|------|
| Service | `internal/service/plugin.go` | **改** | `runQualityGate` → `runStructureGate`；新增 `runProcessGate`、`runAssessmentTrack` |
| Service | `internal/service/plugin.go` | **改** | `FinishNodeResp` 增加 `QualityGate` 字段 |
| Service | `internal/service/plugin.go` | **新增** | `ProcessGateResult`、`QualityGateResult`、`QualityPolicy` 类型 |
| Service | `internal/service/plugin.go` | **新增** | `qualityPolicies` map（硬编码 SEO article_path 策略） |
| Store | 无 | 无 | 不新增 SQL、不改 schema |
| HTTP | `internal/api/http/plugin.go` | 无 | FinishNodeResp 新字段自动序列化；FinishNodeReq 新增 ExecutionSummary 由 JSON decode 自动处理 |
| HTTP Service | `tools/mcp/quality-gate/` | **新增** | 质量评定 HTTP 质量评定服务（LLM + 规则兜底） |
| Test | `internal/service/plugin_test.go` | **改** | 补 `runProcessGate`、`runAssessmentTrack` 单测 |
| Test | `internal/service/review_test.go` | 无 | 不改 |
| Domain | 不改 | 无 | 不改状态机、不改 entity |
| Engine | 不改 | 无 | 不改 transition |
| DB | 不改 | 无 | 不新增表、不改 schema |

**总结：改 1 个文件（plugin.go：FinishNodeReq 加 ExecutionSummary + 三门逻辑），新增 1 个 HTTP 质量评定服务，补测试。不改 DB、不改状态机。FinishNodeReq 输入增加可选字段。**

---

## 3. 数据流

### 3.1 过程门数据流

```
输入：
  finish-node.execution_summary      ← Agent 提交的执行证据摘要
  contract.cell.skill_refs           ← 从 TaskContract 取
  contract.cell.quality_checks       ← 现有字段（暂未用）
  quality_policy.bound_skills        ← Phase 1 为空
  quality_policy.forbidden_tools     ← Phase 1 为空

处理：
  1. finish-node 请求中有 execution_summary？
     无 → risk_level = medium, deviation = [missing_execution_summary]
     有 → 继续
  2. execution_summary.used_skills 与 contract.cell.skill_refs 比对
     coverage >= 80% → risk_level = low
     coverage > 15% → risk_level = medium, deviation = [low_skill_coverage]
     coverage <= 15%（极低，如 7 选 1）→ risk_level = high, deviation = [low_skill_coverage]
  3. 检查 violation（Phase 1 只检查 forbidden_tools / forged_dependency）
     命中 → violation = [forbidden_tool_call], 直接 fail

输出：ProcessGateResult
  violation: []string
  deviation: []string
  risk_level: low | medium | high
```

### 3.2 质量门数据流（双轨）

质量门内部分两轨，Phase 1 行为不同：

```
规则轨（Phase 1 enforced）:
  输入：artifact.content + quality_policy.hard_rules
  处理：
    字数 < 500 → fail
    重复率 > 30% → fail
    空标题 / 占位符 → fail
  输出：hard_rule_violations []string
  行为：命中任一规则 → finish-node 直接进 retry (BRANCH 4c)

评定轨（Phase 1 shadow）:
  输入：
    artifact.content
    quality_policy.dimensions + threshold + risk_adjustments
    upstream_artifacts
    process_risk_level（来自过程门）
  处理：
    1. HTTP 评定（调 quality-gate HTTP 服务）
       传入 content + dimensions + upstream
       返回 score + dimension_scores + feedback
    2. 阈值浮动
       adjusted_threshold = threshold + risk_adjustments[process_risk_level]
    3. 判定
       score >= adjusted_threshold → would_pass
       score < adjusted_threshold → would_block
  输出：score, dimensions, feedback, decision (would_pass | would_block)
  行为：Phase 1 只记录，不影响 finish-node 的 result

两轨合并输出：QualityGateResult
  hard_rule_violations: []string          ← 规则轨
  hard_rule_passed: bool                  ← 规则轨
  score: int                              ← 评定轨
  threshold: int                          ← 评定轨
  risk_adjustment: int                    ← 评定轨
  decision: would_pass | would_block      ← 评定轨（shadow 下）
  dimensions: map[string]int              ← 评定轨
  feedback: string                        ← 评定轨
  skip_reason: "" | policy_disabled | service_unavailable
```

### 3.3 影子模式观测数据流

```
finish-node 完成后：
  将 QualityGateResult 写入 gate_result JSON（已有字段）
  ↓
后续 review-submit 时：
  reviewer_decision 写入 review_records
  ↓
对照分析（定期 / 手动）：
  JOIN gate_result + review_records
  → quality_score vs reviewer_decision 相关性
  → process_risk_level 分组的 reject 率
  → would_block 与实际 reject 的一致率
```

---

## 4. 接口变更

### 4.1 FinishNodeResp（输出变更，不改输入）

```go
type FinishNodeResp struct {
    Result           string          `json:"result"`
    InstanceID       string          `json:"instance_id"`
    TaskID           string          `json:"task_id"`
    RoomDefinitionID string          `json:"room_definition_id"`
    NextContract     *TaskContract   `json:"next_contract,omitempty"`
    RetryCount       int             `json:"retry_count,omitempty"`
    MaxRetries       int             `json:"max_retries,omitempty"`
    FailureReasons   []string        `json:"failure_reasons,omitempty"`
    // 新增
    QualityGate      *QualityGateResult `json:"quality_gate,omitempty"`
}
```

`FinishNodeReq` 增加 `execution_summary` 字段。执行证据通过 finish-node 请求提交，不再嵌在 artifact content 里。

### 4.2 FinishNodeReq（改）

```go
type FinishNodeReq struct {
    InstanceID       string            `json:"instance_id"`
    FinishRequestID  string            `json:"finish_request_id"`
    ExecutionSummary *ExecutionSummary  `json:"execution_summary,omitempty"`
}

type ExecutionSummary struct {
    ExecutionMode    string   `json:"execution_mode"`    // official_skill | external_agent | human | mixed
    UsedSkills       []string `json:"used_skills"`
    UsedTools        []string `json:"used_tools,omitempty"`
    UpstreamConsumed []string `json:"upstream_consumed,omitempty"`
    Deviations       []string `json:"deviations,omitempty"`
    Rationale        string   `json:"rationale,omitempty"`
}
```

### 4.3 不改的接口

- `submit-artifact`：不改（执行证据从 finish-node 提交）
- `get-contract`：Phase 1 不改（execution_policy 预留但不下发）
- `review-status`、`review-submit`、`deliverable`：Phase 1 不改

---

## 5. 风险点

| 风险 | 影响 | 缓解 |
|------|------|------|
| LLM 评定分数不稳定 | 同一 artifact 两次评定差 10 分 | 影子模式先观察；硬规则兜底不依赖 LLM |
| 评定服务不可用 | 质量门无法评定 | 标记 service_unavailable，标记 service_unavailable |
| finish-node 延迟增加 | Agent 体验变差 | LLM 评定 < 15 秒；超时走幂等重试 |
| 过程门误判 violation | 正常 Agent 被 fail | Phase 1 只做 2 条明确硬判，其余归偏离 |
| 执行摘要可被伪造 | Agent 谎报执行情况获得低 risk | 影子模式期间对照 reviewer 结果验证；真正的质量由质量门把关 |
| 硬规则过严（如字数 500） | 合理的短产出被拦 | 硬规则阈值可在 policy 中调整；Phase 1 先保守 |

---

## 6. 测试策略

| 测试类型 | 覆盖 |
|---------|------|
| `runStructureGate` 单测 | 现有测试改名，逻辑不变 |
| `runProcessGate` 单测 | 4 场景：无 execution_summary / 全覆盖 / 部分覆盖 / violation |
| `runAssessmentTrack` 单测 | 硬规则命中 / HTTP 评定 mock / 阈值浮动 / 降级 skip |
| `FinishNode` 集成测试 | 三门联动：结构过 + 过程 medium + 质量 shadow would_block |
| HTTP 评定服务测试 | 输入 content → 输出 score + dimensions |

---

## 7. 实现顺序建议

```
Phase 1a（不依赖外部评定服务，先上硬规则 + 过程门）:
  1. 改名 runQualityGate → runStructureGate（纯重命名）
  2. 新增 ProcessGateResult / QualityGateResult / QualityPolicy 类型
  3. 新增 qualityPolicies map（SEO article_path 硬编码）
  4. 实现 runProcessGate（过程门，纯内部逻辑）
  5. 实现 runHardRules（规则轨，enforced）
  6. 在 FinishNode 中串联：结构门 → 过程门 → 规则轨
  7. 补测试（结构门 + 过程门 + 硬规则）
  → 部署后：硬规则开始拦截，过程门开始产出 risk_level

Phase 1b（加 HTTP 评定轨 shadow）:
  8. 搭 quality-gate HTTP 质量评定服务（LLM + 规则兜底）
  9. 实现 runAssessmentTrack（评定轨，shadow）
  10. 在 FinishNode 中加评定轨输出，写入 QualityGateResult
  11. 补测试（HTTP mock + 阈值浮动 + 降级 skip）
  → 部署后：评定轨开始记录 would_block/would_pass，不拦截

Phase 1c（观测 → 切换）:
  12. 收集影子模式对照数据（2 周）
  13. 分析 quality_score vs reviewer_decision 相关性
  14. 确认阈值后，评定轨从 shadow 切 enforced
```

Phase 1a 可以独立部署和验证。Phase 1b 在 1a 基础上叠加。Phase 1c 是运营决策不是代码改动。
