import React, { useState, useEffect, useCallback } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Plus, Zap, Activity, ArrowRight, DoorOpen, ClipboardCheck, RefreshCw, Wrench, CheckCircle2, Layers, BarChart3 } from 'lucide-react';
import { admin, pixel } from '../api/client';
import type { SetupDemoResponse, PixelRoom, PixelRoomState } from '../api/types';
import { StateBadge, stateColor } from './shared/StateBadge';

const Dashboard: React.FC = () => {
    const { t, i18n } = useTranslation();
    const isZh = i18n.language?.startsWith('zh');
    const [demoResult, setDemoResult] = useState<SetupDemoResponse | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');

    const [rooms, setRooms] = useState<PixelRoom[]>([]);
    const [roomStates, setRoomStates] = useState<Map<string, PixelRoomState>>(new Map());
    const [roomsLoading, setRoomsLoading] = useState(false);
    const [skillCount, setSkillCount] = useState(0);

    const fetchRooms = useCallback(async () => {
        setRoomsLoading(true);
        try {
            const items = await pixel.listRooms();
            setRooms(items);
            // Fetch live state for each room
            const states = new Map<string, PixelRoomState>();
            const results = await Promise.allSettled(
                items.map(r => pixel.getRoomState(r.room_id))
            );
            results.forEach((res, i) => {
                if (res.status === 'fulfilled') states.set(items[i].room_id, res.value);
            });
            setRoomStates(states);
        } catch { /* skip */ }
        try {
            const skills = await admin.listSkills();
            setSkillCount(skills.length);
        } catch { /* skip */ }
        setRoomsLoading(false);
    }, []);

    useEffect(() => { fetchRooms(); }, [fetchRooms]);

    const handleSetupDemo = async () => {
        if (rooms.length > 0) {
            const msg = isZh
                ? `\u26a0\ufe0f \u521b\u5efa\u6f14\u793a\u73af\u5883\u4f1a\u6e05\u9664\u73b0\u6709\u7684 ${rooms.length} \u4e2a\u623f\u95f4\u53ca\u6240\u6709\u6570\u636e\u3002\u786e\u5b9a\u7ee7\u7eed\uff1f`
                : `Warning: Quick Demo will clear all existing data (${rooms.length} rooms). Continue?`;
            if (!window.confirm(msg)) return;
        }
        setLoading(true);
        setError('');
        try {
            const res = await admin.setupDemo();
            setDemoResult(res);
            fetchRooms();
        } catch (e: unknown) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setLoading(false);
        }
    };

    // ── Computed KPIs ──
    const totalRooms = rooms.length;
    const activeRooms = rooms.filter(r => r.state === 'active').length;
    const totalCompletedRuns = rooms.reduce((s, r) => s + r.completed_runs, 0);
    const activeTasks = Array.from(roomStates.values()).filter(s => s.task !== null).map(s => s.task!);
    const activeTaskCount = activeTasks.length;
    const activeTaskLink = activeTasks.length === 1 ? `/tasks/${activeTasks[0].task_id}` : '/tasks';

    return (
        <div className="page-container">
            <div className="page-header">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <div>
                        <h1 className="page-title">{isZh ? '\u9a7e\u9a76\u8231' : 'Cockpit'}</h1>
                        <p className="page-subtitle">{isZh ? '\u7cfb\u7edf\u5168\u5c40\u72b6\u6001\u4e00\u89c8' : 'System-wide status overview'}</p>
                    </div>
                    <button className="btn btn-secondary" style={{ padding: '0.5rem 0.8rem' }} onClick={fetchRooms}>
                        <RefreshCw size={14} className={roomsLoading ? 'spin' : ''} /> {isZh ? '\u5237\u65b0' : 'Refresh'}
                    </button>
                </div>
            </div>

            {/* KPI Strip */}
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(160px, 1fr))', gap: '1rem', marginBottom: '2rem' }}>
                <KpiCard icon={<DoorOpen size={20} />} color="var(--accent-blue)" value={totalRooms} label={isZh ? '\u623f\u95f4' : 'Rooms'} sub={activeRooms > 0 ? `${activeRooms} ${isZh ? '\u6d3b\u8dc3' : 'active'}` : undefined} to="/rooms" />
                <KpiCard icon={<Activity size={20} />} color="var(--accent-indigo)" value={activeTaskCount} label={isZh ? '\u8fdb\u884c\u4e2d\u4efb\u52a1' : 'Active Tasks'} to={activeTaskLink} />
                <KpiCard icon={<CheckCircle2 size={20} />} color="#10b981" value={totalCompletedRuns} label={isZh ? '\u5df2\u5b8c\u6210\u8fd0\u884c' : 'Completed Runs'} to="/rooms" />
                <KpiCard icon={<Wrench size={20} />} color="var(--accent-purple)" value={skillCount} label={isZh ? '\u6ce8\u518c\u6280\u80fd' : 'Skills'} to="/skills" />
            </div>

            {/* Room Cards — enriched with live task state */}
            {rooms.length > 0 && (
                <div style={{ marginBottom: '2rem' }}>
                    <h2 style={{ fontSize: '1.1rem', marginBottom: '1rem', color: 'var(--text-secondary)' }}>
                        <Layers size={18} style={{ verticalAlign: 'middle', marginRight: '0.4rem' }} />
                        {isZh ? '\u623f\u95f4\u603b\u89c8' : 'Room Overview'}
                    </h2>
                    <div className="card-grid">
                        {rooms.map(room => {
                            const rs = roomStates.get(room.room_id);
                            const task = rs?.task;
                            return (
                                <Link key={room.room_id} to={`/rooms/${room.room_id}`} className="glass-panel" style={{ padding: '1.5rem', textDecoration: 'none', color: 'inherit', transition: 'var(--transition-smooth)' }}>
                                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: '0.75rem' }}>
                                        <div>
                                            <h3 style={{ fontSize: '1.05rem', margin: 0 }}>{room.name}</h3>
                                            <code style={{ fontSize: '0.72rem', color: 'var(--text-muted)' }}>{room.room_id}</code>
                                        </div>
                                        <StateBadge state={room.state} isZh={isZh} fontSize="0.72rem" />
                                    </div>

                                    {/* Room meta */}
                                    <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr 1fr', gap: '0.5rem', fontSize: '0.82rem', marginBottom: task ? '0.75rem' : 0 }}>
                                        <MiniStat label={isZh ? '\u8282\u70b9' : 'Steps'} value={room.step_count} />
                                        <MiniStat label={isZh ? '\u7c7b\u578b' : 'Type'} value={room.workflow_type} />
                                        <MiniStat label={isZh ? '\u5b8c\u6210' : 'Runs'} value={room.completed_runs} />
                                    </div>

                                    {/* Live task progress */}
                                    {task && (
                                        <div style={{ borderTop: '1px solid var(--border-light)', paddingTop: '0.75rem' }}>
                                            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '0.4rem' }}>
                                                <code style={{ fontSize: '0.7rem', color: 'var(--accent-blue)' }}>{task.task_id}</code>
                                                <span className="badge" style={{ background: `${stateColor(task.state)}22`, color: stateColor(task.state), fontSize: '0.65rem' }}>
                                                    {task.state}
                                                </span>
                                            </div>
                                            <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                                                <div style={{ flex: 1, height: 4, borderRadius: 2, background: 'rgba(255,255,255,0.06)' }}>
                                                    <div style={{
                                                        width: `${task.step_count > 0 ? ((task.current_step_index + 1) / task.step_count) * 100 : 0}%`,
                                                        height: '100%', borderRadius: 2,
                                                        background: task.state === 'pending_review' ? 'var(--accent-indigo)' : 'var(--gradient-primary)',
                                                        transition: 'width 0.3s ease',
                                                    }} />
                                                </div>
                                                <span style={{ fontSize: '0.7rem', color: 'var(--text-muted)', whiteSpace: 'nowrap' }}>
                                                    {task.current_step_index + 1}/{task.step_count}
                                                </span>
                                            </div>
                                            {task.state === 'pending_review' && (
                                                <div style={{ marginTop: '0.5rem', fontSize: '0.75rem', color: 'var(--accent-indigo)', fontWeight: 600 }}>
                                                    <ClipboardCheck size={12} style={{ verticalAlign: 'middle', marginRight: '0.25rem' }} />
                                                    {isZh ? '\u7b49\u5f85\u5ba1\u6838' : 'Awaiting Review'}
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </Link>
                            );
                        })}
                    </div>
                </div>
            )}

            {/* Quick Actions */}
            <div className="card-grid">
                <div className="glass-panel action-card" onClick={handleSetupDemo} style={{ cursor: 'pointer' }}>
                    <Zap size={28} color="var(--accent-blue)" />
                    <h3>{t('dashboard.quickDemo')}</h3>
                    <p>{t('dashboard.quickDemoDesc')}</p>
                    {loading && <span className="badge badge-info">{t('dashboard.loading')}</span>}
                </div>

                <Link to="/rooms" className="glass-panel action-card" style={{ textDecoration: 'none', color: 'inherit' }}>
                    <Plus size={28} color="var(--accent-purple)" />
                    <h3>{t('dashboard.createRoom')}</h3>
                    <p>{t('dashboard.createRoomDesc')}</p>
                </Link>
            </div>

            {/* Demo Result */}
            {demoResult && (
                <div className="glass-panel" style={{ marginTop: '2rem', padding: '2rem' }}>
                    <h3 style={{ marginBottom: '1rem', color: 'var(--accent-blue)' }}>
                        {isZh ? '\u6f14\u793a\u73af\u5883\u5df2\u521b\u5efa' : 'Demo Created'}
                    </h3>
                    <div className="kv-grid">
                        {[
                            { label: 'Room ID', value: demoResult.room_id },
                            { label: 'Task ID', value: demoResult.task_id },
                            { label: 'Workflow ID', value: demoResult.workflow_id },
                            { label: 'Password', value: demoResult.password },
                        ].map(({ label, value }) => (
                            <div key={label} className="kv-item">
                                <span className="kv-label">{label}</span>
                                <code className="kv-value">{value}</code>
                            </div>
                        ))}
                    </div>
                    <div style={{ display: 'flex', gap: '1rem', marginTop: '1.5rem' }}>
                        <Link to={`/tasks/${demoResult.task_id}`} className="btn btn-primary" style={{ padding: '0.6rem 1.2rem' }}>
                            {t('dashboard.viewTask')} <ArrowRight size={16} />
                        </Link>
                        <Link to={`/review/${demoResult.task_id}`} className="btn btn-secondary" style={{ padding: '0.6rem 1.2rem' }}>
                            {t('dashboard.reviewTask')}
                        </Link>
                    </div>
                </div>
            )}

            {error && (
                <div className="glass-panel" style={{ marginTop: '1rem', padding: '1.5rem', borderColor: 'var(--accent-pink)' }}>
                    <p style={{ color: 'var(--accent-pink)' }}>{error}</p>
                </div>
            )}

            {/* Quick Links */}
            <div className="card-grid" style={{ marginTop: '2rem' }}>
                <Link to="/tasks" className="glass-panel stat-card" style={{ textDecoration: 'none', color: 'inherit' }}>
                    <Activity size={20} color="var(--accent-blue)" />
                    <span>{isZh ? '\u4efb\u52a1\u76d1\u63a7' : 'Task Monitor'}</span>
                </Link>
                <Link to="/skills" className="glass-panel stat-card" style={{ textDecoration: 'none', color: 'inherit' }}>
                    <Wrench size={20} color="var(--accent-indigo)" />
                    <span>{isZh ? '\u6280\u80fd\u6ce8\u518c' : 'Skills'}{skillCount > 0 ? ` (${skillCount})` : ''}</span>
                </Link>
                <Link to="/review" className="glass-panel stat-card" style={{ textDecoration: 'none', color: 'inherit' }}>
                    <ClipboardCheck size={20} color="var(--accent-purple)" />
                    <span>{isZh ? '\u5ba1\u6838\u961f\u5217' : 'Review Queue'}</span>
                </Link>
            </div>
        </div>
    );
};

