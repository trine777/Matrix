# Task Intake 技术方案

Version: `v0.1`
Date: `2026-03-18`
Status: `Implemented`
Depends: `TASK-INTAKE.md v0.7`

---

## 0. 用户故事 — 完整 API 调用链

```
发起人执行：
  python scripts/task_intake.py --type seo_content --topic "Matrix四层架构详解"

Intake 内部链路：
  ① 读模板        sources/seo_engine/task_templates/seo_content.yaml
  ② 校验 request  topic=required → 有值 ✓ / 其余 optional → 填 default
  ③ 读 registry   sources/seo_engine/materials/registry.yaml
  ④ resolve ctx   ref:project_context → file:sources/.../project.yaml → 按 fields 白名单过滤
                   ref:brand_constraints → file:sources/.../brand.yaml → 全量注入
  ⑤ 读 attach     --attach 参数 → 读文件 → inline 或 truncate
  ⑥ resolve room  room_selector{strategy:room_key, value:seo_engine_room} → room-seo-engine-v1
  ⑦ 组装内部 4 层  meta / request / system_context / attachments
  ⑧ preview       终端输出，用户确认
  ⑨ flatten       4 层 → room-native 扁平 payload
  ⑩ create-task   POST /api/admin/create-task  ← 已有 ✓
  ⑪ accept-task   POST /api/admin/accept-task  ← 已有 ✓
  ⑫ 输出 task_id
```

### API 端点状态

| 步骤 | 端点/机制 | 状态 |
|------|-----------|------|
| ①-⑧ | 本地脚本 | **新增** |
| ⑨ | flatten 逻辑 | **新增** |
| ⑩ | POST /api/admin/create-task | 已有 ✓ |
| ⑪ | POST /api/admin/accept-task | 已有 ✓ |
| ⑥ | room_key → room_definition_id | Phase 1: registry mapping ✓ / Phase 2: API 查询 |

---

## 1. 文件布局

```
sources/
  seo_engine/
    task_templates/
      seo_content.yaml          ← D1: 模板定义
    materials/
      registry.yaml             ← D2: ref → 物理路径映射
      project.yaml              ← D2: 项目上下文
      brand.yaml                ← D2: 品牌约束
scripts/
  task_intake.py                ← D3: Intake Core
```

**为什么 sources/ 不用 build/**：
- `build/seo_engine/` 存放编译产物（skills/cells/nodes/workflows/room YAML，由 deploy pipeline 注册到 DB）
- `sources/` 存放人工维护的真相源（模板、素材），被 intake 脚本直接读取，不经过编译

---

## 2. 字段映射：4 层内部 → room-native 扁平

这是最关键的契约。room-seo-engine-v1 的 input_schema 定义了 room 能接受的字段。

### room input_schema（当前）

```yaml
required: [topic, target_site, task_type]
properties:
  topic:            string
  task_type:        string (enum)
  target_site:      string
  audience:         object
  locale:           string
  intent_hint:      string
  path_hint:        string
  priority_hint:    string
  brand_constraints: object
  source_context:   object
```

### 映射表

| room-native 字段 | 来源层 | 来源字段 | 转换 |
|-------------------|--------|----------|------|
| `topic` | request | `topic` | 直传 |
| `target_site` | request | `target_site` | 直传 |
| `task_type` | meta | `task_type` | 直传 |
| `locale` | request | `language` | 重命名 |
| `audience` | request | `target_audience` | `string → { "primary": string }` |
| `intent_hint` | — | 固定 `"article"` | 从 dispatch_rules 推断，Phase 1 硬编码 |
| `brand_constraints` | system_context | `brand_constraints` | 直传 |
| `source_context` | 混合 | 见下表 | 聚合 |
| `_intake_meta` | meta | provenance 等 | 追踪用，room 不校验 |

### source_context 聚合规则

```
source_context = {
  "project_context": system_context.project_context,   # fields 过滤后
  "tone":            request.tone,
  "word_count_target": request.word_count_target,
  "keywords":        request.keywords,
  "extra_instructions": request.extra_instructions,
  "attachments":     attachments[]                      # 如果有
}
```

**为什么 tone/word_count_target/keywords 放 source_context 而不是顶层**：
room input_schema 顶层没有这些字段。它们是 Agent 需要的执行参数，通过 source_context 透传。

### intent_hint 的 Phase 1 策略

当前写死 `"article"`。理由：
- seo_content task_type 的 dispatch_rules 只有 `article_path` 一条候选
- 后续如果支持多 intent，从模板追加 `default_intent` 字段即可
- **不在 intake core 里写 if task_type == seo_content → intent = article**

---

## 3. 伪代码

### 3.1 main()

```
PARSE args: --type, --topic, --field[], --request, --attach[], --server, --yes, --dry-run

template = load_template(args.type)
    → glob "sources/**/task_templates/{type}.yaml"
    → 找不到 → EXIT "no template"

