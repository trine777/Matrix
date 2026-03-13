"""
Plugin API — 15 endpoints for runtime governance.
Generated from v2_artifacts.json.
"""
from __future__ import annotations

import hashlib
from datetime import datetime
from typing import Any, Optional

from fastapi import APIRouter, HTTPException, Query
from pydantic import BaseModel, Field

from ..engine import (
    ROOM_MACHINE,
    SEAT_MACHINE,
    TASK_MACHINE,
    InvalidTransition,
    generate_task_contract,
    run_structural_validation,
)
from ..models import (
    Artifact,
    ArtifactRole,
    HumanMessage,
    LogEntry,
    LogLevel,
    RoomState,
    SeatState,
    TaskState,
    Thread,
    ThreadReply,
    ThreadStatus,
    ThreadType,
    _uid,
)
from ..store import store

router = APIRouter()


# ── Request schemas ──────────────────────────────────────────────────────────

class RequestPluginReq(BaseModel):
    room_id: str
    credentials: str
    agent_id: str = ""


class EnterRoomReq(BaseModel):
    plugin_id: str
    room_id: str


class InputRefReq(BaseModel):
    ref_id: str
    task_id: str
    step_id: Optional[str] = None


class RequestScriptRunReq(BaseModel):
    task_id: str
    node_id: str
    script_id: str
    params: dict[str, Any] = Field(default_factory=dict)


class SubmitArtifactReq(BaseModel):
    task_id: str
    node_id: str
    artifact_type: ArtifactRole
    content: Any = None
    created_by: str = ""


class SubmitLogsReq(BaseModel):
    task_id: str
    entries: list[LogEntry]


class FinishNodeReq(BaseModel):
    task_id: str
    node_id: str


class CreateThreadReq(BaseModel):
    room_id: str
    thread_type: ThreadType = ThreadType.general
    title: str = ""
    body: str = ""
    created_by: str = ""


class ReplyReq(BaseModel):
    sender: str = ""
    content: str = ""


# ── 1. POST /request-plugin ─────────────────────────────────────────────────

