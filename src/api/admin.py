"""Admin API v2.1 — derived from docs/interfaces.yaml endpoints section.

Key changes from v1:
  - setup_room replaces create_room (generates scaffold via spec_to_scaffold pattern)
  - create_task no longer creates RoomRun (Task is independent runtime object)
  - Room is static — no pause/resume (those were RoomRun operations)
  - Bindings pattern: Room references global assets, doesn't embed them
"""

import logging
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel
from typing import Any, Optional

logger = logging.getLogger("matrix.admin")

from ..models import (
    Skill, NodeTemplate, WorkflowDefinition, WorkflowStep,
    RoomSpec, SkillBinding, SkillBindingEntry, NodeBinding, NodeBindingEntry,
    WorkflowBinding, WorkflowBindingEntry,
    Task, Seat, SessionState, SessionScope,
    InputBinding, NodeInput, NodeOutput, NodeSkills, InputSchema, InputSource,
    ValidationRule, ValidationRuleType, QualityGate, RetryPolicy,
    SkeletonProtocol, NodeType, ArtifactRole, BindingRole,
    TaskState, _id,
)
from ..store import store
from ..engine import (
    TASK_MACHINE, find_active_tasks, get_completed_task_count, get_task_history,
)

router = APIRouter()


# ── Request/Response models ───────────────────────────────────────

class RegisterSkillResponse(BaseModel):
    skill_id: str


class CreateNodeTemplateResponse(BaseModel):
    node_template_id: str


class CreateWorkflowResponse(BaseModel):
    workflow_id: str


class SetupRoomRequest(BaseModel):
    room_name: str
    room_purpose: str
    materials_list: list[str] = []
    workflow_list: list[str] = []
    password: str = ""


class SetupRoomResponse(BaseModel):
    room_id: str


class CreateTaskRequest(BaseModel):
    room_id: str
    workflow_id: Optional[str] = None
    agent_id: Optional[str] = None
    reviewer_id: Optional[str] = None
    input: Any = None
    session_id: Optional[str] = None


class CreateTaskResponse(BaseModel):
    task_id: str
    state: str = "created"


class CreateSessionRequest(BaseModel):
    scope: SessionScope
    room_id: Optional[str] = None
    related_rooms: list[str] = []
    context: dict[str, Any] = {}


class CreateSessionResponse(BaseModel):
    session_id: str


class SetupDemoResponse(BaseModel):
    room_id: str
    task_id: str
    workflow_id: str
    password: str


class RoomStatusResponse(BaseModel):
    room_id: str
    name: str
    archived: bool
    active_task_count: int
    completed_task_count: int
    task_history: list[str] = []


# ── Global asset registration ─────────────────────────────────────

@router.post("/register-skill", response_model=RegisterSkillResponse)
async def register_skill(skill: Skill):
    store.skills[skill.skill_id] = skill
    logger.info("skill registered: %s (%s)", skill.skill_id, skill.name)
    return RegisterSkillResponse(skill_id=skill.skill_id)


@router.post("/create-node-template", response_model=CreateNodeTemplateResponse)
async def create_node_template(nt: NodeTemplate):
    if nt.skills.main_skill_id not in store.skills:
        raise HTTPException(400, f"Main skill not found: {nt.skills.main_skill_id}")
    for sid in nt.skills.attached_skill_ids:
        if sid not in store.skills:
            raise HTTPException(400, f"Attached skill not found: {sid}")
    store.node_templates[nt.node_template_id] = nt
    return CreateNodeTemplateResponse(node_template_id=nt.node_template_id)


