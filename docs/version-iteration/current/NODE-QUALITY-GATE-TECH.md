# Node Gate：节点放行三门 — 技术方案

Version: `v0.3`
Date: `2026-03-20`
Status: `Active — Phase 1a + 1b implemented, execution_summary 待补齐`
Owner: `Matrix post-v1`
Depends: `NODE-QUALITY-GATE.md v0.8, NODE-QUALITY-GATE-ANALYSIS.md v0.3`

---

## 1. 改动清单

**已完成（Phase 1a + 1b）：**

| 层 | 文件 | 改动 | 状态 |
|----|------|------|------|
| Service | `plugin.go` | `runStructureGate` + `runProcessGate` + `runHardRules` + `runAssessmentTrack` + `callQualityGateService` | 已实现 |
| Service | `plugin.go` | `FinishNodeResp` 加 `ProcessGate` + `QualityGate` | 已实现 |
| Service | `plugin.go` | 新增类型 + `nodeGatePolicies` map | 已实现 |
| HTTP | `tools/mcp/quality-gate/http-server.js` | LLM 评定服务 | 已实现 |
| Test | `plugin_test.go` | 17 个 gate 测试 | 已实现 |

**待实现（execution_summary 补齐）：**

| 层 | 文件 | 改动 | 状态 |
|----|------|------|------|
| Service | `plugin.go` | `FinishNodeReq` 加 `ExecutionSummary` 字段 | **待实现** |
| Service | `plugin.go` | `ExecutionSummary` 类型定义 | **待实现** |
| Service | `plugin.go` | `runProcessGate` 改为从 `ExecutionSummary` 读取（替代 `_process`） | **待实现** |
| Service | `plugin.go` | `FinishNode` 持久化 `execution_summary` 到 `gate_result` | **待实现** |
| Service | `review.go` | `ReviewStatusResp` 增加 `execution_summary` 返回 | **待实现** |
| Service | `review.go` | `DeliverableResp` 增加 `execution_summary` 返回 | **待实现** |
| Test | `plugin_test.go` | `runProcessGate` 测试改为传 `ExecutionSummary` | **待实现** |
| 不改 | DB schema、状态机、domain、engine | 零改动 | — |

---

## 2. 核心类型定义

```go
// --- 过程门 ---

type ProcessGateResult struct {
    Violation []string `json:"violation,omitempty"` // 治理违规（直接 fail）
    Deviation []string `json:"deviation,omitempty"` // 质量偏离（加风险）
    RiskLevel string   `json:"risk_level"`          // low | medium | high
}

// --- 质量门 ---

type QualityGateResult struct {
    // 规则轨
    HardRuleViolations []string `json:"hard_rule_violations,omitempty"`
    HardRulePassed     bool     `json:"hard_rule_passed"`

    // 评定轨
    Score          int               `json:"score,omitempty"`
    Threshold      int               `json:"threshold,omitempty"`
    RiskAdjustment int               `json:"risk_adjustment,omitempty"`
    Decision       string            `json:"decision,omitempty"` // would_pass | would_block (shadow) / pass | retry (enforced)
    Dimensions     map[string]int    `json:"dimensions,omitempty"`
    Feedback       string            `json:"feedback,omitempty"`

    // 元信息
    SkipReason     string            `json:"skip_reason,omitempty"` // policy_disabled | service_unavailable
}

// --- 策略 ---

type QualityPolicy struct {
    // 过程门（Phase 1 均为空，类型预留）
    ForbiddenTools []string `json:"forbidden_tools"`
    BoundSkills    []string `json:"bound_skills"`

    // 质量门-规则轨（始终 enforced，无 mode 控制）
    HardRules []HardRule `json:"hard_rules"`

    // 质量门-评定轨
    AssessmentMode  string            `json:"assessment_mode"` // shadow | enforced | skip
    //   shadow:   只记录 would_block/would_pass，不影响 finish-node result
    //   enforced: score < threshold → 实际 fail
    //   skip:     不调外部服务，不产出评定分数
    // 注意：此 mode 只控制评定轨。规则轨始终 enforced，不受此字段影响。
    Threshold       int               `json:"threshold"`
    Dimensions      []QualityDimension `json:"dimensions"`
    RiskAdjustments map[string]int    `json:"risk_adjustments"`
}

type HardRule struct {
    ID          string `json:"id"`
    Description string `json:"description"`
    NodeFilter  string `json:"node_filter"` // 空 = 所有节点
}

type QualityDimension struct {
    ID     string  `json:"id"`
    Weight float64 `json:"weight"`
}
```

