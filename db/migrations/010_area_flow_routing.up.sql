-- 010: Area Flow Routing — intent-driven flow steering (D19)
-- Maps task_type → allowed flow_ids for selective triggering.

CREATE TABLE IF NOT EXISTS area_flow_routing (
    routing_id          TEXT        PRIMARY KEY,
    area_id             TEXT        NOT NULL REFERENCES areas(area_id),
    task_type           TEXT        NOT NULL,
    flow_ids            TEXT[]      NOT NULL DEFAULT '{}',
    strategy            TEXT        NOT NULL DEFAULT 'fixed',
    fallback            TEXT,
    quality_contract_id TEXT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (area_id, task_type),
    CONSTRAINT chk_routing_strategy CHECK (strategy IN ('fixed', 'flow_hints'))
);

CREATE INDEX IF NOT EXISTS idx_flow_routing_area ON area_flow_routing(area_id);
