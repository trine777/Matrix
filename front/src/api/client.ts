/**
 * Matrix API Client
 * Typed wrapper around fetch for all Matrix backend endpoints.
 */

const BASE_URL = import.meta.env.VITE_API_URL || 'http://localhost:8000';

async function api<T>(path: string, options: RequestInit = {}): Promise<T> {
    const res = await fetch(`${BASE_URL}${path}`, {
        headers: { 'Content-Type': 'application/json', ...options.headers as Record<string, string> },
        ...options,
    });
    if (!res.ok) {
        const err = await res.json().catch(() => ({ detail: res.statusText }));
        throw new Error(err.detail || `API error ${res.status}`);
    }
    return res.json();
}

// ── Admin API ────────────────────────────────────────────────────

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
    plugin_id: string;
    seat_id: string;
}

export interface CreateTaskRequest {
    room_id: string;
    agent_id: string;
    reviewer_id: string;
    external_input?: unknown;
}

export interface CreateTaskResponse {
    task_id: string;
}

export const admin = {
    setupDemo: () =>
        api<SetupDemoResponse>('/api/admin/setup-demo', { method: 'POST' }),

    createRoom: (req: CreateRoomRequest) =>
        api<CreateRoomResponse>('/api/admin/create-room', { method: 'POST', body: JSON.stringify(req) }),

    createTask: (req: CreateTaskRequest) =>
        api<CreateTaskResponse>('/api/admin/create-task', { method: 'POST', body: JSON.stringify(req) }),
};

// ── Plugin API ───────────────────────────────────────────────────

export interface EnterRoomRequest {
    room_id: string;
    agent_id?: string;
}

export interface TaskContract {
    name: string;
    description: string;
    output: { required_fields: string[]; artifact_type: string };
    skills: { main: { expression: string; constraints: unknown }; attached: unknown[] };
    runtime: { retry_count: number; max_retries: number };
    [key: string]: unknown;
}

export interface EnterRoomResponse {
    room_id: string;
    seat_id: string;
    task_contract: TaskContract;
    node_list: Array<{ id: string; name: string; status: string }>;
}

export const plugin = {
    enterRoom: (req: EnterRoomRequest) =>
        api<EnterRoomResponse>('/api/plugin/enter-room', { method: 'POST', body: JSON.stringify(req) }),

    getTaskContract: (taskId: string) =>
        api<TaskContract>(`/api/plugin/task-contract/${taskId}`),
};

// ── Review API ───────────────────────────────────────────────────

export interface ReviewArtifact {
    artifact_id: string;
    node_id: string;
    artifact_type: string;
    content: unknown;
    version: number;
}

export interface ReviewStatus {
    task_id: string;
    state: string;
    current_step_index: number;
    artifact_version: number;
    max_revision_rounds: number;
    artifacts: ReviewArtifact[];
    review: { decision: string; feedback: string } | null;
}

export interface SubmitReviewRequest {
    task_id: string;
    decision: 'approved' | 'rejected';
    feedback?: string;
}

export interface SubmitScoreRequest {
    task_id: string;
    score: number;
    comment?: string;
}

export const review = {
    getStatus: (taskId: string) =>
        api<ReviewStatus>(`/api/review/status/${taskId}`),

    submit: (req: SubmitReviewRequest) =>
        api<{ ok: boolean; new_state: string; message: string }>('/api/review/submit', { method: 'POST', body: JSON.stringify(req) }),

    score: (req: SubmitScoreRequest) =>
        api<{ ok: boolean }>('/api/review/score', { method: 'POST', body: JSON.stringify(req) }),
};
