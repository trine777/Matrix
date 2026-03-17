# SEO Engine -> Matrix 瓣式 Room 映射草案

> 目标：把 `/Users/trine/风隐元枢/灵钉冶坊/成品库/seo_engine` 这批器官钉/行技，映射成一个“瓣式 Room 承载行技”的 Matrix 体系。
> 范围：先做 MVP，不一次吞掉全部 SEO 家族。

文档管理：

- 分层与编排设计以本文为主
- 家族分层清单以 `docs/version-iteration/archive/v0.3/supporting/SEO-ENGINE-INVENTORY.yaml` 为主
- RoomDefinition 草案以 `docs/version-iteration/archive/v0.3/supporting/seo_engine_room_definition.draft.yaml` 为主
- 后续新增家族时，先更新 inventory，再更新本文

---

## 1. 结论

`seo_engine` 可以装载进 Matrix，但不该把 `seo_production_line` 直接当成 Room。

更合理的映射是：

- `Room` = SEO 任务域的瓣式容器
- `XingJi` = 房间内编排行技
- `Cell / Node / Workflow` = 行技调用的能力与路径骨架

所以首版建议是：

- 一个主 Room：`seo_engine_room`
- 一个首版主行技：`seo_production_line`
- 三条首批 path：`article_path / programmatic_path / audit_path`
- 若干首批能力：关键词研究、文章写作、竞品分析、内容优化、技术审计

---

## 2. 正确分层

### 2.1 seo_engine 内部层级

当前目录更接近下面这套结构：

- `瓣/任务域`
  - SEO 内容生产与审计
- `行技`
  - `seo_production_line`
- `器官钉家族`
  - `seo_keyword_researcher`
  - `seo_article_writer`
  - `seo_competitor_analyzer`
  - `seo_site_auditor`
  - `seo_programmatic_generator`
  - 等等
- `行械钉`
  - 各家族 `lineage.yaml` 里的更细步骤

### 2.2 Matrix 对应层级

| seo_engine 概念 | Matrix 概念 | 说明 |
|---|---|---|
| SEO 任务域 / 瓣 | `RoomDefinition` | 顶层容器 |
| `seo_production_line` | `xingji_specs` | 房间内主行技 |
| 单个器官钉家族 | `CellSpec` 来源 | 可复用能力单元 |
| 行械钉步骤 | `NodeTemplate` / cell 内部逻辑来源 | 视粒度决定是否展开 |
| `extension_registry.yaml` | `dispatch_rules` + extension 挂载规则 | 路由来源 |
| `quality_check.py` | `quality_gates` | 质量门来源 |
| `versions/` | metadata / version info | 暂不做运行态热更新 |

一句话：

`Room 不是行技本身，Room 是装行技的瓣式容器。`

---

## 3. 首版 Room 方案

### 3.1 Room 标识

```yaml
room_definition_id: room-seo-engine-v1
room_key: seo_engine_room
version: v1
status: stable
accepted_task_types:
  - seo_content
  - seo_programmatic
  - seo_audit
  - seo_refresh
```

### 3.2 Room 职责

- 统一承接 SEO 内容生产类任务
- 在房间内根据意图选择 path
- 在 path 内装载合适的行技与能力
- 输出可审核、可恢复、可交付的 SEO 产物

### 3.3 Room 内首版行技

```yaml
xingji_specs:
  primary:
    - seo_production_line
```

首版只正式装一个主行技：

- `seo_production_line`

它负责：

- 意图识别
- 主干编排
- extension 挂载
- 最终交付组装

### 3.4 首版先不纳入

- `seo_cms_publisher`
- `seo_multilingual`
- `seo_local_optimizer`
- `seo_video_optimizer`
- `seo_performance_tracker`

这些建议放到第二批 path 或 extension。

---

## 4. 源材料判断

当前目录里的材料可以分成三类：

1. `主行技来源`
- `seo_production_line`

2. `器官钉家族来源`
- `seo_keyword_researcher`
- `seo_article_writer`
- `seo_content_strategist`
- `seo_competitor_analyzer`
- `seo_programmatic_generator`
- `seo_site_auditor`
- `seo_audience_researcher`
- `seo_trend_scout`
- 以及其他 SEO 子家族

3. `运行辅助来源`
- `quality_check.py`
- `run_verification.py`
- `extension_registry.yaml`

这些材料和 Matrix 的关系不是 1:1，而是：

- `lineage.yaml` = 流程与结构来源
- `family_map.yaml` = 能力、职责、版本和关系来源
- `quality_check.py` = 质量门来源
- `extension_registry.yaml` = 路由与挂载规则来源

---

## 5. 首版 Path 设计

### 5.1 `article_path`

用途：

- 单篇 SEO 文章生产
- 可带竞品分析、内容优化、内链、Schema 扩展

主干：

1. `keyword_research`
2. `article_write`
3. `article_optimize`
4. `deliver`

### 5.2 `programmatic_path`

用途：

- 批量页面/模板化 SEO 内容生成

主干：

1. `keyword_research`
2. `programmatic_generate`
3. `deliver`

### 5.3 `audit_path`

用途：

