"""Matrix v1 Python Agent SDK.

Minimal client for agents to interact with the Matrix API.
Covers the Plugin API chain: request-plugin → enter-room → {get-contract → submit-artifact → finish-node}*
and the resume-instance recovery path.
"""

import hashlib
import json
import uuid
from typing import Any, Optional

import httpx


class MatrixError(Exception):
    def __init__(self, status: int, detail: str):
        self.status = status
        self.detail = detail
        super().__init__(f"HTTP {status}: {detail}")


class MatrixClient:
    """Synchronous Matrix API client for a single agent."""

    def __init__(self, base_url: str, agent_id: str, room_definition_id: str):
        self.base_url = base_url.rstrip("/")
        self.agent_id = agent_id
        self.room_definition_id = room_definition_id
        self._http = httpx.Client(base_url=self.base_url, timeout=30)
        self._verified = False
        self._instance_id: Optional[str] = None
        self._seat_id: Optional[str] = None
        self._lease_generation: Optional[int] = None
        self._contract: Optional[dict] = None

    def close(self):
        self._http.close()

    def __enter__(self):
        return self

    def __exit__(self, *args):
        self.close()

    # ── Plugin API ────────────────────────────────────────────────────────────

    def request_plugin(self, credentials: str = "") -> dict:
        resp = self._post("/api/plugin/request-plugin", {
            "room_definition_id": self.room_definition_id,
            "agent_id": self.agent_id,
            "credentials": credentials,
        })
        self._verified = resp.get("verified", False)
        return resp

    def enter_room(self, task_id: str, *, intent_hint: str = "", path_hint: str = "") -> dict:
        body: dict[str, Any] = {
            "room_definition_id": self.room_definition_id,
            "task_id": task_id,
            "agent_id": self.agent_id,
            "enter_room_request_id": _idempotency_key(),
        }
        if intent_hint:
            body["intent_hint"] = intent_hint
        if path_hint:
            body["path_hint"] = path_hint
        resp = self._post("/api/plugin/enter-room", body)
        self._instance_id = resp.get("instance_id")
        self._seat_id = resp.get("seat_id")
        self._lease_generation = resp.get("lease_generation", 0)
        self._contract = resp.get("contract")
        return resp

    def get_contract(self) -> dict:
        if not self._instance_id:
            raise MatrixError(0, "no active instance; call enter_room first")
        resp = self._get(f"/api/plugin/contract/{self._instance_id}")
        self._contract = resp
        return resp

    def submit_artifact(self, node_id: str, content: dict, artifact_type: str = "content") -> dict:
        if not self._instance_id:
            raise MatrixError(0, "no active instance")
        return self._post("/api/plugin/submit-artifact", {
            "instance_id": self._instance_id,
            "node_id": node_id,
            "artifact_type": artifact_type,
            "content": content,
            "submit_request_id": _idempotency_key(),
        })

    def finish_node(self) -> dict:
        if not self._instance_id:
            raise MatrixError(0, "no active instance")
        resp = self._post("/api/plugin/finish-node", {
            "instance_id": self._instance_id,
            "finish_request_id": _idempotency_key(),
        })
        if resp.get("next_contract"):
            self._contract = resp["next_contract"]
        return resp

    def heartbeat(self) -> dict:
        if not self._instance_id or not self._seat_id:
            raise MatrixError(0, "no active seat")
        return self._post("/api/plugin/heartbeat", {
            "instance_id": self._instance_id,
            "seat_id": self._seat_id,
            "lease_generation": self._lease_generation or 0,
        })

    def resume_instance(self, instance_id: str) -> dict:
        resp = self._post("/api/plugin/resume-instance", {
            "instance_id": instance_id,
            "agent_id": self.agent_id,
            "resume_request_id": _idempotency_key(),
        })
        self._instance_id = resp.get("instance_id")
        self._seat_id = resp.get("seat_id")
        self._lease_generation = resp.get("lease_generation")
        self._contract = resp.get("contract")
        return resp

    # ── Convenience ───────────────────────────────────────────────────────────

    @property
    def instance_id(self) -> Optional[str]:
        return self._instance_id

    @property
    def contract(self) -> Optional[dict]:
        return self._contract

    @property
    def current_node(self) -> Optional[str]:
        if self._contract:
            return self._contract.get("current_node", {}).get("node_id")
        return None

    # ── HTTP helpers ──────────────────────────────────────────────────────────

    def _post(self, path: str, body: dict) -> dict:
        r = self._http.post(path, json=body)
        return _handle(r)

    def _get(self, path: str) -> dict:
        r = self._http.get(path)
        return _handle(r)


def _handle(r: httpx.Response) -> dict:
    if r.status_code >= 400:
        try:
            detail = r.json().get("detail", r.text)
        except Exception:
            detail = r.text
        raise MatrixError(r.status_code, detail)
    return r.json()


def _idempotency_key() -> str:
    return str(uuid.uuid4())
