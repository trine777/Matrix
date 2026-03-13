"""Matrix models — derived from docs/matrix-spec.yaml entities section."""

from datetime import datetime
from enum import Enum
from typing import Any, Optional
from pydantic import BaseModel, Field
import uuid


def _id(prefix: str = "") -> str:
    return f"{prefix}{uuid.uuid4().hex[:12]}"


# ── Enums ─────────────────────────────────────────────────────────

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
    """Derived state for API compatibility — not stored directly."""
    idle = "idle"
    active = "active"
    paused = "paused"
    archived = "archived"


class RoomRunStatus(str, Enum):
    """Stored on RoomRun — actual runtime status."""
    active = "active"
    paused = "paused"
    completed = "completed"
    failed = "failed"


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
    content_quality = "content_quality"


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


class WorkflowType(str, Enum):
    engineering = "engineering"    # Node-isolated, JSON field validation
    creative = "creative"         # Context-accumulated, content quality validation


class Topology(str, Enum):
    linear = "linear"
    parallel = "parallel"
    loop = "loop"
    compound = "compound"


# ── Skill ─────────────────────────────────────────────────────────

class AtomDef(BaseModel):
    atom_id: str
    transform: str
    method: str
    object: dict[str, str] = {}
    input_state: str = "void"
    output_state: str = "void"


class SkeletonProtocol(BaseModel):
    formula: str
    state_chain: list[str] = []
    topology: Topology = Topology.linear
    atoms: list[AtomDef] = []


class ExpressionTemplate(BaseModel):
    atom_id: str
    type: str
    content: str
    parameters: list[dict[str, Any]] = []


class ExpressionPlugin(BaseModel):
    templates: list[ExpressionTemplate] = []
    style: dict[str, str] = {}


class SkillConstraints(BaseModel):
    input: dict[str, Any] = {}
    output: dict[str, Any] = {}
    completion: dict[str, Any] = {}
    allowed_tools: list[str] = []
    allowed_scripts: list[str] = []


class Skill(BaseModel):
    skill_id: str = Field(default_factory=lambda: _id("skill-"))
    name: str
    skill_type: SkillType = SkillType.execution
    skeleton: SkeletonProtocol
    expression: ExpressionPlugin = ExpressionPlugin()
    constraints: SkillConstraints = SkillConstraints()


# ── Node Template ─────────────────────────────────────────────────

class InputSchema(BaseModel):
    type: str = ""
    format: str = ""
    required_fields: list[str] = []
    description: str = ""


class NodeInput(BaseModel):
    source: InputSource
    input_schema: InputSchema = InputSchema()


class NodeOutput(BaseModel):
    artifact_type: str
    artifact_role: ArtifactRole = ArtifactRole.formal
    format: str = ""
    required_fields: list[str] = []
    description: str = ""


class ValidationRule(BaseModel):
    rule_id: str
    type: ValidationRuleType
    target: str
    description: str = ""


class QualityGate(BaseModel):
    machine_check_enabled: bool = False
    human_review_required: bool = False


class RetryPolicy(BaseModel):
    max_retries: int = 3
    retry_on_validation_fail: bool = True


class NodeSkills(BaseModel):
    main_skill_id: str
    attached_skill_ids: list[str] = []


class NodeTemplate(BaseModel):
    node_template_id: str = Field(default_factory=lambda: _id("nt-"))
    name: str
    description: str = ""
    node_type: NodeType
    skills: NodeSkills
    input: NodeInput
    output: NodeOutput
    allowed_scripts: list[str] = []
    allowed_context_tools: list[str] = []
    structural_validation_rules: list[ValidationRule] = []
    quality_gate: QualityGate = QualityGate()
    retry_policy: RetryPolicy = RetryPolicy()


# ── Workflow ──────────────────────────────────────────────────────

class InputBinding(BaseModel):
    source: InputSource
    upstream_step_id: Optional[str] = None


class WorkflowStep(BaseModel):
    step_id: str = Field(default_factory=lambda: _id("step-"))
    node_template_id: str
    position: int
    is_final: bool = False
    input_binding: InputBinding
    on_success: str = "complete"
    on_validation_fail: str = "retry_current"
    on_max_retries_exceeded: str = "abort"
    on_human_reject: Optional[str] = None


class WorkflowDefinition(BaseModel):
    workflow_id: str = Field(default_factory=lambda: _id("wf-"))
    name: str
    description: str = ""
    workflow_type: WorkflowType = WorkflowType.engineering
    steps: list[WorkflowStep]


# ── Room ──────────────────────────────────────────────────────────

class ThreadReply(BaseModel):
    reply_id: str = Field(default_factory=lambda: _id("reply-"))
    author: str
    content: str
    created_at: datetime = Field(default_factory=datetime.utcnow)


class Thread(BaseModel):
    thread_id: str = Field(default_factory=lambda: _id("thread-"))
    type: ThreadType
    title: str
    content: str = ""
    status: ThreadStatus = ThreadStatus.open
    created_by: str = ""
    node_id: Optional[str] = None
    created_at: datetime = Field(default_factory=datetime.utcnow)
    replies: list[ThreadReply] = []


class HumanMessage(BaseModel):
    message_id: str = Field(default_factory=lambda: _id("msg-"))
    from_id: str
    content: str
    created_at: datetime = Field(default_factory=datetime.utcnow)
    replies: list[ThreadReply] = []


class Communication(BaseModel):
    discussion_board_enabled: bool = True
    threads: list[Thread] = []
    human_message_board_enabled: bool = True
    human_messages: list[HumanMessage] = []


