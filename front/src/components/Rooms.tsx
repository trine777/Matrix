import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { DoorOpen, Plus, Key, FileText, ArrowRight, Activity, CheckCircle2 } from 'lucide-react';
import { admin } from '../api/client';
import type { CreateRoomResponse } from '../api/client';
import { Link } from 'react-router-dom';

// Default room data
const DEFAULT_ROOM = {
    room_id: 'room-7e3bd20ee65a',
    name: 'SEO 内容生产间',
    name_en: 'SEO Production Room',
    workflow_id: 'wf-seo-pipeline-v1',
    status: 'active',
    description: '3-node SEO content pipeline: Research → Writing → Review',
    description_zh: '3节点 SEO 内容管线：调研 → 写作 → 审核',
    created_at: '2026-03-08',
    tasks_completed: 12,
    tasks_running: 1,
};

const Rooms: React.FC = () => {
    const { t, i18n } = useTranslation();
    const isZh = i18n.language?.startsWith('zh');
    const [name, setName] = useState('');
    const [workflowId, setWorkflowId] = useState('');
    const [password, setPassword] = useState('');
    const [description, setDescription] = useState('');
    const [result, setResult] = useState<CreateRoomResponse | null>(null);
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(false);

    // Task creation
    const [showTaskForm, setShowTaskForm] = useState(false);
    const [taskRoomId, setTaskRoomId] = useState('');
    const [agentId, setAgentId] = useState('agent-default');
    const [reviewerId, setReviewerId] = useState('reviewer-default');
    const [taskResult, setTaskResult] = useState<string | null>(null);

    const handleCreateRoom = async (e: React.FormEvent) => {
        e.preventDefault();
        setLoading(true);
        setError('');
        try {
            const res = await admin.createRoom({ name, workflow_id: workflowId, password, description });
            setResult(res);
            setTaskRoomId(res.room_id);
        } catch (e: any) {
            setError(e.message);
        } finally {
            setLoading(false);
        }
    };

    const handleCreateTask = async (e: React.FormEvent) => {
        e.preventDefault();
        setError('');
        try {
            const res = await admin.createTask({
                room_id: taskRoomId,
                agent_id: agentId,
                reviewer_id: reviewerId,
            });
            setTaskResult(res.task_id);
        } catch (e: any) {
            setError(e.message);
        }
    };

    return (
        <div className="page-container">
            <div className="page-header">
                <h1 className="page-title"><DoorOpen size={32} style={{ verticalAlign: 'middle', marginRight: '0.5rem' }} />{t('rooms.title')}</h1>
                <p className="page-subtitle">{t('rooms.subtitle')}</p>
            </div>

            {/* Default Room Card */}
            <div className="glass-panel room-card" style={{ padding: '1.75rem', marginBottom: '2rem' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', flexWrap: 'wrap', gap: '1rem' }}>
                    <div style={{ flex: 1, minWidth: '280px' }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '0.75rem' }}>
                            <DoorOpen size={22} style={{ color: 'var(--accent-indigo)' }} />
                            <h2 style={{ fontSize: '1.25rem', margin: 0 }}>{isZh ? DEFAULT_ROOM.name : DEFAULT_ROOM.name_en}</h2>
                            <span className="badge" style={{ background: 'rgba(16, 185, 129, 0.15)', color: '#10b981' }}>
                                <CheckCircle2 size={12} /> {isZh ? '运行中' : 'Active'}
                            </span>
                        </div>
                        <p style={{ color: 'var(--text-secondary)', fontSize: '0.9rem', marginBottom: '1rem' }}>
                            {isZh ? DEFAULT_ROOM.description_zh : DEFAULT_ROOM.description}
                        </p>
                        <div className="kv-grid" style={{ gap: '0.75rem' }}>
                            <div className="kv-item">
                                <span className="kv-label">Room ID</span>
                                <code className="kv-value">{DEFAULT_ROOM.room_id}</code>
                            </div>
                            <div className="kv-item">
                                <span className="kv-label">{isZh ? '工作流' : 'Workflow'}</span>
                                <code className="kv-value">{DEFAULT_ROOM.workflow_id}</code>
                            </div>
                            <div className="kv-item">
                                <span className="kv-label">{isZh ? '已完成' : 'Completed'}</span>
                                <span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{DEFAULT_ROOM.tasks_completed} {isZh ? '个任务' : 'tasks'}</span>
                            </div>
                            <div className="kv-item">
                                <span className="kv-label">{isZh ? '进行中' : 'Running'}</span>
                                <span className="kv-value" style={{ background: 'transparent', padding: 0, color: 'var(--accent-indigo)' }}>
                                    <Activity size={14} style={{ verticalAlign: 'middle' }} /> {DEFAULT_ROOM.tasks_running}
                                </span>
                            </div>
                        </div>
                    </div>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '0.5rem' }}>
                        <Link to={`/rooms/${DEFAULT_ROOM.room_id}`} className="btn btn-primary" style={{ padding: '0.6rem 1.2rem', fontSize: '0.9rem' }}>
                            {isZh ? '进入房间' : 'Enter Room'} <ArrowRight size={14} />
                        </Link>
                        <span style={{ color: 'var(--text-muted)', fontSize: '0.75rem', textAlign: 'center' }}>
                            {isZh ? '创建于' : 'Created'} {DEFAULT_ROOM.created_at}
                        </span>
                    </div>
                </div>
            </div>

            <div className="content-grid">
                {/* Create Room Form */}
                <div className="glass-panel form-panel">
                    <h2 className="panel-title"><Plus size={20} /> {t('rooms.createRoom')}</h2>
                    <form onSubmit={handleCreateRoom}>
                        <div className="form-group">
                            <label className="form-label">{t('rooms.nameLabel')}</label>
                            <input className="form-input" style={{ paddingLeft: '1rem' }} value={name} onChange={e => setName(e.target.value)} placeholder={t('rooms.namePlaceholder')} required />
                        </div>
                        <div className="form-group">
                            <label className="form-label">{t('rooms.workflowLabel')}</label>
                            <input className="form-input" style={{ paddingLeft: '1rem' }} value={workflowId} onChange={e => setWorkflowId(e.target.value)} placeholder="wf-xxxxxxxx" required />
                        </div>
                        <div className="form-group">
                            <label className="form-label">{t('rooms.passwordLabel')}</label>
                            <input className="form-input" style={{ paddingLeft: '1rem' }} type="password" value={password} onChange={e => setPassword(e.target.value)} placeholder="••••••••" required />
                            <Key className="form-icon" size={18} />
                        </div>
                        <div className="form-group">
                            <label className="form-label">{t('rooms.descLabel')}</label>
                            <textarea className="form-input" style={{ paddingLeft: '1rem', minHeight: '80px', resize: 'vertical' }} value={description} onChange={e => setDescription(e.target.value)} placeholder={t('rooms.descPlaceholder')} />
                        </div>
                        <button type="submit" className="btn btn-primary" style={{ width: '100%' }} disabled={loading}>
                            {loading ? t('dashboard.loading') : t('rooms.createBtn')} <ArrowRight size={16} />
                        </button>
                    </form>
                </div>

                {/* Result */}
                <div>
                    {result && (
                        <div className="glass-panel result-panel" style={{ padding: '2rem', marginBottom: '1.5rem' }}>
                            <h3 style={{ color: 'var(--accent-blue)', marginBottom: '1rem' }}>✅ {t('rooms.created')}</h3>
                            <div className="kv-grid">
                                <div className="kv-item"><span className="kv-label">Room ID</span><code className="kv-value">{result.room_id}</code></div>
                                <div className="kv-item"><span className="kv-label">Plugin ID</span><code className="kv-value">{result.plugin_id}</code></div>
                                <div className="kv-item"><span className="kv-label">Seat ID</span><code className="kv-value">{result.seat_id}</code></div>
                            </div>
                            <button className="btn btn-secondary" style={{ marginTop: '1rem' }} onClick={() => setShowTaskForm(true)}>
                                <FileText size={16} /> {t('rooms.createTask')}
                            </button>
                        </div>
                    )}

                    {showTaskForm && (
                        <div className="glass-panel form-panel">
                            <h2 className="panel-title"><FileText size={20} /> {t('rooms.createTask')}</h2>
                            <form onSubmit={handleCreateTask}>
                                <div className="form-group">
                                    <label className="form-label">Room ID</label>
                                    <input className="form-input" style={{ paddingLeft: '1rem' }} value={taskRoomId} onChange={e => setTaskRoomId(e.target.value)} required />
                                </div>
                                <div className="form-group">
                                    <label className="form-label">Agent ID</label>
                                    <input className="form-input" style={{ paddingLeft: '1rem' }} value={agentId} onChange={e => setAgentId(e.target.value)} required />
                                </div>
                                <div className="form-group">
                                    <label className="form-label">Reviewer ID</label>
                                    <input className="form-input" style={{ paddingLeft: '1rem' }} value={reviewerId} onChange={e => setReviewerId(e.target.value)} required />
                                </div>
                                <button type="submit" className="btn btn-primary" style={{ width: '100%' }}>
                                    {t('rooms.submitTask')} <ArrowRight size={16} />
                                </button>
                            </form>
                            {taskResult && (
                                <div style={{ marginTop: '1rem' }}>
                                    <p style={{ color: 'var(--accent-blue)' }}>✅ Task ID: <code>{taskResult}</code></p>
                                    <Link to={`/tasks/${taskResult}`} className="btn btn-secondary" style={{ marginTop: '0.5rem' }}>
                                        {t('dashboard.viewTask')} <ArrowRight size={16} />
                                    </Link>
                                </div>
                            )}
                        </div>
                    )}

                    {error && (
                        <div className="glass-panel" style={{ padding: '1.5rem', borderColor: 'var(--accent-pink)' }}>
                            <p style={{ color: 'var(--accent-pink)' }}>❌ {error}</p>
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
};

export default Rooms;
