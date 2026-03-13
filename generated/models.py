"""
Matrix models — all Pydantic models, enums, and sub-models.
Generated from v2_artifacts.json.
"""
from __future__ import annotations

import uuid
from datetime import datetime
from enum import Enum
from typing import Any, Optional

from pydantic import BaseModel, Field


# ── Enums ────────────────────────────────────────────────────────────────────

class TaskState(str, Enum):
    created = "created"
    ready = "ready"
    running = "running"
    rule_checking = "rule_checking"
    pending_review = "pending_review"
    blocked = "blocked"
    failed = "failed"
    success = "success"
    closed = "closed"


class SeatState(str, Enum):
    unregistered = "unregistered"
    requesting = "requesting"
    rejected = "rejected"
    verified = "verified"
    plugin_loaded = "plugin_loaded"
    running = "running"
    blocked = "blocked"
    finished = "finished"
    released = "released"


class RoomState(str, Enum):
    created = "created"
    active = "active"
    completed = "completed"
    archived = "archived"


class NodeType(str, Enum):
    alignment = "alignment"
    production = "production"
    validation = "validation"
    acceptance = "acceptance"


class ArtifactRole(str, Enum):
    draft = "draft"
    formal = "formal"
    validation_report = "validation_report"
    acceptance_report = "acceptance_report"


class InputSource(str, Enum):
    none = "none"
    upstream = "upstream"
    external = "external"


class ValidationRuleType(str, Enum):
    schema_check = "schema_check"
    script_check = "script_check"
    field_check = "field_check"


class ReviewDecision(str, Enum):
    approved = "approved"
    rejected = "rejected"
    abandoned = "abandoned"


class LogLevel(str, Enum):
    info = "info"
    warn = "warn"
    error = "error"


class ThreadType(str, Enum):
    help_request = "help_request"
    knowledge_share = "knowledge_share"
    general = "general"


class ThreadStatus(str, Enum):
    open = "open"
    resolved = "resolved"


class SkillType(str, Enum):
    execution = "execution"
    exploration = "exploration"


class Topology(str, Enum):
    linear = "linear"
    parallel = "parallel"
    loop = "loop"
    compound = "compound"


# ── Helper ───────────────────────────────────────────────────────────────────

def _uid() -> str:
    return uuid.uuid4().hex[:12]


# ── Sub-models ───────────────────────────────────────────────────────────────

class AtomDef(BaseModel):
    atom_id: str = ""
    description: str = ""


class SkeletonProtocol(BaseModel):
    atoms: list[AtomDef] = Field(default_factory=list)
    topology: Topology = Topology.linear


class ExpressionTemplate(BaseModel):
    template_id: str = ""
    body: str = ""


class ExpressionPlugin(BaseModel):
    templates: list[ExpressionTemplate] = Field(default_factory=list)


class SkillConstraints(BaseModel):
    max_tokens: int = 4096
    temperature: float = 0.7
    extra: dict[str, Any] = Field(default_factory=dict)


class InputSchema(BaseModel):
    fields: dict[str, str] = Field(default_factory=dict)


class NodeInput(BaseModel):
    source: InputSource = InputSource.none
    schema_def: Optional[InputSchema] = None
    required_fields: list[str] = Field(default_factory=list)


class NodeOutput(BaseModel):
    artifact_type: ArtifactRole = ArtifactRole.draft
    schema_def: Optional[InputSchema] = None


class ValidationRule(BaseModel):
    rule_type: ValidationRuleType = ValidationRuleType.schema_check
    target: str = ""
    description: str = ""


class QualityGate(BaseModel):
    min_score: float = 0.0
    auto_approve: bool = False


class RetryPolicy(BaseModel):
    max_retries: int = 3
    backoff_seconds: float = 0.0


class NodeSkills(BaseModel):
    main_skill_id: str = ""
    attached_skill_ids: list[str] = Field(default_factory=list)


