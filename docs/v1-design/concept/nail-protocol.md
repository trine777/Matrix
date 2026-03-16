# 灵钉接入协议 (ONIP)

> 对齐 concept-model.md。定义器官钉 → SkillSpec → CellSpec → Node 绑定的准入、映射、验证。
> v1 编译管线: OrganNail → SkillSpec (编译) → CellSpec (显式定义) → NodeTemplate (绑定)

---

## 1. 准入门检

缺任何一项 → 立即拒绝，不进入映射。

### 必需块

| 块 | 必须字段 | 原因 |
|----|---------|------|
| atomic_theory | formula, state_chain, atoms | 无认知骨架 = 不知道干什么 |
| scope | description, boundary (includes+excludes) | 无边界 = 不知道管什么 |
| io_schema | input (≥1 field), output (≥1 field) | 无 IO = 无法生成执行契约 |
| composition | action_nails, call_chain.flow | 无组合链 = 无法构建执行序列 |

### 即时拒绝条件

| 条件 | 原因 |
|------|------|
| atoms < 2 | 单原子不构成认知链 |
| state_chain 长度 ≠ atoms + 2 | 状态链断裂 |
| output.properties 为空 | 无法做 structural_validation |
| boundary.includes ∩ excludes ≠ ∅ | 边界自相矛盾 |
| call_chain 引用不存在的 action_nail | 执行链断裂 |
| formula 为空 | 无法生成 skeleton.formula |

### 可选块

| 块 | 缺失时默认 |
|----|-----------|
| strategy | {dispatch_rules: [], fallback: []} |
| monitoring | {self_check_hooks: [], failure_expectations: []} |
| lifecycle | {status: active} |
| runtime / origin / evolution | 保留为 metadata，不影响准入 |

---

## 2. 结构映射（器官钉 → SkillSpec 3 块）

编译第一段: OrganNail → SkillSpec。每个 OrganNail 编译为一个或多个 SkillSpec。

### skeleton（认知骨架）

| SkillSpec 字段 | 来源 | 转换 |
|----------------|------|------|
| formula | atomic_theory.formula | 直接映射 |
| state_chain | atomic_theory.state_chain | 提取状态名序列 |
| topology | atomic_theory.structure | 直链→linear, 并行→parallel, 循环→loop/compound |
| atoms[] | atomic_theory.atoms + composition.action_nails | 逐原子: atom_id + transform + method + object + states |

### expression（执行模板）

| SkillSpec 字段 | 来源 | 转换 |
|----------------|------|------|
| templates[] | action_nails + scope + atoms | 每个 action_nail → 1 个 ExpressionTemplate (1:1) |
| style | scope + io_schema.output | 多字段→sections, 单字段→raw, 数组→list |

### constraints（约束）

| SkillSpec 字段 | 来源 | 转换 |
|----------------|------|------|
| input | io_schema.input | type, required, requires_upstream, requires_context |
| output | io_schema.output | required_fields, artifact_type |
| completion | monitoring.self_check_hooks + loops | 完成条件 + max_iteration |
| allowed_tools | scope.applicable_contexts | 默认 [] |
| allowed_scripts | monitoring.self_check_hooks(script_check) | 默认 [] |

---

## 3. CellSpec 组合（编译第二段）

SkillSpec 编译完成后，进入 CellSpec 组合层。CellSpec 必须显式定义，编译器辅助校验。

### CellSpec 生成规则

| 模式 | 条件 | 结果 |
|------|------|------|
| 单 Skill Cell | OrganNail 编译出单个 SkillSpec | 1 个 CellSpec 包装 1 个 SkillSpec |
| 多 Skill Cell | 多个 SkillSpec 围绕同一短程目标 | 1 个 CellSpec 编排多个 SkillSpec |
| 多 Cell | 领域差异大、目标独立 | 多个 CellSpec 分别定义 |

### CellSpec 必须包含

```yaml
CellSpec:
  cell_id: string
  goal: string                  # 短程目标描述
  input_schema: object
  output_schema: object
  skill_refs: [skill_id]        # 引用的 SkillSpec
  plan: CellPlan                # 内部编排 (顺序/并行/条件/重试)
  retry_policy: object
  exit_conditions: object
```

### CellPlan 编排约束

- 允许: 顺序链、有界并行汇聚、条件退出、有界内部重试
- 禁止: 任意 DAG、嵌套 Workflow、无界循环
- 边界判断: 如果需要多分叉长期回流，拆成多个 Cell 由 Workflow 编排

### 编译器角色