- SEO 审计 / 技术检查 / 内容缺口识别

主干：

1. `site_audit`
2. `competitor_analysis`
3. `deliver_audit`

---

## 6. 首版 Cell / Node 映射

### 6.1 Cells

| Cell ID | 来源家族 | 说明 |
|---|---|---|
| `cell-seo-keyword-researcher` | `seo_keyword_researcher` | 关键词研究 |
| `cell-seo-article-writer` | `seo_article_writer` | 单篇文章写作 |
| `cell-seo-programmatic-generator` | `seo_programmatic_generator` | 批量内容 |
| `cell-seo-competitor-analyzer` | `seo_competitor_analyzer` | 竞品分析 |
| `cell-seo-site-auditor` | `seo_site_auditor` | 站点审计 |
| `cell-seo-content-optimizer` | `ext_content_optimizer` | 写后优化 |
| `cell-seo-internal-linking` | `ext_internal_linking` | 内链增强 |
| `cell-seo-schema-markup` | `ext_schema_markup` | Schema 生成 |
| `cell-seo-delivery` | `seo_production_line` | 统一交付组装 |

### 6.2 Nodes

| Node ID | 类型 | Main Cell | 说明 |
|---|---|---|---|
| `node-keyword-research` | production | `cell-seo-keyword-researcher` | 生成关键词与写作输入 |
| `node-article-write` | production | `cell-seo-article-writer` | 生成 SEO 文章 |
| `node-programmatic-generate` | production | `cell-seo-programmatic-generator` | 批量生成 |
| `node-competitor-analysis` | production | `cell-seo-competitor-analyzer` | 竞品 SERP 分析 |
| `node-site-audit` | production | `cell-seo-site-auditor` | 技术审计 |
| `node-content-optimize` | production | `cell-seo-content-optimizer` | E-E-A-T / GEO 优化 |
| `node-internal-linking` | production | `cell-seo-internal-linking` | 内链注入 |
| `node-schema-markup` | production | `cell-seo-schema-markup` | 结构化数据 |
| `node-deliver` | validation/finalize | `cell-seo-delivery` | 统一交付 |

---

## 7. 首版 Workflow 模板

### 7.1 `wf-seo-article`

```yaml
steps:
  - node: node-keyword-research
  - node: node-article-write
  - node: node-content-optimize
  - node: node-deliver
```

### 7.2 `wf-seo-programmatic`

```yaml
steps:
  - node: node-keyword-research
  - node: node-programmatic-generate
  - node: node-deliver
```

### 7.3 `wf-seo-audit`

```yaml
steps:
  - node: node-site-audit
  - node: node-competitor-analysis
  - node: node-deliver
```

---

## 8. 路由与行技装载

### 8.1 Room `dispatch_rules`

来源：

- `seo_production_line/extension_registry.yaml`
- `seo_production_line/family_map.yaml`

首版先做成规则表：

```yaml
dispatch_rules:
  - task_type: seo_content
    intents: [article, longform, blog, guide]
    candidate_paths: [article_path]

  - task_type: seo_programmatic
    intents: [batch, scale, long_tail, programmatic]
    candidate_paths: [programmatic_path]

  - task_type: seo_audit
    intents: [audit, technical, content_gap, competitor]
    candidate_paths: [audit_path]

  - task_type: seo_refresh
    intents: [refresh, update, improve]
    candidate_paths: [article_path, audit_path]
```

### 8.2 行技装载规则

首版先固定：

- `seo_engine_room` 的主行技 = `seo_production_line`

后续再扩展为：

- Room 先选 `path`
- 再由 `entry_xingji` 在该 path 下选 `xingji`

所以首版不是：

- 多行技竞争路由

而是：

- 单主行技 + extension 挂载

### 8.3 extension 挂载规则

从 `extension_registry.yaml` 提炼：

```yaml
extensions:
  - id: ext_competitor_analysis
    mount_point: post_research
    trigger_intents: [competitive, content_gap]

  - id: ext_content_optimizer
    mount_point: post_write
    trigger_intents: [quality, eeat, rewrite]

  - id: ext_geo_optimizer
    mount_point: post_write
    trigger_intents: [geo, ai_visibility]

  - id: ext_internal_linking
    mount_point: post_write
    trigger_intents: [linking, site_structure]

  - id: ext_schema_markup
    mount_point: post_write
    trigger_intents: [schema, rich_snippet, faq]

  - id: ext_technical_audit
    mount_point: pre_deliver
    trigger_intents: [audit, site_health]
```

### 8.4 首版路由策略

第一版不做复杂模型路由，只做：

1. `dispatch_rules` 生成 path candidates
2. `path_hint` 做偏好
3. `intent_hint` 命中 extension triggers
4. `entry_xingji` 先做规则评分器
5. 不允许发明新 path / 新行技

---

## 9. 输入输出 Schema 草案

### 9.1 输入 Schema

```yaml
input_schema:
  type: object
  required:
    - topic
    - target_site
    - task_type
  properties:
    topic: string
    task_type: string
    target_site: string
    audience: object
    locale: string
    intent_hint: string
    path_hint: string
    brand_constraints: object
    source_context: object
```

