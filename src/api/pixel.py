"""Pixel Bridge API v2.1 — transforms Matrix state into pixel-renderable format.

v2.1 changes:
  - Room is static: no RoomRun, no derive_room_state
  - Task found directly from store.tasks, not via RoomRun
  - Seat found via task.seat_id, not spec.seat_id
  - artifact_version → artifact_revision
"""

import logging
from fastapi import APIRouter, HTTPException
from pathlib import Path

from ..store import store
from ..engine import find_active_tasks, get_completed_task_count, generate_task_contract
from ..models import SeatState, TaskState

logger = logging.getLogger("matrix.pixel")

router = APIRouter()

# ── Node type → pixel furniture theme ─────────────────────────────

NODE_TYPE_FURNITURE = {
    "alignment":  {"furniture": "compass_table",  "icon": "compass",  "color": 0x6366f1},
    "production": {"furniture": "anvil",           "icon": "hammer",   "color": 0xf59e0b},
    "validation": {"furniture": "scales",          "icon": "balance",  "color": 0x10b981},
    "acceptance": {"furniture": "stamp_desk",      "icon": "seal",     "color": 0xef4444},
}

TASK_STATE_ANIM = {
    "created":        "orb_forming",
    "ready":          "orb_pulse",
    "running":        "orb_spin",
    "rule_checking":  "orb_flash",
    "pending_review": "orb_gold",
    "success":        "orb_burst",
    "failed":         "orb_shatter",
    "closed":         "orb_none",
    "blocked":        "orb_freeze",
}

SEAT_STATE_ANIM = {
    "unregistered":  "agent_absent",
    "requesting":    "agent_at_door",
    "rejected":      "agent_rejected",
    "verified":      "agent_enter",
    "plugin_loaded": "agent_equip",
    "running":       "agent_work",
    "blocked":       "agent_confused",
    "finished":      "agent_celebrate",
    "released":      "agent_leave",
}


@router.get("/rooms")
async def list_rooms():
    rooms = []
    for spec in store.room_specs.values():
        # Find default workflow from bindings
        wb = store.workflow_bindings.get(spec.room_id)
        wf = None
        if wb and wb.available:
            defaults = [e for e in wb.available if e.is_default]
            wf_id = defaults[0].workflow_id if defaults else wb.available[0].workflow_id
            wf = store.workflows.get(wf_id)

        step_count = len(wf.steps) if wf else 0
        completed = get_completed_task_count(spec.room_id, store)
        active = find_active_tasks(spec.room_id, store)

        state = "archived" if spec.archived else ("active" if active else "idle")

        rooms.append({
            "room_id": spec.room_id,
            "name": spec.name,
            "state": state,
            "step_count": step_count,
            "completed_runs": completed,
            "workflow_type": wf.workflow_type.value if wf else "engineering",
        })
    return {"rooms": rooms}


@router.get("/rooms/{room_id}")
async def get_room_layout(room_id: str):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, f"Room {room_id} not found")

    # Find workflow from bindings
    wb = store.workflow_bindings.get(room_id)
    wf = None
    if wb and wb.available:
        defaults = [e for e in wb.available if e.is_default]
        wf_id = defaults[0].workflow_id if defaults else wb.available[0].workflow_id
        wf = store.workflows.get(wf_id)

    if not wf:
        raise HTTPException(404, f"No workflow bound to room {room_id}")

    active = find_active_tasks(room_id, store)
    state = "archived" if spec.archived else ("active" if active else "idle")

    zones = []
    for i, step in enumerate(wf.steps):
        nt = store.node_templates.get(step.node_template_id)
        if not nt:
            continue
        theme = NODE_TYPE_FURNITURE.get(nt.node_type.value, NODE_TYPE_FURNITURE["production"])
        zones.append({
            "index": i,
            "step_id": step.step_id,
            "name": nt.name,
            "node_type": nt.node_type.value,
            "is_final": step.is_final,
            "furniture": theme["furniture"],
            "icon": theme["icon"],
            "color": theme["color"],
            "artifact_type": nt.output.artifact_type,
            "required_fields": nt.output.required_fields,
            "x": 200 + i * 280,
            "y": 400,
        })

    room_width = max(1280, 300 + len(wf.steps) * 280)

    tools = []
    for s in wf.steps:
        nt = store.node_templates.get(s.node_template_id)
        if nt:
            tools.extend(nt.allowed_context_tools)
    tools = list(set(tools))

    return {
        "room_id": spec.room_id,
        "name": spec.name,
        "state": state,
        "workflow_type": wf.workflow_type.value,
        "width": room_width,
        "height": 720,
        "zones": zones,
        "tools": tools,
    }


@router.get("/rooms/{room_id}/state")
async def get_room_state(room_id: str):
    spec = store.room_specs.get(room_id)
    if not spec:
        raise HTTPException(404, f"Room {room_id} not found")

    active = find_active_tasks(room_id, store)
    room_state = "archived" if spec.archived else ("active" if active else "idle")

    # Pick the first active task for display
    task_data = None
    contract_data = None
    seat_data = None
    artifacts = []

    task = active[0] if active else None
    if task:
        wf = store.workflows.get(task.workflow_id)
        step_count = len(wf.steps) if wf else 0
        task_data = {
            "task_id": task.task_id,
            "state": task.state.value,
            "current_step_index": task.current_step_index,
            "step_count": step_count,
            "retry_count": task.retry_count,
            "artifact_revision": task.artifact_revision,
            "animation": TASK_STATE_ANIM.get(task.state.value, "orb_pulse"),
        }
        if task.state in (TaskState.running, TaskState.ready):
            try:
                tc = generate_task_contract(task, store)
                contract_data = {
                    "name": tc.name,
                    "description": tc.description,
                    "node_type": tc.node_type.value,
                    "output_type": tc.output.artifact_type,
                    "required_fields": tc.output.required_fields,
                }
            except Exception:
                pass

        # Seat via task
        seat = store.seats.get(task.seat_id)
        if seat:
            seat_data = {
                "seat_id": seat.seat_id,
                "agent_id": seat.agent_id,
                "state": seat.state.value,
                "animation": SEAT_STATE_ANIM.get(seat.state.value, "agent_absent"),
            }

        # Artifacts for this task (summary only — full content via /api/admin/artifact/{id})
        for a in store.artifacts.values():
            if a.task_id == task.task_id:
                content_str = str(a.content) if a.content else ""
                artifacts.append({
                    "artifact_id": a.artifact_id,
                    "node_id": a.node_id,
                    "artifact_type": a.artifact_type,
                    "version": a.version,
                    "snippet": content_str[:200] if len(content_str) > 200 else content_str,
                    "size": len(content_str),
                })

    return {
        "room_id": room_id,
        "room_state": room_state,
        "task": task_data,
        "contract": contract_data,
        "seat": seat_data,
        "artifacts": artifacts,
    }
