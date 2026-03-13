import React, { useState } from 'react';
import { useParams, Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
    DoorOpen, ArrowRight, Plus, Layers, Box, Wrench,
    FileText, FolderOpen, HardDrive
} from 'lucide-react';
import { admin } from '../api/client';

// Mock room data — blueprint / structure definition
const ROOMS_DATA: Record<string, any> = {
    'room-7e3bd20ee65a': {
        room_id: 'room-7e3bd20ee65a',
        name_zh: 'SEO 内容生产间',
        name_en: 'SEO Production Room',
        workflow_id: 'wf-seo-pipeline-v1',
        plugin_id: 'plugin-seo-agent',
        description_zh: '一个 3 节点的 SEO 内容生产管线，包含调研、写作、审核三个环节。',
        description_en: 'A 3-node SEO content production pipeline covering research, writing, and quality review.',
        created_at: '2026-03-08',
        // Node Blueprint — the workflow template
        nodes: [
            {
                id: 'node-1', index: 1,
                name_en: 'Keyword Research', name_zh: '关键词调研',
                skill: 'seo-research',
                description_en: 'Analyze target niche and extract high-value keywords with search volume and difficulty.',
                description_zh: '分析目标领域，提取高价值关键词及其搜索量和竞争难度。',
                artifact_type: 'research_report',
                required_fields: ['keywords', 'search_volume', 'difficulty', 'recommendations'],
                tools: ['rag-query', 'web-search'],
            },
            {
                id: 'node-2', index: 2,
                name_en: 'Content Writing', name_zh: '内容撰写',
                skill: 'seo-writing',
                description_en: 'Draft SEO-optimized long-form content based on keyword research output.',
                description_zh: '基于关键词调研产出，撰写 SEO 优化的长文内容。',
                artifact_type: 'article_draft',
                required_fields: ['title', 'body', 'meta_description', 'word_count'],
                tools: ['file-write', 'rag-query'],
            },
            {
                id: 'node-3', index: 3,
                name_en: 'Quality Review', name_zh: '质量审核',
                skill: 'review-gate',
                description_en: 'Human reviewer verifies content quality, SEO compliance, and factual accuracy.',
                description_zh: '人工审核内容质量、SEO 合规性和事实准确性。通过后交付最终制品。',
                artifact_type: 'final_article',
                required_fields: ['approved_content', 'review_score', 'reviewer_feedback'],
                tools: [],
            },
        ],
        // Tools available in this room
        tools: [
            { id: 'rag-query', name_en: 'RAG Query', name_zh: 'RAG 查询', description_en: 'Semantic search over room memory', description_zh: '对房间记忆进行语义检索' },
            { id: 'web-search', name_en: 'Web Search', name_zh: '网络搜索', description_en: 'Search the web for real-time data', description_zh: '搜索网络获取实时数据' },
            { id: 'file-write', name_en: 'File Write', name_zh: '文件写入', description_en: 'Write artifacts to workstation', description_zh: '将制品写入工作站' },
        ],
        // Tasks created in this room
        tasks: [
            { task_id: 'task-52154f8dc800', agent: 'agent-opus', state: 'pending_review', current_node: 3, created: '2026-03-09' },
            { task_id: 'task-a1b2c3d4e5f6', agent: 'agent-sonnet', state: 'completed', current_node: 3, created: '2026-03-08' },
        ],
    },
};

