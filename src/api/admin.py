"""Admin API — derived from docs/matrix-spec.yaml api.admin section."""

import logging
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel
from typing import Any, Optional

logger = logging.getLogger("matrix.admin")

from ..models import (
    Skill, NodeTemplate, WorkflowDefinition, WorkflowStep,
    RoomSpec, RoomRun, RoomRunStatus, Seat, Task, Plugin, InputBinding,
    NodeInput, NodeOutput, NodeSkills, InputSchema, InputSource,
    ValidationRule, ValidationRuleType, QualityGate, RetryPolicy,
    SkeletonProtocol, NodeType, ArtifactRole,
    TaskState, RoomState, _id,
)
from ..store import store
from ..engine import (
    TASK_MACHINE, ROOM_RUN_MACHINE,
    get_active_run, derive_room_state, get_run_count, get_run_history,
)

router = APIRouter()


# ── Request/Response models ───────────────────────────────────────

class RegisterSkillResponse(BaseModel):
    skill_id: str


class CreateNodeTemplateResponse(BaseModel):
    node_template_id: str


class CreateWorkflowResponse(BaseModel):
    workflow_id: str


class CreateRoomRequest(BaseModel):
    name: str
    workflow_id: str
    password: str
    description: str = ""
    scripts: list[str] = []
    context_tools: list[str] = []


class CreateRoomResponse(BaseModel):
    room_id: str
    plugin_id: str
    seat_id: str


class CreateTaskRequest(BaseModel):
    room_id: str
    agent_id: str
    reviewer_id: str
    external_input: Any = None


class CreateTaskResponse(BaseModel):
    task_id: str


class SetupDemoResponse(BaseModel):
    room_id: str
    task_id: str
    workflow_id: str
    password: str


class RoomStatusResponse(BaseModel):
    room_id: str
    name: str
    state: str
    run_count: int
    current_task_id: Optional[str] = None
    task_history: list[str] = []
    workflow_id: str
    context_summary: dict[str, int] = {}


class RoomActionResponse(BaseModel):
    room_id: str
    old_state: str
    new_state: str


# ── Endpoints ─────────────────────────────────────────────────────

@router.post("/register-skill", response_model=RegisterSkillResponse)
async def register_skill(skill: Skill):
    store.skills[skill.skill_id] = skill
    logger.info("skill registered: %s (%s)", skill.skill_id, skill.name)
    return RegisterSkillResponse(skill_id=skill.skill_id)


@router.post("/create-node-template", response_model=CreateNodeTemplateResponse)
async def create_node_template(nt: NodeTemplate):
    # validates: skill_ids exist in registry
    if nt.skills.main_skill_id not in store.skills:
        raise HTTPException(400, f"Main skill not found: {nt.skills.main_skill_id}")
    for sid in nt.skills.attached_skill_ids:
        if sid not in store.skills:
            raise HTTPException(400, f"Attached skill not found: {sid}")
    store.node_templates[nt.node_template_id] = nt
    return CreateNodeTemplateResponse(node_template_id=nt.node_template_id)


