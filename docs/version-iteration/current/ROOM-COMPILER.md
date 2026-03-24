# Room Compiler：skill → room 声明式编译器

Version: `v0.1`
Date: `2026-03-24`
Status: `Draft`
Owner: `Matrix post-v1`

---

## 1. 背景

### 现状

当前 skill → room 的构建流程是两个 Python 脚本：

| 脚本 | 行数 | 输入 | 输出 |
|------|------|------|------|
| `compile_seo_engine.py` | 345 | 硬编码的 workflow→node 映射 + inventory YAML | `build/seo_engine/` bundle |
| `compile_deliverable_package.py` | 323 | 硬编码的 family 列表 + 灵钉冶坊 YAML | `build/reviewed_deliverable_package/` bundle |

### 问题

1. **每个 room 一个脚本** — 无法复用，新 room 要复制粘贴 300+ 行脚本
2. **校验散落在 if-else 中** — skill 接口是否匹配 node 合约、依赖是否循环、字段是否完整，全靠脚本里的临时检查
3. **硬编码映射** — workflow→node、node→skill、node→output_fields 全写死在 Python dict 里
4. **无法批量生成** — Minecraft 模式要求用户 DIY room，当前架构不支持
5. **无冻结阶段** — 脚本直接输出 YAML 文件，没有"编译产物 = 不可变冻结定义"的概念

### 目标

把两个脚本统一为一个通用的 **Room Compiler**，实现四阶段管线：

```
Parse → Validate/Constrain → Resolve/Bind → Freeze/Emit
```

不发明新语法——输入仍然是 YAML。升级的是**处理管线**，不是输入格式。

---

## 2. 四阶段管线

### Stage 1: Parse（解析）

读取输入 YAML，构建内存中的定义对象图。

**输入**：
- Room manifest（新增）：一个 YAML 文件声明 room 的意图
- Skill YAML（来自灵钉冶坊）
- Node template YAML（可选，复用已有模板）

**Room manifest 格式**（新设计）：

```yaml
# room-manifest.yaml
room:
  id: room-seo-engine-v1
  room_key: seo_engine
  task_types: [seo_content]

workflows:
  - id: wf-seo-article-v1
    nodes:
      - id: node-keyword-research
        cell: cell-seo-keyword-researcher
        skill_family: seo_keyword_researcher
        output_fields: [keyword_clusters, intent_map, writer_ready_input]
      - id: node-article-write
        cell: cell-seo-article-writer
        skill_family: seo_article_writer
        output_fields: [article_draft, final_output]
        quality_gate: true
      - id: node-content-optimize
        cell: cell-seo-content-optimizer
        skill_family: seo_production_line
        output_fields: [optimized_output]
      - id: node-deliver
        cell: cell-seo-delivery
        skill_family: seo_production_line
        output_fields: [primary_output]
        is_final: true

agents:
  - agent_id: agent-seo-writer
    credential_hash: seo-writer-hash

skill_source: /Users/trine/风隐元枢/灵钉冶坊/成品库/seo_engine
```

**输出**：内存中的 `RoomDefinition` 对象图（未校验）。

### Stage 2: Validate/Constrain（校验/约束）

对解析后的对象图执行约束检查。**失败即停止，不继续。**

| 检查 | 规则 | 错误级别 |
|------|------|---------|
| skill_family 存在 | 灵钉冶坊目录下有对应 family | Error |
| skill YAML 可解析 | versions/ 下有 .yaml 文件且格式正确 | Error |
| output_fields 非空 | 每个 node 声明了至少一个 output field | Error |
| node_id 唯一 | 同一 workflow 内 node_id 不重复 | Error |
| workflow_id 唯一 | 同一 room 内 workflow_id 不重复 | Error |
| agent 有 credential | 每个 agent 声明了 credential_hash | Warning |
| quality_gate node 有 policy | 标记 quality_gate=true 的 node 在 policy map 中有配置 | Warning |