@router.post("/create-workflow", response_model=CreateWorkflowResponse)
async def create_workflow(wf: WorkflowDefinition):
    for step in wf.steps:
        if step.node_template_id not in store.node_templates:
            raise HTTPException(400, f"Node template not found: {step.node_template_id}")

    positions = sorted(s.position for s in wf.steps)
    expected = list(range(1, len(wf.steps) + 1))
    if positions != expected:
        raise HTTPException(400, f"Step positions must be 1..{len(wf.steps)}, got {positions}")

    finals = [s for s in wf.steps if s.is_final]
    if len(finals) != 1:
        raise HTTPException(400, f"Exactly 1 final step required, got {len(finals)}")
    last_step = max(wf.steps, key=lambda s: s.position)
    if not last_step.is_final:
        raise HTTPException(400, "Final step must be the last step by position")

    step_ids = {s.step_id for s in wf.steps}
    for step in wf.steps:
        if step.on_success not in ("complete", *step_ids):
            raise HTTPException(400, f"Step {step.step_id}.on_success -> unknown: {step.on_success}")

    wf.steps.sort(key=lambda s: s.position)

    for i, step in enumerate(wf.steps):
        if i < len(wf.steps) - 1:
            if step.on_success in ("", "next", "complete") and not step.is_final:
                step.on_success = wf.steps[i + 1].step_id
        else:
            step.on_success = "complete"

        if i > 0 and step.input_binding.source == InputSource.upstream:
            if not step.input_binding.upstream_step_id:
                step.input_binding.upstream_step_id = wf.steps[i - 1].step_id

    store.workflows[wf.workflow_id] = wf
    return CreateWorkflowResponse(workflow_id=wf.workflow_id)


# ── Room management ───────────────────────────────────────────────

@router.post("/setup-room", response_model=SetupRoomResponse)
async def setup_room(req: SetupRoomRequest):
    """Generate Room scaffold (spec_to_scaffold pattern).
    Creates spec.json + bindings + room_manual/ + materials/.
    """
    spec = RoomSpec(
        name=req.room_name,
        description=req.room_purpose,
        credentials_hash=req.password,
    )
    store.room_specs[spec.room_id] = spec

    # Build skill bindings from referenced skills
    skill_entries = []
    for skill_ref in req.materials_list:
        if skill_ref in store.skills:
            skill_entries.append(SkillBindingEntry(
                skill_id=skill_ref,
                role=BindingRole.main,
            ))
    store.skill_bindings[spec.room_id] = SkillBinding(bindings=skill_entries)

    # Build workflow bindings
    wf_entries = []
    for i, wf_ref in enumerate(req.workflow_list):
        if wf_ref in store.workflows:
            wf_entries.append(WorkflowBindingEntry(
                workflow_id=wf_ref,
                is_default=(i == 0),
            ))
    store.workflow_bindings[spec.room_id] = WorkflowBinding(available=wf_entries)

    # Node bindings (derive from workflow steps)
    node_entries = []
    seen_templates = set()
    for wf_ref in req.workflow_list:
        wf = store.workflows.get(wf_ref)
        if wf:
            for step in wf.steps:
                if step.node_template_id not in seen_templates:
                    seen_templates.add(step.node_template_id)
                    node_entries.append(NodeBindingEntry(
                        node_template_id=step.node_template_id,
                    ))
    store.node_bindings[spec.room_id] = NodeBinding(bindings=node_entries)

    logger.info("room setup: %s (%s)", spec.room_id, req.room_name)
    return SetupRoomResponse(room_id=spec.room_id)


# Backward compat: create-room redirects to setup-room
class CreateRoomRequest(BaseModel):
    name: str
    workflow_id: str
    password: str
    description: str = ""
    scripts: list[str] = []
    context_tools: list[str] = []


class CreateRoomResponse(BaseModel):
    room_id: str


@router.post("/create-room", response_model=CreateRoomResponse)
async def create_room(req: CreateRoomRequest):
    """Backward compat wrapper — delegates to setup-room pattern."""
    if req.workflow_id not in store.workflows:
        raise HTTPException(400, f"Workflow not found: {req.workflow_id}")

    result = await setup_room(SetupRoomRequest(
        room_name=req.name,
        room_purpose=req.description or req.name,
        workflow_list=[req.workflow_id],
        password=req.password,
    ))
    return CreateRoomResponse(room_id=result.room_id)


# ── Task management ───────────────────────────────────────────────

