import React, { useState, useCallback } from 'react';
import { useParams, Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Activity, ArrowRight, ChevronDown, ChevronUp, ThumbsUp, ThumbsDown, RotateCcw, RefreshCw } from 'lucide-react';
import { review } from '../api/client';
import type { ReviewArtifact, WorkflowNodeInfo } from '../api/types';
import { useApi } from '../hooks/useApi';
import { StateBadge, StateIcon, stateColor, stateLabel } from './shared/StateBadge';
import { ArtifactCard } from './shared/ArtifactViewer';
import { KVGrid } from './shared/KVGrid';

const TaskMonitor: React.FC = () => {
    const { i18n } = useTranslation();
    const { taskId: urlTaskId } = useParams<{ taskId: string }>();
    const isZh = i18n.language?.startsWith('zh');

    const [lookupId, setLookupId] = useState('');
    const [expandedNodes, setExpandedNodes] = useState<Set<string>>(new Set());

    const taskId = urlTaskId || '';

    const fetcher = useCallback(() => review.getStatus(taskId), [taskId]);
    const { data: taskData, loading, error, refresh } = useApi(
        fetcher,
        [taskId]
    );

    // Auto-expand current node + nodes with artifacts
    React.useEffect(() => {
        if (taskData) {
            const expanded = new Set<string>();
            const nodes = taskData.nodes || [];
            if (nodes[taskData.current_step_index]) {
                expanded.add(nodes[taskData.current_step_index].step_id);
            }
            for (const art of taskData.artifacts) {
                expanded.add(art.node_id);
            }
            setExpandedNodes(expanded);
        }
    }, [taskData]);

    const toggleNode = (nodeId: string) => {
        setExpandedNodes(prev => {
            const next = new Set(prev);
            next.has(nodeId) ? next.delete(nodeId) : next.add(nodeId);
            return next;
        });
    };

    // No task selected: show lookup
    if (!taskId) {
        return (
            <div className="page-container">
                <div className="page-header">
                    <h1 className="page-title"><Activity size={30} style={{ verticalAlign: 'middle', marginRight: '0.5rem' }} />{isZh ? '任务监控' : 'Task Monitor'}</h1>
                    <p className="page-subtitle">{isZh ? '输入任务 ID 查看完整执行流程。' : 'Enter a Task ID to view the execution flow.'}</p>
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
                    <p>{isZh ? '加载中...' : 'Loading...'}</p>
                </div>
            </div>
        );
    }

    if (error || !taskData) {
        return (
            <div className="page-container">
                <div className="glass-panel" style={{ padding: '2rem', textAlign: 'center' }}>
                    <p style={{ color: 'var(--accent-pink)' }}>{error || (isZh ? '未找到任务' : 'Task not found')}</p>
                </div>
            </div>
        );
    }

    // Build artifact lookup by node step_id
    const artifactsByStep = new Map<string, ReviewArtifact[]>();
    for (const art of taskData.artifacts) {
        const list = artifactsByStep.get(art.node_id) || [];
        list.push(art);
        artifactsByStep.set(art.node_id, list);
    }

    // Use nodes from API; fall back to artifact keys if backend hasn't been updated
    const timelineNodes: WorkflowNodeInfo[] = taskData.nodes && taskData.nodes.length > 0
        ? taskData.nodes
        : Array.from(artifactsByStep.keys()).map((id, i, arr) => ({
            step_id: id, name: id, node_type: 'unknown',
            artifact_type: '', required_fields: [], is_final: i === arr.length - 1,
        }));

    const totalSteps = taskData.step_count || timelineNodes.length;

    return (
        <div className="page-container">
            {/* Header */}
            <div className="page-header">
                <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', flexWrap: 'wrap' }}>
                    <h1 className="page-title" style={{ margin: 0 }}>{isZh ? '任务执行流程' : 'Task Execution Flow'}</h1>
                    <StateBadge state={taskData.state} isZh={isZh} fontSize="0.85rem" />
                </div>
            </div>

            {/* Task Info Bar */}
            <div className="glass-panel" style={{ padding: '1.25rem 1.5rem', marginBottom: '1.5rem' }}>
                <KVGrid items={[
                    { label: 'Task ID', value: taskData.task_id, code: true },
                    ...(taskData.room_id ? [{ label: 'Room', value: taskData.room_id, code: true }] : []),
                    { label: isZh ? '当前节点' : 'Current Node', value: `${taskData.current_step_index + 1} / ${totalSteps}` },
                    { label: isZh ? '修订版本' : 'Revision', value: `v${taskData.artifact_revision}` },
                    { label: isZh ? '最大修订' : 'Max Revisions', value: taskData.max_revision_rounds },
                ]} />
            </div>

            {/* Execution Timeline */}
            <div className="exec-timeline">
                {timelineNodes.map((node, idx) => {
                    const expanded = expandedNodes.has(node.step_id);
                    const isPastCurrent = idx < taskData.current_step_index;
                    const isCurrent = idx === taskData.current_step_index;
                    const nodeState = isPastCurrent ? 'completed' : isCurrent ? taskData.state : 'waiting';
                    const arts = artifactsByStep.get(node.step_id) || [];

                    return (
                        <div key={node.step_id} className={`exec-node ${isPastCurrent ? 'completed' : isCurrent ? taskData.state : ''}`}>
                            <div className="exec-node-header" onClick={() => toggleNode(node.step_id)}>
                                <div className="exec-node-left">
                                    <div className="exec-node-dot"><StateIcon state={nodeState} size={18} /></div>
                                    <div className="exec-node-title">
                                        <span className="exec-node-step">{isZh ? `节点 ${idx + 1}` : `Node ${idx + 1}`}</span>
                                        <span className="exec-node-name">{node.name}</span>
                                    </div>
                                </div>
                                <div className="exec-node-right">
                                    {node.node_type !== 'unknown' && (
                                        <span className="badge" style={{ background: 'rgba(99,102,241,0.08)', color: 'var(--text-muted)', fontSize: '0.7rem', marginRight: '0.35rem' }}>
                                            {node.node_type}
                                        </span>
                                    )}
                                    <span className="badge" style={{ background: `${stateColor(nodeState)}22`, color: stateColor(nodeState), fontSize: '0.75rem' }}>
                                        {stateLabel(nodeState, isZh)}
                                    </span>
                                    {expanded ? <ChevronUp size={16} /> : <ChevronDown size={16} />}
                                </div>
                            </div>

                            {expanded && (
                                <div className="exec-node-body">
                                    {/* Node metadata */}
                                    {node.node_type !== 'unknown' && (
                                        <div style={{ fontSize: '0.8rem', color: 'var(--text-muted)', marginBottom: arts.length > 0 ? '0.75rem' : 0, display: 'flex', gap: '0.5rem', flexWrap: 'wrap' }}>
                                            <span>artifact: <code>{node.artifact_type || '—'}</code></span>
                                            {node.required_fields.length > 0 && (
                                                <span>fields: <code>{node.required_fields.join(', ')}</code></span>
                                            )}
                                            {node.is_final && <span className="badge" style={{ background: 'rgba(16,185,129,0.12)', color: '#10b981', fontSize: '0.7rem' }}>final</span>}
                                        </div>
                                    )}

                                    {/* Artifacts for this node */}
                                    {arts.map(art => (
                                        <ArtifactCard key={art.artifact_id} artifact={art} isZh={isZh} />
                                    ))}

                                    {/* No artifacts yet for current/future node */}
                                    {arts.length === 0 && !isPastCurrent && (
                                        <p style={{ fontSize: '0.85rem', color: 'var(--text-muted)', margin: '0.5rem 0 0 0', fontStyle: 'italic' }}>
                                            {isCurrent
                                                ? (isZh ? '等待制品提交…' : 'Waiting for artifact submission…')
                                                : (isZh ? '尚未到达此节点' : 'Not yet reached')}
                                        </p>
                                    )}

                                    {isCurrent && taskData.state === 'pending_review' && !taskData.review && (
                                        <div className="exec-review pending">
                                            <div className="exec-review-header">
                                                <RotateCcw size={14} style={{ color: 'var(--accent-indigo)' }} />
                                                <span style={{ color: 'var(--accent-indigo)', fontWeight: 600 }}>{isZh ? '等待审核' : 'Awaiting Review'}</span>
                                            </div>
                                            <Link to={`/review/${taskData.task_id}`} className="btn btn-primary" style={{ padding: '0.5rem 1rem', fontSize: '0.85rem', marginTop: '0.5rem', display: 'inline-flex' }}>
                                                {isZh ? '前往审核' : 'Go to Review'} <ArrowRight size={14} />
                                            </Link>
                                        </div>
                                    )}

                                    {taskData.review && taskData.review.rounds.length > 0 && isCurrent && (() => {
                                        const lastRound = taskData.review!.rounds[taskData.review!.rounds.length - 1];
                                        return (
                                            <div className={`exec-review ${lastRound.decision}`}>
                                                <div className="exec-review-header">
                                                    {lastRound.decision === 'approved'
                                                        ? <><ThumbsUp size={14} /> <span style={{ color: '#10b981', fontWeight: 600 }}>{isZh ? '审核通过' : 'Approved'}</span></>
                                                        : <><ThumbsDown size={14} /> <span style={{ color: 'var(--accent-pink)', fontWeight: 600 }}>{isZh ? '审核驳回' : 'Rejected'}</span></>
                                                    }
                                                </div>
                                                {lastRound.feedback && <p className="exec-review-feedback">"{lastRound.feedback}"</p>}
                                            </div>
                                        );
                                    })()}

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

            <div style={{ textAlign: 'center', marginTop: '1.5rem' }}>
                <button className="btn btn-secondary" onClick={refresh}>
                    <RefreshCw size={14} /> {isZh ? '刷新' : 'Refresh'}
                </button>
            </div>
        </div>
    );
};

export default TaskMonitor;
