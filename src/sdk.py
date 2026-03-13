"""Matrix SDK — OpenClaw client for interacting with the Matrix system."""

import httpx
from typing import Any, Optional


class MatrixSDK:
    """Client SDK for OpenClaw agents to interact with Matrix via Plugin API."""

    def __init__(self, base_url: str = "http://localhost:8000"):
        self.base_url = base_url
        self.client = httpx.Client(base_url=base_url, timeout=30.0)
        self.plugin_id: Optional[str] = None
        self.room_id: Optional[str] = None
        self.seat_id: Optional[str] = None
        self.task_id: Optional[str] = None
        self.task_contract: Optional[dict] = None

    # ── Admin (for setup only) ────────────────────────────────────

    def setup_demo(self) -> dict:
        r = self.client.post("/api/admin/setup-demo")
        r.raise_for_status()
        return r.json()

    # ── Key phase ─────────────────────────────────────────────────

    def request_plugin(self, room_id: str, credentials: str) -> dict:
        r = self.client.post("/api/plugin/request-plugin", json={
            "room_id": room_id, "credentials": credentials,
        })
        r.raise_for_status()
        data = r.json()
        if not data.get("rejected"):
            self.plugin_id = data["plugin_id"]
            self.room_id = data["room_id"]
        return data

    def enter_room(self, room_id: str, agent_id: Optional[str] = None) -> dict:
        r = self.client.post("/api/plugin/enter-room", json={
            "room_id": room_id, "agent_id": agent_id,
        })
        r.raise_for_status()
        data = r.json()
        self.room_id = data["room_id"]
        self.seat_id = data["seat_id"]
        self.task_contract = data["task_contract"]
        self.task_id = self.task_contract["task_id"]
        return data

    # ── Execution phase ───────────────────────────────────────────

    def get_task_contract(self, task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        r = self.client.get(f"/api/plugin/task-contract/{tid}")
        r.raise_for_status()
        data = r.json()
        self.task_contract = data
        return data

    def get_input_ref(self, ref_id: str, task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        r = self.client.post("/api/plugin/input-ref", json={
            "task_id": tid, "ref_id": ref_id,
        })
        r.raise_for_status()
        return r.json()

    def request_script_run(self, script_id: str, params: dict = None) -> dict:
        r = self.client.post("/api/plugin/request-script-run", json={
            "script_id": script_id, "params": params or {},
        })
        r.raise_for_status()
        return r.json()

    def submit_artifact(self, node_id: str, artifact_type: str, content: Any,
                        metadata: dict = None,
                        task_id: Optional[str] = None) -> dict:
        body: dict[str, Any] = {
            "node_id": node_id, "artifact_type": artifact_type,
            "content": content, "metadata": metadata or {},
        }
        tid = task_id or self.task_id
        if tid:
            body["task_id"] = tid
        r = self.client.post("/api/plugin/submit-artifact", json=body)
        r.raise_for_status()
        return r.json()

    def submit_logs(self, node_id: str, entries: list[dict]) -> dict:
        r = self.client.post("/api/plugin/submit-logs", json={
            "node_id": node_id, "entries": entries,
        })
        r.raise_for_status()
        return r.json()

    def finish_node(self, task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        r = self.client.post("/api/plugin/finish-node", json={"task_id": tid})
        r.raise_for_status()
        data = r.json()
        if data.get("next_task_contract"):
            self.task_contract = data["next_task_contract"]
        return data

    # ── Review (for reviewer role) ────────────────────────────────

    def get_review_status(self, task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        r = self.client.get(f"/api/review/status/{tid}")
        r.raise_for_status()
        return r.json()

    def submit_review(self, decision: str, feedback: str = None,
                      selected_artifact_id: str = None,
                      task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        body = {"task_id": tid, "decision": decision}
        if feedback:
            body["feedback"] = feedback
        if selected_artifact_id:
            body["selected_artifact_id"] = selected_artifact_id
        r = self.client.post("/api/review/submit", json=body)
        r.raise_for_status()
        return r.json()

    def submit_score(self, score: int, comment: str = None,
                     task_id: Optional[str] = None) -> dict:
        tid = task_id or self.task_id
        body = {"task_id": tid, "score": score}
        if comment:
            body["comment"] = comment
        r = self.client.post("/api/review/score", json=body)
        r.raise_for_status()
        return r.json()

    # ── Communication ─────────────────────────────────────────────

    def list_threads(self, type: str = None, status: str = None) -> dict:
        params = {"room_id": self.room_id}
        if type:
            params["type"] = type
        if status:
            params["status"] = status
        r = self.client.get("/api/plugin/threads", params=params)
        r.raise_for_status()
        return r.json()

    def post_thread(self, type: str, title: str, content: str = "",
                    node_id: str = None) -> dict:
        body = {"type": type, "title": title, "content": content}
        if node_id:
            body["node_id"] = node_id
        r = self.client.post("/api/plugin/threads",
                             params={"room_id": self.room_id}, json=body)
        r.raise_for_status()
        return r.json()

    def close(self):
        self.client.close()
