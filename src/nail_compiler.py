"""Nail Compiler — 器官钉 YAML → Matrix Workflow + Skill 定义.

编译规则（确定性，不需要 LLM）：
  构(extract/compose) + 生(generate/create)  →  合并为一个节点的 Skill prompt chain
  判(validate/check)                         →  提取为前序节点的 ValidationRule + retry
  变(format)                                 →  内联到最后一个节点的 output format
  loop producer                              →  强制切分节点边界

对齐原则：一份可独立验收的交付物 = 一个节点

═══════════════════════════════════════════════════════════════════
编译器输入规范 (Compiler Input Spec)
═══════════════════════════════════════════════════════════════════

器官钉 YAML 必须满足以下结构才能被编译。成品库中不符合此规范的
器官钉需要对齐修改。

1. 文件结构
   organ_dir/
     versions/
       <organ_id>.*.yaml    # type: organ_nail（恰好一个）
       <action_id>.*.yaml   # type: action_nail（每颗行械钉一个）

2. organ_nail 必需字段
   nail:
     type: organ_nail
     id: <organ_id>
     atomic_theory:
       formula: "a1 → a2 → ..."        # 执行公式
       structure: "循环化合物|直链|..."   # 结构类型
       atoms:                            # 原子表（编译器的 token）
         a1: "构(extract, ...) 描述"     # key=a<N>, 首字=构|生|判|变
         a2: "生(create, ...) 描述"
         ...
       loops:                            # 可选，loop 定义
         - path: "a3 → a4"              # producer → validator
           max_iterations: 3
       parallel_groups:                  # 可选，并行组
         - atoms: [a3, a4, a5]
           join_at: a6
     composition:
       call_chain:
         flow:                           # 必须是 {flow: [...]} 格式
           - action: <action_nail_id>    # 与 atoms 按序对应
           - action: <action_nail_id>
           ...
     io_schema:                          # 可选，最终节点的输出 schema
       output:
         properties: {field1: {}, ...}

3. atom key 规范
   - 格式: a<N>，N 从 1 开始连续递增
   - 不支持子原子 (a2-1)：需拍平为 a2, a3, a4
   - 不支持非 a 前缀 (b1, c1)：统一用 a 前缀
   - 首字符必须是 构|生|判|变 之一

4. action_nail 必需字段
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

5. 并行组处理
   parallel_groups 中的原子被视为同一节点内的并行 prompt chain，
   不会拆分为多个节点。join_at 指向的原子开启下一个逻辑单元。
═══════════════════════════════════════════════════════════════════
"""

import yaml
from pathlib import Path
from typing import Any


# ── 数据结构 ─────────────────────────────────────────────────────

class CompiledSkill:
    """编译后的 Skill（可含多颗行械钉的 prompt chain）."""
    __slots__ = ("name", "nail_ids", "prompts", "temperature", "max_tokens", "output_parser")

    def __init__(self, name: str):
        self.name = name
        self.nail_ids: list = []
        self.prompts: list = []  # [{system, user, nail_id}]
        self.temperature: float = 0.3
        self.max_tokens: int = 4000
        self.output_parser: str = "json"


class CompiledNode:
    """编译后的节点定义."""
    __slots__ = ("name", "description", "node_type", "skill", "input_source",
                 "artifact_type", "required_fields", "validation_rules",
                 "max_retries", "is_final", "validator_nail_ids")

    def __init__(self, name: str):
        self.name = name
        self.description = ""
        self.node_type = "production"
        self.skill = CompiledSkill(name)
        self.input_source = "upstream"
        self.artifact_type = ""
        self.required_fields: list = []
        self.validation_rules: list = []
        self.max_retries = 3
        self.is_final = False
        self.validator_nail_ids: list = []


class CompileResult:
    """编译输出 — 可直接用于 Matrix API 部署."""
    __slots__ = ("organ_id", "nodes", "workflow_type", "io_schema", "metadata", "diagnostics")

    def __init__(self, organ_id: str):
        self.organ_id = organ_id
        self.nodes: list = []
        self.workflow_type = "creative"
        self.io_schema: dict = {}
        self.metadata: dict = {}
        self.diagnostics: list = []  # 诊断信息列表


class CompileError(Exception):
    """编译错误 — 输入不符合规范."""
    pass


# ── 格式适配 ─────────────────────────────────────────────────────