@router.post("/create-workflow", response_model=CreateWorkflowResponse)
async def create_workflow(wf: WorkflowDefinition):
    # validates: node_template_ids exist
    for step in wf.steps:
        if step.node_template_id not in store.node_templates:
            raise HTTPException(400, f"Node template not found: {step.node_template_id}")

    # validates: positions contiguous 1..n
    positions = sorted(s.position for s in wf.steps)
    expected = list(range(1, len(wf.steps) + 1))
    if positions != expected:
        raise HTTPException(400, f"Step positions must be 1..{len(wf.steps)}, got {positions}")

    # validates: exactly one is_final=true, must be last
    finals = [s for s in wf.steps if s.is_final]
    if len(finals) != 1:
        raise HTTPException(400, f"Exactly 1 final step required, got {len(finals)}")
    last_step = max(wf.steps, key=lambda s: s.position)
    if not last_step.is_final:
        raise HTTPException(400, "Final step must be the last step by position")

    # validates: on_success references valid step_id or "complete"
    step_ids = {s.step_id for s in wf.steps}
    for step in wf.steps:
        if step.on_success not in ("complete", *step_ids):
            raise HTTPException(400, f"Step {step.step_id}.on_success -> unknown: {step.on_success}")

    # sort steps by position for indexed access
    wf.steps.sort(key=lambda s: s.position)

    # auto-wire linear workflow: on_success + upstream_step_id
    for i, step in enumerate(wf.steps):
        if i < len(wf.steps) - 1:
            # wire on_success to next step if not already set or set to placeholder
            if step.on_success in ("", "next", "complete") and not step.is_final:
                step.on_success = wf.steps[i + 1].step_id
        else:
            step.on_success = "complete"

        # wire upstream_step_id for upstream-sourced steps
        if i > 0 and step.input_binding.source == InputSource.upstream:
            if not step.input_binding.upstream_step_id:
                step.input_binding.upstream_step_id = wf.steps[i - 1].step_id

    store.workflows[wf.workflow_id] = wf
    return CreateWorkflowResponse(workflow_id=wf.workflow_id)


@router.post("/create-room", response_model=CreateRoomResponse)
async def create_room(req: CreateRoomRequest):
    if req.workflow_id not in store.workflows:
        raise HTTPException(400, f"Workflow not found: {req.workflow_id}")

    spec = RoomSpec(
        name=req.name,
        description=req.description,
        credentials_hash=req.password,
        workflow_id=req.workflow_id,
        scripts=req.scripts,
        context_tools=req.context_tools,
    )
    plugin = Plugin(room_id=spec.room_id)
    seat = Seat(room_id=spec.room_id)

    spec.plugin_id = plugin.plugin_id
    spec.seat_id = seat.seat_id

    store.room_specs[spec.room_id] = spec
    store.plugins[plugin.plugin_id] = plugin
    store.seats[seat.seat_id] = seat

    logger.info("room created: %s (%s) workflow=%s", spec.room_id, req.name, req.workflow_id)
    return CreateRoomResponse(
        room_id=spec.room_id,
        plugin_id=plugin.plugin_id,
        seat_id=seat.seat_id,
    )


@router.post("/create-task", response_model=CreateTaskResponse)
async def create_task(req: CreateTaskRequest):
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    # pre: room must be idle (no active run, not archived)
    state = derive_room_state(spec, store)
    if state != RoomState.idle:
        raise HTTPException(400,
            f"Room must be idle to accept tasks (current: {state.value})")

    task = Task(
        workflow_id=spec.workflow_id,
        room_id=spec.room_id,
        assigned_agent_id=req.agent_id,
        assigned_reviewer_id=req.reviewer_id,
    )

    # task: created -> ready
    task.state = TaskState.ready
    store.tasks[task.task_id] = task

    # Create a new RoomRun (room becomes "active")
    run = RoomRun(
        room_id=spec.room_id,
        task_id=task.task_id,
        status=RoomRunStatus.active,
    )
    store.room_runs[run.run_id] = run

    # Store external_input as an artifact so Node 1 (external source) can access it
    if req.external_input is not None:
        from ..models import Artifact
        ext_artifact = Artifact(
            task_id=task.task_id,
            node_id="external-input",
            artifact_type="external_input",
            content=req.external_input,
            version=0,
            created_by="admin",
        )
        store.artifacts[ext_artifact.artifact_id] = ext_artifact

    run_num = get_run_count(spec.room_id, store) + 1
    has_input = req.external_input is not None
    logger.info("task created: %s room=%s run=#%d agent=%s external_input=%s",
                task.task_id, req.room_id, run_num, req.agent_id, has_input)
    return CreateTaskResponse(task_id=task.task_id)


# ── Room lifecycle: status / pause / resume / archive ─────────────

@router.get("/room-status/{room_id}", response_model=RoomStatusResponse)
async def room_status(room_id: str):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    state = derive_room_state(spec, store)
    active_run = get_active_run(room_id, store)

    return RoomStatusResponse(
        room_id=spec.room_id,
        name=spec.name,
        state=state.value,
        run_count=get_run_count(room_id, store),
        current_task_id=active_run.task_id if active_run else None,
        task_history=get_run_history(room_id, store),
        workflow_id=spec.workflow_id,
        context_summary={
            "threads": len(spec.communication.threads),
        },
    )


