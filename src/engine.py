"""State machines + TaskContract generation — derived from docs/matrix-spec.yaml machines section.

v2.1: RoomRun machine removed. Room is static. Task is default runtime object.
"""

from dataclasses import dataclass
from datetime import datetime
from typing import Optional

from .models import (
    TaskState, SeatState, InputSource, WorkflowType,
    Task, RoomSpec, TaskContract, TaskContractInput, TaskContractOutput,
    TaskContractSkills, FlowControl, RuntimeState, InputRef, InputSchema,
    RejectionFeedback, RejectionItem,
)


# ── State Machine ─────────────────────────────────────────────────

@dataclass(frozen=True)
class Transition:
    from_state: str
    to_state: str
    trigger: str
    guard: Optional[str] = None
    effect: Optional[str] = None


class StateMachine:
    def __init__(self, name: str, initial: str, terminal: list[str],
                 transitions: list[Transition]):
        self.name = name
        self.initial = initial
        self.terminal = terminal
        self._transitions = transitions
        self._index: dict[tuple[str, str], list[Transition]] = {}
        for t in transitions:
            self._index.setdefault((t.from_state, t.trigger), []).append(t)

    def can_transition(self, from_state: str, to_state: str, trigger: str) -> bool:
        for t in self._index.get((from_state, trigger), []):
            if t.to_state == to_state:
                return True
        return False

    def valid_triggers(self, from_state: str) -> list[str]:
        return list({trig for (st, trig) in self._index if st == from_state})


# ── Transition tables from spec ───────────────────────────────────

TASK_MACHINE = StateMachine(
    name="task_state",
    initial=TaskState.created,
    terminal=[TaskState.closed],
    transitions=[
        Transition(TaskState.created, TaskState.ready, "input_loaded"),
        Transition(TaskState.ready, TaskState.running, "start_node"),
        Transition(TaskState.running, TaskState.rule_checking, "finish_node"),
        Transition(TaskState.running, TaskState.blocked, "interrupted"),
        Transition(TaskState.blocked, TaskState.ready, "recovered"),
        Transition(TaskState.rule_checking, TaskState.running, "mid_pass",
                   "!is_final", "advance_step;retry_count=0"),
        Transition(TaskState.rule_checking, TaskState.running, "fail_retry",
                   "retry_count<max_retries", "retry_count++"),
        Transition(TaskState.rule_checking, TaskState.pending_review, "final_pass",
                   "is_final"),
        Transition(TaskState.rule_checking, TaskState.failed, "fail_exhausted",
                   "retry_count>=max_retries", "notify"),
        Transition(TaskState.pending_review, TaskState.success, "approve"),
        Transition(TaskState.pending_review, TaskState.running, "reject",
                   "version<max", "version++;step=0;retry=0"),
        Transition(TaskState.pending_review, TaskState.success, "force_select",
                   "version>=max", "select_artifact"),
        Transition(TaskState.pending_review, TaskState.failed, "abandon"),
        Transition(TaskState.failed, TaskState.closed, "finalize",
                   None, "log_report"),
        Transition(TaskState.success, TaskState.closed, "finalize",
                   None, "confirm_final_artifact;record_score"),
    ],
)

SEAT_MACHINE = StateMachine(
    name="seat_state",
    initial=SeatState.unregistered,
    terminal=[SeatState.rejected],
    transitions=[
        Transition(SeatState.unregistered, SeatState.requesting, "request_plugin"),
        Transition(SeatState.requesting, SeatState.rejected, "auth_failed"),
        Transition(SeatState.requesting, SeatState.verified, "auth_passed"),
        Transition(SeatState.verified, SeatState.plugin_loaded, "load_plugin"),
        Transition(SeatState.plugin_loaded, SeatState.running, "enter_room"),
        Transition(SeatState.running, SeatState.blocked, "execution_blocked"),
        Transition(SeatState.blocked, SeatState.running, "unblocked"),
        Transition(SeatState.running, SeatState.finished, "task_completed"),
        Transition(SeatState.finished, SeatState.running, "reject_restart"),
        Transition(SeatState.finished, SeatState.released, "release_seat"),
        Transition(SeatState.released, SeatState.unregistered, "reset"),
    ],
)


# ── Room helpers (v2.1: Room is static, no RoomRun) ──────────────

def find_tasks_for_room(room_id: str, store) -> list[Task]:
    """Find all tasks belonging to a room."""
    return [t for t in store.tasks.values() if t.room_id == room_id]


def find_active_tasks(room_id: str, store) -> list[Task]:
    """Find non-terminal tasks for a room."""
    terminal = {TaskState.success, TaskState.closed, TaskState.failed}
    return [t for t in store.tasks.values()
            if t.room_id == room_id and t.state not in terminal]


def get_completed_task_count(room_id: str, store) -> int:
    """Count tasks that reached success or closed."""
    return sum(1 for t in store.tasks.values()
               if t.room_id == room_id and t.state in (TaskState.success, TaskState.closed))


def get_task_history(room_id: str, store) -> list[str]:
    """Get all task IDs for a room."""
    return [t.task_id for t in store.tasks.values() if t.room_id == room_id]


