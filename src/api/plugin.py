"""Plugin API — derived from docs/matrix-spec.yaml api.plugin section.

This is the OpenClaw-facing API. All OC operations go through these endpoints.
"""

import logging
from fastapi import APIRouter, HTTPException
from pydantic import BaseModel
from typing import Any, Optional

logger = logging.getLogger("matrix.plugin")

from ..models import (
    TaskState, SeatState, TaskContract,
    Artifact, LogEntry, Thread, ThreadReply, ThreadType, ThreadStatus,
    HumanMessage, _id,
)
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


class RequestPluginResponse(BaseModel):
    plugin_id: str
    room_id: str
    work_manual: dict[str, Any]
    rejected: bool = False
    reason: str = ""


class EnterRoomRequest(BaseModel):
    room_id: str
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


# ── Communication models ──────────────────────────────────────────

class PostThreadRequest(BaseModel):
    type: ThreadType
    title: str
    content: str = ""
    node_id: Optional[str] = None


class ReplyRequest(BaseModel):
    content: str


class ReplyHumanMessageRequest(BaseModel):
    message_id: str
    content: str


# ── Key phase ─────────────────────────────────────────────────────

@router.post("/request-plugin", response_model=RequestPluginResponse)
async def request_plugin(req: RequestPluginRequest):
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    seat = store.seats.get(spec.seat_id)
    if not seat:
        raise HTTPException(500, "Seat not found for room")

    plugin = store.plugins.get(spec.plugin_id)
    if not plugin:
        raise HTTPException(500, "Plugin not found for room")

    # seat: unregistered -> requesting
    seat.state = SeatState.requesting

    # verify credentials
    if req.credentials != spec.credentials_hash:
        seat.state = SeatState.rejected
        return RequestPluginResponse(
            plugin_id="", room_id=req.room_id, work_manual={},
            rejected=True, reason="Invalid credentials",
        )

    # seat: requesting -> verified
    seat.state = SeatState.verified
    return RequestPluginResponse(
        plugin_id=plugin.plugin_id,
        room_id=spec.room_id,
        work_manual=plugin.work_manual,
    )


# ── Enter room ────────────────────────────────────────────────────

@router.post("/enter-room", response_model=EnterRoomResponse)
async def enter_room(req: EnterRoomRequest):
    spec = store.room_specs.get(req.room_id)
    if not spec:
        raise HTTPException(404, "Room not found")

    seat = store.seats.get(spec.seat_id)
    if not seat:
        raise HTTPException(500, "Seat not found")

    if seat.state not in (SeatState.verified, SeatState.plugin_loaded):
        raise HTTPException(400, f"Seat not ready: {seat.state.value}")

    from ..engine import get_active_run
    active_run = get_active_run(spec.room_id, store)
    if not active_run:
        raise HTTPException(400, "No active run in room")

    task = store.tasks.get(active_run.task_id)
    if not task:
        raise HTTPException(400, "No active task in room")

    # seat transitions: -> plugin_loaded -> running
    seat.state = SeatState.plugin_loaded
    if req.agent_id:
        seat.agent_id = req.agent_id
    seat.state = SeatState.running

    # task: ready -> running
    if task.state == TaskState.ready:
        task.state = TaskState.running

    logger.info("enter_room: room=%s agent=%s task=%s task_state=%s",
                req.room_id, req.agent_id, task.task_id, task.state.value)

    # build node list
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


