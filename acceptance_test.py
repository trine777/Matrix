"""Acceptance test: run identical workflow against both systems, compare behavior."""

import httpx
import json
import sys


def test_system(base_url: str, label: str) -> dict:
    """Run full lifecycle against one system, return results dict."""
    c = httpx.Client(base_url=base_url, timeout=30.0)
    results = {"label": label, "base_url": base_url, "steps": [], "errors": []}

    def step(name, fn):
        try:
            r = fn()
            results["steps"].append({"name": name, "status": "OK", "data": r})
            return r
        except Exception as e:
            results["steps"].append({"name": name, "status": "FAIL", "error": str(e)})
            results["errors"].append(f"{name}: {e}")
            return None

    # 1. Setup demo
    demo = step("setup_demo", lambda: (
        r := c.post("/api/admin/setup-demo"),
        r.raise_for_status(),
        r.json()
    )[-1])
    if not demo:
        return results

    room_id = demo.get("room_id")
    task_id = demo.get("task_id")
    password = demo.get("password") or demo.get("credentials")

    results["ids"] = {"room_id": room_id, "task_id": task_id, "password": password}

    # 2. Request plugin
    plugin = step("request_plugin", lambda: (
        r := c.post("/api/plugin/request-plugin", json={
            "room_id": room_id, "credentials": password,
        }),
        r.raise_for_status(),
        r.json()
    )[-1])
    if not plugin:
        return results

    rejected = plugin.get("rejected", False)
    results["plugin_rejected"] = rejected
    if rejected:
        results["errors"].append("Plugin request rejected")
        return results

    plugin_id = plugin.get("plugin_id", "")

    # 3. Enter room — adapt to both APIs
    def do_enter():
        # Try src format first
        r = c.post("/api/plugin/enter-room", json={
            "room_id": room_id, "agent_id": "test-agent",
        })
        if r.status_code == 422:
            # Try gen format
            r = c.post("/api/plugin/enter-room", json={
                "plugin_id": plugin_id, "room_id": room_id,
            })
        r.raise_for_status()
        return r.json()

    enter = step("enter_room", do_enter)
    if not enter:
        return results

    # Extract task contract — handle both response shapes
    contract = enter.get("task_contract")
    if not contract:
        results["errors"].append("No task_contract in enter_room response")
        return results

    # Get step_id from contract
    step_id = contract.get("step_id")
    node_name = contract.get("name") or contract.get("node_name", "")
    results["node1_name"] = node_name

    # Get node list
    node_list = enter.get("node_list", [])
    results["node_count"] = len(node_list)

    # 4. Submit Node 1 artifact — adapt artifact_type
    def do_submit_1():
        # Try string type first (src), fall back to enum (gen)
        for atype in ["requirement_spec", "draft"]:
            r = c.post("/api/plugin/submit-artifact", json={
                "node_id": step_id,
                "artifact_type": atype,
                "content": {"entities": ["Room", "Task"], "rules": ["r1"], "data_flow": "a->b"},
            })
            if r.status_code == 422:
                # Try with task_id (gen format)
                r = c.post("/api/plugin/submit-artifact", json={
                    "task_id": task_id,
                    "node_id": step_id,
                    "artifact_type": atype,
                    "content": {"entities": ["Room", "Task"], "rules": ["r1"], "data_flow": "a->b"},
                })
            if r.status_code == 200:
                return r.json()
        r.raise_for_status()

    art1 = step("submit_artifact_1", do_submit_1)

    # 5. Finish Node 1
    def do_finish(tid):
        r = c.post("/api/plugin/finish-node", json={"task_id": tid})
        if r.status_code == 422:
            r = c.post("/api/plugin/finish-node", json={
                "task_id": tid, "node_id": step_id,
            })
        r.raise_for_status()
        return r.json()

    fin1 = step("finish_node_1", lambda: do_finish(task_id))
    if not fin1:
        return results

    # Check pass
    passed_1 = fin1.get("rule_check_passed") or fin1.get("validation_passed", False)
    results["node1_passed"] = passed_1

    # Get node 2 info
    next_contract = fin1.get("next_task_contract")
    if next_contract:
        step2_id = next_contract.get("step_id")
        node2_name = next_contract.get("name") or next_contract.get("node_name", "")
    else:
        # gen system: need to fetch contract
        tc_resp = c.get(f"/api/plugin/task-contract/{task_id}")
        tc_data = tc_resp.json()
        tc = tc_data.get("task_contract") or tc_data
        step2_id = tc.get("step_id")
        node2_name = tc.get("name") or tc.get("node_name", "")

    results["node2_name"] = node2_name

    # 6. Submit Node 2
    def do_submit_2():
        for atype in ["tech_design", "formal"]:
            r = c.post("/api/plugin/submit-artifact", json={
                "node_id": step2_id,
                "artifact_type": atype,
                "content": {"architecture": "3-layer", "api_spec": {}, "data_model": "x",
                            "title": "design", "body": "details"},
            })
            if r.status_code == 422:
                r = c.post("/api/plugin/submit-artifact", json={
                    "task_id": task_id,
                    "node_id": step2_id,
                    "artifact_type": atype,
                    "content": {"architecture": "3-layer", "api_spec": {}, "data_model": "x",
                                "title": "design", "body": "details"},
                })
            if r.status_code == 200:
                return r.json()
        r.raise_for_status()

    step("submit_artifact_2", do_submit_2)

    # 7. Finish Node 2
    fin2 = step("finish_node_2", lambda: do_finish(task_id))
    if not fin2:
        return results

    passed_2 = fin2.get("rule_check_passed") or fin2.get("validation_passed", False)
    results["node2_passed"] = passed_2

    # Get node 3 info
    next_contract_3 = fin2.get("next_task_contract")
    if next_contract_3:
        step3_id = next_contract_3.get("step_id")
        node3_name = next_contract_3.get("name") or next_contract_3.get("node_name", "")
    else:
        tc_resp = c.get(f"/api/plugin/task-contract/{task_id}")
        tc_data = tc_resp.json()
        tc = tc_data.get("task_contract") or tc_data
        step3_id = tc.get("step_id")
        node3_name = tc.get("name") or tc.get("node_name", "")

    results["node3_name"] = node3_name

    # 8. Submit Node 3 (final)
    def do_submit_3():
        for atype in ["source_code", "validation_report"]:
            r = c.post("/api/plugin/submit-artifact", json={
                "node_id": step3_id,
                "artifact_type": atype,
                "content": {"main_module": "class X: pass", "tests": "assert True"},
            })
            if r.status_code == 422:
                r = c.post("/api/plugin/submit-artifact", json={
                    "task_id": task_id,
                    "node_id": step3_id,
                    "artifact_type": atype,
                    "content": {"main_module": "class X: pass", "tests": "assert True"},
                })
            if r.status_code == 200:
                return r.json()
        r.raise_for_status()

    step("submit_artifact_3", do_submit_3)

    # 9. Finish Node 3 — should trigger pending_review
    def do_finish_3():
        r = c.post("/api/plugin/finish-node", json={"task_id": task_id})
        if r.status_code == 422:
            r = c.post("/api/plugin/finish-node", json={
                "task_id": task_id, "node_id": step3_id,
            })
        r.raise_for_status()
        return r.json()

    fin3 = step("finish_node_3", do_finish_3)
    if not fin3:
        return results

    pending = fin3.get("pending_human_review") or (fin3.get("trigger") == "final_pass")
    results["pending_review"] = pending

    # 10. Review status
    def do_review_status():
        r = c.get(f"/api/review/status/{task_id}")
        r.raise_for_status()
        return r.json()

    status = step("review_status", do_review_status)
    if status:
        state_val = status.get("state") or status.get("task_state", "")
        results["review_state"] = state_val
        art_count = len(status.get("artifacts", []))
        results["artifact_count"] = art_count

    # 11. Approve
    def do_approve():
        r = c.post("/api/review/submit", json={
            "task_id": task_id, "decision": "approved", "feedback": "ok",
        })
        r.raise_for_status()
        return r.json()

    approve = step("submit_review_approved", do_approve)
    if approve:
        new_state = approve.get("new_state", "")
        results["after_approve"] = new_state

    # 12. Score
    def do_score():
        r = c.post("/api/review/score", json={
            "task_id": task_id, "score": 5, "comment": "good",
        })
        r.raise_for_status()
        return r.json()

    score = step("submit_score", do_score)
    if score:
        final_state = score.get("state") or score.get("new_state", "")
        results["final_state"] = final_state

    c.close()
    return results