@router.post("/room-pause/{room_id}", response_model=RoomActionResponse)
async def room_pause(room_id: str):
    """暂停房间 (active → paused)。运行中的任务会被挂起。"""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    active_run = get_active_run(room_id, store)
    if not active_run or active_run.status != RoomRunStatus.active:
        raise HTTPException(400, "Can only pause active rooms")

    active_run.status = RoomRunStatus.paused
    # 挂起当前任务
    if active_run.task_id:
        task = store.tasks.get(active_run.task_id)
        if task and task.state == TaskState.running:
            task.state = TaskState.blocked

    logger.info("room paused: %s", room_id)
    return RoomActionResponse(room_id=room_id, old_state="active", new_state="paused")


@router.post("/room-resume/{room_id}", response_model=RoomActionResponse)
async def room_resume(room_id: str):
    """恢复房间 (paused → idle)。结束当前 run，需要重新创建任务来激活。"""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    active_run = get_active_run(room_id, store)
    if not active_run or active_run.status != RoomRunStatus.paused:
        raise HTTPException(400, "Can only resume paused rooms")

    from datetime import datetime
    active_run.status = RoomRunStatus.completed
    active_run.completed_at = datetime.utcnow()
    logger.info("room resumed: %s → idle", room_id)
    return RoomActionResponse(room_id=room_id, old_state="paused", new_state="idle")


@router.post("/room-archive/{room_id}", response_model=RoomActionResponse)
async def room_archive(room_id: str):
    """永久下线房间 (idle → archived)。不可逆。"""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    state = derive_room_state(spec, store)
    if state != RoomState.idle:
        raise HTTPException(400, f"Can only archive idle rooms (current: {state.value})")

    spec.archived = True
    run_count = get_run_count(room_id, store)
    logger.info("room archived: %s (ran %d tasks)", room_id, run_count)
    return RoomActionResponse(room_id=room_id, old_state="idle", new_state="archived")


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
    templates = []

    # Node 1: Requirement Analysis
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

    # Node 2: Tech Design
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

    # Node 3: Code Generation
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
        templates.append(nt)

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
    # wire on_success and upstream_step_ids
    wf.steps[0].on_success = wf.steps[1].step_id
    wf.steps[1].on_success = wf.steps[2].step_id
    wf.steps[2].on_success = "complete"
    wf.steps[1].input_binding.upstream_step_id = wf.steps[0].step_id
    wf.steps[2].input_binding.upstream_step_id = wf.steps[1].step_id

    store.workflows[wf.workflow_id] = wf

    # 4. Create room
    spec = RoomSpec(name="Demo Room", credentials_hash=password, workflow_id=wf.workflow_id)
    plugin = Plugin(room_id=spec.room_id, work_manual={
        "greeting": "Welcome to the Demo Room.",
        "workflow": "Requirements -> Tech Design -> Code Generation",
        "rules": "Submit artifacts with all required fields. Max 3 retries per node.",
    })
    seat = Seat(room_id=spec.room_id)
    spec.plugin_id = plugin.plugin_id
    spec.seat_id = seat.seat_id

    store.room_specs[spec.room_id] = spec
    store.plugins[plugin.plugin_id] = plugin
    store.seats[seat.seat_id] = seat

    # 5. Create task + run
    task = Task(
        workflow_id=wf.workflow_id,
        room_id=spec.room_id,
        assigned_agent_id="demo-agent",
        assigned_reviewer_id="demo-reviewer",
        state=TaskState.ready,
    )
    store.tasks[task.task_id] = task

    run = RoomRun(room_id=spec.room_id, task_id=task.task_id)
    store.room_runs[run.run_id] = run

    return SetupDemoResponse(
        room_id=spec.room_id,
        task_id=task.task_id,
        workflow_id=wf.workflow_id,
        password=password,
    )
