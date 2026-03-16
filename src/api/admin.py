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
    Skill, NodeTemplate, WorkflowDefinition, WorkflowStep, WorkflowType,
    RoomSpec, SkillBinding, SkillBindingEntry, NodeBinding, NodeBindingEntry,
    WorkflowBinding, WorkflowBindingEntry,
    Task, Seat, SessionState, SessionScope,
    InputBinding, NodeInput, NodeOutput, NodeSkills, InputSchema, InputSource,
    ValidationRule, ValidationRuleType, QualityGate, RetryPolicy,
    SkeletonProtocol, NodeType, ArtifactRole, BindingRole,
    ExpressionPlugin, ExpressionTemplate,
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
    room_id: str = ""
    workflow_id: str = ""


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


# ── Room evolution (add/remove node) ─────────────────────────────

class NodeDefinition(BaseModel):
    """Lightweight node definition for room-add-node / room-evolve."""
    name: str
    description: str = ""
    node_type: str = "production"           # alignment | production | validation
    position: int = -1                      # -1 = append at end
    artifact_type: str = ""                 # output artifact type
    required_fields: list[str] = []         # output required fields
    allowed_context_tools: list[str] = []   # e.g. ["web_search"]
    prompt_system: str = ""                 # skill system prompt
    prompt_user: str = ""                   # skill user prompt
    temperature: float = 0.3
    max_tokens: int = 4000


class RoomAddNodeRequest(BaseModel):
    room_id: str
    node: NodeDefinition
    dry_run: bool = False               # preview only, no mutation


class RoomAddNodeResponse(BaseModel):
    room_id: str
    workflow_id: str                     # new workflow (empty if dry_run)
    skill_id: str
    node_template_id: str
    step_count: int
    dry_run: bool = False
    changeset: list[str] = []           # human-readable change list


class RoomEvolveRequest(BaseModel):
    room_id: str
    nodes: list[NodeDefinition]
    workflow_name: str = ""
    dry_run: bool = False


class RoomEvolveResponse(BaseModel):
    room_id: str
    workflow_id: str
    skill_ids: list[str]
    node_template_ids: list[str]
    step_count: int
    dry_run: bool = False
    changeset: list[str] = []


class RoomRemoveNodeRequest(BaseModel):
    room_id: str
    step_id: str
    dry_run: bool = False


class RoomRemoveNodeResponse(BaseModel):
    room_id: str
    workflow_id: str
    step_count: int
    dry_run: bool = False
    changeset: list[str] = []


class RoomStatusResponse(BaseModel):
    room_id: str
    name: str
    archived: bool
    active_task_count: int
    completed_task_count: int
    task_history: list[str] = []


# ── Room definition / runtime split ──────────────────────────────

class RoomDefinitionResponse(BaseModel):
    room_id: str
    name: str
    description: str
    version: str
    archived: bool
    created_at: Optional[str] = None
    workflow_id: str = ""
    workflow_name: str = ""
    step_count: int = 0
    nodes: list[dict[str, Any]] = []      # [{step_id, name, node_type, artifact_type, ...}]
    skill_ids: list[str] = []
    context_tools: list[str] = []


class RoomRuntimeResponse(BaseModel):
    room_id: str
    room_state: str                       # idle | active | archived
    active_task_count: int
    completed_task_count: int
    active_tasks: list[dict[str, Any]] = []   # [{task_id, state, step, agent_id}]
    recent_task_ids: list[str] = []       # last 5 task IDs (full history via list-tasks)


class RoomVersionEntry(BaseModel):
    workflow_id: str
    workflow_name: str
    step_count: int
    is_default: bool
    nodes: list[str] = []                 # node names in order


class RoomVersionsResponse(BaseModel):
    room_id: str
    versions: list[RoomVersionEntry] = []


class EventEntry(BaseModel):
    timestamp: str
    type: str                             # task_created | state_change | artifact_submitted | review_decided | ...
    detail: dict[str, Any] = {}


class TaskEventsResponse(BaseModel):
    task_id: str
    events: list[EventEntry] = []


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


