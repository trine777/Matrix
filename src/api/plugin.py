"""Plugin API v2.1 — OpenClaw-facing execution endpoints.

v2.1 changes:
  - Room is static: no Plugin model, no Communication/Thread system
  - Seat is Task-level: found via task, not via room
  - request-plugin reads room_manual/ instead of Plugin.work_manual
  - enter-room finds task directly, no RoomRun indirection
"""

import logging
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel
from typing import Any, Optional

logger = logging.getLogger("matrix.plugin")

from ..models import (
    TaskState, SeatState, TaskContract,
    Artifact, LogEntry, _id,
)
from datetime import datetime
from ..store import store
from ..engine import (
    TASK_MACHINE, SEAT_MACHINE,
    generate_task_contract, run_structural_validation,
)

router = APIRouter()


# ── Request/Response models ───────────────────────────────────────

class RequestPluginRequest(BaseModel):
    room_id: str
    credentials: str
    agent_id: Optional[str] = None


class RequestPluginResponse(BaseModel):
    room_id: str
    room_manual: dict[str, Any]
    rejected: bool = False
    reason: str = ""


class EnterRoomRequest(BaseModel):
    room_id: str
    task_id: Optional[str] = None
    agent_id: Optional[str] = None


class EnterRoomResponse(BaseModel):
    room_id: str
    seat_id: str
    task_contract: TaskContract
    node_list: list[dict[str, Any]]


class GetInputRefRequest(BaseModel):
    task_id: str
    ref_id: str


class GetInputRefResponse(BaseModel):
    ref_id: str
    ref_type: str
    content: Any


class ScriptRunRequest(BaseModel):
    script_id: str
    params: dict[str, Any] = {}


class ScriptRunResponse(BaseModel):
    result: Any = None
    denied: bool = False
    reason: str = ""


class SubmitArtifactRequest(BaseModel):
    node_id: str
    artifact_type: str
    content: Any
    metadata: dict[str, Any] = {}
    task_id: Optional[str] = None


class SubmitArtifactResponse(BaseModel):
    artifact_id: str
    version: int


class SubmitLogsRequest(BaseModel):
    node_id: str
    entries: list[LogEntry]


class FinishNodeRequest(BaseModel):
    task_id: str


class FinishNodeResponse(BaseModel):
    rule_check_passed: bool
    retry_count: int
    max_retries: int
    next_task_contract: Optional[TaskContract] = None
    failure_reason: Optional[str] = None
    pending_human_review: bool = False


class AbandonTaskRequest(BaseModel):
    task_id: str
    reason: str = ""


class RetryTaskRequest(BaseModel):
    task_id: str


class HeartbeatSeatRequest(BaseModel):
    seat_id: str


class ReleaseSeatRequest(BaseModel):
    seat_id: str
    reason: str = ""


# ── Auth phase ────────────────────────────────────────────────────

@router.post("/request-plugin", response_model=RequestPluginResponse)
async def request_plugin(req: RequestPluginRequest):
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    # Verify credentials against room spec
    if req.credentials != spec.credentials_hash:
        return RequestPluginResponse(
            room_id=req.room_id, room_manual={},
            rejected=True, reason="Invalid credentials",
        )

    # Record verified state — enter-room requires this
    agent_id = req.agent_id if hasattr(req, 'agent_id') and req.agent_id else "_anonymous"
    store.verified_agents.add((agent_id, req.room_id))

    # Seat transition: unregistered → requesting → verified
    for t in store.tasks.values():
        if t.room_id == req.room_id and t.state in (TaskState.created, TaskState.ready):
            seat = store.seats.get(t.seat_id)
            if seat and seat.state == SeatState.unregistered:
                seat.state = SeatState.requesting
                seat.state = SeatState.verified

    # Build room manual from bindings + metadata
    wb = store.workflow_bindings.get(req.room_id)
    room_manual = {
        "room_name": spec.name,
        "description": spec.description,
        "workflows": [e.workflow_id for e in wb.available] if wb else [],
    }

    return RequestPluginResponse(
        room_id=spec.room_id,
        room_manual=room_manual,
    )


# ── Enter room ────────────────────────────────────────────────────

