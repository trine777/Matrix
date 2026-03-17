# SEO-ARTICLE-PATH-V2

Version: `v0.2`
Date: `2026-03-17`
Status: `Implemented`
Owner: `Matrix post-v1`
Depends on: `SEO-CONTENT-ROOM-EVOLUTION.md`, `SEO-ROOM-CAPABILITY-GAPS.md`, `DECISION-ROOM-EVOLUTION-PATH.md`

---

## 0. Frozen Decisions (from DECISION-ROOM-EVOLUTION-PATH.md)

本文档基于以下已冻结决策，不再重复讨论：

| Decision | 选型 | 含义 |
|----------|------|------|
| D1: 生效路径 | **C** | Patch = registry 写入 + release 记录（micro-release）。不走完整 deploy pipeline，但有 release 记录和闭包验证。 |
| D2: upstream artifact 传递 | **2C** | 按 `map[node_id] -> {artifact_id, artifact_type, artifact_revision, content}` 传递所有上游节点产物。已实现于 `plugin.go:UpstreamArtifactRef`。 |
| D3: 执行顺序 | **3C** | Patch 机制先行验证（已完成），本文档是第一笔有业务价值的 patch。 |

**本次升级唯一生效路径：Room Patch (micro-release)**

不走 bundle rebuild -> deploy pipeline。新资产（skill / cell / node）通过 admin API 逐个注册，
workflow + room 版本通过 `room-evolve` 一次性切换。每次 patch 产出一条 release 记录。

---

## 1. Purpose

本文档是 `SEO-CONTENT-ROOM-EVOLUTION` 的执行设计与交付记录。

目标：定义 `article_path` 从 v1 升级到 v2 所需的全部资产变更，
使 SEO 文章产物从"纯文本输出"升级为"论证 + 证据"的内容包。

当前状态：

- `article_path v2` Phase 1 已实现并通过交付验收
- `node-data-evidence` 与 `node-article-write-v2` 已进入 `seo_engine` bundle
- `room-evolve` / `micro-release` 机制已用于该路径升级

---

## 2. Path Comparison

### 2.1 v1 (current)

```
position 0: node-keyword-research    (cell-seo-keyword-researcher)
position 1: node-article-write       (cell-seo-article-writer v1)
position 2: node-content-optimize    (cell-seo-content-optimizer)
position 3: node-deliver             (cell-seo-delivery)
```

产物特征：关键词 -> 直接写作 -> 优化 -> 交付
问题：论点缺数据佐证，页面纯文字墙

### 2.2 v2 Phase 1 (本次目标)

```
position 0: node-keyword-research      (cell-seo-keyword-researcher)       [unchanged]
position 1: node-data-evidence         (cell-seo-data-evidence)            [NEW]
position 2: node-article-write-v2      (cell-seo-article-writer v2)        [NEW node binding v2 cell]
position 3: node-content-optimize      (cell-seo-content-optimizer)        [unchanged]
position 4: node-deliver               (cell-seo-delivery)                 [unchanged]
```

产物特征：关键词 -> 证据组织 -> 写作(消费证据) -> 优化 -> 交付

关键变更：

1. 插入 `node-data-evidence`（全新节点）
2. 替换 `node-article-write` 为 `node-article-write-v2`（绑定 cell v2，消费 evidence）
3. 不是只 add node，而是用 `room-evolve` 一次性重定义整条 step list

### 2.3 v2 Phase 2 (future)

```
position 0: node-keyword-research
position 1: node-data-evidence
position 2: node-article-write-v2
position 3: node-visual-enrichment   [FUTURE]
position 4: node-content-optimize
position 5: node-deliver
```

Phase 2 不在本文档范围内。

---

## 3. Upstream Artifact Passing (D2:2C)

`node-article-write-v2` 如何消费 `node-data-evidence` 的输出：

