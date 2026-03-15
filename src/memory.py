"""Room memory hook v2.1 — task closure experience accumulation.

v2.1 changes:
  - No RoomRun parameter (Task is independent runtime object)
  - artifact_version → artifact_revision
  - Memory config is optional, not embedded in RoomSpec
"""

import logging
from datetime import datetime
from typing import Any, Optional

logger = logging.getLogger("matrix.memory")


def build_retrospective(spec, task, artifacts: list, review) -> dict:
    """Build retrospective record from task execution."""
    artifact_summary = []
    for a in artifacts:
        content_preview = ""
        if isinstance(a.content, dict):
            content_preview = ", ".join(f"{k}: {len(str(v))}chars" for k, v in a.content.items())
        elif isinstance(a.content, str):
            content_preview = f"{len(a.content)}chars"
        artifact_summary.append({
            "node_id": a.node_id,
            "type": a.artifact_type,
            "version": a.version,
            "preview": content_preview,
        })

    score = review.score if review else None
    feedback = ""
    if review and review.rounds:
        feedback = "; ".join(
            r.feedback for r in review.rounds if r.feedback
        )

    return {
        "task_id": task.task_id,
        "room_id": spec.room_id,
        "workflow_id": task.workflow_id,
        "agent_id": task.assigned_agent_id,
        "artifact_revision": task.artifact_revision,
        "retry_total": task.retry_count,
        "score": score,
        "feedback": feedback,
        "artifacts": artifact_summary,
        "timestamp": datetime.utcnow().isoformat(),
    }


async def on_task_closed(spec, task, store) -> Optional[dict]:
    """Memory hook when task closes.

    Args:
        spec: RoomSpec (static definition)
        task: Task
        store: Store
    """
    task_artifacts = [
        a for a in store.artifacts.values()
        if a.task_id == task.task_id
    ]
    review = store.human_reviews.get(task.task_id)

    retro = build_retrospective(spec, task, task_artifacts, review)

    logger.info("retrospective recorded: room=%s task=%s score=%s",
                spec.room_id, task.task_id, retro.get("score"))

    return retro