@router.post("/enter-room", response_model=EnterRoomResponse)
async def enter_room(req: EnterRoomRequest):
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    # Enforce: request-plugin must be called first (handshake prerequisite)
    agent_id = req.agent_id or "_anonymous"
    if (agent_id, req.room_id) not in store.verified_agents:
        raise HTTPException(403, "Agent not verified. Call request-plugin first.")

    # Find the task — explicit task_id or first ready/running task in room
    task = None
    if req.task_id:
        task = store.tasks.get(req.task_id)
        if not task or task.room_id != req.room_id:
            raise HTTPException(404, "Task not found in this room")
    else:
        for t in store.tasks.values():
            if t.room_id == req.room_id and t.state in (TaskState.ready, TaskState.running):
                task = t
                break

    if not task:
        raise HTTPException(400, "No active task in room")

    # Find seat for this task
    seat = store.seats.get(task.seat_id)
    if not seat:
        raise HTTPException(500, "Seat not found for task")

    # Seat transitions: verified → plugin_loaded → running
    if seat.state not in (SeatState.verified, SeatState.plugin_loaded, SeatState.running):
        raise HTTPException(400, f"Seat not ready: {seat.state.value}. Call request-plugin first.")
    if seat.state == SeatState.verified:
        seat.state = SeatState.plugin_loaded
    if req.agent_id:
        seat.agent_id = req.agent_id
    if seat.state == SeatState.plugin_loaded:
        seat.state = SeatState.running

    # Task: ready → running
    if task.state == TaskState.ready:
        task.state = TaskState.running

    logger.info("enter_room: room=%s agent=%s task=%s task_state=%s",
                req.room_id, req.agent_id, task.task_id, task.state.value)

    # Build node list
    wf = store.workflows[task.workflow_id]
    node_list = [
        {"step_id": s.step_id, "position": s.position,
         "name": store.node_templates[s.node_template_id].name,
         "is_final": s.is_final}
        for s in wf.steps
    ]

    contract = generate_task_contract(task, store)
    return EnterRoomResponse(
        room_id=spec.room_id,
        seat_id=seat.seat_id,
        task_contract=contract,
        node_list=node_list,
    )


# ── Execution phase ──────────────────────────────────────────────

@router.get("/task-contract/{task_id}", response_model=TaskContract)
async def get_task_contract(task_id: str):
    task = store.tasks.get(task_id)
    if not task:
        raise HTTPException(404, "Task not found")
    if task.state not in (TaskState.running, TaskState.ready):
        raise HTTPException(400, f"Task not in executable state: {task.state.value}")
    return generate_task_contract(task, store)


@router.post("/input-ref", response_model=GetInputRefResponse, deprecated=True)
async def get_input_ref(req: GetInputRefRequest):
    """LEGACY: single ref only. Use GET upstream-artifacts/{task_id} instead."""
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    artifact = store.artifacts.get(req.ref_id)
    if not artifact:
        raise HTTPException(404, f"Ref not found: {req.ref_id}")

    return GetInputRefResponse(
        ref_id=artifact.artifact_id,
        ref_type="artifact",
        content=artifact.content,
    )


@router.post("/request-script-run", response_model=ScriptRunResponse)
async def request_script_run(req: ScriptRunRequest):
    task = _find_running_task()
    if not task:
        raise HTTPException(400, "No running task")

    wf = store.workflows[task.workflow_id]
    step = wf.steps[task.current_step_index]
    nt = store.node_templates[step.node_template_id]

    if req.script_id not in nt.allowed_scripts:
        return ScriptRunResponse(denied=True, reason=f"Script not allowed: {req.script_id}")

    return ScriptRunResponse(result={"status": "ok", "script_id": req.script_id})


