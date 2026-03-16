import React, { useState, useCallback } from 'react';
import { useParams, Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
    DoorOpen, ArrowRight, Plus, Layers, Box, Wrench,
    FileText, FolderOpen, HardDrive, RefreshCw, Activity, ClipboardCheck
} from 'lucide-react';
import { admin, pixel } from '../api/client';
import type { PixelRoomLayout, PixelRoomState, PixelZone } from '../api/types';
import { useApi } from '../hooks/useApi';
import { StateBadge } from './shared/StateBadge';
import { ArtifactCard } from './shared/ArtifactViewer';

const NODE_TYPE_STYLE: Record<string, { bg: string; color: string }> = {
    alignment:  { bg: 'rgba(99,102,241,0.12)', color: '#6366f1' },
    production: { bg: 'rgba(245,158,11,0.12)', color: '#f59e0b' },
    validation: { bg: 'rgba(16,185,129,0.12)', color: '#10b981' },
    acceptance: { bg: 'rgba(239,68,68,0.12)',   color: '#ef4444' },
};

const RoomDetail: React.FC = () => {
    const { i18n } = useTranslation();
    const { roomId } = useParams<{ roomId: string }>();
    const isZh = i18n.language?.startsWith('zh');

    const layoutFetcher = useCallback(() => pixel.getRoomLayout(roomId!), [roomId]);
    const stateFetcher = useCallback(() => pixel.getRoomState(roomId!), [roomId]);

    const { data: layout, loading: layoutLoading, error: layoutError } = useApi<PixelRoomLayout>(layoutFetcher, [roomId]);
    const { data: roomState, loading: stateLoading, refresh: refreshState } = useApi<PixelRoomState>(stateFetcher, [roomId]);

    // Task creation — intent-based
    const [showCreate, setShowCreate] = useState(false);
    const [intent, setIntent] = useState('');
    const [creating, setCreating] = useState(false);
    const [newTaskId, setNewTaskId] = useState('');
    const [error, setError] = useState('');

    const handleCreateTask = async (e: React.FormEvent) => {
        e.preventDefault();
        if (!roomId || !intent.trim()) return;
        setError('');
        setCreating(true);
        try {
            const res = await admin.createTask({
                room_id: roomId,
                input: { intent: intent.trim() },
            });
            setNewTaskId(res.task_id);
            setShowCreate(false);
            setIntent('');
            refreshState();
        } catch (e: any) {
            setError(e.message);
        } finally {
            setCreating(false);
        }
    };

    if (layoutLoading || stateLoading) {
        return (
            <div className="page-container">
                <div className="glass-panel" style={{ padding: '3rem', textAlign: 'center' }}>
                    <RefreshCw size={32} className="spin" style={{ marginBottom: '1rem', color: 'var(--accent-indigo)' }} />
                    <p>{isZh ? '加载中...' : 'Loading...'}</p>
                </div>
            </div>
        );
    }

    if (layoutError || !layout) {
        return (
            <div className="page-container">
                <div className="glass-panel" style={{ padding: '3rem', textAlign: 'center' }}>
                    <DoorOpen size={48} style={{ color: 'var(--text-muted)', marginBottom: '1rem' }} />
                    <h2>{isZh ? '未找到房间' : 'Room Not Found'}</h2>
                    <p style={{ color: 'var(--text-secondary)' }}>{roomId}</p>
                    <Link to="/rooms" className="btn btn-secondary" style={{ marginTop: '1rem' }}>
                        {isZh ? '返回房间列表' : 'Back to Rooms'}
                    </Link>
                </div>
            </div>
        );
    }

    return (
        <div className="page-container">
            {/* Breadcrumb + Header */}
            <div className="page-header">
                <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: '0.25rem' }}>
                    <Link to="/rooms" style={{ color: 'var(--text-muted)', fontSize: '0.85rem', textDecoration: 'none' }}>
                        {isZh ? '执行空间' : 'Rooms'}
                    </Link>
                    <span style={{ color: 'var(--text-muted)' }}>/</span>
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <h1 className="page-title">
                        <DoorOpen size={30} style={{ verticalAlign: 'middle', marginRight: '0.5rem', color: 'var(--accent-indigo)' }} />
                        {layout.name}
                    </h1>
                    <button className="btn btn-secondary" style={{ padding: '0.5rem 0.8rem' }} onClick={refreshState}>
                        <RefreshCw size={14} /> {isZh ? '刷新' : 'Refresh'}
                    </button>
                </div>
            </div>

            {/* Room Info */}
            <div className="glass-panel" style={{ padding: '1.25rem 1.5rem', marginBottom: '1.5rem' }}>
                <div className="kv-grid">
                    <div className="kv-item"><span className="kv-label">Room ID</span><code className="kv-value">{layout.room_id}</code></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '工作流类型' : 'Workflow'}</span><code className="kv-value">{layout.workflow_type}</code></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '状态' : 'State'}</span><StateBadge state={layout.state} isZh={isZh} fontSize="0.75rem" /></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '画布尺寸' : 'Canvas'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{layout.width} x {layout.height}</span></div>
                </div>
            </div>

            {/* Live Task State */}
            {roomState?.task && (
                <div className="glass-panel" style={{ padding: '1.5rem', marginBottom: '1.5rem', borderLeft: '3px solid var(--accent-indigo)' }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '0.75rem' }}>
                        <h2 className="panel-title" style={{ margin: 0 }}><Activity size={20} /> {isZh ? '当前任务' : 'Active Task'}</h2>
                        <StateBadge state={roomState.task.state} isZh={isZh} />
                    </div>
                    <div className="kv-grid" style={{ gap: '0.5rem' }}>
                        <div className="kv-item"><span className="kv-label">Task ID</span><code className="kv-value">{roomState.task.task_id}</code></div>
                        <div className="kv-item"><span className="kv-label">{isZh ? '当前节点' : 'Step'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{roomState.task.current_step_index + 1} / {roomState.task.step_count}</span></div>
                        <div className="kv-item"><span className="kv-label">{isZh ? '修订版本' : 'Revision'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>v{roomState.task.artifact_revision}</span></div>
                        <div className="kv-item"><span className="kv-label">{isZh ? '重试次数' : 'Retries'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{roomState.task.retry_count}</span></div>
                    </div>
                    {roomState.contract && (
                        <div style={{ marginTop: '0.75rem', padding: '0.75rem', background: 'rgba(0,0,0,0.15)', borderRadius: '8px' }}>
                            <div style={{ fontSize: '0.8rem', color: 'var(--text-muted)', marginBottom: '0.25rem' }}>{isZh ? '当前契约' : 'Contract'}</div>
                            <div style={{ fontWeight: 600 }}>{roomState.contract.name}</div>
                            <div style={{ fontSize: '0.85rem', color: 'var(--text-secondary)' }}>{roomState.contract.description}</div>
                            <div style={{ display: 'flex', gap: '0.35rem', flexWrap: 'wrap', marginTop: '0.5rem' }}>
                                {roomState.contract.required_fields.map(f => (
                                    <code key={f} className="node-meta-tag">{f}</code>
                                ))}
                            </div>
                        </div>
                    )}
                    {roomState.seat && (
                        <div style={{ marginTop: '0.5rem', fontSize: '0.85rem', color: 'var(--text-secondary)' }}>
                            Seat: <code>{roomState.seat.seat_id}</code> · Agent: {roomState.seat.agent_id || '(none)'} · {roomState.seat.state}
                        </div>
                    )}
                    <div style={{ marginTop: '0.75rem' }}>
                        <Link to={`/tasks/${roomState.task.task_id}`} className="btn btn-primary" style={{ padding: '0.4rem 0.8rem', fontSize: '0.85rem', marginRight: '0.5rem' }}>
                            {isZh ? '查看执行' : 'Monitor'} <ArrowRight size={14} />
                        </Link>
                        {roomState.task.state === 'pending_review' && (
                            <Link to={`/review/${roomState.task.task_id}`} className="btn btn-secondary" style={{ padding: '0.4rem 0.8rem', fontSize: '0.85rem' }}>
                                {isZh ? '审核' : 'Review'} <ArrowRight size={14} />
                            </Link>
                        )}
                    </div>
                </div>
            )}

            {/* Node Blueprint — Zones from Pixel API */}
            <div className="glass-panel" style={{ padding: '1.75rem', marginBottom: '1.5rem' }}>
                <h2 className="panel-title"><Layers size={20} /> {isZh ? '节点定义' : 'Node Blueprint'}</h2>
                <p style={{ color: 'var(--text-secondary)', fontSize: '0.85rem', marginBottom: '1.25rem' }}>
                    {isZh ? `${layout.zones.length} 个节点工位` : `${layout.zones.length} workflow zones`}
                </p>

                <div className="node-blueprint-list">
                    {layout.zones.map((zone: PixelZone) => {
                        const typeStyle = NODE_TYPE_STYLE[zone.node_type] || NODE_TYPE_STYLE.production;
                        const isCurrent = roomState?.task && roomState.task.current_step_index === zone.index;
                        return (
                            <div key={zone.step_id} className="node-blueprint-card" style={isCurrent ? { borderLeft: `3px solid ${typeStyle.color}` } : {}}>
                                <div className="node-blueprint-header">
                                    <div className="node-blueprint-index" style={{ background: typeStyle.bg, color: typeStyle.color }}>{zone.index + 1}</div>
                                    <div>
                                        <h3 className="node-blueprint-name">{zone.name}</h3>
                                        <span className="node-blueprint-skill"><Box size={12} /> {zone.node_type}{zone.is_final ? (isZh ? ' · 终检' : ' · final') : ''}</span>
                                    </div>
                                    <span className="badge" style={{ background: typeStyle.bg, color: typeStyle.color, marginLeft: 'auto', fontSize: '0.72rem' }}>
                                        {zone.furniture}
                                    </span>
                                </div>
                                <div className="node-blueprint-meta">
                                    <div>
                                        <span className="node-meta-label"><FileText size={12} /> {isZh ? '产出类型' : 'Artifact'}</span>
                                        <code className="node-meta-value">{zone.artifact_type}</code>
                                    </div>
                                    <div>
                                        <span className="node-meta-label"><FolderOpen size={12} /> {isZh ? '必填字段' : 'Required Fields'}</span>
                                        <div className="node-meta-tags">
                                            {zone.required_fields.map((f: string) => (
                                                <code key={f} className="node-meta-tag">{f}</code>
                                            ))}
                                        </div>
                                    </div>
                                </div>
                            </div>
                        );
                    })}
                </div>
            </div>

            {/* Room Tools */}
            {layout.tools.length > 0 && (
                <div className="glass-panel" style={{ padding: '1.75rem', marginBottom: '1.5rem' }}>
                    <h2 className="panel-title"><Wrench size={20} /> {isZh ? '工具库' : 'Tool Library'}</h2>
                    <div className="tool-grid">
                        {layout.tools.map((tool: string) => (
                            <div key={tool} className="tool-card">
                                <HardDrive size={16} style={{ color: 'var(--accent-blue)', flexShrink: 0 }} />
                                <div><span className="tool-name">{tool}</span></div>
                            </div>
                        ))}
                    </div>
                </div>
            )}

            {/* Review Banner */}
            {roomState?.task?.state === 'pending_review' && (
                <div className="glass-panel" style={{
                    padding: '1.5rem 2rem', marginBottom: '1.5rem',
                    borderLeft: '3px solid var(--accent-indigo)',
                    background: 'rgba(99,102,241,0.06)',
                }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem' }}>
                            <ClipboardCheck size={24} style={{ color: 'var(--accent-indigo)' }} />
                            <div>
                                <h3 style={{ margin: 0, fontSize: '1.05rem' }}>{isZh ? '等待审核' : 'Awaiting Review'}</h3>
                                <p style={{ margin: 0, fontSize: '0.85rem', color: 'var(--text-secondary)' }}>
                                    {isZh ? `${roomState.artifacts.length} 个制品已提交，可以开始审核。` : `${roomState.artifacts.length} artifacts submitted, ready for review.`}
                                </p>
                            </div>
                        </div>
                        <Link to={`/review/${roomState.task.task_id}`} className="btn btn-primary" style={{ padding: '0.6rem 1.2rem', fontSize: '0.95rem' }}>
                            {isZh ? '开始审核' : 'Start Review'} <ArrowRight size={16} />
                        </Link>
                    </div>
                </div>
            )}

            {/* Artifacts */}
            {roomState && roomState.artifacts.length > 0 && (
                <div className="glass-panel" style={{ padding: '1.75rem', marginBottom: '1.5rem' }}>
                    <h2 className="panel-title"><FileText size={20} /> {isZh ? '制品' : 'Artifacts'} ({roomState.artifacts.length})</h2>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '0.75rem' }}>
                        {roomState.artifacts.map(a => (
                            <ArtifactCard
                                key={a.artifact_id}
                                artifact={{ artifact_id: a.artifact_id, node_id: a.node_id, artifact_type: a.artifact_type, version: a.version, content: a.content }}
                                nodeName={a.node_id}
                                isZh={isZh}
                            />
                        ))}
                    </div>
                </div>
            )}

            {/* Create Task */}
            <div className="glass-panel" style={{ padding: '1.75rem' }}>
                {!showCreate && !newTaskId && (
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <div>
                            <h2 className="panel-title" style={{ margin: 0 }}><Plus size={20} /> {isZh ? '发布任务' : 'New Task'}</h2>
                            <p style={{ color: 'var(--text-muted)', fontSize: '0.82rem', margin: '0.25rem 0 0' }}>
                                {isZh ? '描述你要完成的事情，系统会自动编排执行。' : 'Describe what you need done. The system handles the rest.'}
                            </p>
                        </div>
                        <button className="btn btn-primary" style={{ padding: '0.5rem 1rem', fontSize: '0.85rem' }} onClick={() => setShowCreate(true)}>
                            <Plus size={14} /> {isZh ? '发布' : 'Create'}
                        </button>
                    </div>
                )}

                {showCreate && (
                    <form onSubmit={handleCreateTask}>
                        <h2 className="panel-title" style={{ marginBottom: '0.75rem' }}><Plus size={20} /> {isZh ? '发布任务' : 'New Task'}</h2>
                        <div className="form-group" style={{ marginBottom: '1rem' }}>
                            <label className="form-label" style={{ fontSize: '0.8rem' }}>{isZh ? '任务意图' : 'What do you need?'}</label>
                            <textarea
                                className="form-input"
                                style={{ padding: '0.75rem 1rem', minHeight: '100px', resize: 'vertical', fontFamily: 'inherit', lineHeight: 1.6 }}
                                placeholder={isZh
                                    ? '例如：写一篇关于 FastAPI + Cloudflare Workers 部署的 SEO 文章，目标 3000 字，面向全栈开发者...'
                                    : 'e.g., Write an SEO article about deploying FastAPI on Cloudflare Workers, ~3000 words, targeting full-stack developers...'}
                                value={intent}
                                onChange={e => setIntent(e.target.value)}
                                required
                            />
                        </div>
                        <div style={{ display: 'flex', gap: '0.75rem', alignItems: 'center' }}>
                            <button type="submit" className="btn btn-primary" style={{ padding: '0.5rem 1.2rem', fontSize: '0.9rem' }} disabled={creating || !intent.trim()}>
                                {creating ? <RefreshCw size={14} className="spin" /> : <ArrowRight size={14} />}
                                {isZh ? '发布任务' : 'Submit'}
                            </button>
                            <button type="button" className="btn btn-secondary" style={{ padding: '0.5rem 1rem', fontSize: '0.85rem' }} onClick={() => { setShowCreate(false); setError(''); }}>
                                {isZh ? '取消' : 'Cancel'}
                            </button>
                        </div>
                        {error && <p style={{ color: 'var(--accent-pink)', marginTop: '0.75rem', fontSize: '0.85rem' }}>{error}</p>}
                    </form>
                )}

                {newTaskId && (
                    <div style={{ background: 'rgba(16,185,129,0.08)', borderRadius: '10px', padding: '1rem 1.25rem', border: '1px solid rgba(16,185,129,0.2)', display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '0.75rem' }}>
                        <div>
                            <span style={{ color: '#10b981', fontWeight: 600 }}>{isZh ? '任务已发布' : 'Task Created'}</span>
                            <code style={{ color: 'var(--accent-blue)', marginLeft: '0.5rem', fontSize: '0.85rem' }}>{newTaskId}</code>
                        </div>
                        <div style={{ display: 'flex', gap: '0.5rem' }}>
                            <Link to={`/tasks/${newTaskId}`} className="btn btn-primary" style={{ padding: '0.4rem 0.8rem', fontSize: '0.82rem' }}>
                                {isZh ? '查看执行' : 'Monitor'} <ArrowRight size={14} />
                            </Link>
                            <button className="btn btn-secondary" style={{ padding: '0.4rem 0.8rem', fontSize: '0.82rem' }} onClick={() => { setNewTaskId(''); setShowCreate(false); }}>
                                {isZh ? '继续发布' : 'New Task'}
                            </button>
                        </div>
                    </div>
                )}
            </div>
        </div>
    );
};

export default RoomDetail;