@router.post("/request-plugin")
def request_plugin(req: RequestPluginReq) -> dict:
    room = store.rooms.get(req.room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    seat_id = room.seat_id
    seat = store.seats.get(seat_id)
    if not seat:
        raise HTTPException(404, "Seat not found")

    plugin = store.plugins.get(room.plugin_id) if room.plugin_id else None
    if not plugin:
        raise HTTPException(404, "Plugin not found")

    # Seat: unregistered → requesting
    try:
        SEAT_MACHINE.fire(seat.state.value, "request_plugin")
    except InvalidTransition:
        raise HTTPException(400, f"Seat state '{seat.state}' cannot request_plugin")
    seat.state = SeatState.requesting
    seat.agent_id = req.agent_id

    # Verify credentials
    cred_hash = hashlib.sha256(req.credentials.encode()).hexdigest()
    if cred_hash != room.credentials_hash:
        # auth_failed → rejected
        SEAT_MACHINE.fire(seat.state.value, "auth_failed")
        seat.state = SeatState.rejected
        return {"rejected": True, "reason": "Invalid credentials"}

    # auth_passed → verified
    SEAT_MACHINE.fire(seat.state.value, "auth_passed")
    seat.state = SeatState.verified

    # load_plugin → plugin_loaded
    SEAT_MACHINE.fire(seat.state.value, "load_plugin")
    seat.state = SeatState.plugin_loaded

    return {
        "rejected": False,
        "plugin_id": plugin.plugin_id,
        "room_id": room.room_id,
        "seat_id": seat.seat_id,
        "work_manual": plugin.work_manual,
    }


# ── 2. POST /enter-room ─────────────────────────────────────────────────────

@router.post("/enter-room")
def enter_room(req: EnterRoomReq) -> dict:
    room = store.rooms.get(req.room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    plugin = store.plugins.get(req.plugin_id)
    if not plugin:
        raise HTTPException(404, "Plugin not found")

    seat = store.seats.get(room.seat_id)
    if not seat:
        raise HTTPException(404, "Seat not found")

    task_id = room.current_task_id
    task = store.tasks.get(task_id) if task_id else None
    if not task:
        raise HTTPException(400, "No task assigned to room")

    # Seat: plugin_loaded → running
    try:
        SEAT_MACHINE.fire(seat.state.value, "enter_room")
    except InvalidTransition:
        raise HTTPException(400, f"Seat state '{seat.state}' cannot enter_room")
    seat.state = SeatState.running

    # Task: ready → running
    try:
        TASK_MACHINE.fire(task.state.value, "start_node")
    except InvalidTransition:
        raise HTTPException(400, f"Task state '{task.state}' cannot start_node")
    task.state = TaskState.running

    # Room: created → active
    try:
        ROOM_MACHINE.fire(room.state.value, "task_mounted")
        room.state = RoomState.active
    except InvalidTransition:
        # Room may already be active (e.g. after rejection restart)
        pass

    # Generate task contract
    contract = generate_task_contract(task, store)

    # Build node list
    wf = store.workflows[task.workflow_id]
    node_list = []
    for step in wf.steps:
        nt = store.node_templates.get(step.node_template_id)
        node_list.append({
            "step_id": step.step_id,
            "node_template_id": step.node_template_id,
            "name": nt.name if nt else "",
            "position": step.position,
            "is_final": step.is_final,
        })

    return {
        "task_id": task.task_id,
        "task_contract": contract.model_dump(),
        "node_list": node_list,
    }


# ── 3. GET /task-contract/{task_id} ─────────────────────────────────────────

@router.get("/task-contract/{task_id}")
def get_task_contract(task_id: str) -> dict:
    task = store.tasks.get(task_id)
    if not task:
        raise HTTPException(404, "Task not found")
    if task.state not in (TaskState.running, TaskState.ready):
        raise HTTPException(400, f"Task state '{task.state}' — must be running or ready")

    contract = generate_task_contract(task, store)
    return {"task_contract": contract.model_dump()}


# ── 4. POST /input-ref ──────────────────────────────────────────────────────

@router.post("/input-ref")
def get_input_ref(req: InputRefReq) -> dict:
    # Find artifact by ref_id (artifact_id)
    art = store.artifacts.get(req.ref_id)
    if not art:
        # Try searching by task_id + step_id
        for a in store.artifacts.values():
            if a.task_id == req.task_id and a.node_id == (req.step_id or ""):
                art = a
                break
    if not art:
        raise HTTPException(404, "Artifact not found for input ref")
    return {"artifact": art.model_dump()}


# ── 5. POST /request-script-run ─────────────────────────────────────────────

@router.post("/request-script-run")
def request_script_run(req: RequestScriptRunReq) -> dict:
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    wf = store.workflows.get(task.workflow_id)
    if not wf:
        raise HTTPException(404, "Workflow not found")

    step = wf.steps[task.current_step_index]
    nt = store.node_templates.get(step.node_template_id)
    if not nt:
        raise HTTPException(404, "NodeTemplate not found")

    if req.script_id not in nt.allowed_scripts:
        raise HTTPException(400, f"Script '{req.script_id}' not in allowed_scripts")

    # v1: simulated script execution
    return {
        "script_id": req.script_id,
        "result": "simulated_ok",
        "output": {},
    }


# ── 6. POST /submit-artifact ────────────────────────────────────────────────

@router.post("/submit-artifact")
def submit_artifact(req: SubmitArtifactReq) -> dict:
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    wf = store.workflows.get(task.workflow_id)
    if not wf:
        raise HTTPException(404, "Workflow not found")

    step = wf.steps[task.current_step_index]
    nt = store.node_templates.get(step.node_template_id)
    if not nt:
        raise HTTPException(404, "NodeTemplate not found")

    # Guard: node_id must match current step
    if req.node_id != step.step_id:
        raise HTTPException(400, f"node_id mismatch: expected '{step.step_id}', got '{req.node_id}'")

    # Guard: artifact_type must match nt.output.artifact_type
    if req.artifact_type != nt.output.artifact_type:
        raise HTTPException(
            400,
            f"artifact_type mismatch: expected '{nt.output.artifact_type.value}', got '{req.artifact_type.value}'",
        )

    artifact = Artifact(
        task_id=req.task_id,
        node_id=req.node_id,
        artifact_type=req.artifact_type,
        content=req.content,
        version=task.artifact_version,
        created_by=req.created_by,
    )
    store.artifacts[artifact.artifact_id] = artifact

    return {"artifact_id": artifact.artifact_id, "artifact": artifact.model_dump()}


# ── 7. POST /submit-logs ────────────────────────────────────────────────────

@router.post("/submit-logs")
def submit_logs(req: SubmitLogsReq) -> dict:
    if req.task_id not in store.tasks:
        raise HTTPException(404, "Task not found")

    if req.task_id not in store.logs:
        store.logs[req.task_id] = []
    store.logs[req.task_id].extend(req.entries)

    return {"count": len(req.entries)}


# ── 8. POST /finish-node ────────────────────────────────────────────────────

@router.post("/finish-node")
def finish_node(req: FinishNodeReq) -> dict:
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    wf = store.workflows.get(task.workflow_id)
    if not wf:
        raise HTTPException(404, "Workflow not found")

    step = wf.steps[task.current_step_index]
    nt = store.node_templates.get(step.node_template_id)
    if not nt:
        raise HTTPException(404, "NodeTemplate not found")

    # Task must be running
    if task.state != TaskState.running:
        raise HTTPException(400, f"Task state must be 'running', got '{task.state}'")

    # running → rule_checking
    TASK_MACHINE.fire(task.state.value, "finish_node")
    task.state = TaskState.rule_checking

    # Find the latest artifact for this step + version
    latest_artifact = None
    for a in store.artifacts.values():
        if (
            a.task_id == task.task_id
            and a.node_id == step.step_id
            and a.version == task.artifact_version
        ):
            latest_artifact = a

    # Run structural validation
    content = latest_artifact.content if latest_artifact else None
    passed, errors = run_structural_validation(
        nt.structural_validation_rules, content
    )

    ctx = {
        "is_final": step.is_final,
        "retry_count": task.retry_count,
        "max_retries": nt.retry_policy.max_retries,
        "artifact_version": task.artifact_version,
        "max_revision_rounds": task.max_revision_rounds,
    }

    if passed:
        if step.is_final:
            # final_pass → pending_review
            TASK_MACHINE.fire(task.state.value, "final_pass", ctx)
            task.state = TaskState.pending_review
            return {
                "trigger": "final_pass",
                "new_state": task.state.value,
                "validation_passed": True,
                "errors": [],
            }
        else:
            # mid_pass → advance step, retry_count=0
            TASK_MACHINE.fire(task.state.value, "mid_pass", ctx)
            task.state = TaskState.ready
            task.current_step_index += 1
            task.retry_count = 0

            # Auto start next node: ready → running
            TASK_MACHINE.fire(task.state.value, "start_node")
            task.state = TaskState.running

            return {
                "trigger": "mid_pass",
                "new_state": task.state.value,
                "validation_passed": True,
                "errors": [],
                "next_step_index": task.current_step_index,
            }
    else:
        # Validation failed
        task.retry_count += 1

        ctx["retry_count"] = task.retry_count

        if task.retry_count >= nt.retry_policy.max_retries:
            # fail_exhausted
            TASK_MACHINE.fire(task.state.value, "fail_exhausted", ctx)
            task.state = TaskState.failed
            return {
                "trigger": "fail_exhausted",
                "new_state": task.state.value,
                "validation_passed": False,
                "errors": errors,
            }
        else:
            # fail_retry
            TASK_MACHINE.fire(task.state.value, "fail_retry", ctx)
            task.state = TaskState.running
            return {
                "trigger": "fail_retry",
                "new_state": task.state.value,
                "validation_passed": False,
                "errors": errors,
                "retry_count": task.retry_count,
            }


# ── 9. GET /threads ─────────────────────────────────────────────────────────

@router.get("/threads")
def list_threads(
    room_id: str,
    thread_type: Optional[ThreadType] = None,
    status: Optional[ThreadStatus] = None,
) -> dict:
    room = store.rooms.get(room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    threads = room.communication.threads
    if thread_type is not None:
        threads = [t for t in threads if t.thread_type == thread_type]
    if status is not None:
        threads = [t for t in threads if t.status == status]

    return {"threads": [t.model_dump() for t in threads]}


# ── 10. GET /threads/{thread_id} ────────────────────────────────────────────

@router.get("/threads/{thread_id}")
def get_thread(thread_id: str, room_id: str) -> dict:
    room = store.rooms.get(room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    for t in room.communication.threads:
        if t.thread_id == thread_id:
            return {"thread": t.model_dump()}
    raise HTTPException(404, "Thread not found")


# ── 11. POST /threads ───────────────────────────────────────────────────────

@router.post("/threads")
def post_thread(req: CreateThreadReq) -> dict:
    room = store.rooms.get(req.room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    thread = Thread(
        thread_type=req.thread_type,
        title=req.title,
        body=req.body,
        created_by=req.created_by,
    )
    room.communication.threads.append(thread)

    return {"thread_id": thread.thread_id, "thread": thread.model_dump()}


# ── 12. POST /threads/{thread_id}/reply ─────────────────────────────────────

@router.post("/threads/{thread_id}/reply")
def reply_thread(thread_id: str, req: ReplyReq, room_id: str = Query(...)) -> dict:
    room = store.rooms.get(room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    for t in room.communication.threads:
        if t.thread_id == thread_id:
            reply = ThreadReply(sender=req.sender, content=req.content)
            t.replies.append(reply)
            return {"reply_id": reply.reply_id, "reply": reply.model_dump()}
    raise HTTPException(404, "Thread not found")


# ── 13. POST /threads/{thread_id}/resolve ────────────────────────────────────

@router.post("/threads/{thread_id}/resolve")
def resolve_thread(thread_id: str, room_id: str = Query(...)) -> dict:
    room = store.rooms.get(room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    for t in room.communication.threads:
        if t.thread_id == thread_id:
            t.status = ThreadStatus.resolved
            return {"thread_id": thread_id, "status": "resolved"}
    raise HTTPException(404, "Thread not found")


# ── 14. GET /human-messages ──────────────────────────────────────────────────

@router.get("/human-messages")
def list_human_messages(room_id: str) -> dict:
    room = store.rooms.get(room_id)
    if not room:
        raise HTTPException(404, "Room not found")
    return {"human_messages": [m.model_dump() for m in room.communication.human_messages]}


# ── 15. POST /human-messages/{message_id}/reply ─────────────────────────────

@router.post("/human-messages/{message_id}/reply")
def reply_human_message(message_id: str, req: ReplyReq, room_id: str = Query(...)) -> dict:
    room = store.rooms.get(room_id)
    if not room:
        raise HTTPException(404, "Room not found")

    for m in room.communication.human_messages:
        if m.message_id == message_id:
            reply = ThreadReply(sender=req.sender, content=req.content)
            m.replies.append(reply)
            return {"reply_id": reply.reply_id, "reply": reply.model_dump()}
    raise HTTPException(404, "Human message not found")