```json
// buildContract 为 node-article-write-v2 组装的 contract.input:
{
  "task_input": { "topic": "...", "target_site": "..." },
  "upstream_artifacts": {
    "node-keyword-research": {
      "artifact_id": "art-kw-001",
      "artifact_type": "keyword_research_output",
      "artifact_revision": 1,
      "content": {
        "keyword_clusters": [...],
        "intent_map": {...},
        "writer_ready_input": {...}
      }
    },
    "node-data-evidence": {
      "artifact_id": "art-ev-001",
      "artifact_type": "evidence_pack_output",
      "artifact_revision": 1,
      "content": {
        "claim_map": [...],
        "evidence_pack": [...],
        "citation_map": {...},
        "outline_with_claims": {...}
      }
    }
  }
}
```

cell skill 通过 `upstream_artifacts["node-data-evidence"].content.evidence_pack` 取用证据。
不依赖前一个节点转发——每个节点都能按 node_id 精确访问任意上游产物。

---

## 4. New Asset: cell-seo-data-evidence

### 4.1 Cell Definition

```yaml
cell_spec_id: cell-seo-data-evidence
cell_key: cell-seo-data-evidence
version: 1
name: SEO 数据证据研究胞式
goal: evidence_organ
input_schema:
  type: object
  required:
    - keyword_clusters
    - writer_ready_input
  properties:
    keyword_clusters:
      type: object
      description: keyword research 输出的关键词簇
    writer_ready_input:
      type: object
      description: keyword research 输出的写作准备输入
    intent_map:
      type: object
      description: keyword research 输出的意图映射
    topic:
      type: string
      description: 原始主题（从 task input 透传）
    locale:
      type: string
      description: 目标语言/地区
output_schema:
  type: object
  required:
    - claim_map
    - evidence_pack
    - citation_map
  properties:
    claim_map:
      type: array
      description: 文章需要论证的核心论点列表
      items:
        type: object
        properties:
          claim_id:
            type: string
          claim_text:
            type: string
          importance:
            type: string
            enum: [critical, supporting, optional]
          target_section:
            type: string
    evidence_pack:
      type: array
      description: 每个论点对应的证据条目
      items:
        type: object
        properties:
          claim_id:
            type: string
          evidence_type:
            type: string
            enum: [statistic, fact, quote, case_study, comparison, trend]
          content:
            type: string
          source:
            type: string
          year:
            type: string
          confidence:
            type: number
            description: 证据可信度 0-1
    citation_map:
      type: object
      description: 引用来源的索引映射
      properties:
        sources:
          type: array
          items:
            type: object
            properties:
              source_id:
                type: string
              name:
                type: string
              url:
                type: string
              type:
                type: string
                enum: [research_report, industry_data, government_stat, expert_opinion, case_study]
              credibility:
                type: string
                enum: [high, medium, low]
    outline_with_claims:
      type: object
      description: 带论点标注的文章大纲建议
skill_refs:
  - seo_data_evidence.extract_claims
  - seo_data_evidence.research_evidence
  - seo_data_evidence.build_citation_map
  - seo_data_evidence.compose_evidence_pack
plan:
  compile_mode: skill_linked
  source_family: seo_data_evidence
  role: evidence_organ
  notes:
    - 通过 upstream_artifacts["node-keyword-research"] 消费关键词输出
    - 产出 evidence_pack 供下游 article_writer 通过 upstream_artifacts["node-data-evidence"] 消费
retry_policy:
  max_retries: 3
exit_conditions:
  mode: artifact_emitted
quality_checks:
  - type: output_shape
    description: claim_map, evidence_pack, citation_map 字段存在且非空
```

---

## 5. New Asset: node-data-evidence

```yaml
node_template_id: node-data-evidence
node_key: node-data-evidence
version: 1
name: Data Evidence
node_type: production
main_cell_id: cell-seo-data-evidence
output_required_fields:
  - claim_map
  - evidence_pack
  - citation_map
compile_role: evidence_organ
```

---

## 6. Modified Asset: article_write v2

### 6.1 Why a New Node Template

`node-article-write` 的 `main_cell_id` 是 `cell-seo-article-writer`（v1 cell）。
v2 cell 增加了 skill ref 和 prompt 变更。由于 node template 通过 `main_cell_id` 绑定具体 cell_spec_id，
升级 cell 后需要一个新 node template 来引用 v2 cell。

### 6.2 cell-seo-article-writer v2