const RoomDetail: React.FC = () => {
    const { i18n } = useTranslation();
    const { roomId } = useParams<{ roomId: string }>();
    const isZh = i18n.language?.startsWith('zh');
    const room = roomId ? ROOMS_DATA[roomId] : null;

    // Task creation
    const [showCreate, setShowCreate] = useState(false);
    const [agentId, setAgentId] = useState('agent-default');
    const [reviewerId, setReviewerId] = useState('reviewer-default');
    const [newTaskId, setNewTaskId] = useState('');
    const [error, setError] = useState('');

    const handleCreateTask = async (e: React.FormEvent) => {
        e.preventDefault();
        if (!roomId) return;
        setError('');
        try {
            const res = await admin.createTask({ room_id: roomId, agent_id: agentId, reviewer_id: reviewerId });
            setNewTaskId(res.task_id);
            setShowCreate(false);
        } catch (e: any) {
            setError(e.message);
        }
    };

    if (!room) {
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
                <h1 className="page-title">
                    <DoorOpen size={30} style={{ verticalAlign: 'middle', marginRight: '0.5rem', color: 'var(--accent-indigo)' }} />
                    {isZh ? room.name_zh : room.name_en}
                </h1>
                <p className="page-subtitle">{isZh ? room.description_zh : room.description_en}</p>
            </div>

            {/* Room Info */}
            <div className="glass-panel" style={{ padding: '1.25rem 1.5rem', marginBottom: '1.5rem' }}>
                <div className="kv-grid">
                    <div className="kv-item"><span className="kv-label">Room ID</span><code className="kv-value">{room.room_id}</code></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '工作流' : 'Workflow'}</span><code className="kv-value">{room.workflow_id}</code></div>
                    <div className="kv-item"><span className="kv-label">Plugin</span><code className="kv-value">{room.plugin_id}</code></div>
                    <div className="kv-item"><span className="kv-label">{isZh ? '创建日期' : 'Created'}</span><span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{room.created_at}</span></div>
                </div>
            </div>

            {/* ═══ Node Blueprint ═══ */}
            <div className="glass-panel" style={{ padding: '1.75rem', marginBottom: '1.5rem' }}>
                <h2 className="panel-title"><Layers size={20} /> {isZh ? '节点定义' : 'Node Blueprint'}</h2>
                <p style={{ color: 'var(--text-secondary)', fontSize: '0.85rem', marginBottom: '1.25rem' }}>
                    {isZh ? '此房间工作流包含以下节点。每个节点定义了技能、产出要求和可用工具。' : 'This room workflow contains the following nodes. Each defines a skill, artifact output requirements, and available tools.'}
                </p>

                <div className="node-blueprint-list">
                    {room.nodes.map((node: any) => (
                        <div key={node.id} className="node-blueprint-card">
                            <div className="node-blueprint-header">
                                <div className="node-blueprint-index">{node.index}</div>
                                <div>
                                    <h3 className="node-blueprint-name">{isZh ? node.name_zh : node.name_en}</h3>
                                    <span className="node-blueprint-skill"><Box size={12} /> {node.skill}</span>
                                </div>
                            </div>
                            <p className="node-blueprint-desc">{isZh ? node.description_zh : node.description_en}</p>
                            <div className="node-blueprint-meta">
                                <div>
                                    <span className="node-meta-label"><FileText size={12} /> {isZh ? '产出类型' : 'Artifact'}</span>
                                    <code className="node-meta-value">{node.artifact_type}</code>
                                </div>
                                <div>
                                    <span className="node-meta-label"><FolderOpen size={12} /> {isZh ? '必填字段' : 'Required Fields'}</span>
                                    <div className="node-meta-tags">
                                        {node.required_fields.map((f: string) => (
                                            <code key={f} className="node-meta-tag">{f}</code>
                                        ))}
                                    </div>
                                </div>
                                {node.tools.length > 0 && (
                                    <div>
                                        <span className="node-meta-label"><Wrench size={12} /> {isZh ? '可用工具' : 'Tools'}</span>
                                        <div className="node-meta-tags">
                                            {node.tools.map((t: string) => (
                                                <code key={t} className="node-meta-tag tool-tag">{t}</code>
                                            ))}
                                        </div>
                                    </div>
                                )}
                            </div>
                        </div>
                    ))}
                </div>
            </div>

            {/* ═══ Room Tools ═══ */}
            <div className="glass-panel" style={{ padding: '1.75rem', marginBottom: '1.5rem' }}>
                <h2 className="panel-title"><Wrench size={20} /> {isZh ? '工具库' : 'Tool Library'}</h2>
                <div className="tool-grid">
                    {room.tools.map((tool: any) => (
                        <div key={tool.id} className="tool-card">
                            <HardDrive size={16} style={{ color: 'var(--accent-blue)', flexShrink: 0 }} />
                            <div>
                                <span className="tool-name">{isZh ? tool.name_zh : tool.name_en}</span>
                                <span className="tool-desc">{isZh ? tool.description_zh : tool.description_en}</span>
                            </div>
                        </div>
                    ))}
                </div>
            </div>

            {/* ═══ Tasks in this Room ═══ */}
            <div className="glass-panel" style={{ padding: '1.75rem' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1.25rem' }}>
                    <h2 className="panel-title" style={{ margin: 0 }}><FileText size={20} /> {isZh ? '执行任务' : 'Tasks'}</h2>
                    <button className="btn btn-primary" style={{ padding: '0.5rem 1rem', fontSize: '0.85rem' }} onClick={() => setShowCreate(!showCreate)}>
                        <Plus size={14} /> {isZh ? '创建任务' : 'New Task'}
                    </button>
                </div>

                {/* Inline create task */}
                {showCreate && (
                    <div style={{ background: 'rgba(0,0,0,0.2)', borderRadius: '12px', padding: '1.25rem', marginBottom: '1.25rem', border: '1px solid var(--border-light)' }}>
                        <form onSubmit={handleCreateTask} style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap', alignItems: 'flex-end' }}>
                            <div className="form-group" style={{ flex: 1, minWidth: '180px', marginBottom: 0 }}>
                                <label className="form-label" style={{ fontSize: '0.75rem' }}>Agent ID</label>
                                <input className="form-input" style={{ padding: '0.5rem 0.75rem' }} value={agentId} onChange={e => setAgentId(e.target.value)} required />
                            </div>
                            <div className="form-group" style={{ flex: 1, minWidth: '180px', marginBottom: 0 }}>
                                <label className="form-label" style={{ fontSize: '0.75rem' }}>Reviewer ID</label>
                                <input className="form-input" style={{ padding: '0.5rem 0.75rem' }} value={reviewerId} onChange={e => setReviewerId(e.target.value)} required />
                            </div>
                            <button type="submit" className="btn btn-primary" style={{ padding: '0.5rem 1rem', fontSize: '0.85rem' }}>
                                {isZh ? '提交' : 'Create'} <ArrowRight size={14} />
                            </button>
                        </form>
                        {error && <p style={{ color: 'var(--accent-pink)', marginTop: '0.5rem', fontSize: '0.85rem' }}>❌ {error}</p>}
                    </div>
                )}

                {newTaskId && (
                    <div style={{ background: 'rgba(16,185,129,0.08)', borderRadius: '10px', padding: '0.75rem 1rem', marginBottom: '1rem', border: '1px solid rgba(16,185,129,0.2)' }}>
                        <span style={{ color: '#10b981' }}>✅ {isZh ? '新任务已创建' : 'Task Created'}: </span>
                        <code style={{ color: 'var(--accent-blue)' }}>{newTaskId}</code>
                        <Link to={`/tasks/${newTaskId}`} className="btn btn-secondary" style={{ marginLeft: '1rem', padding: '0.3rem 0.75rem', fontSize: '0.8rem' }}>
                            {isZh ? '查看执行' : 'View'} <ArrowRight size={12} />
                        </Link>
                    </div>
                )}

                {/* Task rows — each linking to task detail for execution view */}
                <div className="task-list">
                    {room.tasks.map((task: any) => (
                        <Link key={task.task_id} to={`/tasks/${task.task_id}`} className="task-row" style={{ textDecoration: 'none', color: 'inherit' }}>
                            <div className="task-row-left">
                                <div>
                                    <code className="task-row-id">{task.task_id}</code>
                                    <div className="task-row-meta">
                                        <span>Agent: {task.agent}</span>
                                        <span>{isZh ? `节点 ${task.current_node}/3` : `Node ${task.current_node}/3`}</span>
                                        <span>{task.created}</span>
                                    </div>
                                </div>
                            </div>
                            <div className="task-row-right">
                                <span className="badge" style={{
                                    background: task.state === 'completed' ? 'rgba(16,185,129,0.15)' : 'rgba(99,102,241,0.15)',
                                    color: task.state === 'completed' ? '#10b981' : 'var(--accent-indigo)'
                                }}>
                                    {task.state === 'pending_review' ? (isZh ? '待审核' : 'Pending Review') :
                                        task.state === 'completed' ? (isZh ? '已完成' : 'Completed') : task.state}
                                </span>
                                <span className="btn btn-secondary" style={{ padding: '0.35rem 0.75rem', fontSize: '0.8rem' }}>
                                    {isZh ? '查看执行' : 'View'} <ArrowRight size={12} />
                                </span>
                            </div>
                        </Link>
                    ))}
                </div>
            </div>
        </div>
    );
};

export default RoomDetail;
