# Room Compiler：skill → room 声明式编译器

Version: `v0.2`
Date: `2026-03-24`
Status: `Draft (Cycle 2 — incorporated article insights)`
Owner: `Matrix post-v1`

---

## 1. 背景

### 现状：两步构建链

```
Step 1: compile_seo_engine.py     →  build/seo_engine/ (YAML bundle)
Step 2: register_seo_engine_bundle.py  →  Matrix API (DB)
```

| 脚本 | 行数 | 问题 |
|------|------|------|
| `compile_seo_engine.py` | 345 | 硬编码映射，if-else 验证，无 IR |
| `compile_deliverable_package.py` | 323 | 同上，另一个 room 另一个脚本 |
| `register_seo_engine_bundle.py` | ~100 | 读 build/ → POST 到 API |
| `validate_room_bundle.py` | ~150 | 独立的验证脚本，和 compile 脱节 |

### 核心问题（来自 5 篇调研文章的诊断）

1. **无中间表示（IR）**：脚本直接 YAML→YAML，没有类型化的内存对象。引用 article-3（定义加载器）："your runtime should never directly consume raw YAML"
2. **验证是 if-else**：每个检查是一个 `if not xxx` 条件。引用 article-2（CUE）：约束应该是声明式的，不是过程式的
3. **每 room 一个脚本**：不是工厂模式。引用 article-4（Dagster/Airbyte）：5 个可以手写，50 个需要工厂
4. **compile 和 validate 分离**：验证脚本和编译脚本是两个文件，逻辑重复
5. **compile 和 register 分离**：编译完还需要手动跑另一个脚本注册到 Matrix

### 目标

统一为一个编译器，实现五阶段管线（比 v0.1 多了 Register 阶段）：

```
Parse → Validate → Resolve/Bind → Freeze/Emit → Register
  ↑                                                    ↑
  YAML manifest                                  Matrix API
```

---

## 2. 五阶段管线

### Stage 1: Parse — YAML → IR

读取 manifest + skill YAML，构建 **Python dataclass 对象图**（不是 dict）。

**Room manifest 格式**（v0.2 — 增加了接口绑定声明）：

```yaml
# manifests/seo-engine.yaml
compiler_version: "0.1"

room:
  id: room-seo-engine-v1
  room_key: seo_engine
  task_types: [seo_content]
  seat_policy:
    ttl: 300
    grace_period: 30
  instance_policy:
    max_blocked_duration: 300    # 5min, 原默认 30min 太长

skill_source: /Users/trine/风隐元枢/灵钉冶坊/成品库/seo_engine

workflows:
  - id: wf-seo-article-v1
    path_id: wf-seo-article-v1
    nodes:
      - id: node-keyword-research
        cell_id: cell-seo-keyword-researcher
        skill_family: seo_keyword_researcher
        goal: trunk_organ
        output_fields: [keyword_clusters, intent_map, writer_ready_input]

      - id: node-article-write
        cell_id: cell-seo-article-writer
        skill_family: seo_article_writer
        goal: trunk_organ
        output_fields: [article_draft, final_output]
        gate_policy: true   # 此 node 有质量门 policy

      - id: node-content-optimize
        cell_id: cell-seo-content-optimizer
        skill_family: seo_production_line
        goal: extension
        output_fields: [optimized_output]

      - id: node-deliver
        cell_id: cell-seo-delivery
        skill_family: seo_production_line
        goal: delivery
        output_fields: [primary_output]
        is_final: true

agents:
  - agent_id: agent-seo-writer
    credential_hash: seo-writer-hash

reviewers:
  - reviewer_id: reviewer-default
```

**IR dataclasses**（新设计）：

```python
@dataclass(frozen=True)
class SkillIR:
    skill_spec_id: str
    skill_key: str
    version: int
    name: str
    skeleton: dict        # input/output/atom/effect
    expression: dict      # prompt/implementation
    constraints: dict

@dataclass(frozen=True)
class CellIR:
    cell_id: str
    goal: str
    skill_refs: list[str]
    skills: list[SkillIR]
    quality_checks: list[dict]

@dataclass(frozen=True)
class NodeIR:
    node_id: str
    cell: CellIR
    output_fields: list[str]
    is_final: bool
    gate_policy: bool
    position: int

@dataclass(frozen=True)
class WorkflowIR:
    workflow_id: str
    path_id: str
    nodes: list[NodeIR]

@dataclass(frozen=True)
class RoomIR:
    room_id: str
    room_key: str
    task_types: list[str]
    seat_policy: dict
    workflows: list[WorkflowIR]
    agents: list[dict]
    reviewers: list[dict]
```

`frozen=True` — IR 一旦构建就不可变，强制冻结语义。

### Stage 2: Validate — 约束检查

**不是 if-else，是声明式规则表**：

```python
RULES = [
    # (name, check_fn, level)
    ("skill_family_exists", check_skill_family_exists, "error"),
    ("skill_yaml_parseable", check_skill_yaml_parseable, "error"),
    ("output_fields_nonempty", check_output_fields_nonempty, "error"),
    ("node_id_unique", check_node_id_unique, "error"),
    ("workflow_id_unique", check_workflow_id_unique, "error"),
    ("node_output_covers_downstream", check_node_output_covers_downstream, "error"),
    ("gate_policy_node_has_config", check_gate_policy_node, "warning"),
    ("agent_has_credential", check_agent_credential, "warning"),
    ("no_circular_dependency", check_no_cycles, "error"),
]
```

