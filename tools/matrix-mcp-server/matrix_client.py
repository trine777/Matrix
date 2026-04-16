"""Thin HTTP client for Matrix Plugin API."""

import json
import subprocess
import asyncio
import logging

logger = logging.getLogger("matrix.client")


class MatrixClient:
    """Calls Matrix Plugin/Admin HTTP API via curl."""

    def __init__(self, base_url: str, admin_secret: str = ""):
        self.base_url = base_url.rstrip("/")
        self.admin_secret = admin_secret

    async def _post(self, path: str, body: dict, headers: dict | None = None) -> dict:
        url = f"{self.base_url}{path}"
        hdrs = ["-H", "Content-Type: application/json"]
        if headers:
            for k, v in headers.items():
                hdrs.extend(["-H", f"{k}: {v}"])

        proc = await asyncio.create_subprocess_exec(
            "curl", "-s", url, *hdrs, "-d", json.dumps(body),
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        stdout, _ = await asyncio.wait_for(proc.communicate(), timeout=30)
        raw = stdout.decode()
        if not raw.strip():
            return {"error": f"empty response from {path}"}
        try:
            return json.loads(raw)
        except json.JSONDecodeError:
            return {"error": raw[:200]}

    async def _get(self, path: str, headers: dict | None = None) -> dict:
        url = f"{self.base_url}{path}"
        hdrs = []
        if headers:
            for k, v in headers.items():
                hdrs.extend(["-H", f"{k}: {v}"])

        proc = await asyncio.create_subprocess_exec(
            "curl", "-s", url, *hdrs,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
        )
        stdout, _ = await asyncio.wait_for(proc.communicate(), timeout=30)
        try:
            return json.loads(stdout.decode())
        except json.JSONDecodeError:
            return {"error": stdout.decode()[:200]}

    # --- Plugin API ---

    async def request_plugin(self, room_def_id: str, agent_id: str, credentials: str) -> dict:
        return await self._post("/api/plugin/request-plugin", {
            "room_definition_id": room_def_id,
            "agent_id": agent_id,
            "credentials": credentials,
        })

    async def enter_room(self, room_def_id: str, task_id: str, agent_id: str,
                         enter_request_id: str, intent_hint: str = "") -> dict:
        return await self._post("/api/plugin/enter-room", {
            "room_definition_id": room_def_id,
            "task_id": task_id,
            "agent_id": agent_id,
            "enter_room_request_id": enter_request_id,
            "intent_hint": intent_hint,
        })

    async def submit_artifact(self, instance_id: str, node_id: str,
                              content: dict, submit_request_id: str) -> dict:
        return await self._post("/api/plugin/submit-artifact", {
            "instance_id": instance_id,
            "node_id": node_id,
            "artifact_type": "node_output",
            "content": content,
            "submit_request_id": submit_request_id,
        })

    async def finish_node(self, instance_id: str, finish_request_id: str,
                          execution_summary: dict) -> dict:
        return await self._post("/api/plugin/finish-node", {
            "instance_id": instance_id,
            "finish_request_id": finish_request_id,
            "execution_summary": execution_summary,
        })

    async def heartbeat(self, instance_id: str, seat_id: str, lease_generation: int) -> dict:
        return await self._post("/api/plugin/heartbeat", {
            "instance_id": instance_id,
            "seat_id": seat_id,
            "lease_generation": lease_generation,
        })

    # --- Admin API (for claim_task) ---

    async def list_tasks(self, status: str = "accepted", limit: int = 5) -> dict:
        return await self._get(
            f"/api/admin/tasks?status={status}&limit={limit}",
            headers={"Authorization": f"Bearer {self.admin_secret}"},
        )

    async def get_task(self, task_id: str) -> dict:
        return await self._get(
            f"/api/admin/tasks/{task_id}",
            headers={"Authorization": f"Bearer {self.admin_secret}"},
        )