### Stage 3: Resolve/Bind（解析依赖/绑定）

将 skill family 解析为具体的 skill 列表，绑定到 node 的 cell 定义中。

1. **Skill 解析**：读取 `skill_source/{family}/versions/*.yaml`，按版本排序，取最新
2. **Cell 生成**：从 skill 列表构建 cell 定义（skill_refs, skills 数组, plan）
3. **Node 绑定**：将 cell 绑定到 node，设置 output_required_fields、retry_policy、exit_conditions
4. **Workflow 组装**：按 node 顺序组装 workflow path
5. **依赖排序**：验证 node 顺序没有循环依赖（当前都是线性，未来可能有 DAG）

### Stage 4: Freeze/Emit（冻结/输出）

生成不可变的 bundle 目录，与现有 `build/` 结构兼容。

**输出**：
```
build/{room_key}/
├── manifest.yaml          # bundle 元数据
├── room/
│   └── {room_id}.yaml     # room definition
├── skills/
│   └── *.yaml             # 编译后的 skill specs
├── cells/
│   └── *.yaml             # 生成的 cell definitions
├── nodes/
│   └── *.yaml             # node templates
├── workflows/
│   └── *.yaml             # workflow definitions
└── validation/
    └── bundle-validation.yaml  # 校验结果快照
```

**冻结语义**：输出目录的 YAML 是编译产物，不应手动修改。修改应回到 manifest 重新编译。

---

## 3. 实现计划

### 统一入口

```bash
python3 scripts/compile_room.py room-manifest.yaml
# 或
python3 scripts/compile_room.py --manifest room-manifest.yaml --out build/seo_engine
```

### 文件结构

```
scripts/
├── compile_room.py          # 统一入口（替代 compile_seo_engine.py 和 compile_deliverable_package.py）
├── compiler/
│   ├── __init__.py
│   ├── parser.py            # Stage 1: Parse manifest + skill YAML
│   ├── validator.py         # Stage 2: Constraint checks
│   ├── resolver.py          # Stage 3: Skill resolution + cell generation + binding
│   └── emitter.py           # Stage 4: Freeze to build/ directory
└── compile_seo_engine.py    # 保留，后续标记 deprecated
```

### 迁移路径

1. **Phase 1**：实现 `compile_room.py` + 4 个模块，能编译 SEO room manifest
2. **Phase 2**：为 SEO room 写 `room-manifest.yaml`，验证输出与现有 `build/seo_engine/` 一致
3. **Phase 3**：标记旧脚本 deprecated，新 room 只用 manifest 方式

### 不做的事

- 不发明新语法（输入仍然是 YAML）
- 不改 Matrix 核心 API（bundle 输出格式不变）
- 不改 DB schema
- 不做 CLI 工具链（先保持 Python 脚本）

---

## 4. 与 Minecraft 模式的关系

编译器是 Minecraft 模式的**基础设施**：

```
当前：开发者手写 Python 脚本 → build/ bundle → deploy
未来：用户写 room-manifest.yaml → compile_room.py → build/ bundle → deploy
```

room-manifest.yaml 就是用户的"搭建蓝图"。编译器负责校验蓝图合法、解析依赖、生成可运行的冻结定义。

---

## 5. 测试计划

| # | 用例 | 验证 |
|---|------|------|
| 1 | 编译 SEO room manifest | 输出与现有 build/seo_engine/ 结构一致 |
| 2 | skill_family 不存在 | Stage 2 报错，不进入 Stage 3 |
| 3 | output_fields 为空 | Stage 2 报错 |
| 4 | 重复 node_id | Stage 2 报错 |
| 5 | skill YAML 格式错误 | Stage 2 报错 |
| 6 | 编译 deliverable room manifest | 输出与现有 build/reviewed_deliverable_package/ 一致 |
| 7 | 新 room manifest（不存在的 room） | 全新 bundle 生成成功 |