与 v1 的区别：

```yaml
# v2 新增的 skill ref
skill_refs:
  - seo_article_writer.extract_seo_intent
  - seo_article_writer.generate_keyword_map
  - seo_article_writer.compose_outline
  - seo_article_writer.validate_outline_seo
  - seo_article_writer.write_seo_body_v2        # <-- supersedes write_seo_body v1
  - seo_article_writer.check_seo_quality
  - seo_article_writer.format_seo_output
```

其余字段与 v1 相同。`cell_spec_id` = `cell-seo-article-writer-v2`。

### 6.3 seo_article_writer.write_seo_body_v2

在 v1 基础上增加 input：

```yaml
# 新增输入字段
evidence_pack:
  type: array
  description: 数据证据包，通过 upstream_artifacts["node-data-evidence"].content.evidence_pack 获取
citation_map:
  type: object
  description: 引用来源索引，通过 upstream_artifacts["node-data-evidence"].content.citation_map 获取
outline_with_claims:
  type: object
  description: 带论点标注的大纲，优先于自生成大纲
```

System prompt 追加：

```
证据使用原则：
1. 每个 critical 论点至少引用 1 条证据
2. 证据以自然方式融入正文，不要生硬插入
3. 数据类证据标注来源和年份，格式："据 {source}（{year}）数据显示，..."
4. 引用类证据使用引用格式
5. 文末附参考来源列表
6. 低 confidence 证据（< 0.5）可跳过或标注"据估计"
```

### 6.4 node-article-write-v2

```yaml
node_template_id: node-article-write-v2
node_key: node-article-write
version: 2
name: Article Write (Evidence-Aware)
node_type: production
main_cell_id: cell-seo-article-writer-v2
output_required_fields:
  - article_draft
  - final_output
compile_role: trunk_organ
```

同一个 `node_key`，不同 `node_template_id`。系统通过 workflow steps 引用具体 `node_template_id`。

---

## 7. New Skills: seo_data_evidence Family

### 7.1 seo_data_evidence.extract_claims

```yaml
skill_spec_id: seo_data_evidence.extract_claims
skill_key: seo_data_evidence.extract_claims
version: 1
name: 从关键词研究结果中提取文章需要论证的核心论点
skeleton:
  input:
    type: object
    properties:
      keyword_clusters:
        type: object
        description: 关键词簇
      writer_ready_input:
        type: object
        description: 写作准备输入
      topic:
        type: string
        description: 原始主题
    required:
      - keyword_clusters
      - writer_ready_input
  output:
    type: object
    properties:
      claims:
        type: array
        description: 需要论证的论点列表
        items:
          type: object
          properties:
            claim_id:
              type: string
            claim_text:
              type: string
            importance:
              type: string
              enum: [critical, supporting, optional]
            target_section:
              type: string
            evidence_needed:
              type: string
              enum: [statistic, fact, quote, case_study, comparison, trend]
  atom:
    transform_type: 构
    method: extract
    object: K.s.m -> C.s.m
    state_transition: 无 -> 生
  effect: 纯函数，无副作用
  idempotent: true
expression:
  type: llm_call
  prompt:
    system: |
      你是一个 SEO 内容论证分析器。根据关键词研究结果，识别文章中需要被数据支撑的核心论点。

      分析维度：
      1. 哪些论点是文章成立的基础（critical）
      2. 哪些论点增强说服力（supporting）
      3. 哪些论点可选但加分（optional）
      4. 每个论点最适合用什么类型的证据支撑

      输出严格 JSON：
      {
        "claims": [
          {
            "claim_id": "claim-001",
            "claim_text": "论点内容",
            "importance": "critical|supporting|optional",
            "target_section": "建议放置的章节",
            "evidence_needed": "statistic|fact|quote|case_study|comparison|trend"
          }
        ]
      }
    user: |
      关键词簇：{keyword_clusters}
      写作准备：{writer_ready_input}
      主题：{topic}

      请识别这篇文章需要论证的核心论点。
  output_parser: json
  temperature: 0.3
  max_tokens: 1500
constraints:
  scope: {}
```

