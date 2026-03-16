"""Load external skill definitions (nail YAML) into Matrix system.

Converts nail family → Matrix Skill + NodeTemplate + Workflow + Room.
Handles loop-pair merging for v1 linear workflow compatibility.
"""

import yaml
from pathlib import Path
from typing import Any

from .models import (
    Skill, SkeletonProtocol, ExpressionPlugin, ExpressionTemplate,
    SkillConstraints, AtomDef, Topology, WorkflowType,
)
from .runner import AdminRunner, NodeDef


def load_nail_yaml(path: str) -> dict:
    with open(path, "r", encoding="utf-8") as f:
        return yaml.safe_load(f)


def _normalize_nail_prompt(n: dict) -> dict:
    """统一 action_nail 的 prompt 格式（旧/新两种）.

    旧: implementation.prompt.{system, user}
    新: implementation.{system_prompt, user_prompt}
    """
    impl = n.get("implementation", {})
    prompt = impl.get("prompt", {})
    if prompt:
        return prompt  # 旧格式
    return {
        "system": impl.get("system_prompt", ""),
        "user": impl.get("user_prompt", ""),
    }


def _normalize_nail_atom(n: dict) -> dict:
    """统一 action_nail 的 atom 字段（旧/新两种）.

    旧: atom.{transform_type, method, object, state_transition}
    新: atom.{facet, operation, input_state, output_state, state_transition}

    Returns normalized dict with: transform, method, object, input_state, output_state
    """
    atom = n.get("atom", {})

    # 新格式: facet/operation/input_state/output_state
    if atom.get("facet") or atom.get("operation"):
        st = atom.get("state_transition", "")
        return {
            "transform": atom.get("facet", ""),
            "method": atom.get("operation", ""),
            "object": f"{atom.get('input_state', '')} → {atom.get('output_state', '')}",
            "input_state": st.split("→")[0].strip() if "→" in st else "void",
            "output_state": st.split("→")[-1].strip() if "→" in st else "void",
        }

    # 旧格式: transform_type/method/object/state_transition
    st = atom.get("state_transition", "")
    return {
        "transform": atom.get("transform_type", ""),
        "method": atom.get("method", ""),
        "object": atom.get("object", ""),
        "input_state": st.split("→")[0].strip() if "→" in st else "void",
        "output_state": st.split("→")[-1].strip() if "→" in st else "void",
    }


def nail_to_skill(nail: dict) -> Skill:
    """Convert a nail YAML definition to a Matrix Skill object.

    Supports both old and new nail formats:
      Old: atom.{transform_type, method, object}, implementation.prompt.{system, user}
      New: atom.{facet, operation, input_state, output_state}, implementation.{system_prompt, user_prompt}
    """
    n = nail.get("nail", nail)
    a = _normalize_nail_atom(n)
    prompt = _normalize_nail_prompt(n)
    impl = n.get("implementation", {})

    atoms = [AtomDef(
        atom_id=n["id"],
        transform=a["transform"],
        method=a["method"],
        object={"transition": a["object"]},
        input_state=a["input_state"],
        output_state=a["output_state"],
    )]

    # Build expression templates from implementation prompts
    templates = []
    has_prompt = prompt.get("system") or prompt.get("user")
    if impl.get("type") == "llm_call" and has_prompt:
        templates.append(ExpressionTemplate(
            atom_id=n["id"],
            type="prompt",
            content=prompt.get("system", ""),
            parameters=[{
                "user_template": prompt.get("user", ""),
                "temperature": impl.get("temperature", 0.3),
                "max_tokens": impl.get("max_tokens", 4000),
                "output_parser": impl.get("output_parser", "json"),
            }],
        ))

    # Build constraints from signature
    sig = n.get("signature", {})
    input_schema = sig.get("input", {})
    output_schema = sig.get("output", {})

    return Skill(
        name=n.get("id", "unknown"),
        skeleton=SkeletonProtocol(
            formula=f"{a['transform']}({a['method']}, {a['object']})",
            state_chain=[a["input_state"], a["output_state"]],
            topology=Topology.linear,
            atoms=atoms,
        ),
        expression=ExpressionPlugin(
            templates=templates,
            style={
                "tone": "professional",
                "format": impl.get("output_parser", "json"),
                "language": "zh-CN",
            },
        ),
        constraints=SkillConstraints(
            input=input_schema,
            output=output_schema,
            completion={
                "idempotent": sig.get("idempotent", False),
                "effect": sig.get("effect", ""),
            },
        ),
    )