@router.post("/submit-artifact", response_model=SubmitArtifactResponse)
async def submit_artifact(req: SubmitArtifactRequest):
    task = store.tasks.get(req.task_id) if req.task_id else _find_running_task()
    if not task:
        raise HTTPException(400, "No running task")
    if task.state != TaskState.running:
        raise HTTPException(400, f"Task not running: {task.state.value}")

    wf = store.workflows[task.workflow_id]
    step = wf.steps[task.current_step_index]
    nt = store.node_templates[step.node_template_id]

    if req.node_id != step.step_id:
        raise HTTPException(400, f"Wrong node: expected {step.step_id}, got {req.node_id}")

    if req.artifact_type != nt.output.artifact_type:
        raise HTTPException(400,
                            f"Wrong artifact type: expected {nt.output.artifact_type}, got {req.artifact_type}")

    artifact = Artifact(
        task_id=task.task_id,
        node_id=req.node_id,
        artifact_type=req.artifact_type,
        content=req.content,
        version=task.artifact_revision,
        created_by=task.assigned_agent_id,
    )
    store.artifacts[artifact.artifact_id] = artifact
    content_size = len(str(req.content)) if req.content else 0
    logger.info("artifact submitted: %s task=%s node=%s type=%s v%d size=%d",
                artifact.artifact_id, task.task_id, req.node_id, req.artifact_type,
                artifact.version, content_size)
    return SubmitArtifactResponse(artifact_id=artifact.artifact_id, version=artifact.version)


@router.post("/submit-logs")
async def submit_logs(req: SubmitLogsRequest):
    task = _find_running_task()
    if not task:
        raise HTTPException(400, "No running task")
    store.logs.setdefault(task.task_id, []).extend(req.entries)
    return {"ok": True}


@router.post("/finish-node", response_model=FinishNodeResponse)
async def finish_node(req: FinishNodeRequest):
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")
    if task.state != TaskState.running:
        raise HTTPException(400, f"Task not running: {task.state.value}")

    wf = store.workflows[task.workflow_id]
    step = wf.steps[task.current_step_index]
    nt = store.node_templates[step.node_template_id]

    node_artifacts = [
        a for a in store.artifacts.values()
        if a.task_id == task.task_id
        and a.node_id == step.step_id
        and a.version == task.artifact_revision
    ]
    if not node_artifacts:
        raise HTTPException(400, "No artifact submitted for current node")

    artifact = node_artifacts[-1]

    # transition: running → rule_checking
    task.state = TaskState.rule_checking

    passed, reason = run_structural_validation(task, artifact, store)

    node_name = nt.name
    if passed:
        if step.is_final:
            task.state = TaskState.pending_review
            # Seat: running → finished (agent execution complete, awaiting review)
            seat = store.seats.get(task.seat_id)
            if seat and seat.state == SeatState.running:
                seat.state = SeatState.finished
            logger.info("finish_node FINAL_PASS: task=%s node=%s → pending_review, seat→finished",
                        task.task_id, node_name)
            return FinishNodeResponse(
                rule_check_passed=True,
                retry_count=task.retry_count,
                max_retries=nt.retry_policy.max_retries,
                pending_human_review=True,
            )
        else:
            task.current_step_index += 1
            task.retry_count = 0
            task.state = TaskState.running
            next_contract = generate_task_contract(task, store)
            logger.info("finish_node MID_PASS: task=%s node=%s → step %d",
                        task.task_id, node_name, task.current_step_index)
            return FinishNodeResponse(
                rule_check_passed=True,
                retry_count=0,
                max_retries=nt.retry_policy.max_retries,
                next_task_contract=next_contract,
            )
    else:
        if task.retry_count < nt.retry_policy.max_retries:
            task.retry_count += 1
            task.state = TaskState.running
            logger.warning("finish_node FAIL_RETRY: task=%s node=%s retry=%d reason=%s",
                           task.task_id, node_name, task.retry_count, reason)
            return FinishNodeResponse(
                rule_check_passed=False,
                retry_count=task.retry_count,
                max_retries=nt.retry_policy.max_retries,
                failure_reason=reason,
            )
        else:
            task.state = TaskState.failed
            task.completed_at = datetime.utcnow()
            logger.warning("finish_node FAIL_EXHAUSTED: task=%s node=%s retry=%d → failed",
                           task.task_id, node_name, task.retry_count)
            return FinishNodeResponse(
                rule_check_passed=False,
                retry_count=task.retry_count,
                max_retries=nt.retry_policy.max_retries,
                failure_reason=f"Max retries exhausted ({task.retry_count}/{nt.retry_policy.max_retries}): {reason}",
            )