# ── TaskContract generation ───────────────────────────────────────

def generate_task_contract(task: Task, store) -> TaskContract:
    """Merge NodeTemplate + WorkflowStep + runtime state into TaskContract."""
    wf = store.workflows[task.workflow_id]
    step = wf.steps[task.current_step_index]
    nt = store.node_templates[step.node_template_id]

    refs: list[InputRef] = []
    upstream_artifact_id: Optional[str] = None

    if step.input_binding.source == InputSource.upstream and step.input_binding.upstream_step_id:
        for a in store.artifacts.values():
            if (a.task_id == task.task_id
                    and a.node_id == step.input_binding.upstream_step_id
                    and a.version == task.artifact_revision):
                upstream_artifact_id = a.artifact_id
                refs.append(InputRef(
                    ref_id=a.artifact_id,
                    ref_type="artifact",
                    name=f"upstream_{step.input_binding.upstream_step_id}",
                ))
    elif step.input_binding.source == InputSource.external:
        for a in store.artifacts.values():
            if (a.task_id == task.task_id
                    and a.node_id == "external-input"
                    and a.artifact_type == "external_input"):
                upstream_artifact_id = a.artifact_id
                refs.append(InputRef(
                    ref_id=a.artifact_id,
                    ref_type="external_input",
                    name="external_input",
                ))

    # Creative workflow: collect all upstream artifacts as context
    upstream_context = []
    if wf.workflow_type == WorkflowType.creative:
        for prev_idx in range(task.current_step_index):
            prev_step = wf.steps[prev_idx]
            prev_nt = store.node_templates[prev_step.node_template_id]
            latest_artifact = None
            for a in store.artifacts.values():
                if (a.task_id == task.task_id
                        and a.node_id == prev_step.step_id
                        and a.version == task.artifact_revision):
                    latest_artifact = a
            if latest_artifact:
                upstream_context.append({
                    "step_name": prev_nt.name,
                    "step_position": prev_step.position,
                    "artifact_type": latest_artifact.artifact_type,
                    "content": latest_artifact.content,
                })

    return TaskContract(
        task_id=task.task_id,
        step_id=step.step_id,
        node_template_id=step.node_template_id,
        name=nt.name,
        description=nt.description,
        node_type=nt.node_type,
        input=TaskContractInput(
            source=step.input_binding.source,
            input_schema=nt.input.input_schema,
            refs=refs,
            upstream_artifact_id=upstream_artifact_id,
        ),
        output=TaskContractOutput(
            artifact_type=nt.output.artifact_type,
            artifact_role=nt.output.artifact_role.value,
            format=nt.output.format,
            required_fields=nt.output.required_fields,
            description=nt.output.description,
        ),
        skills=TaskContractSkills(
            main=store.skills.get(nt.skills.main_skill_id),
            attached=[store.skills[sid] for sid in nt.skills.attached_skill_ids
                      if sid in store.skills],
        ),
        allowed_scripts=nt.allowed_scripts,
        allowed_context_tools=nt.allowed_context_tools,
        structural_validation_rules=nt.structural_validation_rules,
        quality_gate={
            "structural_check_enabled": True,
            "machine_check_enabled": nt.quality_gate.machine_check_enabled,
            "human_review_required": step.is_final,
        },
        flow_control=FlowControl(
            on_success=step.on_success,
            on_validation_fail=step.on_validation_fail,
            on_reject=step.on_human_reject,
        ),
        runtime=RuntimeState(
            retry_count=task.retry_count,
            max_retries=nt.retry_policy.max_retries,
            artifact_revision=task.artifact_revision,
            max_revision_rounds=task.max_revision_rounds,
        ),
        upstream_context=upstream_context,
    )


def run_structural_validation(task: Task, artifact, store) -> tuple[bool, str]:
    """Run validation rules for current node. Returns (passed, reason)."""
    wf = store.workflows[task.workflow_id]
    step = wf.steps[task.current_step_index]
    nt = store.node_templates[step.node_template_id]

    for rule in nt.structural_validation_rules:
        if rule.type.value == "field_check":
            fields = [f.strip() for f in rule.target.split(",")]
            if isinstance(artifact.content, dict):
                for field in fields:
                    if field not in artifact.content:
                        return False, f"Missing required field: '{field}'"
            else:
                return False, "Content must be a dict for field_check"

        elif rule.type.value == "schema_check":
            if artifact.content is None:
                return False, f"Schema check failed: content is None"

        elif rule.type.value == "script_check":
            pass

        elif rule.type.value == "content_quality":
            # Check overall content substance, not individual short fields
            if isinstance(artifact.content, dict):
                total_len = sum(
                    len(str(v)) for v in artifact.content.values()
                )
                if total_len < 100:
                    return False, f"Content quality: total content too short ({total_len} chars, min 100)"
            else:
                content_str = str(artifact.content)
                if len(content_str) < 100:
                    return False, f"Content quality: content too short ({len(content_str)} chars, min 100)"

    return True, ""