---

## 3. 策略注册（Phase 1 硬编码）

```go
var nodeGatePolicies = map[string]QualityPolicy{
    // seo_engine_room article_path: node-article-write
    "node-article-write": {
        ForbiddenTools: []string{},
        BoundSkills:    []string{},
        HardRules: []HardRule{
            {ID: "min_word_count", NodeFilter: "node-article-write"},
            {ID: "empty_content"},
            {ID: "section_missing", NodeFilter: "node-article-write"},
        },
        AssessmentMode: "shadow",
        Threshold: 70,
        Dimensions: []QualityDimension{
            {ID: "content_completeness", Weight: 0.3},
            {ID: "keyword_relevance",    Weight: 0.2},
            {ID: "readability",          Weight: 0.2},
            {ID: "originality",          Weight: 0.2},
            {ID: "upstream_consistency",  Weight: 0.1},
        },
        RiskAdjustments: map[string]int{
            "low":    0,
            "medium": 5,
            "high":   10,
        },
    },
}

func getNodeGatePolicy(nodeID string) *QualityPolicy {
    if p, ok := nodeGatePolicies[nodeID]; ok {
        return &p
    }
    // Phase 1: 只有 node-article-write 注册了完整三门策略。
    // 其余加工节点（keyword-research、content-optimize、deliver）
    // 返回 nil → 只走结构门，不进入过程门和质量门。
    // 扩展到其他节点只需在 nodeGatePolicies 里补条目，不改机制。
    return nil
}
```

---

## 4. 三门实现

### 4.1 结构门（改名，逻辑不变）

```go
// 原 runQualityGate → runStructureGate，纯改名
func runStructureGate(artifact *ArtifactInfo, requiredFields []string) (passed bool, reasons []string) {
    // 现有逻辑不变
}
```

### 4.2 ExecutionSummary 类型 + FinishNodeReq 变更

```go
type ExecutionSummary struct {
    ExecutionMode    string   `json:"execution_mode"`              // official_skill | external_agent | human | mixed
    UsedSkills       []string `json:"used_skills"`
    UsedTools        []string `json:"used_tools,omitempty"`
    UpstreamConsumed []string `json:"upstream_consumed,omitempty"`
    Deviations       []string `json:"deviations,omitempty"`
    Rationale        string   `json:"rationale,omitempty"`
}

type FinishNodeReq struct {
    InstanceID       string            `json:"instance_id"`
    FinishRequestID  string            `json:"finish_request_id"`
    ExecutionSummary *ExecutionSummary  `json:"execution_summary,omitempty"` // ← 新增
}
```

`ExecutionSummary` 是执行证据摘要，不是完整思维链。Agent 报"做了什么"，不报"怎么想的"。

### 4.3 过程门

过程门从 `FinishNodeReq.ExecutionSummary` 读取证据（不再从 artifact content `_process` 读取）。

```go
func runProcessGate(summary *ExecutionSummary, skillRefs []string) ProcessGateResult {
    result := ProcessGateResult{RiskLevel: "medium"}

    // 1. 无执行摘要
    if summary == nil {
        result.Deviation = append(result.Deviation, "missing_execution_summary")
        return result
    }

    // 2. Skill coverage（从 summary.UsedSkills 比对 contract.skill_refs）
    if len(skillRefs) > 0 {
        if len(summary.UsedSkills) == 0 {
            result.RiskLevel = "high"
            result.Deviation = append(result.Deviation, "low_skill_coverage")
            return result
        }
        executed := make(map[string]bool)
        for _, s := range summary.UsedSkills {
            executed[s] = true
        }
        covered := 0
        for _, ref := range skillRefs {
            if executed[ref] { covered++ }
        }
        coverage := float64(covered) / float64(len(skillRefs))

        if coverage >= 0.8 {
            result.RiskLevel = "low"
        } else if coverage > 0.15 {
            result.RiskLevel = "medium"
            result.Deviation = append(result.Deviation, "low_skill_coverage")
        } else {
            result.RiskLevel = "high"
            result.Deviation = append(result.Deviation, "low_skill_coverage")
        }
    }

    // 3. Deviation: 记录 summary 中声明的偏离
    result.Deviation = append(result.Deviation, summary.Deviations...)

    // 4. Violation checks（Phase 1 无真实判定，类型预留）
    // 有了 ExecutionSummary.UsedTools 后，Phase 2 可对比 forbidden_tools

    return result
}

    return result
}
```

