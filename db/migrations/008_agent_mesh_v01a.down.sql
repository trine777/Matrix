-- Rollback Migration 008: Agent Mesh v0.1a

DROP TABLE IF EXISTS audit_events;
DROP TABLE IF EXISTS agent_tokens;
DROP TABLE IF EXISTS user_area_roles;
DROP TABLE IF EXISTS users;
