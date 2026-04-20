-- 020_evolution_requests.up.sql
-- F1 变律 T7 evolution_requests 表 · 人工看板消费 chooser 的 request_evolution
-- verdict (F1 ship) → 之后 F2 scheduler 自动消费。
--
-- 幂等 key: (room_definition_id, gap_hash) WHERE status='open'
-- 同 gap_hash 再命中 → UPDATE seen_count + append source_task_ids (cap=50)

CREATE TABLE IF NOT EXISTS evolution_requests (
    request_id          TEXT PRIMARY KEY,
    room_definition_id  TEXT NOT NULL
        REFERENCES room_definitions(room_definition_id) ON DELETE CASCADE,
    gap_hash            TEXT NOT NULL,
    gap_description     TEXT,
    closest_path_id     TEXT,
    recommended_kind    TEXT,                         -- add_binding | modify_binding | new_workflow
    meta_worker_reasoning TEXT,
    status              TEXT NOT NULL DEFAULT 'open',  -- open | resolved | rejected
    source_task_ids     JSONB NOT NULL DEFAULT '[]'::jsonb,  -- rolling cap=50
    seen_count          INT NOT NULL DEFAULT 1,
    first_seen_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_by         TEXT,
    resolved_at         TIMESTAMPTZ,
    resolution_note     TEXT,
    rejection_reason    TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 每 room × gap_hash 最多一个 open 行；resolved/rejected 历史保留。
CREATE UNIQUE INDEX IF NOT EXISTS uq_evolution_requests_open_gap
    ON evolution_requests (room_definition_id, gap_hash)
    WHERE status = 'open';

CREATE INDEX IF NOT EXISTS idx_evolution_requests_status
    ON evolution_requests (status, last_seen_at DESC);
