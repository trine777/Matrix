# Node Gate：节点放行三门 — 技术方案

Version: `v0.2`
Date: `2026-03-19`
Status: `Active — Phase 1a implemented, Phase 1b pending`
Owner: `Matrix post-v1`
Depends: `NODE-QUALITY-GATE.md v0.7, NODE-QUALITY-GATE-ANALYSIS.md v0.2`

---

## 1. 改动清单

| 层 | 文件 | 改动 |
|----|------|------|
| Service | `internal/service/plugin.go` | 改名 `runQualityGate` → `runStructureGate`；新增 `runProcessGate`、`runHardRules`、`runAssessmentTrack` + `callQualityGateService`；`FinishNodeResp` 加 `ProcessGate` + `QualityGate` 字段 |
| Service | `internal/service/plugin.go` | 新增类型：`ProcessGateResult`、`QualityGateResult`、`QualityPolicy`、`assessmentResult`、`nodeGatePolicies` map |
| HTTP Service | `tools/mcp/quality-gate/http-server.js` | 质量评定 HTTP 服务：LLM 评定（Kimi/Claude）+ 规则引擎兜底 |
| Test | `internal/service/plugin_test.go` | 补 `runProcessGate`、`runHardRules`、`runAssessmentTrack`、`FinishNode` 集成测试 |
| 不改 | DB schema、API 签名、状态机、domain、engine、其他 service | 零改动 |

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
    //   skip:     不调 MCP，不产出评定分数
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
            {ID: "min_word_count", Description: "正文字数 < 500"},
            {ID: "empty_content",  Description: "空洞检测：重复率 > 30% / 空标题 / 占位符"},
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

### 4.2 过程门

