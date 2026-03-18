"""Task execution worker.

Uses the Matrix Plugin API chain to execute assigned tasks:
  request-plugin → enter-room → [get-contract → execute → submit-artifact → finish-node]* → done
"""

import logging
import time
from typing import Any, Callable

import httpx

log = logging.getLogger(__name__)


class TaskWorker:
    """Executes a single Matrix task through the Plugin API chain."""

    def __init__(
        self,
        base_url: str,
        agent_id: str,
        room_definition_id: str,
        executor: Callable[[dict], dict] | None = None,
    ):
        self.base_url = base_url.rstrip("/")
        self.agent_id = agent_id
        self.room_definition_id = room_definition_id
        self._executor = executor or _default_executor
        self._http = httpx.Client(base_url=self.base_url, timeout=60)
        self._instance_id: str | None = None
        self._seat_id: str | None = None
        self._lease_generation: int = 0

    def close(self):
        self._http.close()

    def run_task(self, task_id: str, credentials: str = "") -> dict:
        """Execute a complete task lifecycle. Returns final result."""
        log.info("[%s] Starting task %s in room %s",
                 self.agent_id, task_id, self.room_definition_id)

        # Step 1: request-plugin (auth)
        plugin_resp = self._post("/api/plugin/request-plugin", {
            "room_definition_id": self.room_definition_id,
            "agent_id": self.agent_id,
            "credentials": credentials,
        })
        log.info("[%s] Plugin verified: %s", self.agent_id, plugin_resp.get("verified"))

        # Step 2: enter-room (get seat + first contract)
        enter_resp = self._post("/api/plugin/enter-room", {
            "room_definition_id": self.room_definition_id,
            "task_id": task_id,
            "agent_id": self.agent_id,
            "enter_room_request_id": _uuid(),
        })
        self._instance_id = enter_resp.get("instance_id")
        self._seat_id = enter_resp.get("seat_id")
        self._lease_generation = enter_resp.get("lease_generation", 0)
        contract = enter_resp.get("contract", {})

        log.info("[%s] Entered room, instance=%s, seat=%s",
                 self.agent_id, self._instance_id, self._seat_id)

        # Step 3: Node execution loop
        result = {"task_id": task_id, "nodes_completed": 0}
        while True:
            node = contract.get("current_node", {})
            node_id = node.get("node_id", "unknown")
            log.info("[%s] Executing node: %s", self.agent_id, node_id)

            # Execute the actual work
            artifact = self._executor(contract)

            # Submit artifact
            self._post("/api/plugin/submit-artifact", {
                "instance_id": self._instance_id,
                "node_id": node_id,
                "artifact_type": node.get("output", {}).get("artifact_type", "content"),
                "content": artifact,
                "submit_request_id": _uuid(),
            })
            log.info("[%s] Artifact submitted for node %s", self.agent_id, node_id)

            # Finish node
            finish_resp = self._post("/api/plugin/finish-node", {
                "instance_id": self._instance_id,
                "finish_request_id": _uuid(),
            })
            result["nodes_completed"] += 1

            # Check if there's a next node
            next_contract = finish_resp.get("next_contract")
            if next_contract:
                contract = next_contract
                log.info("[%s] Advancing to next node", self.agent_id)
                continue

            # Task complete or pending review
            status = finish_resp.get("task_status", "")
            log.info("[%s] Task finished with status: %s", self.agent_id, status)
            result["final_status"] = status
            break

        return result

    def heartbeat(self):
        """Send heartbeat to keep seat alive."""
        if not self._instance_id or not self._seat_id:
            return
        try:
            self._post("/api/plugin/heartbeat", {
                "instance_id": self._instance_id,
                "seat_id": self._seat_id,
                "lease_generation": self._lease_generation,
            })
        except Exception as e:
            log.warning("[%s] Heartbeat failed: %s", self.agent_id, e)

    def _post(self, path: str, body: dict) -> dict:
        r = self._http.post(path, json=body)
        if r.status_code >= 400:
            detail = r.text
            try:
                detail = r.json().get("detail", detail)
            except Exception:
                pass
            raise RuntimeError(f"HTTP {r.status_code}: {detail}")
        return r.json()


def _default_executor(contract: dict) -> dict:
    """Default executor: returns a placeholder artifact.
    Override with actual LLM call, script execution, etc.
    """
    node = contract.get("current_node", {})
    skills = contract.get("skills", {})
    main_skill = skills.get("main", {})
    return {
        "node_id": node.get("node_id"),
        "executor": "default",
        "skill_used": main_skill.get("name", "none"),
        "output": f"[placeholder] Executed {node.get('name', 'unknown node')}",
    }


def _uuid() -> str:
    import uuid
    return str(uuid.uuid4())
