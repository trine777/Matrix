"""
Admin API — 6 endpoints for static definitions.
POST /register-skill, /create-node-template, /create-workflow,
     /create-room, /create-task, /setup-demo
Generated from v2_artifacts.json.
"""
from __future__ import annotations

import hashlib
from typing import Any, Optional

from fastapi import APIRouter, HTTPException
from pydantic import BaseModel, Field

from ..engine import ROOM_MACHINE, TASK_MACHINE
from ..models import (
    ArtifactRole,
    InputBinding,
    InputSource,
    NodeInput,
    NodeOutput,
    NodeSkills,
    NodeTemplate,
    NodeType,
    Plugin,
    QualityGate,
    RetryPolicy,
    Room,
    Seat,
    Skill,
    SkillConstraints,
    SkillType,
    Task,
    TaskState,
    ValidationRule,
    ValidationRuleType,
    WorkflowDefinition,
    WorkflowStep,
    _uid,
)
from ..store import store

router = APIRouter()


# ── Request / Response schemas ───────────────────────────────────────────────

class RegisterSkillReq(BaseModel):
    name: str
    skill_type: SkillType = SkillType.execution
    constraints: Optional[SkillConstraints] = None


class CreateNodeTemplateReq(BaseModel):
    name: str
    description: str = ""
    node_type: NodeType = NodeType.production
    main_skill_id: str
    attached_skill_ids: list[str] = Field(default_factory=list)
    input: Optional[NodeInput] = None
    output: Optional[NodeOutput] = None
    allowed_scripts: list[str] = Field(default_factory=list)
    allowed_context_tools: list[str] = Field(default_factory=list)
    structural_validation_rules: list[ValidationRule] = Field(default_factory=list)
    quality_gate: Optional[QualityGate] = None
    retry_policy: Optional[RetryPolicy] = None


class WorkflowStepReq(BaseModel):
    node_template_id: str
    position: int
    is_final: bool = False
    input_binding: Optional[InputBinding] = None
    on_success: Optional[str] = None
    on_validation_fail: Optional[str] = None
    on_max_retries_exceeded: Optional[str] = None
    on_human_reject: Optional[str] = None


class CreateWorkflowReq(BaseModel):
    name: str
    description: str = ""
    steps: list[WorkflowStepReq]


class CreateRoomReq(BaseModel):
    name: str
    description: str = ""
    workflow_id: str
    credentials: str = ""
    work_manual: dict[str, Any] = Field(default_factory=dict)
    created_by: str = ""


class CreateTaskReq(BaseModel):
    workflow_id: str
    room_id: str
    assigned_reviewer_id: str = ""
    max_revision_rounds: int = 3


# ── Endpoints ────────────────────────────────────────────────────────────────

@router.post("/register-skill")
def register_skill(req: RegisterSkillReq) -> dict:
    skill = Skill(
        name=req.name,
        skill_type=req.skill_type,
        constraints=req.constraints,
    )
    store.skills[skill.skill_id] = skill
    return {"skill_id": skill.skill_id, "skill": skill.model_dump()}


@router.post("/create-node-template")
def create_node_template(req: CreateNodeTemplateReq) -> dict:
    # Validate skill ids exist
    if req.main_skill_id not in store.skills:
        raise HTTPException(400, f"main_skill_id '{req.main_skill_id}' not found")
    for sid in req.attached_skill_ids:
        if sid not in store.skills:
            raise HTTPException(400, f"attached_skill_id '{sid}' not found")

    nt = NodeTemplate(
        name=req.name,
        description=req.description,
        node_type=req.node_type,
        skills=NodeSkills(
            main_skill_id=req.main_skill_id,
            attached_skill_ids=req.attached_skill_ids,
        ),
        input=req.input or NodeInput(),
        output=req.output or NodeOutput(),
        allowed_scripts=req.allowed_scripts,
        allowed_context_tools=req.allowed_context_tools,
        structural_validation_rules=req.structural_validation_rules,
        quality_gate=req.quality_gate,
        retry_policy=req.retry_policy or RetryPolicy(),
    )
    store.node_templates[nt.node_template_id] = nt
    return {"node_template_id": nt.node_template_id, "node_template": nt.model_dump()}