_TRAD_TO_SIMP = {"構": "构", "變": "变"}


def _normalize_cog(c: str) -> str:
    """繁体 → 简体 归一化."""
    return _TRAD_TO_SIMP.get(c, c)


def _extract_cog_type(atom_desc) -> str:
    """从 atom 描述提取认知类型首字（构/生/判/变）.

    支持两种格式:
      旧: "構(extract, ...) description"  → 首字符
      新: {nail_id, transform: "構(extract, ...)", state} → transform 首字符
    自动繁→简归一化。
    """
    raw = ""
    if isinstance(atom_desc, str):
        raw = atom_desc[0] if atom_desc else ""
    elif isinstance(atom_desc, dict):
        t = atom_desc.get("transform", "")
        raw = t[0] if t else ""
    return _normalize_cog(raw)


def _extract_nail_id_from_atom(atom_desc) -> str:
    """从 atom 描述提取 nail_id（新格式直接有，旧格式无）."""
    if isinstance(atom_desc, dict):
        return atom_desc.get("nail_id", "")
    return ""


def _normalize_prompt(nail_def: dict) -> dict:
    """统一 action_nail 的 prompt 格式.

    旧: implementation.prompt.{system, user}
    新: implementation.{system_prompt, user_prompt}
    """
    impl = nail_def.get("implementation", {})
    prompt = impl.get("prompt", {})
    if prompt:
        return prompt  # 旧格式
    # 新格式: system_prompt / user_prompt 直接在 implementation 下
    return {
        "system": impl.get("system_prompt", ""),
        "user": impl.get("user_prompt", ""),
    }


def _normalize_output_properties(nail_def: dict) -> dict:
    """统一 action_nail 的 output properties 格式.

    旧: signature.output.properties.{field}
    新: signature.output.{field} 直接列出（每个 field 是一个 schema dict）
    """
    sig = nail_def.get("signature", {})
    output = sig.get("output", {})
    props = output.get("properties", {})
    if props:
        return props  # 旧格式，properties 子键
    # 新格式: output 下直接是 field definitions
    return {k: v for k, v in output.items()
            if isinstance(v, dict) and k not in ("type", "description")}


# ── 诊断工具 ─────────────────────────────────────────────────────

def _diag(diagnostics: list, level: str, msg: str):
    """添加诊断信息. level: error/warn/info."""
    diagnostics.append({"level": level, "msg": msg})


def _validate_organ_nail(organ_nail: dict, diagnostics: list) -> bool:
    """检查 organ_nail 是否符合编译器输入规范. 返回是否可继续编译."""
    ok = True
    at = organ_nail.get("atomic_theory", {})

    # 检查旧格式: atom(单数) vs atomic_theory
    if not at and "atom" in organ_nail:
        _diag(diagnostics, "error",
              "使用了旧字段 'atom'，需改为 'atomic_theory' 并添加 atoms 子字段")
        return False

    # atoms 必须存在
    atoms = at.get("atoms", {})
    if not atoms:
        _diag(diagnostics, "error", "atomic_theory.atoms 为空")
        return False

    # atom key 格式检查
    for key in atoms:
        if not key.startswith("a"):
            _diag(diagnostics, "error",
                  f"atom key '{key}' 不符合规范: 必须以 'a' 开头 (如 a1, a2)")
            ok = False
        elif "-" in key:
            _diag(diagnostics, "error",
                  f"atom key '{key}' 含子原子记法: 需拍平为连续编号 (a2-1,a2-2 → a2,a3)")
            ok = False
        else:
            try:
                int(key[1:])
            except ValueError:
                _diag(diagnostics, "error",
                      f"atom key '{key}' 格式非法: 期望 a<数字>")
                ok = False

    # 认知类型检查（_extract_cog_type 已繁→简归一化）
    valid_cog = set("构生判变")
    for key, desc in atoms.items():
        cog = _extract_cog_type(desc)
        if cog and cog not in valid_cog:
            _diag(diagnostics, "error",
                  f"atom {key} 认知类型 '{cog}' 不是有效类型 (构/生/判/变)")
            ok = False
        elif not cog:
            _diag(diagnostics, "warn",
                  f"atom {key} 无法提取认知类型")


    # call_chain 格式检查
    comp = organ_nail.get("composition", {})
    cc = comp.get("call_chain", {})
    if isinstance(cc, list):
        _diag(diagnostics, "error",
              "composition.call_chain 是 list 格式，需改为 {flow: [...]} 格式")
        ok = False
    elif isinstance(cc, dict):
        flow = cc.get("flow", [])
        if not flow:
            _diag(diagnostics, "warn", "composition.call_chain.flow 为空，将按 atom 顺序推断")

    return ok


