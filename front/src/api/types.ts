/**
 * Matrix shared types — aligned with v2.1 Pixel API + Admin/Review endpoints.
 */

// ── Pixel API ─────────────────────────────────────────────────

export interface PixelRoom {
    room_id: string;
    name: string;
    state: 'active' | 'idle' | 'archived';
    step_count: number;
    completed_runs: number;
    workflow_type: string;
}

export interface PixelZone {
    index: number;
    step_id: string;
    name: string;
    node_type: string;
    is_final: boolean;
    furniture: string;
    icon: string;
    color: number;
    artifact_type: string;
    required_fields: string[];
    x: number;
    y: number;
}

export interface PixelRoomLayout {
    room_id: string;
    name: string;
    state: string;
    workflow_type: string;
    width: number;
    height: number;
    zones: PixelZone[];
    tools: string[];
}

export interface PixelTaskState {
    task_id: string;
    state: string;
    current_step_index: number;
    step_count: number;
    retry_count: number;
    artifact_revision: number;
    animation: string;
}

export interface PixelSeatState {
    seat_id: string;
    agent_id: string | null;
    state: string;
    animation: string;
}

export interface PixelContractState {
    name: string;
    description: string;
    node_type: string;
    output_type: string;
    required_fields: string[];
}

export interface PixelArtifact {
    artifact_id: string;
    node_id: string;
    artifact_type: string;
    version: number;
    content: unknown;
}

export interface PixelRoomState {
    room_id: string;
    room_state: string;
    task: PixelTaskState | null;
    contract: PixelContractState | null;
    seat: PixelSeatState | null;
    artifacts: PixelArtifact[];
}

// ── Admin API ─────────────────────────────────────────────────

export interface SetupDemoResponse {
    room_id: string;
    task_id: string;
    workflow_id: string;
    password: string;
}

export interface CreateRoomRequest {
    name: string;
    workflow_id: string;
    password: string;
    description?: string;
}

export interface CreateRoomResponse {
    room_id: string;
}

export interface CreateTaskRequest {
    room_id: string;
    agent_id?: string;
    reviewer_id?: string;
    input?: unknown;
}

export interface CreateTaskResponse {
    task_id: string;
    state: string;
}

// ── Plugin API ────────────────────────────────────────────────

export interface TaskContract {
    name: string;
    description: string;
    output: { required_fields: string[]; artifact_type: string };
    skills: { main: { expression: string; constraints: unknown }; attached: unknown[] };
    runtime: { retry_count: number; max_retries: number };
    [key: string]: unknown;
}

export interface EnterRoomRequest {
    room_id: string;
    agent_id?: string;
}

export interface EnterRoomResponse {
    room_id: string;
    seat_id: string;
    task_contract: TaskContract;
    node_list: Array<{ id: string; name: string; status: string }>;
}

// ── Review API ────────────────────────────────────────────────

export interface ReviewArtifact {
    artifact_id: string;
    node_id: string;
    artifact_type: string;
    content: unknown;
    version: number;
}

export interface NodeValidationRule {
    rule_id: string;
    type: string;
    target: string;
    description: string;
}

export interface NodeQualityGate {
    structural_check_enabled: boolean;
    machine_check_enabled: boolean;
    human_review_required: boolean;
}

export interface WorkflowNodeInfo {
    step_id: string;
    name: string;
    description: string;
    node_type: string;
    artifact_type: string;
    required_fields: string[];
    is_final: boolean;
    validation_rules: NodeValidationRule[];
    quality_gate: NodeQualityGate;
}

export interface ReviewRound {
    round: number;
    artifact_revision: number;
    decision: 'approved' | 'rejected';
    feedback: string | null;
    decided_at: string;
}

export interface HumanReview {
    task_id: string;
    reviewer_id: string;
    rounds: ReviewRound[];
    selected_artifact_id: string | null;
    score: number | null;
    comment: string | null;
    completed_at: string | null;
}

export interface ReviewStatus {
    task_id: string;
    room_id: string;
    state: string;
    current_step_index: number;
    step_count: number;
    artifact_revision: number;
    max_revision_rounds: number;
    artifacts: ReviewArtifact[];
    review: HumanReview | null;
    nodes: WorkflowNodeInfo[];
}

export interface SubmitReviewRequest {
    task_id: string;
    decision: 'approved' | 'rejected';
    feedback?: string;
    selected_artifact_id?: string;
}

export interface SubmitScoreRequest {
    task_id: string;
    score: number;
    comment?: string;
}

// ── Skill ─────────────────────────────────────────────────────

// ── Organ Nail (器官钉) ───────────────────────────────────────

export interface NailAtom {
    atom_id: string;
    transform: string;
    method: string;
    object: { from: string; to: string };
    input_state: string;
    output_state: string;
}

export interface NailSimilar {
    nail_id: string;
    similarity: number;
    distinction: string;
}

export interface OrganNail {
    nail_id: string;
    artifact_id: string;
    task_id: string;
    room_id: string;
    state: string;
    version: number;
    created_at: string;
    formula: string;
    state_chain: string[];
    content_facets: Record<string, string>;
    atoms: NailAtom[];
    structure: { topology: string; node_count: number; has_branch: boolean; has_loop: boolean };
    nail_yaml: string;
    verdict: string;
    redundancy_score: number | null;
    organ_fit_score: number | null;
    evolution_score: number | null;
    similar_nails: NailSimilar[];
    final_recommendation: string;
    order_summary: string;
    review_score: number | null;
    review_decision: string | null;
}

// ── Skill (行械钉) ───────────────────────────────────────────

export interface SkillTemplate {
    atom_id: string;
    type: string;
    content: string;
    parameters?: Array<{ user_template: string }>;
}

export interface SkillSummary {
    skill_id: string;
    name: string;
    skill_type: string;
    expression: {
        templates?: SkillTemplate[];
        style?: Record<string, string>;
        [key: string]: unknown;
    } | null;
    constraints: {
        input?: Record<string, unknown>;
        output?: Record<string, unknown>;
        completion?: Record<string, unknown>;
        allowed_tools?: string[];
        allowed_scripts?: string[];
        [key: string]: unknown;
    } | null;
}