@router.post("/create-workflow")
def create_workflow(req: CreateWorkflowReq) -> dict:
    # Validate positions are 1..n contiguous
    positions = sorted(s.position for s in req.steps)
    expected = list(range(1, len(req.steps) + 1))
    if positions != expected:
        raise HTTPException(400, f"Positions must be contiguous 1..n, got {positions}")

    # Validate exactly 1 is_final at the last position
    finals = [s for s in req.steps if s.is_final]
    if len(finals) != 1:
        raise HTTPException(400, f"Exactly 1 step must be is_final, got {len(finals)}")
    if finals[0].position != len(req.steps):
        raise HTTPException(400, "is_final must be on the last position step")

    # Validate node_template_ids exist
    for s in req.steps:
        if s.node_template_id not in store.node_templates:
            raise HTTPException(400, f"node_template_id '{s.node_template_id}' not found")

    # Build workflow steps (sorted by position)
    sorted_steps = sorted(req.steps, key=lambda s: s.position)
    steps = []
    for s in sorted_steps:
        ws = WorkflowStep(
            node_template_id=s.node_template_id,
            position=s.position,
            is_final=s.is_final,
            input_binding=s.input_binding,
            on_success=s.on_success,
            on_validation_fail=s.on_validation_fail,
            on_max_retries_exceeded=s.on_max_retries_exceeded,
            on_human_reject=s.on_human_reject,
        )
        steps.append(ws)

    wf = WorkflowDefinition(
        name=req.name,
        description=req.description,
        steps=steps,
    )
    store.workflows[wf.workflow_id] = wf
    return {"workflow_id": wf.workflow_id, "workflow": wf.model_dump()}


@router.post("/create-room")
def create_room(req: CreateRoomReq) -> dict:
    if req.workflow_id not in store.workflows:
        raise HTTPException(400, f"workflow_id '{req.workflow_id}' not found")

    cred_hash = hashlib.sha256(req.credentials.encode()).hexdigest() if req.credentials else ""

    room = Room(
        name=req.name,
        description=req.description,
        workflow_id=req.workflow_id,
        credentials_hash=cred_hash,
        created_by=req.created_by,
    )
    plugin = Plugin(room_id=room.room_id, work_manual=req.work_manual)
    seat = Seat(room_id=room.room_id)

    room.plugin_id = plugin.plugin_id
    room.seat_id = seat.seat_id

    store.rooms[room.room_id] = room
    store.plugins[plugin.plugin_id] = plugin
    store.seats[seat.seat_id] = seat

    return {
        "room_id": room.room_id,
        "plugin_id": plugin.plugin_id,
        "seat_id": seat.seat_id,
        "room": room.model_dump(),
    }


@router.post("/create-task")
def create_task(req: CreateTaskReq) -> dict:
    if req.room_id not in store.rooms:
        raise HTTPException(400, f"room_id '{req.room_id}' not found")
    room = store.rooms[req.room_id]
    if room.state != "created":
        raise HTTPException(400, f"Room state must be 'created', got '{room.state}'")
    if req.workflow_id not in store.workflows:
        raise HTTPException(400, f"workflow_id '{req.workflow_id}' not found")

    # Guard: no active task on this room
    if room.current_task_id and room.current_task_id in store.tasks:
        existing = store.tasks[room.current_task_id]
        if existing.state not in (TaskState.closed, TaskState.failed):
            raise HTTPException(400, "Room already has an active task")

    task = Task(
        workflow_id=req.workflow_id,
        room_id=req.room_id,
        assigned_reviewer_id=req.assigned_reviewer_id or None,
        max_revision_rounds=req.max_revision_rounds,
    )

    # Transition task: created → ready (input_loaded)
    TASK_MACHINE.fire(task.state.value, "input_loaded")
    task.state = TaskState.ready

    room.current_task_id = task.task_id
    store.tasks[task.task_id] = task

    return {"task_id": task.task_id, "task": task.model_dump()}