# ── 编译器 ───────────────────────────────────────────────────────

def compile_organ(organ_dir: str) -> CompileResult:
    """编译一个器官钉目录为 Matrix 部署定义.

    Args:
        organ_dir: 器官钉目录路径 (含 versions/, family_map.yaml, lineage.yaml)

    Returns:
        CompileResult 可直接用于 deploy_compiled() 部署

    Raises:
        CompileError: 输入不符合规范时抛出（附带诊断信息）
    """
    organ_path = Path(organ_dir)
    versions_dir = organ_path / "versions"
    diagnostics: list = []

    if not versions_dir.exists():
        raise CompileError(f"versions/ 目录不存在: {versions_dir}")

    # 1. 加载器官钉 YAML
    organ_yamls = list(versions_dir.glob("*.yaml"))
    organ_nail = None
    action_nails = {}

    for yf in organ_yamls:
        try:
            raw = _load_yaml(yf)
        except Exception as e:
            _diag(diagnostics, "error", f"YAML 解析失败 {yf.name}: {e}")
            continue

        nail = raw.get("nail", raw)
        if nail.get("type") == "organ_nail":
            organ_nail = nail
        elif nail.get("type") == "action_nail":
            action_nails[nail["id"]] = nail

    if not organ_nail:
        raise CompileError(f"未找到 organ_nail (type: organ_nail) in {versions_dir}")

    organ_id = organ_nail["id"]
    result = CompileResult(organ_id)
    result.io_schema = organ_nail.get("io_schema", {})
    result.metadata = {
        "formula": (organ_nail.get("atomic_theory", {}).get("formula", "")
                    or organ_nail.get("atomic_theory", {}).get("molecular_formula", "")),
        "structure": organ_nail.get("atomic_theory", {}).get("structure", ""),
        "family": organ_nail.get("family", ""),
    }

    # 2. 规范检查
    if not _validate_organ_nail(organ_nail, diagnostics):
        result.diagnostics = diagnostics
        raise CompileError(
            f"organ '{organ_id}' 不符合编译器输入规范:\n"
            + "\n".join(f"  [{d['level']}] {d['msg']}" for d in diagnostics)
        )

    # 3. 提取认知类型
    atoms = organ_nail.get("atomic_theory", {}).get("atoms", {})
    call_chain_flow = (organ_nail.get("composition", {})
                       .get("call_chain", {}).get("flow", []))
    loops = organ_nail.get("atomic_theory", {}).get("loops", [])
    parallel_groups = organ_nail.get("atomic_theory", {}).get("parallel_groups", [])

    ordered_atoms = sorted(atoms.items(), key=lambda x: int(x[0][1:]))

    atom_types = {}
    atom_to_nail = {}
    for atom_key, atom_desc in ordered_atoms:
        atom_types[atom_key] = _extract_cog_type(atom_desc)

        # nail_id 优先从 atom 描述取（新格式），否则从 call_chain 取（旧格式）
        nail_id = _extract_nail_id_from_atom(atom_desc)
        if not nail_id:
            step_idx = int(atom_key[1:]) - 1
            if step_idx < len(call_chain_flow):
                nail_id = call_chain_flow[step_idx].get("action", "")
        if nail_id:
            atom_to_nail[atom_key] = nail_id

    # 4. 解析 loop 配置
    #    path 格式: "producer → validator" 或 "a2 → a3 → a4"（多步）
    #    多步时: 首个 = producer(回退起点), 末个 = validator(判定点)
    loop_config = {}
    loop_producers = set()
    for loop in loops:
        path = loop.get("path", "")
        max_iter = loop.get("max_iterations", 3)
        parts = [p.strip() for p in path.split("\u2192")]
        if len(parts) >= 2:
            producer_key = parts[0]
            validator_key = parts[-1]
            loop_config[validator_key] = {
                "max_iterations": max_iter,
                "producer": producer_key,
            }
            loop_producers.add(producer_key)

    # 5. 解析并行组（同组原子 → 同节点）
    parallel_set = set()
    for pg in parallel_groups:
        for a in pg.get("atoms", []):
            parallel_set.add(a)

    # 6. 编译：按规则分组
    nodes: list = []
    current_node = None
    format_nail_id = None

    for atom_key, cog_type in sorted(atom_types.items(), key=lambda x: int(x[0][1:])):
        nail_id = atom_to_nail.get(atom_key, "")
        nail_def = action_nails.get(nail_id, {})

        if not nail_id:
            _diag(diagnostics, "warn", f"atom {atom_key} 无对应 action nail")

        if cog_type in ("\u6784", "\u751f"):  # 构/生
            if current_node is None:
                current_node = _new_node(nail_id, nail_def, atom_key)
            elif atom_key in loop_producers:
                # loop producer → 强制新节点（loop 边界 = 交付物边界）
                nodes.append(current_node)
                current_node = _new_node(nail_id, nail_def, atom_key)
            elif atom_key in parallel_set:
                # 并行组内 → 合并到当前节点
                _merge_into_node(current_node, nail_id, nail_def)
            else:
                prev_type = atom_types.get(_prev_atom(atom_key), "")
                if prev_type in ("\u6784", "\u751f"):  # 构/生
                    _merge_into_node(current_node, nail_id, nail_def)
                else:
                    nodes.append(current_node)
                    current_node = _new_node(nail_id, nail_def, atom_key)

        elif cog_type == "\u5224":  # 判
            if current_node:
                _add_validation(current_node, nail_id, nail_def, loop_config.get(atom_key))
                nodes.append(current_node)
                current_node = None
            else:
                _diag(diagnostics, "warn", f"判 atom {atom_key} 无前序节点可挂载")

        elif cog_type == "\u53d8":  # 变
            format_nail_id = nail_id
            if current_node:
                nodes.append(current_node)
                current_node = None

    if current_node:
        nodes.append(current_node)

    # 7. 内联 变(format) 到最后一个节点
    if format_nail_id and nodes:
        format_nail = action_nails.get(format_nail_id, {})
        _inline_format(nodes[-1], format_nail_id, format_nail)

    # 8. 设置节点属性
    if nodes:
        nodes[0].input_source = "external"
        nodes[0].node_type = "alignment"
        nodes[-1].is_final = True

    # 9. 从 io_schema 设置最终节点输出
    output_schema = result.io_schema.get("output", {})
    if output_schema and nodes:
        output_props = output_schema.get("properties", {})
        final_fields = list(output_props.keys())
        nodes[-1].required_fields = final_fields
        nodes[-1].artifact_type = "delivery_package"
        # Update field_check validation rules to match io_schema fields
        for vr in nodes[-1].validation_rules:
            if vr.get("type") == "field_check":
                vr["target"] = ",".join(final_fields)

    result.nodes = nodes
    result.diagnostics = diagnostics
    return result