@router.post("/create-task", response_model=CreateTaskResponse)
async def create_task(req: CreateTaskRequest):
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    if spec.archived:
        raise HTTPException(400, "Room is archived")

    # Resolve workflow: explicit > room default binding > error
    workflow_id = req.workflow_id
    if not workflow_id:
        wb = store.workflow_bindings.get(req.room_id)
        if wb:
            defaults = [e for e in wb.available if e.is_default]
            if defaults:
                workflow_id = defaults[0].workflow_id
            elif wb.available:
                workflow_id = wb.available[0].workflow_id
    if not workflow_id or workflow_id not in store.workflows:
        raise HTTPException(400, f"No valid workflow resolved for room {req.room_id}")

    # Create task (identity + lifecycle merged)
    task = Task(
        workflow_id=workflow_id,
        room_id=spec.room_id,
        assigned_agent_id=req.agent_id or "",
        assigned_reviewer_id=req.reviewer_id or "",
        session_id=req.session_id,
        state=TaskState.ready,
    )
    store.tasks[task.task_id] = task

    # Create seat for this task
    seat = Seat(task_id=task.task_id)
    task.seat_id = seat.seat_id
    store.seats[seat.seat_id] = seat

    # Store external input
    if req.input is not None:
        from ..models import Artifact
        ext_artifact = Artifact(
            task_id=task.task_id,
            node_id="external-input",
            artifact_type="external_input",
            content=req.input,
            version=0,
            created_by="admin",
        )
        store.artifacts[ext_artifact.artifact_id] = ext_artifact

    # Link to session if provided
    if req.session_id:
        sess = store.sessions.get(req.session_id)
        if sess:
            sess.task_refs.append(task.task_id)

    logger.info("task created: %s room=%s workflow=%s agent=%s",
                task.task_id, req.room_id, workflow_id, req.agent_id)
    return CreateTaskResponse(task_id=task.task_id, state=task.state.value)


# ── Session management ────────────────────────────────────────────

@router.post("/create-session", response_model=CreateSessionResponse)
async def create_session(req: CreateSessionRequest):
    """Create shared context session (session_provision pattern)."""
    sess = SessionState(
        scope=req.scope,
        room_id=req.room_id,
        related_rooms=req.related_rooms,
    )
    store.sessions[sess.session_id] = sess
    logger.info("session created: %s scope=%s room=%s", sess.session_id, req.scope.value, req.room_id)
    return CreateSessionResponse(session_id=sess.session_id)


# ── Room status / lifecycle ───────────────────────────────────────

@router.get("/room-status/{room_id}", response_model=RoomStatusResponse)
async def room_status(room_id: str):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    return RoomStatusResponse(
        room_id=spec.room_id,
        name=spec.name,
        archived=spec.archived,
        active_task_count=len(find_active_tasks(room_id, store)),
        completed_task_count=get_completed_task_count(room_id, store),
        task_history=get_task_history(room_id, store),
    )


@router.post("/room-archive/{room_id}")
async def room_archive(room_id: str):
    """Archive a room (irreversible). Only if no active tasks."""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    active = find_active_tasks(room_id, store)
    if active:
        raise HTTPException(400, f"Cannot archive: {len(active)} active task(s)")

    spec.archived = True
    logger.info("room archived: %s", room_id)
    return {"room_id": room_id, "archived": True}


@router.get("/list-rooms")
async def list_rooms():
    items = []
    for spec in store.room_specs.values():
        wb = store.workflow_bindings.get(spec.room_id)
        default_wf = ""
        if wb:
            defaults = [e for e in wb.available if e.is_default]
            if defaults:
                default_wf = defaults[0].workflow_id
            elif wb.available:
                default_wf = wb.available[0].workflow_id

        active = find_active_tasks(spec.room_id, store)
        task_history = get_task_history(spec.room_id, store)

        # Derive state: archived > active > idle
        if spec.archived:
            state = "archived"
        elif active:
            state = "active"
        else:
            state = "idle"

        current_task_id = active[0].task_id if active else None

        items.append({
            "room_id": spec.room_id,
            "name": spec.name,
            "description": spec.description,
            "state": state,
            "workflow_id": default_wf,
            "current_task_id": current_task_id,
            "run_count": len(task_history),
            "task_history": task_history,
            "archived": spec.archived,
            "created_at": spec.created_at.isoformat() if spec.created_at else None,
        })
    return items


