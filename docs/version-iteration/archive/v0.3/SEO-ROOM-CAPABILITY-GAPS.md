# SEO-ROOM-CAPABILITY-GAPS

Version: `v0.1`
Date: `2026-03-17`
Status: `Draft`
Owner: `Matrix post-v1`

---

## 1. Purpose

这份文档按当前产品需求重整 `seo_engine_room` 的能力现状与缺口。

核心问题：

- 当前房间已经具备哪些可运行能力
- 哪些器官钉已经能加载技能，但还不够专业化
- 从专业 SEO 角度，还缺哪些关键能力
- 接下来应优先补哪几层，而不是继续横向铺功能

---

## 2. Product Judgment

当前的 `seo_engine_room` 已经不是空房间。

它已经具备：

- 一个可部署的 Room 样本
- 一批已编译的 cells / nodes / workflows
- 一批已绑定到 cell 的 skill refs

但它仍然更接近：

`可运行的 SEO 内容生产 MVP`

而不是：

`完整的 SEO 专家房间`

因此当前产品重点不应是“再多接几个器官钉”，而应是：

1. 提升文章产物质量
2. 补齐内容生产闭环
3. 让技能边界更专业化

---

## 3. Current State

### 3.1 当前已有真实房间样本

当前仓库中已有一套可部署房间样本：

- `room_key`: `seo_engine_room`
- `room_definition_id`: `room-seo-engine-v1`

参考：

- [room-seo-engine-v1.yaml](/Users/trine/windborneos/Matrix/build/seo_engine/room/room-seo-engine-v1.yaml)
- [manifest.yaml](/Users/trine/windborneos/Matrix/build/seo_engine/manifest.yaml)

### 3.2 当前主路径

当前房间主路径仍以内容生产为核心：

- `article_path`
- `programmatic_path`
- `audit_path`

这说明当前房间的核心价值主要还是：

- SEO 文章生产
- Programmatic 内容生成
- 基础审计

### 3.3 当前主干器官钉

当前已经进入房间主干或 phase_1 的器官钉主要包括：

- `seo_keyword_researcher`
- `seo_article_writer`
- `seo_programmatic_generator`
- `seo_competitor_analyzer`
- `seo_site_auditor`

扩展层还包括：

- `ext_content_optimizer`
- `ext_competitor_analysis`
- `ext_internal_linking`
- `ext_schema_markup`
- `ext_technical_audit`

参考：

- [SEO-ENGINE-INVENTORY.yaml](/Users/trine/windborneos/Matrix/docs/version-iteration/archive/v0.3/supporting/SEO-ENGINE-INVENTORY.yaml)

---

## 4. What Is Already Usable

### 4.1 房间是可部署的

当前 `seo_engine_room` 已经具备：

- bundle
- room definition
- cells
- nodes
- workflows

因此从系统层看，它已经是：

`可部署房间`

不是纯设计稿。

### 4.2 主批器官钉已经可以加载技能

当前主批 cells 已经不是空壳。

例如：

- [cell-seo-article-writer.yaml](/Users/trine/windborneos/Matrix/build/seo_engine/cells/cell-seo-article-writer.yaml)
- [cell-seo-keyword-researcher.yaml](/Users/trine/windborneos/Matrix/build/seo_engine/cells/cell-seo-keyword-researcher.yaml)

这些 cell 已经带有非空 `skill_refs`，说明：

- 当前主批器官钉技能已能加载
- 房间不是靠裸 cell 在运行

### 4.3 当前已具备的 MVP 能力

从需求角度看，当前已具备：

- 关键词研究
- 单篇文章写作
- Programmatic 内容生成
- 竞品分析
- 基础站点审计
- 内容优化
- 内链建议
- schema 增强

这足以支撑：

- 基础 SEO 内容生产
- 基础 SEO 审计
- 一部分内容增强

---

## 5. What Is Loadable But Not Yet Professional Enough

当前最大问题不是“不能加载”，而是：

`有些能力已经能加载，但技能边界还不够专业。`

### 5.1 扩展能力仍偏泛化复用

当前部分 extension cell 仍明显依赖较泛化的 `seo_production_line` 技能集合，而不是更专门的家族技能。

这会带来：

- cell 能运行
- 但岗位边界不够清晰
- 输出更像通用补丁，而不是专业器官钉

### 5.2 文章主链仍偏“纯文本生产”

虽然已有：

- `keyword research`
- `article writing`
- `content optimize`

但当前主链仍然偏：

`文本生成链`

而不是：