class InputBinding(BaseModel):
    source: InputSource = InputSource.none
    upstream_step_id: Optional[str] = None
    mapping: dict[str, str] = Field(default_factory=dict)


class ThreadReply(BaseModel):
    reply_id: str = Field(default_factory=_uid)
    sender: str = ""
    content: str = ""
    created_at: datetime = Field(default_factory=datetime.utcnow)


class Thread(BaseModel):
    thread_id: str = Field(default_factory=_uid)
    thread_type: ThreadType = ThreadType.general
    title: str = ""
    body: str = ""
    status: ThreadStatus = ThreadStatus.open
    replies: list[ThreadReply] = Field(default_factory=list)
    created_by: str = ""
    created_at: datetime = Field(default_factory=datetime.utcnow)


class HumanMessage(BaseModel):
    message_id: str = Field(default_factory=_uid)
    sender: str = ""
    content: str = ""
    replies: list[ThreadReply] = Field(default_factory=list)
    created_at: datetime = Field(default_factory=datetime.utcnow)


class Communication(BaseModel):
    threads: list[Thread] = Field(default_factory=list)
    human_messages: list[HumanMessage] = Field(default_factory=list)


class RoomContext(BaseModel):
    variables: dict[str, Any] = Field(default_factory=dict)
    metadata: dict[str, Any] = Field(default_factory=dict)


class ReviewRound(BaseModel):
    round_number: int = 1
    decision: ReviewDecision = ReviewDecision.approved
    feedback: str = ""
    created_at: datetime = Field(default_factory=datetime.utcnow)


class LogEntry(BaseModel):
    level: LogLevel = LogLevel.info
    message: str = ""
    timestamp: datetime = Field(default_factory=datetime.utcnow)
    metadata: dict[str, Any] = Field(default_factory=dict)


class InputRef(BaseModel):
    ref_id: str = ""
    task_id: str = ""
    step_id: Optional[str] = None


class TaskContractInput(BaseModel):
    source: InputSource = InputSource.none
    required_fields: list[str] = Field(default_factory=list)
    upstream_artifacts: list[dict[str, Any]] = Field(default_factory=list)


class TaskContractOutput(BaseModel):
    artifact_type: ArtifactRole = ArtifactRole.draft
    schema_def: Optional[InputSchema] = None


class FlowControl(BaseModel):
    on_success: Optional[str] = None
    on_validation_fail: Optional[str] = None
    on_max_retries_exceeded: Optional[str] = None
    on_human_reject: Optional[str] = None


class RuntimeState(BaseModel):
    current_step_index: int = 0
    retry_count: int = 0
    artifact_version: int = 1
    max_revision_rounds: int = 3
    task_state: TaskState = TaskState.created


class RejectionItem(BaseModel):
    field: str = ""
    reason: str = ""


class RejectionFeedback(BaseModel):
    items: list[RejectionItem] = Field(default_factory=list)
    comment: str = ""


class TaskContract(BaseModel):
    task_id: str = ""
    node_template_id: str = ""
    node_name: str = ""
    node_type: NodeType = NodeType.production
    step_id: str = ""
    position: int = 0
    is_final: bool = False
    skills: Optional[NodeSkills] = None
    input: Optional[TaskContractInput] = None
    output: Optional[TaskContractOutput] = None
    structural_validation_rules: list[ValidationRule] = Field(default_factory=list)
    quality_gate: Optional[QualityGate] = None
    retry_policy: Optional[RetryPolicy] = None
    flow_control: Optional[FlowControl] = None
    runtime: Optional[RuntimeState] = None
    allowed_scripts: list[str] = Field(default_factory=list)
    allowed_context_tools: list[str] = Field(default_factory=list)


# ── Core entities ────────────────────────────────────────────────────────────

