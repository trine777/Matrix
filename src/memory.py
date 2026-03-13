"""Room memory hook — 任务关闭时积累经验，可对接外部记忆系统。

插口设计：
  1. 本地回顾：始终写入 room.context.retrospectives
  2. 外部记忆：如果 room.memory.enabled，发送到 MCP 记忆系统
  3. 调用点：review.py submit_score → task closed

后续接入记忆系统时，只需：
  - 设置 room.memory.endpoint = "http://localhost:8183"
  - 设置 room.memory.partition = "matrix"
  - 设置 room.memory.enabled = True
"""

import logging
from datetime import datetime
from typing import Any, Optional

logger = logging.getLogger("matrix.memory")


def build_retrospective(spec, run, task, artifacts: list, review) -> dict:
    """从任务执行中构建回顾记录。"""
    # 收集本轮产出摘要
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
        "run_id": run.run_id if run else None,
        "workflow_id": task.workflow_id,
        "agent_id": task.assigned_agent_id,
        "artifact_version": task.artifact_version,
        "retry_total": task.retry_count,
        "score": score,
        "feedback": feedback,
        "artifacts": artifact_summary,
        "timestamp": datetime.utcnow().isoformat(),
    }


async def on_task_closed(spec, run, task, store) -> Optional[dict]:
    """任务关闭时的 memory hook。

    Args:
        spec: RoomSpec (static definition)
        run: RoomRun (current execution instance, may be None)
        task: Task
        store: Store
    """
    # 收集本任务的产出
    task_artifacts = [
        a for a in store.artifacts.values()
        if a.task_id == task.task_id
    ]
    review = store.human_reviews.get(task.task_id)

    # 构建回顾
    retro = build_retrospective(spec, run, task, task_artifacts, review)

    # 1. 写入 RoomRun（每个 run 有自己的 retrospective）
    import json
    if run:
        run.retrospective = json.dumps(retro, ensure_ascii=False)
    logger.info("retrospective recorded: room=%s run=%s score=%s",
                spec.room_id, run.run_id if run else "?", retro.get("score"))

    # 2. 外部记忆系统（插口，enabled 时执行）
    if spec.memory.enabled and spec.memory.endpoint:
        await _send_to_memory(spec, retro)

    return retro


async def _send_to_memory(spec, retro: dict):
    """发送回顾到外部 MCP 记忆系统。"""
    import json
    try:
        import httpx
    except ImportError:
        logger.warning("httpx not installed, skip memory sync")
        return

    endpoint = spec.memory.endpoint.rstrip("/")
    content = (
        f"Room {spec.name} (run {retro.get('run_id', '?')}): "
        f"agent={retro['agent_id']}, score={retro['score']}, "
        f"artifacts={len(retro['artifacts'])}, "
        f"feedback={retro['feedback'] or 'none'}"
    )
    tags = ["room-retrospective", spec.room_id, retro["task_id"]]
    if spec.memory.partition:
        tags.append(f"partition:{spec.memory.partition}")

    payload = {
        "jsonrpc": "2.0",
        "method": "tools/call",
        "id": 1,
        "params": {
            "name": "memory_store",
            "arguments": {
                "content": json.dumps(retro, ensure_ascii=False),
                "summary": content,
                "tags": tags,
                "sector": "episodic",
                "auto_sector": False,
                "async_store": True,
            },
        },
    }

    try:
        async with httpx.AsyncClient(timeout=5.0) as client:
            resp = await client.post(f"{endpoint}/call", json=payload)
            if resp.status_code == 200:
                logger.info("memory synced: room=%s → %s", room.room_id, endpoint)
            else:
                logger.warning("memory sync failed: %d %s", resp.status_code, resp.text[:200])
    except Exception as e:
        logger.warning("memory sync error: %s", e)
