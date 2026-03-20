# Node Gate：节点放行三门

Version: `v0.8`
Date: `2026-03-19`
Status: `Active — Phase 1a + 1b implemented, execution_summary 待补齐`
Owner: `Matrix post-v1`

当前状态：

- 需求分析已通过
- 技术方案已通过
- `Phase 1a` 已实现并完成本地验收
- `Phase 1b`（HTTP LLM 评定轨 shadow + 反馈注入 contract）已完成
- 待补齐：`FinishNodeReq` 增加 `ExecutionSummary` 字段 + `runProcessGate` 改读 `execution_summary`

---

## 1. 问题（已确认）

当前 `finish-node` 只做结构校验（字段存在性检查）。系统没有过程门和质量门——字段齐全但内容空洞的 artifact 可以通过 finish-node，推进到下一节点或 pending_review。

本提案的本质是**节点放行机制**，不只是"质量门"。它包含合法性检查（结构门）、合规性/可信度检查（过程门）、可交付性检查（质量门）三层。"质量"只是三层之一。

## 2. 方向共识（已确认）

### 质控三门模型

```
结构门（合法性 · 硬门）→ 过程门（合规性 · 风险门）→ 质量门（可交付性 · 放行门）
```

| 层 | 性质 | 检查什么 | 通过/失败 |
|----|------|---------|----------|
| 结构门 | 合法性 | 格式对不对 | 硬门，不过直接 fail |
| 过程门 | 合规性 / 可信度 | 怎么得到这个结果的 | 风险门：治理违规直接 fail，质量偏离只加风险 |
| 质量门 | 可交付性 | 结果到底好不好 | 放行门，阈值受过程风险浮动 |

三层**不是并列同构的门禁**。结构门和质量门是硬门，过程门是"带少量硬违规判定的风险门"。

注意：过程门承担了两种不同性质的判定——**治理违规**（禁止工具、伪造依赖）和**质量风险**（Skill 覆盖率低、未声明执行情况）。前者是行为合规问题，后者是产出可信度问题。两者在过程门内共存，但逻辑上是两件事：治理违规直接 fail，质量风险只上浮阈值。

### Skill 的角色

Skill 是提示，不是枷锁。不执行 Skill 是质量低的高频原因，但不是质量差的充要条件。

**为什么 skill coverage 是 Phase 1 的主风险代理：** 在过程门可以用的信号中（依赖完整性、路径符合度、执行来源可信度），skill coverage 是当前唯一有数据支撑的。我们已经观察到"跳过 Skill 直接写 → 质量低"这个模式重复出现。其他过程信号（如 upstream artifact 消费情况、tool 调用记录）在当前系统中还没有采集机制。Phase 1 用 skill coverage 作为主代理，不是因为它最重要，而是因为它是当前唯一能用的。Phase 2 补齐其他过程信号后，skill coverage 的权重会被分摊。

### 产品视角

产品目标不是"证明 Agent 严格执行了所有 Skill"，而是：

`不要把明显不合格的最终内容推进到 review / 交付链。`

### 作用范围

产品痛点在最终稿，但根因在全链路。

最终稿质量低的原因往往不在最终节点——keyword-research 产出了无意义的关键词，article-write 拿着低质量输入也写不出好文章。如果只在最终节点拦截，Agent 已经跑完了 4 个节点才被打回，浪费了前 3 个节点的执行成本。越早拦住低质量产出，后续节点的返工成本越低。

因此三门校验**设计上覆盖每个加工节点**——每个节点都是一次交付，每次交付都应该过三门。

但 Phase 1 先在内容主产出节点（如 `node-article-write`）验证机制有效，再扩展到全节点。设计按全节点做，实现按主产出节点先跑。扩展时不需要改机制，只需要为新节点补 QualityPolicy。

Phase 1 优先看的产品结果：

- 进入 `pending_review` 的明显空洞稿比例下降
- reviewer 的直接打回率下降
- retry 后二次通过率上升

