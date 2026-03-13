import React, { useState, useEffect, useCallback } from 'react';
import { useParams, Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
    Activity, CheckCircle2, Circle, ArrowRight,
    ChevronDown, ChevronUp, AlertCircle,
    ThumbsUp, ThumbsDown, RotateCcw, Package, Download, Eye, EyeOff, RefreshCw
} from 'lucide-react';
import { review } from '../api/client';
import type { ReviewStatus, ReviewArtifact } from '../api/client';

// ── Mock fallback data (used when backend is unavailable) ────────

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
                    search_volume: 'avg 4,200/mo', difficulty: 'medium', recommendations: '主攻 5 个长尾词，结合案例数据增强 E-E-A-T'
                }
            },
            {
                artifact_id: 'art-de2c20e3ec02', node_id: 'step-2', artifact_type: 'article_draft', version: 1,
                content: {
                    title: 'AI Agent产品IRR分析指南：如何量化智能体的投资回报率', word_count: 2847,
                    meta_description: '全面解析AI Agent产品的IRR（内部收益率）计算方法，覆盖成本结构、收益模型与实战案例。',
                    body: '# AI Agent产品IRR分析指南\n\n## 引言\nAI Agent（智能体）正在重塑企业的自动化格局...\n\n## 1. 什么是 AI Agent 的 IRR\nIRR（内部收益率）是衡量投资回报的核心指标...\n\n## 2. 成本结构分析\n### 2.1 LLM API 调用成本\n- Token 消耗 × 单价\n- 平均每个任务消耗 2,000-5,000 tokens\n\n### 2.2 基础设施成本\n- 服务器 / 容器运行费用\n- 存储与带宽\n\n## 3. 收益模型\n### 3.1 直接节省\n- 人力替代: ¥8,000-15,000/月/人\n- 效率提升: 3-10x\n\n### 3.2 间接价值\n- 24/7 可用性\n- 一致性保障\n\n## 4. IRR 计算实例\n| 指标 | 值 |\n|------|----|\n| 初始投入 | ¥50,000 |\n| 月运营成本 | ¥3,000 |\n| 月收益 | ¥12,000 |\n| 12个月 IRR | 156% |\n\n## 5. 结论\n通过系统化的成本-收益分析，AI Agent 产品的 IRR 通常在 80%-200% 之间...'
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
        state: 'completed',
        current_step_index: 2,
        artifact_version: 1,
        max_revision_rounds: 3,
        artifacts: [
            {
                artifact_id: 'art-000001', node_id: 'step-1', artifact_type: 'research_report', version: 1,
                content: { keywords: ['家庭清洁', '清洁产品选购', '家居清洁指南'], search_volume: 'avg 3,100/mo', difficulty: 'low', recommendations: '偏向信息型搜索意图' }
            },
            {
                artifact_id: 'art-000002', node_id: 'step-2', artifact_type: 'article_draft', version: 1,
                content: { title: '家庭清洁产品选购指南', word_count: 2102, meta_description: '实用的家庭清洁产品选购建议', body: '# 家庭清洁产品选购指南\n\n清洁产品的选择直接影响家居环境质量...' }
            },
            {
                artifact_id: 'art-000003', node_id: 'step-3', artifact_type: 'final_article', version: 1,
                content: { approved_content: '✓', review_score: '8.5', reviewer_feedback: 'Publication ready.' }
            },
        ],
        review: { decision: 'approved', feedback: 'Publication ready. Score: 8.5/10' },
    },
};

// Node name mapping
const NODE_NAMES: Record<string, { en: string; zh: string }> = {
    'step-1': { en: 'Keyword Research', zh: '关键词调研' },
    'step-2': { en: 'Content Writing', zh: '内容撰写' },
    'step-3': { en: 'Quality Review', zh: '质量审核' },
    'node-1': { en: 'Keyword Research', zh: '关键词调研' },
    'node-2': { en: 'Content Writing', zh: '内容撰写' },
    'node-3': { en: 'Quality Review', zh: '质量审核' },
};