### 4.3 质量门-规则轨（Phase 1 enforced）

```go
func runHardRules(artifactContent json.RawMessage, rules []HardRule, nodeID string) []string {
    var violations []string

    var content map[string]json.RawMessage
    json.Unmarshal(artifactContent, &content)

    for _, rule := range rules {
        // 节点过滤
        if rule.NodeFilter != "" && rule.NodeFilter != nodeID {
            continue
        }

        switch rule.ID {
        case "min_word_count":
            // 提取正文文本，计算字数
            text := extractTextFromContent(content)
            if len([]rune(text)) < 500 {
                violations = append(violations, "min_word_count: 正文字数不足 500")
            }

        case "empty_content":
            text := extractTextFromContent(content)
            if isEmptyContent(text) {
                violations = append(violations, "empty_content: 检测到空洞内容（重复率高/空标题/占位符）")
            }

        case "section_missing":
            text := extractTextFromContent(content)
            if isMissingSections(text) {
                violations = append(violations, "section_missing: 缺少关键章节（需至少 3 个 H2 标题）")
            }
        }
    }
    return violations
}

// extractTextFromContent 从 artifact content 中提取可读文本
func extractTextFromContent(content map[string]json.RawMessage) string {
    // 优先取 final_output，其次 article_draft，最后拼接所有 string 值
    for _, key := range []string{"final_output", "article_draft"} {
        if raw, ok := content[key]; ok {
            var text string
            if json.Unmarshal(raw, &text) == nil && text != "" {
                return text
            }
        }
    }
    // fallback: 拼接所有 string 值
    var parts []string
    for _, raw := range content {
        var s string
        if json.Unmarshal(raw, &s) == nil && s != "" {
            parts = append(parts, s)
        }
    }
    return strings.Join(parts, "\n")
}

// isEmptyContent 检测空洞内容
func isEmptyContent(text string) bool {
    if len([]rune(text)) < 100 {
        return true
    }
    // 占位符检测
    placeholders := []string{"TODO", "TBD", "placeholder", "lorem ipsum", "[待补充]", "[占位]"}
    lower := strings.ToLower(text)
    for _, p := range placeholders {
        if strings.Contains(lower, strings.ToLower(p)) {
            return true
        }
    }
    return false
}
```

### 4.4 质量门-评定轨（shadow）

```go
func runAssessmentTrack(artifactContent json.RawMessage, policy *QualityPolicy, riskLevel string) assessmentResult {
    if policy.AssessmentMode == "skip" {
        return assessmentResult{Decision: "skipped", SkipReason: "policy_disabled"}
    }

    // 外部服务已配置 → 调 HTTP 评定服务
    if qualityGateServiceURL != "" {
        result, err := callQualityGateService(artifactContent, policy, riskLevel)
        if err == nil {
            return result
        }
        // 不可用 → 报错，不伪造分数
        return assessmentResult{
            Decision:   "skipped",
            SkipReason: "service_unavailable",
            Feedback:   "external quality-gate service unavailable: " + err.Error(),
        }
    }

    // 未配置外部服务 → 内建规则评分器（正常路径，不是降级）
    // ... 计算各维度分数 + 阈值浮动 ...

    return assessmentResult{
        Score:          finalScore,
        Threshold:      adjustedThreshold,
        RiskAdjustment: adjustment,
        Decision:       decision,
        Dimensions:     dimensions,
        Feedback:       feedback,
    }
}
```

---

## 5. FinishNode 串联

