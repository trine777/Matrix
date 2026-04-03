-- Migration 007: Area MCP mounts
-- Shared tool layer for rooms within an area.

CREATE TABLE IF NOT EXISTS area_mcps (
    area_id   TEXT    NOT NULL REFERENCES areas(area_id),
    mcp_key   TEXT    NOT NULL,
    mcp_type  TEXT    NOT NULL,
    endpoint  TEXT    NOT NULL,
    config    JSONB,
    status    TEXT    NOT NULL DEFAULT 'active',
    mounted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (area_id, mcp_key),
    CONSTRAINT chk_mcp_type CHECK (mcp_type IN ('stdio', 'http', 'sse')),
    CONSTRAINT chk_mcp_status CHECK (status IN ('active', 'disabled'))
);
