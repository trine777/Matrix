# SEO-CONTENT-ROOM-EVOLUTION

Version: `v0.1`
Date: `2026-03-17`
Status: `Implemented — Phase 1 delivered`
Owner: `Matrix post-v1`

---

## 1. Purpose

这份文档定义并记录本轮产品需求：

`seo 内容房间升级`

目标是把当前偏“纯文本写作链”的 `seo_engine_room` 升级成更适合真实发布内容的房间：

- 有数据佐证
- 有视觉增强
- 不再是单纯文字墙

Phase 1 交付状态：

- 已交付：`data_evidence_node`
- 已交付：`article_write v2` 消费证据
- 未交付：`visual_enrichment_node`（保留到后续 phase）

---

## 2. Problem

当前 `seo_engine_room` 的文章链已经能产出：

- keyword research
- article writing
- content optimize
- delivery

但当前产物仍有两个明显缺陷：

1. `论点缺少数据佐证`
文章会提出观点，但没有足够的数字、事实、年份、来源来支撑。

2. `页面表达过干`
文章整体偏纯文本，缺少图表、图片、信息框、对比表等能改善阅读体验的元素。

这不是单一 node 缺失，而是当前文章生产胞式过于单薄。

---

## 3. Product Judgment

### 3.1 这不是新房间问题

当前更像是：

- 同一个任务域
- 同一个 SEO 内容房间
- 同一条 article 主链的成熟化升级

因此，第一阶段不建议新开房间。

建议：

`先在 seo_engine_room 内部升级 path / 行技 / 胞式`

而不是：

`新开一个 evidence room 或 rich-content room`

### 3.2 这不是简单加两个 node

表面上看，需求像是：

- 加一个数据节点
- 加一个图片节点

但本质上是：

`把文章产物从“文本输出”升级成“论证 + 表达 + 包装”的内容包`

因此应优先定义：

- 哪种胞式需要新增
- 行技如何演化
- task contract 如何变化
- quality gate 如何升级

再落到具体 node。

---

## 4. Scope

本方案覆盖：

1. `seo_engine_room` 的产品升级方向
2. 胞式与行技如何演化
3. `article_path` 如何改造
4. task flow / task contract 如何变化
5. 哪些变化属于定义资产升级，哪些可能触发系统改动

本方案不覆盖：

- 立即实现图片生成或素材管理系统
- CMS 发布能力
- 新房间拆分
- 最终 UI/编辑器设计

---

## 5. Core Product Decision

### 5.1 先房间内处理，不新开房间

第一阶段保持：

- `room_definition_id`: `room-seo-engine-v1` 的后续版本
- `room_key`: `seo_engine_room`

升级对象是：

- `article_path`
- `seo_production_line`
- 文章生产胞式
- quality gates

不建议第一阶段直接拆新房间。

### 5.2 先升级胞式与行技，再落 node

这次升级优先级应为：

1. 胞式升级
2. 行技升级
3. node/contract 升级
4. quality gate 升级

不要直接从“加两个节点”开始。

### 5.3 优先定义产物质量目标

本次升级的目标不是“步骤变多”，而是：

- 可信度更高
- 信息密度更高
- 页面更适合扫描阅读
- 更接近真实可发布 SEO 内容

---

## 6. Cell Pattern Evolution

当前文章胞式可概括为：

`研究 -> 写作 -> 优化 -> 交付`

建议升级为三段胞式结构：

### 6.1 论点胞式

目标：

- 文章到底要表达什么
- 各段论点是什么
- 哪些段落是核心论证段

主要中间资产：

- `claim_map`
- `outline_with_claims`

### 6.2 证据胞式

目标：

- 为关键论点补充数据、事实、引用、年份、来源

主要中间资产：

- `evidence_pack`
- `citation_map`
- `claims_to_support`

### 6.3 表达胞式

目标：

- 提升页面表达，不让文章只剩大段文字

主要中间资产：

- `visual_plan`
- `table_or_chart_suggestions`
- `image_slots`
- `caption_plan`
- `alt_text_plan`

---

## 7. XingJi Evolution

当前主行技 `seo_production_line` 更接近：

`text-first production line`

建议升级为：

`evidence-backed + presentation-aware content line`

也就是从：

`关键词 -> 写作 -> 优化 -> 交付`

演化为：

`关键词 -> 证据组织 -> 写作 -> 表达增强 -> 优化 -> 交付`

### 7.1 推荐新增节点

#### data_evidence_node

职责：

- 识别文章中需要被支撑的关键论点
- 为论点生成结构化证据包
- 输出给 writer / optimizer 使用

输出示例：

- `claims_to_support`
- `evidence_pack`
- `citation_map`

