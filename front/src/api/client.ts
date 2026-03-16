/**
 * Matrix API Client — typed wrappers for Pixel, Admin, Plugin, Review endpoints.
 */

import type {
    SetupDemoResponse, CreateRoomRequest, CreateRoomResponse,
    CreateTaskRequest, CreateTaskResponse,
    EnterRoomRequest, EnterRoomResponse, TaskContract,
    ReviewStatus, SubmitReviewRequest, SubmitScoreRequest,
    PixelRoom, PixelRoomLayout, PixelRoomState, SkillSummary, OrganNail,
} from './types';

export type {
    SetupDemoResponse, CreateRoomRequest, CreateRoomResponse,
    CreateTaskRequest, CreateTaskResponse,
    EnterRoomRequest, EnterRoomResponse, TaskContract,
    ReviewStatus, SubmitReviewRequest, SubmitScoreRequest,
    PixelRoom, PixelRoomLayout, PixelRoomState, SkillSummary, OrganNail,
};
export type { ReviewArtifact } from './types';

const BASE_URL = import.meta.env.VITE_API_URL || 'http://localhost:8001';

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

// ── Pixel API (read-only, visual rendering) ──────────────────

export const pixel = {
    listRooms: () =>
        api<{ rooms: PixelRoom[] }>('/api/pixel/rooms').then(r => r.rooms),

    getRoomLayout: (roomId: string) =>
        api<PixelRoomLayout>(`/api/pixel/rooms/${roomId}`),

    getRoomState: (roomId: string) =>
        api<PixelRoomState>(`/api/pixel/rooms/${roomId}/state`),
};

// ── Admin API (mutations) ────────────────────────────────────

export const admin = {
    setupDemo: () =>
        api<SetupDemoResponse>('/api/admin/setup-demo', { method: 'POST' }),

    createRoom: (req: CreateRoomRequest) =>
        api<CreateRoomResponse>('/api/admin/create-room', { method: 'POST', body: JSON.stringify(req) }),

    createTask: (req: CreateTaskRequest) =>
        api<CreateTaskResponse>('/api/admin/create-task', { method: 'POST', body: JSON.stringify(req) }),

    listRooms: () =>
        api<Array<{ room_id: string; name: string }>>('/api/admin/list-rooms'),

    listSkills: () =>
        api<SkillSummary[]>('/api/admin/list-skills'),

    listRoomNails: (roomId: string) =>
        api<OrganNail[]>(`/api/admin/room-nails/${roomId}`),
};

// ── Plugin API ───────────────────────────────────────────────

export const plugin = {
    enterRoom: (req: EnterRoomRequest) =>
        api<EnterRoomResponse>('/api/plugin/enter-room', { method: 'POST', body: JSON.stringify(req) }),

    getTaskContract: (taskId: string) =>
        api<TaskContract>(`/api/plugin/task-contract/${taskId}`),
};

// ── Review API ───────────────────────────────────────────────

export const review = {
    getStatus: (taskId: string) =>
        api<ReviewStatus>(`/api/review/status/${taskId}`),

    submit: (req: SubmitReviewRequest) =>
        api<{ ok: boolean; new_state: string; message: string }>('/api/review/submit', { method: 'POST', body: JSON.stringify(req) }),

    score: (req: SubmitScoreRequest) =>
        api<{ ok: boolean }>('/api/review/score', { method: 'POST', body: JSON.stringify(req) }),
};
