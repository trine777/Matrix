import React, { useState, useEffect } from 'react';
import { useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
    ClipboardCheck, ThumbsUp, ThumbsDown, Star, ArrowRight,
    RefreshCw, Package, Download, Eye, EyeOff, CheckCircle2, AlertCircle, Activity
} from 'lucide-react';
import { review } from '../api/client';
import type { ReviewStatus, ReviewArtifact } from '../api/client';

// ── Mock fallback data ───────────────────────────────────────────

const MOCK_DATA: Record<string, ReviewStatus> = {
    'task-52154f8dc800': {
        task_id: 'task-52154f8dc800',
        state: 'pending_review',
        current_step_index: 2,
        artifact_version: 1,
        max_revision_rounds: 3,
        artifacts: [
            {
                artifact_id: 'art-31450fb626b3', node_id: 'step-1', artifact_type: 'research_report', version: 1,
                content: {
                    keywords: ['AI agent IRR', 'agent ROI', 'agent成本分析', 'AI自动化产品', 'agent产品评估', 'agent投资回报', '智能体', 'AI agent市场', '产品化agent', 'agent SaaS', 'LLM产品ROI', 'agent运营成本'],
                    search_volume: 'avg 4,200/mo', difficulty: 'medium',
                    recommendations: '主攻 5 个长尾词，结合案例数据增强 E-E-A-T'
                }
            },
            {
                artifact_id: 'art-de2c20e3ec02', node_id: 'step-2', artifact_type: 'article_draft', version: 1,
                content: {
                    title: 'AI Agent产品IRR分析指南：如何量化智能体的投资回报率',
                    word_count: 2847,
                    meta_description: '全面解析AI Agent产品的IRR（内部收益率）计算方法，覆盖成本结构、收益模型与实战案例。',
                    body: '# AI Agent产品IRR分析指南\n\n## 引言\nAI Agent（智能体）正在重塑企业的自动化格局...\n\n## 1. 什么是 AI Agent 的 IRR\nIRR（内部收益率）是衡量投资回报的核心指标...\n\n## 2. 成本结构分析\n### 2.1 LLM API 调用成本\n- Token 消耗 × 单价\n- 平均每个任务消耗 2,000-5,000 tokens\n\n### 2.2 基础设施成本\n- 服务器 / 容器运行费用\n- 存储与带宽\n\n## 3. 收益模型\n### 3.1 直接节省\n- 人力替代: ¥8,000-15,000/月/人\n- 效率提升: 3-10x\n\n### 3.2 间接价值\n- 24/7 可用性\n- 一致性保障\n\n## 4. IRR 计算实例\n| 指标 | 值 |\n|------|----|  \n| 初始投入 | ¥50,000 |\n| 月运营成本 | ¥3,000 |\n| 月收益 | ¥12,000 |\n| 12个月 IRR | 156% |\n\n## 5. 结论\n通过系统化的成本-收益分析，AI Agent 产品的 IRR 通常在 80%-200% 之间...'
                }
            },
            {
                artifact_id: 'art-f9a3c2e10d87', node_id: 'step-3', artifact_type: 'final_article', version: 1,
                content: { approved_content: '(awaiting review)', review_score: '-', reviewer_feedback: '-' }
            },
        ],
        review: null,
    },
    'task-a1b2c3d4e5f6': {
        task_id: 'task-a1b2c3d4e5f6',
        state: 'success',
        current_step_index: 2,
        artifact_version: 1,
        max_revision_rounds: 3,
        artifacts: [
            { artifact_id: 'art-000001', node_id: 'step-1', artifact_type: 'research_report', version: 1, content: { keywords: ['家庭清洁', '清洁产品选购', '家居清洁指南'], search_volume: 'avg 3,100/mo', difficulty: 'low', recommendations: '偏向信息型搜索意图' } },
            { artifact_id: 'art-000002', node_id: 'step-2', artifact_type: 'article_draft', version: 1, content: { title: '家庭清洁产品选购指南', word_count: 2102, meta_description: '实用的家庭清洁产品选购建议', body: '# 家庭清洁产品选购指南\n\n清洁产品的选择直接影响家居环境质量...' } },
            { artifact_id: 'art-000003', node_id: 'step-3', artifact_type: 'final_article', version: 1, content: { approved_content: '✓', review_score: '8.5', reviewer_feedback: 'Publication ready.' } },
        ],
        review: { decision: 'approved', feedback: 'Publication ready. Score: 8.5/10' },
    },
};