class Skill(BaseModel):
    skill_id: str = Field(default_factory=_uid)
    name: str = ""
    skill_type: SkillType = SkillType.execution
    skeleton: Optional[SkeletonProtocol] = None
    expression: Optional[ExpressionPlugin] = None
    constraints: Optional[SkillConstraints] = None


class NodeTemplate(BaseModel):
    node_template_id: str = Field(default_factory=_uid)
    name: str = ""
    description: str = ""
    node_type: NodeType = NodeType.production
    skills: NodeSkills = Field(default_factory=NodeSkills)
    input: NodeInput = Field(default_factory=NodeInput)
    output: NodeOutput = Field(default_factory=NodeOutput)
    allowed_scripts: list[str] = Field(default_factory=list)
    allowed_context_tools: list[str] = Field(default_factory=list)
    structural_validation_rules: list[ValidationRule] = Field(default_factory=list)
    quality_gate: Optional[QualityGate] = None
    retry_policy: RetryPolicy = Field(default_factory=RetryPolicy)


class WorkflowStep(BaseModel):
    step_id: str = Field(default_factory=_uid)
    node_template_id: str = ""
    position: int = 0
    is_final: bool = False
    input_binding: Optional[InputBinding] = None
    on_success: Optional[str] = None
    on_validation_fail: Optional[str] = None
    on_max_retries_exceeded: Optional[str] = None
    on_human_reject: Optional[str] = None


class WorkflowDefinition(BaseModel):
    workflow_id: str = Field(default_factory=_uid)
    name: str = ""
    description: str = ""
    steps: list[WorkflowStep] = Field(default_factory=list)


class Room(BaseModel):
    room_id: str = Field(default_factory=_uid)
    name: str = ""
    description: str = ""
    auth_method: str = "password"
    credentials_hash: str = ""
    workflow_id: str = ""
    current_task_id: Optional[str] = None
    plugin_id: Optional[str] = None
    seat_id: Optional[str] = None
    context: RoomContext = Field(default_factory=RoomContext)
    communication: Communication = Field(default_factory=Communication)
    context_tools: list[str] = Field(default_factory=list)
    scripts: list[str] = Field(default_factory=list)
    state: RoomState = RoomState.created
    created_by: str = ""
    created_at: datetime = Field(default_factory=datetime.utcnow)


class Seat(BaseModel):
    seat_id: str = Field(default_factory=_uid)
    room_id: str = ""
    agent_id: Optional[str] = None
    state: SeatState = SeatState.unregistered
    created_at: datetime = Field(default_factory=datetime.utcnow)


class Task(BaseModel):
    task_id: str = Field(default_factory=_uid)
    workflow_id: str = ""
    room_id: str = ""
    current_step_index: int = 0
    state: TaskState = TaskState.created
    assigned_agent_id: Optional[str] = None
    assigned_reviewer_id: Optional[str] = None
    retry_count: int = 0
    artifact_version: int = 1
    max_revision_rounds: int = 3
    created_at: datetime = Field(default_factory=datetime.utcnow)


class Plugin(BaseModel):
    plugin_id: str = Field(default_factory=_uid)
    room_id: str = ""
    work_manual: dict[str, Any] = Field(default_factory=dict)


class Artifact(BaseModel):
    artifact_id: str = Field(default_factory=_uid)
    task_id: str = ""
    node_id: str = ""
    artifact_type: ArtifactRole = ArtifactRole.draft
    content: Any = None
    version: int = 1
    created_at: datetime = Field(default_factory=datetime.utcnow)
    created_by: str = ""


class FinalArtifact(BaseModel):
    task_id: str = ""
    selected_artifact_id: Optional[str] = None
    confirmed_at: Optional[datetime] = None
    confirmed_by: str = ""


class HumanReview(BaseModel):
    task_id: str = ""
    reviewer_id: str = ""
    rounds: list[ReviewRound] = Field(default_factory=list)
    selected_artifact_id: Optional[str] = None
    score: Optional[int] = None
    comment: str = ""
    completed_at: Optional[datetime] = None