`论证型内容链`

也不是：

`表达增强型内容链`

### 5.3 交付更像生产前半段

当前房间最强的是“生成内容”。

但从专业 SEO 团队视角，完整链还应包含：

- 发布
- 刷新
- 追踪
- 回收优化

这部分目前还不够。

---

## 6. What Is Clearly Missing

按当前真实需求，最缺的不是更多 path，而是以下 6 层能力。

### 6.1 内容策略层

缺少：

- `seo_content_strategist`

问题：

- 房间更擅长“写一篇”
- 还不够擅长“设计一组内容”

影响：

- topic cluster 弱
- pillar/support 结构弱
- editorial plan 弱

### 6.2 受众与意图层

缺少：

- `seo_audience_researcher`

问题：

- 关键词研究有了
- 但“给谁写、为什么搜、处于什么阶段”还不够强

影响：

- 内容可能关键词对，但受众不准

### 6.3 数据佐证与证据层

这是当前最直接的缺口。

当前缺少：

- `claim -> evidence -> citation` 的明确链路

问题：

- 文章有观点
- 但缺数字、年份、来源、可信引用

影响：

- 内容看上去空
- 论证弱
- E-E-A-T 表现弱

### 6.4 表达增强层

当前缺少：

- 图片插入规划
- 图表/表格建议
- 信息框/对比块建议

问题：

- 文章视觉上偏干
- 页面扫描体验差

影响：

- 可读性不足
- 页面质感不足

### 6.5 运营闭环层

当前缺少：

- `seo_content_refresher`
- `seo_performance_tracker`

问题：

- 房间更像一次性生产
- 还不是持续 SEO 运营系统

影响：

- 不能形成更新与追踪闭环

### 6.6 发布与专项层

当前缺少或未进入主房间：

- `seo_cms_publisher`
- `seo_link_builder`
- `seo_multilingual`
- `seo_local_optimizer`
- `seo_video_optimizer`

问题：

- 房间还不是完整站点运营房间
- 更接近内容生产中心

---

## 7. Capability Classification By Need

### 7.1 已具备

- keyword research
- article writing
- programmatic generation
- competitor analysis
- site audit
- content optimization
- internal linking enhancement
- schema enhancement

### 7.2 已能加载但不够专

- 一部分 extension 能力
- 一部分 delivery/optimizer 相关能力
- 复用 `seo_production_line` 技能集合的 cell

### 7.3 明显缺失

- content strategy
- audience research
- data evidence
- visual enrichment
- content refresh
- performance tracking
- CMS publishing
- external link building
- multilingual/local/video specialization

---

## 8. Priority Reordering

按当前需求，不建议继续横向铺更多房间能力。

建议按下面顺序补：

### P0 文章质量升级

必须优先补：

1. `data_evidence_node`
2. `visual_enrichment_node`

原因：

- 这是当前用户最直接感知的问题
- 能最快提升文章可信度与可读性

### P1 上游专业化

优先补：

1. `seo_content_strategist`
2. `seo_audience_researcher`

原因：

- 没有这两层，文章虽能写，但难以形成真正专业内容系统

### P2 运营闭环

再补：

1. `seo_content_refresher`
2. `seo_performance_tracker`

原因：

- 这两层决定房间是否从“生产工具”升级为“运营系统”

### P3 扩展与专项

最后扩：

- `seo_cms_publisher`
- `seo_link_builder`
- `seo_multilingual`
- `seo_local_optimizer`
- `seo_video_optimizer`

---

## 9. Product Decision

当前产品决策应当明确为：

1. 不新开房间
2. 先升级 `seo_engine_room`
3. 先补文章质量层，而不是继续堆横向 SEO 功能
4. 先让主批器官钉“更专业”，再让更多器官钉进入房间

一句话：

`当前不是“缺更多器官钉”，而是“现有房间还缺证据层、表达层、策略层和运营闭环层”。`

---

## 10. Next Step

~~下一步建议直接进入 SEO-ARTICLE-PATH-V2~~

已完成：`SEO-ARTICLE-PATH-V2.md`（v0.2），定义了：

- `article_path` 新旧对照（4 步 → 5 步）
- `data_evidence_node` 输入输出 schema
- quality gates 升级（Phase 1: output_shape；Phase 2: cross-artifact semantic）

未覆盖（Phase 2）：

- `visual_enrichment_node` 输入输出
- task contract 新增字段（`evidence_requirements` / `citation_policy`）

当前进度：按 PATH-V2 Phase 1 实施。