user_input = merge(args.request_file, args.topic, args.field[])

request = validate_request(template.request_schema, user_input)
    → FOR field IN schema:
        IF value missing AND required → COLLECT error
        IF value missing AND optional → FILL default
    → IF errors → EXIT "required fields missing: [...]"

registry = load_registry()
    → glob "sources/**/materials/registry.yaml"

system_context, ctx_provenance = resolve_context(template.context_requirements, registry)
    → FOR ctx IN requirements:
        entry = registry[ctx.ref]
        IF not found AND required → EXIT
        IF not found AND optional → WARN, SKIP
        content = read_file(entry.path)
        IF ctx.inject == "fields" → content = pick(content, ctx.fields)
        checksum = sha256(file)

attachments = load_attachments(args.attach, template.attachment_policy)
    → FOR file IN attach:
        IF ext not in allowed_types → WARN, SKIP
        IF size <= max_inline_bytes → inline, truncated=false
        IF size > max_inline_bytes → excerpt(2000 chars), truncated=true

resolved_room_id = resolve_room(template.room_selector, registry)
    → registry._room_mapping[selector.value]
    → FREEZE: 此值后续不再重新 resolve

internal = assemble_4layer(meta, request, system_context, attachments, provenance)

show_preview(internal, resolved_room_id)

IF dry_run → EXIT

IF not args.yes → prompt "Submit? [Y/n]"

flat_payload = flatten(internal)
    → 按 §2 映射表转换

task_id = submit(server, flat_payload, resolved_room_id)
    → POST /api/admin/create-task
    → POST /api/admin/accept-task (用冻结的 resolved_room_id)

PRINT task_id
```

### 3.2 validate_request(schema, input) → request

```
errors = []
result = {}
FOR field_name, field_def IN schema:
    value = input[field_name]
    IF value is empty:
        IF field_def.required → errors.append(field_name)
        ELIF field_def.default exists → result[field_name] = field_def.default
    ELSE:
        result[field_name] = value
IF errors:
    EXIT "required fields missing: {errors}"
RETURN result
```

### 3.3 resolve_context(requirements, registry) → (system_context, provenance)

```
system_context = {}
provenance = {}
FOR ctx_name, ctx_def IN requirements:
    ref = ctx_def.ref
    entry = registry[ref]
    IF not found:
        IF ctx_def.required → EXIT "required context '{ref}' not in registry"
        ELSE → WARN, CONTINUE

    IF entry.type == "file":
        path = PROJECT_ROOT / entry.path
        IF not exists:
            IF ctx_def.required → EXIT "file not found: {path}"
            ELSE → WARN, CONTINUE
        content = yaml.load(path)
        checksum = sha256(path)
    ELSE:
        EXIT "unsupported source type" (Phase 1 only supports file)

    IF ctx_def.inject == "fields":
        content = { k: content[k] FOR k IN ctx_def.fields IF k IN content }
        provenance[ctx_name].fields_used = list(content.keys())

    system_context[ctx_name] = content
    provenance[ctx_name] = { source_type, source_path, checksum, inject }

RETURN system_context, provenance
```

### 3.4 flatten(internal) → flat_payload

```
meta = internal.meta
req = internal.request
sys = internal.system_context
att = internal.attachments