---

## 3. 已确认的决策

以下问题经讨论后确认：

### 3.1 过程门

**过程门输出拆成 violation + deviation 两类**

```yaml
process_gate:
  violation:               # 越权 → 直接 fail
    - forbidden_tool_call
    - forged_upstream_dependency
  deviation:               # 偏离 → 只加风险
    - missing_execution_summary
    - low_skill_coverage
    - skipped_recommended_skill
  risk_level: low|medium|high
```

实现上 violation 和 deviation 是两条分支，不是同一个数组里的字符串。

**Phase 1 越权硬判只做 2 条**

- 调用禁止工具
- 伪造 upstream dependency

其余先归偏离。误判 fail 代价高于误放。

**Phase 1 不引入 bound skill**

但在 contract 预留空槽位：`execution_policy.mode = open|assisted|bound`，Phase 1 一律 `assisted`。

**执行证据摘要（Execution Summary）**

Agent 完成节点后，应提交"如何完成"的结构化摘要，用于过程门、review 和工坊反馈。**不要求暴露完整内部推理链。**

上报的是执行证据，不是思维过程：

| 上报 | 不上报 |
|------|--------|
| 用了哪些 skill / tool | 内部推理的每一步 |
| 消费了哪些上游输入 | LLM 的完整 prompt / response |
| 是否偏离推荐路径 | Agent 的自言自语 |
| 执行模式（官方 skill / 自实现 / 混合） | 中间废弃的尝试 |
| 一句话执行摘要 | 完整 chain of thought |

**提交方式**：通过 `finish-node` 请求的 `execution_summary` 字段提交（不再嵌在 artifact content 的 `_process` 里）。

```yaml
execution_summary:
  execution_mode: official_skill | external_agent | human | mixed
  used_skills:
    - "seo_article_writer.extract_seo_intent"
    - "seo_article_writer.compose_outline"
    - "seo_article_writer.write_seo_body"
  used_tools:
    - "web_search"
  upstream_consumed:
    - "node-keyword-research"
  deviations:
    - "skipped: seo_article_writer.validate_outline_seo"
  rationale: "outline validation merged into compose step"
```

**获取方式**：`GET /api/review/status/{task_id}` 和 `GET /api/review/deliverable/{task_id}` 可返回执行摘要。

**Phase 1 范围**：

- `is_final` 之前的内容主产出节点（如 `node-article-write`）**强制上报**
- 其他节点可选上报
- 不上报时 `execution_summary = null`，过程门 risk_level = medium

**消费者**：

| 消费者 | 用途 |
|--------|------|
| 过程门 | skill coverage → risk_level，deviation 检测 |
| Reviewer | 了解产出来源，判断是否高风险 |
| 工坊（后续） | 哪些 skill 被绕过、哪些路径常失败、哪些替代实现更优 |
| 运行分析（后续） | agent/provider 质量对比、tool 依赖统计 |

**过程风险规则**：

| 情况 | risk_level |
|------|-----------|
| 无 execution_summary | `medium` |
| 有摘要，skill coverage 极低（如 7 选 1） | `high` |
| 有摘要，coverage 达标 | `low` |

### 3.2 质量门

**Phase 1 上位原则：双轨制**

Phase 1 的质量门不是整体 shadow，也不是整体 enforced。它是**双轨并行**：

- **规则轨（enforced）**：极小集合的硬规则，判定确定性高，误判代价低，Phase 1 直接拦截
- **评定轨（shadow）**：LLM 语义评定，分数不稳定，Phase 1 只观测不拦截

两轨同时运行，独立出结果。规则轨命中 → 直接 fail。评定轨只记录 `would_block` / `would_pass`。两轨的结果都写入 `QualityGateResult`，reviewer 和运维都能看到。

这是 Phase 1 的核心设计决策：**用确定性高的规则先兜底，用不确定的 LLM 评定先观测。** 影子模式切 enforced 只针对评定轨，规则轨从第一天起就拦截。

