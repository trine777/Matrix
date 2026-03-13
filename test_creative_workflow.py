"""Test: creative workflow — upstream context injection + content quality validation.

Usage:
    uv run uvicorn src.app:app --port 8000  (in another terminal)
    uv run python test_creative_workflow.py
"""

import httpx
import json
import sys


def main():
    c = httpx.Client(base_url="http://localhost:8000", timeout=30.0)
    errors = []

    def check(name, condition, detail=""):
        status = "✓" if condition else "✗"
        print(f"  {status} {name}" + (f"  ({detail})" if detail else ""))
        if not condition:
            errors.append(f"{name}: {detail}")

    # ── 1. Setup: create a creative workflow with 3 nodes ──────────
    print("=== Setup creative workflow ===")

    # Clear store
    c.post("/api/admin/setup-demo")

    # Register 3 simple skills
    from src.models import Skill, SkeletonProtocol, SkillConstraints, WorkflowType

    skill_defs = [
        {"name": "research_skill", "skeleton": {"formula": "research", "state_chain": [], "topology": "linear", "atoms": []}},
        {"name": "writing_skill", "skeleton": {"formula": "write", "state_chain": [], "topology": "linear", "atoms": []}},
        {"name": "format_skill", "skeleton": {"formula": "format", "state_chain": [], "topology": "linear", "atoms": []}},
    ]

    skill_ids = []
    for sd in skill_defs:
        r = c.post("/api/admin/register-skill", json=sd)
        r.raise_for_status()
        skill_ids.append(r.json()["skill_id"])

    # Create 3 node templates
    nt_defs = [
        {
            "name": "Research", "node_type": "alignment",
            "skills": {"main_skill_id": skill_ids[0]},
            "input": {"source": "external"},
            "output": {"artifact_type": "research_data", "required_fields": ["topic", "keywords"]},
            "structural_validation_rules": [
                {"rule_id": "vr-1", "type": "field_check", "target": "topic,keywords"},
            ],
        },
        {
            "name": "Write Article", "node_type": "production",
            "skills": {"main_skill_id": skill_ids[1]},
            "input": {"source": "upstream"},
            "output": {"artifact_type": "article", "required_fields": ["title", "body"]},
            "structural_validation_rules": [
                {"rule_id": "vr-2a", "type": "field_check", "target": "title,body"},
                {"rule_id": "vr-2b", "type": "content_quality", "target": "body",
                 "description": "Body must be substantive"},
            ],
        },
        {
            "name": "Format Output", "node_type": "production",
            "skills": {"main_skill_id": skill_ids[2]},
            "input": {"source": "upstream"},
            "output": {"artifact_type": "final_output", "required_fields": ["content", "metadata"]},
            "structural_validation_rules": [
                {"rule_id": "vr-3", "type": "field_check", "target": "content,metadata"},
            ],
            "quality_gate": {"human_review_required": True},
        },
    ]

    template_ids = []
    for ntd in nt_defs:
        r = c.post("/api/admin/create-node-template", json=ntd)
        r.raise_for_status()
        template_ids.append(r.json()["node_template_id"])

    # Create workflow (CREATIVE type)
    from src.models import _id
    step_ids = [_id("step-") for _ in range(3)]

    wf_payload = {
        "name": "Creative Writing",
        "description": "A creative workflow test",
        "workflow_type": "creative",
        "steps": [
            {
                "step_id": step_ids[0], "node_template_id": template_ids[0],
                "position": 1, "is_final": False,
                "input_binding": {"source": "external"},
                "on_success": step_ids[1],
            },
            {
                "step_id": step_ids[1], "node_template_id": template_ids[1],
                "position": 2, "is_final": False,
                "input_binding": {"source": "upstream", "upstream_step_id": step_ids[0]},
                "on_success": step_ids[2],
            },
            {
                "step_id": step_ids[2], "node_template_id": template_ids[2],
                "position": 3, "is_final": True,
                "input_binding": {"source": "upstream", "upstream_step_id": step_ids[1]},
                "on_success": "complete",
                "on_human_reject": "restart_workflow",
            },
        ],
    }

    r = c.post("/api/admin/create-workflow", json=wf_payload)
    r.raise_for_status()
    workflow_id = r.json()["workflow_id"]

    # Create room
    r = c.post("/api/admin/create-room", json={
        "name": "Creative Room", "workflow_id": workflow_id, "password": "test123",
    })
    r.raise_for_status()
    room_id = r.json()["room_id"]

    # Create task
    r = c.post("/api/admin/create-task", json={
        "room_id": room_id, "agent_id": "test-agent", "reviewer_id": "reviewer",
    })
    r.raise_for_status()
    task_id = r.json()["task_id"]

    print(f"  Room: {room_id}, Task: {task_id}")

    # ── 2. Agent enters room ──────────────────────────────────────
    print("\n=== Agent enters room ===")

    r = c.post("/api/plugin/request-plugin", json={"room_id": room_id, "credentials": "test123"})
    r.raise_for_status()
    check("Plugin request accepted", not r.json().get("rejected"))

    r = c.post("/api/plugin/enter-room", json={"room_id": room_id, "agent_id": "test-agent"})
    r.raise_for_status()
    enter = r.json()
    contract = enter["task_contract"]

    check("Node 1 is Research", contract["name"] == "Research")
    check("Node 1 has empty upstream_context", contract["upstream_context"] == [],
          f"got {len(contract['upstream_context'])} items")

    # ── 3. Node 1: Submit research ────────────────────────────────
    print("\n=== Node 1: Research ===")
    step1_id = contract["step_id"]

    r = c.post("/api/plugin/submit-artifact", json={
        "task_id": task_id, "node_id": step1_id,
        "artifact_type": "research_data",
        "content": {"topic": "AI Coding Tools", "keywords": ["copilot", "codegen", "ai-assisted"]},
    })
    r.raise_for_status()

    r = c.post("/api/plugin/finish-node", json={"task_id": task_id})
    r.raise_for_status()
    fin1 = r.json()
    check("Node 1 passed", fin1["rule_check_passed"])

    # ── 4. Node 2: Check upstream context ─────────────────────────
    print("\n=== Node 2: Write Article (upstream_context test) ===")
    contract2 = fin1["next_task_contract"]

    check("Node 2 is Write Article", contract2["name"] == "Write Article")
    check("Node 2 has 1 upstream_context item", len(contract2["upstream_context"]) == 1,
          f"got {len(contract2['upstream_context'])} items")

    if contract2["upstream_context"]:
        ctx = contract2["upstream_context"][0]
        check("upstream_context has Research content",
              ctx["step_name"] == "Research" and ctx["content"]["topic"] == "AI Coding Tools",
              f"step={ctx.get('step_name')}, content_keys={list(ctx.get('content', {}).keys())}")

    # ── 5. Node 2: content_quality validation — short body fails ─
    print("\n=== Node 2: content_quality validation (short body → fail) ===")
    step2_id = contract2["step_id"]

    r = c.post("/api/plugin/submit-artifact", json={
        "task_id": task_id, "node_id": step2_id,
        "artifact_type": "article",
        "content": {"title": "AI Tools", "body": "Too short.", "quality_score": 50},
    })
    r.raise_for_status()

    r = c.post("/api/plugin/finish-node", json={"task_id": task_id})
    r.raise_for_status()
    fin2_fail = r.json()
    check("Short body fails content_quality", not fin2_fail["rule_check_passed"],
          f"reason: {fin2_fail.get('failure_reason', 'N/A')}")
    check("Retry count incremented", fin2_fail["retry_count"] == 1)

    # ── 6. Node 2: content_quality validation — long body passes ─
    print("\n=== Node 2: content_quality validation (long body → pass) ===")

    long_body = "AI coding tools have revolutionized the way developers write software. " * 10  # ~700 chars

    r = c.post("/api/plugin/submit-artifact", json={
        "task_id": task_id, "node_id": step2_id,
        "artifact_type": "article",
        "content": {"title": "AI Coding Tools: A Comprehensive Guide", "body": long_body, "quality_score": 88},
    })
    r.raise_for_status()

    r = c.post("/api/plugin/finish-node", json={"task_id": task_id})
    r.raise_for_status()
    fin2_pass = r.json()
    check("Long body passes content_quality", fin2_pass["rule_check_passed"])

    # ── 7. Node 3: Verify cumulative upstream_context ─────────────
    print("\n=== Node 3: Format Output (cumulative context test) ===")
    contract3 = fin2_pass["next_task_contract"]

    check("Node 3 is Format Output", contract3["name"] == "Format Output")
    check("Node 3 has 2 upstream_context items", len(contract3["upstream_context"]) == 2,
          f"got {len(contract3['upstream_context'])} items")

    if len(contract3["upstream_context"]) >= 2:
        names = [ctx["step_name"] for ctx in contract3["upstream_context"]]
        check("Context contains Research + Write Article",
              "Research" in names and "Write Article" in names,
              f"got: {names}")

    # ── 8. Complete Node 3, review, close ─────────────────────────
    print("\n=== Complete workflow ===")
    step3_id = contract3["step_id"]

    r = c.post("/api/plugin/submit-artifact", json={
        "task_id": task_id, "node_id": step3_id,
        "artifact_type": "final_output",
        "content": {"content": "Full article here...", "metadata": {"seo_score": 92}},
    })
    r.raise_for_status()

    r = c.post("/api/plugin/finish-node", json={"task_id": task_id})
    r.raise_for_status()
    fin3 = r.json()
    check("Node 3 passed + pending review", fin3["rule_check_passed"] and fin3["pending_human_review"])

    r = c.post("/api/review/submit", json={"task_id": task_id, "decision": "approved"})
    r.raise_for_status()
    check("Approved → success", r.json()["new_state"] == "success")

    r = c.post("/api/review/score", json={"task_id": task_id, "score": 5})
    r.raise_for_status()
    check("Score → closed", r.json()["state"] == "closed")

    c.close()

    # ── Summary ───────────────────────────────────────────────────
    print("\n" + "=" * 60)
    if errors:
        print(f"FAILED: {len(errors)} errors")
        for e in errors:
            print(f"  ✗ {e}")
        return 1
    else:
        print("ALL CHECKS PASSED ✓")
        return 0


if __name__ == "__main__":
    sys.exit(main())