#### visual_enrichment_node

职责：

- 生成文章中的视觉插入建议
- 生成图表/图片/信息框/对比表的使用计划
- 为编辑或后续系统提供 caption / alt text / placement hint

输出示例：

- `visual_plan`
- `image_slots`
- `table_or_chart_suggestions`
- `caption_plan`

---

## 8. Path Evolution

### 8.1 Current article path

当前可理解为：

1. `keyword_research`
2. `article_write`
3. `content_optimize`
4. `deliver`

### 8.2 Target article path

建议演化成：

1. `keyword_research`
2. `data_evidence`
3. `article_write`
4. `visual_enrichment`
5. `content_optimize`
6. `deliver`

### 8.3 Rollout strategy

建议分阶段演化：

#### Phase 1

先插入：

- `data_evidence`

形成：

`research -> evidence -> write -> optimize -> deliver`

先解决“缺乏证据”问题。

#### Phase 2

再插入：

- `visual_enrichment`

形成完整目标链。

#### Phase 3

根据任务复杂度引入条件化执行：

- 普通短文：可跳过 `visual_enrichment`
- 数据型长文：强制 `data_evidence`
- 支柱页/专题页：强制 `data_evidence + visual_enrichment`

---

## 9. Task Flow Evolution

### 9.1 Current flow

当前 task 更像：

`写出一篇文章`

### 9.2 Target flow

升级后 task 更像：

`生成一个具备论证、证据与表达增强的内容包`

### 9.3 New task flow

1. `keyword_research`
   生成主题、关键词、内容方向

2. `data_evidence`
   为关键论点准备证据资产

3. `article_write`
   写作时消费 `evidence_pack`

4. `visual_enrichment`
   根据文章结构生成视觉增强计划

5. `content_optimize`
   检查结构、表达、SEO 完整度

6. `deliver`
   输出最终内容包

---

## 10. Task Contract Evolution

要支持上述升级，task contract 建议新增字段：

- `claims_to_support`
- `evidence_requirements`
- `citation_policy`
- `visual_density_target`
- `presentation_goal`

新增中间资产建议包括：

- `evidence_pack`
- `citation_map`
- `visual_plan`
- `image_slots`
- `table_or_chart_suggestions`

最终输出不应只是一篇文字，而应是：

- `article_body`
- `evidence_pack`
- `citation_map`
- `visual_plan`
- `seo_meta`
- `delivery_package`

---

## 11. Quality Gate Evolution

当前质量门应升级为额外覆盖：

1. `evidence coverage`
关键论点是否被支撑

2. `citation quality`
数据是否带来源、年份、引用信息

3. `presentation richness`
是否具备合理的视觉增强计划

4. `anti-dryness`
是否存在明显的长段纯文字墙、缺少结构化表达

---

## 12. Does This Require System Changes?

### 12.1 Most likely: definition asset changes first

第一阶段优先通过定义资产升级完成：

- node template
- workflow template
- room definition
- quality gates
- xingji spec

也就是说，优先考虑：

`发布新的 room / workflow / node 版本`

而不是先改底层核心系统。

### 12.2 System change triggers

只有在以下情况出现时，才需要改系统能力：

1. 新 node 语义当前 contract 表达不了
2. 新 quality gate 类型现有 evaluator 不支持
3. 需要新的 artifact/context 传递机制
4. 需要新的 xingji runtime 行为

当前产品判断：

第一阶段更像定义资产演化，不一定先触发系统重构。

---

## 13. MVP

建议 MVP 只做：

1. 在 `article_path` 中新增 `data_evidence_node`
2. 调整 `article_write` 让其消费 `evidence_pack`
3. 增加 evidence 相关 quality gates

然后再做第二阶段：

4. 新增 `visual_enrichment_node`
5. 增加 presentation 相关 quality gates

---

## 14. Definition of Done

满足以下条件视为该产品方案进入可开发状态：

1. 明确“先房间内升级，不拆新房间”
2. 明确新增胞式类型与行技升级方向
3. 明确 `article_path` 的目标形态
4. 明确 task contract 的新增字段
5. 明确哪些是资产层改动，哪些可能触发系统改动

---

## 15. Next Step

~~下一步建议不是直接改系统代码，而是先继续出一份更具体的执行设计：~~

已完成：`SEO-ARTICLE-PATH-V2.md`（v0.2）

该文档包含：

- 新旧 path 对照（4 步 → 5 步）
- `node-data-evidence` + `node-article-write-v2` 的完整 schema
- 10 个新资产的版本升级计划
- 通过 `room-evolve` 生成 micro-release 的执行序列
- MVP 验收标准

当前进度：按 PATH-V2 开始实施。