class MemoryConfig(BaseModel):
    enabled: bool = False
    endpoint: str = ""           # 记忆系统 MCP 地址 (如 http://localhost:8183)
    partition: str = ""          # 记忆分区名
    auto_summarize: bool = True  # 任务关闭时自动生成回顾


class RoomSpec(BaseModel):
    """Static definition — what a room IS. (≈ image / directory / package)"""
    room_id: str = Field(default_factory=lambda: _id("room-"))
    version: str = "v1"
    name: str
    description: str = ""
    workflow_id: str = ""
    auth_method: str = "password"
    credentials_hash: str = ""
    plugin_id: str = ""
    seat_id: Optional[str] = None
    scripts: list[str] = []
    context_tools: list[str] = []
    public_docs: list[str] = []
    sub_room_specs: list[str] = []
    refs: list[str] = []
    memory: MemoryConfig = MemoryConfig()
    communication: Communication = Communication()
    rag_enabled: bool = False
    rag_index_id: Optional[str] = None
    archived: bool = False
    created_by: str = ""
    created_at: datetime = Field(default_factory=datetime.utcnow)


class RoomRun(BaseModel):
    """Dynamic runtime — what a room is DOING right now. (≈ container / process)"""
    run_id: str = Field(default_factory=lambda: _id("run-"))
    room_id: str
    task_id: str = ""
    status: RoomRunStatus = RoomRunStatus.active
    execution_records: list[str] = []
    retrospective: Optional[str] = None
    child_run_ids: list[str] = []
    created_at: datetime = Field(default_factory=datetime.utcnow)
    completed_at: Optional[datetime] = None


# ── Seat ──────────────────────────────────────────────────────────

class Seat(BaseModel):
    seat_id: str = Field(default_factory=lambda: _id("seat-"))
    room_id: str
    agent_id: Optional[str] = None
    state: SeatState = SeatState.unregistered
    created_at: datetime = Field(default_factory=datetime.utcnow)


# ── Task ──────────────────────────────────────────────────────────

class Task(BaseModel):
    task_id: str = Field(default_factory=lambda: _id("task-"))
    workflow_id: str
    room_id: str
    current_step_index: int = 0
    state: TaskState = TaskState.created
    assigned_agent_id: str = ""
    assigned_reviewer_id: str = ""
    retry_count: int = 0
    artifact_version: int = 1
    max_revision_rounds: int = 3
    created_at: datetime = Field(default_factory=datetime.utcnow)


# ── Plugin ────────────────────────────────────────────────────────

class Plugin(BaseModel):
    plugin_id: str = Field(default_factory=lambda: _id("plugin-"))
    room_id: str
    work_manual: dict[str, Any] = {}


# ── Artifact ──────────────────────────────────────────────────────

class Artifact(BaseModel):
    artifact_id: str = Field(default_factory=lambda: _id("art-"))
    task_id: str
    node_id: str
    artifact_type: str
    content: Any = None
    version: int = 1
    created_at: datetime = Field(default_factory=datetime.utcnow)
    created_by: str = ""


class FinalArtifact(BaseModel):
    task_id: str
    selected_artifact_id: str
    confirmed_at: datetime = Field(default_factory=datetime.utcnow)
    confirmed_by: str = ""


# ── Human Review ──────────────────────────────────────────────────

class ReviewRound(BaseModel):
    round: int
    artifact_version: int
    decision: ReviewDecision
    feedback: Optional[str] = None
    decided_at: datetime = Field(default_factory=datetime.utcnow)


class HumanReview(BaseModel):
    task_id: str
    reviewer_id: str
    rounds: list[ReviewRound] = []
    selected_artifact_id: Optional[str] = None
    score: Optional[int] = None
    comment: Optional[str] = None
    completed_at: Optional[datetime] = None


# ── Log Entry ─────────────────────────────────────────────────────

class LogEntry(BaseModel):
    timestamp: datetime = Field(default_factory=datetime.utcnow)
    level: LogLevel = LogLevel.info
    node_id: str = ""
    message: str = ""
    data: Any = None


# ── Task Contract (runtime-generated, not persisted) ──────────────

class InputRef(BaseModel):
    ref_id: str
    ref_type: str
    name: str


class TaskContractInput(BaseModel):
    source: InputSource
    input_schema: InputSchema = InputSchema()
    refs: list[InputRef] = []
    upstream_artifact_id: Optional[str] = None


class TaskContractOutput(BaseModel):
    artifact_type: str
    artifact_role: str
    format: str = ""
    required_fields: list[str] = []
    description: str = ""


class FlowControl(BaseModel):
    on_success: str
    on_validation_fail: str
    on_reject: Optional[str] = None


class RuntimeState(BaseModel):
    retry_count: int
    max_retries: int
    artifact_version: int
    max_revision_rounds: int


class RejectionItem(BaseModel):
    code: str
    message: str
    severity: str = "medium"


class RejectionFeedback(BaseModel):
    source: str = "human"
    summary: str = ""
    items: list[RejectionItem] = []


class TaskContractSkills(BaseModel):
    main: Optional[Skill] = None
    attached: list[Skill] = []


class TaskContract(BaseModel):
    task_id: str
    step_id: str
    node_template_id: str
    name: str
    description: str = ""
    node_type: NodeType
    input: TaskContractInput
    output: TaskContractOutput
    skills: TaskContractSkills
    allowed_scripts: list[str] = []
    allowed_context_tools: list[str] = []
    structural_validation_rules: list[ValidationRule] = []
    quality_gate: dict[str, bool] = {}
    flow_control: FlowControl
    runtime: RuntimeState
    rejection_feedback: Optional[RejectionFeedback] = None
    upstream_context: list[dict[str, Any]] = []
