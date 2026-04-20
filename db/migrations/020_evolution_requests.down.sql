-- 020_evolution_requests.down.sql
DROP INDEX IF EXISTS idx_evolution_requests_status;
DROP INDEX IF EXISTS uq_evolution_requests_open_gap;
DROP TABLE IF EXISTS evolution_requests;