def deploy_backend_forge(forge_dir: str,
                         base_url: str = "http://localhost:8000",
                         password: str = "compiled-workflow",
                         families: list = None) -> dict:
    """部署 backend_forge 全部家族，各自独立 Room.

    Args:
        forge_dir: backend_forge 根目录（含各家族子目录）
        base_url: Matrix API 地址
        password: Room 密码
        families: 指定部署哪些家族（默认全部）

    Returns: {family_name: {room_id, task_id, workflow_id, ...}}
    """
    import httpx
    from .nail_compiler import compile_organ, deploy_compiled

    default_families = [
        "model_migration_builder",
        "route_controller_generator",
        "service_logic_builder",
        "api_test_generator",
    ]
    target_families = families or default_families
    forge_path = Path(forge_dir)

    # 1. 一次性清 store
    c = httpx.Client(base_url=base_url, timeout=30)
    c.post("/api/admin/setup-demo")

    # 2. 逐家族编译并部署（共享 client）
    results = {}
    for family_name in target_families:
        family_dir = forge_path / family_name
        if not family_dir.exists():
            results[family_name] = {"error": f"directory not found: {family_dir}"}
            continue

        try:
            cr = compile_organ(str(family_dir))
            info = deploy_compiled(
                cr,
                room_name=family_name,
                password=password,
                client=c,
            )
            results[family_name] = info
        except Exception as e:
            results[family_name] = {"error": str(e)}

    c.close()
    return results


