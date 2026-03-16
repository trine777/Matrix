import React, { useState } from 'react';
import { useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ClipboardCheck, ThumbsUp, ThumbsDown, Star, ArrowRight, RefreshCw, Download, Activity, CheckCircle, XCircle, AlertCircle, Shield } from 'lucide-react';
import { review } from '../api/client';
import type { ReviewArtifact, WorkflowNodeInfo } from '../api/types';
import { useApi } from '../hooks/useApi';
import { StateBadge } from './shared/StateBadge';
import { ArtifactCard, downloadAllArtifacts } from './shared/ArtifactViewer';

const ReviewDashboard: React.FC = () => {
    const { t, i18n } = useTranslation();
    const { taskId } = useParams<{ taskId: string }>();
    const isZh = i18n.language?.startsWith('zh');

    const { data: status, loading, error, refresh } = useApi(
        () => review.getStatus(taskId!),
        [taskId]
    );

    const [feedback, setFeedback] = useState('');
    const [score, setScore] = useState(5);
    const [comment, setComment] = useState('');
    const [actionResult, setActionResult] = useState('');

    const handleDecision = async (decision: 'approved' | 'rejected') => {
        if (!taskId) return;
        setActionResult('');
        if (decision === 'rejected' && !feedback.trim()) {
            setActionResult(isZh ? '驳回需要提供反馈' : 'Feedback required for rejection');
            return;
        }
        try {
            const res = await review.submit({ task_id: taskId, decision, feedback: feedback || undefined });
            setActionResult(`${decision === 'approved' ? '✅' : '🔄'} ${res.message || res.new_state}`);
            refresh();
        } catch (e: unknown) {
            setActionResult(`❌ ${e instanceof Error ? e.message : String(e)}`);
        }
    };

    const handleScore = async (e: React.FormEvent) => {
        e.preventDefault();
        if (!taskId) return;
        try {
            await review.score({ task_id: taskId, score, comment: comment || undefined });
            setActionResult(`⭐ Score ${score} submitted`);
            refresh();
        } catch (e: unknown) {
            setActionResult(`❌ ${e instanceof Error ? e.message : String(e)}`);
        }
    };

    // No taskId: show lookup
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

    if (loading) {
        return (
            <div className="page-container">
                <div className="glass-panel" style={{ padding: '3rem', textAlign: 'center' }}>
                    <RefreshCw size={32} className="spin" style={{ marginBottom: '1rem', color: 'var(--accent-indigo)' }} />
                </div>
            </div>
        );
    }

    if (error || !status) {
        return (
            <div className="page-container">
                <div className="glass-panel" style={{ padding: '2rem', textAlign: 'center' }}>
                    <p style={{ color: 'var(--accent-pink)' }}>{error || (isZh ? '未找到任务' : 'Task not found')}</p>
                </div>
            </div>
        );
    }

    // Build node name lookup: step_id → node info
    const nodeMap = new Map(status.nodes?.map(n => [n.step_id, n]) || []);
    const nodeName = (stepId: string) => nodeMap.get(stepId)?.name || stepId;
    const currentNode = status.nodes?.[status.current_step_index];
    const finalNode = status.nodes?.find(n => n.is_final);
    const alignmentNode = status.nodes?.find(n => n.node_type === 'alignment');

    // Find the final artifact (the one that's actually being reviewed)
    const finalArtifact = finalNode
        ? status.artifacts.find(a => a.node_id === finalNode.step_id)
        : status.artifacts[status.artifacts.length - 1];
    const otherArtifacts = status.artifacts.filter(a => a !== finalArtifact);

    // Extract task purpose from alignment node artifact
    const alignmentArtifact = alignmentNode
        ? status.artifacts.find(a => a.node_id === alignmentNode.step_id)
        : null;
    const alignmentContent = (alignmentArtifact?.content && typeof alignmentArtifact.content === 'object')
        ? alignmentArtifact.content as Record<string, unknown>
        : null;
    const taskPurpose = alignmentContent
        ? (alignmentContent.order_summary as string)
            || (alignmentContent.summary as string)
            || (alignmentContent.description as string)
            || null
        : null;

    return (
        <div className="page-container">
            {/* Header */}
            <div className="page-header">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap' }}>
                        <h1 className="page-title" style={{ margin: 0 }}>
                            <ClipboardCheck size={30} style={{ verticalAlign: 'middle', marginRight: '0.5rem' }} />
                            {t('reviewDash.title')}
                        </h1>
                        <StateBadge state={status.state} isZh={isZh} fontSize="0.85rem" />
                    </div>
                    <button className="btn btn-secondary" style={{ padding: '0.4rem 0.8rem', fontSize: '0.85rem' }} onClick={refresh}>
                        <RefreshCw size={14} className={loading ? 'spin' : ''} />
                    </button>
                </div>
                <p className="page-subtitle" style={{ margin: '0.25rem 0 0 0' }}>
                    Task: <code>{taskId}</code>
                    {status.room_id && <> · Room: <code>{status.room_id}</code></>}
                    {' · '}v{status.artifact_revision} · {isZh ? `最大修订 ${status.max_revision_rounds} 轮` : `Max ${status.max_revision_rounds} revisions`}
                </p>
            </div>

            {/* Task Summary — what problem is being solved */}
            {(taskPurpose || (status.nodes && status.nodes.length > 0)) && (
                <div className="glass-panel" style={{ padding: '1.5rem 2rem', marginBottom: '1.5rem', borderLeft: '3px solid var(--accent-blue)' }}>
                    <h2 className="panel-title" style={{ margin: '0 0 0.75rem 0', fontSize: '1rem' }}>
                        {isZh ? '任务目标' : 'Task Objective'}
                    </h2>
                    {taskPurpose && (
                        <p style={{ fontSize: '1rem', lineHeight: 1.7, margin: '0 0 0.75rem 0', color: 'var(--text-primary)', fontWeight: 500 }}>
                            {taskPurpose}
                        </p>
                    )}
                    {status.nodes && status.nodes.length > 0 && (
                        <div style={{ display: 'flex', flexDirection: 'column', gap: '0.3rem' }}>
                            {status.nodes.map((node, idx) => {
                                const isDone = idx < status.current_step_index;
                                const isCurr = idx === status.current_step_index;
                                return (
                                    <div key={node.step_id} style={{ display: 'flex', alignItems: 'baseline', gap: '0.5rem', fontSize: '0.82rem' }}>
                                        <span style={{ color: isDone ? '#10b981' : isCurr ? 'var(--accent-indigo)' : 'var(--text-muted)', flexShrink: 0, width: '1.2rem', textAlign: 'center' }}>
                                            {isDone ? '✓' : isCurr ? '▸' : '·'}
                                        </span>
                                        <span style={{ fontWeight: isCurr ? 600 : 400, color: isCurr ? 'var(--accent-indigo)' : isDone ? 'var(--text-secondary)' : 'var(--text-muted)' }}>
                                            {node.name}
                                        </span>
                                        {node.description && (
                                            <span style={{ color: 'var(--text-muted)', fontSize: '0.75rem' }}>— {node.description}</span>
                                        )}
                                    </div>
                                );
                            })}
                        </div>
                    )}
                </div>
            )}

            {/* Workflow Progress — with node names */}
            {status.nodes && status.nodes.length > 0 && (
                <div className="glass-panel" style={{ padding: '1.25rem 1.5rem', marginBottom: '1.5rem' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: '0.75rem' }}>
                        <Activity size={16} style={{ color: 'var(--accent-indigo)' }} />
                        <span style={{ fontSize: '0.85rem', fontWeight: 600 }}>{isZh ? '工作流进度' : 'Workflow Progress'}</span>
                        <span style={{ fontSize: '0.8rem', color: 'var(--text-muted)' }}>
                            {status.current_step_index + 1} / {status.step_count || status.nodes.length}
                        </span>
                        {currentNode && (
                            <span style={{ fontSize: '0.8rem', color: 'var(--accent-indigo)' }}>
                                — {currentNode.name}
                            </span>
                        )}
                    </div>
                    <div style={{ display: 'flex', gap: '0.25rem' }}>
                        {status.nodes.map((node, idx) => {
                            const isPast = idx < status.current_step_index;
                            const isCurr = idx === status.current_step_index;
                            return (
                                <div key={node.step_id} style={{ flex: 1, textAlign: 'center' }}>
                                    <div style={{
                                        height: '6px', borderRadius: '3px', marginBottom: '0.3rem',
                                        background: isPast ? '#10b981' : isCurr ? 'var(--accent-indigo)' : 'rgba(255,255,255,0.08)',
                                    }} />
                                    <div style={{ fontSize: '0.68rem', color: isCurr ? 'var(--accent-indigo)' : isPast ? '#10b981' : 'var(--text-muted)', lineHeight: 1.2 }}>
                                        {node.name}
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                </div>
            )}

            {/* Review History */}
            {status.review && status.review.rounds.length > 0 && (
                <div style={{ display: 'flex', flexDirection: 'column', gap: '0.75rem', marginBottom: '1.5rem' }}>
                    {status.review.rounds.map(round => (
                        <div key={round.round} className="glass-panel" style={{
                            padding: '1.25rem 1.5rem',
                            borderLeft: `3px solid ${round.decision === 'approved' ? '#10b981' : 'var(--accent-pink)'}`,
                        }}>
                            <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: round.feedback ? '0.5rem' : 0 }}>
                                {round.decision === 'approved'
                                    ? <><ThumbsUp size={16} style={{ color: '#10b981' }} /> <span style={{ fontWeight: 700, color: '#10b981' }}>{isZh ? '审核通过' : 'Approved'}</span></>
                                    : <><ThumbsDown size={16} style={{ color: 'var(--accent-pink)' }} /> <span style={{ fontWeight: 700, color: 'var(--accent-pink)' }}>{isZh ? '审核驳回' : 'Rejected'}</span></>
                                }
                                <span style={{ fontSize: '0.75rem', color: 'var(--text-muted)', marginLeft: 'auto' }}>
                                    {isZh ? `第${round.round}轮 · v${round.artifact_revision}` : `Round ${round.round} · v${round.artifact_revision}`}
                                </span>
                            </div>
                            {round.feedback && (
                                <p style={{ margin: 0, color: 'var(--text-secondary)', fontSize: '0.9rem', lineHeight: 1.6, fontStyle: 'italic' }}>
                                    "{round.feedback}"
                                </p>
                            )}
                        </div>
                    ))}
                </div>
            )}

            {/* Final Deliverable — the main thing being reviewed */}
            {finalArtifact && (
                <div className="glass-panel" style={{ padding: '2rem', marginBottom: '1.5rem', borderLeft: '3px solid var(--accent-indigo)' }}>
                    <h2 className="panel-title" style={{ margin: '0 0 0.75rem 0' }}>
                        {isZh ? '审核对象 — ' : 'Review Target — '}
                        {nodeName(finalArtifact.node_id)}
                    </h2>
                    <ArtifactCard artifact={finalArtifact} nodeName={nodeName(finalArtifact.node_id)} isZh={isZh} defaultExpanded />
                </div>
            )}

            {/* Supporting Artifacts (collapsed) */}
            {otherArtifacts.length > 0 && (
                <div className="glass-panel" style={{ padding: '2rem', marginBottom: '1.5rem' }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1rem' }}>
                        <h2 className="panel-title" style={{ margin: 0 }}>
                            {isZh ? `上游制品 (${otherArtifacts.length})` : `Upstream Artifacts (${otherArtifacts.length})`}
                        </h2>
                        <button className="btn btn-secondary" style={{ padding: '0.3rem 0.6rem', fontSize: '0.72rem' }} onClick={() => downloadAllArtifacts(status.artifacts)}>
                            <Download size={12} /> {isZh ? '全部下载' : 'Download All'}
                        </button>
                    </div>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '0.75rem' }}>
                        {otherArtifacts.map(art => (
                            <ArtifactCard key={art.artifact_id} artifact={art} nodeName={nodeName(art.node_id)} isZh={isZh} />
                        ))}
                    </div>
                </div>
            )}

            {/* Review Criteria — auto-check against node spec */}
            {finalNode && finalArtifact && (
                <ReviewChecklist node={finalNode} artifact={finalArtifact} isZh={isZh} />
            )}

            {/* Review Actions */}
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
                            : status.state === 'ready' || status.state === 'in_progress'
                                ? (isZh ? '任务执行中，尚未提交审核。' : 'Task is in progress, not yet submitted for review.')
                                : (isZh ? '任务修订中，等待重新提交。' : 'Task is being revised.')}
                    </p>
                )}

                {/* Score */}
                <form onSubmit={handleScore} style={{ marginTop: '1.5rem', paddingTop: '1.5rem', borderTop: '1px solid var(--border-light)' }}>
                    <h3 style={{ fontSize: '1rem', marginBottom: '1rem' }}><Star size={16} /> {t('reviewDash.scoreTitle')}</h3>
                    <div style={{ display: 'flex', gap: '1rem', alignItems: 'center' }}>
                        <input type="range" min={1} max={5} value={score} onChange={e => setScore(Number(e.target.value))} style={{ flex: 1, accentColor: 'var(--accent-indigo)' }} />
                        <span style={{ fontWeight: 600, fontSize: '1.5rem', minWidth: '2rem', textAlign: 'center' }}>{score}</span>
                    </div>
                    <input className="form-input" style={{ paddingLeft: '1rem', marginTop: '0.5rem', marginBottom: '0.5rem' }} value={comment} onChange={e => setComment(e.target.value)} placeholder={t('reviewDash.commentPlaceholder')} />
                    <button type="submit" className="btn btn-secondary" style={{ width: '100%' }}>
                        {t('reviewDash.submitScore')}
                    </button>
                </form>

                {actionResult && <p style={{ marginTop: '1rem', fontSize: '0.95rem', padding: '0.75rem', background: 'rgba(99,102,241,0.08)', borderRadius: '8px' }}>{actionResult}</p>}
            </div>
        </div>
    );
};

