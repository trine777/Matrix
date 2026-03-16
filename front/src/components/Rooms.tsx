import React, { useState, useEffect, useCallback } from 'react';
import { useTranslation } from 'react-i18next';
import { DoorOpen, Plus, Key, FileText, ArrowRight, RefreshCw } from 'lucide-react';
import { admin, pixel } from '../api/client';
import type { CreateRoomResponse, PixelRoom } from '../api/client';
import { Link } from 'react-router-dom';
import { StateBadge } from './shared/StateBadge';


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

    // Dynamic room list from Pixel API
    const [rooms, setRooms] = useState<PixelRoom[]>([]);
    const [roomsLoading, setRoomsLoading] = useState(false);

    const fetchRooms = useCallback(async () => {
        setRoomsLoading(true);
        try {
            const items = await pixel.listRooms();
            setRooms(items);
        } catch { /* skip */ }
        setRoomsLoading(false);
    }, []);

    useEffect(() => { fetchRooms(); }, [fetchRooms]);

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

            {/* Room Cards */}
            {roomsLoading && rooms.length === 0 && (
                <div className="glass-panel" style={{ padding: '2rem', textAlign: 'center', marginBottom: '2rem' }}>
                    <RefreshCw size={24} className="spin" style={{ color: 'var(--accent-indigo)' }} />
                </div>
            )}

            {rooms.length > 0 && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '1rem', marginBottom: '2rem' }}>
                    {rooms.map(room => (
                            <div key={room.room_id} className="glass-panel room-card" style={{ padding: '1.5rem' }}>
                                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', flexWrap: 'wrap', gap: '1rem' }}>
                                    <div style={{ flex: 1, minWidth: '280px' }}>
                                        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '0.5rem' }}>
                                            <DoorOpen size={20} style={{ color: 'var(--accent-indigo)' }} />
                                            <h3 style={{ fontSize: '1.1rem', margin: 0 }}>{room.name}</h3>
                                            <StateBadge state={room.state} isZh={isZh} />
                                        </div>
                                        <div className="kv-grid" style={{ gap: '0.5rem' }}>
                                            <div className="kv-item">
                                                <span className="kv-label">Room ID</span>
                                                <code className="kv-value">{room.room_id}</code>
                                            </div>
                                            <div className="kv-item">
                                                <span className="kv-label">{isZh ? '节点数' : 'Steps'}</span>
                                                <span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{room.step_count}</span>
                                            </div>
                                            <div className="kv-item">
                                                <span className="kv-label">{isZh ? '类型' : 'Type'}</span>
                                                <span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{room.workflow_type}</span>
                                            </div>
                                        </div>
                                    </div>
                                    <Link to={`/rooms/${room.room_id}`} className="btn btn-primary" style={{ padding: '0.5rem 1rem', fontSize: '0.85rem' }}>
                                        {isZh ? '进入房间' : 'Enter Room'} <ArrowRight size={14} />
                                    </Link>
                                </div>
                            </div>
                    ))}
                </div>
            )}

            {!roomsLoading && rooms.length === 0 && (
                <div className="glass-panel" style={{ padding: '2rem', textAlign: 'center', marginBottom: '2rem' }}>
                    <DoorOpen size={40} style={{ color: 'var(--text-muted)', marginBottom: '0.75rem' }} />
                    <p style={{ color: 'var(--text-secondary)' }}>
                        {isZh ? '暂无房间。使用下方表单或 Dashboard 的快速演示创建房间。' : 'No rooms yet. Create one below or use Quick Demo from the Dashboard.'}
                    </p>
                </div>
            )}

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