### 7.2 seo_data_evidence.research_evidence

```yaml
skill_spec_id: seo_data_evidence.research_evidence
skill_key: seo_data_evidence.research_evidence
version: 1
name: 为每个论点生成结构化证据
skeleton:
  input:
    type: object
    properties:
      claims:
        type: array
        description: extract_claims 输出的论点列表
      topic:
        type: string
      locale:
        type: string
        default: zh-CN
    required:
      - claims
  output:
    type: object
    properties:
      evidence_entries:
        type: array
        items:
          type: object
          properties:
            claim_id:
              type: string
            evidence_type:
              type: string
            content:
              type: string
            source:
              type: string
            year:
              type: string
            confidence:
              type: number
  atom:
    transform_type: 生
    method: create
    object: C.s.m -> E.s.m
    state_transition: 生 -> 成
  effect: 纯函数，无副作用
  idempotent: false
expression:
  type: llm_call
  prompt:
    system: |
      你是一个 SEO 内容证据研究员。为给定的论点生成可信的数据证据。

      证据质量要求：
      1. 每条证据必须有明确来源（报告名/机构名/研究名）
      2. 每条证据必须有年份（优先最近 2-3 年）
      3. 数据类证据必须有具体数字
      4. 引用类证据必须标注出处
      5. confidence 反映你对这条证据真实性的把握

      证据类型说明：
      - statistic: 具体数据/百分比/增长率
      - fact: 已确认的事实陈述
      - quote: 专家/权威观点引用
      - case_study: 具体案例
      - comparison: 对比数据
      - trend: 趋势描述（带数据支撑）

      重要：如果无法确认某条证据的真实性，将 confidence 设为 0.5 以下，
      并在 source 中标注"需验证"。不要编造不存在的数据。

      输出严格 JSON。
    user: |
      论点列表：{claims}
      主题：{topic}
      语言：{locale}

      请为每个论点生成至少 1 条结构化证据。critical 论点至少 2 条。
  output_parser: json
  temperature: 0.4
  max_tokens: 3000
constraints:
  scope: {}
```

### 7.3 seo_data_evidence.build_citation_map

```yaml
skill_spec_id: seo_data_evidence.build_citation_map
skill_key: seo_data_evidence.build_citation_map
version: 1
name: 将证据来源整理为引用索引
skeleton:
  input:
    type: object
    properties:
      evidence_entries:
        type: array
        description: research_evidence 输出的证据列表
    required:
      - evidence_entries
  output:
    type: object
    properties:
      sources:
        type: array
        items:
          type: object
          properties:
            source_id:
              type: string
            name:
              type: string
            url:
              type: string
            type:
              type: string
              enum: [research_report, industry_data, government_stat, expert_opinion, case_study]
            credibility:
              type: string
              enum: [high, medium, low]
  atom:
    transform_type: 构
    method: organize
    object: E.s.m -> R.s.m
    state_transition: 成 -> 判
  effect: 纯函数，无副作用
  idempotent: true
expression:
  type: llm_call
  prompt:
    system: |
      你是一个引用管理器。将证据条目中的来源去重、分类、评估可信度。

      可信度标准：
      - high: 政府统计、顶级研究机构、权威行业报告
      - medium: 行业媒体、知名企业发布的数据、专家博客
      - low: 无法验证来源、自媒体、未标注年份

      输出严格 JSON。
    user: |
      证据列表：{evidence_entries}

      请整理引用索引。
  output_parser: json
  temperature: 0.1
  max_tokens: 1000
constraints:
  scope: {}
```

### 7.4 seo_data_evidence.compose_evidence_pack

