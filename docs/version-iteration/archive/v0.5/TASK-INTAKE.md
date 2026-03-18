# 任务发起机制（Task Intake）

Version: `v0.8`
Date: `2026-03-18`
Status: `Implemented — validated with local + remote room execution`
Owner: `Matrix post-v1`
Origin: `docs/issues/003-task-creation-standardization.md`

---

## 0. 问题

Matrix 管了 create-task 之后的全部治理，但 create-task 之前是空白。

- task-seo-001：input_payload 缺项目信息 → 73 分
- task-seo-002：手动摘抄设计文档塞 payload → 89 分，不可复现

**任务质量的上限由 input_payload 决定，但 payload 组装完全靠人肉。**

---

## 1. 最小闭环：3 个功能

```
Task Template → Context Assembly → Preview + Create
  定义字段         组装 payload       确认并提交
```

---

## 2. 架构分层

Intake 分成"平台统一外壳"和"房间自定义内容"两层：

```
┌─────────────────────────────────────────┐
│           Intake Core（平台层）           │
│                                           │
│  读模板 → 校验 request → 补 default       │
│  → resolve context refs → 读 attachments  │
│  → 生成 preview → create-task             │
│                                           │
│  不懂 SEO，不懂任何房间的业务逻辑          │
└───────────────────┬─────────────────────┘
                    │ 读取
        ┌───────────┼───────────────┐
        ▼           ▼               ▼
  Task Template   Material      Payload
  (per task_type) Registry      Standard
```

| 层 | 职责 | 是否懂业务 |
|----|------|-----------|
| Intake Core | 流程机制：校验、组装、预览、提交 | 否 |
| Task Template | 定义 request_schema + context_requirements | 是（per task_type） |
| Material Registry | 解析 context ref → 物理位置 | 否 |

判断耦合的标准：
1. 这个字段是"用户意图"还是"当前实现细节"？意图留模板，细节下沉
2. 换一个 room version，模板要不要大改？room_selector 不变 = 健康
3. Intake Core 需不需要写 `if task_type == xxx`？不需要 = 健康

---

## 3. Payload 标准（平台统一外壳）

所有房间、所有 task_type 共用同一个外层结构：

```json
{
  "meta": {
    "task_type": "seo_content",
    "template_version": "v1",
    "payload_standard_version": "v1",
    "room_selector": { "strategy": "room_key", "value": "seo_engine_room" },
    "resolved_room_definition_id": "room-seo-engine-v1",
    "provenance": {
      "template_ref": "sources/seo_engine/task_templates/seo_content.yaml",
      "template_checksum": "sha256:...",
      "resolved_contexts": {
        "project_context": {
          "source_type": "file",
          "source_path": "sources/seo_engine/materials/project.yaml",
          "checksum": "sha256:...",
          "inject": "fields",
          "fields_used": ["product_name", "positioning", "architecture_summary", "target_users"]
        }
      },
      "resolved_at": "2026-03-18T12:00:00+08:00"
    }
  },
  "request": {
    "topic": "Matrix TaskContract 机制详解",
    "language": "zh-CN",
    "tone": "technical-authoritative",
    "target_audience": "AI 基础设施工程师、平台工程师",
    "word_count_target": 2500,
    "keywords": [],
    "extra_instructions": "重点解释 Agent 为什么只看 TaskContract"
  },
  "system_context": {
    "project_context": { "product_name": "Matrix", "...": "..." },
    "brand_constraints": { "terminology": "...", "...": "..." }
  },
  "attachments": [
    {
      "name": "competitor-notes.md",
      "content_type": "text/markdown",
      "size_bytes": 3200,
      "checksum": "sha256:...",
      "content": "...",
      "truncated": false
    }
  ]
}
```

| 块 | 含义 | 谁填 |
|----|------|------|
| meta | 治理信息：task_type、模板版本、room_selector + resolved ID | 系统 |
| request | 发起人的显式意图 | 发起人 |
| system_context | 系统补充的知识上下文 | 系统（从 registry resolve） |
| attachments | 发起人附加的外部材料 | 发起人 |

不同房间只是 request 的 schema 不同，外壳不变。