@router.post("/create-room", response_model=CreateRoomResponse, deprecated=True)
async def create_room(req: CreateRoomRequest):
    """DEPRECATED (remove in v0.4). Use setup-room instead."""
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
    return CreateTaskResponse(
        task_id=task.task_id, state=task.state.value,
        room_id=req.room_id, workflow_id=workflow_id,
    )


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


# ── Task listing + Artifact read ──────────────────────────────────

@router.get("/list-tasks")
async def list_tasks(
    room_id: Optional[str] = None,
    state: Optional[str] = None,
    limit: int = 50,
    offset: int = 0,
):
    """List tasks with optional filters."""
    items = []
    for task in store.tasks.values():
        if room_id and task.room_id != room_id:
            continue
        if state and task.state.value != state:
            continue
        spec = store.room_specs.get(task.room_id)
        items.append({
            "task_id": task.task_id,
            "room_id": task.room_id,
            "room_name": spec.name if spec else "",
            "workflow_id": task.workflow_id,
            "state": task.state.value,
            "current_step_index": task.current_step_index,
            "agent_id": task.assigned_agent_id,
            "reviewer_id": task.assigned_reviewer_id,
            "retry_count": task.retry_count,
            "artifact_revision": task.artifact_revision,
            "created_at": task.created_at.isoformat(),
            "completed_at": task.completed_at.isoformat() if task.completed_at else None,
        })
    items.sort(key=lambda x: x["created_at"], reverse=True)
    total = len(items)
    return {"total": total, "offset": offset, "limit": limit,
            "tasks": items[offset:offset + limit]}


@router.get("/artifact/{artifact_id}")
async def get_artifact(artifact_id: str):
    """Read a single artifact by ID."""
    art = store.artifacts.get(artifact_id)
    if not art:
        raise HTTPException(404, "Artifact not found")

    # Resolve node name
    node_name = art.node_id
    task = store.tasks.get(art.task_id)
    if task:
        wf = store.workflows.get(task.workflow_id)
        if wf:
            for s in wf.steps:
                if s.step_id == art.node_id:
                    nt = store.node_templates.get(s.node_template_id)
                    if nt:
                        node_name = nt.name
                    break

    return {
        "artifact_id": art.artifact_id,
        "task_id": art.task_id,
        "node_id": art.node_id,
        "node_name": node_name,
        "artifact_type": art.artifact_type,
        "version": art.version,
        "content": art.content,
        "created_at": art.created_at.isoformat(),
        "created_by": art.created_by,
    }