### 9.2 输出 Schema

```yaml
output_schema:
  type: object
  properties:
    primary_output:
      type: object
    optimization_appendix:
      type: object
    schema_markup:
      type: object
    audit_report:
      type: object
    publish_package:
      type: object
```

---

## 10. Quality Gates 草案

来源：

- 各家族的 `quality_check.py`

首版统一抽象成：

| Gate ID | 适用节点 | 规则 |
|---|---|---|
| `gate-required-fields` | 全部 | 必填字段完整 |
| `gate-seo-article-quality` | `node-article-write` | 标题、结构、关键词覆盖、可读性 |
| `gate-keyword-output-shape` | `node-keyword-research` | clusters / intent / difficulty 等字段完整 |
| `gate-audit-report-shape` | `node-site-audit` | 维度齐全、风险等级齐全 |
| `gate-delivery-package` | `node-deliver` | 主输出与附加输出可消费 |

首版先不要直接执行外部 Python 文件，而是：

- 先把规则翻译成 Matrix gate 配置
- 复杂检查再作为后续 external validator

---

## 11. Memory Slots 草案

```yaml
memory_slots:
  - keyword_memory
  - audience_memory
  - site_context
  - brand_glossary
  - editorial_policy
  - seo_feedback_history
```

---

## 12. 能力边界

### 首版支持

- 单篇 SEO 内容生产
- 批量页面生成
- 基础竞品分析
- 基础内容优化
- 基础技术审计

### 第二批再做

- CMS 发布
- 多语言 SEO
- 本地 SEO
- 视频 SEO
- 效果追踪闭环
- 内容刷新闭环

---

## 13. 验证方案

### 13.1 结构验证

在编译成 Matrix 资产前验证：

1. `seo_production_line` 引用的器官钉家族都存在
2. `extension_registry` 里的 `mount_point` 都合法
3. 各能力输入输出接口能串起来
4. `quality_check.py` 可被提炼成 gate

### 13.2 注册验证

注册到 Matrix 时验证：

1. `RoomDefinition` 字段完整
2. `xingji_specs` 合法
3. `workflow_paths` 合法
4. `capability_bindings` 可解析
5. `dispatch_rules` 不引用未定义 path
6. `quality_gates` 可被 engine 消费

### 13.3 运行验证

至少跑三类任务：

1. 单篇 SEO 文章
2. 带竞品扩展的文章任务
3. 驳回后重进房间再执行

目标不是只验证“能注册”，而是验证：

- Room 能承接任务
- 行技能正确装载能力
- path 和 extension 审计可追溯
- review / retry / resume 链不被破坏

---

## 14. 落地任务清单

### Phase A: 编译准备

1. 清理 `seo_engine` 目录中的非结构文件（如 `.DS_Store`）
2. 为每个家族建立统一抽取器：`family_map / lineage / quality_check`
3. 产出一份 `seo_engine_inventory.yaml`

### Phase B: Matrix 资产映射

4. 把 `seo_keyword_researcher` 编译为 `CellSpec`
5. 把 `seo_article_writer` 编译为 `CellSpec`
6. 把 `seo_programmatic_generator` 编译为 `CellSpec`
7. 把 `seo_competitor_analyzer` / `seo_site_auditor` 编译为 `CellSpec`
8. 生成首版 `NodeTemplate`
9. 生成首版 `WorkflowTemplate`

### Phase C: Room 编译

10. 以 `seo_engine_room` 生成 `RoomDefinition`
11. 把 `seo_production_line` 编进 `xingji_specs`
12. 从 `extension_registry.yaml` 生成 `dispatch_rules`
13. 生成 `memory_slots / quality_gates / output_schema`
14. 生成 `path_resolution` 审计字段模板

### Phase D: 注册与验证

15. 按顺序注册 `Skill / Cell / Node / Workflow / Room`
16. 跑 `article_path` 的 dry-run
17. 跑 `programmatic_path` 的 dry-run
18. 跑 `audit_path` 的 dry-run

### Phase E: 路由与 agent

19. 实现 `dispatch_rules + entry_xingji` 首版规则评分
20. 为 `Writer Agent` 准备 `SeatProfile / PersonaConfig`
21. 用一个真实 SEO 任务跑通 end-to-end

---

## 15. 推荐实施顺序

最小可行顺序：

1. `seo_keyword_researcher`
2. `seo_article_writer`
3. `seo_engine_room`
4. `seo_production_line`
5. `ext_content_optimizer`
6. `ext_competitor_analysis`

这样你最快能得到一个真正可执行的 SEO 瓣式 Room MVP。

---

## 16. 最终判断

`seo_engine` 不是一个直接可注册的 Room 成品，但它是一个非常好的“瓣式 Room + 行技”源材料库。`

最合适的定位是：

- `seo_engine_room` = 瓣式 Room
- `seo_production_line` = Room 内主行技
- 其它 `seo_*` 家族 = Room 内能力模块
- `extension_registry` = 房间内意图路由规则来源

首版目标不应是“完整 SEO 超房间”，而应是：

`先做一个能稳定处理单篇 SEO 内容任务的瓣式 Room，再逐步扩成 SEO Engine。`
