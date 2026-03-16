import React, { useState } from 'react';
import { Package, Eye, EyeOff, Download } from 'lucide-react';
import type { ReviewArtifact } from '../../api/types';

// ── Download helpers ─────────────────────────────────────────────

export function downloadArtifact(art: ReviewArtifact) {
    const content = typeof art.content === 'string' ? art.content : JSON.stringify(art.content, null, 2);
    const blob = new Blob([content], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${art.artifact_id}_v${art.version}.json`;
    a.click();
    URL.revokeObjectURL(url);
}

export function downloadAllArtifacts(artifacts: ReviewArtifact[]) {
    const all = artifacts.map(a => ({
        artifact_id: a.artifact_id, node_id: a.node_id,
        artifact_type: a.artifact_type, version: a.version, content: a.content,
    }));
    const blob = new Blob([JSON.stringify(all, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = 'all_artifacts.json';
    a.click();
    URL.revokeObjectURL(url);
}

// ── Field content renderer ───────────────────────────────────────

const FieldValue: React.FC<{ value: unknown }> = ({ value }) => {
    if (value === null || value === undefined) {
        return <span style={{ color: 'var(--text-muted)' }}>—</span>;
    }
    if (Array.isArray(value)) {
        // Array of primitives → tags
        if (value.length === 0) return <span style={{ color: 'var(--text-muted)' }}>[]</span>;
        if (typeof value[0] !== 'object') {
            return (
                <div className="artifact-tags">
                    {value.map((item, i) => <code key={i} className="node-meta-tag">{String(item)}</code>)}
                </div>
            );
        }
        // Array of objects → formatted JSON
        return <pre className="artifact-content-pre">{JSON.stringify(value, null, 2)}</pre>;
    }
    if (typeof value === 'object') {
        return <pre className="artifact-content-pre">{JSON.stringify(value, null, 2)}</pre>;
    }
    if (typeof value === 'string' && value.includes('\n')) {
        return <pre className="artifact-content-pre">{value}</pre>;
    }
    return <span>{String(value)}</span>;
};

// ── Artifact card ────────────────────────────────────────────────

interface ArtifactCardProps {
    artifact: ReviewArtifact;
    nodeName?: string;
    isZh: boolean;
    defaultExpanded?: boolean;
}

export const ArtifactCard: React.FC<ArtifactCardProps> = ({ artifact, nodeName, isZh, defaultExpanded = false }) => {
    const [showContent, setShowContent] = useState(defaultExpanded);
    const content = artifact.content;
    const isObj = typeof content === 'object' && content !== null;
    const fields = isObj ? Object.entries(content as Record<string, unknown>) : [];

    return (
        <div className="exec-artifact">
            <div className="exec-artifact-header">
                <Package size={14} style={{ color: 'var(--accent-blue)' }} />
                <span style={{ fontWeight: 600, fontSize: '0.9rem' }}>
                    {nodeName || (isZh ? '产出制品' : 'Artifact')}
                </span>
                <code style={{ fontSize: '0.72rem', color: 'var(--text-muted)' }}>{artifact.artifact_id}</code>
                <span className="badge" style={{ background: 'rgba(99,102,241,0.12)', color: 'var(--accent-indigo)', fontSize: '0.7rem' }}>
                    v{artifact.version} · {artifact.artifact_type}
                </span>
                <div style={{ marginLeft: 'auto', display: 'flex', gap: '0.35rem' }}>
                    <button className="btn btn-secondary" style={{ padding: '0.25rem 0.5rem', fontSize: '0.72rem' }}
                        onClick={(e) => { e.stopPropagation(); setShowContent(!showContent); }}>
                        {showContent ? <><EyeOff size={12} /> {isZh ? '收起' : 'Hide'}</> : <><Eye size={12} /> {isZh ? '查看' : 'View'}</>}
                    </button>
                    <button className="btn btn-secondary" style={{ padding: '0.25rem 0.5rem', fontSize: '0.72rem' }}
                        onClick={(e) => { e.stopPropagation(); downloadArtifact(artifact); }}>
                        <Download size={12} />
                    </button>
                </div>
            </div>

            {/* Field summary (collapsed) */}
            {isObj && !showContent && (
                <div className="exec-artifact-fields">
                    {fields.map(([key, val]) => (
                        <div key={key} className="exec-field">
                            <span className="exec-field-key">{key}</span>
                            <span className="exec-field-val">{
                                typeof val === 'string' ? (val.length > 60 ? val.slice(0, 60) + '...' : val)
                                    : Array.isArray(val) ? `[${val.length} items]`
                                        : typeof val === 'object' && val !== null ? `{${Object.keys(val as Record<string, unknown>).join(', ')}}`
                                            : String(val)
                            }</span>
                        </div>
                    ))}
                </div>
            )}

            {/* Full content (expanded) */}
            {showContent && (
                <div className="artifact-content-viewer">
                    {isObj ? fields.map(([key, val]) => (
                        <div key={key} className="artifact-content-field">
                            <div className="artifact-content-key">{key}</div>
                            <div className="artifact-content-val"><FieldValue value={val} /></div>
                        </div>
                    )) : (
                        <pre className="artifact-content-pre">{typeof content === 'string' ? content : JSON.stringify(content, null, 2)}</pre>
                    )}
                </div>
            )}
        </div>
    );
};