// ── Download helper ──────────────────────────────────────────────

function downloadArtifact(artifact: ReviewArtifact) {
    const content = typeof artifact.content === 'string'
        ? artifact.content
        : JSON.stringify(artifact.content, null, 2);
    const blob = new Blob([content], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${artifact.artifact_id}_v${artifact.version}.json`;
    a.click();
    URL.revokeObjectURL(url);
}

// ── Component ─────────────────────────────────────────────────────

const TaskMonitor: React.FC = () => {
    const { i18n } = useTranslation();
    const { taskId: urlTaskId } = useParams<{ taskId: string }>();
    const isZh = i18n.language?.startsWith('zh');

    const [lookupId, setLookupId] = useState('');
    const [taskData, setTaskData] = useState<ReviewStatus | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [dataSource, setDataSource] = useState<'api' | 'mock' | ''>('');
    const [expandedNodes, setExpandedNodes] = useState<Set<string>>(new Set());
    const [expandedContent, setExpandedContent] = useState<Set<string>>(new Set());

    const taskId = urlTaskId || '';

    // Fetch task data from real API, fallback to mock
    const fetchTask = useCallback(async (id: string) => {
        setLoading(true);
        setError('');
        try {
            const res = await review.getStatus(id);
            setTaskData(res);
            setDataSource('api');
            // Auto-expand artifacts
            const nodeIds = new Set(res.artifacts.map(a => a.node_id));
            setExpandedNodes(nodeIds);
        } catch {
            // Fallback to mock
            const mock = MOCK_DATA[id];
            if (mock) {
                setTaskData(mock);
                setDataSource('mock');
                const nodeIds = new Set(mock.artifacts.map(a => a.node_id));
                setExpandedNodes(nodeIds);
            } else {
                setError(isZh ? `未找到任务: ${id}` : `Task not found: ${id}`);
                setTaskData(null);
                setDataSource('');
            }
        } finally {
            setLoading(false);
        }
    }, [isZh]);

    useEffect(() => {
        if (taskId) fetchTask(taskId);
    }, [taskId, fetchTask]);

    const toggleNode = (nodeId: string) => {
        setExpandedNodes(prev => {
            const next = new Set(prev);
            next.has(nodeId) ? next.delete(nodeId) : next.add(nodeId);
            return next;
        });
    };

    const toggleContent = (artId: string) => {
        setExpandedContent(prev => {
            const next = new Set(prev);
            next.has(artId) ? next.delete(artId) : next.add(artId);
            return next;
        });
    };

    const stateColor = (s: string) => {
        if (s === 'success' || s === 'completed' || s === 'closed') return '#10b981';
        if (s === 'running' || s === 'pending_review') return 'var(--accent-indigo)';
        if (s === 'failed') return 'var(--accent-pink)';
        return 'var(--text-muted)';
    };

    const stateLabel = (s: string) => {
        const map: Record<string, string> = isZh
            ? { pending_review: '待审核', running: '执行中', success: '已通过', completed: '已完成', closed: '已关闭', failed: '失败', ready: '就绪' }
            : { pending_review: 'Pending Review', running: 'Running', success: 'Approved', completed: 'Completed', closed: 'Closed', failed: 'Failed', ready: 'Ready' };
        return map[s] || s;
    };

    const StateIcon = ({ state, size = 16 }: { state: string; size?: number }) => {
        if (['success', 'completed', 'closed'].includes(state)) return <CheckCircle2 size={size} style={{ color: stateColor(state) }} />;
        if (['running', 'pending_review'].includes(state)) return <Activity size={size} style={{ color: stateColor(state) }} />;
        if (state === 'failed') return <AlertCircle size={size} style={{ color: stateColor(state) }} />;
        return <Circle size={size} style={{ color: stateColor(state) }} />;
    };

    // ── No task selected: show lookup ──
    if (!taskId || (!taskData && !loading && !error)) {
        return (
            <div className="page-container">
                <div className="page-header">
                    <h1 className="page-title"><Activity size={30} style={{ verticalAlign: 'middle', marginRight: '0.5rem' }} />{isZh ? '任务监控' : 'Task Monitor'}</h1>
                    <p className="page-subtitle">{isZh ? '输入任务 ID 查看完整执行流程、审批状态和制品交付。' : 'Enter a Task ID to view execution flow, review status, and artifact delivery.'}</p>
                </div>
                <div className="glass-panel" style={{ padding: '2rem', maxWidth: '600px' }}>
                    <form onSubmit={e => { e.preventDefault(); if (lookupId) window.location.href = `/tasks/${lookupId}`; }}>
                        <div className="form-group">
                            <label className="form-label">Task ID</label>
                            <input className="form-input" style={{ paddingLeft: '1rem' }} value={lookupId} onChange={e => setLookupId(e.target.value)} placeholder="task-xxxxxxxx" required />
                        </div>
                        <button type="submit" className="btn btn-primary" style={{ width: '100%' }}>
                            {isZh ? '查询任务' : 'Look Up Task'} <ArrowRight size={16} />
                        </button>
                    </form>
                </div>
            </div>
        );
    }

    if (loading) {
        return (
            <div className="page-container">
                <div className="glass-panel" style={{ padding: '3rem', textAlign: 'center' }}>
                    <RefreshCw size={32} className="spin" style={{ marginBottom: '1rem', color: 'var(--accent-indigo)' }} />
                    <p>{isZh ? '正在加载任务数据...' : 'Loading task data...'}</p>
                </div>
            </div>
        );
    }

    if (error) {
        return (
            <div className="page-container">
                <div className="glass-panel" style={{ padding: '2rem', textAlign: 'center' }}>
                    <AlertCircle size={32} style={{ color: 'var(--accent-pink)', marginBottom: '0.5rem' }} />
                    <p style={{ color: 'var(--accent-pink)' }}>{error}</p>
                </div>
            </div>
        );
    }

    if (!taskData) return null;

    // Group artifacts by node
    const nodeGroups = new Map<string, ReviewArtifact[]>();
    for (const art of taskData.artifacts) {
        const list = nodeGroups.get(art.node_id) || [];
        list.push(art);
        nodeGroups.set(art.node_id, list);
    }
    const sortedNodes = Array.from(nodeGroups.entries());

    // ── Task Detail: Execution Flow ──
    return (
        <div className="page-container">
            {/* Header */}
            <div className="page-header">
                <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: '0.25rem', fontSize: '0.85rem' }}>
                    <Link to="/rooms" style={{ color: 'var(--text-muted)', textDecoration: 'none' }}>
                        {isZh ? '执行空间' : 'Rooms'}
                    </Link>
                    <span style={{ color: 'var(--text-muted)' }}>/</span>
                    <span style={{ color: 'var(--text-secondary)' }}>{taskData.task_id}</span>
                </div>
                <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap' }}>
                    <h1 className="page-title" style={{ margin: 0 }}>{isZh ? '任务执行流程' : 'Task Execution Flow'}</h1>
                    <span className="badge" style={{ background: `${stateColor(taskData.state)}22`, color: stateColor(taskData.state), fontSize: '0.85rem' }}>
                        <StateIcon state={taskData.state} size={14} /> {stateLabel(taskData.state)}
                    </span>
                    {dataSource === 'mock' && (
                        <span className="badge" style={{ background: 'rgba(255,152,0,0.12)', color: '#ff9800', fontSize: '0.72rem' }}>
                            ⚠ {isZh ? 'Mock 数据（后端未连接）' : 'Mock data (backend offline)'}
                        </span>
                    )}
                    {dataSource === 'api' && (
                        <span className="badge" style={{ background: 'rgba(16,185,129,0.12)', color: '#10b981', fontSize: '0.72rem' }}>
                            ✓ {isZh ? '实时 API' : 'Live API'}
                        </span>
                    )}
                </div>
            </div>

            {/* Task Info Bar */}
            <div className="glass-panel" style={{ padding: '1.25rem 1.5rem', marginBottom: '1.5rem' }}>
                <div className="kv-grid">
                    <div className="kv-item"><span className="kv-label">Task ID</span><code className="kv-value">{taskData.task_id}</code></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '当前节点' : 'Current Node'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{taskData.current_step_index + 1} / {sortedNodes.length || '?'}</span></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '制品版本' : 'Artifact Version'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>v{taskData.artifact_version}</span></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '最大修订轮次' : 'Max Revisions'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{taskData.max_revision_rounds}</span></div>
                </div>
            </div>

            {/* ═══ Artifact Timeline per Node ═══ */}
            <div className="exec-timeline">
                {sortedNodes.map(([nodeId, arts], idx) => {
                    const expanded = expandedNodes.has(nodeId);
                    const nodeName = NODE_NAMES[nodeId];
                    const isPastCurrent = idx < taskData.current_step_index;
                    const isCurrent = idx === taskData.current_step_index;
                    const nodeState = isPastCurrent ? 'completed' : isCurrent ? taskData.state : 'waiting';

                    return (
                        <div key={nodeId} className={`exec-node ${isPastCurrent ? 'completed' : isCurrent ? taskData.state : ''}`}>
                            {/* Node Header */}
                            <div className="exec-node-header" onClick={() => toggleNode(nodeId)}>
                                <div className="exec-node-left">
                                    <div className="exec-node-dot"><StateIcon state={nodeState} size={18} /></div>
                                    <div className="exec-node-title">
                                        <span className="exec-node-step">{isZh ? `节点 ${idx + 1}` : `Node ${idx + 1}`}</span>
                                        <span className="exec-node-name">{nodeName ? (isZh ? nodeName.zh : nodeName.en) : nodeId}</span>
                                    </div>
                                </div>
                                <div className="exec-node-right">
                                    <span className="badge" style={{ background: `${stateColor(nodeState)}22`, color: stateColor(nodeState), fontSize: '0.75rem' }}>
                                        {stateLabel(nodeState)}
                                    </span>
                                    {expanded ? <ChevronUp size={16} /> : <ChevronDown size={16} />}
                                </div>
                            </div>

                            {/* Expanded: Artifacts + Review */}
                            {expanded && (
                                <div className="exec-node-body">
                                    {arts.map(art => {
                                        const showContent = expandedContent.has(art.artifact_id);
                                        const content = art.content;
                                        const isObj = typeof content === 'object' && content !== null;
                                        const fields = isObj ? Object.entries(content as Record<string, unknown>) : [];

                                        return (
                                            <div key={art.artifact_id} className="exec-artifact">
                                                {/* Artifact Header */}
                                                <div className="exec-artifact-header">
                                                    <Package size={14} style={{ color: 'var(--accent-blue)' }} />
                                                    <span style={{ fontWeight: 600 }}>{isZh ? '产出制品' : 'Artifact'}</span>
                                                    <code style={{ fontSize: '0.75rem', color: 'var(--text-muted)' }}>{art.artifact_id}</code>
                                                    <span className="badge" style={{ background: 'rgba(99,102,241,0.12)', color: 'var(--accent-indigo)', fontSize: '0.7rem' }}>
                                                        v{art.version} · {art.artifact_type}
                                                    </span>
                                                    <div style={{ marginLeft: 'auto', display: 'flex', gap: '0.35rem' }}>
                                                        <button className="btn btn-secondary" style={{ padding: '0.25rem 0.5rem', fontSize: '0.72rem' }}
                                                            onClick={(e) => { e.stopPropagation(); toggleContent(art.artifact_id); }}>
                                                            {showContent ? <><EyeOff size={12} /> {isZh ? '收起' : 'Hide'}</> : <><Eye size={12} /> {isZh ? '查看内容' : 'View'}</>}
                                                        </button>
                                                        <button className="btn btn-secondary" style={{ padding: '0.25rem 0.5rem', fontSize: '0.72rem' }}
                                                            onClick={(e) => { e.stopPropagation(); downloadArtifact(art); }}>
                                                            <Download size={12} /> {isZh ? '下载' : 'Download'}
                                                        </button>
                                                    </div>
                                                </div>

                                                {/* Artifact Field Summary */}
                                                {isObj && !showContent && (
                                                    <div className="exec-artifact-fields">
                                                        {fields.map(([key, val]) => (
                                                            <div key={key} className="exec-field">
                                                                <span className="exec-field-key">{key}</span>
                                                                <span className="exec-field-val">{
                                                                    typeof val === 'string' ? (val.length > 60 ? val.slice(0, 60) + '...' : val)
                                                                        : Array.isArray(val) ? `[${(val as string[]).length} items]`
                                                                            : String(val)
                                                                }</span>
                                                            </div>
                                                        ))}
                                                    </div>
                                                )}

                                                {/* Full Content View */}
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

                                    {/* Review status for this node */}
                                    {isCurrent && taskData.state === 'pending_review' && !taskData.review && (
                                        <div className="exec-review pending">
                                            <div className="exec-review-header">
                                                <RotateCcw size={14} style={{ color: 'var(--accent-indigo)' }} />
                                                <span style={{ color: 'var(--accent-indigo)', fontWeight: 600 }}>{isZh ? '等待审核' : 'Awaiting Review'}</span>
                                            </div>
                                            <p className="exec-review-feedback" style={{ color: 'var(--text-secondary)' }}>
                                                {isZh ? '制品已提交，等待 Reviewer 审批通过或驳回。' : 'Artifact submitted. Waiting for reviewer to approve or reject.'}
                                            </p>
                                            <Link to={`/review/${taskData.task_id}`} className="btn btn-primary" style={{ padding: '0.5rem 1rem', fontSize: '0.85rem', marginTop: '0.5rem', display: 'inline-flex' }}>
                                                {isZh ? '前往审核' : 'Go to Review'} <ArrowRight size={14} />
                                            </Link>
                                        </div>
                                    )}

                                    {taskData.review && isCurrent && (
                                        <div className={`exec-review ${taskData.review.decision}`}>
                                            <div className="exec-review-header">
                                                {taskData.review.decision === 'approved'
                                                    ? <><ThumbsUp size={14} /> <span style={{ color: '#10b981', fontWeight: 600 }}>{isZh ? '审核通过' : 'Approved'}</span></>
                                                    : <><ThumbsDown size={14} /> <span style={{ color: 'var(--accent-pink)', fontWeight: 600 }}>{isZh ? '审核驳回' : 'Rejected'}</span></>
                                                }
                                            </div>
                                            <p className="exec-review-feedback">"{taskData.review.feedback}"</p>
                                        </div>
                                    )}

                                    {isPastCurrent && (
                                        <div className="exec-review approved">
                                            <div className="exec-review-header">
                                                <ThumbsUp size={14} /> <span style={{ color: '#10b981', fontWeight: 600 }}>{isZh ? '节点通过' : 'Node Passed'}</span>
                                            </div>
                                        </div>
                                    )}
                                </div>
                            )}
                        </div>
                    );
                })}
            </div>

            {/* Refresh button */}
            <div style={{ textAlign: 'center', marginTop: '1.5rem' }}>
                <button className="btn btn-secondary" onClick={() => fetchTask(taskData.task_id)}>
                    <RefreshCw size={14} /> {isZh ? '刷新状态' : 'Refresh'}
                </button>
            </div>
        </div>
    );
};

export default TaskMonitor;
