import React, { useState } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Plus, Zap, Layers, ClipboardCheck, Activity, ArrowRight } from 'lucide-react';
import { admin } from '../api/client';
import type { SetupDemoResponse } from '../api/client';

const Dashboard: React.FC = () => {
    const { t } = useTranslation();
    const [demoResult, setDemoResult] = useState<SetupDemoResponse | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');

    const handleSetupDemo = async () => {
        setLoading(true);
        setError('');
        try {
            const res = await admin.setupDemo();
            setDemoResult(res);
        } catch (e: any) {
            setError(e.message);
        } finally {
            setLoading(false);
        }
    };

    return (
        <div className="page-container">
            <div className="page-header">
                <h1 className="page-title">{t('dashboard.title')}</h1>
                <p className="page-subtitle">{t('dashboard.subtitle')}</p>
            </div>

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

                <Link to="/workflows" className="glass-panel action-card" style={{ textDecoration: 'none', color: 'inherit' }}>
                    <Layers size={28} color="var(--accent-indigo)" />
                    <h3>{t('dashboard.workflows')}</h3>
                    <p>{t('dashboard.workflowsDesc')}</p>
                </Link>
            </div>

            {/* Demo Result */}
            {demoResult && (
                <div className="glass-panel result-panel" style={{ marginTop: '2rem', padding: '2rem' }}>
                    <h3 style={{ marginBottom: '1rem', color: 'var(--accent-blue)' }}>
                        ✅ {t('dashboard.demoCreated')}
                    </h3>
                    <div className="kv-grid">
                        <div className="kv-item">
                            <span className="kv-label">Room ID</span>
                            <code className="kv-value">{demoResult.room_id}</code>
                        </div>
                        <div className="kv-item">
                            <span className="kv-label">Task ID</span>
                            <code className="kv-value">{demoResult.task_id}</code>
                        </div>
                        <div className="kv-item">
                            <span className="kv-label">Workflow ID</span>
                            <code className="kv-value">{demoResult.workflow_id}</code>
                        </div>
                        <div className="kv-item">
                            <span className="kv-label">Password</span>
                            <code className="kv-value">{demoResult.password}</code>
                        </div>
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
                    <p style={{ color: 'var(--accent-pink)' }}>❌ {error}</p>
                </div>
            )}

            {/* Quick Links */}
            <div className="card-grid" style={{ marginTop: '2rem' }}>
                <Link to="/tasks" className="glass-panel stat-card" style={{ textDecoration: 'none', color: 'inherit' }}>
                    <Activity size={20} color="var(--accent-blue)" />
                    <span>{t('dashboard.taskMonitor')}</span>
                </Link>
                <Link to="/review" className="glass-panel stat-card" style={{ textDecoration: 'none', color: 'inherit' }}>
                    <ClipboardCheck size={20} color="var(--accent-purple)" />
                    <span>{t('dashboard.reviewQueue')}</span>
                </Link>
            </div>
        </div>
    );
};

export default Dashboard;
