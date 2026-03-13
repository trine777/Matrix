"""Matrix Runner — high-level interface that hides lifecycle complexity.

Three entry points:
  AdminRunner.deploy()    — one call to go from workflow definition to running room
  AgentRunner.run()       — callback loop: receive contract, return artifact
  ReviewRunner.review()   — one call to approve/reject/abandon

Internal complexity (state machines, transitions, retries) stays in engine/api.
External surface is minimal.
"""

from typing import Any, Callable, Optional
from .sdk import MatrixSDK


# ── Types ────────────────────────────────────────────────────────

class NodeDef:
    """Minimal node definition — what Admin actually cares about."""
    __slots__ = ("name", "artifact_type", "required_fields", "description",
                 "skill_name", "input_source")

    def __init__(self, name: str, artifact_type: str,
                 required_fields: list[str],
                 description: str = "",
                 skill_name: str = "",
                 input_source: str = "upstream"):
        self.name = name
        self.artifact_type = artifact_type
        self.required_fields = required_fields
        self.description = description
        self.skill_name = skill_name or name
        self.input_source = input_source


class WorkResult:
    """What AgentRunner.run() returns."""
    __slots__ = ("task_id", "final_state", "artifacts_submitted", "error")

    def __init__(self, task_id: str, final_state: str,
                 artifacts_submitted: int, error: str = ""):
        self.task_id = task_id
        self.final_state = final_state
        self.artifacts_submitted = artifacts_submitted
        self.error = error


# ── Admin ────────────────────────────────────────────────────────

class AdminRunner:
    """Deploy a workflow in one call.

    Usage:
        admin = AdminRunner("http://localhost:8000")
        info = admin.deploy(
            room_name="My Room",
            password="secret",
            nodes=[
                NodeDef("Analyze", "analysis", ["summary", "findings"],
                        input_source="external"),
                NodeDef("Report",  "report",   ["title", "body"]),
            ],
        )
        # info = {"room_id": ..., "task_id": ..., "password": ...}
    """

    def __init__(self, base_url: str = "http://localhost:8000"):
        self.sdk = MatrixSDK(base_url)

    def deploy(self, room_name: str, password: str,
               nodes: list[NodeDef],
               agent_id: str = "agent",
               reviewer_id: str = "reviewer",
               external_input: Any = None) -> dict:
        """Register skills, templates, workflow, room, task — returns IDs."""
        c = self.sdk.client

        # 1. Register skills
        skill_ids = []
        for node in nodes:
            r = c.post("/api/admin/register-skill", json={
                "name": node.skill_name,
                "skeleton": {"formula": f"{node.skill_name} execution"},
            })
            r.raise_for_status()
            skill_ids.append(r.json()["skill_id"])

        # 2. Create node templates
        template_ids = []
        for i, node in enumerate(nodes):
            body: dict[str, Any] = {
                "name": node.name,
                "description": node.description,
                "node_type": "alignment" if i == 0 else "production",
                "skills": {"main_skill_id": skill_ids[i]},
                "input": {
                    "source": node.input_source,
                    "input_schema": {"type": node.artifact_type},
                },
                "output": {
                    "artifact_type": node.artifact_type,
                    "format": "json",
                    "required_fields": node.required_fields,
                },
                "structural_validation_rules": [{
                    "rule_id": f"vr-{i+1:02d}",
                    "type": "field_check",
                    "target": ",".join(node.required_fields),
                    "description": "Required fields present",
                }],
            }
            if i == len(nodes) - 1:
                body["quality_gate"] = {"human_review_required": True}
            r = c.post("/api/admin/create-node-template", json=body)
            r.raise_for_status()
            template_ids.append(r.json()["node_template_id"])

        # 3. Create workflow
        steps = []
        for i, tid in enumerate(template_ids):
            step: dict[str, Any] = {
                "node_template_id": tid,
                "position": i + 1,
                "input_binding": {
                    "source": nodes[i].input_source,
                },
            }
            if i == len(template_ids) - 1:
                step["is_final"] = True
                step["on_success"] = "complete"
                step["on_human_reject"] = "restart_workflow"
            steps.append(step)

        r = c.post("/api/admin/create-workflow", json={
            "name": room_name,
            "steps": steps,
        })
        r.raise_for_status()
        wf_data = r.json()
        workflow_id = wf_data["workflow_id"]

        # wire on_success to next step (need step_ids back)
        # Re-fetch isn't needed — create-workflow returns workflow_id,
        # and the server already wired positions. We use create-room + create-task.

        # 4. Create room
        r = c.post("/api/admin/create-room", json={
            "name": room_name,
            "workflow_id": workflow_id,
            "password": password,
        })
        r.raise_for_status()
        room_data = r.json()

        # 5. Create task
        task_body: dict[str, Any] = {
            "room_id": room_data["room_id"],
            "agent_id": agent_id,
            "reviewer_id": reviewer_id,
        }
        if external_input is not None:
            task_body["external_input"] = external_input
        r = c.post("/api/admin/create-task", json=task_body)
        r.raise_for_status()
        task_data = r.json()

        return {
            "room_id": room_data["room_id"],
            "task_id": task_data["task_id"],
            "workflow_id": workflow_id,
            "password": password,
        }