// ── Review Criteria Checklist ────────────────────────────────────

const ReviewChecklist: React.FC<{ node: WorkflowNodeInfo; artifact: ReviewArtifact; isZh: boolean }> = ({ node, artifact, isZh }) => {
    const content = (typeof artifact.content === 'object' && artifact.content !== null)
        ? artifact.content as Record<string, unknown>
        : null;
    const contentKeys = content ? Object.keys(content) : [];

    // 1. Required fields check
    const fieldChecks = node.required_fields.map(field => ({
        field,
        present: contentKeys.includes(field),
        value: content ? content[field] : undefined,
    }));
    const allFieldsPresent = fieldChecks.every(c => c.present);

    // 2. Validation rules
    const ruleChecks = node.validation_rules.map(rule => {
        if (rule.type === 'field_check' && content) {
            const targets = rule.target.split(',').map(s => s.trim());
            const allPresent = targets.every(t => contentKeys.includes(t));
            return { ...rule, passed: allPresent };
        }
        return { ...rule, passed: null as boolean | null };
    });

    // 3. Node type guidance
    const typeGuidance: Record<string, { label: string; criteria: string[] }> = {
        alignment: {
            label: isZh ? '对齐节点' : 'Alignment Node',
            criteria: isZh
                ? ['需求是否被正确理解和分解', '关键实体和规则是否完整提取', '输出是否覆盖输入描述的所有方面']
                : ['Requirements correctly understood and decomposed', 'Key entities and rules fully extracted', 'Output covers all aspects of input'],
        },
        validation: {
            label: isZh ? '验证节点' : 'Validation Node',
            criteria: isZh
                ? ['verdict 判决是否有充分依据', '每项检查标准是否逐一审查', '发现的问题是否可操作', '建议是否具体可执行']
                : ['Verdict backed by sufficient evidence', 'Each criterion checked individually', 'Issues found are actionable', 'Suggestions are specific and executable'],
        },
        production: {
            label: isZh ? '生产节点' : 'Production Node',
            criteria: isZh
                ? ['产出物结构是否完整', '内容是否满足上游约束', '公式/状态链/原子是否一致', '代码/YAML是否可直接使用']
                : ['Output structure is complete', 'Content satisfies upstream constraints', 'Formula/state chain/atoms are consistent', 'Code/YAML is directly usable'],
        },
        acceptance: {
            label: isZh ? '验收节点' : 'Acceptance Node',
            criteria: isZh
                ? ['冗余度评分是否合理 (< 0.3 为低冗余)', '器官契合度是否达标 (> 0.7 为合格)', '演进性评分是否足够', '与相似钉的区分是否清晰', '最终建议是否明确']
                : ['Redundancy score reasonable (< 0.3 = low)', 'Organ fit score meets threshold (> 0.7)', 'Evolution score sufficient', 'Distinction from similar nails is clear', 'Final recommendation is definitive'],
        },
    };
    const guidance = typeGuidance[node.node_type];

    return (
        <div className="glass-panel" style={{ padding: '2rem', marginBottom: '1.5rem' }}>
            <h2 className="panel-title" style={{ margin: '0 0 1rem 0' }}>
                <Shield size={20} style={{ color: 'var(--accent-indigo)' }} />
                {' '}{isZh ? '审核标准' : 'Review Criteria'}
            </h2>

            {/* Node context */}
            {node.description && (
                <div style={{ fontSize: '0.9rem', color: 'var(--text-secondary)', marginBottom: '1rem', lineHeight: 1.6, padding: '0.75rem', background: 'rgba(99,102,241,0.06)', borderRadius: '8px' }}>
                    <strong>{node.name}</strong>: {node.description}
                </div>
            )}

            {/* Required fields checklist */}
            <div style={{ marginBottom: '1.25rem' }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: '0.5rem' }}>
                    {allFieldsPresent
                        ? <CheckCircle size={16} style={{ color: '#10b981' }} />
                        : <XCircle size={16} style={{ color: 'var(--accent-pink)' }} />
                    }
                    <span style={{ fontWeight: 600, fontSize: '0.9rem' }}>
                        {isZh ? '必填字段检查' : 'Required Fields'}
                    </span>
                    <span style={{ fontSize: '0.8rem', color: allFieldsPresent ? '#10b981' : 'var(--accent-pink)' }}>
                        {fieldChecks.filter(c => c.present).length}/{fieldChecks.length}
                    </span>
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(200px, 1fr))', gap: '0.3rem' }}>
                    {fieldChecks.map(c => (
                        <div key={c.field} style={{ display: 'flex', alignItems: 'center', gap: '0.4rem', fontSize: '0.82rem' }}>
                            {c.present
                                ? <CheckCircle size={13} style={{ color: '#10b981', flexShrink: 0 }} />
                                : <XCircle size={13} style={{ color: 'var(--accent-pink)', flexShrink: 0 }} />
                            }
                            <code style={{ color: c.present ? 'var(--text-primary)' : 'var(--accent-pink)' }}>{c.field}</code>
                        </div>
                    ))}
                </div>
            </div>

            {/* Validation rules */}
            {ruleChecks.length > 0 && (
                <div style={{ marginBottom: '1.25rem' }}>
                    <div style={{ fontWeight: 600, fontSize: '0.9rem', marginBottom: '0.5rem' }}>
                        {isZh ? '结构验证规则' : 'Structural Validation Rules'}
                    </div>
                    {ruleChecks.map(r => (
                        <div key={r.rule_id} style={{ display: 'flex', alignItems: 'center', gap: '0.4rem', fontSize: '0.82rem', marginBottom: '0.25rem' }}>
                            {r.passed === true
                                ? <CheckCircle size={13} style={{ color: '#10b981', flexShrink: 0 }} />
                                : r.passed === false
                                    ? <XCircle size={13} style={{ color: 'var(--accent-pink)', flexShrink: 0 }} />
                                    : <AlertCircle size={13} style={{ color: 'var(--text-muted)', flexShrink: 0 }} />
                            }
                            <span>{r.description || r.rule_id}</span>
                            <code style={{ fontSize: '0.72rem', color: 'var(--text-muted)' }}>{r.target}</code>
                        </div>
                    ))}
                </div>
            )}

            {/* Human review guidance by node type */}
            {guidance && (
                <div>
                    <div style={{ fontWeight: 600, fontSize: '0.9rem', marginBottom: '0.5rem' }}>
                        {guidance.label} — {isZh ? '人工审查要点' : 'Human Review Points'}
                    </div>
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '0.3rem' }}>
                        {guidance.criteria.map((c, i) => (
                            <div key={i} style={{ display: 'flex', alignItems: 'baseline', gap: '0.4rem', fontSize: '0.82rem', color: 'var(--text-secondary)' }}>
                                <span style={{ color: 'var(--text-muted)', flexShrink: 0 }}>{i + 1}.</span>
                                <span>{c}</span>
                            </div>
                        ))}
                    </div>
                </div>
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
