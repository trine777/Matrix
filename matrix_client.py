"""Matrix Client — single-file SDK for remote agents.

Copy this one file to any machine on the LAN. Only dependency: httpx.
For nail deployment, also needs: pyyaml + src/nail_compiler.py in PYTHONPATH.

    pip install httpx

Usage:
    from matrix_client import MatrixClient

    m = MatrixClient("http://192.168.31.206:8000")

    # Deploy from nail (organ directory)
    info = m.deploy_nail("/path/to/seo_article_writer")
    result = m.run(info["room_id"], info["password"], my_worker)
    m.approve(result["task_id"])

    # Or deploy manually
    info = m.deploy("My Room", "pass", [
        {"name": "Step1", "artifact_type": "draft", "required_fields": ["title", "body"], "input_source": "external"},
        {"name": "Step2", "artifact_type": "report", "required_fields": ["summary"]},
    ])
    result = m.run(info["room_id"], info["password"], my_worker)
    m.approve(result["task_id"])
"""

import httpx
from typing import Any, Callable, Optional


class MatrixClient:
    """All-in-one Matrix client: Admin + Agent + Reviewer."""

    def __init__(self, base_url: str = "http://localhost:8000"):
        self.base = base_url
        self.c = httpx.Client(base_url=base_url, timeout=60.0)

    # ── Discovery ────────────────────────────────────────────────

    def info(self) -> dict:
        """Server info and available endpoints."""
        return self.c.get("/").json()

    def docs_url(self) -> str:
        """OpenAPI docs URL — open in browser."""
        return f"{self.base}/docs"

    # ── Admin: Setup ─────────────────────────────────────────────

    def setup_demo(self) -> dict:
        """Quick start: 3-node demo workflow. Returns room_id, task_id, password."""
        r = self.c.post("/api/admin/setup-demo")
        r.raise_for_status()
        return r.json()

    def deploy(self, room_name: str, password: str,
               nodes: list[dict],
               agent_id: str = "agent",
               reviewer_id: str = "reviewer",
               workflow_type: str = "engineering",
               external_input: Any = None) -> dict:
        """Deploy a custom workflow.

        nodes: list of dicts, each with:
            name: str
            artifact_type: str
            required_fields: list[str]
            input_source: "external" (first node) or "upstream" (default)
            description: str (optional)
            skill_name: str (optional)

        Returns: {room_id, task_id, workflow_id, password}
        """
        c = self.c

        # Register skills
        skill_ids = []
        for node in nodes:
            r = c.post("/api/admin/register-skill", json={
                "name": node.get("skill_name", node["name"]),
                "skeleton": {"formula": f"{node['name']} execution"},
            })
            r.raise_for_status()
            skill_ids.append(r.json()["skill_id"])

        # Create node templates
        template_ids = []
        for i, node in enumerate(nodes):
            body: dict[str, Any] = {
                "name": node["name"],
                "description": node.get("description", ""),
                "node_type": "alignment" if i == 0 else "production",
                "skills": {"main_skill_id": skill_ids[i]},
                "input": {
                    "source": node.get("input_source", "upstream" if i > 0 else "external"),
                    "input_schema": {"type": node["artifact_type"]},
                },
                "output": {
                    "artifact_type": node["artifact_type"],
                    "format": "json",
                    "required_fields": node["required_fields"],
                },
                "structural_validation_rules": [{
                    "rule_id": f"vr-{i+1:02d}",
                    "type": "field_check",
                    "target": ",".join(node["required_fields"]),
                }],
            }
            if i == len(nodes) - 1:
                body["quality_gate"] = {"human_review_required": True}
            r = c.post("/api/admin/create-node-template", json=body)
            r.raise_for_status()
            template_ids.append(r.json()["node_template_id"])

        # Create workflow
        steps = []
        for i, tid in enumerate(template_ids):
            step: dict[str, Any] = {
                "node_template_id": tid,
                "position": i + 1,
                "input_binding": {
                    "source": nodes[i].get("input_source", "upstream" if i > 0 else "external"),
                },
            }
            if i == len(template_ids) - 1:
                step["is_final"] = True
                step["on_success"] = "complete"
                step["on_human_reject"] = "restart_workflow"
            steps.append(step)

        r = c.post("/api/admin/create-workflow", json={
            "name": room_name,
            "workflow_type": workflow_type,
            "steps": steps,
        })
        r.raise_for_status()
        workflow_id = r.json()["workflow_id"]

        # Create room
        r = c.post("/api/admin/create-room", json={
            "name": room_name,
            "workflow_id": workflow_id,
            "password": password,
        })
        r.raise_for_status()
        room_data = r.json()

        # Create task
        task_body: dict[str, Any] = {
            "room_id": room_data["room_id"],
            "agent_id": agent_id,
            "reviewer_id": reviewer_id,
        }
        if external_input is not None:
            task_body["external_input"] = external_input
        r = c.post("/api/admin/create-task", json=task_body)
        r.raise_for_status()

        return {
            "room_id": room_data["room_id"],
            "task_id": r.json()["task_id"],
            "workflow_id": workflow_id,
            "password": password,
        }

    # ── Admin: Nail Deploy ─────────────────────────────────────────

    def deploy_nail(self, organ_dir: str,
                    password: str = "nail",
                    external_input: Any = None,
                    room_name: str = "") -> dict:
        """Deploy an organ nail directory as a Matrix room.

        organ_dir: path to organ dir (must contain versions/*.yaml)
        Returns: {room_id, task_id, workflow_id, password, nodes}
        """
        from src.nail_compiler import compile_organ, deploy_compiled
        cr = compile_organ(organ_dir)
        return deploy_compiled(
            cr, client=self.c, password=password,
            room_name=room_name, external_input=external_input,
        )

    def deploy_forge(self, forge_dir: str,
                     password: str = "forge",
                     families: Optional[list[str]] = None) -> list[dict]:
        """Deploy all organs from a forge directory.

        forge_dir: root directory (scans for organ dirs containing versions/)
        families: optional filter — only deploy organs in these family dirs
        Returns: list of {room_id, task_id, ...} or {organ_dir, error} per organ
        """
        from pathlib import Path
        from src.nail_compiler import compile_organ, deploy_compiled

        results = []
        for versions_dir in sorted(Path(forge_dir).rglob("versions")):
            organ_dir = versions_dir.parent
            if families:
                if not any(f in organ_dir.parts for f in families):
                    continue
            try:
                cr = compile_organ(str(organ_dir))
                info = deploy_compiled(
                    cr, client=self.c, password=password,
                    room_name=organ_dir.name,
                )
                info["organ_dir"] = str(organ_dir)
                results.append(info)
            except Exception as e:
                results.append({"organ_dir": str(organ_dir), "error": str(e)})
        return results

    # ── Agent: Execute ───────────────────────────────────────────

    def run(self, room_id: str, password: str,
            worker: Callable[[dict], dict],
            agent_id: str = "agent") -> dict:
        """Run a full workflow with a worker function.

        worker(contract) -> dict: receives TaskContract, returns artifact content.
        The content dict MUST contain all fields listed in contract["output"]["required_fields"].

        The contract dict is enriched with:
          contract["_upstream"]  — content from the upstream node's artifact (if any)
          contract["_context"]   — dict of {node_name: content} for ALL previous nodes

        Returns: {task_id, state, artifacts_submitted, error}
        """
        c = self.c
        n = 0

        # Connect
        r = c.post("/api/plugin/request-plugin", json={
            "room_id": room_id, "credentials": password,
            "agent_id": agent_id,
        })
        r.raise_for_status()
        if r.json().get("rejected"):
            return {"task_id": "", "state": "rejected", "artifacts_submitted": 0,
                    "error": r.json().get("reason", "rejected")}

        r = c.post("/api/plugin/enter-room", json={
            "room_id": room_id, "agent_id": agent_id,
        })
        r.raise_for_status()
        data = r.json()
        contract = data["task_contract"]
        task_id = contract["task_id"]

        # Loop through nodes
        prev_artifacts = {}  # node_name -> content, accumulated context

        while True:
            step_id = contract["step_id"]
            artifact_type = contract["output"]["artifact_type"]

            # Fetch upstream artifact if available
            upstream_id = contract.get("input", {}).get("upstream_artifact_id")
            if upstream_id:
                r = c.post("/api/plugin/input-ref", json={
                    "task_id": task_id, "ref_id": upstream_id,
                })
                if r.status_code == 200:
                    contract["_upstream"] = r.json().get("content")

            # Attach accumulated context from all previous nodes
            contract["_context"] = prev_artifacts

            try:
                content = worker(contract)
            except Exception as e:
                return {"task_id": task_id, "state": "worker_error",
                        "artifacts_submitted": n, "error": str(e)}

            r = c.post("/api/plugin/submit-artifact", json={
                "node_id": step_id, "artifact_type": artifact_type,
                "content": content, "task_id": task_id,
            })
            r.raise_for_status()
            n += 1

            # Save output as context for downstream nodes
            node_name = contract.get("name", step_id)
            prev_artifacts[node_name] = content

            r = c.post("/api/plugin/finish-node", json={"task_id": task_id})
            r.raise_for_status()
            result = r.json()

            if result.get("pending_human_review"):
                return {"task_id": task_id, "state": "pending_review",
                        "artifacts_submitted": n}

            if not result.get("rule_check_passed"):
                # Retry — re-fetch contract
                r = c.get(f"/api/plugin/task-contract/{task_id}")
                r.raise_for_status()
                contract = r.json()
                continue

            nxt = result.get("next_task_contract")
            if nxt:
                contract = nxt
            else:
                return {"task_id": task_id, "state": "done",
                        "artifacts_submitted": n}

    # ── Reviewer ─────────────────────────────────────────────────

    def status(self, task_id: str) -> dict:
        """Get review status and artifacts."""
        r = self.c.get(f"/api/review/status/{task_id}")
        r.raise_for_status()
        return r.json()

    def approve(self, task_id: str, score: int = 5, comment: str = "") -> dict:
        """Approve + score in one call."""
        r = self.c.post("/api/review/submit", json={
            "task_id": task_id, "decision": "approved",
        })
        r.raise_for_status()
        r2 = self.c.post("/api/review/score", json={
            "task_id": task_id, "score": score, "comment": comment,
        })
        r2.raise_for_status()
        return {"decision": "approved", "score": score,
                "state": r2.json().get("state", "")}

    def reject(self, task_id: str, feedback: str = "") -> dict:
        """Reject — workflow restarts with version++."""
        r = self.c.post("/api/review/submit", json={
            "task_id": task_id, "decision": "rejected", "feedback": feedback,
        })
        r.raise_for_status()
        return {"decision": "rejected", "state": r.json().get("new_state", "")}

    def close(self):
        self.c.close()