```yaml
skill_spec_id: seo_data_evidence.compose_evidence_pack
skill_key: seo_data_evidence.compose_evidence_pack
version: 1
name: 将论点、证据、引用组装成完整的 evidence_pack
skeleton:
  input:
    type: object
    properties:
      claims:
        type: array
      evidence_entries:
        type: array
      citation_sources:
        type: array
      writer_ready_input:
        type: object
    required:
      - claims
      - evidence_entries
      - citation_sources
  output:
    type: object
    properties:
      claim_map:
        type: array
      evidence_pack:
        type: array
      citation_map:
        type: object
      outline_with_claims:
        type: object
        description: 带论点和证据标注的大纲建议
  atom:
    transform_type: 构
    method: assemble
    object: C+E+R -> Pack
    state_transition: 判 -> 成
  effect: 纯函数，无副作用
  idempotent: true
expression:
  type: llm_call
  prompt:
    system: |
      你是一个内容证据组装器。将论点、证据、引用整合成一个完整的证据包，
      同时生成一份带论点标注的大纲建议，供下游写作节点使用。

      大纲建议要求：
      1. 每个章节标注该节应使用的论点和证据
      2. critical 论点必须出现在大纲中
      3. 标注每条证据的建议插入位置

      输出严格 JSON。
    user: |
      论点：{claims}
      证据：{evidence_entries}
      引用来源：{citation_sources}
      写作准备输入：{writer_ready_input}

      请组装完整的证据包和带标注的大纲。
  output_parser: json
  temperature: 0.2
  max_tokens: 3000
constraints:
  scope: {}
```

---

## 8. Quality Gate Changes

### 8.1 New Gate: gate-evidence-coverage

```yaml
gate_id: gate-evidence-coverage
applies_to:
  - node-data-evidence
type: output_shape
checks:
  - claim_map_present
  - evidence_pack_present
  - citation_map_present
  - evidence_has_source
  - evidence_has_year
```

**实现方式**：`output_shape` 类型（v1 已支持），检查 artifact JSON 中字段存在且非空。
具体检查项：

| Check | 逻辑 | v1 可实现 |
|-------|------|-----------|
| claim_map_present | `artifact.claim_map` 存在且 len > 0 | YES (required_fields) |
| evidence_pack_present | `artifact.evidence_pack` 存在且 len > 0 | YES (required_fields) |
| citation_map_present | `artifact.citation_map` 存在 | YES (required_fields) |
| evidence_has_source | 每条 evidence 的 `source` 非空 | YES (field_check) |
| evidence_has_year | 每条 evidence 的 `year` 非空 | YES (field_check) |

### 8.2 gate-seo-article-quality (unchanged for v2 Phase 1)

v1 的 `gate-seo-article-quality` 保持不变。

**不在 Phase 1 实现的 gate：**

- `evidence_integrated`（需要 cross-artifact 语义检查：比对文章正文与 evidence_pack 内容）
- `citations_present`（需要解析文章 Markdown 结构）

这两个 gate 属于 **Phase 2 实现项**，需要新的 gate evaluator 类型（`cross_artifact_semantic`），
当前 v1 gate engine 不支持。在 Phase 1 中，evidence 的使用质量由 write_seo_body_v2 的 prompt 保证，
不在 gate 层强制检查。

---

## 9. Room Definition Changes

### 9.1 capability_bindings 新增

```yaml
cell-seo-data-evidence:
  family_id: seo_data_evidence
  role: evidence_organ
  used_by:
    - article_path

cell-seo-article-writer-v2:
  family_id: seo_article_writer
  role: trunk_organ
  used_by:
    - article_path
```

### 9.2 xingji_specs trunk 更新

在 `seo_production_line.trunk` 中，`seo_article_writer` 之前插入 evidence：

```yaml
trunk:
  - family_id: seo_keyword_researcher
    cell_id: cell-seo-keyword-researcher
  - family_id: seo_data_evidence             # NEW
    cell_id: cell-seo-data-evidence           # NEW
  - family_id: seo_article_writer
    cell_id: cell-seo-article-writer-v2       # CHANGED: v1 -> v2
```

### 9.3 output_schema (unchanged)

Room 的 `output_schema` 不变。`evidence_pack` 和 `citation_map` 是中间资产（intermediate artifact），
由 `node-data-evidence` 产出、由 `node-article-write-v2` 消费，不进入最终 room 输出 schema。

最终 room 输出仍为：`primary_output`, `optimization_appendix`, `schema_markup`, `audit_report`, `publish_package`。
证据和引用会被 writer 融入 `primary_output` 的文章正文中，不作为独立顶层字段对外暴露。