@router.get("/task-artifacts/{task_id}")
async def get_task_artifacts(task_id: str):
    """List all artifacts for a task, grouped by node."""
    task = store.tasks.get(task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    wf = store.workflows.get(task.workflow_id)
    arts = sorted(
        [a for a in store.artifacts.values() if a.task_id == task_id],
        key=lambda a: (a.node_id, a.version),
    )

    items = []
    for a in arts:
        node_name = a.node_id
        if wf:
            for s in wf.steps:
                if s.step_id == a.node_id:
                    nt = store.node_templates.get(s.node_template_id)
                    if nt:
                        node_name = nt.name
                    break
        items.append({
            "artifact_id": a.artifact_id,
            "node_id": a.node_id,
            "node_name": node_name,
            "artifact_type": a.artifact_type,
            "version": a.version,
            "content": a.content,
            "created_at": a.created_at.isoformat(),
        })

    return {"task_id": task_id, "count": len(items), "artifacts": items}


# ── Room events ──────────────────────────────────────────────────

@router.get("/room-events/{room_id}")
async def room_events(room_id: str):
    """Room-level event stream — only room lifecycle and evolution events.
    Task details belong in task-events/{task_id}."""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    events: list[dict] = []

    # Room creation
    events.append({
        "timestamp": spec.created_at.isoformat(),
        "type": "room_created",
        "detail": {"name": spec.name},
    })

    # Workflow version history (evolution events)
    wb = store.workflow_bindings.get(room_id)
    if wb:
        for entry in wb.available:
            wf = store.workflows.get(entry.workflow_id)
            if wf:
                node_names = []
                for s in wf.steps:
                    nt = store.node_templates.get(s.node_template_id)
                    node_names.append(nt.name if nt else s.node_template_id)
                events.append({
                    "timestamp": spec.created_at.isoformat(),  # approx
                    "type": "workflow_bound",
                    "detail": {
                        "workflow_id": wf.workflow_id,
                        "workflow_name": wf.name,
                        "step_count": len(wf.steps),
                        "nodes": node_names,
                        "is_default": entry.is_default,
                    },
                })

    # Archive
    if spec.archived:
        events.append({
            "timestamp": spec.created_at.isoformat(),  # approx
            "type": "room_archived",
            "detail": {},
        })

    events.sort(key=lambda e: e["timestamp"])
    return {"room_id": room_id, "events": [EventEntry(**e) for e in events]}


# ── Room status / lifecycle ───────────────────────────────────────

@router.get("/room-status/{room_id}", response_model=RoomStatusResponse)
async def room_status(room_id: str):
    """Legacy combined status. Prefer room-definition + room-runtime."""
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


# ── Fix #1: Definition / Runtime split ───────────────────────────

@router.get("/room-definition/{room_id}", response_model=RoomDefinitionResponse)
async def room_definition(room_id: str):
    """What a room IS — static definition, workflow structure, capabilities."""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    wf = _get_current_workflow(room_id)
    nodes = []
    skill_ids = []
    tools = []
    if wf:
        for s in wf.steps:
            nt = store.node_templates.get(s.node_template_id)
            if nt:
                nodes.append({
                    "step_id": s.step_id,
                    "position": s.position,
                    "name": nt.name,
                    "description": nt.description,
                    "node_type": nt.node_type.value,
                    "artifact_type": nt.output.artifact_type,
                    "required_fields": nt.output.required_fields,
                    "is_final": s.is_final,
                    "allowed_context_tools": nt.allowed_context_tools,
                })
                skill_ids.append(nt.skills.main_skill_id)
                tools.extend(nt.allowed_context_tools)

    return RoomDefinitionResponse(
        room_id=spec.room_id,
        name=spec.name,
        description=spec.description,
        version=spec.version,
        archived=spec.archived,
        created_at=spec.created_at.isoformat() if spec.created_at else None,
        workflow_id=wf.workflow_id if wf else "",
        workflow_name=wf.name if wf else "",
        step_count=len(nodes),
        nodes=nodes,
        skill_ids=skill_ids,
        context_tools=list(set(tools)),
    )


@router.get("/room-runtime/{room_id}", response_model=RoomRuntimeResponse)
async def room_runtime(room_id: str):
    """What a room is DOING — active tasks, run history, live state."""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    active = find_active_tasks(room_id, store)
    completed = get_completed_task_count(room_id, store)
    history = get_task_history(room_id, store)
    recent = history[:5]  # only last 5; full history via list-tasks?room_id=

    state = "archived" if spec.archived else ("active" if active else "idle")

    active_list = []
    for t in active:
        wf = store.workflows.get(t.workflow_id)
        step_name = ""
        if wf and t.current_step_index < len(wf.steps):
            nt = store.node_templates.get(wf.steps[t.current_step_index].node_template_id)
            step_name = nt.name if nt else ""
        active_list.append({
            "task_id": t.task_id,
            "state": t.state.value,
            "current_step_index": t.current_step_index,
            "current_step_name": step_name,
            "agent_id": t.assigned_agent_id,
            "retry_count": t.retry_count,
            "artifact_revision": t.artifact_revision,
        })

    return RoomRuntimeResponse(
        room_id=spec.room_id,
        room_state=state,
        active_task_count=len(active),
        completed_task_count=completed,
        active_tasks=active_list,
        recent_task_ids=recent,
    )


# ── Fix #5: Version query ────────────────────────────────────────

@router.get("/room-versions/{room_id}", response_model=RoomVersionsResponse)
async def room_versions(room_id: str):
    """All workflow versions ever bound to this room (evolution history)."""
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    wb = store.workflow_bindings.get(room_id)
    versions = []
    if wb:
        for entry in wb.available:
            wf = store.workflows.get(entry.workflow_id)
            if wf:
                node_names = []
                for s in wf.steps:
                    nt = store.node_templates.get(s.node_template_id)
                    node_names.append(nt.name if nt else s.node_template_id)
                versions.append(RoomVersionEntry(
                    workflow_id=wf.workflow_id,
                    workflow_name=wf.name,
                    step_count=len(wf.steps),
                    is_default=entry.is_default,
                    nodes=node_names,
                ))

    return RoomVersionsResponse(room_id=room_id, versions=versions)


@router.get("/workflow/{workflow_id}")
async def get_workflow(workflow_id: str):
    """Get full workflow definition (steps, bindings, structure)."""
    wf = store.workflows.get(workflow_id)
    if not wf:
        raise HTTPException(404, "Workflow not found")

    steps = []
    for s in wf.steps:
        nt = store.node_templates.get(s.node_template_id)
        steps.append({
            "step_id": s.step_id,
            "position": s.position,
            "node_template_id": s.node_template_id,
            "name": nt.name if nt else "",
            "node_type": nt.node_type.value if nt else "",
            "artifact_type": nt.output.artifact_type if nt else "",
            "required_fields": nt.output.required_fields if nt else [],
            "is_final": s.is_final,
            "on_success": s.on_success,
            "input_source": s.input_binding.source.value,
            "upstream_step_id": s.input_binding.upstream_step_id,
        })

    return {
        "workflow_id": wf.workflow_id,
        "name": wf.name,
        "workflow_type": wf.workflow_type.value,
        "step_count": len(wf.steps),
        "steps": steps,
    }


# ── Fix #6: Event stream ─────────────────────────────────────────

@router.get("/task-events/{task_id}", response_model=TaskEventsResponse)
async def task_events(task_id: str):
    """Reconstructed event stream for a task (from artifacts, reviews, state)."""
    task = store.tasks.get(task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    events: list[dict] = []

    # Task creation
    events.append({
        "timestamp": task.created_at.isoformat(),
        "type": "task_created",
        "detail": {"room_id": task.room_id, "workflow_id": task.workflow_id,
                    "agent_id": task.assigned_agent_id},
    })

    # Artifacts (sorted by time)
    task_arts = sorted(
        [a for a in store.artifacts.values() if a.task_id == task_id],
        key=lambda a: a.created_at,
    )
    for a in task_arts:
        node_name = a.node_id
        wf = store.workflows.get(task.workflow_id)
        if wf:
            for s in wf.steps:
                if s.step_id == a.node_id:
                    nt = store.node_templates.get(s.node_template_id)
                    if nt:
                        node_name = nt.name
                    break
        events.append({
            "timestamp": a.created_at.isoformat(),
            "type": "artifact_submitted",
            "detail": {"artifact_id": a.artifact_id, "node": node_name,
                        "artifact_type": a.artifact_type, "version": a.version},
        })

    # Review rounds
    review = store.human_reviews.get(task_id)
    if review:
        for r in review.rounds:
            events.append({
                "timestamp": r.decided_at.isoformat(),
                "type": "review_decided",
                "detail": {"round": r.round, "decision": r.decision.value,
                            "feedback": r.feedback},
            })
        if review.score is not None:
            events.append({
                "timestamp": (review.completed_at or task.completed_at or task.updated_at).isoformat(),
                "type": "review_scored",
                "detail": {"score": review.score, "comment": review.comment},
            })

    # Task completion
    if task.completed_at:
        events.append({
            "timestamp": task.completed_at.isoformat(),
            "type": "task_closed",
            "detail": {"final_state": task.state.value},
        })

    events.sort(key=lambda e: e["timestamp"])

    return TaskEventsResponse(
        task_id=task_id,
        events=[EventEntry(**e) for e in events],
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


# ── Room evolution endpoints ──────────────────────────────────────

def _build_skill_and_template(node_def: NodeDefinition) -> tuple:
    """Create Skill + NodeTemplate from a lightweight NodeDefinition.
    Returns (skill, node_template).
    """
    skill = Skill(
        name=node_def.name,
        skeleton=SkeletonProtocol(formula=f"{node_def.name} execution"),
        expression=ExpressionPlugin(
            templates=[ExpressionTemplate(
                atom_id="main",
                type="prompt",
                content=node_def.prompt_system,
                parameters=[{
                    "user_template": node_def.prompt_user,
                    "temperature": node_def.temperature,
                    "max_tokens": node_def.max_tokens,
                }],
            )] if node_def.prompt_system or node_def.prompt_user else [],
        ),
    )
    store.skills[skill.skill_id] = skill

    node_type = NodeType(node_def.node_type) if node_def.node_type in [e.value for e in NodeType] else NodeType.production
    required_fields = node_def.required_fields or [node_def.artifact_type or "output"]
    artifact_type = node_def.artifact_type or node_def.name.lower().replace(" ", "_")

    nt = NodeTemplate(
        name=node_def.name,
        description=node_def.description or node_def.name,
        node_type=node_type,
        skills=NodeSkills(main_skill_id=skill.skill_id),
        input=NodeInput(source=InputSource.external if node_def.position == 1 else InputSource.upstream,
                        input_schema=InputSchema(type=artifact_type)),
        output=NodeOutput(artifact_type=artifact_type, required_fields=required_fields),
        allowed_context_tools=node_def.allowed_context_tools,
        structural_validation_rules=[
            ValidationRule(
                rule_id=f"vr-{_id('')[:8]}",
                type=ValidationRuleType.field_check,
                target=",".join(required_fields),
                description=f"Required fields for {node_def.name}",
            ),
        ],
    )
    store.node_templates[nt.node_template_id] = nt

    return skill, nt


def _rebuild_workflow(room_id: str, old_wf, steps_data: list[dict], name: str = "") -> WorkflowDefinition:
    """Create a new WorkflowDefinition from step definitions.
    steps_data: [{"node_template_id": ..., "position": ...}, ...]
    """
    steps = []
    for i, sd in enumerate(steps_data):
        pos = i + 1
        is_final = (i == len(steps_data) - 1)
        source = InputSource.external if i == 0 else InputSource.upstream
        step = WorkflowStep(
            node_template_id=sd["node_template_id"],
            position=pos,
            is_final=is_final,
            input_binding=InputBinding(source=source),
        )
        steps.append(step)

    # Wire on_success + upstream bindings
    for i, step in enumerate(steps):
        if i < len(steps) - 1:
            step.on_success = steps[i + 1].step_id
        else:
            step.on_success = "complete"
            step.on_human_reject = "restart_workflow"
        if i > 0:
            step.input_binding.upstream_step_id = steps[i - 1].step_id

    wf_name = name or (old_wf.name if old_wf else f"workflow-{room_id}")
    wf = WorkflowDefinition(
        name=wf_name,
        workflow_type=old_wf.workflow_type if old_wf else WorkflowType.engineering,
        steps=steps,
    )
    store.workflows[wf.workflow_id] = wf
    return wf


def _rebind_room_workflow(room_id: str, new_wf: WorkflowDefinition):
    """Update room's workflow binding to point to new workflow."""
    wb = store.workflow_bindings.get(room_id)
    if wb:
        # Set all existing as non-default, add new as default
        for e in wb.available:
            e.is_default = False
        wb.available.append(WorkflowBindingEntry(workflow_id=new_wf.workflow_id, is_default=True))
    else:
        store.workflow_bindings[room_id] = WorkflowBinding(
            available=[WorkflowBindingEntry(workflow_id=new_wf.workflow_id, is_default=True)],
        )

    # Update node bindings
    nb = store.node_bindings.get(room_id)
    if not nb:
        nb = NodeBinding()
        store.node_bindings[room_id] = nb
    existing_nt_ids = {e.node_template_id for e in nb.bindings}
    for step in new_wf.steps:
        if step.node_template_id not in existing_nt_ids:
            nb.bindings.append(NodeBindingEntry(node_template_id=step.node_template_id))


def _get_current_workflow(room_id: str):
    """Get room's current default workflow."""
    wb = store.workflow_bindings.get(room_id)
    if not wb or not wb.available:
        return None
    defaults = [e for e in wb.available if e.is_default]
    wf_id = defaults[0].workflow_id if defaults else wb.available[0].workflow_id
    return store.workflows.get(wf_id)


@router.post("/room-add-node", response_model=RoomAddNodeResponse)
async def room_add_node(req: RoomAddNodeRequest):
    """Add a single node to a room's workflow.

    Creates skill + node template + new workflow version + rebinds room.
    Position: 1-based index where to insert. -1 or 0 = append at end.
    Set dry_run=true to preview changes without mutating.
    """
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    active = find_active_tasks(req.room_id, store)
    if active:
        raise HTTPException(400, f"Cannot modify room with {len(active)} active task(s)")

    old_wf = _get_current_workflow(req.room_id)
    if not old_wf:
        raise HTTPException(400, "Room has no workflow to extend")

    # Build changeset preview
    old_names = [store.node_templates[s.node_template_id].name for s in old_wf.steps]
    pos = req.node.position
    effective_pos = pos if (0 < pos <= len(old_names) + 1) else len(old_names) + 1
    new_names = old_names[:effective_pos - 1] + [req.node.name] + old_names[effective_pos - 1:]

    changeset = [
        f"workflow: {old_wf.workflow_id} ({len(old_names)} steps) → new ({len(new_names)} steps)",
        f"insert: '{req.node.name}' at position {effective_pos}",
        f"create: 1 skill, 1 node_template",
        f"before: {' → '.join(old_names)}",
        f"after:  {' → '.join(new_names)}",
        f"rebind: room default workflow updated",
    ]

    if req.dry_run:
        return RoomAddNodeResponse(
            room_id=req.room_id, workflow_id="", skill_id="(preview)",
            node_template_id="(preview)", step_count=len(new_names),
            dry_run=True, changeset=changeset,
        )

    skill, nt = _build_skill_and_template(req.node)

    steps_data = [{"node_template_id": s.node_template_id} for s in old_wf.steps]
    new_step = {"node_template_id": nt.node_template_id}
    if pos <= 0 or pos > len(steps_data) + 1:
        steps_data.append(new_step)
    else:
        steps_data.insert(pos - 1, new_step)

    new_wf = _rebuild_workflow(req.room_id, old_wf, steps_data, name=old_wf.name)
    _rebind_room_workflow(req.room_id, new_wf)

    logger.info("room-add-node: room=%s node=%s pos=%d → wf=%s (%d steps)",
                req.room_id, nt.name, pos, new_wf.workflow_id, len(new_wf.steps))

    return RoomAddNodeResponse(
        room_id=req.room_id, workflow_id=new_wf.workflow_id,
        skill_id=skill.skill_id, node_template_id=nt.node_template_id,
        step_count=len(new_wf.steps), changeset=changeset,
    )


@router.post("/room-remove-node", response_model=RoomRemoveNodeResponse)
async def room_remove_node(req: RoomRemoveNodeRequest):
    """Remove a node from a room's workflow by step_id.

    Creates new workflow version without that step + rebinds room.
    Cannot remove if only 1 step remains.
    Set dry_run=true to preview changes without mutating.
    """
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    active = find_active_tasks(req.room_id, store)
    if active:
        raise HTTPException(400, f"Cannot modify room with {len(active)} active task(s)")

    old_wf = _get_current_workflow(req.room_id)
    if not old_wf:
        raise HTTPException(400, "Room has no workflow")

    # Find the step to remove
    remove_name = ""
    found = False
    steps_data = []
    for s in old_wf.steps:
        if s.step_id == req.step_id:
            found = True
            nt = store.node_templates.get(s.node_template_id)
            remove_name = nt.name if nt else s.step_id
        else:
            steps_data.append({"node_template_id": s.node_template_id})

    if not found:
        raise HTTPException(404, f"Step {req.step_id} not found in workflow")
    if len(steps_data) < 1:
        raise HTTPException(400, "Cannot remove last step")

    old_names = [store.node_templates[s.node_template_id].name for s in old_wf.steps]
    new_names = [n for n in old_names if n != remove_name]
    changeset = [
        f"workflow: {old_wf.workflow_id} ({len(old_names)} steps) → new ({len(new_names)} steps)",
        f"remove: '{remove_name}' (step {req.step_id})",
        f"before: {' → '.join(old_names)}",
        f"after:  {' → '.join(new_names)}",
        f"rebind: room default workflow updated",
        f"impact: existing tasks on old workflow unaffected",
    ]

    if req.dry_run:
        return RoomRemoveNodeResponse(
            room_id=req.room_id, workflow_id="", step_count=len(new_names),
            dry_run=True, changeset=changeset,
        )

    new_wf = _rebuild_workflow(req.room_id, old_wf, steps_data, name=old_wf.name)
    _rebind_room_workflow(req.room_id, new_wf)

    logger.info("room-remove-node: room=%s step=%s → wf=%s (%d steps)",
                req.room_id, req.step_id, new_wf.workflow_id, len(new_wf.steps))

    return RoomRemoveNodeResponse(
        room_id=req.room_id, workflow_id=new_wf.workflow_id,
        step_count=len(new_wf.steps), changeset=changeset,
    )


@router.post("/room-evolve", response_model=RoomEvolveResponse)
async def room_evolve(req: RoomEvolveRequest):
    """Replace a room's entire workflow with a new set of nodes.

    Creates all skills + node templates + workflow from scratch + rebinds room.
    Use this for major restructuring (e.g., 3-step → 5-step pipeline).
    Set dry_run=true to preview changes without mutating.
    """
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    active = find_active_tasks(req.room_id, store)
    if active:
        raise HTTPException(400, f"Cannot evolve room with {len(active)} active task(s)")

    if not req.nodes:
        raise HTTPException(400, "At least one node required")

    old_wf = _get_current_workflow(req.room_id)
    old_names = [store.node_templates[s.node_template_id].name for s in old_wf.steps] if old_wf else []
    new_names = [n.name for n in req.nodes]

    changeset = [
        f"workflow: {'→ '.join(old_names) if old_names else '(none)'} ({len(old_names)} steps)",
        f"evolve to: {' → '.join(new_names)} ({len(new_names)} steps)",
        f"create: {len(req.nodes)} skills, {len(req.nodes)} node_templates, 1 workflow",
        f"rebind: room default workflow replaced",
        f"impact: existing tasks on old workflow unaffected",
    ]

    if req.dry_run:
        return RoomEvolveResponse(
            room_id=req.room_id, workflow_id="",
            skill_ids=["(preview)"] * len(req.nodes),
            node_template_ids=["(preview)"] * len(req.nodes),
            step_count=len(req.nodes), dry_run=True, changeset=changeset,
        )

    skill_ids = []
    nt_ids = []
    steps_data = []

    for i, node_def in enumerate(req.nodes):
        node_def.position = i + 1
        skill, nt = _build_skill_and_template(node_def)
        skill_ids.append(skill.skill_id)
        nt_ids.append(nt.node_template_id)
        steps_data.append({"node_template_id": nt.node_template_id})

    wf_name = req.workflow_name or (old_wf.name if old_wf else spec.name)
    new_wf = _rebuild_workflow(req.room_id, old_wf, steps_data, name=wf_name)
    _rebind_room_workflow(req.room_id, new_wf)

    # Update skill bindings
    sb = store.skill_bindings.get(req.room_id)
    if not sb:
        sb = SkillBinding()
        store.skill_bindings[req.room_id] = sb
    existing_sids = {e.skill_id for e in sb.bindings}
    for sid in skill_ids:
        if sid not in existing_sids:
            sb.bindings.append(SkillBindingEntry(skill_id=sid))

    logger.info("room-evolve: room=%s → wf=%s (%d nodes)",
                req.room_id, new_wf.workflow_id, len(req.nodes))

    return RoomEvolveResponse(
        room_id=req.room_id, workflow_id=new_wf.workflow_id,
        skill_ids=skill_ids, node_template_ids=nt_ids,
        step_count=len(new_wf.steps), changeset=changeset,
    )


# ── Demo setup ────────────────────────────────────────────────────

@router.post("/setup-demo", response_model=SetupDemoResponse)
async def setup_demo():
    """DEV-ONLY. Create a sample 3-node workflow. WARNING: clears ALL data."""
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

    # Auto-verify demo agent so enter-room works without request-plugin
    store.verified_agents.add(("demo-agent", spec.room_id))
    store.verified_agents.add(("_anonymous", spec.room_id))

    return SetupDemoResponse(
        room_id=spec.room_id,
        task_id=task.task_id,
        workflow_id=wf.workflow_id,
        password=password,
    )