@router.post("/setup-demo")
def setup_demo() -> dict:
    """Convenience: clear store, create 3 skills + 3 templates + 1 workflow + room + task."""
    store.clear()

    # 3 Skills
    s1 = Skill(name="alignment_skill", skill_type=SkillType.execution)
    s2 = Skill(name="production_skill", skill_type=SkillType.execution)
    s3 = Skill(name="validation_skill", skill_type=SkillType.execution)
    for s in [s1, s2, s3]:
        store.skills[s.skill_id] = s

    # 3 Node Templates
    nt1 = NodeTemplate(
        name="Alignment Node",
        description="Aligns understanding of the task",
        node_type=NodeType.alignment,
        skills=NodeSkills(main_skill_id=s1.skill_id),
        input=NodeInput(source=InputSource.none),
        output=NodeOutput(artifact_type=ArtifactRole.draft),
        structural_validation_rules=[
            ValidationRule(
                rule_type=ValidationRuleType.schema_check,
                target="content",
                description="Content must not be None",
            ),
        ],
        quality_gate=QualityGate(min_score=0.0, auto_approve=False),
        retry_policy=RetryPolicy(max_retries=3),
    )
    nt2 = NodeTemplate(
        name="Production Node",
        description="Produces the main artifact",
        node_type=NodeType.production,
        skills=NodeSkills(main_skill_id=s2.skill_id),
        input=NodeInput(
            source=InputSource.upstream,
            required_fields=["alignment_result"],
        ),
        output=NodeOutput(artifact_type=ArtifactRole.formal),
        structural_validation_rules=[
            ValidationRule(
                rule_type=ValidationRuleType.field_check,
                target="title,body",
                description="Must have title and body fields",
            ),
        ],
        quality_gate=QualityGate(min_score=0.0, auto_approve=False),
        retry_policy=RetryPolicy(max_retries=3),
    )
    nt3 = NodeTemplate(
        name="Validation Node",
        description="Validates the produced artifact",
        node_type=NodeType.validation,
        skills=NodeSkills(main_skill_id=s3.skill_id),
        input=NodeInput(
            source=InputSource.upstream,
            required_fields=["production_result"],
        ),
        output=NodeOutput(artifact_type=ArtifactRole.validation_report),
        structural_validation_rules=[
            ValidationRule(
                rule_type=ValidationRuleType.schema_check,
                target="content",
                description="Content must not be None",
            ),
        ],
        quality_gate=QualityGate(min_score=0.0, auto_approve=False),
        retry_policy=RetryPolicy(max_retries=3),
    )
    for nt in [nt1, nt2, nt3]:
        store.node_templates[nt.node_template_id] = nt

    # 1 Workflow with 3 steps
    steps = [
        WorkflowStep(
            node_template_id=nt1.node_template_id,
            position=1,
            is_final=False,
            input_binding=InputBinding(source=InputSource.none),
        ),
        WorkflowStep(
            node_template_id=nt2.node_template_id,
            position=2,
            is_final=False,
            input_binding=InputBinding(
                source=InputSource.upstream,
                upstream_step_id=None,  # will be set to step 1's step_id below
            ),
        ),
        WorkflowStep(
            node_template_id=nt3.node_template_id,
            position=3,
            is_final=True,
            input_binding=InputBinding(
                source=InputSource.upstream,
                upstream_step_id=None,
            ),
        ),
    ]
    # Wire upstream references
    steps[1].input_binding.upstream_step_id = steps[0].step_id
    steps[2].input_binding.upstream_step_id = steps[1].step_id

    wf = WorkflowDefinition(
        name="Demo Workflow",
        description="3-node alignment→production→validation",
        steps=steps,
    )
    store.workflows[wf.workflow_id] = wf

    # Room + Plugin + Seat
    cred_hash = hashlib.sha256(b"demo-password").hexdigest()
    room = Room(
        name="Demo Room",
        description="Auto-created demo room",
        workflow_id=wf.workflow_id,
        credentials_hash=cred_hash,
        created_by="admin",
    )
    plugin = Plugin(
        room_id=room.room_id,
        work_manual={"instructions": "Complete the 3-node workflow"},
    )
    seat = Seat(room_id=room.room_id)
    room.plugin_id = plugin.plugin_id
    room.seat_id = seat.seat_id

    store.rooms[room.room_id] = room
    store.plugins[plugin.plugin_id] = plugin
    store.seats[seat.seat_id] = seat

    # Task (created → ready)
    task = Task(
        workflow_id=wf.workflow_id,
        room_id=room.room_id,
        max_revision_rounds=3,
    )
    task.state = TaskState.ready
    room.current_task_id = task.task_id
    store.tasks[task.task_id] = task

    return {
        "room_id": room.room_id,
        "plugin_id": plugin.plugin_id,
        "seat_id": seat.seat_id,
        "task_id": task.task_id,
        "workflow_id": wf.workflow_id,
        "credentials": "demo-password",
        "node_template_ids": [nt1.node_template_id, nt2.node_template_id, nt3.node_template_id],
        "step_ids": [s.step_id for s in steps],
    }