# ── 内部工具函数 ──────────────────────────────────────────────────

def _load_yaml(path: Path) -> dict:
    with open(path, "r", encoding="utf-8") as f:
        return yaml.safe_load(f)


def _prev_atom(atom_key: str) -> str:
    n = int(atom_key[1:])
    return f"a{n - 1}" if n > 1 else ""


def _new_node(nail_id: str, nail_def: dict, atom_key: str) -> CompiledNode:
    sig = nail_def.get("signature", {})
    impl = nail_def.get("implementation", {})
    output_props = _normalize_output_properties(nail_def)
    prompt = _normalize_prompt(nail_def)

    node = CompiledNode(name=sig.get("description", nail_id)[:40])
    node.description = sig.get("description", "")
    node.artifact_type = nail_id
    node.required_fields = list(output_props.keys())

    node.skill = CompiledSkill(nail_id)
    node.skill.nail_ids.append(nail_id)
    if prompt.get("system") or prompt.get("user"):
        node.skill.prompts.append({
            "nail_id": nail_id,
            "system": prompt.get("system", ""),
            "user": prompt.get("user", ""),
        })
    node.skill.temperature = impl.get("temperature", 0.3)
    node.skill.max_tokens = impl.get("max_tokens", 4000)
    node.skill.output_parser = impl.get("output_parser", "json")

    if node.required_fields:
        node.validation_rules.append({
            "rule_id": f"vr-{nail_id[:20]}",
            "type": "field_check",
            "target": ",".join(node.required_fields),
            "description": f"Required fields for {nail_id}",
        })

    return node