# ── Seat lease: heartbeat + release ───────────────────────────────

@router.post("/heartbeat-seat")
async def heartbeat_seat(req: HeartbeatSeatRequest):
    """Agent sends heartbeat to keep seat lease alive."""
    seat = store.seats.get(req.seat_id)
    if not seat:
        raise HTTPException(404, "Seat not found")
    if seat.state not in (SeatState.running, SeatState.plugin_loaded):
        raise HTTPException(400, f"Seat not active: {seat.state.value}")

    seat.created_at = datetime.utcnow()  # refresh lease timestamp
    logger.info("heartbeat: seat=%s agent=%s", req.seat_id, seat.agent_id)
    return {"seat_id": req.seat_id, "state": seat.state.value, "renewed": True}


@router.post("/release-seat")
async def release_seat(req: ReleaseSeatRequest):
    """Agent explicitly releases seat (exit room)."""
    seat = store.seats.get(req.seat_id)
    if not seat:
        raise HTTPException(404, "Seat not found")
    if seat.state in (SeatState.released, SeatState.unregistered):
        return {"seat_id": req.seat_id, "state": seat.state.value, "already_released": True}

    seat.state = SeatState.released
    seat.agent_id = None
    logger.info("release-seat: seat=%s reason=%s", req.seat_id, req.reason[:50] if req.reason else "voluntary")
    return {"seat_id": req.seat_id, "state": "released"}


# ── Fix #4: Upstream artifacts (cleaner than input-ref) ───────────

@router.get("/upstream-artifacts/{task_id}")
async def get_upstream_artifacts(task_id: str):
    """Get all upstream artifacts available to the current node."""
    task = store.tasks.get(task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    wf = store.workflows[task.workflow_id]
    step = wf.steps[task.current_step_index]

    # Collect artifacts from all prior steps
    upstream = []
    for i in range(task.current_step_index):
        prev_step = wf.steps[i]
        prev_nt = store.node_templates.get(prev_step.node_template_id)
        arts = [a for a in store.artifacts.values()
                if a.task_id == task_id and a.node_id == prev_step.step_id]
        arts.sort(key=lambda a: a.version, reverse=True)
        if arts:
            latest = arts[0]
            upstream.append({
                "artifact_id": latest.artifact_id,
                "node_id": prev_step.step_id,
                "node_name": prev_nt.name if prev_nt else prev_step.step_id,
                "artifact_type": latest.artifact_type,
                "version": latest.version,
                "content": latest.content,
            })

    return {"task_id": task_id, "current_step": step.step_id, "upstream": upstream}


# ── Fix #3: Explicit abandon / retry ─────────────────────────────

@router.post("/abandon-task")
async def abandon_task(req: AbandonTaskRequest):
    """Explicitly abandon a task. Sets state to failed."""
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")
    if task.state in (TaskState.closed, TaskState.failed):
        raise HTTPException(400, f"Task already terminal: {task.state.value}")

    task.state = TaskState.failed
    task.completed_at = datetime.utcnow()

    # Reset seat
    seat = store.seats.get(task.seat_id)
    if seat:
        seat.state = SeatState.released
        seat.agent_id = None

    logger.info("task abandoned: %s reason=%s", req.task_id, req.reason[:100] if req.reason else "none")
    return {"task_id": req.task_id, "state": "failed", "reason": req.reason}


@router.post("/retry-task")
async def retry_task(req: RetryTaskRequest):
    """Manual retry: reset task to running at current step (clear retry_count)."""
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")
    if task.state not in (TaskState.running, TaskState.rule_checking, TaskState.blocked):
        raise HTTPException(400, f"Cannot retry task in state: {task.state.value}")

    task.retry_count = 0
    task.state = TaskState.running

    logger.info("task manual retry: %s step=%d", req.task_id, task.current_step_index)

    contract = generate_task_contract(task, store)
    return {"task_id": req.task_id, "state": "running",
            "current_step_index": task.current_step_index,
            "task_contract": contract.model_dump(mode="json")}


# ── Helpers ───────────────────────────────────────────────────────

def _find_running_task():
    """Find the currently running task."""
    for task in store.tasks.values():
        if task.state == TaskState.running:
            return task
    return None