---

## 10. Version Upgrade Plan

### 10.1 Asset Versioning

| Asset | Current | New | Change |
|-------|---------|-----|--------|
| `seo_data_evidence.extract_claims` | - | v1 | CREATE |
| `seo_data_evidence.research_evidence` | - | v1 | CREATE |
| `seo_data_evidence.build_citation_map` | - | v1 | CREATE |
| `seo_data_evidence.compose_evidence_pack` | - | v1 | CREATE |
| `cell-seo-data-evidence` | - | v1 | CREATE |
| `node-data-evidence` | - | v1 | CREATE |
| `seo_article_writer.write_seo_body_v2` | - | v1 | CREATE (new skill key) |
| `cell-seo-article-writer-v2` | - | v1 | CREATE (new cell_spec_id, same family) |
| `node-article-write-v2` | - | v1 | CREATE (new node_template_id, same node_key) |
| `wf-seo-article` | v1 | v2 | SUPERSEDE (via room-evolve) |
| `room-seo-engine` | v1 | v2 | SUPERSEDE (via room-evolve) |

### 10.2 Upgrade Sequence

```
Phase A: 注册新资产（admin API）
  1. POST /api/admin/register-skill          x4  (seo_data_evidence.*)
  2. POST /api/admin/register-skill          x1  (seo_article_writer.write_seo_body_v2)
  3. POST /api/admin/register-cell           x1  (cell-seo-data-evidence)
  4. POST /api/admin/register-cell           x1  (cell-seo-article-writer-v2)
  5. POST /api/admin/register-node-template  x1  (node-data-evidence)
  6. POST /api/admin/register-node-template  x1  (node-article-write-v2)

Phase B: 切换 workflow（room-evolve，一次性操作）
  7. POST /api/admin/room-evolve
     {
       "room_key": "seo_engine_room",
       "workflow_key": "article_path",
       "nodes": [
         "node-keyword-research",
         "node-data-evidence",
         "node-article-write-v2",
         "node-content-optimize",
         "node-deliver"
       ],
       "target_env": "staging",
       "dry_run": true
     }
  8. 确认 dry_run 结果无误后，dry_run: false 执行
     -> 创建 wf-seo-article v2 + room-seo-engine v2
     -> 创建 micro-release 记录（状态取决于 target_env）

     激活语义（遵循 DECISION D1:C 补充约束 4）：
     - target_env = dev:    micro-release 立即 active，v1 立即 deprecated
     - target_env = staging: micro-release 为 staged，v1 保持 stable，
                             需显式 POST /api/deploy/promote 后才激活并 deprecate v1
     - target_env = prod:   同 staging，promote 前需人工确认
```

**为什么用 `room-evolve` 而不是 `room-add-node`：**

`room-add-node` 只能插入一个节点，不能同时替换 `node-article-write` -> `node-article-write-v2`。
`room-evolve` 允许一次性重定义整条 step list，同时完成插入 evidence + 替换 writer。

### 10.3 Rollback（对称回滚）

如果 v2 出问题，回滚操作：

```
POST /api/admin/room-evolve
{
  "room_key": "seo_engine_room",
  "workflow_key": "article_path",
  "nodes": [
    "node-keyword-research",
    "node-article-write",         # 回到 v1 node（绑定 v1 cell）
    "node-content-optimize",
    "node-deliver"
  ],
  "target_env": "staging",
  "dry_run": false
}
```

这会：

1. 创建 wf-seo-article v3（与 v1 步骤相同）
2. 创建 room-seo-engine v3
3. deprecate v2 workflow + v2 room
4. v1 的 node/cell/skill 资产不会被删除，始终可用

回滚是对称的：evidence node 被移除，writer 回到 v1 cell 绑定。

---

## 11. Source / Build Separation

新资产的源头定义不直接写入 `build/seo_engine/`。

### 11.1 Source Layer

资产定义的真相源在编译器输入层：

```
scripts/compile_seo_engine.py        # 编译器（需扩展支持 seo_data_evidence 家族）
docs/version-iteration/archive/v0.3/supporting/SEO-ENGINE-INVENTORY.yaml       # 家族清单（需追加 seo_data_evidence）
```