@router.get("/list-skills")
async def list_skills():
    items = []
    for skill in store.skills.values():
        items.append({
            "skill_id": skill.skill_id,
            "name": skill.name,
            "skill_type": skill.skill_type.value if hasattr(skill.skill_type, 'value') else str(skill.skill_type),
            "expression": skill.expression.model_dump(mode="json") if skill.expression else None,
            "constraints": skill.constraints.model_dump(mode="json") if skill.constraints else None,
        })
    return items


@router.get("/room-nails/{room_id}")
async def room_nails(room_id: str):
    """List organ nails produced by a specific room.

    Governance: organ nails are room artifacts, not independent entities.
    行械钉 ⊂ 器官钉 ⊂ Room (task artifacts). No global nail listing.
    """
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    # Only scan tasks belonging to this room
    room_task_ids = {t.task_id for t in store.tasks.values() if t.room_id == room_id}

    nails = []
    task_artifacts: dict[str, list] = {}
    for art in store.artifacts.values():
        if art.task_id in room_task_ids and art.artifact_type in (
                "nail_blueprint", "final_nail", "material_list",
                "material_verdict", "forge_verdict"):
            task_artifacts.setdefault(art.task_id, []).append(art)

    for task_id, arts in task_artifacts.items():
        blueprint = None
        verdict = None
        scout = None
        for a in arts:
            if a.artifact_type == "nail_blueprint":
                blueprint = a
            elif a.artifact_type == "final_nail":
                verdict = a
            elif a.artifact_type == "material_list":
                scout = a

        if not blueprint:
            continue

        task = store.tasks.get(task_id)
        review = store.human_reviews.get(task_id)

        nail_content = blueprint.content if isinstance(blueprint.content, dict) else {}
        verdict_content = verdict.content if verdict and isinstance(verdict.content, dict) else {}
        scout_content = scout.content if scout and isinstance(scout.content, dict) else {}

        nails.append({
            "nail_id": nail_content.get("nail_id", blueprint.artifact_id),
            "artifact_id": blueprint.artifact_id,
            "task_id": task_id,
            "room_id": room_id,
            "state": task.state.value if task and hasattr(task.state, 'value') else str(task.state) if task else "unknown",
            "version": blueprint.version,
            "created_at": blueprint.created_at.isoformat(),
            # Blueprint fields
            "formula": nail_content.get("formula", ""),
            "state_chain": nail_content.get("state_chain", []),
            "content_facets": nail_content.get("content_facets", {}),
            "atoms": nail_content.get("atoms", []),
            "structure": nail_content.get("structure", {}),
            "nail_yaml": nail_content.get("nail_yaml", ""),
            # Quality verdict
            "verdict": verdict_content.get("verdict", ""),
            "redundancy_score": verdict_content.get("redundancy_score"),
            "organ_fit_score": verdict_content.get("organ_fit_score"),
            "evolution_score": verdict_content.get("evolution_score"),
            "similar_nails": verdict_content.get("similar_nails", []),
            "final_recommendation": verdict_content.get("final_recommendation", ""),
            # Origin
            "order_summary": scout_content.get("order_summary", ""),
            # Review
            "review_score": review.score if review else None,
            "review_decision": review.rounds[-1].decision.value if review and review.rounds else None,
        })

    return nails


# ── Demo setup ────────────────────────────────────────────────────