flat = {
    task_type:    meta.task_type,
    topic:        req.topic,
    target_site:  req.target_site OR "",
    locale:       req.language,
    intent_hint:  "article",
}

IF req.target_audience:
    flat.audience = { primary: req.target_audience }

source_context = {}
IF sys.project_context:
    source_context.project_context = sys.project_context
FOR key IN [tone, word_count_target, keywords, extra_instructions]:
    IF req[key] exists AND not empty:
        source_context[key] = req[key]
IF att:
    source_context.attachments = att
IF source_context:
    flat.source_context = source_context

IF sys.brand_constraints:
    flat.brand_constraints = sys.brand_constraints

flat._intake_meta = {
    template_version, payload_standard_version,
    room_selector, provenance
}

RETURN flat
```

---

## 4. room_selector resolve 策略

### Phase 1（当前实现）：registry mapping

在 registry 里维护 room_key → room_definition_id 的显式映射：

```yaml
# sources/seo_engine/materials/registry.yaml

_room_mapping:
  seo_engine_room: room-seo-engine-v1
```

resolve 逻辑：
```
resolved_room_id = registry._room_mapping[room_selector.value]
IF not found → EXIT "room_key not found in registry"
FREEZE resolved_room_id（后续不重新 resolve）
```

room 升 v2 时，只改 registry 一处。Intake Core 不改。

### Phase 2（后续）：API 查询

```
GET /api/admin/rooms?room_key=seo_engine_room&status=active
→ 返回当前 active 的 room_definition_id
```

Phase 2 需要 Matrix 新增查询端点，不在本次范围。

---

## 5. 错误路径

| 场景 | 行为 | 退出码 |
|------|------|--------|
| 模板找不到 | EXIT "no template for task_type=X" | 1 |
| required 字段缺失 | EXIT "required fields missing: topic" | 1 |
| required context resolve 失败 | EXIT "required context 'X' not found" | 1 |
| optional context resolve 失败 | WARN 继续 | — |
| attachment 文件不存在 | WARN 跳过 | — |
| attachment 类型不允许 | WARN 跳过 | — |
| attachment 超限 | truncate + WARN | — |
| create-task API 失败 | EXIT + HTTP 状态码 + response body | 1 |
| accept-task API 失败 | EXIT + HTTP 状态码 + response body | 1 |
| 用户取消 preview | EXIT "Cancelled" | 0 |

---

## 6. 依赖

| 依赖 | 用途 | 已有？ |
|------|------|--------|
| Python 3.12 | CI 已有 | ✓ |
| pyyaml | 模板/素材解析 | ✓ (CI pip install pyyaml) |
| httpx | API 调用 | agent/ 已用，需确认全局可用 |

---

## 7. 待确认决策

| # | 问题 | 建议 | 影响 |
|---|------|------|------|
| T1 | ~~room_selector Phase 1 用约定映射还是 registry mapping？~~ | **已决：registry mapping**（§4） | resolve_room() |
| T2 | intent_hint 固定 "article" 还是从模板读？ | 模板加 `default_intent: article` | flatten() + 模板结构 |
| T3 | httpx 是否加入 scripts 依赖，还是用标准库 urllib？ | httpx（agent/ 已依赖，一致性好） | requirements |

---

## 8. 验收标准对照

| AC | 伪代码覆盖 | 位置 |
|----|-----------|------|
| A1 required 报错 | validate_request() | §3.2 |
| A2 context resolve 注入 | resolve_context() | §3.3 |
| A3 required ctx 失败报错 | resolve_context() required 分支 | §3.3 |
| A4 optional ctx 跳过警告 | resolve_context() optional 分支 | §3.3 |
| A5 attachments structured_array + truncated | load_attachments() | §3.1 |
| A6 内部四层 + 输出 flatten | assemble_4layer() + flatten() | §3.1, §3.4 |
| A7 preview 区分 request/context | show_preview() | §3.1 |
| A8 create + accept 返回 task_id | submit() | §3.1 |
