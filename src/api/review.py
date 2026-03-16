"""Review API v2.1 — derived from docs/matrix-spec.yaml api.review section.

v2.1 changes:
  - No RoomRun — task closure doesn't complete a run
  - Seat reset via task.seat_id instead of spec.seat_id
  - artifact_version → artifact_revision
"""

import logging
from fastapi import APIRouter, HTTPException
from fastapi.responses import HTMLResponse
from pydantic import BaseModel
from typing import Any, Optional
import json as _json

logger = logging.getLogger("matrix.review")

from ..models import (
    TaskState, SeatState,
    ReviewDecision, ReviewRound, HumanReview, FinalArtifact,
)
from ..store import store
from ..memory import on_task_closed

router = APIRouter()


# ── Request/Response models ───────────────────────────────────────

class NodeValidationRule(BaseModel):
    rule_id: str
    type: str
    target: str
    description: str = ""

class NodeQualityGate(BaseModel):
    structural_check_enabled: bool = True
    machine_check_enabled: bool = False
    human_review_required: bool = False

class WorkflowNodeInfo(BaseModel):
    step_id: str
    name: str
    description: str = ""
    node_type: str
    artifact_type: str
    required_fields: list[str] = []
    is_final: bool = False
    validation_rules: list[NodeValidationRule] = []
    quality_gate: NodeQualityGate = NodeQualityGate()


class ReviewStatusResponse(BaseModel):
    task_id: str
    room_id: str = ""
    state: str
    current_step_index: int
    step_count: int = 0
    artifact_revision: int
    max_revision_rounds: int
    artifacts: list[dict[str, Any]]
    review: Optional[HumanReview] = None
    nodes: list[WorkflowNodeInfo] = []


class SubmitReviewRequest(BaseModel):
    task_id: str
    decision: ReviewDecision
    feedback: Optional[str] = None
    selected_artifact_id: Optional[str] = None


class SubmitReviewResponse(BaseModel):
    ok: bool
    new_state: str
    message: str = ""


class SubmitScoreRequest(BaseModel):
    task_id: str
    score: int
    comment: Optional[str] = None


# ── Endpoints ─────────────────────────────────────────────────────

