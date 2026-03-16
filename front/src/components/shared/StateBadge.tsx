import React from 'react';
import { CheckCircle2, Activity, AlertCircle, Circle } from 'lucide-react';

const STATE_COLORS: Record<string, string> = {
    success: '#10b981', completed: '#10b981', closed: '#10b981',
    running: 'var(--accent-indigo)', pending_review: 'var(--accent-indigo)',
    active: 'var(--accent-indigo)',
    failed: 'var(--accent-pink)',
    idle: 'var(--text-muted)',
};

const STATE_LABELS_ZH: Record<string, string> = {
    pending_review: '待审核', running: '执行中', success: '已通过',
    completed: '已完成', closed: '已关闭', failed: '失败',
    ready: '就绪', active: '运行中', idle: '空闲', waiting: '等待中',
    created: '已创建', archived: '已归档',
};

const STATE_LABELS_EN: Record<string, string> = {
    pending_review: 'Pending Review', running: 'Running', success: 'Approved',
    completed: 'Completed', closed: 'Closed', failed: 'Failed',
    ready: 'Ready', active: 'Active', idle: 'Idle', waiting: 'Waiting',
    created: 'Created', archived: 'Archived',
};

export function stateColor(state: string): string {
    return STATE_COLORS[state] || 'var(--text-muted)';
}

export function stateLabel(state: string, isZh: boolean): string {
    return (isZh ? STATE_LABELS_ZH : STATE_LABELS_EN)[state] || state;
}

export const StateIcon: React.FC<{ state: string; size?: number }> = ({ state, size = 16 }) => {
    const color = stateColor(state);
    if (['success', 'completed', 'closed'].includes(state)) return <CheckCircle2 size={size} style={{ color }} />;
    if (['running', 'pending_review', 'active'].includes(state)) return <Activity size={size} style={{ color }} />;
    if (state === 'failed') return <AlertCircle size={size} style={{ color }} />;
    return <Circle size={size} style={{ color }} />;
};

export const StateBadge: React.FC<{ state: string; isZh: boolean; fontSize?: string }> = ({ state, isZh, fontSize = '0.8rem' }) => {
    const color = stateColor(state);
    return (
        <span className="badge" style={{ background: `${color}22`, color, fontSize }}>
            <StateIcon state={state} size={14} /> {stateLabel(state, isZh)}
        </span>
    );
};
