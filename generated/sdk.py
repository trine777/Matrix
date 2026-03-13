"""
Matrix SDK — httpx-based client for the Matrix API.
Generated from v2_artifacts.json.
"""
from __future__ import annotations

from typing import Any, Optional

import httpx


class MatrixSDK:
    """
    SDK client that tracks plugin_id, room_id, seat_id, task_id, task_contract.
    All methods correspond to the Matrix API endpoints.
    """

    def __init__(self, base_url: str = "http://127.0.0.1:8001") -> None:
        self.base_url = base_url.rstrip("/")
        self.client = httpx.Client(base_url=self.base_url, timeout=30.0)

        # Tracked state
        self.plugin_id: Optional[str] = None
        self.room_id: Optional[str] = None
        self.seat_id: Optional[str] = None
        self.task_id: Optional[str] = None
        self.task_contract: Optional[dict] = None

    # ── Admin endpoints ──────────────────────────────────────────────────

    def setup_demo(self) -> dict:
        resp = self.client.post("/api/admin/setup-demo")
        resp.raise_for_status()
        data = resp.json()
        self.room_id = data.get("room_id")
        self.plugin_id = data.get("plugin_id")
        self.seat_id = data.get("seat_id")
        self.task_id = data.get("task_id")
        return data

    def register_skill(self, name: str, skill_type: str = "execution", **kwargs: Any) -> dict:
        payload = {"name": name, "skill_type": skill_type, **kwargs}
        resp = self.client.post("/api/admin/register-skill", json=payload)
        resp.raise_for_status()
        return resp.json()

    def create_node_template(self, **kwargs: Any) -> dict:
        resp = self.client.post("/api/admin/create-node-template", json=kwargs)
        resp.raise_for_status()
        return resp.json()

    def create_workflow(self, **kwargs: Any) -> dict:
        resp = self.client.post("/api/admin/create-workflow", json=kwargs)
        resp.raise_for_status()
        return resp.json()

    def create_room(self, **kwargs: Any) -> dict:
        resp = self.client.post("/api/admin/create-room", json=kwargs)
        resp.raise_for_status()
        data = resp.json()
        self.room_id = data.get("room_id")
        self.plugin_id = data.get("plugin_id")
        self.seat_id = data.get("seat_id")
        return data

    def create_task(self, **kwargs: Any) -> dict:
        resp = self.client.post("/api/admin/create-task", json=kwargs)
        resp.raise_for_status()
        data = resp.json()
        self.task_id = data.get("task_id")
        return data

    # ── Plugin endpoints ─────────────────────────────────────────────────

    def request_plugin(
        self,
        room_id: Optional[str] = None,
        credentials: str = "",
        agent_id: str = "",
    ) -> dict:
        rid = room_id or self.room_id
        resp = self.client.post(
            "/api/plugin/request-plugin",
            json={"room_id": rid, "credentials": credentials, "agent_id": agent_id},
        )
        resp.raise_for_status()
        data = resp.json()
        if not data.get("rejected"):
            self.plugin_id = data.get("plugin_id")
            self.seat_id = data.get("seat_id")
        return data

    def enter_room(
        self,
        plugin_id: Optional[str] = None,
        room_id: Optional[str] = None,
    ) -> dict:
        pid = plugin_id or self.plugin_id
        rid = room_id or self.room_id
        resp = self.client.post(
            "/api/plugin/enter-room",
            json={"plugin_id": pid, "room_id": rid},
        )
        resp.raise_for_status()
        data = resp.json()
        self.task_id = data.get("task_id")
        self.task_contract = data.get("task_contract")
        return data

    def get_task_contract(self, task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        resp = self.client.get(f"/api/plugin/task-contract/{tid}")
        resp.raise_for_status()
        data = resp.json()
        self.task_contract = data.get("task_contract")
        return data

    def get_input_ref(
        self,
        ref_id: str,
        task_id: Optional[str] = None,
        step_id: Optional[str] = None,
    ) -> dict:
        tid = task_id or self.task_id
        resp = self.client.post(
            "/api/plugin/input-ref",
            json={"ref_id": ref_id, "task_id": tid, "step_id": step_id},
        )
        resp.raise_for_status()
        return resp.json()

    def request_script_run(
        self,
        script_id: str,
        node_id: str = "",
        task_id: Optional[str] = None,
        params: Optional[dict] = None,
    ) -> dict:
        tid = task_id or self.task_id
        resp = self.client.post(
            "/api/plugin/request-script-run",
            json={
                "task_id": tid,
                "node_id": node_id,
                "script_id": script_id,
                "params": params or {},
            },
        )
        resp.raise_for_status()
        return resp.json()

    def submit_artifact(
        self,
        node_id: str,
        artifact_type: str,
        content: Any = None,
        task_id: Optional[str] = None,
        created_by: str = "",
    ) -> dict:
        tid = task_id or self.task_id
        resp = self.client.post(
            "/api/plugin/submit-artifact",
            json={
                "task_id": tid,
                "node_id": node_id,
                "artifact_type": artifact_type,
                "content": content,
                "created_by": created_by,
            },
        )
        resp.raise_for_status()
        return resp.json()

    def submit_logs(
        self,
        entries: list[dict],
        task_id: Optional[str] = None,
    ) -> dict:
        tid = task_id or self.task_id
        resp = self.client.post(
            "/api/plugin/submit-logs",
            json={"task_id": tid, "entries": entries},
        )
        resp.raise_for_status()
        return resp.json()

    def finish_node(
        self,
        node_id: str,
        task_id: Optional[str] = None,
    ) -> dict:
        tid = task_id or self.task_id
        resp = self.client.post(
            "/api/plugin/finish-node",
            json={"task_id": tid, "node_id": node_id},
        )
        resp.raise_for_status()
        data = resp.json()
        return data

    # ── Thread endpoints ─────────────────────────────────────────────────

    def list_threads(
        self,
        room_id: Optional[str] = None,
        thread_type: Optional[str] = None,
        status: Optional[str] = None,
    ) -> dict:
        rid = room_id or self.room_id
        params: dict[str, str] = {"room_id": rid}
        if thread_type:
            params["thread_type"] = thread_type
        if status:
            params["status"] = status
        resp = self.client.get("/api/plugin/threads", params=params)
        resp.raise_for_status()
        return resp.json()

    def post_thread(
        self,
        title: str = "",
        body: str = "",
        thread_type: str = "general",
        room_id: Optional[str] = None,
        created_by: str = "",
    ) -> dict:
        rid = room_id or self.room_id
        resp = self.client.post(
            "/api/plugin/threads",
            json={
                "room_id": rid,
                "thread_type": thread_type,
                "title": title,
                "body": body,
                "created_by": created_by,
            },
        )
        resp.raise_for_status()
        return resp.json()

    def reply_thread(
        self,
        thread_id: str,
        content: str,
        sender: str = "",
        room_id: Optional[str] = None,
    ) -> dict:
        rid = room_id or self.room_id
        resp = self.client.post(
            f"/api/plugin/threads/{thread_id}/reply",
            json={"sender": sender, "content": content},
            params={"room_id": rid},
        )
        resp.raise_for_status()
        return resp.json()

    def resolve_thread(
        self,
        thread_id: str,
        room_id: Optional[str] = None,
    ) -> dict:
        rid = room_id or self.room_id
        resp = self.client.post(
            f"/api/plugin/threads/{thread_id}/resolve",
            params={"room_id": rid},
        )
        resp.raise_for_status()
        return resp.json()

    def list_human_messages(self, room_id: Optional[str] = None) -> dict:
        rid = room_id or self.room_id
        resp = self.client.get(
            "/api/plugin/human-messages",
            params={"room_id": rid},
        )
        resp.raise_for_status()
        return resp.json()

    def reply_human_message(
        self,
        message_id: str,
        content: str,
        sender: str = "",
        room_id: Optional[str] = None,
    ) -> dict:
        rid = room_id or self.room_id
        resp = self.client.post(
            f"/api/plugin/human-messages/{message_id}/reply",
            json={"sender": sender, "content": content},
            params={"room_id": rid},
        )
        resp.raise_for_status()
        return resp.json()

    # ── Review endpoints ─────────────────────────────────────────────────

    def get_review_status(self, task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        resp = self.client.get(f"/api/review/status/{tid}")
        resp.raise_for_status()
        return resp.json()

    def submit_review(
        self,
        decision: str,
        task_id: Optional[str] = None,
        reviewer_id: str = "",
        feedback: str = "",
        selected_artifact_id: Optional[str] = None,
        rejection_feedback: Optional[dict] = None,
    ) -> dict:
        tid = task_id or self.task_id
        payload: dict[str, Any] = {
            "task_id": tid,
            "reviewer_id": reviewer_id,
            "decision": decision,
            "feedback": feedback,
        }
        if selected_artifact_id:
            payload["selected_artifact_id"] = selected_artifact_id
        if rejection_feedback:
            payload["rejection_feedback"] = rejection_feedback
        resp = self.client.post("/api/review/submit", json=payload)
        resp.raise_for_status()
        return resp.json()

    def submit_score(
        self,
        score: int,
        task_id: Optional[str] = None,
        reviewer_id: str = "",
        comment: str = "",
    ) -> dict:
        tid = task_id or self.task_id
        resp = self.client.post(
            "/api/review/score",
            json={
                "task_id": tid,
                "reviewer_id": reviewer_id,
                "score": score,
                "comment": comment,
            },
        )
        resp.raise_for_status()
        return resp.json()

    # ── Lifecycle ────────────────────────────────────────────────────────

    def close(self) -> None:
        self.client.close()

    def __enter__(self) -> "MatrixSDK":
        return self

    def __exit__(self, *args: Any) -> None:
        self.close()