- 编译器可建议 Cell 分组，但不是 Cell 边界的权威来源
- Cell 边界是语义边界，需显式定义
- 编译器负责: 校验 CellSpec 完整性、生成运行材料、检查 Skill 引用一致性

---

## 4. 质量验证

### 认知检查

| ID | 检查 | 拒绝条件 |
|----|------|---------|
| state_monotonicity | 信息态只升不降 (void<raw<struct<eval<form) | 相邻态 output < input |
| atom_granularity | 每原子一次不可分认知变换 | 混合多种变换类型 |
| formula_atom_consistency | formula 步数 = atoms 数量 | 不一致 |
| loop_termination | 循环必须有终止条件 | 无 max_iterations |

### 结构检查

| ID | 检查 | 拒绝条件 |
|----|------|---------|
| io_schema_completeness | output 覆盖最终 action_nail 产出 | 有未覆盖字段 |
| call_chain_continuity | input_mapping 引用链无断裂 | 引用不存在的 output_key |
| scope_boundary_actionable | includes 每项有对应 atom | 有无实现的能力声明 |
| action_nail_roles_non_empty | 每个 action_nail 有 role | role 为空 |

### Cell 级检查（新增）

| ID | 检查 | 拒绝条件 |
|----|------|---------|
| cell_skill_ref_valid | CellSpec.skill_refs 全部指向已注册 SkillSpec | 引用不存在的 skill_id |
| cell_io_coverage | CellSpec.output_schema 覆盖 plan 末端 Skill 的输出 | 有未覆盖字段 |
| cell_plan_bounded | CellPlan 无无界循环、无嵌套 Workflow | 违反编排约束 |
| cell_goal_consistency | CellSpec.goal 与 skill_refs 的能力范围一致 | 警告（不拒绝）|

### 完整性检查

| ID | 检查 | 拒绝条件 |
|----|------|---------|
| no_orphan_atoms | 每个 atom 被 call_chain 引用 | 有定义未编排的原子 |
| no_phantom_actions | call_chain 引用都有定义 | 有编排无定义的原子 |
| strategy_coverage | dispatch_rules 覆盖边界输入 | 警告（不拒绝）|

---

## 5. Workflow 集成

### Node 绑定（v1 核心变化）

```yaml
# v1: Node 绑定 Cell，不绑定 Skill
NodeTemplate:
  main_cell_id: mapped_cell_id        # required
  fallback_cell_id: fallback_cell_id   # optional
  node_type: 按主要变换类型（构/生→production, 判→validation, 对齐→alignment）
  output.required_fields: CellSpec.output_schema.keys()
```

### 单 Cell 模式

器官钉整体 → 编译为 SkillSpec(s) → 组合为 1 个 CellSpec → 1 个 NodeTemplate → 1 个 WorkflowStep

### 多 Cell 模式

```
when: action_nails > 3 且领域差异大
按目标分组 → 多个 CellSpec → 各绑定 NodeTemplate → WorkflowStep (按 call_chain 顺序)
```

### Context 传递

```
engineering: 每节点只看自己的输入（node-isolated）
creative:    上游所有 artifact 累积传递（upstream_context）
器官钉默认: creative（原子间有上下文依赖）
context_fetch_xingji 负责装配本节点的执行上下文
```

---

## 6. 版本规则

| 规则 | 描述 |
|------|------|
| 向后兼容 | SkillSpec output required_fields 只能增不能删 |
| 破坏性变更 | input required 增加、output 删除、state_chain 长度变 → 必须创建新版本 (新 skill_spec_id) |
| Cell 版本联动 | CellSpec 引用的 SkillSpec 有破坏性变更 → 必须创建新 CellSpec 版本 (新 cell_spec_id) |
| 版本注册 | 新版本 = 新记录 (新 xxx_spec_id)，不覆盖旧版本。旧版本通过 supersedes_id 链接 |
| 版本格式 | S{skeleton}.{patch}-E{expression}-A{atoms}-L{loops} |

---

## 7. 完整编译管线总览

```
第一段 (原子层):
  OrganNail YAML → compile → SkillSpec
  - 准入门检 (§1)
  - 结构映射 (§2)
  - 质量验证 (§4 认知+结构+完整性)

第二段 (组合层):
  显式定义 CellSpec (引用 SkillSpec)
  - CellSpec 组合规则 (§3)
  - Cell 级检查 (§4)
  - 编译器校验 + 运行材料生成

第三段 (绑定层):
  NodeTemplate.main_cell_id = cell_id
  Workflow 组装 NodeTemplate
  Room Definition 绑定 Workflow
```