def _merge_into_node(node: CompiledNode, nail_id: str, nail_def: dict):
    """合并另一颗构/生钉到当前节点."""
    sig = nail_def.get("signature", {})
    output_props = _normalize_output_properties(nail_def)
    prompt = _normalize_prompt(nail_def)

    node.skill.nail_ids.append(nail_id)
    if prompt.get("system") or prompt.get("user"):
        node.skill.prompts.append({
            "nail_id": nail_id,
            "system": prompt.get("system", ""),
            "user": prompt.get("user", ""),
        })

    new_fields = list(output_props.keys())
    for f in new_fields:
        if f not in node.required_fields:
            node.required_fields.append(f)

    node.artifact_type = f"{node.skill.nail_ids[0]}_and_{nail_id}"
    node.name = f"{node.description[:20]}+{sig.get('description', '')[:20]}"

    if node.validation_rules:
        node.validation_rules[0]["target"] = ",".join(node.required_fields)


def _add_validation(node: CompiledNode, nail_id: str, nail_def: dict,
                    loop_info=None):
    """将判钉转为前序节点的验证规则."""
    sig = nail_def.get("signature", {})
    output_props = _normalize_output_properties(nail_def)
    prompt = _normalize_prompt(nail_def)

    node.validator_nail_ids.append(nail_id)

    checks = output_props.get("checks", {}).get("properties", {})

    if checks:
        for check_name, check_def in checks.items():
            node.validation_rules.append({
                "rule_id": f"vr-{nail_id}-{check_name}",
                "type": "content_quality",
                "target": ",".join(node.required_fields),
                "description": f"{check_name}: {check_def.get('description', nail_id)}",
            })

    if loop_info:
        node.max_retries = loop_info["max_iterations"]

    node.skill.nail_ids.append(nail_id)
    if prompt.get("system") or prompt.get("user"):
        node.skill.prompts.append({
            "nail_id": nail_id,
            "system": prompt.get("system", ""),
            "user": prompt.get("user", ""),
            "role": "validator",
        })


def _inline_format(node: CompiledNode, nail_id: str, nail_def: dict):
    """将变(format)钉内联到最后一个节点."""
    prompt = _normalize_prompt(nail_def)

    node.skill.nail_ids.append(nail_id)
    if prompt.get("system") or prompt.get("user"):
        node.skill.prompts.append({
            "nail_id": nail_id,
            "system": prompt.get("system", ""),
            "user": prompt.get("user", ""),
            "role": "formatter",
        })


# ── 部署接口 ─────────────────────────────────────────────────────

