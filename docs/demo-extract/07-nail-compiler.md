# 07 灵钉编译器

## 输入结构

```
organ_dir/
  versions/
    {organ_id}.*.yaml       # organ_nail（恰好 1 个）
    {action_id}.*.yaml      # action_nail（每个原子 1 个）
  lineage.yaml              # 族谱
  family_map.yaml            # 家族映射
```

## Organ Nail 规范

```yaml
nail:
  type: organ_nail
  id: <organ_id>
  atomic_theory:
    formula: "a1 → a2 → ..."
    structure: "循环化合物 | 直链 | ..."
    atoms:
      a1: "构(extract, ...) 描述"       # key=a<N>, 首字=构|生|判|变
      a2: "生(create, ...) 描述"
    loops:                               # 可选
      - path: "a3 → a4"
        max_iterations: 3
    parallel_groups:                     # 可选
      - atoms: [a3, a4, a5]
        join_at: a6
  composition:
    call_chain:
      flow:                              # 必须 {flow: [...]} 格式
        - action: <action_nail_id>
  io_schema:                             # 可选，最终输出
    output:
      properties: {field: {}, ...}
```

## Action Nail 规范

```yaml
nail:
  type: action_nail
  id: <action_id>
  signature:
    description: "..."
    output:
      properties: {field: {type, description}, ...}
  implementation:
    prompt:
      system: "..."
      user: "..."
    temperature: 0.3
    max_tokens: 4000
    output_parser: "json"
```

## 双格式支持

```
旧格式: transform_type/method/object, prompt.{system, user}
新格式: facet/operation,              {system_prompt, user_prompt}
```

## 认知类型 → 编译行为

| 首字 | 类型 | 编译行为 |
|------|------|---------|
| 构 | extract/compose | 合并到当前节点 |
| 生 | generate/create | 合并到当前节点 |
| 判 | validate/check | 提取为前序节点的 ValidationRule + RetryPolicy |
| 变 | format | 内联到最后一个节点 |

## 节点切分规则

1. 连续构/生原子 → 合并为单节点（prompt chain）
2. Loop producer → 强制新节点（交付物边界）
3. 并行组内原子 → 合并到同节点
4. 判原子 → 挂载到前序节点的验证规则，关闭当前节点
5. 变原子 → 内联到最终节点的 output format
6. 首节点: input_source=external, node_type=alignment
7. 末节点: is_final=true

## 编译产物

```
CompileResult:
  organ_id: str
  nodes: [CompiledNode]
  workflow_type: "creative"
  io_schema: {}
  metadata: {formula, structure, family}
  diagnostics: [{level, msg}]

CompiledNode:
  name, description, node_type
  skill: CompiledSkill {nail_ids, prompts, temperature, max_tokens}
  input_source, artifact_type, required_fields
  validation_rules, max_retries, is_final
  validator_nail_ids
```

## 部署接口

```python
compile_organ(organ_dir) → CompileResult
deploy_compiled(result, client=, password=, room_name=) → {room_id, task_id, workflow_id, password, nodes}
```

## 诊断检查项

- atom key 必须 a<N> 格式（不支持 a2-1 子原子）
- 首字必须是 构/生/判/变
- call_chain 必须 {flow: [...]} 格式（不能是 list）
- 旧字段 `atom` 必须改为 `atomic_theory`
