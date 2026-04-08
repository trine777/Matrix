-- 009: Add flow_hints to room_instances.
-- Stores intent routing results from the first node, used by OnArtifactProduced
-- to selectively trigger downstream flows instead of triggering all.
ALTER TABLE room_instances ADD COLUMN IF NOT EXISTS flow_hints JSONB NOT NULL DEFAULT '{}';

COMMENT ON COLUMN room_instances.flow_hints IS 'Intent-driven flow steering: extracted from first node artifact, read by OnArtifactProduced to filter flows';