def deploy_compiled(compile_result: CompileResult,
                    base_url: str = "http://localhost:8000",
                    room_name: str = "",
                    password: str = "compiled-workflow",
                    external_input: Any = None,
                    client: Any = None) -> dict:
    """将编译结果部署到 Matrix 系统.

    Args:
        client: 可选 httpx.Client，多家族部署时共享连接（不会被 close）

    Returns: {room_id, task_id, workflow_id, password, nodes}
    """
    import httpx

    cr = compile_result
    owns_client = client is None
    c = client or httpx.Client(base_url=base_url, timeout=30)

    skill_ids = []
    for node in cr.nodes:
        skill_data = {
            "name": node.skill.name,
            "skeleton": {
                "formula": " \u2192 ".join(node.skill.nail_ids),
                "atoms": [{"atom_id": nid, "transform": "", "method": "", "object": {}}
                          for nid in node.skill.nail_ids],
            },
            "expression": {
                "templates": [
                    {
                        "atom_id": p["nail_id"],
                        "type": "prompt",
                        "content": p["system"],
                        "parameters": [{
                            "user_template": p["user"],
                            "temperature": node.skill.temperature,
                            "max_tokens": node.skill.max_tokens,
                            "output_parser": node.skill.output_parser,
                            "role": p.get("role", "producer"),
                        }],
                    }
                    for p in node.skill.prompts
                ],
            },
        }
        r = c.post("/api/admin/register-skill", json=skill_data)
        r.raise_for_status()
        skill_ids.append(r.json()["skill_id"])

    template_ids = []
    for i, node in enumerate(cr.nodes):
        nt_data = {
            "name": node.name,
            "description": node.description,
            "node_type": node.node_type,
            "skills": {"main_skill_id": skill_ids[i]},
            "input": {
                "source": node.input_source,
                "input_schema": {"type": node.artifact_type},
            },
            "output": {
                "artifact_type": node.artifact_type,
                "format": node.skill.output_parser,
                "required_fields": node.required_fields,
            },
            "structural_validation_rules": node.validation_rules,
            "retry_policy": {"max_retries": node.max_retries},
        }
        if node.is_final:
            nt_data["quality_gate"] = {"human_review_required": True}

        r = c.post("/api/admin/create-node-template", json=nt_data)
        r.raise_for_status()
        template_ids.append(r.json()["node_template_id"])

    steps = []
    for i, tid in enumerate(template_ids):
        step: dict = {
            "node_template_id": tid,
            "position": i + 1,
            "input_binding": {"source": cr.nodes[i].input_source},
        }
        if cr.nodes[i].is_final:
            step["is_final"] = True
            step["on_success"] = "complete"
            step["on_human_reject"] = "restart_workflow"
        steps.append(step)

    r = c.post("/api/admin/create-workflow", json={
        "name": (room_name or cr.organ_id),
        "workflow_type": cr.workflow_type,
        "steps": steps,
    })
    r.raise_for_status()
    workflow_id = r.json()["workflow_id"]

    r = c.post("/api/admin/create-room", json={
        "name": (room_name or cr.organ_id),
        "workflow_id": workflow_id,
        "password": password,
    })
    r.raise_for_status()
    room_id = r.json()["room_id"]

    task_body: dict = {
        "room_id": room_id,
        "agent_id": "compiled-agent",
        "reviewer_id": "admin",
    }
    if external_input is not None:
        task_body["external_input"] = external_input
    r = c.post("/api/admin/create-task", json=task_body)
    r.raise_for_status()
    task_id = r.json()["task_id"]

    if owns_client:
        c.close()

    return {
        "room_id": room_id,
        "task_id": task_id,
        "workflow_id": workflow_id,
        "password": password,
        "nodes": [
            {
                "name": n.name,
                "nail_ids": n.skill.nail_ids,
                "artifact_type": n.artifact_type,
                "required_fields": n.required_fields,
                "max_retries": n.max_retries,
                "is_final": n.is_final,
                "prompt_count": len(n.skill.prompts),
            }
            for n in cr.nodes
        ],
    }


# ── CLI ──────────────────────────────────────────────────────────

def print_compile_result(cr: CompileResult):
    """打印编译结果摘要."""
    print(f"Organ: {cr.organ_id}")
    print(f"Formula: {cr.metadata.get('formula', '')}")
    print(f"Structure: {cr.metadata.get('structure', '')}")
    print(f"Nodes: {len(cr.nodes)}")

    if cr.diagnostics:
        print(f"Diagnostics: {len(cr.diagnostics)}")
        for d in cr.diagnostics:
            print(f"  [{d['level']}] {d['msg']}")

    print()

    for i, node in enumerate(cr.nodes):
        flag = " (FINAL)" if node.is_final else ""
        src = f"[{node.input_source}]" if node.input_source == "external" else ""
        print(f"  Node {i+1}: {node.name}{flag} {src}")
        print(f"    Nails: {' + '.join(node.skill.nail_ids)}")
        print(f"    Artifact: {node.artifact_type}")
        print(f"    Required: {node.required_fields}")
        print(f"    Prompts: {len(node.skill.prompts)} ({node.skill.output_parser}, t={node.skill.temperature})")
        print(f"    Validation: {len(node.validation_rules)} rules, max_retries={node.max_retries}")
        if node.validator_nail_ids:
            print(f"    Validators: {node.validator_nail_ids}")
        print()


if __name__ == "__main__":
    import sys
    if len(sys.argv) < 2:
        print("Usage: python -m src.nail_compiler <organ_dir> [--deploy]")
        sys.exit(1)

    organ_dir = sys.argv[1]

    try:
        cr = compile_organ(organ_dir)
    except CompileError as e:
        print(f"COMPILE ERROR:\n{e}")
        sys.exit(2)

    print_compile_result(cr)

    if "--deploy" in sys.argv:
        info = deploy_compiled(cr)
        import json
        print("Deployed:")
        print(json.dumps(info, indent=2, ensure_ascii=False))