@router.post("/input-ref", response_model=GetInputRefResponse)
async def get_input_ref(req: GetInputRefRequest):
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
    # find the running task from any active room
    task = _find_running_task()
    if not task:
        raise HTTPException(400, "No running task")

    wf = store.workflows[task.workflow_id]
    step = wf.steps[task.current_step_index]
    nt = store.node_templates[step.node_template_id]

    if req.script_id not in nt.allowed_scripts:
        return ScriptRunResponse(denied=True, reason=f"Script not allowed: {req.script_id}")

    # v1: scripts are simulated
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

    # validates: node_id matches current step
    if req.node_id != step.step_id:
        raise HTTPException(400, f"Wrong node: expected {step.step_id}, got {req.node_id}")

    # validates: artifact_type matches node output
    if req.artifact_type != nt.output.artifact_type:
        raise HTTPException(400,
                            f"Wrong artifact type: expected {nt.output.artifact_type}, got {req.artifact_type}")

    artifact = Artifact(
        task_id=task.task_id,
        node_id=req.node_id,
        artifact_type=req.artifact_type,
        content=req.content,
        version=task.artifact_version,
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

    # check artifact exists for current node at current version
    node_artifacts = [
        a for a in store.artifacts.values()
        if a.task_id == task.task_id
        and a.node_id == step.step_id
        and a.version == task.artifact_version
    ]
    if not node_artifacts:
        raise HTTPException(400, "No artifact submitted for current node")

    artifact = node_artifacts[-1]

    # transition: running -> rule_checking
    task.state = TaskState.rule_checking

    # run structural validation
    passed, reason = run_structural_validation(task, artifact, store)

    node_name = nt.name
    if passed:
        if step.is_final:
            # final_pass: rule_checking -> pending_review
            task.state = TaskState.pending_review
            logger.info("finish_node FINAL_PASS: task=%s node=%s → pending_review",
                        task.task_id, node_name)
            return FinishNodeResponse(
                rule_check_passed=True,
                retry_count=task.retry_count,
                max_retries=nt.retry_policy.max_retries,
                pending_human_review=True,
            )
        else:
            # mid_pass: rule_checking -> ready, advance step, auto-chain to running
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
            # fail_retry: rule_checking -> running, retry_count++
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
            # fail_exhausted: stay running, let agent keep trying
            task.retry_count += 1
            task.state = TaskState.running
            logger.warning("finish_node FAIL_EXHAUSTED: task=%s node=%s retry=%d",
                           task.task_id, node_name, task.retry_count)
            return FinishNodeResponse(
                rule_check_passed=False,
                retry_count=task.retry_count,
                max_retries=nt.retry_policy.max_retries,
                failure_reason=f"Retry {task.retry_count}: {reason}",
            )


# ── Communication endpoints ──────────────────────────────────────

@router.get("/threads")
async def list_threads(room_id: str, type: Optional[str] = None, status: Optional[str] = None):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    threads = spec.communication.threads
    if type:
        threads = [t for t in threads if t.type.value == type]
    if status:
        threads = [t for t in threads if t.status.value == status]
    return {"threads": threads}


@router.get("/threads/{thread_id}")
async def get_thread(thread_id: str, room_id: str):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    for t in spec.communication.threads:
        if t.thread_id == thread_id:
            return t
    raise HTTPException(404, "Thread not found")


@router.post("/threads")
async def post_thread(room_id: str, req: PostThreadRequest):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    thread = Thread(
        type=req.type, title=req.title, content=req.content,
        node_id=req.node_id, created_by="agent",
    )
    spec.communication.threads.append(thread)
    return {"thread_id": thread.thread_id}


@router.post("/threads/{thread_id}/reply")
async def reply_thread(thread_id: str, room_id: str, req: ReplyRequest):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    for t in spec.communication.threads:
        if t.thread_id == thread_id:
            reply = ThreadReply(author="agent", content=req.content)
            t.replies.append(reply)
            return {"reply_id": reply.reply_id}
    raise HTTPException(404, "Thread not found")


@router.post("/threads/{thread_id}/resolve")
async def resolve_thread(thread_id: str, room_id: str):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    for t in spec.communication.threads:
        if t.thread_id == thread_id:
            t.status = ThreadStatus.resolved
            return {"ok": True}
    raise HTTPException(404, "Thread not found")


@router.get("/human-messages")
async def list_human_messages(room_id: str):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    return {"messages": spec.communication.human_messages}


@router.post("/human-messages/{message_id}/reply")
async def reply_human_message(message_id: str, room_id: str, req: ReplyRequest):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, "Room not found")
    for m in spec.communication.human_messages:
        if m.message_id == message_id:
            reply = ThreadReply(author="agent", content=req.content)
            m.replies.append(reply)
            return {"reply_id": reply.reply_id}
    raise HTTPException(404, "Message not found")


# ── Helpers ───────────────────────────────────────────────────────

def _find_running_task():
    """Find the currently running task (Phase 1: at most one)."""
    for task in store.tasks.values():
        if task.state == TaskState.running:
            return task
    return None