def main():
    r_src = test_system("http://localhost:8000", "System A (src)")
    r_gen = test_system("http://localhost:8001", "System B (generated)")

    # Print comparison
    print("=" * 70)
    print("ACCEPTANCE TEST: FUNCTIONAL COMPARISON")
    print("=" * 70)

    comparisons = [
        ("Setup demo",        lambda r: "OK" if not r["errors"] else "FAIL", None),
        ("Plugin rejected",   lambda r: r.get("plugin_rejected"), None),
        ("Node count",        lambda r: r.get("node_count"), None),
        ("Node 1 passed",     lambda r: r.get("node1_passed"), None),
        ("Node 2 passed",     lambda r: r.get("node2_passed"), None),
        ("Pending review",    lambda r: r.get("pending_review"), None),
        ("Review state",      lambda r: r.get("review_state"), None),
        ("Artifact count",    lambda r: r.get("artifact_count"), None),
        ("After approve",     lambda r: r.get("after_approve"), None),
        ("Final state",       lambda r: r.get("final_state"), None),
    ]

    print(f"\n{'Check':<25} {'System A':<20} {'System B':<20} {'Match'}")
    print("-" * 70)
    all_match = True
    for name, fn, _ in comparisons:
        a = fn(r_src)
        b = fn(r_gen)
        match = (a == b)
        if not match:
            all_match = False
        print(f"{name:<25} {str(a):<20} {str(b):<20} {'✓' if match else '✗'}")

    # Step-by-step pass/fail
    print(f"\n{'Step':<30} {'System A':<12} {'System B':<12}")
    print("-" * 55)
    max_steps = max(len(r_src["steps"]), len(r_gen["steps"]))
    for i in range(max_steps):
        s_a = r_src["steps"][i] if i < len(r_src["steps"]) else {"name": "—", "status": "—"}
        s_b = r_gen["steps"][i] if i < len(r_gen["steps"]) else {"name": "—", "status": "—"}
        name = s_a["name"] or s_b["name"]
        print(f"{name:<30} {s_a['status']:<12} {s_b['status']:<12}")

    # Errors
    if r_src["errors"]:
        print(f"\nSystem A errors: {r_src['errors']}")
    if r_gen["errors"]:
        print(f"\nSystem B errors: {r_gen['errors']}")

    print(f"\n{'VERDICT: FUNCTIONALLY IDENTICAL' if all_match else 'VERDICT: DIFFERENCES FOUND'}")
    return 0 if all_match else 1


if __name__ == "__main__":
    sys.exit(main())