**具体行为：**

| 检查类型 | Phase 1 行为 | 说明 |
|---------|-------------|------|
| 硬规则（规则引擎） | **enforced** — 命中直接 fail | 不依赖 LLM，判定确定性高，误判代价低 |
| LLM 评定（HTTP 服务） | **shadow** — 只记录不阻塞 | 分数不稳定，需要观测期校准阈值 |

这不是矛盾——是两种检查的成熟度不同。硬规则的判定是确定的（字数 < 500 就是 < 500），可以立刻 enforced。LLM 评定的分数会飘，需要先跑影子模式看分布。

**硬规则（Phase 1 enforced）**

| 规则 | 适用节点 | 命中 → |
|------|---------|--------|
| 正文字数 < 500 | node-article-write | fail（进 retry） |
| 章节数量不足（H2 标题 < 3）| node-article-write | fail（进 retry） |
| 明显空洞检测（重复率 > 30% / 空标题 / 占位符 / 过短） | 所有 | fail（进 retry） |

注：Phase 1 的"section 缺失"检查是章节数量下限（≥ 3 个 H2），不是基于 outline 的关键 section 命中校验。后者需要上游 keyword-research 的 outline 作为输入，属于 Phase 2 能力。

**LLM 评定（Phase 1 shadow）**

LLM 评定上线但只记录 `would_block` / `would_pass`，不实际影响 `result`。收集分数分布 + 与 reviewer 决定的相关性后再切 enforced。

**Phase 1 单级阈值**

只做最低可交付阈值，不做目标阈值。当前 SEO Room 配置 `human_review_required=true`，但系统支持 `complete_auto` 路径。

**质量评定 HTTP 服务 + 硬规则兜底**

HTTP 服务做 LLM 评定（Kimi/Claude），硬规则在 Matrix 内部执行。

**外部评定服务不可用时的行为**（统一口径）：

- 评定轨 = skipped，`skip_reason: service_unavailable`，`score = 0`
- **不回退到内建规则引擎**——不能完成就报错，不伪造分数
- 硬规则轨不受影响（不依赖外部服务）
- 过程门不受影响
- 结构门不受影响

即：评定轨 skip，其他两门正常运行。不是"降级为只走结构门+过程门"——过程门和硬规则轨本来就一直在跑。

评定的 prompt / rubric 需版本化记录。

**评定维度 Node 级，Phase 1 硬编码**

和 DeliverablePolicy 一样先 service 层 map，后续沉淀到 Node 定义。

### 3.3 反馈

**finish-node 响应中增加独立 `quality_gate` 对象**

不复用 `failure_reasons []string`。质量门是完整子系统，Phase 2 还会扩展。

```json
{
  "result": "retry",
  "quality_gate": {
    "mode": "shadow",
    "score": 52,
    "threshold": 70,
    "risk_adjustment": 10,
    "decision": "would_block",
    "dimensions": {
      "content_completeness": 40,
      "keyword_relevance": 65,
      "readability": 70,
      "originality": 30,
      "upstream_consistency": 55
    },
    "feedback": "文章缺少数据佐证章节，核心关键词密度偏低"
  }
}
```

影子模式下 `decision` 用 `would_block` / `would_pass`，不实际影响 `result`。

**Phase 1 反馈同时给人和 Agent**

- **给人**：finish-node 响应中的 `quality_gate` 对象，reviewer 可在 review 时查看
- **给 Agent**：retry 后 Agent 调 `get-contract` 时，TaskContract 附带上一次的质量门评定反馈，Agent 可据此改进

Agent retry 时如果看不到"上次哪里不够好"，改进就是盲猜。将评定反馈注入下一次 contract 是质量门闭环的必要条件。

`max_retries` 兜底（默认 3 次），防止无限 retry。

### 3.4 降级

**区分主动 skip 和异常 skip**

```json
{
  "quality_gate": {
    "mode": "skipped",
    "skip_reason": "policy_disabled | service_unavailable"
  }
}
```