# ── Agent ────────────────────────────────────────────────────────

# Worker function signature:
#   def my_worker(contract: dict) -> dict:
#       """Receives TaskContract, returns artifact content."""
#       return {"field1": "value1", ...}
WorkerFn = Callable[[dict], dict]


class AgentRunner:
    """Execute a full workflow with a single worker function.

    Usage:
        def my_worker(contract):
            name = contract["name"]
            fields = contract["output"]["required_fields"]
            return {f: f"generated_{f}" for f in fields}

        agent = AgentRunner("http://localhost:8000")
        result = agent.run("room_id", "demo123", my_worker)
        # result.final_state == "pending_review"
    """

    def __init__(self, base_url: str = "http://localhost:8000"):
        self.sdk = MatrixSDK(base_url)

    def run(self, room_id: str, credentials: str,
            worker: WorkerFn,
            agent_id: str = "agent") -> WorkResult:
        """Enter room, loop through nodes, submit artifacts, finish nodes."""
        sdk = self.sdk
        artifacts_submitted = 0

        # 1. Request plugin
        plugin_resp = sdk.request_plugin(room_id, credentials)
        if plugin_resp.get("rejected"):
            return WorkResult(
                task_id="", final_state="rejected",
                artifacts_submitted=0,
                error=plugin_resp.get("reason", "Plugin rejected"),
            )

        # 2. Enter room — get first contract
        enter = sdk.enter_room(room_id, agent_id)
        contract = enter["task_contract"]
        task_id = contract["task_id"]
        prev_artifacts = {}  # node_name -> content

        while True:
            step_id = contract["step_id"]
            artifact_type = contract["output"]["artifact_type"]

            # Fetch upstream artifact if available
            upstream_id = contract.get("input", {}).get("upstream_artifact_id")
            if upstream_id:
                try:
                    ref = sdk.get_input_ref(upstream_id, task_id)
                    contract["_upstream"] = ref.get("content")
                except Exception:
                    pass

            # Attach accumulated context
            contract["_context"] = prev_artifacts

            # 3. Call worker
            try:
                content = worker(contract)
            except Exception as e:
                return WorkResult(
                    task_id=task_id, final_state="worker_error",
                    artifacts_submitted=artifacts_submitted,
                    error=str(e),
                )

            # 4. Submit artifact
            sdk.submit_artifact(step_id, artifact_type, content)
            artifacts_submitted += 1

            # Save for downstream context
            node_name = contract.get("name", step_id)
            prev_artifacts[node_name] = content

            # 5. Finish node
            result = sdk.finish_node(task_id)

            if result.get("pending_human_review"):
                return WorkResult(
                    task_id=task_id, final_state="pending_review",
                    artifacts_submitted=artifacts_submitted,
                )

            if not result.get("rule_check_passed"):
                # retry — get updated contract and loop
                contract = sdk.get_task_contract(task_id)
                if isinstance(contract, dict) and "task_contract" in contract:
                    contract = contract["task_contract"]
                continue

            # advance to next node
            next_contract = result.get("next_task_contract")
            if next_contract:
                contract = next_contract
                if isinstance(contract, dict) and "task_contract" in contract:
                    contract = contract["task_contract"]
            else:
                return WorkResult(
                    task_id=task_id, final_state="completed",
                    artifacts_submitted=artifacts_submitted,
                )


# ── Reviewer ─────────────────────────────────────────────────────

class ReviewRunner:
    """Review in one call.

    Usage:
        reviewer = ReviewRunner("http://localhost:8000")

        # See what's pending
        status = reviewer.status(task_id)

        # Approve
        reviewer.approve(task_id, score=5, comment="Good work")

        # Or reject
        reviewer.reject(task_id, feedback="Missing error handling")
    """

    def __init__(self, base_url: str = "http://localhost:8000"):
        self.sdk = MatrixSDK(base_url)

    def status(self, task_id: str) -> dict:
        """Get review status including artifacts."""
        return self.sdk.get_review_status(task_id)

    def approve(self, task_id: str, score: int = 5,
                comment: str = "") -> dict:
        """Approve + score + finalize in one call."""
        review = self.sdk.submit_review(task_id=task_id, decision="approved")
        score_resp = self.sdk.submit_score(score=score, comment=comment,
                                           task_id=task_id)
        return {
            "decision": "approved",
            "state": score_resp.get("state", review.get("new_state", "")),
            "score": score,
        }

    def reject(self, task_id: str, feedback: str = "") -> dict:
        """Reject — triggers workflow restart with version++."""
        review = self.sdk.submit_review(
            task_id=task_id, decision="rejected", feedback=feedback,
        )
        return {
            "decision": "rejected",
            "state": review.get("new_state", ""),
            "feedback": feedback,
        }

    def abandon(self, task_id: str, feedback: str = "") -> dict:
        """Abandon — task goes to failed."""
        review = self.sdk.submit_review(
            task_id=task_id, decision="abandoned", feedback=feedback,
        )
        return {
            "decision": "abandoned",
            "state": review.get("new_state", ""),
        }