@router.post("/setup-demo", response_model=SetupDemoResponse)
async def setup_demo():
    """Create a sample 3-node workflow: Requirements -> Design -> Code."""
    store.clear()
    password = "demo123"

    # 1. Register skills
    skills = []
    for name in ["Requirement Analyzer", "Tech Designer", "Code Generator"]:
        s = Skill(
            name=name,
            skeleton=SkeletonProtocol(formula=f"{name} execution chain"),
        )
        store.skills[s.skill_id] = s
        skills.append(s)

    # 2. Create node templates
    nt1 = NodeTemplate(
        name="Requirement Analysis",
        description="Parse and structure raw requirements",
        node_type=NodeType.alignment,
        skills=NodeSkills(main_skill_id=skills[0].skill_id),
        input=NodeInput(source=InputSource.external,
                        input_schema=InputSchema(type="requirement_doc", format="markdown",
                                                 required_fields=["title", "description"])),
        output=NodeOutput(artifact_type="requirement_spec", format="yaml",
                          required_fields=["entities", "rules", "data_flow"]),
        allowed_scripts=["validate_req_schema"],
        structural_validation_rules=[
            ValidationRule(rule_id="vr-01", type=ValidationRuleType.field_check,
                           target="entities,rules,data_flow",
                           description="Required fields present"),
        ],
    )
    nt2 = NodeTemplate(
        name="Tech Design",
        description="Create technical design from requirements",
        node_type=NodeType.production,
        skills=NodeSkills(main_skill_id=skills[1].skill_id),
        input=NodeInput(source=InputSource.upstream,
                        input_schema=InputSchema(type="requirement_spec", format="yaml")),
        output=NodeOutput(artifact_type="tech_design", format="markdown",
                          required_fields=["architecture", "api_spec", "data_model"]),
        structural_validation_rules=[
            ValidationRule(rule_id="vr-02", type=ValidationRuleType.field_check,
                           target="architecture,api_spec,data_model",
                           description="Required fields present"),
        ],
    )
    nt3 = NodeTemplate(
        name="Code Generation",
        description="Generate code from tech design",
        node_type=NodeType.production,
        skills=NodeSkills(main_skill_id=skills[2].skill_id),
        input=NodeInput(source=InputSource.upstream,
                        input_schema=InputSchema(type="tech_design", format="markdown")),
        output=NodeOutput(artifact_type="source_code", format="python",
                          required_fields=["main_module", "tests"]),
        allowed_scripts=["run_tests", "lint_check"],
        structural_validation_rules=[
            ValidationRule(rule_id="vr-03", type=ValidationRuleType.field_check,
                           target="main_module,tests",
                           description="Required fields present"),
        ],
        quality_gate=QualityGate(human_review_required=True),
    )

    for nt in [nt1, nt2, nt3]:
        store.node_templates[nt.node_template_id] = nt

    # 3. Create workflow
    wf = WorkflowDefinition(
        name="Requirements to Code",
        steps=[
            WorkflowStep(
                node_template_id=nt1.node_template_id, position=1,
                input_binding=InputBinding(source=InputSource.external),
            ),
            WorkflowStep(
                node_template_id=nt2.node_template_id, position=2,
                input_binding=InputBinding(source=InputSource.upstream),
            ),
            WorkflowStep(
                node_template_id=nt3.node_template_id, position=3, is_final=True,
                input_binding=InputBinding(source=InputSource.upstream),
                on_human_reject="restart_workflow",
            ),
        ],
    )
    wf.steps[0].on_success = wf.steps[1].step_id
    wf.steps[1].on_success = wf.steps[2].step_id
    wf.steps[2].on_success = "complete"
    wf.steps[1].input_binding.upstream_step_id = wf.steps[0].step_id
    wf.steps[2].input_binding.upstream_step_id = wf.steps[1].step_id
    store.workflows[wf.workflow_id] = wf

    # 4. Setup room (v2.1 pattern)
    spec = RoomSpec(name="Demo Room", credentials_hash=password)
    store.room_specs[spec.room_id] = spec

    # Bindings
    store.workflow_bindings[spec.room_id] = WorkflowBinding(
        available=[WorkflowBindingEntry(workflow_id=wf.workflow_id, is_default=True)],
    )
    store.skill_bindings[spec.room_id] = SkillBinding(
        bindings=[SkillBindingEntry(skill_id=s.skill_id) for s in skills],
    )
    store.node_bindings[spec.room_id] = NodeBinding(
        bindings=[NodeBindingEntry(node_template_id=nt.node_template_id)
                  for nt in [nt1, nt2, nt3]],
    )

    # 5. Create task (v2.1: no RoomRun)
    task = Task(
        workflow_id=wf.workflow_id,
        room_id=spec.room_id,
        assigned_agent_id="demo-agent",
        assigned_reviewer_id="demo-reviewer",
        state=TaskState.ready,
    )
    seat = Seat(task_id=task.task_id)
    task.seat_id = seat.seat_id
    store.tasks[task.task_id] = task
    store.seats[seat.seat_id] = seat

    return SetupDemoResponse(
        room_id=spec.room_id,
        task_id=task.task_id,
        workflow_id=wf.workflow_id,
        password=password,
    )