```go
func runProcessGate(artifactContent json.RawMessage, skillRefs []string, policy *QualityPolicy) ProcessGateResult {
    result := ProcessGateResult{RiskLevel: "medium"} // 默认 medium

    // 1. 读 _process 声明
    var content map[string]json.RawMessage
    json.Unmarshal(artifactContent, &content)

    processRaw, hasProcess := content["_process"]
    if !hasProcess {
        result.Deviation = append(result.Deviation, "missing_process_declaration")
        result.RiskLevel = "medium"
        return result
    }

    var process struct {
        ExecutedSkillIDs []string `json:"executed_skill_ids"`
        SkippedSkillIDs  []string `json:"skipped_skill_ids"`
    }
    json.Unmarshal(processRaw, &process)

    // 2. Skill coverage
    if len(skillRefs) > 0 && len(process.ExecutedSkillIDs) > 0 {
        executed := make(map[string]bool)
        for _, s := range process.ExecutedSkillIDs {
            executed[s] = true
        }
        covered := 0
        for _, ref := range skillRefs {
            if executed[ref] { covered++ }
        }
        coverage := float64(covered) / float64(len(skillRefs))

        // 阈值与需求分析对齐（NODE-QUALITY-GATE-ANALYSIS.md §3.1）：
        //   全覆盖 → low
        //   部分覆盖（不含极低）→ medium
        //   极低覆盖（如 7 选 1）→ high
        if coverage >= 0.8 {
            result.RiskLevel = "low"
        } else if coverage > 0.15 {
            result.RiskLevel = "medium"
            result.Deviation = append(result.Deviation, "low_skill_coverage")
        } else {
            // 极低：几乎没执行（如 7 选 1 = 0.14）
            result.RiskLevel = "high"
            result.Deviation = append(result.Deviation, "low_skill_coverage")
        }
    }

    // 3. Violation checks
    // Phase 1: forbidden_tools 和 forged_dependency 检测都不会实际命中。
    // 原因：当前系统没有 tool trace 和 upstream consumption trace，
    // 无法从 artifact content 判断 Agent 调了什么工具或是否伪造了依赖。
    // violation 类型保留在 ProcessGateResult 结构中，Phase 2 补齐
    // trace 采集后再启用真实判定。
    // Phase 1 过程门实际只产出 skill coverage 风险信号。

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

### 4.4 质量门-评定轨（Phase 1 shadow）

```go
func (s *PluginService) runQualityCheck(
    ctx context.Context,
    artifactContent json.RawMessage,
    policy *QualityPolicy,
    upstreamArtifacts map[string]json.RawMessage,
    processRiskLevel string,
) *QualityGateResult {

    if policy.AssessmentMode == "skip" {
        return &QualityGateResult{SkipReason: "policy_disabled"}
    }

    // 阈值浮动
    adjustment := policy.RiskAdjustments[processRiskLevel]
    adjustedThreshold := policy.Threshold + adjustment

    // 调 MCP server
    score, dimensions, feedback, err := s.callQualityGateMCP(ctx, artifactContent, policy.Dimensions, upstreamArtifacts)
    if err != nil {
        // MCP 不可用 → 降级
        return &QualityGateResult{SkipReason: "service_unavailable"}
    }

    decision := "would_pass"
    if score < adjustedThreshold {
        decision = "would_block"
    }

    return &QualityGateResult{
        Score:          score,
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

    // 第 2 层：过程门（新增）
    var processResult *ProcessGateResult
    policy := getNodeGatePolicy(inst.CurrentNode)
    if policy != nil && structurePassed {
        pr := runProcessGate(artifact.Content, cell.SkillRefs, policy)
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
            qr := s.runQualityCheck(ctx, artifact.Content, policy, nil, riskLevel)
            qr.HardRulePassed = true
            qualityResult = qr
        }
    }

    // === 分支逻辑（现有，增加 quality_gate 输出） ===

    gatePassed := structurePassed
    gateReasons := structureReasons

    // ... 现有 BRANCH 4a/4b/4c/4d 不变 ...

    // 在 resp 中附加 quality_gate
    if resp != nil {
        resp.QualityGate = qualityResult
        if processResult != nil {
            resp.ProcessGate = processResult
        }
    }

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

**Go 端集成**：`callQualityGateService` 通过 HTTP POST 调用，15 秒超时。外部服务不可用时：
- `SkipReason = "service_unavailable"` 标记在 `QualityGateResult` 中
- 回退到内建规则评分器（shadow 模式仍产出分数，reviewer 可见）

rubric 版本化：`RUBRIC_VERSION = "0.2.0"`，health 端点暴露。

Phase 1a 不依赖此 MCP server。评定轨在 MCP 不可用时返回 `skip_reason: service_unavailable`。

---

## 8. 错误处理

| 函数 | 错误类型 | 处理 |
|------|---------|------|
| `runStructureGate` | 结构不合法 | fail → retry/fail |
| `runProcessGate` | JSON 解析失败 | deviation = [missing_process_declaration], risk = medium |
| `runHardRules` | 规则命中 | fail → retry |
| `runAssessmentTrack` | 外部服务已配置但不可用 | skip_reason = service_unavailable，score=0，不回退到内建（不伪造分数） |
| `runAssessmentTrack` | 外部服务未配置 | 使用内建规则引擎（正常路径，不是降级） |

---

## 9. 评定反馈注入 Contract（retry 闭环）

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
| `TestRunProcessGate_NoProcess` | 无 _process → risk=medium |
| `TestRunProcessGate_FullCoverage` | 全覆盖 → risk=low |
| `TestRunProcessGate_LowCoverage` | 1/7 覆盖 → risk=high |
| `TestRunProcessGate_Violation` | forbidden tool → violation 非空 |
| `TestRunHardRules_MinWordCount` | 字数 < 500 → fail |
| `TestRunHardRules_EmptyContent` | 占位符/重复 → fail |
| `TestRunHardRules_Pass` | 正常内容 → 无 violation |
| `TestRunQualityCheck_Shadow` | MCP mock 返回分数 → would_block/would_pass |
| `TestRunQualityCheck_RiskAdjustment` | risk=high → 阈值 +10 |
| `TestRunQualityCheck_ServiceUnavailable` | MCP 失败 → skip |
| `TestFinishNode_ThreeGates` | 三门联动：结构过 + 过程 medium + 硬规则过 + 评定 shadow |

---

## 10. 实现顺序

```
Phase 1a（不依赖 MCP）:
  1. runQualityGate → runStructureGate 改名
  2. 新增类型 + nodeGatePolicies map
  3. 实现 runProcessGate
  4. 实现 runHardRules + extractTextFromContent + isEmptyContent
  5. FinishNode 串联结构门 → 过程门 → 规则轨
  6. FinishNodeResp 加 ProcessGate + QualityGate
  7. 补测试
  → 部署：硬规则 enforced，过程门产出 risk_level

Phase 1b（加评定轨 shadow）:
  8. 搭 quality-gate MCP server
  9. 实现 runQualityCheck + callQualityGateMCP
  10. FinishNode 串联评定轨（shadow 输出）
  11. 补测试
  → 部署：评定轨记录 would_block/would_pass

Phase 1c（观测 → 切换）:
  12. 收集影子模式对照数据
  13. 分析 quality_score vs reviewer_decision
  14. 确认阈值，评定轨 shadow → enforced
```

---

## 11. 不改什么

- 不改 DB schema
- 不改 `FinishNodeReq`
- 不改 `submit-artifact` 接口
- 不改状态机 / transition / engine
- 不改 review 接口
- 不改已有 `runQualityGate` 逻辑（只改名）