def load_seo_writer_family(skill_dir: str) -> dict:
    """Load the SEO Article Writer family into Matrix.

    Returns deploy info: {room_id, task_id, workflow_id, password, skills}
    """
    versions_dir = Path(skill_dir) / "versions"

    # Load all action nail YAMLs
    nail_files = {
        "extract_seo_intent": "extract_seo_intent.S0.1-E0-A0-L1.yaml",
        "generate_keyword_map": "generate_keyword_map.S0.1-E0-A0-L1.yaml",
        "compose_outline": "compose_outline.S0.1-E0-A0-L1.yaml",
        "validate_outline_seo": "validate_outline_seo.S0.1-E0-A0-L1.yaml",
        "write_seo_body": "write_seo_body.S0.1-E0-A0-L1.yaml",
        "check_seo_quality": "check_seo_quality.S0.1-E0-A0-L1.yaml",
        "format_seo_output": "format_seo_output.S0.1-E0-A0-L1.yaml",
    }

    nails = {}
    skills = {}
    for nail_id, filename in nail_files.items():
        raw = load_nail_yaml(str(versions_dir / filename))
        nails[nail_id] = raw
        skills[nail_id] = nail_to_skill(raw)

    # Load organ nail for the overall formula
    organ_raw = load_nail_yaml(str(versions_dir / "seo_article_writer.S0.1-E0-A0-L1.yaml"))

    # Register skills via Admin API, then deploy workflow
    import httpx
    c = httpx.Client(base_url="http://localhost:8000", timeout=30.0)

    # Clear previous state
    c.post("/api/admin/setup-demo")  # clears store

    # Register each skill
    registered_skill_ids = {}
    for nail_id, skill in skills.items():
        r = c.post("/api/admin/register-skill", json=skill.model_dump())
        r.raise_for_status()
        registered_skill_ids[nail_id] = r.json()["skill_id"]

    # Create 5 merged node templates for v1 linear workflow:
    #   Node 1: extract_seo_intent
    #   Node 2: generate_keyword_map
    #   Node 3: compose_outline + validate_outline_seo (loop pair)
    #   Node 4: write_seo_body + check_seo_quality (loop pair)
    #   Node 5: format_seo_output (final)

    from .models import (
        NodeTemplate, NodeInput, NodeOutput, NodeSkills, InputSchema,
        InputSource, ValidationRule, ValidationRuleType, QualityGate,
        RetryPolicy, NodeType, ArtifactRole,
    )

    nt1 = NodeTemplate(
        name="提取SEO意图",
        description="从主题提取核心关键词和写作意图",
        node_type=NodeType.alignment,
        skills=NodeSkills(main_skill_id=registered_skill_ids["extract_seo_intent"]),
        input=NodeInput(source=InputSource.external,
                        input_schema=InputSchema(type="topic", format="text",
                                                  required_fields=["topic"])),
        output=NodeOutput(artifact_type="seo_intent", format="json",
                          required_fields=["primary_keyword", "search_intent", "content_angle"]),
        structural_validation_rules=[
            ValidationRule(rule_id="vr-seo-01", type=ValidationRuleType.field_check,
                           target="primary_keyword,search_intent,content_angle",
                           description="Intent extraction must produce keyword + intent + angle"),
        ],
    )

    nt2 = NodeTemplate(
        name="生成关键词图谱",
        description="生成关键词语义图谱（主词/长尾/LSI/问题词）",
        node_type=NodeType.production,
        skills=NodeSkills(main_skill_id=registered_skill_ids["generate_keyword_map"]),
        input=NodeInput(source=InputSource.upstream),
        output=NodeOutput(artifact_type="keyword_map", format="json",
                          required_fields=["primary", "long_tail", "lsi", "questions"]),
        structural_validation_rules=[
            ValidationRule(rule_id="vr-seo-02", type=ValidationRuleType.field_check,
                           target="primary,long_tail,lsi,questions",
                           description="Keyword map must have primary + long_tail + lsi + questions"),
        ],
    )

    nt3 = NodeTemplate(
        name="组织大纲+SEO验证",
        description="组织文章大纲并验证SEO合理性（内含验证回退循环×3）",
        node_type=NodeType.production,
        skills=NodeSkills(
            main_skill_id=registered_skill_ids["compose_outline"],
            attached_skill_ids=[registered_skill_ids["validate_outline_seo"]],
        ),
        input=NodeInput(source=InputSource.upstream),
        output=NodeOutput(artifact_type="seo_outline", format="json",
                          required_fields=["title", "meta_description", "sections"]),
        structural_validation_rules=[
            ValidationRule(rule_id="vr-seo-03", type=ValidationRuleType.field_check,
                           target="title,meta_description,sections",
                           description="Outline must have title + meta + sections"),
        ],
        retry_policy=RetryPolicy(max_retries=3),
    )

    nt4 = NodeTemplate(
        name="撰写正文+SEO质检",
        description="撰写SEO优化文章正文并做质量终检（内含质检回退循环×2）",
        node_type=NodeType.production,
        skills=NodeSkills(
            main_skill_id=registered_skill_ids["write_seo_body"],
            attached_skill_ids=[registered_skill_ids["check_seo_quality"]],
        ),
        input=NodeInput(source=InputSource.upstream),
        output=NodeOutput(artifact_type="seo_article", format="json",
                          required_fields=["title", "body", "quality_score"]),
        structural_validation_rules=[
            ValidationRule(rule_id="vr-seo-04", type=ValidationRuleType.field_check,
                           target="title,body,quality_score",
                           description="Article must have title + body + quality_score"),
            ValidationRule(rule_id="vr-seo-04b", type=ValidationRuleType.content_quality,
                           target="body",
                           description="Article body must be substantive (min 100 chars)"),
        ],
        retry_policy=RetryPolicy(max_retries=2),
    )

    nt5 = NodeTemplate(
        name="格式化交付",
        description="组装最终交付包（文章+SEO元数据+交付信息）",
        node_type=NodeType.production,
        skills=NodeSkills(main_skill_id=registered_skill_ids["format_seo_output"]),
        input=NodeInput(source=InputSource.upstream),
        output=NodeOutput(artifact_type="seo_delivery_package", format="json",
                          required_fields=["article", "seo_metadata", "delivery_info"]),
        structural_validation_rules=[
            ValidationRule(rule_id="vr-seo-05", type=ValidationRuleType.field_check,
                           target="article,seo_metadata,delivery_info",
                           description="Delivery package must have article + seo_metadata + delivery_info"),
        ],
        quality_gate=QualityGate(human_review_required=True),
    )

    templates = [nt1, nt2, nt3, nt4, nt5]
    template_ids = []
    for nt in templates:
        r = c.post("/api/admin/create-node-template", json=nt.model_dump())
        r.raise_for_status()
        template_ids.append(r.json()["node_template_id"])

    # Create workflow
    from .models import WorkflowDefinition, WorkflowStep, InputBinding

    steps = []
    for i, tid in enumerate(template_ids):
        step = WorkflowStep(
            node_template_id=tid,
            position=i + 1,
            input_binding=InputBinding(
                source=InputSource.external if i == 0 else InputSource.upstream,
            ),
            is_final=(i == len(template_ids) - 1),
            on_success="complete" if i == len(template_ids) - 1 else "next",
        )
        if i == len(template_ids) - 1:
            step.on_human_reject = "restart_workflow"
        steps.append(step)

    wf = WorkflowDefinition(
        name="SEO Article Writer",
        description="SEO文章写作：意图→关键词→大纲→正文→交付",
        workflow_type=WorkflowType.creative,
        steps=steps,
    )

    # Wire on_success to actual step IDs
    for i in range(len(wf.steps) - 1):
        wf.steps[i].on_success = wf.steps[i + 1].step_id
        wf.steps[i + 1].input_binding.upstream_step_id = wf.steps[i].step_id

    r = c.post("/api/admin/create-workflow", json=wf.model_dump())
    r.raise_for_status()
    workflow_id = r.json()["workflow_id"]

    # Create room (v2.1: setup-room pattern, no Plugin/Seat)
    r = c.post("/api/admin/create-room", json={
        "name": "SEO Writing Room",
        "workflow_id": workflow_id,
        "password": "seo123",
        "description": "SEO文章写作工作间",
    })
    r.raise_for_status()
    room_data = r.json()

    # Create task
    r = c.post("/api/admin/create-task", json={
        "room_id": room_data["room_id"],
        "agent_id": "seo-writer-agent",
        "reviewer_id": "seo-reviewer",
    })
    r.raise_for_status()
    task_data = r.json()

    c.close()

    return {
        "room_id": room_data["room_id"],
        "task_id": task_data["task_id"],
        "workflow_id": workflow_id,
        "password": "seo123",
        "node_count": 5,
        "nodes": ["提取SEO意图", "生成关键词图谱", "组织大纲+SEO验证",
                  "撰写正文+SEO质检", "格式化交付"],
        "skill_ids": registered_skill_ids,
    }
