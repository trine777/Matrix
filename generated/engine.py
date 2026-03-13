"""
Matrix engine — StateMachine, transition tables, contract generation, structural validation.
Generated from v2_artifacts.json.
"""
from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any, Callable, Optional

from .models import (
    ArtifactRole,
    FlowControl,
    InputSource,
    NodeType,
    RoomState,
    RuntimeState,
    SeatState,
    TaskContract,
    TaskContractInput,
    TaskContractOutput,
    TaskState,
    ValidationRule,
    ValidationRuleType,
)


# ── StateMachine ─────────────────────────────────────────────────────────────

@dataclass
class Transition:
    from_state: str
    to_state: str
    trigger: str
    guard: Optional[str] = None
    effect: Optional[str] = None


class StateMachine:
    """
    Generic state machine indexed by (from_state, trigger).
    Multiple transitions for the same (from_state, trigger) are supported —
    the first whose guard evaluates truthy wins.
    """

    def __init__(self, transitions: list[Transition]) -> None:
        self.transitions = transitions
        self._index: dict[tuple[str, str], list[Transition]] = {}
        for t in transitions:
            key = (t.from_state, t.trigger)
            self._index.setdefault(key, []).append(t)

    def get_transition(
        self,
        current_state: str,
        trigger: str,
        context: dict[str, Any] | None = None,
    ) -> Optional[Transition]:
        candidates = self._index.get((current_state, trigger), [])
        ctx = context or {}
        for t in candidates:
            if t.guard is None:
                return t
            if _eval_guard(t.guard, ctx):
                return t
        return None

    def fire(
        self,
        current_state: str,
        trigger: str,
        context: dict[str, Any] | None = None,
    ) -> tuple[str, Optional[Transition]]:
        t = self.get_transition(current_state, trigger, context)
        if t is None:
            raise InvalidTransition(
                f"No transition from '{current_state}' on trigger '{trigger}'"
            )
        return t.to_state, t


class InvalidTransition(Exception):
    pass


def _eval_guard(guard: str, ctx: dict[str, Any]) -> bool:
    """Evaluate simple guard expressions from the transition table."""
    g = guard.strip()
    if g == "!is_final":
        return not ctx.get("is_final", False)
    if g == "is_final":
        return bool(ctx.get("is_final", False))
    if g == "retry_count<max_retries":
        return ctx.get("retry_count", 0) < ctx.get("max_retries", 3)
    if g == "retry_count>=max_retries":
        return ctx.get("retry_count", 0) >= ctx.get("max_retries", 3)
    if g == "version<max":
        return ctx.get("artifact_version", 1) < ctx.get("max_revision_rounds", 3)
    if g == "version>=max":
        return ctx.get("artifact_version", 1) >= ctx.get("max_revision_rounds", 3)
    return True


# ── Transition table builders ────────────────────────────────────────────────

def _build(raw: list[list]) -> list[Transition]:
    result = []
    for row in raw:
        from_s, to_s, trigger = row[0], row[1], row[2]
        guard = row[3] if len(row) > 3 else None
        effect = row[4] if len(row) > 4 else None
        result.append(Transition(from_s, to_s, trigger, guard, effect))
    return result


_TASK_RAW: list[list] = [
    ["created", "ready", "input_loaded"],
    ["ready", "running", "start_node"],
    ["running", "rule_checking", "finish_node"],
    ["running", "blocked", "interrupted"],
    ["blocked", "ready", "recovered"],
    ["rule_checking", "ready", "mid_pass", "!is_final", "advance_step;retry_count=0"],
    ["rule_checking", "running", "fail_retry", "retry_count<max_retries", "retry_count++"],
    ["rule_checking", "pending_review", "final_pass", "is_final"],
    ["rule_checking", "failed", "fail_exhausted", "retry_count>=max_retries", "notify"],
    ["pending_review", "success", "approve"],
    ["pending_review", "running", "reject", "version<max", "version++;step=0;retry=0"],
    ["pending_review", "success", "force_select", "version>=max", "select_artifact"],
    ["pending_review", "failed", "abandon"],
    ["failed", "closed", "finalize", None, "log_report"],
    ["success", "closed", "finalize", None, "confirm_final_artifact;record_score"],
]