```go
func (s *PluginService) FinishNode(ctx context.Context, req FinishNodeReq) (*FinishNodeResp, error) {
    // ... 前置逻辑不变（幂等、读 instance/task/room/node/cell）...

    // === 三门 ===

    // 第 1 层：结构门（现有逻辑改名）
    structurePassed, structureReasons := runStructureGate(artifact, node.OutputRequiredFields)

    // 第 2 层：过程门（从 req.ExecutionSummary 读取证据）
    var processResult *ProcessGateResult
    policy := getNodeGatePolicy(inst.CurrentNode)
    if policy != nil && structurePassed {
        pr := runProcessGate(req.ExecutionSummary, cell.SkillRefs)
        processResult = &pr
        // violation → 直接 fail
        if len(pr.Violation) > 0 {
            structurePassed = false
            structureReasons = append(structureReasons, pr.Violation...)
        }
    }

    // 第 3 层：质量门-规则轨（新增，enforced）
    var qualityResult *QualityGateResult
    if policy != nil && structurePassed {
        hardViolations := runHardRules(artifact.Content, policy.HardRules, inst.CurrentNode)
        if len(hardViolations) > 0 {
            structurePassed = false
            structureReasons = append(structureReasons, hardViolations...)
            qualityResult = &QualityGateResult{
                HardRuleViolations: hardViolations,
                HardRulePassed:     false,
            }
        } else {
            // 第 3 层：质量门-评定轨（新增，shadow）
            riskLevel := "medium"
            if processResult != nil {
                riskLevel = processResult.RiskLevel
            }
            assessment := runAssessmentTrack(artifact.Content, policy, riskLevel)
            qualityResult = &QualityGateResult{
                HardRulePassed: true,
                Score:          assessment.Score,
                Threshold:      assessment.Threshold,
                RiskAdjustment: assessment.RiskAdjustment,
                Decision:       assessment.Decision,
                Dimensions:     assessment.Dimensions,
                Feedback:       assessment.Feedback,
                SkipReason:     assessment.SkipReason,
            }
        }
    }

    // === 分支逻辑（现有，增加 quality_gate 输出） ===

    gatePassed := structurePassed
    gateReasons := structureReasons

    // ... 现有 BRANCH 4a/4b/4c/4d 不变 ...

    // 在 resp 中附加 gate 结果
    if resp != nil {
        resp.ProcessGate = processResult
        resp.QualityGate = qualityResult
    }

    // 持久化 execution_summary 到 gate_result（供 review/deliverable 返回）
    // gateResultJSON 已有 passed/reasons/process_gate/quality_gate，追加：
    // "execution_summary": req.ExecutionSummary

    return resp, nil
}
```

---

## 6. FinishNodeResp 变更

```go
type FinishNodeResp struct {
    Result           string              `json:"result"`
    InstanceID       string              `json:"instance_id"`
    TaskID           string              `json:"task_id"`
    RoomDefinitionID string              `json:"room_definition_id"`
    NextContract     *TaskContract       `json:"next_contract,omitempty"`
    RetryCount       int                 `json:"retry_count,omitempty"`
    MaxRetries       int                 `json:"max_retries,omitempty"`
    FailureReasons   []string            `json:"failure_reasons,omitempty"`
    ReviewInfo       json.RawMessage     `json:"review_info,omitempty"`
    BlockedReason    string              `json:"blocked_reason,omitempty"`
    // 新增
    ProcessGate      *ProcessGateResult  `json:"process_gate,omitempty"`
    QualityGate      *QualityGateResult  `json:"quality_gate,omitempty"`
}
```

---

## 7. 质量评定 HTTP 服务（Phase 1b）

`tools/mcp/quality-gate/http-server.js`

运行时通过 `QUALITY_GATE_URL` 环境变量接入（如 `http://localhost:9100`）。

```
POST /evaluate
  输入：content (string), dimensions ([]), upstream_summary (string?)
  输出：score (int), dimension_scores ({}), feedback (string), source ("llm"|"rules"), rubric_version

GET /health
  输出：status, llm_available, provider, model, rubric_version
```

**LLM 优先级**：ANTHROPIC_API_KEY → Claude | KIMI_API_KEY → Kimi (kimi-k2.5) | 无 key → 规则引擎兜底。

**Go 端集成**：`callQualityGateService` 通过 HTTP POST 调用，15 秒超时。

**外部服务不可用时**（统一口径，和代码一致）：
- 评定轨 = skipped，`SkipReason = "service_unavailable"`，`score = 0`
- **不回退到内建规则引擎**——不能完成就报错，不伪造分数
- `QUALITY_GATE_URL` 未配置时，使用内建规则评分器（正常路径，不是降级）

rubric 版本化：`RUBRIC_VERSION = "0.2.0"`，health 端点暴露。

---

## 8. 错误处理

| 函数 | 错误类型 | 处理 |
|------|---------|------|
| `runStructureGate` | 结构不合法 | fail → retry/fail |
| `runProcessGate` | ExecutionSummary = nil | deviation = [missing_execution_summary], risk = medium |
| `runHardRules` | 规则命中 | fail → retry |
| `runAssessmentTrack` | 外部服务已配置但不可用 | skip_reason = service_unavailable，score=0，不回退到内建（不伪造分数） |
| `runAssessmentTrack` | 外部服务未配置 | 使用内建规则引擎（正常路径，不是降级） |

---

## 9. ExecutionSummary 在 review/deliverable 中返回