@router.get("/status/{task_id}", response_model=ReviewStatusResponse)
async def get_review_status(task_id: str):
    task = store.tasks.get(task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    artifacts = []
    for a in store.artifacts.values():
        if a.task_id == task_id:
            content_str = str(a.content) if a.content else ""
            artifacts.append({
                "artifact_id": a.artifact_id,
                "node_id": a.node_id,
                "artifact_type": a.artifact_type,
                "version": a.version,
                "content": a.content,
                "size": len(content_str),
            })

    review = store.human_reviews.get(task_id)

    # Build workflow node info
    nodes: list[WorkflowNodeInfo] = []
    wf = store.workflows.get(task.workflow_id)
    if wf:
        for step in wf.steps:
            nt = store.node_templates.get(step.node_template_id)
            if nt:
                nodes.append(WorkflowNodeInfo(
                    step_id=step.step_id,
                    name=nt.name,
                    description=nt.description,
                    node_type=nt.node_type.value,
                    artifact_type=nt.output.artifact_type,
                    required_fields=nt.output.required_fields,
                    is_final=step.is_final,
                    validation_rules=[
                        NodeValidationRule(
                            rule_id=vr.rule_id, type=vr.type.value,
                            target=vr.target, description=vr.description,
                        ) for vr in nt.structural_validation_rules
                    ],
                    quality_gate=NodeQualityGate(
                        structural_check_enabled=True,
                        machine_check_enabled=nt.quality_gate.machine_check_enabled,
                        human_review_required=nt.quality_gate.human_review_required,
                    ),
                ))

    return ReviewStatusResponse(
        task_id=task_id,
        room_id=task.room_id,
        state=task.state.value,
        current_step_index=task.current_step_index,
        step_count=len(nodes),
        artifact_revision=task.artifact_revision,
        max_revision_rounds=task.max_revision_rounds,
        artifacts=artifacts,
        review=review,
        nodes=nodes,
    )


@router.post("/submit", response_model=SubmitReviewResponse)
async def submit_review(req: SubmitReviewRequest):
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    if task.state != TaskState.pending_review:
        raise HTTPException(400, f"Task not in pending_review: {task.state.value}")

    if req.task_id not in store.human_reviews:
        store.human_reviews[req.task_id] = HumanReview(
            task_id=req.task_id,
            reviewer_id=task.assigned_reviewer_id,
        )
    review = store.human_reviews[req.task_id]

    round_num = len(review.rounds) + 1
    review.rounds.append(ReviewRound(
        round=round_num,
        artifact_revision=task.artifact_revision,
        decision=req.decision,
        feedback=req.feedback,
    ))

    # Close policy: is_final triggers review; quality_gate.human_review_required controls score
    # human_review_required=true → must score (pending_review → success → closed)
    # human_review_required=false → auto-close (pending_review → closed)
    wf = store.workflows[task.workflow_id]
    final_step = wf.steps[-1]
    final_nt = store.node_templates.get(final_step.node_template_id)
    requires_score = True
    if final_nt and not final_nt.quality_gate.human_review_required:
        requires_score = False

    if req.decision == ReviewDecision.approved:

        final_arts = [
            a for a in store.artifacts.values()
            if a.task_id == task.task_id
            and a.node_id == final_step.step_id
            and a.version == task.artifact_revision
        ]
        if final_arts:
            selected = final_arts[-1]
            store.final_artifacts[task.task_id] = FinalArtifact(
                task_id=task.task_id,
                selected_artifact_id=selected.artifact_id,
                confirmed_by=task.assigned_reviewer_id,
            )
            review.selected_artifact_id = selected.artifact_id

        if requires_score:
            task.state = TaskState.success
            logger.info("review APPROVED: task=%s rev%d → success (score required)",
                        task.task_id, task.artifact_revision)
            return SubmitReviewResponse(ok=True, new_state=task.state.value,
                                        message="Approved. Score required to close.")
        else:
            task.state = TaskState.closed
            from datetime import datetime
            task.completed_at = datetime.utcnow()
            # Seat: finished → released (task closed)
            seat = store.seats.get(task.seat_id)
            if seat:
                seat.state = SeatState.released
            logger.info("review APPROVED: task=%s rev%d → closed (score not required)",
                        task.task_id, task.artifact_revision)
            return SubmitReviewResponse(ok=True, new_state=task.state.value,
                                        message="Approved. Auto-closed (score not required by policy).")

    elif req.decision == ReviewDecision.rejected:
        if not req.feedback:
            raise HTTPException(400, "Feedback required when rejecting")

        if task.artifact_revision < task.max_revision_rounds:
            task.artifact_revision += 1
            task.current_step_index = 0
            task.retry_count = 0
            task.state = TaskState.running
            # Seat: finished → running (agent re-executes after reject)
            seat = store.seats.get(task.seat_id)
            if seat and seat.state == SeatState.finished:
                seat.state = SeatState.running
            logger.info("review REJECTED: task=%s → restart rev%d/%d feedback=%s",
                        task.task_id, task.artifact_revision, task.max_revision_rounds,
                        req.feedback[:100] if req.feedback else "")
            return SubmitReviewResponse(
                ok=True, new_state=task.state.value,
                message=f"Rejected. Restarting workflow (revision {task.artifact_revision}/{task.max_revision_rounds}).",
            )
        else:
            if not req.selected_artifact_id:
                raise HTTPException(400,
                                    f"Max revisions ({task.max_revision_rounds}) reached. "
                                    f"Must provide selected_artifact_id to choose a version.")
            if req.selected_artifact_id not in store.artifacts:
                raise HTTPException(400, f"Artifact not found: {req.selected_artifact_id}")

            store.final_artifacts[task.task_id] = FinalArtifact(
                task_id=task.task_id,
                selected_artifact_id=req.selected_artifact_id,
                confirmed_by=task.assigned_reviewer_id,
            )
            review.selected_artifact_id = req.selected_artifact_id

            # Same close policy as approved: check quality_gate
            if requires_score:
                task.state = TaskState.success
                logger.info("review MAX_REV selected: task=%s → success (score required)",
                            task.task_id)
                return SubmitReviewResponse(
                    ok=True, new_state=task.state.value,
                    message=f"Selected artifact: {req.selected_artifact_id}. Score required to close.",
                )
            else:
                task.state = TaskState.closed
                from datetime import datetime
                task.completed_at = datetime.utcnow()
                # Seat: finished → released (task closed)
                seat = store.seats.get(task.seat_id)
                if seat:
                    seat.state = SeatState.released
                logger.info("review MAX_REV selected: task=%s → closed (auto-close)",
                            task.task_id)
                return SubmitReviewResponse(
                    ok=True, new_state=task.state.value,
                    message=f"Selected artifact: {req.selected_artifact_id}. Auto-closed.",
                )

    elif req.decision == ReviewDecision.abandoned:
        task.state = TaskState.failed
        from datetime import datetime
        task.completed_at = datetime.utcnow()
        # Seat: finished → released (task failed)
        seat = store.seats.get(task.seat_id)
        if seat:
            seat.state = SeatState.released
        return SubmitReviewResponse(ok=True, new_state=task.state.value,
                                    message="Abandoned. Task failed.")

    raise HTTPException(400, f"Unknown decision: {req.decision}")


@router.post("/score")
async def submit_score(req: SubmitScoreRequest):
    task = store.tasks.get(req.task_id)
    if not task:
        raise HTTPException(404, "Task not found")

    if task.state != TaskState.success:
        raise HTTPException(400, f"Task not in success state: {task.state.value}")

    if not 1 <= req.score <= 5:
        raise HTTPException(400, "Score must be 1-5")

    review = store.human_reviews.get(req.task_id)
    if review:
        review.score = req.score
        review.comment = req.comment

    # success → closed
    task.state = TaskState.closed
    from datetime import datetime
    task.completed_at = datetime.utcnow()

    spec = store.room_specs.get(task.room_id)

    # Seat: finished → released (task closed after scoring)
    seat = store.seats.get(task.seat_id)
    if seat:
        seat.state = SeatState.released

    # Memory hook
    if spec:
        await on_task_closed(spec, task, store)

    logger.info("review SCORED: task=%s score=%d → closed", task.task_id, req.score)
    return {"ok": True, "state": task.state.value}


# ── Review Page ──────────────────────────────────────────────────

@router.get("/page/{task_id}", response_class=HTMLResponse)
async def review_page(task_id: str):
    task = store.tasks.get(task_id)
    if not task:
        return HTMLResponse("<h1>Task not found</h1>", status_code=404)

    wf = store.workflows.get(task.workflow_id)
    spec = store.room_specs.get(task.room_id)

    artifacts = [
        a for a in store.artifacts.values() if a.task_id == task_id
    ]
    artifacts.sort(key=lambda a: a.created_at)

    artifact_html = ""
    for a in artifacts:
        node_name = a.node_id
        if wf:
            for step in wf.steps:
                if step.step_id == a.node_id:
                    nt = store.node_templates.get(step.node_template_id)
                    if nt:
                        node_name = nt.name
                    break

        content = a.content
        if isinstance(content, dict):
            content_html = ""
            for k, v in content.items():
                val = str(v)
                val_escaped = (val.replace("&", "&amp;").replace("<", "&lt;")
                               .replace(">", "&gt;").replace("\n", "<br>"))
                content_html += f"""
                <div class="field">
                    <div class="field-name">{k}</div>
                    <div class="field-value">{val_escaped}</div>
                </div>"""
        else:
            val_escaped = (str(content).replace("&", "&amp;").replace("<", "&lt;")
                           .replace(">", "&gt;").replace("\n", "<br>"))
            content_html = f'<div class="field-value">{val_escaped}</div>'

        artifact_html += f"""
        <div class="artifact">
            <div class="artifact-header">
                <span class="node-name">{node_name}</span>
                <span class="artifact-type">{a.artifact_type} v{a.version}</span>
            </div>
            {content_html}
        </div>"""

    state = task.state.value
    is_pending = state == "pending_review"

    actions_html = ""
    if is_pending:
        actions_html = f"""
        <div class="actions">
            <form method="post" action="/api/review/submit" id="reviewForm">
                <input type="hidden" name="task_id" value="{task_id}">
                <div class="action-row">
                    <button type="button" class="btn btn-approve" onclick="submitReview('approved')">
                        Approve
                    </button>
                    <button type="button" class="btn btn-reject" onclick="submitReview('rejected')">
                        Reject
                    </button>
                    <button type="button" class="btn btn-abandon" onclick="submitReview('abandoned')">
                        Abandon
                    </button>
                </div>
                <textarea id="feedback" placeholder="Feedback (required for reject)..." rows="3"></textarea>
                <div class="score-row" id="scoreRow" style="display:none;">
                    <label>Score (1-5):</label>
                    <select id="score">
                        <option value="5">5 - Excellent</option>
                        <option value="4">4 - Good</option>
                        <option value="3">3 - Acceptable</option>
                        <option value="2">2 - Poor</option>
                        <option value="1">1 - Bad</option>
                    </select>
                    <button type="button" class="btn btn-score" onclick="submitScore()">Submit Score</button>
                </div>
                <div id="result" class="result"></div>
            </form>
        </div>"""
    else:
        actions_html = f'<div class="status-badge status-{state}">{state}</div>'

    room_name = spec.name if spec else "Unknown"

    return HTMLResponse(f"""<!DOCTYPE html>
<html lang="zh">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Review: {task_id}</title>
<style>
    * {{ margin: 0; padding: 0; box-sizing: border-box; }}
    body {{ font-family: -apple-system, 'Segoe UI', sans-serif; background: #f5f5f7; color: #1d1d1f; padding: 20px; }}
    .container {{ max-width: 900px; margin: 0 auto; }}
    h1 {{ font-size: 24px; margin-bottom: 4px; }}
    .meta {{ color: #86868b; font-size: 14px; margin-bottom: 24px; }}
    .artifact {{ background: #fff; border-radius: 12px; padding: 20px; margin-bottom: 16px; box-shadow: 0 1px 3px rgba(0,0,0,0.08); }}
    .artifact-header {{ display: flex; justify-content: space-between; align-items: center; margin-bottom: 16px; padding-bottom: 12px; border-bottom: 1px solid #e5e5e7; }}
    .node-name {{ font-weight: 600; font-size: 16px; }}
    .artifact-type {{ background: #e8e8ed; color: #6e6e73; padding: 2px 10px; border-radius: 12px; font-size: 12px; }}
    .field {{ margin-bottom: 14px; }}
    .field-name {{ font-weight: 600; font-size: 13px; color: #6e6e73; text-transform: uppercase; letter-spacing: 0.5px; margin-bottom: 4px; }}
    .field-value {{ font-size: 14px; line-height: 1.6; white-space: pre-wrap; word-break: break-word; }}
    .actions {{ background: #fff; border-radius: 12px; padding: 20px; margin-top: 24px; box-shadow: 0 1px 3px rgba(0,0,0,0.08); }}
    .action-row {{ display: flex; gap: 12px; margin-bottom: 16px; }}
    .btn {{ padding: 10px 24px; border: none; border-radius: 8px; font-size: 15px; font-weight: 500; cursor: pointer; transition: opacity .2s; }}
    .btn:hover {{ opacity: 0.85; }}
    .btn-approve {{ background: #34c759; color: #fff; }}
    .btn-reject {{ background: #ff9500; color: #fff; }}
    .btn-abandon {{ background: #ff3b30; color: #fff; }}
    .btn-score {{ background: #007aff; color: #fff; }}
    textarea {{ width: 100%; padding: 12px; border: 1px solid #d2d2d7; border-radius: 8px; font-size: 14px; font-family: inherit; resize: vertical; }}
    .score-row {{ display: flex; align-items: center; gap: 12px; margin-top: 16px; }}
    .score-row label {{ font-weight: 500; }}
    .score-row select {{ padding: 8px 12px; border: 1px solid #d2d2d7; border-radius: 8px; font-size: 14px; }}
    .result {{ margin-top: 16px; padding: 12px; border-radius: 8px; font-size: 14px; display: none; }}
    .result.ok {{ display: block; background: #d1f2d9; color: #1a7a2e; }}
    .result.err {{ display: block; background: #fdd; color: #c00; }}
    .status-badge {{ display: inline-block; padding: 6px 16px; border-radius: 12px; font-weight: 500; font-size: 14px; }}
    .status-pending_review {{ background: #fff3cd; color: #856404; }}
    .status-success {{ background: #d1f2d9; color: #1a7a2e; }}
    .status-closed {{ background: #e8e8ed; color: #6e6e73; }}
    .status-failed {{ background: #fdd; color: #c00; }}
    .status-running {{ background: #cce5ff; color: #004085; }}
</style>
</head>
<body>
<div class="container">
    <h1>{room_name}</h1>
    <div class="meta">Task: {task_id} &middot; Revision: {task.artifact_revision} &middot; State: {state}</div>

    {artifact_html}
    {actions_html}
</div>

<script>
async function submitReview(decision) {{
    const feedback = document.getElementById('feedback').value;
    if (decision === 'rejected' && !feedback.trim()) {{
        alert('Reject requires feedback');
        return;
    }}
    const res = await fetch('/api/review/submit', {{
        method: 'POST',
        headers: {{'Content-Type': 'application/json'}},
        body: JSON.stringify({{ task_id: '{task_id}', decision, feedback: feedback || null }})
    }});
    const data = await res.json();
    const el = document.getElementById('result');
    if (res.ok) {{
        el.className = 'result ok';
        el.textContent = data.message || 'Done: ' + data.new_state;
        el.style.display = 'block';
        if (decision === 'approved') {{
            document.getElementById('scoreRow').style.display = 'flex';
        }} else {{
            setTimeout(() => location.reload(), 1500);
        }}
    }} else {{
        el.className = 'result err';
        el.textContent = data.detail || 'Error';
        el.style.display = 'block';
    }}
}}

async function submitScore() {{
    const score = document.getElementById('score').value;
    const res = await fetch('/api/review/score', {{
        method: 'POST',
        headers: {{'Content-Type': 'application/json'}},
        body: JSON.stringify({{ task_id: '{task_id}', score: parseInt(score), comment: document.getElementById('feedback').value || null }})
    }});
    const data = await res.json();
    const el = document.getElementById('result');
    if (res.ok) {{
        el.className = 'result ok';
        el.textContent = 'Scored. Task closed.';
        el.style.display = 'block';
        setTimeout(() => location.reload(), 1500);
    }} else {{
        el.className = 'result err';
        el.textContent = data.detail || 'Error';
        el.style.display = 'block';
    }}
}}
</script>
</body>
</html>""")