_SEAT_RAW: list[list] = [
    ["unregistered", "requesting", "request_plugin"],
    ["requesting", "rejected", "auth_failed"],
    ["requesting", "verified", "auth_passed"],
    ["verified", "plugin_loaded", "load_plugin"],
    ["plugin_loaded", "running", "enter_room"],
    ["running", "blocked", "execution_blocked"],
    ["blocked", "running", "unblocked"],
    ["running", "finished", "task_completed"],
    ["finished", "released", "release_seat"],
    ["released", "unregistered", "reset"],
]

_ROOM_RAW: list[list] = [
    ["created", "active", "task_mounted"],
    ["active", "completed", "task_closed"],
    ["completed", "archived", "archive"],
]

TASK_MACHINE = StateMachine(_build(_TASK_RAW))
SEAT_MACHINE = StateMachine(_build(_SEAT_RAW))
ROOM_MACHINE = StateMachine(_build(_ROOM_RAW))


# ── generate_task_contract ───────────────────────────────────────────────────

def generate_task_contract(task: Any, store: Any) -> TaskContract:
    """
    Merge NodeTemplate + WorkflowStep + Task runtime into a TaskContract.
    Resolves upstream refs by finding artifact at (task_id, upstream_step_id, artifact_version).
    """
    workflow = store.workflows[task.workflow_id]
    step = workflow.steps[task.current_step_index]
    nt = store.node_templates[step.node_template_id]

    # Build input
    contract_input = TaskContractInput(
        source=nt.input.source,
        required_fields=nt.input.required_fields,
    )

    # Resolve upstream artifacts if binding exists
    if step.input_binding and step.input_binding.source == InputSource.upstream:
        upstream_step_id = step.input_binding.upstream_step_id
        if upstream_step_id:
            upstream_arts = [
                {
                    "artifact_id": a.artifact_id,
                    "node_id": a.node_id,
                    "content": a.content,
                    "version": a.version,
                }
                for a in store.artifacts.values()
                if a.task_id == task.task_id
                and a.node_id == upstream_step_id
                and a.version == task.artifact_version
            ]
            contract_input.upstream_artifacts = upstream_arts

    contract_output = TaskContractOutput(
        artifact_type=nt.output.artifact_type,
        schema_def=nt.output.schema_def,
    )

    flow_control = FlowControl(
        on_success=step.on_success,
        on_validation_fail=step.on_validation_fail,
        on_max_retries_exceeded=step.on_max_retries_exceeded,
        on_human_reject=step.on_human_reject,
    )

    runtime = RuntimeState(
        current_step_index=task.current_step_index,
        retry_count=task.retry_count,
        artifact_version=task.artifact_version,
        max_revision_rounds=task.max_revision_rounds,
        task_state=task.state,
    )

    return TaskContract(
        task_id=task.task_id,
        node_template_id=nt.node_template_id,
        node_name=nt.name,
        node_type=nt.node_type,
        step_id=step.step_id,
        position=step.position,
        is_final=step.is_final,
        skills=nt.skills,
        input=contract_input,
        output=contract_output,
        structural_validation_rules=nt.structural_validation_rules,
        quality_gate=nt.quality_gate,
        retry_policy=nt.retry_policy,
        flow_control=flow_control,
        runtime=runtime,
        allowed_scripts=nt.allowed_scripts,
        allowed_context_tools=nt.allowed_context_tools,
    )


# ── run_structural_validation ────────────────────────────────────────────────

def run_structural_validation(
    rules: list[ValidationRule],
    content: Any,
) -> tuple[bool, list[str]]:
    """
    Iterate over validation rules and check the artifact content.
    Returns (passed: bool, errors: list[str]).
    """
    errors: list[str] = []
    for rule in rules:
        if rule.rule_type == ValidationRuleType.schema_check:
            # content must not be None
            if content is None:
                errors.append(f"schema_check failed: content is None ({rule.description})")
        elif rule.rule_type == ValidationRuleType.field_check:
            # target is comma-separated list of required keys
            if not isinstance(content, dict):
                errors.append(
                    f"field_check failed: content is not a dict ({rule.description})"
                )
            else:
                required = [f.strip() for f in rule.target.split(",") if f.strip()]
                for field_name in required:
                    if field_name not in content:
                        errors.append(
                            f"field_check failed: missing '{field_name}' ({rule.description})"
                        )
        elif rule.rule_type == ValidationRuleType.script_check:
            # v1: always pass
            pass

    passed = len(errors) == 0
    return passed, errors
