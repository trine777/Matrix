import React from 'react';

interface KVItem {
    label: string;
    value: React.ReactNode;
    code?: boolean;
}

export const KVGrid: React.FC<{ items: KVItem[] }> = ({ items }) => (
    <div className="kv-grid">
        {items.map(({ label, value, code }) => (
            <div key={label} className="kv-item">
                <span className="kv-label">{label}</span>
                {code ? <code className="kv-value">{value}</code> : <span className="kv-value" style={{ background: 'transparent', padding: 0 }}>{value}</span>}
            </div>
        ))}
    </div>
);
