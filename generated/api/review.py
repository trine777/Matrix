"""
Review API — 3 endpoints for human oversight.
GET /status/{task_id}, POST /submit, POST /score
Generated from v2_artifacts.json.
"""
from __future__ import annotations

from datetime import datetime
from typing import Any, Optional

from fastapi import APIRouter, HTTPException
from pydantic import BaseModel, Field

from ..engine import (
    ROOM_MACHINE,
    SEAT_MACHINE,
    TASK_MACHINE,
    InvalidTransition,
)
from ..models import (
    FinalArtifact,
    HumanReview,
    RejectionFeedback,
    RejectionItem,
    ReviewDecision,
    ReviewRound,
    RoomState,
    SeatState,
    TaskState,
)
from ..store import store

router = APIRouter()


# ── Request schemas ──────────────────────────────────────────────────────────

class SubmitReviewReq(BaseModel):
    task_id: str
    reviewer_id: str = ""
    decision: ReviewDecision
    feedback: str = ""
    rejection_feedback: Optional[RejectionFeedback] = None
    selected_artifact_id: Optional[str] = None


class SubmitScoreReq(BaseModel):
    task_id: str
    reviewer_id: str = ""
    score: int  # 1-5
    comment: str = ""


# ── 1. GET /status/{task_id} ────────────────────────────────────────────────

@router.get("/status/{task_id}")
def get_review_status(task_id: str) -> dict:
    task = store.tasks.get(task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    # Gather all artifacts for this task
    artifacts = [
        a.model_dump()
        for a in store.artifacts.values()
        if a.task_id == task_id
    ]

    # Get HumanReview if any
    review = store.human_reviews.get(task_id)

    return {
        "task_id": task_id,
        "task_state": task.state.value,
        "current_step_index": task.current_step_index,
        "artifact_version": task.artifact_version,
        "retry_count": task.retry_count,
        "artifacts": artifacts,
        "review": review.model_dump() if review else None,
    }


# ── 2. POST /submit ─────────────────────────────────────────────────────────

@router.post("/submit")
def submit_review(req: SubmitReviewReq) -> dict:
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    if task.state != TaskState.pending_review:
        raise HTTPException(
            400,
            f"Task must be in 'pending_review', got '{task.state.value}'",
        )

    # Ensure HumanReview record exists
    if req.task_id not in store.human_reviews:
        store.human_reviews[req.task_id] = HumanReview(
            task_id=req.task_id,
            reviewer_id=req.reviewer_id,
        )
    hr = store.human_reviews[req.task_id]

    # Build context for guard evaluation
    ctx = {
        "artifact_version": task.artifact_version,
        "max_revision_rounds": task.max_revision_rounds,
    }

    round_entry = ReviewRound(
        round_number=len(hr.rounds) + 1,
        decision=req.decision,
        feedback=req.feedback,
    )
    hr.rounds.append(round_entry)

    if req.decision == ReviewDecision.approved:
        # approve → success
        try:
            TASK_MACHINE.fire(task.state.value, "approve", ctx)
        except InvalidTransition as e:
            raise HTTPException(400, str(e))
        task.state = TaskState.success

        # Record final artifact — pick latest artifact for this task
        _record_final_artifact(task)

        return {
            "decision": "approved",
            "new_state": task.state.value,
        }

    elif req.decision == ReviewDecision.rejected:
        if task.artifact_version < task.max_revision_rounds:
            # reject with version<max → restart
            try:
                TASK_MACHINE.fire(task.state.value, "reject", ctx)
            except InvalidTransition as e:
                raise HTTPException(400, str(e))
            task.state = TaskState.running
            task.artifact_version += 1
            task.current_step_index = 0
            task.retry_count = 0

            return {
                "decision": "rejected",
                "new_state": task.state.value,
                "artifact_version": task.artifact_version,
                "restarted": True,
            }
        else:
            # version>=max → force_select
            if not req.selected_artifact_id:
                raise HTTPException(
                    400,
                    "Max revision rounds reached. Must provide selected_artifact_id for force_select.",
                )
            try:
                TASK_MACHINE.fire(task.state.value, "force_select", ctx)
            except InvalidTransition as e:
                raise HTTPException(400, str(e))
            task.state = TaskState.success

            # Record force-selected artifact
            store.final_artifacts[task.task_id] = FinalArtifact(
                task_id=task.task_id,
                selected_artifact_id=req.selected_artifact_id,
                confirmed_at=datetime.utcnow(),
                confirmed_by=req.reviewer_id,
            )
            hr.selected_artifact_id = req.selected_artifact_id

            return {
                "decision": "force_select",
                "new_state": task.state.value,
                "selected_artifact_id": req.selected_artifact_id,
            }

    elif req.decision == ReviewDecision.abandoned:
        # abandon → failed
        try:
            TASK_MACHINE.fire(task.state.value, "abandon", ctx)
        except InvalidTransition as e:
            raise HTTPException(400, str(e))
        task.state = TaskState.failed

        return {
            "decision": "abandoned",
            "new_state": task.state.value,
        }

    raise HTTPException(400, f"Unknown decision: {req.decision}")


# ── 3. POST /score ──────────────────────────────────────────────────────────

@router.post("/score")
def submit_score(req: SubmitScoreReq) -> dict:
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    if req.score < 1 or req.score > 5:
        raise HTTPException(400, "Score must be 1-5")

    if task.state not in (TaskState.success, TaskState.failed):
        raise HTTPException(
            400,
            f"Task must be in 'success' or 'failed' to score, got '{task.state.value}'",
        )

    # Record score in HumanReview
    if req.task_id not in store.human_reviews:
        store.human_reviews[req.task_id] = HumanReview(
            task_id=req.task_id,
            reviewer_id=req.reviewer_id,
        )
    hr = store.human_reviews[req.task_id]
    hr.score = req.score
    hr.comment = req.comment
    hr.completed_at = datetime.utcnow()

    # Task → closed (finalize)
    ctx = {}
    try:
        TASK_MACHINE.fire(task.state.value, "finalize", ctx)
    except InvalidTransition as e:
        raise HTTPException(400, str(e))
    task.state = TaskState.closed

    # Record final artifact if not already
    if task.task_id not in store.final_artifacts:
        _record_final_artifact(task)

    # Room → completed
    room = store.rooms.get(task.room_id)
    if room:
        try:
            ROOM_MACHINE.fire(room.state.value, "task_closed")
            room.state = RoomState.completed
        except InvalidTransition:
            pass

    # Seat → finished
    if room and room.seat_id:
        seat = store.seats.get(room.seat_id)
        if seat:
            try:
                SEAT_MACHINE.fire(seat.state.value, "task_completed")
                seat.state = SeatState.finished
            except InvalidTransition:
                pass

    return {
        "task_id": req.task_id,
        "score": req.score,
        "new_state": task.state.value,
    }


# ── Helpers ──────────────────────────────────────────────────────────────────

def _record_final_artifact(task: Any) -> None:
    """Pick the latest artifact for the task and record as FinalArtifact."""
    if task.task_id in store.final_artifacts:
        return
    latest = None
    for a in store.artifacts.values():
        if a.task_id == task.task_id:
            if latest is None or a.version > latest.version:
                latest = a
            elif a.version == latest.version:
                # Same version, pick later created_at
                if a.created_at >= latest.created_at:
                    latest = a
    if latest:
        store.final_artifacts[task.task_id] = FinalArtifact(
            task_id=task.task_id,
            selected_artifact_id=latest.artifact_id,
            confirmed_at=datetime.utcnow(),
            confirmed_by="system",
        )