关键新增（v0.1 没有）：
- **`node_output_covers_downstream`**：node A 的 output_fields 必须覆盖 node B 需要的 upstream 数据。这是跨 node 的接口约束。
- **`no_circular_dependency`**：拓扑排序检测循环（当前都是线性链，但 DAG 支持需要提前准备）。

所有规则返回 `(passed: bool, message: str)`。任何 error 级别规则失败 → 停止编译。warning 只打印不阻断。

### Stage 3: Resolve/Bind — 依赖解析 + 绑定

1. **Skill 解析**：读 `{skill_source}/{family}/versions/*.yaml`，按版本取最新，构建 `SkillIR`
2. **Cell 生成**：从 SkillIR 列表构建 CellIR（包括 quality_checks 来自 `quality_check.py`）
3. **Node 绑定**：CellIR 绑定到 NodeIR，设置 position、output_required_fields
4. **Workflow 组装**：NodeIR 列表按声明顺序编号，构建 WorkflowIR
5. **Room 组装**：WorkflowIR + agents + reviewers → RoomIR

**与现有脚本的对应关系**：
- `compile_skills_for_family()` → Stage 3.1
- `build_cell()` → Stage 3.2
- `build_node()` → Stage 3.3
- `build_workflow()` → Stage 3.4

### Stage 4: Freeze/Emit — 冻结输出

将 RoomIR 序列化为 `build/{room_key}/` bundle：

```
build/{room_key}/
├── manifest.yaml          # bundle 元数据 + provenance
├── room/{room_id}.yaml
├── skills/*.yaml
├── cells/*.yaml
├── nodes/*.yaml
├── workflows/*.yaml
└── validation/
    └── bundle-validation.yaml  # Stage 2 检查结果快照
```

**冻结语义**：IR 对象是 `frozen=True`，emit 时序列化为 YAML。输出文件头部加注释：
```yaml
# AUTO-GENERATED by compile_room.py — do not edit manually
# Source: manifests/seo-engine.yaml
# Compiled at: 2026-03-24T12:00:00Z
```

### Stage 5: Register（可选）— 推送到 Matrix API

```bash
python3 scripts/compile_room.py manifests/seo-engine.yaml --register https://matrix-os.fly.dev
```

按顺序 POST：skills → cells → nodes → workflows → room。
吸收 `register_seo_engine_bundle.py` 的逻辑。
`--register` 不传则只编译不注册。

---

## 3. 实现结构

```
scripts/
├── compile_room.py              # 统一入口
├── compiler/
│   ├── __init__.py
│   ├── ir.py                    # IR dataclasses（frozen）
│   ├── parser.py                # Stage 1: manifest + skill YAML → IR
│   ├── validator.py             # Stage 2: 声明式规则表
│   ├── resolver.py              # Stage 3: skill 解析 + cell 生成 + 绑定
│   ├── emitter.py               # Stage 4: IR → build/ YAML bundle
│   └── registrar.py             # Stage 5: bundle → Matrix API
├── manifests/
│   ├── seo-engine.yaml          # SEO room manifest
│   └── deliverable-package.yaml # Deliverable room manifest
└── compile_seo_engine.py        # 保留，标记 deprecated
```

### 入口

```bash
# 编译
python3 scripts/compile_room.py manifests/seo-engine.yaml

# 编译 + 注册
python3 scripts/compile_room.py manifests/seo-engine.yaml --register https://matrix-os.fly.dev

# 仅验证（不输出）
python3 scripts/compile_room.py manifests/seo-engine.yaml --validate-only
```

---

## 4. 迁移计划

| Phase | 内容 | 验证 |
|-------|------|------|
| 1 | 实现 ir.py + parser.py + validator.py | 能解析 SEO manifest，规则检查全通过 |
| 2 | 实现 resolver.py + emitter.py | 输出与现有 `build/seo_engine/` diff = 0 |
| 3 | 实现 registrar.py | `--register` 成功注册到 Matrix API |
| 4 | 写 deliverable-package.yaml manifest | 第二个 room 验证通用性 |
| 5 | 标记旧脚本 deprecated | 新 room 只用 manifest |

### 不做的事

- 不发明新语法（仍然是 YAML manifest）
- 不改 Matrix API（bundle 输出格式兼容）
- 不改 DB schema
- 不做 CUE 集成（Phase 2 考虑）
- 不做 LSP/IDE 插件（Phase 2 考虑）

---

## 5. 与 Minecraft 模式的关系

```
当前：开发者写 Python 脚本 → build/ → deploy
Phase 1：开发者写 manifest.yaml → compile_room.py → build/ → deploy
Phase 2：用户写 manifest.yaml → compile_room.py → build/ → deploy
Phase 3：用户通过 UI 组装 manifest → API compile → runtime register
```

manifest 是 Minecraft 的"蓝图"。编译器是"物理引擎"——确保蓝图合法、方块兼容、结构不崩。

---

## 6. 测试计划

| # | 用例 | 阶段 |
|---|------|------|
| 1 | SEO manifest → IR 对象图完整 | Stage 1 |
| 2 | skill_family 不存在 → error | Stage 2 |
| 3 | output_fields 为空 → error | Stage 2 |
| 4 | 重复 node_id → error | Stage 2 |
| 5 | skill YAML 格式错误 → error | Stage 2 |
| 6 | node 接口不匹配下游 → error | Stage 2 |
| 7 | SEO room 编译输出 = 现有 build/ | Stage 4 |
| 8 | deliverable room 编译输出 = 现有 build/ | Stage 4 |
| 9 | --register 成功注册到 Matrix | Stage 5 |
| 10 | --validate-only 不输出文件 | 全流程 |
