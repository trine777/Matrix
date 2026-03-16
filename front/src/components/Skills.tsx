import React, { useState, useCallback } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Wrench, RefreshCw, Zap, Search, ChevronDown, ChevronUp, Compass, Box, FileText, ArrowRight, CheckCircle2, XCircle, Star } from 'lucide-react';
import { admin } from '../api/client';
import type { SkillSummary, OrganNail } from '../api/types';
import { useApi } from '../hooks/useApi';
import { stateColor } from './shared/StateBadge';

// ── Score gauge ──
const ScoreBar: React.FC<{ label: string; value: number | null; max?: number }> = ({ label, value, max = 1 }) => {
    const pct = value != null ? Math.round((value / max) * 100) : 0;
    const color = pct >= 80 ? '#10b981' : pct >= 50 ? '#f59e0b' : 'var(--accent-pink)';
    return (
        <div style={{ flex: 1, minWidth: 100 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: '0.7rem', color: 'var(--text-muted)', marginBottom: 3 }}>
                <span>{label}</span>
                <span style={{ color }}>{value != null ? (max === 1 ? `${pct}%` : value) : '—'}</span>
            </div>
            <div style={{ height: 4, borderRadius: 2, background: 'rgba(255,255,255,0.06)' }}>
                <div style={{ width: `${pct}%`, height: '100%', borderRadius: 2, background: color, transition: 'width 0.3s' }} />
            </div>
        </div>
    );
};

// ── Skill type helpers ──
const SKILL_TYPES: Record<string, { icon: React.ReactNode; color: string; labelZh: string; labelEn: string }> = {
    execution:   { icon: <Zap size={12} />,     color: '#3b82f6', labelZh: '执行', labelEn: 'Execution' },
    exploration: { icon: <Compass size={12} />,  color: '#f59e0b', labelZh: '探索', labelEn: 'Exploration' },
    validation:  { icon: <FileText size={12} />, color: '#10b981', labelZh: '验证', labelEn: 'Validation' },
};
const getSkillType = (t: string) => SKILL_TYPES[t] || { icon: <Box size={12} />, color: '#6366f1', labelZh: t, labelEn: t };

