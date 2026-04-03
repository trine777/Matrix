-- Migration 006: Area Flow → Box target
-- Extends area_flows to support routing artifacts directly to a Box.

-- target_type: 'room' (existing) or 'box' (new)
ALTER TABLE area_flows ADD COLUMN IF NOT EXISTS target_type TEXT NOT NULL DEFAULT 'room';
ALTER TABLE area_flows ADD CONSTRAINT chk_flow_target_type CHECK (target_type IN ('room', 'box'));

-- box target stores box_id (resolved at define-time from box_key)
ALTER TABLE area_flows ADD COLUMN IF NOT EXISTS target_box_id TEXT;

-- Relax NOT NULL on room-specific columns (box flows don't need them)
ALTER TABLE area_flows ALTER COLUMN target_room_key DROP NOT NULL;
ALTER TABLE area_flows ALTER COLUMN target_task_type DROP NOT NULL;

-- Ensure correct fields per target_type
ALTER TABLE area_flows ADD CONSTRAINT chk_flow_target_fields CHECK (
    (target_type = 'room' AND target_room_key IS NOT NULL AND target_task_type IS NOT NULL)
    OR
    (target_type = 'box' AND target_box_id IS NOT NULL)
);