但本次升级不走 compile -> deploy，而是走 admin API 逐个注册。
因此资产 YAML 文件作为注册请求的 payload 源，放在：

```
build/seo_engine/skills/seo_data_evidence.*.yaml          # 4 个 skill
build/seo_engine/skills/seo_article_writer.write_seo_body_v2.yaml
build/seo_engine/cells/cell-seo-data-evidence.yaml
build/seo_engine/cells/cell-seo-article-writer-v2.yaml
build/seo_engine/nodes/node-data-evidence.yaml
build/seo_engine/nodes/node-article-write-v2.yaml
```

### 11.2 Why build/ is acceptable for this iteration

1. 当前没有独立的 seo_data_evidence 家族源目录（不像 seo_keyword_researcher 有灵钉冶坊源）
2. 这些资产是全新的，build/ 里的 YAML 就是第一手定义
3. 后续如果 seo_data_evidence 家族成熟，应迁移到正式源目录并更新 compile_seo_engine.py

### 11.3 manifest.yaml update

```yaml
# 追加到 assets.skills
- skills/seo_data_evidence.extract_claims.yaml
- skills/seo_data_evidence.research_evidence.yaml
- skills/seo_data_evidence.build_citation_map.yaml
- skills/seo_data_evidence.compose_evidence_pack.yaml
- skills/seo_article_writer.write_seo_body_v2.yaml

# 追加到 assets.cells
- cells/cell-seo-data-evidence.yaml
- cells/cell-seo-article-writer-v2.yaml

# 追加到 assets.nodes
- nodes/node-data-evidence.yaml
- nodes/node-article-write-v2.yaml
```

---

## 12. Implementation Steps

### Step 1: 创建新资产 YAML 文件（10 个）

根据 Section 4-7 的定义，在 `build/seo_engine/` 下创建资产文件。

### Step 2: 更新 manifest.yaml

追加新文件到 `assets` 列表（Section 11.3）。

### Step 3: Bundle 验证

```bash
python scripts/validate_room_bundle.py build/seo_engine
```

确保新资产通过 W1 验证（引用完整性、schema 合法性）。

### Step 4: 注册新资产

通过 admin API 按 Section 10.2 Phase A 顺序注册 10 个新资产。

### Step 5: Dry-run evolve

按 Section 10.2 Phase B step 7 执行 dry_run，确认：

- changeset 显示 5 步新 workflow
- activation_check 通过（所有 node -> cell -> skill 引用链完整）

### Step 6: 执行 evolve

dry_run: false，创建 v2 workflow + v2 room + micro-release。

### Step 7: 端到端测试

用一个真实 SEO 任务跑通 5 节点 article_path：

```
keyword_research -> data_evidence -> article_write_v2 -> content_optimize -> deliver
```

验证产物：

- [ ] claim_map 不为空
- [ ] evidence_pack 中 critical claims 有证据覆盖
- [ ] citation_map 中来源有可信度评级
- [ ] 文章正文融入了证据引用
- [ ] 文章末尾有参考来源列表

---

## 13. MVP Acceptance Criteria

1. 10 个新资产通过 admin API 注册成功
2. `room-evolve` dry_run 显示 5 步 workflow 且 activation_check 通过
3. `room-evolve` 执行后产出 micro-release 记录
4. `data_evidence` 节点产出的 artifact 包含 `claim_map` + `evidence_pack` + `citation_map`
5. `article_write_v2` 节点的产出文章中可见数据引用（数字 + 来源 + 年份）
6. 可通过 `room-evolve` 对称回滚到 v1 的 4 步 path（Section 10.3）

---

## 14. Not In Scope

- `visual_enrichment_node`（Phase 2）
- cross-artifact 语义 quality gate（`evidence_integrated` / `citations_present`，Phase 2）
- 外部数据源 API 集成（v1 证据由 LLM 生成，标注 confidence）
- task contract 的 `evidence_requirements` / `citation_policy` 字段（Phase 1 验证后再加）
- compile_seo_engine.py 的 seo_data_evidence 编译支持（等家族成熟后补）