### Phase 1 输出策略：flatten to room-native

四层外壳是 Intake **内部**的组装模型。Phase 1 输出时 flatten 为当前 room 可接受的扁平 `input_payload`：

```json
{
  "task_type": "seo_content",
  "topic": "Matrix TaskContract 机制详解",
  "target_site": "windborneos.com",
  "locale": "zh-CN",
  "audience": { "primary": "AI 基础设施工程师、平台工程师" },
  "intent_hint": "article",
  "brand_constraints": { "...": "..." },
  "source_context": { "...": "..." },
  "_intake_meta": {
    "template_version": "v1",
    "payload_standard_version": "v1",
    "room_selector": { "strategy": "room_key", "value": "seo_engine_room" },
    "provenance": { "...": "..." }
  }
}
```

规则：
- request 字段 → 扁平顶层（对齐 `room-seo-engine-v1.yaml` 的 `input_schema`）
- system_context → 注入 `brand_constraints` / `source_context`（room 已有的字段）
- attachments → 注入 `source_context.attachments`
- meta + provenance → `_intake_meta`（下划线前缀，room 不校验，但保留追踪）

Phase 1 不改 room input_schema，不引入 room adapter。四层外壳作为 Intake 的内部标准保留，后续 room input_schema 演进时再统一。

---

## 4. Task Template

### F1: 模板定义

```yaml
# sources/seo_engine/task_templates/seo_content.yaml

task_type: seo_content
template_version: v1

room_selector:
  strategy: room_key
  value: seo_engine_room

request_schema:
  topic:
    type: string
    required: true
    description: "文章主题"

  target_site:
    type: string
    required: false
    default: "windborneos.com"
    description: "目标站点，用于 SEO metadata"

  language:
    type: string
    required: false
    default: "zh-CN"

  tone:
    type: string
    required: false
    default: "technical-authoritative"

  target_audience:
    type: string
    required: false
    default: "AI 基础设施工程师、平台工程师"

  word_count_target:
    type: integer
    required: false
    default: 2500

  keywords:
    type: string[]
    required: false
    default: []

  extra_instructions:
    type: string
    required: false
    description: "补充要求，不覆盖模板默认约束、房间流程和验收逻辑"

context_requirements:
  project_context:
    ref: project_context
    required: true
    inject: fields                    # full | fields
    fields: [product_name, positioning, architecture_summary, target_users]

  brand_constraints:
    ref: brand_constraints
    required: false
    inject: full

attachment_policy:
  enabled: true
  allowed_types: [md, txt, yaml, json, pdf]
  inject_mode: structured_array
  max_inline_bytes: 50000   # 超限文件只注 metadata + excerpt + checksum
```

模板回答三个问题：
1. 发起人的请求长什么样（request_schema）
2. 系统要补什么上下文（context_requirements，用 ref 不用路径）
3. 由哪个房间承接（room_selector，绑稳定键，runtime 解析当前生效版本）

---

## 5. Material Registry

模板用 ref 引用上下文，registry 负责解析到物理位置。模板不知道文件在哪。

```yaml
# sources/seo_engine/materials/registry.yaml

project_context:
  type: file
  path: sources/seo_engine/materials/project.yaml

brand_constraints:
  type: file
  path: sources/seo_engine/materials/brand.yaml
```

以后可以替换 source 而不改模板：

```yaml
# 未来：从 DB 读取
project_context:
  type: api
  endpoint: /api/admin/materials/project_context

# 未来：多环境
brand_constraints:
  type: file
  path: sources/seo_engine/materials/brand.${ENV}.yaml
```

---

## 6. Context Assembly

### F2: 组装流程

```
1. 读 Task Template
2. 校验 request_schema：required 缺失 → 报错，optional 缺失 → 填 default
3. resolve context_requirements：
     ref → Material Registry → 读取内容
     inject=full → 全量注入 system_context
     inject=fields → 只取 fields 白名单字段注入
     required 读不到 → 报错
     非 required 读不到 → 跳过，警告
4. 读 attachments：
     ≤ max_inline_bytes → inline content，truncated=false
     > max_inline_bytes → excerpt + checksum，truncated=true
5. resolve room_selector → registry mapping 查找 room_definition_id（冻结）
6. 填充 meta + provenance（template checksum, context checksums, resolve 时间）
7. 输出完整 payload → 进入 preview
8. 用户确认后，沿用冻结的 resolve 结果提交
```