// ── Helpers ──────────────────────────────────────────────────────

const NODE_NAMES: Record<string, { en: string; zh: string }> = {
    'step-1': { en: 'Keyword Research', zh: '关键词调研' },
    'step-2': { en: 'Content Writing', zh: '内容撰写' },
    'step-3': { en: 'Quality Review', zh: '质量审核' },
};

function downloadArtifact(art: ReviewArtifact) {
    const content = typeof art.content === 'string' ? art.content : JSON.stringify(art.content, null, 2);
    const blob = new Blob([content], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${art.artifact_id}_v${art.version}.json`;
    a.click();
    URL.revokeObjectURL(url);
}

function downloadAllArtifacts(artifacts: ReviewArtifact[]) {
    const all = artifacts.map(a => ({
        artifact_id: a.artifact_id,
        node_id: a.node_id,
        artifact_type: a.artifact_type,
        version: a.version,
        content: a.content,
    }));
    const blob = new Blob([JSON.stringify(all, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `all_artifacts.json`;
    a.click();
    URL.revokeObjectURL(url);
}

// ── Component ────────────────────────────────────────────────────

const ReviewDashboard: React.FC = () => {
    const { t, i18n } = useTranslation();
    const { taskId } = useParams<{ taskId: string }>();
    const isZh = i18n.language?.startsWith('zh');

    const [status, setStatus] = useState<ReviewStatus | null>(null);
    const [error, setError] = useState('');
    const [loading, setLoading] = useState(false);
    const [dataSource, setDataSource] = useState<'api' | 'mock' | ''>('');
    const [feedback, setFeedback] = useState('');
    const [score, setScore] = useState(5);
    const [comment, setComment] = useState('');
    const [actionResult, setActionResult] = useState('');
    const [expandedContent, setExpandedContent] = useState<Set<string>>(new Set());

    const toggleContent = (artId: string) => {
        setExpandedContent(prev => {
            const next = new Set(prev);
            next.has(artId) ? next.delete(artId) : next.add(artId);
            return next;
        });
    };

    const fetchStatus = async () => {
        if (!taskId) return;
        setLoading(true);
        setError('');
        try {
            const s = await review.getStatus(taskId);
            setStatus(s);
            setDataSource('api');
        } catch {
            const mock = MOCK_DATA[taskId];
            if (mock) {
                setStatus(mock);
                setDataSource('mock');
            } else {
                setError(isZh ? `未找到任务: ${taskId}` : `Task not found: ${taskId}`);
                setDataSource('');
            }
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => { fetchStatus(); }, [taskId]);

    const handleDecision = async (decision: 'approved' | 'rejected') => {
        if (!taskId) return;
        setActionResult('');
        if (dataSource === 'mock') {
            if (decision === 'approved') {
                setStatus(prev => prev ? { ...prev, state: 'success', review: { decision: 'approved', feedback: feedback || 'Approved by reviewer' } } : null);
                setActionResult(isZh ? '✅ 已通过（模拟）' : '✅ Approved (mock)');
            } else {
                if (!feedback.trim()) {
                    setActionResult(isZh ? '❌ 驳回需要提供反馈' : '❌ Feedback required for rejection');
                    return;
                }
                setStatus(prev => prev ? { ...prev, state: 'running', artifact_version: prev.artifact_version + 1, review: { decision: 'rejected', feedback } } : null);
                setActionResult(isZh ? '🔄 已驳回，返回修订（模拟）' : '🔄 Rejected, sent back for revision (mock)');
            }
            return;
        }
        try {
            const res = await review.submit({ task_id: taskId, decision, feedback: feedback || undefined });
            setActionResult(`${decision === 'approved' ? '✅' : '🔄'} ${res.message || res.new_state}`);
            fetchStatus();
        } catch (e: any) {
            setActionResult(`❌ ${e.message}`);
        }
    };

    const handleScore = async (e: React.FormEvent) => {
        e.preventDefault();
        if (!taskId) return;
        if (dataSource === 'mock') {
            setStatus(prev => prev ? { ...prev, state: 'closed' } : null);
            setActionResult(isZh ? `⭐ 评分 ${score} 已提交（模拟）` : `⭐ Score ${score} submitted (mock)`);
            return;
        }
        try {
            await review.score({ task_id: taskId, score, comment: comment || undefined });
            setActionResult(`⭐ Score ${score} submitted`);
            fetchStatus();
        } catch (e: any) {
            setActionResult(`❌ ${(e as Error).message}`);
        }
    };

    const stateColor = (s: string) => {
        if (s === 'success' || s === 'closed') return '#10b981';
        if (s === 'pending_review') return 'var(--accent-purple)';
        if (s === 'running') return 'var(--accent-indigo)';
        return 'var(--accent-pink)';
    };

    const stateLabel = (s: string) => {
        const map: Record<string, string> = isZh
            ? { pending_review: '待审核', running: '修订中', success: '已通过', closed: '已关闭', failed: '失败' }
            : { pending_review: 'Pending Review', running: 'Revising', success: 'Approved', closed: 'Closed', failed: 'Failed' };
        return map[s] || s;
    };

    // ── No taskId: show lookup form ──
    if (!taskId) {
        return (
            <div className="page-container">
                <div className="page-header">
                    <h1 className="page-title"><ClipboardCheck size={32} style={{ verticalAlign: 'middle', marginRight: '0.5rem' }} />{t('reviewDash.title')}</h1>
                </div>
                <div className="glass-panel form-panel" style={{ maxWidth: '600px' }}>
                    <ReviewIdForm />
                </div>
            </div>
        );
    }

    return (
        <div className="page-container">
            {/* ═══ Header ═══ */}
            <div className="page-header">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap' }}>
                        <h1 className="page-title" style={{ margin: 0 }}>
                            <ClipboardCheck size={30} style={{ verticalAlign: 'middle', marginRight: '0.5rem' }} />
                            {t('reviewDash.title')}
                        </h1>
                        {status && (
                            <span className="badge" style={{ background: `${stateColor(status.state)}22`, color: stateColor(status.state), fontSize: '0.85rem', padding: '0.3rem 0.7rem' }}>
                                {status.state === 'pending_review' && <Activity size={14} style={{ marginRight: '0.25rem' }} />}
                                {status.state === 'success' && <CheckCircle2 size={14} style={{ marginRight: '0.25rem' }} />}
                                {status.state === 'running' && <RefreshCw size={14} style={{ marginRight: '0.25rem' }} />}
                                {stateLabel(status.state)}
                            </span>
                        )}
                        {dataSource === 'mock' && (
                            <span className="badge" style={{ background: 'rgba(255,152,0,0.12)', color: '#ff9800', fontSize: '0.72rem' }}>
                                ⚠ Mock
                            </span>
                        )}
                        {dataSource === 'api' && (
                            <span className="badge" style={{ background: 'rgba(16,185,129,0.12)', color: '#10b981', fontSize: '0.72rem' }}>
                                ✓ Live
                            </span>
                        )}
                    </div>
                    <button className="btn btn-secondary" style={{ padding: '0.4rem 0.8rem', fontSize: '0.85rem' }} onClick={fetchStatus}>
                        <RefreshCw size={14} className={loading ? 'spin' : ''} />
                    </button>
                </div>
                <p className="page-subtitle" style={{ margin: '0.25rem 0 0 0' }}>Task: <code>{taskId}</code>
                    {status && <> · v{status.artifact_version} · {isZh ? `最大修订 ${status.max_revision_rounds} 轮` : `Max ${status.max_revision_rounds} revisions`}</>}
                </p>
            </div>

            {error && (
                <div className="glass-panel" style={{ padding: '1.5rem', borderColor: 'var(--accent-pink)', marginBottom: '1.5rem' }}>
                    <p style={{ color: 'var(--accent-pink)', margin: 0 }}>❌ {error}</p>
                </div>
            )}

            {status && (
                <>
                    {/* ═══ 1. Review Decision — shows current decision state ═══ */}
                    {status.review && (
                        <div className="glass-panel" style={{
                            padding: '1.5rem 2rem', marginBottom: '1.5rem',
                            borderLeft: `3px solid ${status.review.decision === 'approved' ? '#10b981' : 'var(--accent-pink)'}`
                        }}>
                            <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: '0.5rem' }}>
                                {status.review.decision === 'approved'
                                    ? <><ThumbsUp size={18} style={{ color: '#10b981' }} /> <span style={{ fontWeight: 700, color: '#10b981', fontSize: '1.05rem' }}>{isZh ? '审核通过' : 'Approved'}</span></>
                                    : <><ThumbsDown size={18} style={{ color: 'var(--accent-pink)' }} /> <span style={{ fontWeight: 700, color: 'var(--accent-pink)', fontSize: '1.05rem' }}>{isZh ? '审核驳回' : 'Rejected'}</span></>
                                }
                            </div>
                            <p style={{ margin: 0, color: 'var(--text-secondary)', fontSize: '0.95rem', lineHeight: 1.6 }}>
                                "{status.review.feedback}"
                            </p>
                        </div>
                    )}

                    {/* ═══ 2. Submitted Artifacts — the content being reviewed ═══ */}
                    {status.artifacts.length > 0 && (
                        <div className="glass-panel" style={{ padding: '2rem', marginBottom: '1.5rem' }}>
                            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1rem' }}>
                                <h2 className="panel-title" style={{ margin: 0 }}>{isZh ? '提交的制品' : 'Submitted Artifacts'}</h2>
                                <button className="btn btn-secondary" style={{ padding: '0.3rem 0.6rem', fontSize: '0.72rem' }} onClick={() => downloadAllArtifacts(status.artifacts)}>
                                    <Download size={12} /> {isZh ? '全部下载' : 'Download All'}
                                </button>
                            </div>
                            <div style={{ display: 'flex', flexDirection: 'column', gap: '1rem' }}>
                                {status.artifacts.map((art: ReviewArtifact) => {
                                    const showContent = expandedContent.has(art.artifact_id);
                                    const content = art.content;
                                    const isObj = typeof content === 'object' && content !== null;
                                    const fields = isObj ? Object.entries(content as Record<string, unknown>) : [];
                                    const nodeName = NODE_NAMES[art.node_id];

                                    return (
                                        <div key={art.artifact_id} className="exec-artifact">
                                            {/* Header */}
                                            <div className="exec-artifact-header">
                                                <Package size={14} style={{ color: 'var(--accent-blue)' }} />
                                                <span style={{ fontWeight: 600, fontSize: '0.9rem' }}>
                                                    {nodeName ? (isZh ? nodeName.zh : nodeName.en) : art.node_id}
                                                </span>
                                                <code style={{ fontSize: '0.72rem', color: 'var(--text-muted)' }}>{art.artifact_id}</code>
                                                <span className="badge" style={{ background: 'rgba(99,102,241,0.12)', color: 'var(--accent-indigo)', fontSize: '0.7rem' }}>
                                                    v{art.version} · {art.artifact_type}
                                                </span>
                                                <div style={{ marginLeft: 'auto', display: 'flex', gap: '0.35rem' }}>
                                                    <button className="btn btn-secondary" style={{ padding: '0.25rem 0.5rem', fontSize: '0.72rem' }}
                                                        onClick={() => toggleContent(art.artifact_id)}>
                                                        {showContent ? <><EyeOff size={12} /> {isZh ? '收起' : 'Hide'}</> : <><Eye size={12} /> {isZh ? '查看内容' : 'View'}</>}
                                                    </button>
                                                    <button className="btn btn-secondary" style={{ padding: '0.25rem 0.5rem', fontSize: '0.72rem' }}
                                                        onClick={() => downloadArtifact(art)}>
                                                        <Download size={12} /> {isZh ? '下载' : 'Download'}
                                                    </button>
                                                </div>
                                            </div>

                                            {/* Field Summary */}
                                            {isObj && !showContent && (
                                                <div className="exec-artifact-fields">
                                                    {fields.map(([key, val]) => (
                                                        <div key={key} className="exec-field">
                                                            <span className="exec-field-key">{key}</span>
                                                            <span className="exec-field-val">{
                                                                typeof val === 'string' ? (val.length > 80 ? val.slice(0, 80) + '...' : val)
                                                                    : Array.isArray(val) ? `[${(val as string[]).length} items]`
                                                                        : String(val)
                                                            }</span>
                                                        </div>
                                                    ))}
                                                </div>
                                            )}

                                            {/* Full Content */}
                                            {showContent && (
                                                <div className="artifact-content-viewer">
                                                    {isObj ? fields.map(([key, val]) => (
                                                        <div key={key} className="artifact-content-field">
                                                            <div className="artifact-content-key">{key}</div>
                                                            <div className="artifact-content-val">
                                                                {Array.isArray(val) ? (
                                                                    <div className="artifact-tags">
                                                                        {(val as string[]).map((item, i) => <code key={i} className="node-meta-tag">{String(item)}</code>)}
                                                                    </div>
                                                                ) : typeof val === 'string' && val.includes('\n') ? (
                                                                    <pre className="artifact-content-pre">{val}</pre>
                                                                ) : (
                                                                    <span>{String(val)}</span>
                                                                )}
                                                            </div>
                                                        </div>
                                                    )) : (
                                                        <pre className="artifact-content-pre">{typeof content === 'string' ? content : JSON.stringify(content, null, 2)}</pre>
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    );
                                })}
                            </div>
                        </div>
                    )}

                    {/* ═══ 3. Review Actions — Approve / Reject / Score ═══ */}
                    <div className="glass-panel" style={{ padding: '2rem' }}>
                        <h2 className="panel-title">{t('reviewDash.decisionTitle')}</h2>

                        {status.state === 'pending_review' ? (
                            <>
                                <div className="form-group">
                                    <label className="form-label">{t('reviewDash.feedback')}</label>
                                    <textarea className="form-input" style={{ paddingLeft: '1rem', minHeight: '80px', resize: 'vertical' }} value={feedback} onChange={e => setFeedback(e.target.value)} placeholder={t('reviewDash.feedbackPlaceholder')} />
                                </div>
                                <div style={{ display: 'flex', gap: '1rem' }}>
                                    <button className="btn btn-primary" style={{ flex: 1 }} onClick={() => handleDecision('approved')}>
                                        <ThumbsUp size={16} /> {t('reviewDash.approve')}
                                    </button>
                                    <button className="btn btn-secondary" style={{ flex: 1, borderColor: 'var(--accent-pink)' }} onClick={() => handleDecision('rejected')}>
                                        <ThumbsDown size={16} /> {t('reviewDash.reject')}
                                    </button>
                                </div>
                            </>
                        ) : (
                            <p style={{ color: 'var(--text-muted)', fontSize: '0.9rem', margin: '0.5rem 0 0 0' }}>
                                {status.state === 'success' || status.state === 'closed'
                                    ? (isZh ? '此任务已完成审核。' : 'This task review is complete.')
                                    : (isZh ? '此任务正在修订中，等待重新提交后审核。' : 'This task is being revised. Review will be available after resubmission.')}
                            </p>
                        )}

                        {/* Score */}
                        <form onSubmit={handleScore} style={{ marginTop: '1.5rem', paddingTop: '1.5rem', borderTop: '1px solid var(--border-light)' }}>
                            <h3 style={{ fontSize: '1rem', marginBottom: '1rem' }}><Star size={16} /> {t('reviewDash.scoreTitle')}</h3>
                            <div style={{ display: 'flex', gap: '1rem', alignItems: 'center' }}>
                                <input type="range" min={1} max={10} value={score} onChange={e => setScore(Number(e.target.value))} style={{ flex: 1, accentColor: 'var(--accent-indigo)' }} />
                                <span style={{ fontWeight: 600, fontSize: '1.5rem', minWidth: '2rem', textAlign: 'center' }}>{score}</span>
                            </div>
                            <input className="form-input" style={{ paddingLeft: '1rem', marginTop: '0.5rem', marginBottom: '0.5rem' }} value={comment} onChange={e => setComment(e.target.value)} placeholder={t('reviewDash.commentPlaceholder')} />
                            <button type="submit" className="btn btn-secondary" style={{ width: '100%' }}>
                                {t('reviewDash.submitScore')}
                            </button>
                        </form>

                        {actionResult && <p style={{ marginTop: '1rem', fontSize: '0.95rem', padding: '0.75rem', background: 'rgba(99,102,241,0.08)', borderRadius: '8px' }}>{actionResult}</p>}
                    </div>
                </>
            )}
        </div>
    );
};

const ReviewIdForm: React.FC = () => {
    const { t } = useTranslation();
    const [id, setId] = useState('');
    return (
        <form onSubmit={e => { e.preventDefault(); if (id) window.location.href = `/review/${id}`; }}>
            <div className="form-group">
                <label className="form-label">Task ID</label>
                <input className="form-input" style={{ paddingLeft: '1rem' }} value={id} onChange={e => setId(e.target.value)} placeholder="task-xxxxxxxx" required />
            </div>
            <button type="submit" className="btn btn-primary" style={{ width: '100%' }}>
                {t('reviewDash.lookup')} <ArrowRight size={16} />
            </button>
        </form>
    );
};

export default ReviewDashboard;