- `policy_disabled`：Room/Node 不启用质量门
- `service_unavailable`：本该启用但评定服务不可用

### 3.5 架构

**不违反 Matrix 定位**

质量门是"校验"不是"执行"。和结构门、W1 bundle 校验同一性质。

**评定服务不可用 → 评定轨 skipped，其他门正常**

`skip_reason: service_unavailable`，reviewer 可见。硬规则轨和过程门不受影响。

**finish-node 延迟**

LLM 评定 5-15 秒。不影响心跳（Agent 在等 HTTP 响应，不需要发心跳）。评定服务超时由 `finish_request_id` 幂等兜底。

---

## 4. 影子模式观测记录

影子模式期间，**仅在内容主产出节点进入 `pending_review` 时**记录以下对照数据。中间节点不记录（因为没有 reviewer_decision 可以对照）：

| 字段 | 来源 | 用途 |
|------|------|------|
| `quality_score` | 质量门评定 | 分数分布 |
| `risk_adjusted_score` | 质量分 - risk_adjustment | 调整后分数 |
| `process_risk_level` | 过程门 | 过程风险与质量的相关性 |
| `would_block` | 质量分 < 阈值 | 预测：如果开启拦截会不会拦 |
| `reviewer_decision` | 后续 review | 实际：人工审核结果 |
| `reviewer_score` | 后续 review（如有） | 人工评分 |
| `task_retry_count` | runtime | retry 次数 |
| `final_outcome` | task status | 最终任务结果 |

**影子模式不是只看分数分布，而是看质量门预测和人工最终判断之间的相关性。** 两周后根据相关性决定是否从 shadow 切 enforced。

---

## 5. Phase 1 成功标准

| 标准 | 怎么验证 |
|------|---------|
| 影子模式下，quality_score 与 reviewer reject 有显著相关性 | 对照表统计 |
| process_risk = high 的样本，reviewer reject 率显著更高 | 对照表分组 |
| 明显空洞稿（字数不足 / 占位符 / 重复率高）被硬规则拦截进 retry | 硬规则命中 → retry 日志 |
| finish-node 延迟增加在可接受范围（< 20 秒） | 监控 |
| reviewer 能理解 quality_gate 输出，不增加操作负担 | 人工反馈 |

---

## 6. 技术方案需要定义的 4 个核心对象

进入技术方案后，重点定以下 4 个对象：

| 对象 | 职责 |
|------|------|
| `ExecutionSummary` | Agent 提交的执行证据摘要：used_skills + used_tools + upstream_consumed + deviations + rationale |
| `ProcessGateResult` | 过程门输出：violation[] + deviation[] + risk_level（基于 ExecutionSummary 判定） |
| `QualityGateResult` | 质量门输出：mode + score + threshold + dimensions + feedback + decision |
| `QualityPolicy` | Node 级策略：mode + threshold + dimensions + 硬规则 + risk_adjustments |
| `ShadowObservationRecord` | 影子模式记录：quality_score + would_block + reviewer_decision 对照 |

---

## 7. 与 Issue 005 的关系

Issue 005 的真实问题：节点完成验收只验结构，不验质量。

本需求的解法：结构门验合法性，过程门验合规性/可信度，质量门验可交付性。三层联动但不同构。

---

## 8. 边界

### 现在做

- 三门模型
- 执行证据摘要（finish-node 提交，review/deliverable 可获取）
- 过程门从轻（2 条硬判 + 偏离做风险分，基于执行摘要判定）
- 质量门双轨制（硬规则 enforced 拦截 + LLM 评定 shadow 观测）
- 评定反馈注入 retry contract（`previous_quality_gate`）
- Node 级策略先硬编码
- 影子模式观测记录

### 现在不做

- bound skill
- 完整思维链 / chain of thought 上报
- 全平台执行审计
- 动态 YAML 策略资产化
- 两级阈值（最低 + 目标）
