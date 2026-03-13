"""Demo: Full execution flow using the SDK.

Usage:
    uv run uvicorn src.app:app --port 8000  (in another terminal)
    uv run python run_demo.py
"""

from src.sdk import MatrixSDK


def main():
    sdk = MatrixSDK("http://localhost:8000")

    # 1. Setup demo workflow
    print("=== Setup Demo ===")
    demo = sdk.setup_demo()
    room_id = demo["room_id"]
    task_id = demo["task_id"]
    password = demo["password"]
    print(f"  Room: {room_id}")
    print(f"  Task: {task_id}")
    print(f"  Workflow: {demo['workflow_id']}")

    # 2. Request plugin (key phase)
    print("\n=== Request Plugin ===")
    plugin_result = sdk.request_plugin(room_id, password)
    if plugin_result.get("rejected"):
        print(f"  REJECTED: {plugin_result['reason']}")
        return
    print(f"  Plugin: {plugin_result['plugin_id']}")
    print(f"  Manual: {plugin_result['work_manual']}")

    # 3. Enter room
    print("\n=== Enter Room ===")
    enter_result = sdk.enter_room(room_id, agent_id="demo-agent")
    print(f"  Seat: {enter_result['seat_id']}")
    print(f"  Nodes: {[n['name'] for n in enter_result['node_list']]}")

    contract = enter_result["task_contract"]
    print(f"  Current node: {contract['name']} (step {contract['step_id']})")

    # 4. Execute Node 1: Requirement Analysis
    print("\n=== Node 1: Requirement Analysis ===")
    step_id = contract["step_id"]

    sdk.submit_artifact(
        node_id=step_id,
        artifact_type="requirement_spec",
        content={
            "entities": ["User", "Room", "Task"],
            "rules": ["one room one task", "plugin bridges all"],
            "data_flow": "Admin -> Matrix -> Room -> Plugin -> OpenClaw",
        },
    )
    print("  Artifact submitted")

    result = sdk.finish_node()
    print(f"  Passed: {result['rule_check_passed']}")
    assert result["rule_check_passed"]
    assert result.get("next_task_contract")

    # 5. Execute Node 2: Tech Design
    contract = result["next_task_contract"]
    print(f"\n=== Node 2: {contract['name']} ===")
    step_id = contract["step_id"]

    # read upstream input
    if contract["input"].get("upstream_artifact_id"):
        ref = sdk.get_input_ref(contract["input"]["upstream_artifact_id"])
        print(f"  Upstream input: {list(ref['content'].keys()) if isinstance(ref['content'], dict) else ref['content']}")

    sdk.submit_artifact(
        node_id=step_id,
        artifact_type="tech_design",
        content={
            "architecture": "3-layer: Admin -> Matrix -> Execution",
            "api_spec": {"admin": 6, "plugin": 16, "review": 3},
            "data_model": "Room, Seat, Task, Plugin, Artifact",
        },
    )
    print("  Artifact submitted")

    result = sdk.finish_node()
    print(f"  Passed: {result['rule_check_passed']}")
    assert result["rule_check_passed"]
    assert result.get("next_task_contract")

    # 6. Execute Node 3: Code Generation (final node)
    contract = result["next_task_contract"]
    print(f"\n=== Node 3: {contract['name']} (FINAL) ===")
    step_id = contract["step_id"]
    assert contract["quality_gate"]["human_review_required"]

    sdk.submit_artifact(
        node_id=step_id,
        artifact_type="source_code",
        content={
            "main_module": "class Matrix: ...",
            "tests": "def test_task_flow(): assert True",
        },
    )
    print("  Artifact submitted")

    result = sdk.finish_node()
    print(f"  Passed: {result['rule_check_passed']}")
    print(f"  Pending review: {result.get('pending_human_review')}")
    assert result["rule_check_passed"]
    assert result["pending_human_review"]

    # 7. Human review
    print("\n=== Human Review ===")
    status = sdk.get_review_status()
    print(f"  State: {status['state']}")
    print(f"  Artifacts: {len(status['artifacts'])}")

    review_result = sdk.submit_review(decision="approved")
    print(f"  Decision: approved")
    print(f"  New state: {review_result['new_state']}")

    # 8. Score and close
    print("\n=== Score & Close ===")
    score_result = sdk.submit_score(score=5, comment="Excellent work")
    print(f"  Score: 5")
    print(f"  Final state: {score_result['state']}")
    assert score_result["state"] == "closed"

    print("\n=== DEMO COMPLETE ===")
    sdk.close()


if __name__ == "__main__":
    main()