Intake Core 全程不需要知道 topic 是什么意思、project_context 里有什么内容。它只处理机制。

---

## 7. Preview + Create

### F3: 预览确认

```
═══════════════════════════════════════════
  任务预览 — seo_content (v1)
  承接房间: seo_engine_room → room-seo-engine-v1
═══════════════════════════════════════════

  ── request（发起人意图）──
  topic:            Matrix TaskContract 机制详解
  language:         zh-CN
  tone:             technical-authoritative
  target_audience:  AI 基础设施工程师、平台工程师
  word_count_target: 2500
  keywords:         (无)
  extra_instructions: 重点解释 Agent 为什么只看 TaskContract
                     ↑ 补充要求，不覆盖模板默认约束

  ── system_context（系统上下文）──
  project_context:   ✓ 已加载 (4 字段, inject=fields)
  brand_constraints: ✓ 已加载 (3 规则, 2 禁用词, inject=full)

  ── attachments ──
  (无)

═══════════════════════════════════════════
  确认发起？[Y/n]
```

预览解决 task-seo-001 的问题：发起人能看到 system_context 是否加载成功，一眼发现"项目信息缺失"。

**预览即承诺**：preview 阶段 resolve 的 room_definition_id 被冻结，确认后直接使用，不重新 resolve。防止 preview 和提交之间 room 版本漂移。

确认后：
1. 生成 task_id + idempotency_key
2. POST /api/admin/create-task（payload 整体作为 input_payload）
3. POST /api/admin/accept-task（用冻结的 resolved_room_definition_id）
4. 输出 task_id

---

## 8. 交付件

| ID | 交付件 | 说明 |
|----|--------|------|
| D1 | 任务模板 | `sources/seo_engine/task_templates/seo_content.yaml` |
| D2 | 素材文件 + registry | `sources/seo_engine/materials/{registry,project,brand}.yaml` |
| D3 | intake 脚本 | `scripts/task_intake.py`：Intake Core 实现 |
| D4 | 端到端验证 | 用脚本发起任务，产出质量 ≥ task-seo-002 |

---

## 9. 验收标准

| # | 条件 |
|---|------|
| A1 | request_schema 中 required 字段缺失 → 报错并提示具体字段 |
| A2 | context ref 通过 registry 正确 resolve 并注入 system_context |
| A3 | context ref required=true 但 resolve 失败 → 报错 |
| A4 | context ref required=false 但 resolve 失败 → 跳过，警告 |
| A5 | attachments 注入为 structured_array；小文件包含 content，超限文件包含 excerpt + checksum，均带 truncated 标记 |
| A6 | Intake 内部按四层组装；输出 flatten 为 room-native 扁平 payload + `_intake_meta` |
| A7 | 预览输出清晰区分发起人输入和系统上下文 |
| A8 | 确认后自动完成 create-task + accept-task，返回 task_id |

**业务效果目标**（不作为机制验收，单列）：

| # | 条件 |
|---|------|
| B1 | 端到端：脚本发起的任务，产出不低于 task-seo-002 基线 |
| B2 | 产出包含项目定位、使用品牌术语、不出现禁用词 |
| B3 | 结构完整、覆盖目标受众 |

---

## 10. 不在本次范围

| 功能 | 阶段 |
|------|------|
| 自然语言意图解析 | 后续 |
| 多 task_type 动态 UI / Web 表单 | 后续 |
| PDF / URL loader 扩展 | 后续（registry 已留扩展点） |
| Agent dispatch 指令生成 | 后续 |
| room_selector 多策略（latest_version / ab_test / pinned） | 后续（room_selector.strategy 已留扩展点） |
| Room Adapter（payload 形状映射） | Phase 2：room input_schema 演进为四层时引入 |
| 素材自动更新 | 后续 |