// ── Sub-components ──

const KpiCard: React.FC<{ icon: React.ReactNode; color: string; value: number; label: string; sub?: string; to?: string }> = ({ icon, color, value, label, sub, to }) => {
    const content = (
        <>
            <div style={{ color, opacity: 0.9 }}>{icon}</div>
            <div>
                <div style={{ fontSize: '1.5rem', fontWeight: 700, fontFamily: "'Outfit', sans-serif", lineHeight: 1 }}>{value}</div>
                <div style={{ fontSize: '0.75rem', color: 'var(--text-muted)', fontWeight: 600, textTransform: 'uppercase', letterSpacing: '0.04em', marginTop: '0.15rem' }}>{label}</div>
                {sub && <div style={{ fontSize: '0.7rem', color, marginTop: '0.1rem' }}>{sub}</div>}
            </div>
        </>
    );
    const style: React.CSSProperties = { padding: '1.25rem 1.5rem', display: 'flex', alignItems: 'center', gap: '1rem', textDecoration: 'none', color: 'inherit', transition: 'var(--transition-smooth)', cursor: 'pointer' };
    return to
        ? <Link to={to} className="glass-panel stat-card" style={style}>{content}</Link>
        : <div className="glass-panel" style={style}>{content}</div>;
};

const MiniStat: React.FC<{ label: string; value: React.ReactNode }> = ({ label, value }) => (
    <div>
        <span style={{ color: 'var(--text-muted)', fontSize: '0.7rem', textTransform: 'uppercase', fontWeight: 600 }}>{label}</span>
        <div style={{ fontWeight: 600 }}>{value}</div>
    </div>
);

export default Dashboard;