`GET /api/review/status/{task_id}` 和 `GET /api/review/deliverable/{task_id}` 在响应中增加 `execution_summary` 字段。

数据来源：`room_instances.gate_status` JSONB（finish-node 写入时已持久化）。

```go
// ReviewStatusResp / DeliverableResp 增加
ExecutionSummary *ExecutionSummary `json:"execution_summary,omitempty"`
```

实现：在 `ReviewStatus` 和 `GetDeliverable` 中，从 `inst.GateStatus` 解析 `execution_summary` 字段返回。

---

## 10. 评定反馈注入 Contract（retry 闭环）

Agent retry 时需要知道"上次哪里不够好"。在 `buildContract` 构建 TaskContract 时，如果当前是 retry（`retryCount > 0`），从 `gate_result` 中提取上一次的 `QualityGateResult` 注入到 contract 中。

```go
type TaskContract struct {
    // ... existing fields ...
    PreviousQualityGate *QualityGateResult `json:"previous_quality_gate,omitempty"`
}
```

注入逻辑在 `buildContract` 中：

```go
if retryCount > 0 {
    // 读上一次 finish-node 存的 gate_result
    prevGate := parsePreviousGateResult(inst.GateResult)
    contract.PreviousQualityGate = prevGate
}
```

Agent 在 retry 时从 `contract.previous_quality_gate` 读到：
- 各维度分数
- 文字反馈（如"正文字数不足 500"/"内容原创度偏低"）
- 上一次的阈值和风险调整

这样 Agent 的改进不是盲猜，而是有针对性的修正。

数据来源：`gate_result` 是 `PersistFinishNode` 已经写入的 JSONB 字段，不需要新增存储。

---

## 10. 测试

| 测试 | 场景 |
|------|------|
| `TestRunStructureGate` | 现有测试改名 |
| `TestRunProcessGate_NoSummary` | ExecutionSummary = nil → risk=medium |
| `TestRunProcessGate_FullCoverage` | 全覆盖 → risk=low |
| `TestRunProcessGate_LowCoverage` | 1/7 覆盖 → risk=high |
| `TestRunProcessGate_Violation` | Phase 1 预留：forbidden tool 类型存在但不会真实命中（无 tool trace） |
| `TestRunHardRules_MinWordCount` | 字数 < 500 → fail |
| `TestRunHardRules_EmptyContent` | 占位符/重复 → fail |
| `TestRunHardRules_Pass` | 正常内容 → 无 violation |
| `TestAssessmentTrack_Shadow_WouldPass/Block` | 内建评分 → would_pass/would_block |
| `TestRunQualityCheck_RiskAdjustment` | risk=high → 阈值 +10 |
| `TestAssessmentTrack_ServiceUnavailable` | 外部服务不可用 → skip + service_unavailable |
| `TestFinishNode_ThreeGates` | 三门联动：结构过 + 过程 medium + 硬规则过 + 评定 shadow |

---

## 10. 实现顺序

```
Phase 1a（不依赖外部评定服务）:
  1. runQualityGate → runStructureGate 改名
  2. 新增类型 + nodeGatePolicies map
  3. 实现 runProcessGate
  4. 实现 runHardRules + extractTextFromContent + isEmptyContent
  5. FinishNode 串联结构门 → 过程门 → 规则轨
  6. FinishNodeResp 加 ProcessGate + QualityGate
  7. 补测试
  → 部署：硬规则 enforced，过程门产出 risk_level

Phase 1b（加评定轨 shadow）:
  8. 搭 quality-gate HTTP 评定服务
  9. 实现 runAssessmentTrack + callQualityGateService
  10. FinishNode 串联评定轨（shadow 输出）
  11. 补测试
  → 部署：评定轨记录 would_block/would_pass

Phase 1c（观测 → 切换）:
  12. 收集影子模式对照数据
  13. 分析 quality_score vs reviewer_decision
  14. 确认阈值，评定轨 shadow → enforced
```

---

## 12. 不改什么

- 不改 DB schema（execution_summary 存入已有的 gate_status JSONB）
- 不改 `submit-artifact` 接口
- 不改状态机 / transition / engine
- 不改已有 `runStructureGate` 逻辑（只改名）

**改了什么（相对 v1）：**

- `FinishNodeReq` 增加 `ExecutionSummary` 可选字段
- `FinishNodeResp` 增加 `ProcessGate` + `QualityGate`
- `ReviewStatusResp` 增加 `execution_summary`
- `DeliverableResp` 增加 `execution_summary`