const Skills: React.FC = () => {
    const { i18n } = useTranslation();
    const isZh = i18n.language?.startsWith('zh');

    const [search, setSearch] = useState('');
    const [tab, setTab] = useState<'nails' | 'skills'>('nails');
    const [expandedIds, setExpandedIds] = useState<Set<string>>(new Set());

    // Nails are room-scoped: fetch rooms → fetch nails per room → aggregate
    const nailFetcher = useCallback(async () => {
        const rooms = await admin.listRooms();
        const perRoom = await Promise.all(
            rooms.map(r => admin.listRoomNails(r.room_id).catch(() => [] as OrganNail[]))
        );
        return perRoom.flat();
    }, []);
    const skillFetcher = useCallback(() => admin.listSkills(), []);
    const { data: nails, loading: nailsLoading, refresh: refreshNails } = useApi<OrganNail[]>(nailFetcher);
    const { data: skills, loading: skillsLoading, refresh: refreshSkills } = useApi<SkillSummary[]>(skillFetcher);

    const loading = nailsLoading || skillsLoading;
    const refresh = () => { refreshNails(); refreshSkills(); };

    const toggleExpand = (id: string) => {
        setExpandedIds(prev => { const n = new Set(prev); n.has(id) ? n.delete(id) : n.add(id); return n; });
    };

    const q = search.toLowerCase();
    const filteredNails = (nails || []).filter(n =>
        !q || n.nail_id.toLowerCase().includes(q) || n.formula.toLowerCase().includes(q) || n.order_summary.toLowerCase().includes(q)
    );
    const filteredSkills = (skills || []).filter(s =>
        !q || s.name.toLowerCase().includes(q) || s.skill_id.toLowerCase().includes(q) || s.skill_type.toLowerCase().includes(q)
    );

    const nailCount = nails?.length || 0;
    const skillCount = skills?.length || 0;

    return (
        <div className="page-container">
            <div className="page-header">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <div>
                        <h1 className="page-title">
                            <Wrench size={30} style={{ verticalAlign: 'middle', marginRight: '0.5rem', color: 'var(--accent-blue)' }} />
                            {isZh ? '钉库' : 'Nail Registry'}
                        </h1>
                        <p className="page-subtitle">
                            {isZh ? '器官钉 = 完整能力蓝图 · 行械钉 = 原子执行单元' : 'Organ nails = capability blueprints · Action nails = atomic execution units'}
                        </p>
                    </div>
                    <button className="btn btn-secondary" style={{ padding: '0.5rem 0.8rem' }} onClick={refresh}>
                        <RefreshCw size={14} className={loading ? 'spin' : ''} /> {isZh ? '刷新' : 'Refresh'}
                    </button>
                </div>
            </div>

            {/* Search + Tabs */}
            <div style={{ display: 'flex', gap: '1rem', marginBottom: '1.5rem', flexWrap: 'wrap', alignItems: 'center' }}>
                <div style={{ position: 'relative', flex: '1 1 240px', maxWidth: '360px' }}>
                    <Search size={16} style={{ position: 'absolute', left: '0.75rem', top: '50%', transform: 'translateY(-50%)', color: 'var(--text-muted)', pointerEvents: 'none' }} />
                    <input
                        className="form-input"
                        style={{ paddingLeft: '2.5rem', padding: '0.6rem 1rem 0.6rem 2.5rem', fontSize: '0.85rem' }}
                        placeholder={isZh ? '搜索...' : 'Search...'}
                        value={search} onChange={e => setSearch(e.target.value)}
                    />
                </div>
                <div style={{ display: 'flex', gap: '0.4rem' }}>
                    <button className="badge" onClick={() => setTab('nails')} style={{
                        cursor: 'pointer', border: '1px solid var(--border-light)', padding: '0.35rem 0.8rem', fontSize: '0.85rem',
                        background: tab === 'nails' ? 'rgba(139,92,246,0.15)' : 'transparent',
                        color: tab === 'nails' ? 'var(--accent-purple)' : 'var(--text-muted)',
                    }}>
                        {isZh ? '器官钉' : 'Organ Nails'} ({nailCount})
                    </button>
                    <button className="badge" onClick={() => setTab('skills')} style={{
                        cursor: 'pointer', border: '1px solid var(--border-light)', padding: '0.35rem 0.8rem', fontSize: '0.85rem',
                        background: tab === 'skills' ? 'rgba(59,130,246,0.15)' : 'transparent',
                        color: tab === 'skills' ? 'var(--accent-blue)' : 'var(--text-muted)',
                    }}>
                        {isZh ? '行械钉' : 'Action Skills'} ({skillCount})
                    </button>
                </div>
            </div>

            {loading && !nails && !skills && (
                <div className="glass-panel" style={{ padding: '3rem', textAlign: 'center' }}>
                    <RefreshCw size={32} className="spin" style={{ marginBottom: '1rem', color: 'var(--accent-indigo)' }} />
                    <p>{isZh ? '加载中...' : 'Loading...'}</p>
                </div>
            )}

            {/* ═══ Organ Nails Tab ═══ */}
            {tab === 'nails' && (
                <>
                    {filteredNails.length === 0 && !loading && (
                        <div className="glass-panel" style={{ padding: '3rem', textAlign: 'center' }}>
                            <p style={{ color: 'var(--text-muted)' }}>{isZh ? '暂无器官钉。通过灵钉冶坊锻造后会出现在此。' : 'No organ nails yet. Forge one through the nail workshop.'}</p>
                        </div>
                    )}
                    <div style={{ display: 'flex', flexDirection: 'column', gap: '1rem' }}>
                        {filteredNails.map(nail => {
                            const expanded = expandedIds.has(nail.nail_id);
                            return (
                                <div key={nail.nail_id} className="glass-panel" style={{ padding: '1.5rem' }}>
                                    {/* Header */}
                                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: '0.5rem' }}>
                                        <div>
                                            <h3 style={{ fontSize: '1.1rem', margin: 0 }}>{nail.nail_id}</h3>
                                            {nail.order_summary && (
                                                <p style={{ fontSize: '0.85rem', color: 'var(--text-secondary)', margin: '0.25rem 0 0', lineHeight: 1.5 }}>{nail.order_summary}</p>
                                            )}
                                        </div>
                                        <div style={{ display: 'flex', gap: '0.4rem', flexShrink: 0, alignItems: 'center' }}>
                                            {nail.verdict && (
                                                <span className="badge" style={{
                                                    background: nail.verdict === 'pass' ? 'rgba(16,185,129,0.12)' : 'rgba(244,63,94,0.12)',
                                                    color: nail.verdict === 'pass' ? '#10b981' : 'var(--accent-pink)',
                                                }}>
                                                    {nail.verdict === 'pass' ? <CheckCircle2 size={12} /> : <XCircle size={12} />} {nail.verdict}
                                                </span>
                                            )}
                                            {nail.review_score != null && (
                                                <span className="badge" style={{ background: 'rgba(245,158,11,0.12)', color: '#f59e0b' }}>
                                                    <Star size={12} /> {nail.review_score}/5
                                                </span>
                                            )}
                                            <span className="badge" style={{ background: `${stateColor(nail.state)}22`, color: stateColor(nail.state) }}>
                                                {nail.state}
                                            </span>
                                        </div>
                                    </div>

                                    {/* Formula */}
                                    <div style={{ margin: '0.75rem 0', padding: '0.6rem 0.8rem', background: 'rgba(0,0,0,0.25)', borderRadius: 8, border: '1px solid var(--border-light)' }}>
                                        <span style={{ fontSize: '0.7rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600, letterSpacing: '0.04em' }}>
                                            {isZh ? '分子式' : 'Formula'}
                                        </span>
                                        <div style={{ fontSize: '0.85rem', color: 'var(--accent-indigo)', fontFamily: "'SFMono-Regular', Consolas, monospace", marginTop: 2 }}>
                                            {nail.formula || '—'}
                                        </div>
                                    </div>

                                    {/* Quality scores */}
                                    {(nail.redundancy_score != null || nail.organ_fit_score != null) && (
                                        <div style={{ display: 'flex', gap: '1rem', marginBottom: '0.75rem' }}>
                                            <ScoreBar label={isZh ? '冗余度' : 'Redundancy'} value={nail.redundancy_score} />
                                            <ScoreBar label={isZh ? '器官适配' : 'Organ Fit'} value={nail.organ_fit_score} />
                                            <ScoreBar label={isZh ? '演化潜力' : 'Evolution'} value={nail.evolution_score} />
                                        </div>
                                    )}

                                    {/* Structure + Atoms summary */}
                                    <div style={{ display: 'flex', gap: '1rem', flexWrap: 'wrap', fontSize: '0.8rem', color: 'var(--text-secondary)', marginBottom: '0.5rem' }}>
                                        {nail.structure?.topology && (
                                            <span><code style={{ color: 'var(--accent-blue)' }}>{nail.structure.topology}</code> · {nail.structure.node_count} nodes</span>
                                        )}
                                        {nail.atoms?.length > 0 && (
                                            <span>{nail.atoms.length} atoms</span>
                                        )}
                                        {nail.state_chain?.length > 0 && (
                                            <span>{nail.state_chain.length} states</span>
                                        )}
                                        <span>v{nail.version}</span>
                                    </div>

                                    {/* Meta links */}
                                    <div style={{ display: 'flex', gap: '0.75rem', alignItems: 'center', fontSize: '0.75rem' }}>
                                        <Link to={`/tasks/${nail.task_id}`} style={{ color: 'var(--accent-blue)', textDecoration: 'none', display: 'flex', alignItems: 'center', gap: 3 }}>
                                            {isZh ? '锻造流程' : 'Forge flow'} <ArrowRight size={12} />
                                        </Link>
                                        <code style={{ color: 'var(--text-muted)', fontSize: '0.68rem' }}>{nail.task_id}</code>
                                    </div>

                                    {/* Expand toggle */}
                                    <button onClick={() => toggleExpand(nail.nail_id)} style={{
                                        background: 'none', border: 'none', cursor: 'pointer', color: 'var(--accent-blue)',
                                        fontSize: '0.78rem', fontWeight: 600, padding: '0.5rem 0 0 0', display: 'flex', alignItems: 'center', gap: 3,
                                    }}>
                                        {expanded ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
                                        {expanded ? (isZh ? '收起' : 'Collapse') : (isZh ? '完整蓝图' : 'Full Blueprint')}
                                    </button>

                                    {/* Expanded content */}
                                    {expanded && (
                                        <div style={{ marginTop: '0.75rem', borderTop: '1px solid var(--border-light)', paddingTop: '0.75rem', display: 'flex', flexDirection: 'column', gap: '1rem' }}>
                                            {/* State chain */}
                                            {nail.state_chain?.length > 0 && (
                                                <div>
                                                    <div style={{ fontSize: '0.72rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600, marginBottom: 4 }}>
                                                        {isZh ? '状态链' : 'State Chain'}
                                                    </div>
                                                    <div style={{ display: 'flex', gap: '0.3rem', flexWrap: 'wrap' }}>
                                                        {nail.state_chain.map((s, i) => (
                                                            <React.Fragment key={i}>
                                                                {i > 0 && <span style={{ color: 'var(--text-muted)', fontSize: '0.75rem' }}>&rarr;</span>}
                                                                <code style={{ fontSize: '0.72rem', padding: '0.15rem 0.45rem', background: 'rgba(99,102,241,0.08)', borderRadius: 4, color: 'var(--accent-indigo)' }}>{s}</code>
                                                            </React.Fragment>
                                                        ))}
                                                    </div>
                                                </div>
                                            )}

                                            {/* Content facets */}
                                            {nail.content_facets && Object.keys(nail.content_facets).length > 0 && (
                                                <div>
                                                    <div style={{ fontSize: '0.72rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600, marginBottom: 4 }}>
                                                        {isZh ? '内容面' : 'Content Facets'}
                                                    </div>
                                                    <div style={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
                                                        {Object.entries(nail.content_facets).map(([k, v]) => (
                                                            <div key={k} style={{ fontSize: '0.8rem' }}>
                                                                <code style={{ color: 'var(--accent-purple)', marginRight: 6 }}>{k}</code>
                                                                <span style={{ color: 'var(--text-secondary)' }}>{v}</span>
                                                            </div>
                                                        ))}
                                                    </div>
                                                </div>
                                            )}

                                            {/* Atoms */}
                                            {nail.atoms?.length > 0 && (
                                                <div>
                                                    <div style={{ fontSize: '0.72rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600, marginBottom: 4 }}>
                                                        {isZh ? '原子表' : 'Atoms'}
                                                    </div>
                                                    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                                                        {nail.atoms.map((atom, i) => (
                                                            <div key={i} style={{ display: 'flex', gap: '0.5rem', alignItems: 'baseline', fontSize: '0.8rem', padding: '0.4rem 0.6rem', background: 'rgba(0,0,0,0.15)', borderRadius: 6 }}>
                                                                <code style={{ color: 'var(--accent-blue)', fontWeight: 600, minWidth: 60 }}>{atom.atom_id}</code>
                                                                <span className="badge badge-outline" style={{ fontSize: '0.65rem' }}>{atom.transform}</span>
                                                                <span style={{ color: 'var(--text-secondary)', fontSize: '0.78rem' }}>{atom.method}</span>
                                                                <span style={{ color: 'var(--text-muted)', fontSize: '0.72rem', marginLeft: 'auto' }}>
                                                                    {atom.object?.from} &rarr; {atom.object?.to}
                                                                </span>
                                                            </div>
                                                        ))}
                                                    </div>
                                                </div>
                                            )}

                                            {/* Similar nails */}
                                            {nail.similar_nails?.length > 0 && (
                                                <div>
                                                    <div style={{ fontSize: '0.72rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600, marginBottom: 4 }}>
                                                        {isZh ? '相似钉' : 'Similar Nails'}
                                                    </div>
                                                    {nail.similar_nails.map((sn, i) => (
                                                        <div key={i} style={{ fontSize: '0.8rem', marginBottom: 4 }}>
                                                            <code style={{ color: 'var(--accent-blue)' }}>{sn.nail_id}</code>
                                                            <span style={{ color: 'var(--text-muted)', marginLeft: 6 }}>({Math.round(sn.similarity * 100)}%)</span>
                                                            <span style={{ color: 'var(--text-secondary)', marginLeft: 6 }}>{sn.distinction}</span>
                                                        </div>
                                                    ))}
                                                </div>
                                            )}

                                            {/* Final recommendation */}
                                            {nail.final_recommendation && (
                                                <div style={{ padding: '0.6rem 0.8rem', background: 'rgba(16,185,129,0.06)', border: '1px solid rgba(16,185,129,0.15)', borderRadius: 8, fontSize: '0.82rem', color: 'var(--text-secondary)', lineHeight: 1.6 }}>
                                                    {nail.final_recommendation}
                                                </div>
                                            )}

                                            {/* Nail YAML */}
                                            {nail.nail_yaml && (
                                                <div>
                                                    <div style={{ fontSize: '0.72rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600, marginBottom: 4 }}>
                                                        {isZh ? '器官钉定义' : 'Nail YAML'}
                                                    </div>
                                                    <pre style={{
                                                        background: 'rgba(0,0,0,0.3)', border: '1px solid var(--border-light)', borderRadius: 8,
                                                        padding: '0.75rem', fontSize: '0.75rem', color: 'var(--text-secondary)',
                                                        whiteSpace: 'pre-wrap', wordBreak: 'break-word', lineHeight: 1.6, maxHeight: 400, overflowY: 'auto',
                                                        fontFamily: "'SFMono-Regular', Consolas, monospace", margin: 0,
                                                    }}>
                                                        {nail.nail_yaml}
                                                    </pre>
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </div>
                            );
                        })}
                    </div>
                </>
            )}

            {/* ═══ Action Skills Tab ═══ */}
            {tab === 'skills' && (
                <>
                    {filteredSkills.length === 0 && !loading && (
                        <div className="glass-panel" style={{ padding: '3rem', textAlign: 'center' }}>
                            <p style={{ color: 'var(--text-muted)' }}>{isZh ? '暂无行械钉。' : 'No action skills registered.'}</p>
                        </div>
                    )}
                    <div className="card-grid" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(360px, 1fr))' }}>
                        {filteredSkills.map(skill => {
                            const typeStyle = getSkillType(skill.skill_type);
                            const expanded = expandedIds.has(skill.skill_id);
                            const templates = skill.expression?.templates || [];
                            const constraints = skill.constraints;
                            const outputFields = (constraints?.output as Record<string, unknown>)?.required_fields as string[] | undefined;
                            const hasDetail = templates.length > 0 || (constraints && Object.values(constraints).some(v =>
                                v && (Array.isArray(v) ? v.length > 0 : typeof v === 'object' && Object.keys(v as object).length > 0)
                            ));

                            return (
                                <div key={skill.skill_id} className="glass-panel" style={{ padding: '1.5rem', transition: 'var(--transition-smooth)' }}>
                                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', marginBottom: '0.5rem' }}>
                                        <h3 style={{ fontSize: '1.05rem', margin: 0 }}>{skill.name}</h3>
                                        <span className="badge" style={{ background: `${typeStyle.color}20`, color: typeStyle.color, flexShrink: 0 }}>
                                            {typeStyle.icon} {isZh ? typeStyle.labelZh : typeStyle.labelEn}
                                        </span>
                                    </div>

                                    <code style={{ fontSize: '0.72rem', color: 'var(--text-muted)', wordBreak: 'break-all' }}>{skill.skill_id}</code>

                                    {outputFields && outputFields.length > 0 && (
                                        <div style={{ marginTop: '0.75rem', display: 'flex', gap: '0.3rem', flexWrap: 'wrap' }}>
                                            {outputFields.map(f => (
                                                <code key={f} style={{ fontSize: '0.68rem', padding: '0.1rem 0.4rem', background: 'rgba(0,0,0,0.3)', borderRadius: 4, color: 'var(--text-secondary)' }}>
                                                    {f}
                                                </code>
                                            ))}
                                        </div>
                                    )}

                                    {hasDetail && (
                                        <button onClick={() => toggleExpand(skill.skill_id)} style={{
                                            background: 'none', border: 'none', cursor: 'pointer', color: 'var(--accent-blue)',
                                            fontSize: '0.78rem', fontWeight: 600, padding: '0.4rem 0 0 0', display: 'flex', alignItems: 'center', gap: 3,
                                        }}>
                                            {expanded ? <ChevronUp size={14} /> : <ChevronDown size={14} />}
                                            {expanded ? (isZh ? '收起' : 'Collapse') : (isZh ? '展开详情' : 'Details')}
                                        </button>
                                    )}

                                    {expanded && (
                                        <div style={{ marginTop: '0.75rem', borderTop: '1px solid var(--border-light)', paddingTop: '0.75rem', display: 'flex', flexDirection: 'column', gap: '0.75rem' }}>
                                            {templates.map((tpl, i) => (
                                                <div key={i}>
                                                    <div style={{ display: 'flex', gap: '0.4rem', alignItems: 'center', marginBottom: 4 }}>
                                                        <span style={{ fontSize: '0.72rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600 }}>
                                                            {isZh ? '表达式' : 'Expression'}
                                                        </span>
                                                        <code style={{ fontSize: '0.68rem', padding: '0.1rem 0.35rem', background: 'rgba(99,102,241,0.1)', borderRadius: 4, color: 'var(--accent-indigo)' }}>
                                                            {tpl.atom_id}
                                                        </code>
                                                        <span className="badge badge-outline" style={{ fontSize: '0.65rem' }}>{tpl.type}</span>
                                                    </div>
                                                    <pre style={{
                                                        background: 'rgba(0,0,0,0.3)', border: '1px solid var(--border-light)', borderRadius: 8,
                                                        padding: '0.75rem', fontSize: '0.75rem', color: 'var(--text-secondary)',
                                                        whiteSpace: 'pre-wrap', wordBreak: 'break-word', lineHeight: 1.6, maxHeight: 300, overflowY: 'auto',
                                                        fontFamily: "'SFMono-Regular', Consolas, monospace", margin: 0,
                                                    }}>
                                                        {tpl.content}
                                                    </pre>
                                                    {tpl.parameters?.[0]?.user_template && (
                                                        <div style={{ marginTop: 4 }}>
                                                            <span style={{ fontSize: '0.7rem', color: 'var(--text-muted)', fontWeight: 600 }}>{isZh ? '用户模板' : 'User Template'}</span>
                                                            <pre style={{
                                                                background: 'rgba(0,0,0,0.2)', border: '1px solid var(--border-light)', borderRadius: 6,
                                                                padding: '0.5rem', fontSize: '0.72rem', color: 'var(--text-muted)',
                                                                whiteSpace: 'pre-wrap', wordBreak: 'break-word', lineHeight: 1.5, margin: '2px 0 0',
                                                                fontFamily: "'SFMono-Regular', Consolas, monospace",
                                                            }}>
                                                                {tpl.parameters[0].user_template}
                                                            </pre>
                                                        </div>
                                                    )}
                                                </div>
                                            ))}

                                            {constraints && (
                                                <div>
                                                    <span style={{ fontSize: '0.72rem', color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600 }}>
                                                        {isZh ? '约束' : 'Constraints'}
                                                    </span>
                                                    <div style={{ marginTop: 4, display: 'flex', flexDirection: 'column', gap: 4 }}>
                                                        {Object.entries(constraints).filter(([, v]) => {
                                                            if (!v) return false;
                                                            if (Array.isArray(v)) return v.length > 0;
                                                            if (typeof v === 'object') return Object.keys(v as object).length > 0;
                                                            return true;
                                                        }).map(([key, val]) => (
                                                            <div key={key} style={{ display: 'flex', gap: '0.5rem', alignItems: 'baseline', fontSize: '0.8rem' }}>
                                                                <code style={{ fontSize: '0.72rem', color: 'var(--accent-indigo)', minWidth: '5rem' }}>{key}</code>
                                                                <span style={{ color: 'var(--text-secondary)', fontSize: '0.78rem', wordBreak: 'break-word' }}>
                                                                    {typeof val === 'object' ? JSON.stringify(val) : String(val)}
                                                                </span>
                                                            </div>
                                                        ))}
                                                    </div>
                                                </div>
                                            )}
                                        </div>
                                    )}
                                </div>
                            );
                        })}
                    </div>
                </>
            )}
        </div>
    );
};

export default Skills;
