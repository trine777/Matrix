from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any, Optional, Protocol, runtime_checkable

import httpx


class MatrixProtocolError(RuntimeError):
    pass


class MatrixAuthRejected(MatrixProtocolError):
    pass


@dataclass(slots=True)
class StartTaskResult:
    room_id: str
    seat_id: str
    task_id: str
    task_contract: dict[str, Any]
    node_list: list[dict[str, Any]] = field(default_factory=list)


@dataclass(slots=True)
class InputRefResult:
    ref_id: str
    ref_type: str
    content: Any


@dataclass(slots=True)
class ArtifactReceipt:
    artifact_id: str
    version: int


@dataclass(slots=True)
class FinishNodeResult:
    rule_check_passed: bool
    retry_count: int
    max_retries: int
    failure_reason: Optional[str] = None
    next_task_contract: Optional[dict[str, Any]] = None
    pending_human_review: bool = False

    @property
    def should_retry(self) -> bool:
        return not self.rule_check_passed and self.retry_count <= self.max_retries

    @property
    def is_complete(self) -> bool:
        return self.pending_human_review or self.next_task_contract is None


@runtime_checkable
class TaskProtocol(Protocol):
    def start_task(
        self,
        room_id: str,
        credentials: str,
        agent_id: Optional[str] = None,
        task_id: Optional[str] = None,
    ) -> StartTaskResult: ...

    def get_task_contract(self, task_id: str) -> dict[str, Any]: ...

    def get_input_ref(self, task_id: str, ref_id: str) -> InputRefResult: ...

    def get_upstream_artifacts(self, task_id: str) -> list[dict[str, Any]]: ...

    def submit_artifact(
        self,
        task_id: str,
        node_id: str,
        artifact_type: str,
        content: Any,
        metadata: Optional[dict[str, Any]] = None,
    ) -> ArtifactReceipt: ...

    def submit_logs(self, node_id: str, entries: list[dict[str, Any]]) -> dict[str, Any]: ...

    def finish_node(self, task_id: str) -> FinishNodeResult: ...

    def heartbeat(self, seat_id: str) -> dict[str, Any]: ...

    def release(self, seat_id: str, reason: str = "") -> dict[str, Any]: ...


class HttpTaskProtocol:
    def __init__(self, base_url: str = "http://localhost:8000", timeout: float = 30.0):
        self.base_url = base_url.rstrip("/")
        self.client = httpx.Client(base_url=self.base_url, timeout=timeout)

    def start_task(
        self,
        room_id: str,
        credentials: str,
        agent_id: Optional[str] = None,
        task_id: Optional[str] = None,
    ) -> StartTaskResult:
        req_body: dict[str, Any] = {"room_id": room_id, "credentials": credentials}
        if agent_id:
            req_body["agent_id"] = agent_id

        auth = self._post("/api/plugin/request-plugin", req_body)
        if auth.get("rejected"):
            raise MatrixAuthRejected(auth.get("reason", "request-plugin rejected"))

        enter_body: dict[str, Any] = {"room_id": room_id}
        if agent_id:
            enter_body["agent_id"] = agent_id
        if task_id:
            enter_body["task_id"] = task_id

        data = self._post("/api/plugin/enter-room", enter_body)
        contract = data["task_contract"]
        return StartTaskResult(
            room_id=data["room_id"],
            seat_id=data["seat_id"],
            task_id=contract["task_id"],
            task_contract=contract,
            node_list=data.get("node_list", []),
        )

    def get_task_contract(self, task_id: str) -> dict[str, Any]:
        return self._get(f"/api/plugin/task-contract/{task_id}")

    def get_input_ref(self, task_id: str, ref_id: str) -> InputRefResult:
        data = self._post("/api/plugin/input-ref", {"task_id": task_id, "ref_id": ref_id})
        return InputRefResult(
            ref_id=data["ref_id"],
            ref_type=data["ref_type"],
            content=data.get("content"),
        )

    def get_upstream_artifacts(self, task_id: str) -> list[dict[str, Any]]:
        data = self._get(f"/api/plugin/upstream-artifacts/{task_id}")
        if isinstance(data, dict) and "artifacts" in data:
            return data["artifacts"]
        if isinstance(data, list):
            return data
        raise MatrixProtocolError("Unexpected upstream-artifacts response shape")

    def submit_artifact(
        self,
        task_id: str,
        node_id: str,
        artifact_type: str,
        content: Any,
        metadata: Optional[dict[str, Any]] = None,
    ) -> ArtifactReceipt:
        data = self._post(
            "/api/plugin/submit-artifact",
            {
                "task_id": task_id,
                "node_id": node_id,
                "artifact_type": artifact_type,
                "content": content,
                "metadata": metadata or {},
            },
        )
        return ArtifactReceipt(artifact_id=data["artifact_id"], version=data["version"])

    def submit_logs(self, node_id: str, entries: list[dict[str, Any]]) -> dict[str, Any]:
        return self._post("/api/plugin/submit-logs", {"node_id": node_id, "entries": entries})

    def finish_node(self, task_id: str) -> FinishNodeResult:
        data = self._post("/api/plugin/finish-node", {"task_id": task_id})
        return FinishNodeResult(
            rule_check_passed=data["rule_check_passed"],
            retry_count=data["retry_count"],
            max_retries=data["max_retries"],
            failure_reason=data.get("failure_reason"),
            next_task_contract=data.get("next_task_contract"),
            pending_human_review=data.get("pending_human_review", False),
        )

    def heartbeat(self, seat_id: str) -> dict[str, Any]:
        return self._post("/api/plugin/heartbeat-seat", {"seat_id": seat_id})

    def release(self, seat_id: str, reason: str = "") -> dict[str, Any]:
        return self._post("/api/plugin/release-seat", {"seat_id": seat_id, "reason": reason})

    def close(self) -> None:
        self.client.close()

    def _get(self, path: str) -> Any:
        response = self.client.get(path)
        return self._decode(response)

    def _post(self, path: str, payload: dict[str, Any]) -> Any:
        response = self.client.post(path, json=payload)
        return self._decode(response)

    def _decode(self, response: httpx.Response) -> Any:
        if response.is_error:
            detail: str
            try:
                body = response.json()
                detail = body.get("detail") or str(body)
            except Exception:
                detail = response.text
            raise MatrixProtocolError(f"{response.status_code} {response.request.method} {response.request.url.path}: {detail}")
        return response.json()
